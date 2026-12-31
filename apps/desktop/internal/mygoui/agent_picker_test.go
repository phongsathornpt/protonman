//go:build desktop_mygo

package mygoui

import (
	"bytes"
	"errors"
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

type recordingAgentController struct {
	*fakeController
	selectedAgents []string
	connectedIDs   []string
	newSessCalls   []struct{ projectID, agentID string }
	connectErr     error
	autoCreate     bool
	setStateOnSel  string
}

func (r *recordingAgentController) SetSelectedAgent(id string) {
	r.mu.Lock()
	r.selectedAgents = append(r.selectedAgents, id)
	if r.setStateOnSel != "" {
		for i := range r.snap.CLIAgents {
			if r.snap.CLIAgents[i].ID == id {
				r.snap.CLIAgents[i].State = r.setStateOnSel
			}
		}
	}
	r.mu.Unlock()
}

func (r *recordingAgentController) ConnectAgent(id string) error {
	r.mu.Lock()
	r.connectedIDs = append(r.connectedIDs, id)
	err := r.connectErr
	r.mu.Unlock()
	return err
}

func (r *recordingAgentController) NewSessionInProject(projectID, agentID string) {
	r.mu.Lock()
	r.newSessCalls = append(r.newSessCalls, struct{ projectID, agentID string }{projectID, agentID})
	if r.autoCreate {
		newID := agentID + "-sess-2"
		ws := ""
		if len(r.snap.State.Sessions) > 0 {
			ws = r.snap.State.Sessions[0].Workspace
		}
		r.snap.State.Sessions = append(r.snap.State.Sessions, desktopstate.SessionState{
			ID:        newID,
			AgentID:   agentID,
			ProjectID: projectID,
			Workspace: ws,
			Title:     "New " + agentID,
			Status:    desktopstate.TaskIdle,
		})
		r.snap.State.ActiveSessionID = newID
		r.snap.State.ActiveAgentID = agentID
		r.snap.State.ActiveProjectID = projectID
	}
	r.mu.Unlock()
}

func newAgentSwitchFixture(t *testing.T, agyState string) (*recordingAgentController, *appStore) {
	t.Helper()
	ws := t.TempDir()
	base := newFakeController(ws)
	base.snap.CLIAgents = []controller.CLIAgentSnapshot{
		{
			ID:          controller.ProtonmanAgentID,
			DisplayName: "Protonman",
			Enabled:     true,
			Installed:   true,
			State:       "connected",
		},
		{
			ID:          controller.AntigravityAgentID,
			DisplayName: "Antigravity",
			Enabled:     true,
			Installed:   true,
			State:       agyState,
		},
		{
			ID:          "claude",
			DisplayName: "Claude Code",
			Enabled:     false,
			Installed:   true,
			State:       "idle",
		},
		{
			ID:          "ssh:staging",
			DisplayName: "Staging SSH",
			Enabled:     true,
			Installed:   true,
			State:       "connected",
		},
	}
	base.snap.ActiveProvider = "anthropic"
	base.snap.ActiveModel = "claude-sonnet-4"
	base.snap.State.Sessions[0].Runtime.Provider = "anthropic"
	base.snap.State.Sessions[0].Runtime.Model = "claude-sonnet-4"
	base.snap.State.Sessions[0].AvailableModels = []string{
		"anthropic/claude-sonnet-4",
		"openai/gpt-5",
	}
	rc := &recordingAgentController{fakeController: base, autoCreate: true}
	st := newAppStore(rc, "mocha", nil)
	st.activeView.Set("session")
	st.syncNow()
	return rc, st
}

func TestBuildComposerAgentOptionsFiltersSSHAndGroupsEnabled(t *testing.T) {
	items := []model.AgentView{
		{ID: "protonman", DisplayName: "Protonman", Enabled: true},
		{ID: "antigravity", DisplayName: "Antigravity", Enabled: true},
		{ID: "claude", DisplayName: "Claude Code", Enabled: false},
		{ID: "ssh:prod", DisplayName: "Prod", Enabled: true},
		{ID: "codex", DisplayName: "Codex", Enabled: false},
	}
	sel, unavail := buildComposerAgentOptions(items, "codex")
	if len(sel) != 3 || sel[0].ID != "protonman" || sel[1].ID != "antigravity" || sel[2].ID != "codex" {
		t.Fatalf("unexpected selectable agents: %+v", sel)
	}
	if len(unavail) != 1 || unavail[0].ID != "claude" {
		t.Fatalf("unexpected unavailable agents: %+v", unavail)
	}
}

func TestComposerAgentPickerSwitchesProtonmanToAntigravityAndCarriesDraft(t *testing.T) {
	rc, st := newAgentSwitchFixture(t, "connected")
	imgPath := makeDistinctTestPNG(t, "carry.png", 99)
	st.composerText.Set("Review this patch")
	st.requestedSubagents.Set([]string{"strength"})
	st.addDraftAttachmentPaths([]string{imgPath})
	st.syncNow()

	tt := ui.NewTester(func() {
		applyWindowTheme(ui.Current(), "mocha")
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(st.tokens.Get().Surface), style.Justify(style.End)).Children(func() {
			renderComposer(st)
		})
	}, 960, 440)
	tt.SetScale(2)
	tt.Frame()

	// Open ACP agent picker popover.
	if err := tt.Click("Agent: Protonman"); err != nil {
		t.Fatalf("click agent trigger: %v", err)
	}
	tt.Frame()
	if !st.agentPickerOpen.Peek() {
		t.Fatal("expected agent picker popover open")
	}
	if !tt.HasText("ACP AGENT") || !tt.HasText("Antigravity") || !tt.HasText("OTHER AGENTS") || !tt.HasText("Manage agents…") {
		t.Fatalf("missing expected popover items: %v", tt.Texts())
	}
	if tt.HasText("Staging SSH") {
		t.Fatalf("remote SSH host must not appear in local ACP picker: %v", tt.Texts())
	}

	if out := os.Getenv("PROTONMAN_CAPTURE_AGENT_PICKER"); out != "" {
		img := tt.Image()
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// Switch from Protonman to Antigravity.
	if err := tt.Click("Antigravity"); err != nil {
		t.Fatalf("click Antigravity: %v", err)
	}
	tt.Frame()

	if st.agentPickerOpen.Peek() {
		t.Fatal("expected agent picker closed after selection")
	}
	if len(rc.selectedAgents) != 1 || rc.selectedAgents[0] != controller.AntigravityAgentID {
		t.Fatalf("expected SetSelectedAgent(antigravity), got %v", rc.selectedAgents)
	}
	if len(rc.newSessCalls) != 1 || rc.newSessCalls[0].agentID != controller.AntigravityAgentID {
		t.Fatalf("expected NewSessionInProject(antigravity), got %+v", rc.newSessCalls)
	}
	if got := st.composerText.Peek(); got != "Review this patch" {
		t.Fatalf("expected draft text carried over, got %q", got)
	}
	if subs := st.requestedSubagents.Peek(); len(subs) != 1 || subs[0] != "strength" {
		t.Fatalf("expected subagent chip carried over, got %v", subs)
	}
	newKey := st.activeDraftKey(rc.Snapshot())
	st.mu.Lock()
	movedAtts := len(st.draftAttachmentsBySession[newKey])
	oldAtts := len(st.draftAttachmentsBySession["protonman::session-1"])
	st.mu.Unlock()
	if movedAtts != 1 || oldAtts != 0 {
		t.Fatalf("expected draft attachment moved to %s (moved=%d old=%d)", newKey, movedAtts, oldAtts)
	}
	if vm := st.vm.Peek(); vm.ActiveAgent == nil || vm.ActiveAgent.ID != controller.AntigravityAgentID {
		t.Fatalf("expected active agent antigravity, got %+v", vm.ActiveAgent)
	}
}

func TestComposerAgentPickerWaitsForIdleAgentConnection(t *testing.T) {
	rc, st := newAgentSwitchFixture(t, "idle")
	st.composerText.Set("Draft before connect")
	st.syncNow()

	agy := model.FindAgent(st.vm.Peek().Agents, controller.AntigravityAgentID)
	if agy == nil {
		t.Fatal("missing antigravity in fixture")
	}
	switchComposerAgent(st, *agy)

	if st.pendingAgentSwitchSig.Peek() != controller.AntigravityAgentID {
		t.Fatalf("expected pending switch to antigravity, got %q", st.pendingAgentSwitchSig.Peek())
	}
	if len(rc.newSessCalls) != 0 {
		t.Fatalf("must not create session before agent connects: %+v", rc.newSessCalls)
	}

	// Simulate user typing while Antigravity is starting.
	st.composerText.Set("Draft before connect + more")

	// Simulate Antigravity transitioning to connected.
	rc.mu.Lock()
	rc.snap.CLIAgents[1].State = "connected"
	rc.mu.Unlock()
	st.syncNow()

	if st.pendingAgentSwitchSig.Peek() != "" {
		t.Fatalf("expected pending switch cleared, got %q", st.pendingAgentSwitchSig.Peek())
	}
	if len(rc.newSessCalls) != 1 || rc.newSessCalls[0].agentID != controller.AntigravityAgentID {
		t.Fatalf("expected deferred NewSessionInProject(antigravity), got %+v", rc.newSessCalls)
	}
	if got := st.composerText.Peek(); got != "Draft before connect + more" {
		t.Fatalf("expected live draft preserved across deferred connect, got %q", got)
	}
}

func TestComposerAgentPickerFailedRetryAndDisabledAgent(t *testing.T) {
	rc, st := newAgentSwitchFixture(t, "failed")
	rc.connectErr = errors.New("boom")

	agy := model.FindAgent(st.vm.Peek().Agents, controller.AntigravityAgentID)
	switchComposerAgent(st, *agy)
	if len(rc.connectedIDs) != 1 || rc.connectedIDs[0] != controller.AntigravityAgentID {
		t.Fatalf("expected ConnectAgent retry on failed agent, got %v", rc.connectedIDs)
	}
	if st.pendingAgentSwitchSig.Peek() != "" {
		t.Fatalf("expected pending switch cleared after connect error, got %q", st.pendingAgentSwitchSig.Peek())
	}

	// Clicking disabled agent opens Settings -> Agents detail without switching.
	claude := model.FindAgent(st.vm.Peek().Agents, "claude")
	switchComposerAgent(st, *claude)
	if st.modal.Peek() != "settings" || st.settingsTab.Peek() != "agents" || st.settingsDetailID.Peek() != "claude" {
		t.Fatalf("expected Settings->Agents detail for claude, got modal=%q tab=%q detail=%q", st.modal.Peek(), st.settingsTab.Peek(), st.settingsDetailID.Peek())
	}
	if len(rc.newSessCalls) != 0 {
		t.Fatalf("must not create session for disabled agent: %+v", rc.newSessCalls)
	}
}

func TestComposerAgentPickerDisabledOnRemoteSSHSession(t *testing.T) {
	rc, st := newAgentSwitchFixture(t, "connected")
	rc.snap.State.Sessions[0].AgentID = "ssh:staging"
	rc.snap.State.ActiveAgentID = "ssh:staging"
	st.syncNow()

	tt := ui.NewTester(func() { renderComposer(st) }, 960, 320)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "Agent: Staging SSH"); !ok {
		t.Fatalf("expected disabled remote agent button, texts=%v", tt.Texts())
	}
	// Clicking must not trigger switching.
	agy := model.FindAgent(st.vm.Peek().Agents, controller.AntigravityAgentID)
	switchComposerAgent(st, *agy)
	if len(rc.newSessCalls) != 0 {
		t.Fatalf("remote session must not switch local ACP agent: %+v", rc.newSessCalls)
	}
}
