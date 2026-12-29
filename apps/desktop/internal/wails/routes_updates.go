//go:build desktop_wails

package wailsdesktop

import (
	"net/http"
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views"
)

func registerUpdateRoutes(mux *http.ServeMux, ctrl runtimeController, ui *uiState) {
	mux.HandleFunc("POST /actions/updates/check", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.confirmUpdateBusy = false
		ui.modalError = ""
		ui.modalNotice = ""
		ui.mu.Unlock()
		ctrl.CheckForUpdates()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/updates/download", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.confirmUpdateBusy = false
		ui.modalError = ""
		ui.modalNotice = ""
		ui.mu.Unlock()
		ctrl.DownloadUpdate()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/updates/cancel", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.confirmUpdateBusy = false
		ui.mu.Unlock()
		ctrl.CancelUpdateDownload()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/updates/skip", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		version := strings.TrimSpace(r.FormValue("version"))
		ui.mu.Lock()
		ui.confirmUpdateBusy = false
		ui.modalNotice = "Skipped version " + version + "."
		ui.modalError = ""
		ui.mu.Unlock()
		if version != "" {
			ctrl.SkipUpdateVersion(version)
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/updates/dismiss", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.confirmUpdateBusy = false
		ui.mu.Unlock()
		ctrl.DismissUpdateNotice()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/updates/apply-cancel", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.confirmUpdateBusy = false
		ui.updateBusySessions = 0
		ui.updateBusyTerminals = 0
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/updates/apply", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		confirmStop := r.FormValue("confirmStop") == "true"
		err := ctrl.ApplyUpdate(confirmStop)
		if sessions, terminals, isBusy := parseBusyUpdateError(err); isBusy {
			ui.mu.Lock()
			ui.confirmUpdateBusy = true
			ui.updateBusySessions = sessions
			ui.updateBusyTerminals = terminals
			ui.modalError = ""
			ui.modalNotice = ""
			ui.mu.Unlock()
		} else if err != nil {
			ui.mu.Lock()
			ui.confirmUpdateBusy = false
			ui.modalError = err.Error()
			ui.modalNotice = ""
			ui.mu.Unlock()
		} else {
			ui.mu.Lock()
			ui.confirmUpdateBusy = false
			ui.modalNotice = "Restarting to apply update…"
			ui.modalError = ""
			ui.mu.Unlock()
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/updates/prefs", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		autoCheck := r.FormValue("autoCheck") == "true"
		autoDownload := r.FormValue("autoDownload") == "true"
		channel := strings.TrimSpace(r.FormValue("channel"))
		if err := ctrl.SetUpdatePreferences(autoCheck, autoDownload, channel); err != nil {
			ui.setModalStatus("", err.Error())
		} else {
			ui.setModalStatus("Update preferences saved.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})
}
