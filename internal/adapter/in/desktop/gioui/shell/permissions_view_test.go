//go:build desktop || desktop_gio

package shell

import (
	"errors"
	"testing"

	settingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/settings"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
)

func permissionsTestSnapshot(t *testing.T) controller.Snapshot {
	t.Helper()
	snapshot := projectSettingsTestSnapshot(t)
	snapshot.PermissionSettings = controller.PermissionSettingsSnapshot{
		Mode:          "ask",
		DefaultAction: "ask",
		Rules: []controller.PermissionRuleSnapshot{
			{Action: "deny", Tool: "bash", Pattern: "rm -rf /", PatternMode: "glob"},
		},
		ProtectedPaths: []string{".env"},
		Approval: controller.PermissionApprovalSnapshot{
			SessionGrants:          true,
			InteractiveReview:      true,
			OutsideWorkspaceWrites: true,
		},
	}
	snapshot.PermissionSettingsLoaded = true
	return snapshot
}

func TestPermissionSettingsViewRendersAndSavesThroughBindings(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	snapshot := permissionsTestSnapshot(t)
	var refreshes int
	var saved *controller.PermissionSettingsSnapshot
	view.bind.RefreshPermissionSettings = func() { refreshes++ }
	view.bind.SavePermissionSettings = func(settings controller.PermissionSettingsSnapshot, onDone func(error)) {
		copied := settings
		saved = &copied
		if onDone != nil {
			onDone(nil)
		}
	}
	view.openSettingsModal()
	if refreshes != 1 {
		t.Fatalf("permission refresh calls = %d, want 1", refreshes)
	}
	view.settingsComponent.SetActiveTab(settingscomponent.PermissionsTab)
	gtx, ops, router := layoutTestContext(1180, 760)
	render := func() {
		ops.Reset()
		gtx.Ops = ops
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()

	widgets := view.settingsComponent.PermissionWidgets()
	planButton := widgets.ModeButtons["plan"]
	if planButton == nil {
		t.Fatal("permissions mode buttons were not rendered")
	}
	planButton.Click()
	render()
	if !view.settingsComponent.Dirty() {
		t.Fatal("mode change should make the permissions page dirty")
	}
	widgets.SaveButton.Click()
	render()
	render()
	if saved == nil {
		t.Fatal("Save permissions did not call SavePermissionSettings binding")
	}
	if saved.Mode != "plan" || len(saved.Rules) != 1 || saved.Rules[0].Tool != "bash" || len(saved.ProtectedPaths) != 1 {
		t.Fatalf("saved permission settings = %#v", saved)
	}
	if view.settingsComponent.Dirty() {
		t.Fatal("successful save should clear permissions dirty state")
	}
}

func TestPermissionSettingsViewSurfacesBindingError(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	snapshot := permissionsTestSnapshot(t)
	view.bind.SavePermissionSettings = func(_ controller.PermissionSettingsSnapshot, onDone func(error)) {
		if onDone != nil {
			onDone(errors.New("runtime rejected permissions"))
		}
	}
	view.openSettingsModal()
	view.settingsComponent.SetActiveTab(settingscomponent.PermissionsTab)
	gtx, ops, router := layoutTestContext(1180, 760)
	render := func() {
		ops.Reset()
		gtx.Ops = ops
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()
	widgets := view.settingsComponent.PermissionWidgets()
	widgets.ModeButtons["always-approve"].Click()
	render()
	widgets.SaveButton.Click()
	render()
	render()
	if !view.settingsComponent.Dirty() {
		t.Fatal("failed save should keep the permissions draft dirty")
	}
}

func TestPermissionSettingsSnapshotConversionRoundTrip(t *testing.T) {
	draft := settingscomponent.PermissionsDraft{
		Mode:           "plan",
		DefaultAction:  "ask",
		Rules:          []settingscomponent.PermissionRuleItem{{Action: "ask", Tool: "edit", Pattern: "**/.env*"}},
		ProtectedPaths: []string{"**/*.pem"},
		Approval: settingscomponent.PermissionApprovalInput{
			SessionGrants:          false,
			InteractiveReview:      true,
			OutsideWorkspaceWrites: false,
		},
	}
	snapshot := permissionSettingsSnapshot(draft)
	back := permissionSettingsDraft(snapshot)
	if back.Mode != "plan" || back.DefaultAction != "ask" || len(back.Rules) != 1 || back.ProtectedPaths[0] != "**/*.pem" {
		t.Fatalf("round trip = %#v", back)
	}
	if back.Approval.SessionGrants || !back.Approval.InteractiveReview || back.Approval.OutsideWorkspaceWrites {
		t.Fatalf("approval round trip = %#v", back.Approval)
	}
}

func TestPermissionSettingsViewHandlesUnsupportedAndRemoteSession(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	snapshot := permissionsTestSnapshot(t)
	snapshot.PermissionSettingsLoaded = false
	snapshot.PermissionSettingsUnsupported = true
	saved := 0
	view.bind.SavePermissionSettings = func(_ controller.PermissionSettingsSnapshot, onDone func(error)) {
		saved++
		if onDone != nil {
			onDone(nil)
		}
	}
	view.openSettingsModal()
	view.settingsComponent.SetActiveTab(settingscomponent.PermissionsTab)
	gtx, ops, router := layoutTestContext(1180, 760)
	render := func() {
		ops.Reset()
		gtx.Ops = ops
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()
	widgets := view.settingsComponent.PermissionWidgets()
	widgets.ModeButtons["plan"].Click()
	render()
	widgets.SaveButton.Click()
	render()
	if saved != 0 {
		t.Fatalf("unsupported runtime must not invoke SavePermissionSettings, got %d", saved)
	}
	// Remote SSH session banner renders cleanly when active session belongs to ssh: agent.
	snapshot.PermissionSettingsUnsupported = false
	snapshot.PermissionSettingsLoaded = true
	if len(snapshot.State.Sessions) > 0 {
		snapshot.State.Sessions[0].AgentID = "ssh:staging"
		snapshot.State.ActiveAgentID = "ssh:staging"
	}
	render()
}
