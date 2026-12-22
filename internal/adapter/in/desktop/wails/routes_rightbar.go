//go:build desktop_wails

package wailsdesktop

import (
	"net/http"
	"strings"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/wails/views"
)

func registerRightBarRoutes(mux *http.ServeMux, ctrl runtimeController, ui *uiState) {
	mux.HandleFunc("POST /actions/rightbar/toggle", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.rightBarOpen = !ui.rightBarOpen
		if !ui.rightBarOpen {
			ui.termMenuOpen = false
		}
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/rightbar/expand", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.rightBarExpanded = !ui.rightBarExpanded
		ui.termMenuOpen = false
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("GET /partials/rightbar/{tab}", func(w http.ResponseWriter, r *http.Request) {
		tab := normalizeRightBarTab(r.PathValue("tab"))
		ui.mu.Lock()
		ui.rightBarOpen = true
		ui.rightBarTab = tab
		ui.termMenuOpen = false
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/terminal/menu/toggle", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.termMenuOpen = !ui.termMenuOpen
		if ui.termMenuOpen {
			ui.switcherOpen = false
			ui.filterOpen = false
		}
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/terminal/select", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if id := strings.TrimSpace(r.FormValue("id")); id != "" {
			ui.mu.Lock()
			ui.rightBarOpen = true
			ui.rightBarTab = "terminal"
			ui.activeTerminalID = id
			ui.termMenuOpen = false
			ui.mu.Unlock()
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/terminal/start", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.rightBarOpen = true
		ui.rightBarTab = "terminal"
		ui.activeTerminalID = ""
		ui.termMenuOpen = false
		ui.mu.Unlock()
		ctrl.StartTerminal()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/terminal/input", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		id := strings.TrimSpace(r.FormValue("id"))
		if id != "" {
			if strings.EqualFold(strings.TrimSpace(r.FormValue("signal")), "sigint") {
				ctrl.WriteTerminal(id, []byte{0x03})
			} else {
				ctrl.WriteTerminal(id, []byte(r.FormValue("input")+"\n"))
			}
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/terminal/clear", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		ui.mu.Lock()
		ui.termMenuOpen = false
		ui.mu.Unlock()
		if id := strings.TrimSpace(r.FormValue("id")); id != "" {
			ctrl.ClearTerminal(id)
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/terminal/kill", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		ui.mu.Lock()
		ui.termMenuOpen = false
		ui.mu.Unlock()
		if id := strings.TrimSpace(r.FormValue("id")); id != "" {
			ctrl.KillTerminal(id)
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/terminal/close", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		ui.mu.Lock()
		ui.termMenuOpen = false
		ui.activeTerminalID = ""
		ui.mu.Unlock()
		if id := strings.TrimSpace(r.FormValue("id")); id != "" {
			ctrl.CloseTerminal(id)
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})
}
