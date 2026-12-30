//go:build desktop_mygo

package mygoui

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"
)

type failingSettingsController struct {
	*fakeController
	mcpErr    error
	updateErr error
}

func (f *failingSettingsController) SaveMCPIntegration(_, _, _, _ string) error {
	return f.mcpErr
}

func (f *failingSettingsController) RemoveMCPIntegration(_ string) error {
	return f.mcpErr
}

func (f *failingSettingsController) SetUpdatePreferences(_, _ bool, _ string) error {
	return f.updateErr
}

func TestMCPSaveFailureKeepsDirtyAndDisplaysError(t *testing.T) {
	fc := &failingSettingsController{
		fakeController: newFakeController(t.TempDir()),
		mcpErr:         errors.New("MCP integration requires name and command"),
	}
	st := newAppStore(fc, "mocha", nil)
	st.settingsTab.Set("mcp")
	st.settingsDetailKind.Set("mcp-new")
	st.settingsDirty.Set(true)
	st.syncNow()

	tt := ui.NewTester(func() { renderSettingsMCP(st) }, 900, 600)
	tt.Frame()
	tt.Click("Save")
	tt.Frame()

	if !st.settingsDirty.Peek() {
		t.Fatal("expected settingsDirty to stay true when SaveMCPIntegration fails")
	}
	if st.mcpErr.Peek() == "" {
		t.Fatal("expected st.mcpErr populated on SaveMCPIntegration failure")
	}
}

func TestUpdatePrefsFailureRevertsAndDisplaysError(t *testing.T) {
	fc := &failingSettingsController{
		fakeController: newFakeController(t.TempDir()),
		updateErr:      errors.New("disk full"),
	}
	fc.snap.Updates.Preferences.AutoCheck = true
	st := newAppStore(fc, "mocha", nil)
	st.syncNow()

	tt := ui.NewTester(func() { renderSettingsAbout(st) }, 900, 600)
	tt.Frame()
	tt.Click("Automatically check for updates")
	tt.Frame()

	if got := st.modalError.Peek(); got != "disk full" {
		t.Fatalf("expected modalError 'disk full', got %q", got)
	}
}
