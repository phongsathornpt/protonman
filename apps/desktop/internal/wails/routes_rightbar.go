//go:build desktop_wails

package wailsdesktop

import (
	"html"
	"net/http"
	"strconv"
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views"
)

func registerRightBarRoutes(mux *http.ServeMux, ctrl runtimeController, ui *uiState) {
	mux.HandleFunc("POST /actions/rightbar/toggle", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.rightBarOpen = !ui.rightBarOpen
		if !ui.rightBarOpen {
			ui.termMenuOpen = false
		}
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/rightbar/expand", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.rightBarExpanded = !ui.rightBarExpanded
		ui.termMenuOpen = false
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("GET /partials/rightbar/{tab}", func(w http.ResponseWriter, r *http.Request) {
		tab := normalizeRightBarTab(r.PathValue("tab"))
		ui.mu.Lock()
		ui.rightBarOpen = true
		ui.rightBarTab = tab
		ui.termMenuOpen = false
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/terminal/menu/toggle", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.termMenuOpen = !ui.termMenuOpen
		if ui.termMenuOpen {
			ui.switcherOpen = false
			ui.filterOpen = false
			ui.composerMenu = ""
		}
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/terminal/select", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		if id := strings.TrimSpace(r.FormValue("id")); id != "" {
			ui.mu.Lock()
			ui.rightBarOpen = true
			ui.rightBarTab = "terminal"
			ui.activeTerminalID = id
			ui.termMenuOpen = false
			ui.mu.Unlock()
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/terminal/start", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.rightBarOpen = true
		ui.rightBarTab = "terminal"
		ui.activeTerminalID = ""
		ui.termMenuOpen = false
		ui.mu.Unlock()
		ctrl.StartTerminal()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/terminal/input", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		id := strings.TrimSpace(r.FormValue("id"))
		isRaw := r.FormValue("raw") == "true"
		if id != "" {
			if strings.EqualFold(strings.TrimSpace(r.FormValue("signal")), "sigint") {
				ctrl.WriteTerminal(id, []byte{0x03})
			} else if isRaw {
				if data := r.FormValue("data"); data != "" {
					ctrl.WriteTerminal(id, []byte(data))
				}
			} else {
				ctrl.WriteTerminal(id, []byte(r.FormValue("input")+"\n"))
			}
		}
		if isRaw {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// Patch only the terminal screen node for non-raw requests.
		vm := ui.buildViewModel(ctrl)
		for i := range vm.Terminals {
			if vm.Terminals[i].ID == id || (id == "" && vm.Terminals[i].ID == vm.ActiveTerminalID) {
				term := vm.Terminals[i]
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`<hx-partial hx-target="#term-screen-` + html.EscapeString(term.ID) + `" hx-swap="innerHTML">` + term.SafeHTML + `</hx-partial>`))
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("POST /actions/terminal/resize", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		id := strings.TrimSpace(r.FormValue("id"))
		cols, errCols := strconv.Atoi(strings.TrimSpace(r.FormValue("cols")))
		rows, errRows := strconv.Atoi(strings.TrimSpace(r.FormValue("rows")))
		if id != "" && errCols == nil && errRows == nil && cols > 0 && rows > 0 {
			ctrl.ResizeTerminal(id, cols, rows)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("POST /actions/terminal/native-rect", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		x, errX := strconv.ParseFloat(strings.TrimSpace(r.FormValue("x")), 64)
		y, errY := strconv.ParseFloat(strings.TrimSpace(r.FormValue("y")), 64)
		width, errW := strconv.ParseFloat(strings.TrimSpace(r.FormValue("w")), 64)
		height, errH := strconv.ParseFloat(strings.TrimSpace(r.FormValue("h")), 64)
		if errX == nil && errY == nil && errW == nil && errH == nil {
			ui.mu.Lock()
			host := ui.nativeTerm
			ui.mu.Unlock()
			if host != nil && host.Supported() {
				host.SetFrame(x, y, width, height)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("POST /actions/terminal/clear", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		ui.mu.Lock()
		ui.termMenuOpen = false
		host := ui.nativeTerm
		ui.mu.Unlock()
		if id := strings.TrimSpace(r.FormValue("id")); id != "" {
			ctrl.ClearTerminal(id)
			if host != nil && host.Supported() {
				host.Clear(id)
			}
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/terminal/kill", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		ui.mu.Lock()
		ui.termMenuOpen = false
		ui.mu.Unlock()
		if id := strings.TrimSpace(r.FormValue("id")); id != "" {
			ctrl.KillTerminal(id)
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/terminal/close", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		id := strings.TrimSpace(r.FormValue("id"))
		ui.mu.Lock()
		ui.termMenuOpen = false
		if id != "" && ui.activeTerminalID == id {
			ui.activeTerminalID = ""
		}
		ui.mu.Unlock()
		if id != "" {
			ctrl.CloseTerminal(id)
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})
}
