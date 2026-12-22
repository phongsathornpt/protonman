//go:build desktop_wails

package wailsdesktop

import (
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

func (u *uiState) addDraftAttachmentPaths(paths []string) (added int, errMsg string) {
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
			u.mu.Lock()
			u.draftError = msg
			u.mu.Unlock()
			return 0, msg
		}
		return 0, ""
	}
	atts := controller.PromptAttachmentsFromPaths(valid)
	u.mu.Lock()
	defer u.mu.Unlock()
	seen := make(map[string]struct{}, len(u.draftAttachments))
	for _, existing := range u.draftAttachments {
		seen[filepath.Clean(existing.Path)] = struct{}{}
	}
	skippedCap := 0
	for _, att := range atts {
		if len(u.draftAttachments) >= maxDraftAttachments {
			skippedCap++
			continue
		}
		key := filepath.Clean(att.Path)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		u.draftAttachments = append(u.draftAttachments, att)
		added++
	}
	if skippedCap > 0 {
		u.draftError = fmt.Sprintf("Up to %d images can be attached per message.", maxDraftAttachments)
	} else if rejected > 0 {
		u.draftError = fmt.Sprintf("Attached %d image(s); skipped %d unsupported file(s).", added, rejected)
	} else {
		u.draftError = ""
	}
	return added, u.draftError
}

func (u *uiState) findDraftAttachment(id string) (desktopstate.AttachmentState, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, att := range u.draftAttachments {
		if att.ID == id {
			return att, true
		}
	}
	return desktopstate.AttachmentState{}, false
}

func (u *uiState) takeDraftAttachments() []desktopstate.AttachmentState {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.draftAttachments) == 0 {
		return nil
	}
	out := u.draftAttachments
	u.draftAttachments = nil
	u.draftError = ""
	return out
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
	cleanPath := filepath.Clean(path)
	root, err := os.OpenRoot(filepath.Dir(cleanPath))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	f, err := root.Open(filepath.Base(cleanPath))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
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
		ui.mu.Lock()
		picker := ui.pickImages
		ui.mu.Unlock()
		if picker != nil {
			paths, err := picker()
			if err == nil && len(paths) > 0 {
				ui.addDraftAttachmentPaths(paths)
			}
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), true))
	})

	mux.HandleFunc("POST /actions/composer/attach-remove", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		id := strings.TrimSpace(r.FormValue("id"))
		ui.mu.Lock()
		if id == "" {
			ui.draftAttachments = nil
		} else {
			kept := uFilterOutAttachment(ui.draftAttachments, id)
			ui.draftAttachments = kept
		}
		ui.draftError = ""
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
		_ = r.ParseForm()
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
