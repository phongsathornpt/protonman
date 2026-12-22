//go:build desktop_wails

package wailsdesktop

import (
	"net/http"
	"strings"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/controller"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/wails/views"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func registerSessionRoutes(mux *http.ServeMux, ctrl runtimeController, ui *uiState) {
	mux.HandleFunc("POST /actions/session/pin", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		agentID := strings.TrimSpace(r.FormValue("agentId"))
		sessID := strings.TrimSpace(r.FormValue("sessionId"))
		if sessID != "" {
			ctrl.TogglePinSession(sessID, agentID)
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), false))
	})

	mux.HandleFunc("POST /actions/session/select", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		hostID := strings.TrimSpace(r.FormValue("hostId"))
		projID := strings.TrimSpace(r.FormValue("projectId"))
		sessID := strings.TrimSpace(r.FormValue("sessionId"))
		ui.mu.Lock()
		if hostID != "" {
			ui.hostID = hostID
		}
		if projID != "" {
			ui.expandedProjID = projID
		}
		ui.view = "session"
		ui.closePopoversLocked()
		ui.searchOpen = false
		ui.query = ""
		ui.timelineLimit = defaultTimelinePageSize
		ui.mu.Unlock()
		ctrl.SelectSessionForAgent(hostID, sessID)
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), true))
	})

	mux.HandleFunc("POST /actions/session/new", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.view = "session"
		ui.closePopoversLocked()
		ui.timelineLimit = defaultTimelinePageSize
		ui.mu.Unlock()
		ctrl.NewSession()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModel(ctrl), true))
	})

	mux.HandleFunc("POST /actions/prompt/send", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		text := strings.TrimSpace(r.FormValue("prompt"))
		if text != "" {
			ctrl.SendExpandedPrompt(controller.ExpandedPrompt{
				DisplayText: text,
				TurnPrompt:  text,
			})
		}
		renderComponent(w, r, http.StatusOK, views.SyncResponse(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("POST /actions/prompt/cancel", func(w http.ResponseWriter, r *http.Request) {
		ctrl.CancelPrompt()
		renderComponent(w, r, http.StatusOK, views.SyncResponse(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("POST /actions/permission", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		reqID := strings.TrimSpace(r.FormValue("requestId"))
		optID := strings.TrimSpace(r.FormValue("optionId"))
		if reqID != "" && optID != "" {
			ctrl.ResolvePermission(reqID, optID)
		}
		renderComponent(w, r, http.StatusOK, views.SyncResponse(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("POST /actions/question", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		reqID := strings.TrimSpace(r.FormValue("requestId"))
		status := strings.ToLower(strings.TrimSpace(r.FormValue("status")))
		if reqID != "" {
			if status == "declined" {
				ctrl.ResolveQuestion(reqID, desktopstate.QuestionResponse{Status: "declined"})
			} else if answer := strings.TrimSpace(r.FormValue("answer")); answer != "" {
				ctrl.ResolveQuestion(reqID, desktopstate.QuestionResponse{Status: "answered", Answer: answer})
			}
		}
		renderComponent(w, r, http.StatusOK, views.SyncResponse(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("POST /actions/runtime/model", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		raw := strings.TrimSpace(r.FormValue("model"))
		if raw != "" {
			provider, modelName, found := strings.Cut(raw, "|")
			if !found {
				provider, modelName = "", raw
			}
			ctrl.SetRuntimeModel(strings.TrimSpace(provider), strings.TrimSpace(modelName))
		}
		renderComponent(w, r, http.StatusOK, views.SyncResponse(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("POST /actions/runtime/reasoning", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if val := strings.TrimSpace(r.FormValue("reasoning")); val != "" {
			ctrl.SetRuntimeReasoning(val)
		}
		renderComponent(w, r, http.StatusOK, views.SyncResponse(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("POST /actions/runtime/permission-mode", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if mode := strings.TrimSpace(r.FormValue("mode")); mode != "" {
			ctrl.SetRuntimePermissionMode(mode)
		}
		renderComponent(w, r, http.StatusOK, views.SyncResponse(ui.buildViewModel(ctrl)))
	})

	mux.HandleFunc("POST /actions/timeline/more", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.timelineLimit = min(maxTimelinePageSize, ui.timelineLimit+defaultTimelinePageSize)
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.SyncResponse(ui.buildViewModel(ctrl)))
	})
}
