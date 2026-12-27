//go:build desktop_wails

package wailsdesktop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views"
	"github.com/phongsathornpt/protonman/packages/shared/pathutil"
	"github.com/phongsathornpt/protonman/packages/shared/safeio"
)

const maxAttachmentServeBytes = 12 << 20 // 12 MiB cap

func allowedImageMIME(mime string) bool {
	switch strings.ToLower(strings.TrimSpace(mime)) {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return true
	default:
		return false
	}
}

func (u *uiState) addDraftAttachmentPaths(key string, paths []string) (added int, errMsg string) {
	if len(paths) == 0 {
		return 0, ""
	}
	valid := make([]string, 0, len(paths))
	rejected := 0
	for _, raw := range paths {
		clean := filepath.Clean(strings.TrimSpace(raw))
		if clean == "" || clean == "." {
			continue
		}
		info, err := os.Lstat(clean)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxAttachmentServeBytes {
			rejected++
			continue
		}
		if !allowedImageMIME(pathutil.ImageMIMEForPath(clean)) {
			rejected++
			continue
		}
		valid = append(valid, clean)
	}
	if len(valid) == 0 {
		if rejected > 0 {
			const msg = "Only PNG, JPEG, WebP, or GIF images under 12 MB can be attached."
			u.setDraftError(key, msg)
			return 0, msg
		}
		return 0, ""
	}
	atts := controller.PromptAttachmentsFromPaths(valid)
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.draftAttachmentsBySession == nil {
		u.draftAttachmentsBySession = make(map[string][]desktopstate.AttachmentState)
	}
	current := u.draftAttachmentsBySession[key]
	seen := make(map[string]struct{}, len(current))
	for _, existing := range current {
		seen[filepath.Clean(existing.Path)] = struct{}{}
	}
	skippedCap := 0
	for _, att := range atts {
		if len(current) >= maxDraftAttachments {
			skippedCap++
			continue
		}
		attKey := filepath.Clean(att.Path)
		if _, dup := seen[attKey]; dup {
			continue
		}
		seen[attKey] = struct{}{}
		current = append(current, att)
		added++
	}
	u.draftAttachmentsBySession[key] = current
	var msg string
	if skippedCap > 0 {
		msg = fmt.Sprintf("Up to %d images can be attached per message.", maxDraftAttachments)
	} else if rejected > 0 {
		msg = fmt.Sprintf("Attached %d image(s); skipped %d unsupported file(s).", added, rejected)
	}
	u.setDraftErrorLocked(key, msg)
	return added, msg
}

func (u *uiState) findDraftAttachment(id string) (desktopstate.AttachmentState, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, items := range u.draftAttachmentsBySession {
		for _, att := range items {
			if att.ID == id {
				return att, true
			}
		}
	}
	return desktopstate.AttachmentState{}, false
}

func (u *uiState) takeDraftAttachments(key string) []desktopstate.AttachmentState {
	u.mu.Lock()
	defer u.mu.Unlock()
	items := u.draftAttachmentsBySession[key]
	if len(items) == 0 {
		return nil
	}
	delete(u.draftAttachmentsBySession, key)
	u.setDraftErrorLocked(key, "")
	return items
}

func uFilterOutAttachment(items []desktopstate.AttachmentState, id string) []desktopstate.AttachmentState {
	out := make([]desktopstate.AttachmentState, 0, len(items))
	for _, it := range items {
		if it.ID != id {
			out = append(out, it)
		}
	}
	return out
}

func serveImageFile(w http.ResponseWriter, r *http.Request, path, mime string) {
	if !allowedImageMIME(mime) {
		http.Error(w, "unsupported media type", http.StatusUnsupportedMediaType)
		return
	}
	f, info, err := safeio.OpenFile(path, safeio.ReadOptions{
		RejectSymlink:  true,
		RequireRegular: true,
	})
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	if info.Size() > maxAttachmentServeBytes {
		http.Error(w, "attachment too large", http.StatusRequestEntityTooLarge)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = io.CopyN(w, f, info.Size())
}

func registerMediaRoutes(mux *http.ServeMux, ctrl runtimeController, ui *uiState) {
	serveAttachment := func(w http.ResponseWriter, r *http.Request, id string) {
		w.Header().Set("Cache-Control", "no-store")
		id = strings.TrimSpace(id)
		snap := ctrl.Snapshot()
		att, ok := findAttachmentInSnapshot(snap, id)
		if !ok || strings.TrimSpace(att.Path) == "" {
			att, ok = ui.findDraftAttachment(id)
			if !ok || strings.TrimSpace(att.Path) == "" {
				http.NotFound(w, r)
				return
			}
		}
		serveImageFile(w, r, att.Path, att.MIME)
	}
	// Disk-backed attachment serving (strict allowlist + size cap + no-store).
	mux.HandleFunc("GET /assets/attachment", func(w http.ResponseWriter, r *http.Request) {
		serveAttachment(w, r, r.URL.Query().Get("id"))
	})
	mux.HandleFunc("GET /assets/attachment/{id}", func(w http.ResponseWriter, r *http.Request) {
		serveAttachment(w, r, r.PathValue("id"))
	})
	mux.HandleFunc("GET /assets/draft-attachment", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		att, ok := ui.findDraftAttachment(id)
		if !ok || strings.TrimSpace(att.Path) == "" {
			http.NotFound(w, r)
			return
		}
		serveImageFile(w, r, att.Path, att.MIME)
	})

	// Native file picker for the composer '+' button (path-based, zero JS heap copy).
	mux.HandleFunc("POST /actions/composer/attach-pick", func(w http.ResponseWriter, r *http.Request) {
		key := ui.activeDraftKey(ctrl.Snapshot())
		ui.mu.Lock()
		picker := ui.pickImages
		ui.mu.Unlock()
		if picker != nil {
			paths, err := picker()
			if err != nil && !errors.Is(err, context.Canceled) {
				ui.setDraftError(key, "Could not open file picker: "+err.Error())
			} else if err == nil && len(paths) > 0 {
				ui.addDraftAttachmentPaths(key, paths)
			}
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), true))
	})

	mux.HandleFunc("POST /actions/composer/attach-remove", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		key := ui.activeDraftKey(ctrl.Snapshot())
		id := strings.TrimSpace(r.FormValue("id"))
		ui.mu.Lock()
		if id == "" {
			delete(ui.draftAttachmentsBySession, key)
		} else if current := ui.draftAttachmentsBySession[key]; len(current) > 0 {
			kept := uFilterOutAttachment(current, id)
			if len(kept) == 0 {
				delete(ui.draftAttachmentsBySession, key)
			} else {
				ui.draftAttachmentsBySession[key] = kept
			}
		}
		ui.setDraftErrorLocked(key, "")
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), true))
	})

	openImageViewer := func(w http.ResponseWriter, r *http.Request, id string) {
		id = strings.TrimSpace(id)
		snap := ctrl.Snapshot()
		if _, ok := findAttachmentInSnapshot(snap, id); !ok {
			http.NotFound(w, r)
			return
		}
		ui.mu.Lock()
		ui.modal = "image"
		ui.imageID = id
		ui.imageZoom = 100
		ui.imageRotate = 0
		ui.remotePicker = nil
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	}
	// Image viewer lightbox.
	mux.HandleFunc("GET /modals/image-viewer", func(w http.ResponseWriter, r *http.Request) {
		openImageViewer(w, r, r.URL.Query().Get("id"))
	})
	mux.HandleFunc("GET /modals/image-viewer/{id}", func(w http.ResponseWriter, r *http.Request) {
		openImageViewer(w, r, r.PathValue("id"))
	})

	mux.HandleFunc("POST /actions/image-viewer/transform", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		op := strings.TrimSpace(r.FormValue("op"))
		ui.mu.Lock()
		switch op {
		case "zoom-in":
			ui.imageZoom = min(300, ui.imageZoom+25)
		case "zoom-out":
			ui.imageZoom = max(25, ui.imageZoom-25)
		case "rotate":
			ui.imageRotate = (ui.imageRotate + 90) % 360
		case "reset":
			ui.imageZoom = 100
			ui.imageRotate = 0
		}
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})
}
