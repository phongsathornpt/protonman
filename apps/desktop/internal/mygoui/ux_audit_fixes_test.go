//go:build desktop_mygo

package mygoui

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

type trackingDeleteController struct {
	*fakeController
	deletedProviders []string
	removedMCP       []string
	resolvedPermOpt  string
}

func (t *trackingDeleteController) DeleteProvider(name string, onDone func(error)) {
	t.mu.Lock()
	t.deletedProviders = append(t.deletedProviders, name)
	t.mu.Unlock()
	if onDone != nil {
		onDone(nil)
	}
}

func (t *trackingDeleteController) RemoveMCPIntegration(name string) error {
	t.mu.Lock()
	t.removedMCP = append(t.removedMCP, name)
	t.mu.Unlock()
	return nil
}

func (t *trackingDeleteController) ResolvePermission(_, optionID string) {
	t.mu.Lock()
	t.resolvedPermOpt = optionID
	t.mu.Unlock()
}

func TestProviderDeleteConfirmationAndAPIKeyToggle(t *testing.T) {
	base := newFakeController(t.TempDir())
	base.snap.Providers = []desktopstate.ProviderState{
		{ID: "openai-custom", Name: "openai-custom", Protocol: "openai", BaseURL: "https://api.example.com/v1", DefaultModel: "gpt-5"},
	}
	tc := &trackingDeleteController{fakeController: base}
	st := newAppStore(tc, "mocha", nil)
	st.modal.Set("settings")
	st.modalOpen.Set(true)
	st.settingsTab.Set("providers")
	st.settingsDetailKind.Set("provider")
	st.settingsDetailID.Set("openai-custom")
	st.syncNow()

	tt := ui.NewTester(func() { renderSettingsProviders(st) }, 960, 640)
	tt.Frame()

	// Toggle API key visibility.
	if err := tt.Click("Show API key"); err != nil {
		t.Fatalf("click Show API key: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Hide") {
		t.Fatalf("expected Hide toggle after clicking Show, texts=%v", tt.Texts())
	}

	// First click on Delete provider only arms inline confirmation.
	if err := tt.Click("Delete provider"); err != nil {
		t.Fatalf("click Delete provider: %v", err)
	}
	tt.Frame()
	if len(tc.deletedProviders) != 0 {
		t.Fatalf("must not delete provider before confirmation: %v", tc.deletedProviders)
	}
	if !tt.HasText("Delete provider?") {
		t.Fatalf("expected inline confirmation prompt, texts=%v", tt.Texts())
	}

	// Keep cancels confirmation without deleting.
	if err := tt.Click("Keep"); err != nil {
		t.Fatalf("click Keep: %v", err)
	}
	tt.Frame()
	if st.confirmDeleteProv.Peek() != "" || len(tc.deletedProviders) != 0 {
		t.Fatalf("expected Keep to cancel delete, confirm=%q deleted=%v", st.confirmDeleteProv.Peek(), tc.deletedProviders)
	}

	// Confirm delete invokes DeleteProvider.
	if err := tt.Click("Delete provider"); err != nil {
		t.Fatalf("click Delete provider again: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Confirm delete"); err != nil {
		t.Fatalf("click Confirm delete: %v", err)
	}
	tt.Frame()
	if len(tc.deletedProviders) != 1 || tc.deletedProviders[0] != "openai-custom" {
		t.Fatalf("expected DeleteProvider(openai-custom), got %v", tc.deletedProviders)
	}
}

func TestMCPDeleteRequiresConfirmation(t *testing.T) {
	base := newFakeController(t.TempDir())
	base.snap.State.Integrations = []desktopstate.MCPIntegrationState{
		{Name: "fs-mcp", Command: "npx"},
	}
	tc := &trackingDeleteController{fakeController: base}
	st := newAppStore(tc, "mocha", nil)
	st.settingsTab.Set("mcp")
	st.settingsDetailKind.Set("mcp")
	st.settingsDetailID.Set("fs-mcp")
	st.syncNow()

	tt := ui.NewTester(func() { renderSettingsMCP(st) }, 960, 640)
	tt.Frame()

	if err := tt.Click("Delete"); err != nil {
		t.Fatalf("click Delete: %v", err)
	}
	tt.Frame()
	if len(tc.removedMCP) != 0 {
		t.Fatalf("must not delete MCP before confirmation: %v", tc.removedMCP)
	}
	if !tt.HasText("Delete MCP server?") {
		t.Fatalf("expected MCP confirmation prompt, texts=%v", tt.Texts())
	}
	if err := tt.Click("Confirm delete"); err != nil {
		t.Fatalf("click Confirm delete: %v", err)
	}
	tt.Frame()
	if len(tc.removedMCP) != 1 || tc.removedMCP[0] != "fs-mcp" {
		t.Fatalf("expected RemoveMCPIntegration(fs-mcp), got %v", tc.removedMCP)
	}
}

func TestPermissionCardSingleEscHintAndFocusableKey(t *testing.T) {
	base := newFakeController(t.TempDir())
	tc := &trackingDeleteController{fakeController: base}
	st := newAppStore(tc, "mocha", nil)
	st.syncNow()

	card := model.PermissionCard{
		RequestID: "req-1",
		Title:     "Run command",
		Command:   "rm -rf build/",
		Options: []model.PermissionOptionView{
			{ID: "allow_1", Name: "Allow once", Kind: "allow_once"},
			{ID: "deny_1", Name: "Reject once", Kind: "reject_once"},
			{ID: "deny_all", Name: "Reject always", Kind: "reject_always"},
		},
	}

	tt := ui.NewTester(func() {
		renderPermissionCard(st, st.tokens.Get(), card)
	}, 760, 240)
	tt.Frame()

	// Exactly one "Esc" hint even with two reject options.
	escCount := 0
	for _, txt := range tt.Texts() {
		if txt == "Esc" {
			escCount++
		}
	}
	if escCount != 1 {
		t.Fatalf("expected exactly 1 Esc hint, got %d (texts=%v)", escCount, tt.Texts())
	}

	// Card is focusable and accepts Enter key.
	tt.Focus("Run command")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if tc.resolvedPermOpt != "allow_1" {
		t.Fatalf("expected Enter on focused permission card to pick allow_1, got %q", tc.resolvedPermOpt)
	}
}

func TestShellEscapeClosesPopoversAndDeleteConfirm(t *testing.T) {
	fc := newFakeController(t.TempDir())
	st := newAppStore(fc, "mocha", nil)
	st.syncNow()

	tt := ui.NewTester(func() { renderShell(st) }, 1200, 720)
	tt.Frame()

	st.agentPickerOpen.Set(true)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if st.agentPickerOpen.Peek() {
		t.Fatal("Escape should close agentPickerOpen")
	}

	st.modelPickerOpen.Set(true)
	st.modelPickerQuery.Set("opus")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if st.modelPickerOpen.Peek() || st.modelPickerQuery.Peek() != "" {
		t.Fatal("Escape should close modelPickerOpen and clear query")
	}

	st.composerMenu.Set("skills")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if st.composerMenu.Peek() != "" {
		t.Fatal("Escape should clear composerMenu")
	}

	st.confirmDeleteID.Set("session-1")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if st.confirmDeleteID.Peek() != "" {
		t.Fatal("Escape should clear confirmDeleteID")
	}
}

func TestAgentPickerKeyboardNavigation(t *testing.T) {
	rc, st := newAgentSwitchFixture(t, "connected")
	tt := ui.NewTester(func() {
		applyWindowTheme(ui.Current(), "mocha")
		renderComposer(st)
	}, 960, 440)
	tt.Frame()

	if err := tt.Click("Agent: Protonman"); err != nil {
		t.Fatalf("open agent picker: %v", err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	if len(rc.newSessCalls) != 1 || rc.newSessCalls[0].agentID != controller.AntigravityAgentID {
		t.Fatalf("expected Down+Enter to select antigravity, got %+v", rc.newSessCalls)
	}
}
