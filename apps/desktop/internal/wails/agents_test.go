//go:build desktop_wails

package wailsdesktop

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
)

func TestMultiAgentUIAndRoutes(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.SelectedAgentID = controller.ProtonmanAgentID
	ctrl.snap.CLIAgents = []controller.CLIAgentSnapshot{
		{
			ID:          controller.ProtonmanAgentID,
			DisplayName: "Protonman",
			Kind:        "builtin",
			Transport:   "builtin",
			Installed:   true,
			Enabled:     true,
			AutoStart:   true,
			State:       "connected",
			Status:      "Connected",
		},
		{
			ID:           controller.AntigravityAgentID,
			DisplayName:  "Antigravity",
			Kind:         "cli",
			Transport:    "native",
			Command:      "agy",
			Args:         []string{"acp"},
			ResolvedPath: "/Users/gg/.local/bin/agy",
			Installed:    true,
			Enabled:      true,
			State:        "auth_required",
			Status:       "Sign in needed",
			PendingAuth:  true,
			Version:      "1.6.1",
			AuthMethods: []controller.ACPAuthMethod{
				{ID: "oauth-personal", Name: "Continue with Google"},
				{ID: "gemini-api-key", Name: "Gemini API key"},
			},
		},
		{
			ID:          controller.ClaudeAgentID,
			DisplayName: "Claude Code",
			Kind:        "cli",
			Transport:   "adapter",
			Command:     "claude-agent-acp",
			InstallCmd:  "npm install -g @agentclientprotocol/claude-agent-acp",
			Installed:   false,
			Enabled:     false,
			State:       "missing",
			Status:      "Not installed",
		},
	}

	ui := newUIState("mocha")
	h := newHandler(ctrl, ui)

	// Home renders compact Agents strip + Manage agents link even while SSH host menu is disabled.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	homeBody := rec.Body.String()
	for _, want := range []string{"Manage agents", "Antigravity", "Claude Code", "Sign in needed"} {
		if !strings.Contains(homeBody, want) {
			t.Fatalf("Home missing %q", want)
		}
	}

	// Settings -> Agents lists all agents, switch toggles, and copyable install command for missing adapter.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/agents", nil))
	agentsBody := rec.Body.String()
	for _, want := range []string{
		"Add custom agent",
		"role=\"switch\"",
		"npm install -g @agentclientprotocol/claude-agent-acp",
		"Antigravity",
		"Claude Code",
	} {
		if !strings.Contains(agentsBody, want) {
			t.Fatalf("Agents tab missing %q", want)
		}
	}

	// Agents detail view renders KPI grid and Antigravity's auth methods.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/agents/detail?mode=edit&id=antigravity", nil))
	detailBody := rec.Body.String()
	for _, want := range []string{"1.6.1", "Continue with Google", "Gemini API key", "Auto-start on launch"} {
		if !strings.Contains(detailBody, want) {
			t.Fatalf("Antigravity detail view missing %q", want)
		}
	}

	// Auth tab shows agent pill switcher.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/auth?agent=antigravity", nil))
	if !strings.Contains(rec.Body.String(), "role=\"tablist\"") || !strings.Contains(rec.Body.String(), "Continue with Google") {
		t.Fatal("Auth tab missing agent switcher or Antigravity auth methods")
	}

	// Session view shows inline Auth Recovery Dock when PendingAuth is true.
	ui.mu.Lock()
	ui.view = "session"
	ui.mu.Unlock()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(rec.Body.String(), "auth-dock-antigravity") || !strings.Contains(rec.Body.String(), "Continue with Google") {
		t.Fatal("session view missing inline Auth Recovery Dock for Antigravity")
	}

	// Actions dispatch cleanly.
	postForm(h, "/actions/agents/select", "agentId=antigravity")
	postForm(h, "/actions/agents/toggle", "agentId=claude&enabled=true")
	postForm(h, "/actions/agents/connect", "agentId=antigravity")
	postForm(h, "/actions/agents/auth", "agentId=antigravity&methodId=oauth-personal&remember=true")
	postForm(h, "/actions/agents/auth-dismiss", "agentId=antigravity")
	if len(ctrl.agentActions) < 5 {
		t.Fatalf("agentActions = %#v", ctrl.agentActions)
	}

	// AuthTab shows "managed by agent" instead of "unknown" when connected without auth.status.
	ctrl.snap.CLIAgents[1].State = "connected"
	ctrl.snap.CLIAgents[1].AuthState = ""
	ctrl.snap.CLIAgents[1].AuthStatusSupported = false
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/auth?agent=antigravity", nil))
	if !strings.Contains(rec.Body.String(), "managed by agent") {
		t.Fatal("AuthTab should display 'managed by agent' for connected agent without auth.status")
	}

	// POST /actions/session/new stays on Home and surfaces an error if selected CLI agent is not connected.
	ui.mu.Lock()
	ui.view = "home"
	ui.mu.Unlock()
	ctrl.snap.SelectedAgentID = controller.AntigravityAgentID
	ctrl.snap.CLIAgents[1].State = "starting"
	rec = postForm(h, "/actions/session/new", "")
	ui.mu.Lock()
	view := ui.view
	draftErr := ui.draftErrorBySession[newDraftKey]
	ui.mu.Unlock()
	if view != "home" || !strings.Contains(draftErr, "not connected yet") {
		t.Fatalf("POST /actions/session/new should stay on Home with error; view=%q err=%q", view, draftErr)
	}

	// Reopening GET /modals/settings/auth without ?agent= refreshes the previously selected agent.
	ctrl.mu.Lock()
	ctrl.agentActions = nil
	ctrl.mu.Unlock()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/auth", nil))
	ctrl.mu.Lock()
	actions := append([]string(nil), ctrl.agentActions...)
	ctrl.mu.Unlock()
	if len(actions) != 1 || actions[0] != "auth-refresh:antigravity" {
		t.Fatalf("expected auth tab reopen to refresh antigravity, got %#v", actions)
	}

	// Auth refresh/logout routes do not leave premature or sticky modalNotice banners.
	postForm(h, "/actions/agents/auth-refresh", "agentId=antigravity")
	ui.mu.Lock()
	notice := ui.modalNotice
	ui.mu.Unlock()
	if notice != "" {
		t.Fatalf("auth-refresh set sticky modalNotice: %q", notice)
	}
	postForm(h, "/actions/auth/refresh", "")
	postForm(h, "/actions/auth/logout", "")
	ui.mu.Lock()
	notice = ui.modalNotice
	ui.mu.Unlock()
	if notice != "" {
		t.Fatalf("auth refresh/logout set premature modalNotice: %q", notice)
	}

	// Protonman Refresh button respects AuthStatusSupported and formats not_required cleanly.
	ctrl.snap.AuthStatusSupported = false
	ctrl.snap.AuthState = "not_required"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/auth?agent=protonman", nil))
	protonAuthBody := rec.Body.String()
	if strings.Contains(protonAuthBody, "/actions/auth/refresh") {
		t.Fatal("AuthTab must hide Protonman Refresh button when AuthStatusSupported is false")
	}
	if !strings.Contains(protonAuthBody, "not required") {
		t.Fatal("AuthTab should display 'not required' instead of raw 'not_required'")
	}
}

func TestAuthAnimationAndLiveSync(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.CLIAgents = []controller.CLIAgentSnapshot{
		{ID: "protonman", DisplayName: "Protonman", Enabled: true, Installed: true, State: "connected"},
		{
			ID:          "antigravity",
			DisplayName: "Antigravity",
			Enabled:     true,
			Installed:   true,
			State:       "auth_required",
			AuthState:   "unauthenticated",
			PendingAuth: true,
			AuthMethods: []controller.ACPAuthMethod{
				{ID: "oauth-google", Name: "Google OAuth", Description: "Browser login"},
				{ID: "api-key", Name: "API Key", Description: "Token login"},
			},
		},
	}
	ctrl.snap.Revision = 1
	ui := newUIState("mocha")
	h := newHandler(ctrl, ui)

	// CSS prevents .sb-notice from stretching spinners into ovals and uses a crisp solid spinner ring.
	cssRec := httptest.NewRecorder()
	h.ServeHTTP(cssRec, httptest.NewRequest(http.MethodGet, "/assets/app.css", nil))
	css := cssRec.Body.String()
	for _, want := range []string{
		".sb-notice > span:not(.step-spin):not(.agent-spin):not(.tb-spinner):not(.dot)",
		"flex: 0 0 11px;",
		".btn-ref.primary .agent-spin",
		".btn-ref[aria-busy=\"true\"] { cursor: wait; }",
		".auth-progress-banner",
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("app.css missing %q", want)
		}
	}
	if strings.Contains(css, ".sb-notice span { flex: 1;") {
		t.Fatal("app.css still has .sb-notice span rule that stretches spinners")
	}

	// Open Auth tab on Antigravity and start sign-in with oauth-google.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/auth?agent=antigravity", nil))
	ctrl.snap.CLIAgents[1].AuthBusy = true
	ctrl.snap.CLIAgents[1].AuthProgress = "Signing in with Google OAuth…"
	ctrl.snap.Revision = 2
	rec = postForm(h, "/actions/agents/auth", "agentId=antigravity&methodId=oauth-google&remember=true")
	busyHTML := rec.Body.String()
	for _, want := range []string{
		`id="settings-auth-host"`,
		`id="settings-modal-nav"`,
		`role="status" aria-live="polite"`,
		`aria-busy="true"`,
		`Signing in with Google OAuth…`,
		`Signing in…`,
	} {
		if !strings.Contains(busyHTML, want) {
			t.Fatalf("busy auth HTML missing %q", want)
		}
	}
	if strings.Count(busyHTML, `aria-busy="true"`) != 1 {
		t.Fatalf("expected exactly one busy sign-in button, got %d", strings.Count(busyHTML, `aria-busy="true"`))
	}

	// Finish sign-in in controller and verify /partials/sync updates #settings-auth-host and #settings-modal-nav.
	ctrl.snap.CLIAgents[1].AuthBusy = false
	ctrl.snap.CLIAgents[1].AuthProgress = ""
	ctrl.snap.CLIAgents[1].State = "connected"
	ctrl.snap.CLIAgents[1].AuthState = "authenticated"
	ctrl.snap.CLIAgents[1].PendingAuth = false
	ctrl.snap.Revision = 3
	syncRec := httptest.NewRecorder()
	h.ServeHTTP(syncRec, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	syncHTML := syncRec.Body.String()
	for _, want := range []string{
		`hx-target="#settings-auth-host"`,
		`hx-target="#settings-modal-nav"`,
		`authenticated`,
	} {
		if !strings.Contains(syncHTML, want) {
			t.Fatalf("auth /partials/sync missing %q: %.400s", want, syncHTML)
		}
	}
	if strings.Contains(syncHTML, `aria-busy="true"`) || strings.Contains(syncHTML, `Signing in with Google OAuth…`) {
		t.Fatal("auth /partials/sync kept stale busy state after sign-in finished")
	}

	// Agents -> Configure live-syncs #agent-detail-live without touching #agentDetailForm.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/agents/detail?mode=edit&id=antigravity", nil))
	ctrl.snap.CLIAgents[1].AuthBusy = true
	ctrl.snap.CLIAgents[1].AuthProgress = "Signing in with Google OAuth…"
	ctrl.snap.Revision = 4
	detailSync := httptest.NewRecorder()
	h.ServeHTTP(detailSync, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	detailHTML := detailSync.Body.String()
	if !strings.Contains(detailHTML, `hx-target="#agent-detail-live"`) {
		t.Fatalf("agent detail /partials/sync missing #agent-detail-live: %.400s", detailHTML)
	}
	if strings.Contains(detailHTML, `id="agentDetailForm"`) {
		t.Fatal("agent detail /partials/sync must not morph #agentDetailForm")
	}

	// Agents -> Runtimes live-syncs #agents-panel-runtimes.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/agents?sub=runtimes", nil))
	ctrl.snap.CLIAgents[1].State = "starting"
	ctrl.snap.Revision = 5
	rtSync := httptest.NewRecorder()
	h.ServeHTTP(rtSync, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	if !strings.Contains(rtSync.Body.String(), `hx-target="#agents-panel-runtimes"`) {
		t.Fatalf("agents runtimes /partials/sync missing #agents-panel-runtimes")
	}
}
