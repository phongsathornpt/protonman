//go:build desktop_wails

package wailsdesktop

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/wails/views"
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

func registerMediaRoutes(mux *http.ServeMux, ctrl runtimeController, ui *uiState) {
	// Disk-backed attachment serving (strict allowlist + size cap + no-store).
	mux.HandleFunc("GET /assets/attachment/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("id"))
		snap := ctrl.Snapshot()
		att, ok := findAttachmentInSnapshot(snap, id)
		if !ok || strings.TrimSpace(att.Path) == "" {
			http.NotFound(w, r)
			return
		}
		if !allowedImageMIME(att.MIME) {
			http.Error(w, "unsupported media type", http.StatusUnsupportedMediaType)
			return
		}
		cleanPath := filepath.Clean(att.Path)
		info, err := os.Lstat(cleanPath)
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		if info.Size() > maxAttachmentServeBytes {
			http.Error(w, "attachment too large", http.StatusRequestEntityTooLarge)
			return
		}
		f, err := os.Open(cleanPath)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", att.MIME)
		w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		_, _ = io.CopyN(w, f, info.Size())
	})

	// Image viewer lightbox.
	mux.HandleFunc("GET /modals/image-viewer/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("id"))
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
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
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
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})
}
