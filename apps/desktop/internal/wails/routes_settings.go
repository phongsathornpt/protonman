//go:build desktop_wails

package wailsdesktop

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/model"
)

const asyncOpTimeout = 5 * time.Second

func (u *uiState) setModalStatus(notice, errMsg string) {
	u.mu.Lock()
	u.modalNotice = notice
	u.modalError = errMsg
	u.mu.Unlock()
}

func (u *uiState) clearSettingsDetail() {
	u.mu.Lock()
	u.clearSettingsDetailLocked()
	u.mu.Unlock()
}

func waitAsyncErr(start func(done func(error))) (error, bool) {
	ch := make(chan error, 1)
	start(func(err error) {
		select {
		case ch <- err:
		default:
		}
	})
	timer := time.NewTimer(asyncOpTimeout)
	defer timer.Stop()
	select {
	case err := <-ch:
		return err, true
	case <-timer.C:
		return nil, false
	}
}

// parseMCPArgsJSON accepts either a JSON array (API compat) or newline-separated arguments.
func parseMCPArgsJSON(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "[]"
	}
	if strings.HasPrefix(raw, "[") {
		return raw
	}
	lines := strings.Split(raw, "\n")
	args := make([]string, 0, len(lines))
	for _, line := range lines {
		if v := strings.TrimSpace(line); v != "" {
			args = append(args, v)
		}
	}
	b, err := json.Marshal(args)
	if err != nil {
		return "[]"
	}
	return string(b)
}

// parseMCPEnvJSON accepts either a JSON object (API compat) or newline-separated env names / KEY=VAL lines.
func parseMCPEnvJSON(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "{}"
	}
	if strings.HasPrefix(raw, "{") {
		return raw
	}
	env := make(map[string]string)
	for _, line := range strings.Split(raw, "\n") {
		v := strings.TrimSpace(line)
		if v == "" {
			continue
		}
		if k, val, ok := strings.Cut(v, "="); ok {
			if kk := strings.TrimSpace(k); kk != "" {
				env[kk] = strings.TrimSpace(val)
			}
		} else {
			env[v] = ""
		}
	}
	b, err := json.Marshal(env)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func registerSettingsRoutes(mux *http.ServeMux, ctrl runtimeController, ui *uiState) {
	mux.HandleFunc("GET /modals/settings/{tab}", func(w http.ResponseWriter, r *http.Request) {
		tab := normalizeSettingsTab(r.PathValue("tab"))
		sub := r.URL.Query().Get("sub")
		authAgent := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("agent")))
		if tab == "profiles" {
			tab = "agents"
			sub = "profiles"
		}
		ui.mu.Lock()
		ui.modal = "settings"
		ui.settingsTab = tab
		if tab == "permissions" && sub != "" {
			ui.permSubTab = normalizePermSubTab(sub)
		}
		if tab == "agents" && sub != "" {
			ui.agentsSubTab = normalizeAgentsSubTab(sub)
		}
		effectiveAgentsSub := normalizeAgentsSubTab(ui.agentsSubTab)
		if tab == "auth" && authAgent != "" {
			ui.authAgentID = authAgent
		}
		effectiveAuthAgent := ui.authAgentID
		ui.clearSettingsDetailLocked()
		ui.modalNotice = ""
		ui.modalError = ""
		ui.remotePicker = nil
		ui.imageID = ""
		ui.closePopoversLocked()
		ui.mu.Unlock()
		switch tab {
		case "agents":
			if effectiveAgentsSub == "profiles" {
				ctrl.RefreshProfileSettingsAsync()
				if len(ctrl.Snapshot().Providers) == 0 {
					ctrl.RefreshProvidersAsync()
				}
			} else {
				ctrl.RecheckAgents()
			}
		case "auth":
			if effectiveAuthAgent != "" && effectiveAuthAgent != controller.ProtonmanAgentID {
				ctrl.RefreshAgentAuthStatus(effectiveAuthAgent)
			} else {
				ctrl.RefreshAuthStatus()
			}
		case "providers":
			ctrl.RefreshProvidersAsync()
		case "permissions":
			ctrl.RefreshPermissionSettingsAsync()
		case "remote":
			hosts := buildSSHConfigHostViews(ctrl.ListSSHConfigHosts())
			ui.mu.Lock()
			ui.sshConfigHosts = hosts
			ui.mu.Unlock()
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("GET /modals/settings/{tab}/detail", func(w http.ResponseWriter, r *http.Request) {
		tab := normalizeSettingsTab(r.PathValue("tab"))
		mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		preset := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("preset")))
		if mode != "new" && mode != "edit" {
			if id != "" {
				mode = "edit"
			} else {
				mode = "new"
			}
		}
		var sshConfigHosts []model.SSHConfigHostView
		if tab == "remote" {
			sshConfigHosts = buildSSHConfigHostViews(ctrl.ListSSHConfigHosts())
		}
		ui.mu.Lock()
		ui.modal = "settings"
		ui.settingsTab = tab
		ui.settingsDetailKind = mode
		ui.settingsDetailID = id
		ui.settingsPreset = preset
		if tab == "remote" {
			ui.sshConfigHosts = sshConfigHosts
		}
		ui.modalNotice = ""
		ui.modalError = ""
		ui.remotePicker = nil
		ui.imageID = ""
		ui.closePopoversLocked()
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /modals/settings/{tab}/list", func(w http.ResponseWriter, r *http.Request) {
		tab := normalizeSettingsTab(r.PathValue("tab"))
		ui.mu.Lock()
		ui.modal = "settings"
		ui.settingsTab = tab
		ui.clearSettingsDetailLocked()
		ui.modalNotice = ""
		ui.modalError = ""
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /modals/close", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.modal = ""
		ui.modalProjectID = ""
		ui.clearSettingsDetailLocked()
		ui.modalNotice = ""
		ui.modalError = ""
		ui.remotePicker = nil
		ui.imageID = ""
		ui.imageZoom = 100
		ui.imageRotate = 0
		ui.mu.Unlock()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	// --- Auth ---
	mux.HandleFunc("POST /actions/auth/refresh", func(w http.ResponseWriter, r *http.Request) {
		ui.setModalStatus("", "")
		ctrl.RefreshAuthStatus()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/auth/login", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		methodID := strings.TrimSpace(r.FormValue("methodId"))
		if methodID != "" {
			ui.setModalStatus("", "")
			ui.setAuthBusyMethod(controller.ProtonmanAgentID, methodID)
			ctrl.Authenticate(methodID)
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		ui.setModalStatus("", "")
		ctrl.Logout()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	// --- Model Providers ---
	mux.HandleFunc("POST /actions/settings/provider/refresh", func(w http.ResponseWriter, r *http.Request) {
		ui.setModalStatus("Refreshing providers…", "")
		ctrl.RefreshProvidersAsync()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/settings/provider", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		params := controller.ProvidersSaveParams{
			ProviderName: strings.TrimSpace(r.FormValue("providerName")),
			ProviderType: strings.TrimSpace(r.FormValue("providerType")),
			BaseURL:      strings.TrimSpace(r.FormValue("baseURL")),
			APIKey:       strings.TrimSpace(r.FormValue("apiKey")),
			DefaultModel: strings.TrimSpace(r.FormValue("defaultModel")),
			Activate:     r.FormValue("activate") == "true",
		}
		provDraft := &model.ProviderDraft{
			ProviderName: params.ProviderName,
			ProviderType: params.ProviderType,
			BaseURL:      params.BaseURL,
			DefaultModel: params.DefaultModel,
		}
		if params.ProviderName == "" || params.BaseURL == "" {
			ui.mu.Lock()
			ui.formDrafts.Provider = provDraft
			ui.mu.Unlock()
			ui.setModalStatus("", "Provider name and base URL are required.")
		} else {
			err, done := waitAsyncErr(func(cb func(error)) { ctrl.SaveProvider(params, cb) })
			if err != nil {
				ui.mu.Lock()
				ui.formDrafts.Provider = provDraft
				ui.mu.Unlock()
				ui.setModalStatus("", err.Error())
			} else if done {
				ui.clearSettingsDetail()
				ui.setModalStatus("Provider saved.", "")
			} else {
				ui.clearSettingsDetail()
				ui.setModalStatus("Saving provider…", "")
			}
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/settings/provider/delete", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		name := strings.TrimSpace(r.FormValue("name"))
		if name != "" {
			err, done := waitAsyncErr(func(cb func(error)) { ctrl.DeleteProvider(name, cb) })
			if err != nil {
				ui.setModalStatus("", err.Error())
			} else if done {
				ui.clearSettingsDetail()
				ui.setModalStatus("Provider deleted.", "")
			} else {
				ui.clearSettingsDetail()
				ui.setModalStatus("Deleting provider…", "")
			}
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	// --- MCP Integrations ---
	mux.HandleFunc("POST /actions/settings/mcp", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		name := strings.TrimSpace(r.FormValue("name"))
		command := strings.TrimSpace(r.FormValue("command"))
		rawArgs := r.FormValue("argsJSON")
		rawEnv := r.FormValue("envJSON")
		argsJSON := parseMCPArgsJSON(rawArgs)
		envJSON := parseMCPEnvJSON(rawEnv)
		if name == "" || command == "" {
			ui.mu.Lock()
			ui.formDrafts.MCP = &model.MCPDraft{
				Name:     name,
				Command:  command,
				ArgsJSON: rawArgs,
				EnvJSON:  rawEnv,
			}
			ui.mu.Unlock()
			ui.setModalStatus("", "MCP server name and command are required.")
		} else {
			ctrl.SaveMCPIntegration(name, command, argsJSON, envJSON)
			ui.clearSettingsDetail()
			ui.setModalStatus("MCP server saved.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/settings/mcp/delete", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if name := strings.TrimSpace(r.FormValue("name")); name != "" {
			ctrl.RemoveMCPIntegration(name)
			ui.clearSettingsDetail()
			ui.setModalStatus("MCP server removed.", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/settings/mcp/reconnect", func(w http.ResponseWriter, r *http.Request) {
		ui.setModalStatus("Reconnecting MCP servers…", "")
		ctrl.ReconnectMCP()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	// --- Permissions ---
	mux.HandleFunc("POST /actions/settings/permissions/refresh", func(w http.ResponseWriter, r *http.Request) {
		ui.setModalStatus("Refreshing permission policy…", "")
		ctrl.RefreshPermissionSettingsAsync()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/settings/permissions", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		snap := ctrl.Snapshot()
		next := snap.PermissionSettings
		if mode := strings.TrimSpace(r.FormValue("mode")); mode != "" {
			next.Mode = mode
		}
		if act := strings.TrimSpace(r.FormValue("defaultAction")); act != "" {
			next.DefaultAction = act
		}
		rawPaths := strings.Split(r.FormValue("protectedPaths"), "\n")
		paths := make([]string, 0, len(rawPaths))
		for _, line := range rawPaths {
			if p := strings.TrimSpace(line); p != "" {
				paths = append(paths, p)
			}
		}
		next.ProtectedPaths = paths
		next.Approval = controller.PermissionApprovalSnapshot{
			SessionGrants:          r.FormValue("sessionGrants") == "true",
			InteractiveReview:      r.FormValue("interactiveReview") == "true",
			OutsideWorkspaceWrites: r.FormValue("outsideWorkspaceWrites") == "true",
		}
		err, done := waitAsyncErr(func(cb func(error)) { ctrl.SavePermissionSettingsAsync(next, cb) })
		if err != nil {
			ui.setModalStatus("", err.Error())
		} else if done {
			ui.setModalStatus("Permissions saved.", "")
		} else {
			ui.setModalStatus("Saving permissions…", "")
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	// --- Agent Profiles (UNI / STR / AGI / INT) ---
	mux.HandleFunc("POST /actions/settings/profiles/refresh", func(w http.ResponseWriter, r *http.Request) {
		ui.mu.Lock()
		ui.modal = "settings"
		ui.settingsTab = "agents"
		ui.agentsSubTab = "profiles"
		ui.modalNotice = "Refreshing agent profiles…"
		ui.modalError = ""
		ui.mu.Unlock()
		ctrl.RefreshProfileSettingsAsync()
		renderComponent(w, r, http.StatusOK, views.PartialResponse(ui.buildViewModelNoTimeline(ctrl), false))
	})

	mux.HandleFunc("POST /actions/settings/profiles", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		ui.mu.Lock()
		ui.modal = "settings"
		ui.settingsTab = "agents"
		ui.agentsSubTab = "profiles"
		ui.mu.Unlock()
		snap := ctrl.Snapshot()
		base := controller.EnsureProfileDefaults(snap.ProfileSettings)
		next := controller.ProfileSettingsSnapshot{
			SubagentsEnabled: r.FormValue("subagentsEnabled") == "true",
			Profile:          strings.ToLower(strings.TrimSpace(r.FormValue("profile"))),
			Runtime:          strings.ToLower(strings.TrimSpace(r.FormValue("runtime"))),
			ReasoningEffort:  strings.ToLower(strings.TrimSpace(r.FormValue("reasoningEffort"))),
			Subagents:        make([]controller.SubagentProfileSnapshot, 0, len(base.Subagents)),
		}
		if next.Profile == "" {
			next.Profile = "universal"
		}
		if next.Runtime == "" {
			next.Runtime = controller.ProtonmanAgentID
		}
		if next.ReasoningEffort == "" {
			next.ReasoningEffort = "auto"
		}
		var validationErrs []string
		for _, entry := range base.Subagents {
			entry.Runtime = strings.ToLower(strings.TrimSpace(r.FormValue("runtime_" + entry.Profile)))
			if entry.Runtime == controller.ProtonmanAgentID {
				entry.Runtime = ""
			}
			entry.Provider = strings.TrimSpace(r.FormValue("provider_" + entry.Profile))
			entry.Model = strings.TrimSpace(r.FormValue("model_" + entry.Profile))
			entry.ReasoningEffort = strings.ToLower(strings.TrimSpace(r.FormValue("reasoning_" + entry.Profile)))
			if entry.ReasoningEffort == "" {
				entry.ReasoningEffort = "auto"
			}
			if entry.Runtime != "" {
				entry.Provider = ""
				entry.Model = ""
			} else if (entry.Provider == "") != (entry.Model == "") {
				validationErrs = append(validationErrs, entry.Profile+": set both provider and model, or leave both blank to inherit Universal")
			}
			next.Subagents = append(next.Subagents, entry)
		}
		preserveDraft := false
		if len(validationErrs) > 0 {
			preserveDraft = true
			ui.setModalStatus("", "Subagent profile "+strings.Join(validationErrs, " · ")+".")
		} else {
			err, done := waitAsyncErr(func(cb func(error)) { ctrl.SaveProfileSettingsAsync(next, cb) })
			if err != nil {
				preserveDraft = true
				ui.setModalStatus("", err.Error())
			} else if done {
				ui.setModalStatus("Profiles saved.", "")
			} else {
				ui.setModalStatus("Saving profiles…", "")
			}
		}
		vm := ui.buildViewModelNoTimeline(ctrl)
		if preserveDraft {
			draftSnap := ctrl.Snapshot()
			draftSnap.ProfileSettings = next
			draftSnap.ProfileSettingsLoaded = true
			vm.ProfileSettings = buildProfileSettingsView(draftSnap)
		}
		renderComponent(w, r, http.StatusOK, views.PartialResponse(vm, false))
	})
}
