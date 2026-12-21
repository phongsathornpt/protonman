//go:build desktop || desktop_gio

package shell

import (
	"testing"

	settingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/settings"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func TestMCPIntegrationRowSelectionPopulatesEditorsAtSameRevision(t *testing.T) {
	sh := New(NewTheme("dark"), Bindings{})
	snapshot := controller.Snapshot{
		Theme:      "slate-dark",
		Status:     "Connected",
		Connection: controller.ConnectionConnected,
		Revision:   3,
		State: desktopstate.State{
			ActiveSessionID: "session-1",
			Sessions:        []desktopstate.SessionState{{ID: "session-1", AgentID: controller.ProtonmanAgentID, Title: "Test"}},
			Integrations: []desktopstate.MCPIntegrationState{
				{
					Name:    "github",
					Command: "npx",
					Args:    []string{"-y", "@modelcontextprotocol/server-github"},
					Env:     []string{"GITHUB_PERSONAL_ACCESS_TOKEN"},
				},
			},
		},
	}

	sh.openSettingsModalAt(settingscomponent.MCPTab)
	renderShellFrame(sh, snapshot)

	mcp := sh.settingsComponent.MCPWidgets()
	btn := mcp.IntegrationButtons["github"]
	if btn == nil {
		t.Fatal("expected github row button to be initialized")
	}
	btn.Click()
	renderShellFrame(sh, snapshot)
	renderShellFrame(sh, snapshot)

	if !mcp.FormVisible || mcp.SelectedName != "github" {
		t.Fatalf("expected github editor open, visible=%v selected=%q", mcp.FormVisible, mcp.SelectedName)
	}
	if got := mcp.NameEditor.Text(); got != "github" {
		t.Fatalf("NameEditor = %q, want %q", got, "github")
	}
	if got := mcp.CommandEditor.Text(); got != "npx" {
		t.Fatalf("CommandEditor = %q, want %q", got, "npx")
	}
	if got := mcp.ArgsEditor.Text(); got != "-y\n@modelcontextprotocol/server-github" {
		t.Fatalf("ArgsEditor = %q, want args joined by newline", got)
	}
	if got := mcp.EnvEditor.Text(); got != "GITHUB_PERSONAL_ACCESS_TOKEN" {
		t.Fatalf("EnvEditor = %q, want %q", got, "GITHUB_PERSONAL_ACCESS_TOKEN")
	}
	if sh.settingsComponent.MCPNeedsEditorSync() {
		t.Fatal("MCPNeedsEditorSync should be false after editors are populated")
	}
}
