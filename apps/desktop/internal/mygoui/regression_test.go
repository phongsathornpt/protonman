//go:build desktop_mygo

package mygoui

import (
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

func TestProjectSettingsModalFlows(t *testing.T) {
	primaryDir := t.TempDir()
	roDir := t.TempDir()
	extraDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(primaryDir, "go.mod"), []byte("module example.com/test\n"), 0o600)

	base := newFakeController(primaryDir)
	base.snap.State.Projects = []desktopstate.ProjectState{
		{
			ID:             "ws-multi",
			WorkspaceKey:   "ws-multi",
			Name:           "proton-multi",
			DefaultAgentID: controller.ProtonmanAgentID,
			Folders: []desktopstate.ProjectFolder{
				{Path: primaryDir, Label: "Core", Primary: true, Access: userstores.FolderAccessReadWrite, Available: true},
				{Path: roDir, Label: "Docs", Primary: false, Access: userstores.FolderAccessReadOnly, Available: true},
			},
			AgentIDs: []string{controller.ProtonmanAgentID},
		},
	}
	rc := &recordingController{fakeController: base}

	st := newAppStore(rc, "mocha", nil)
	st.pickFolders = func() ([]string, error) { return nil, nil }
	tt := ui.NewTester(func() { renderShell(st) }, 1200, 720)
	st.openProjectModal("ws-multi")
	tt.Frame()

	waitFrames := func(cond func() bool) {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			if cond() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}

	// 1. Existing read_only access and custom labels are preserved on Save.
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("save initial: %v", err)
	}
	waitFrames(func() bool {
		rc.mu.Lock()
		defer rc.mu.Unlock()
		return len(rc.savedProjects) == 1
	})
	rc.mu.Lock()
	firstSaves := len(rc.savedProjects)
	var saved userstores.ProjectWorkspaceSettings
	if firstSaves > 0 {
		saved = rc.savedProjects[0]
	}
	rc.mu.Unlock()
	if firstSaves != 1 {
		t.Fatalf("expected 1 save, got %d", firstSaves)
	}
	if len(saved.Folders) != 2 {
		t.Fatalf("expected 2 folders, got %+v", saved.Folders)
	}
	if saved.Folders[0].Label != "Core" || !saved.Folders[0].Primary || saved.Folders[0].Access != userstores.FolderAccessReadWrite {
		t.Fatalf("unexpected primary folder: %+v", saved.Folders[0])
	}
	if saved.Folders[1].Label != "Docs" || saved.Folders[1].Primary || saved.Folders[1].Access != userstores.FolderAccessReadOnly {
		t.Fatalf("read_only folder was not preserved: %+v", saved.Folders[1])
	}

	// 2. Reject pending un-added path on Save instead of silently dropping it.
	st.projNewFolderPath.Set(extraDir)
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("save with pending folder: %v", err)
	}
	waitFrames(func() bool {
		rc.mu.Lock()
		defer rc.mu.Unlock()
		return len(rc.savedProjects) == 1
	})
	rc.mu.Lock()
	savesAfterFirst := len(rc.savedProjects)
	rc.mu.Unlock()
	if savesAfterFirst != 1 || st.modalError.Peek() == "" {
		t.Fatalf("expected Save to block on pending path, saves=%d err=%q", savesAfterFirst, st.modalError.Peek())
	}

	// 3. Add folder, then promote it to primary and save.
	if err := tt.Click("Add"); err != nil {
		t.Fatalf("click Add: %v", err)
	}
	if len(st.projFolders) != 3 {
		t.Fatalf("expected 3 folders after Add, got %d", len(st.projFolders))
	}
	st.projFolders[2].Primary = true
	st.projFolders[0].Primary = false
	st.projRev.Update(func(n int) int { return n + 1 })
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("save after Add: %v", err)
	}
	waitFrames(func() bool {
		rc.mu.Lock()
		defer rc.mu.Unlock()
		return len(rc.savedProjects) == 2
	})
	rc.mu.Lock()
	savedSnapshot := append([]userstores.ProjectWorkspaceSettings(nil), rc.savedProjects...)
	rc.mu.Unlock()
	if len(savedSnapshot) != 2 || !savedSnapshot[1].Folders[2].Primary {
		t.Fatalf("expected promoted third folder primary, got %+v", savedSnapshot)
	}

	// 4. Inline remove confirmation prevents accidental one-click delete.
	if err := tt.Click("Remove project"); err != nil {
		t.Fatalf("click Remove project: %v", err)
	}
	if len(rc.removedProjects) != 0 || st.confirmRemoveProj.Peek() != "ws-multi" {
		t.Fatalf("expected confirmation state, removed=%v confirm=%q", rc.removedProjects, st.confirmRemoveProj.Peek())
	}
	tt.Frame()
	if err := tt.Click("Keep"); err != nil {
		t.Fatalf("click Keep: %v", err)
	}
	if st.confirmRemoveProj.Peek() != "" || len(rc.removedProjects) != 0 {
		t.Fatalf("expected Keep to cancel removal")
	}
	tt.Frame()
	if err := tt.Click("Remove project"); err != nil {
		t.Fatalf("click Remove project 2: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Confirm remove"); err != nil {
		t.Fatalf("click Confirm remove: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		rc.mu.Lock()
		n := len(rc.removedProjects)
		var first string
		if n > 0 {
			first = rc.removedProjects[0]
		}
		rc.mu.Unlock()
		if n == 1 && first == "ws-multi" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	rc.mu.Lock()
	gotRemoved := append([]string(nil), rc.removedProjects...)
	rc.mu.Unlock()
	if len(gotRemoved) != 1 || gotRemoved[0] != "ws-multi" {
		t.Fatalf("expected RemoveProject(ws-multi), got %v", gotRemoved)
	}
}

func TestSettingsInlineDeleteConfirmations(t *testing.T) {
	base := newFakeController(t.TempDir())
	base.snap.State.Integrations = []desktopstate.MCPIntegrationState{
		{Name: "github", Command: "npx", Args: []string{"-y", "gh"}},
	}
	base.snap.Providers = []desktopstate.ProviderState{
		{ID: "protonman", Name: "Protonman", Protocol: "openai", BaseURL: "https://api.example.com/v1", DefaultModel: "coding", IsActive: true},
	}
	base.snap.CLIAgents = []controller.CLIAgentSnapshot{
		{ID: "claude", DisplayName: "Claude Code", Kind: "cli", Transport: "adapter", Installed: true, Enabled: true, State: "idle"},
	}
	rc := &recordingController{fakeController: base}
	st := newAppStore(rc, "mocha", nil)
	tt := ui.NewTester(func() { renderShell(st) }, 1200, 720)

	// Custom agent reset requires inline confirmation.
	st.openSettings("agents")
	st.agentsSubTab.Set("runtimes")
	st.settingsDetailKind.Set("agent")
	st.settingsDetailID.Set("claude")
	tt.Frame()
	if err := tt.Click("Reset to defaults"); err != nil {
		t.Fatalf("click Reset to defaults: %v", err)
	}
	if st.confirmDeleteAgent.Peek() != "claude" {
		t.Fatalf("expected confirmDeleteAgent=claude, got %q", st.confirmDeleteAgent.Peek())
	}
	tt.Frame()
	if err := tt.Click("Keep"); err != nil {
		t.Fatalf("click agent Keep: %v", err)
	}
	if st.confirmDeleteAgent.Peek() != "" {
		t.Fatalf("expected agent Keep to clear confirm")
	}
}

func TestCommandPaletteAndShortcuts(t *testing.T) {
	fc := newFakeController(t.TempDir())
	st := newAppStore(fc, "mocha", nil)
	tt := ui.NewTester(func() { renderShell(st) }, 1200, 720)
	st.syncNow()
	tt.Frame()

	// Cmd+K opens command palette; Esc closes it (ui.Dialog traps outside shortcuts while open).
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if !st.cmdPalette.Open.Peek() {
		t.Fatal("expected Cmd+K to open command palette")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if st.cmdPalette.Open.Peek() {
		t.Fatal("expected Esc to close command palette")
	}

	// Cmd+K yields to focused Ghostty terminal.
	st.rightBarOpen.Set(true)
	st.rightBarTab.Set("terminal")
	st.termFocused.Set(true)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if st.cmdPalette.Open.Peek() {
		t.Fatal("Cmd+K must yield to focused terminal")
	}
	st.rightBarOpen.Set(false)
	st.rightBarTab.Set("overview")
	st.termFocused.Set(false)

	// Cmd+F opens sidebar search.
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if !st.searchOpen.Peek() {
		t.Fatal("expected Cmd+F to open sidebar search")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if st.searchOpen.Peek() {
		t.Fatal("expected Esc to close sidebar search")
	}

	// Cmd+B collapses sidebar.
	tt.Key(ui.Cmd, ui.KeyB)
	tt.Frame()
	if !st.sidebarCollapsed.Peek() {
		t.Fatal("expected Cmd+B to collapse sidebar")
	}
}

func TestIconAuditFixes(t *testing.T) {
	// 1. i-diff resolves to a distinct glyph from i-info.
	if iconSVG("i-diff") == iconSVG("i-info") {
		t.Fatal("expected i-diff to use a dedicated Diff SVG")
	}
	diffImg := iconSVG("i-diff").Image(24, 24, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	infoImg := iconSVG("i-info").Image(24, 24, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	samePixels := true
	for y := 0; y < 24 && samePixels; y++ {
		for x := 0; x < 24; x++ {
			if diffImg.RGBAAt(x, y) != infoImg.RGBAAt(x, y) {
				samePixels = false
				break
			}
		}
	}
	if samePixels {
		t.Fatal("expected i-diff and i-info to render distinct glyphs")
	}

	// 2. Topbar hides duplicate right-pane toggle while rightbar is open and restores it when closed.
	fc := newFakeController(t.TempDir())
	st := newAppStore(fc, "mocha", nil)
	st.rightBarOpen.Set(true)
	tt := ui.NewTester(func() { renderShell(st) }, 1200, 720)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "Toggle workspace pane"); ok {
		t.Fatal("expected topbar Toggle workspace pane button hidden while rightbar is open")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Close workspace pane"); !ok {
		t.Fatal("expected Close workspace pane button visible while rightbar is open")
	}
	st.rightBarOpen.Set(false)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "Toggle workspace pane"); !ok {
		t.Fatal("expected topbar Toggle workspace pane button visible when rightbar is closed")
	}

	// 3. Question card toggle flips label when collapsed.
	fc.snap.State.QuestionInbox = []desktopstate.QuestionRequest{
		{
			RequestID: "q-icon",
			SessionID: "sess-1",
			AgentID:   controller.ProtonmanAgentID,
			Questions: []desktopstate.QuestionItemState{
				{Question: "Collapse me?", Options: []string{"Yes", "No"}},
			},
		},
	}
	st.selectSession(controller.ProtonmanAgentID, "sess-1")
	st.syncNow()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "Collapse question"); !ok {
		t.Fatal("expected Collapse question button when expanded")
	}
	if err := tt.Click("Collapse question"); err != nil {
		t.Fatalf("click Collapse question: %v", err)
	}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "Expand question"); !ok {
		t.Fatal("expected Expand question button after collapsing")
	}
}

func TestAgentMenuAuditFixes(t *testing.T) {
	base := newFakeController(t.TempDir())
	base.snap.CLIAgents = []controller.CLIAgentSnapshot{
		{
			ID:              controller.ProtonmanAgentID,
			DisplayName:     "Protonman",
			Kind:            "builtin",
			Transport:       "builtin",
			Installed:       true,
			Enabled:         true,
			State:           "connected",
			Version:         "1.2.3",
			ProtocolVersion: 1,
		},
		{
			ID:          "claude",
			DisplayName: "Claude Code",
			Kind:        "cli",
			Transport:   "adapter",
			Command:     "claude-agent-acp",
			Installed:   true,
			Enabled:     true,
			State:       "idle",
		},
		{
			ID:          "codex",
			DisplayName: "Codex",
			Kind:        "cli",
			Transport:   "native",
			Command:     "codex",
			Installed:   true,
			Enabled:     true,
			State:       "auth_required",
			AuthState:   "unauthenticated",
			AuthMethods: []controller.ACPAuthMethod{
				{ID: "oauth", Name: "Sign in with OpenAI"},
			},
		},
		{
			ID:          "agy",
			DisplayName: "Antigravity",
			Kind:        "cli",
			Transport:   "native",
			Command:     "agy",
			Installed:   false,
			InstallCmd:  "npm install -g agy",
			State:       "missing",
		},
	}
	base.snap.ProfileSettings = controller.ProfileSettingsSnapshot{
		SubagentsEnabled: true,
		Profile:          "universal",
		Runtime:          controller.ProtonmanAgentID,
		ReasoningEffort:  "auto",
		Subagents: []controller.SubagentProfileSnapshot{
			{Profile: "strength", ShortLabel: "STR", Description: "implementation", Mutating: true, DefaultReasoning: "medium", Runtime: controller.ProtonmanAgentID},
		},
	}
	base.snap.AgentAvailableModels = map[string][]string{
		controller.ProtonmanAgentID: {"protonman/coding", "anthropic/sonnet"},
	}

	rc := &recordingController{fakeController: base}
	st := newAppStore(rc, "mocha", nil)
	tt := ui.NewTester(func() { renderShell(st) }, 1200, 760)
	st.openSettings("agents")
	tt.Frame()

	// 1. Neither built-in Protonman nor idle Claude Code shows Disconnect.
	if tt.HasText("Disconnect") {
		t.Fatalf("expected no Disconnect button for built-in Protonman or idle Claude Code, texts=%q", tt.Texts())
	}

	// 2. Summary counts bar + Installed vs Not installed grouping + InstallCmd snippet.
	if !tt.HasText("1 connected") || !tt.HasText("1 sign-in needed") || !tt.HasText("1 not installed") {
		t.Fatalf("expected AgentCounts summary badges, texts=%q", tt.Texts())
	}
	if !tt.HasText("INSTALLED · 3") || !tt.HasText("NOT INSTALLED · 1") || !tt.HasText("npm install -g agy") {
		t.Fatalf("expected Installed/Not installed grouping and InstallCmd snippet, texts=%q", tt.Texts())
	}

	// 3. Codex Sign in switches to Authentication targeting codex and calls AuthenticateAgent.
	if err := tt.Click("Sign in"); err != nil {
		t.Fatalf("click Codex Sign in: %v", err)
	}
	tt.Frame()
	if st.settingsTab.Peek() != "auth" || st.authAgentID.Peek() != "codex" {
		t.Fatalf("expected auth tab targeting codex, tab=%q agent=%q", st.settingsTab.Peek(), st.authAgentID.Peek())
	}
	if !tt.HasText("Sign in with OpenAI") {
		t.Fatalf("expected Codex auth methods displayed, texts=%q", tt.Texts())
	}
	if err := tt.Click("Sign in"); err != nil {
		t.Fatalf("click Sign in with OpenAI: %v", err)
	}
	if len(rc.agentAuthCalls) != 1 || rc.agentAuthCalls[0] != "codex:oauth" {
		t.Fatalf("expected AuthenticateAgent(codex:oauth), got %v (protonman calls=%v)", rc.agentAuthCalls, rc.authMethods)
	}

	// 4. openAgentDetail always forces agentsSubTab=runtimes even if Profiles was active.
	st.agentsSubTab.Set("profiles")
	st.openAgentDetail("codex")
	tt.Frame()
	if st.agentsSubTab.Peek() != "runtimes" || st.settingsDetailKind.Peek() != "agent" || st.settingsDetailID.Peek() != "codex" {
		t.Fatalf("expected openAgentDetail to switch to runtimes editor for codex, sub=%q kind=%q id=%q",
			st.agentsSubTab.Peek(), st.settingsDetailKind.Peek(), st.settingsDetailID.Peek())
	}

	// 5. Esc inside Agent Editor steps back to runtimes list without closing Settings modal.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !st.modalOpen.Peek() || st.settingsDetailKind.Peek() != "" {
		t.Fatalf("expected Esc in Agent Editor to step back to runtimes list, modalOpen=%v kind=%q",
			st.modalOpen.Peek(), st.settingsDetailKind.Peek())
	}

	// 6. Profiles sub-tab dirty guard + profileSaving disables Save + AgentModels select + Unsaved badge.
	st.applyAgentsSubTab("profiles")
	st.settingsDirty.Set(true)
	tt.Frame()
	if !tt.HasText("Unsaved") {
		t.Fatal("expected Unsaved badge in Profiles footer when dirty")
	}
	st.switchAgentsSubTab("runtimes")
	tt.Frame()
	if !st.settingsDirtyBar.Peek() || st.agentsSubTab.Peek() != "profiles" {
		t.Fatalf("expected dirty guard bar to block sub-tab switch, dirtyBar=%v sub=%q", st.settingsDirtyBar.Peek(), st.agentsSubTab.Peek())
	}
	st.profileSaving.Set(true)
	tt.Frame()
	if info, ok := tt.AccessByRole(ui.RoleButton, "Saving…"); !ok || !info.Disabled {
		t.Fatalf("expected disabled Saving… button while profileSaving=true, ok=%v info=%+v", ok, info)
	}
	st.profileSaving.Set(false)
	st.settingsDirty.Set(false)
	st.closeModal(true)

	// 7. Disabled agentFilter stays visible with a Clear chip in sidebar.
	st.agentFilter.Set("agy")
	st.searchOpen.Set(true)
	st.syncNow()
	tt.Frame()
	if !tt.HasText("Clear: Antigravity") {
		t.Fatalf("expected Clear: Antigravity pill when filtered agent is disabled, texts=%q", tt.Texts())
	}
}
