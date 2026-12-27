//go:build desktop_wails

package wailsdesktop

import (
	"net/http"
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/model"
)

func parseNonEmptyLines(raw string) []string {
	lines := strings.Split(raw, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func registerAgentRoutes(mux *http.ServeMux, ctrl runtimeController, ui *uiState) {
	mux.HandleFunc("POST /actions/filter/agent", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		agent := strings.ToLower(strings.TrimSpace(r.FormValue("agent")))
		ui.mu.Lock()
		ui.agentFilter = agent
		ui.filterOpen = false
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/agents/select", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		agentID := strings.ToLower(strings.TrimSpace(r.FormValue("agentId")))
		if agentID == "" {
			agentID = controller.ProtonmanAgentID
		}
		ctrl.SetSelectedAgent(agentID)
		ui.mu.Lock()
		ui.composerMenu = ""
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/agents/toggle", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		agentID := strings.ToLower(strings.TrimSpace(r.FormValue("agentId")))
		enabled := r.FormValue("enabled") == "true"
		if err := ctrl.SetAgentEnabled(agentID, enabled); err != nil {
			ui.setModalStatus("", err.Error())
		} else if enabled {
			ui.setModalStatus("Agent enabled.", "")
		} else {
			ui.setModalStatus("Agent disabled.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/agents/connect", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		agentID := strings.ToLower(strings.TrimSpace(r.FormValue("agentId")))
		if err := ctrl.ConnectAgent(agentID); err != nil {
			ui.setModalStatus("", err.Error())
		} else {
			ui.setModalStatus("Starting agent…", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/agents/disconnect", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		agentID := strings.ToLower(strings.TrimSpace(r.FormValue("agentId")))
		if err := ctrl.DisconnectAgent(agentID); err != nil {
			ui.setModalStatus("", err.Error())
		} else {
			ui.setModalStatus("Agent disconnected.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/agents/recheck", func(w http.ResponseWriter, r *http.Request) {
		ctrl.RecheckAgents()
		ui.setModalStatus("Checked installed CLI agents.", "")
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/agents/save", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		rawArgs := r.FormValue("args")
		rawEnv := r.FormValue("env")
		cfg := preferences.ACPAgentConfig{
			ID:                  strings.ToLower(strings.TrimSpace(r.FormValue("id"))),
			DisplayName:         strings.TrimSpace(r.FormValue("displayName")),
			Command:             strings.TrimSpace(r.FormValue("command")),
			Args:                parseNonEmptyLines(rawArgs),
			Env:                 parseNonEmptyLines(rawEnv),
			Enabled:             r.FormValue("enabled") == "true",
			AutoStart:           r.FormValue("autoStart") == "true",
			PreferredAuthMethod: strings.TrimSpace(r.FormValue("preferredAuthMethod")),
		}
		if err := ctrl.SaveAgentConfig(cfg); err != nil {
			ui.mu.Lock()
			ui.formDrafts.Agent = &model.AgentDraft{
				ID:          cfg.ID,
				DisplayName: cfg.DisplayName,
				Command:     cfg.Command,
				Args:        rawArgs,
				Env:         rawEnv,
				AutoStart:   cfg.AutoStart,
			}
			ui.mu.Unlock()
			ui.setModalStatus("", err.Error())
		} else {
			ui.clearSettingsDetail()
			ui.setModalStatus("Agent saved.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/agents/reset", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		agentID := strings.ToLower(strings.TrimSpace(r.FormValue("id")))
		if err := ctrl.ResetOrDeleteAgent(agentID); err != nil {
			ui.setModalStatus("", err.Error())
		} else {
			ui.clearSettingsDetail()
			ui.setModalStatus("Agent reset.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/agents/auth", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		agentID := strings.ToLower(strings.TrimSpace(r.FormValue("agentId")))
		methodID := strings.TrimSpace(r.FormValue("methodId"))
		remember := r.FormValue("remember") == "true"
		if agentID == "" {
			agentID = controller.ProtonmanAgentID
		}
		if methodID == "" {
			ui.setModalStatus("", "Select a sign-in method first.")
		} else {
			ui.setModalStatus("", "")
			ui.setAuthBusyMethod(agentID, methodID)
			ctrl.AuthenticateAgent(agentID, methodID, remember)
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/agents/auth-refresh", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		agentID := strings.ToLower(strings.TrimSpace(r.FormValue("agentId")))
		if agentID == "" {
			agentID = controller.ProtonmanAgentID
		}
		ui.setModalStatus("", "")
		ctrl.RefreshAgentAuthStatus(agentID)
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/agents/auth-dismiss", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		agentID := strings.ToLower(strings.TrimSpace(r.FormValue("agentId")))
		ctrl.DismissAgentAuthPrompt(agentID)
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/agents/logout", func(w http.ResponseWriter, r *http.Request) {
		if !parseFormOrBadRequest(w, r) {
			return
		}
		agentID := strings.ToLower(strings.TrimSpace(r.FormValue("agentId")))
		if agentID == "" {
			agentID = controller.ProtonmanAgentID
		}
		ui.setModalStatus("", "")
		ctrl.LogoutAgent(agentID)
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})
}
