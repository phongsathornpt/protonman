//go:build desktop_wails

package wailsdesktop

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/wails/views"
)

func registerShellRoutes(mux *http.ServeMux, ctrl runtimeController, ui *uiState) {
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		renderComponent(w, r, http.StatusOK, views.Page(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("GET /partials/sync", func(w http.ResponseWriter, r *http.Request) {
		snap := ctrl.Snapshot()
		ui.mu.Lock()
		if ui.syncedOnce && snap.Revision == ui.lastSyncedRevision {
			ui.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		}
		ui.lastSyncedRevision = snap.Revision
		ui.syncedOnce = true
		vm := snapshotToViewModel(snap, ui, time.Now())
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.SyncResponse(vm))
	})

	mux.HandleFunc("GET /views/home", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.view = "home"
		ui.closePopoversLocked()
		ui.searchOpen = false
		ui.query = ""
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), true))
	})

	mux.HandleFunc("GET /partials/sidebar", func(w http.ResponseWriter, r *http.Request) {
		renderComponent(w, r, http.StatusOK, views.Sidebar(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("GET /partials/search", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.query = r.URL.Query().Get("q")
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.SidebarTree(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("POST /actions/sidebar/toggle", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.sidebarCollapsed = !ui.sidebarCollapsed
		ui.closePopoversLocked()
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/projects/collapse", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.projectsCollapsed = !ui.projectsCollapsed
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/filter/toggle", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.filterOpen = !ui.filterOpen
		if ui.filterOpen {
			ui.switcherOpen = false
			ui.termMenuOpen = false
		}
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/filter", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mode := normalizeFilterMode(r.FormValue("mode"))
		ui.mu.Lock()
		ui.filterMode = mode
		ui.filterOpen = false
		ui.mu.Unlock()
		ctrl.SetFilterMode(mode)
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/popover/close", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.closePopoversLocked()
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/search/toggle", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.searchOpen = !ui.searchOpen
		if ui.searchOpen {
			ui.closePopoversLocked()
		} else {
			ui.query = ""
		}
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/host-switcher/toggle", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.switcherOpen = !ui.switcherOpen
		if ui.switcherOpen {
			ui.searchOpen = false
			ui.filterOpen = false
			ui.termMenuOpen = false
			ui.query = ""
		}
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/host-switcher/close", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.switcherOpen = false
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/host/select", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		hostID := strings.TrimSpace(r.FormValue("hostId"))
		ui.mu.Lock()
		ui.hostID = hostID
		ui.expandedProjID = ""
		ui.closePopoversLocked()
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), true))
	})

	mux.HandleFunc("POST /actions/sessions/show-all", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.showAllSessions = !ui.showAllSessions
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/theme", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		next := normalizeTheme(r.FormValue("theme"))
		ui.mu.Lock()
		ui.theme = next
		ui.mu.Unlock()
		ctrl.SetTheme(next)
		trig, _ := json.Marshal(map[string]string{"proton:theme": next})
		w.Header().Set("HX-Trigger", string(trig))
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})
}
