//go:build desktop || desktop_gio

package shell

import (
	"errors"
	"image"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	projectsettingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/projectsettings"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	"github.com/phongsathornpt/protonman/internal/app"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func projectSettingsTestSnapshot(t *testing.T) controller.Snapshot {
	t.Helper()
	root := filepath.Join(t.TempDir(), "root")
	frontend := filepath.Join(t.TempDir(), "frontend")
	session := desktopstate.SessionState{
		ID: "session-1", AgentID: controller.ProtonmanAgentID, ProjectID: "project-1",
		Title: "Refine the desktop experience", Workspace: root, WorkspaceName: "design-review",
		Status: desktopstate.TaskIdle,
	}
	project := desktopstate.ProjectState{
		ID: "project-1", Name: "design-review", WorkspaceKey: "workspace-7f9c2a",
		Folders: []desktopstate.ProjectFolder{
			{Path: root, Primary: true, Label: "Workspace", Description: "ACP cwd · project root", Available: true},
			{Path: frontend, Label: "Frontend", Description: "Dev target", Available: true},
		},
	}
	return controller.Snapshot{
		Connection: controller.ConnectionConnected,
		Status:     "Connected",
		State: desktopstate.State{
			ActiveProjectID: "project-1",
			ActiveSessionID: "session-1",
			ActiveAgentID:   controller.ProtonmanAgentID,
			Projects:        []desktopstate.ProjectState{project},
			Sessions:        []desktopstate.SessionState{session},
		},
	}
}

func renderProjectSettingsShellFrame(t *testing.T, view *Shell, snapshot controller.Snapshot) layout.Dimensions {
	t.Helper()
	gtx, _, _ := layoutTestContext(1280, 900)
	return view.Layout(gtx, snapshot)
}

func TestProjectSettingsOpensFromProjectRowAndSavesBinding(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	snapshot := projectSettingsTestSnapshot(t)
	var refreshed int
	var saved *app.ProjectWorkspaceSettings
	view.bind.RefreshProjectAvailability = func() { refreshed++ }
	view.bind.SaveProjectSettings = func(settings app.ProjectWorkspaceSettings) error {
		copied := settings
		saved = &copied
		return nil
	}
	// Click the active project's settings button rendered in the sidebar.
	view.shellProjectSettingsButton("project-1").Click()
	renderProjectSettingsShellFrame(t, view, snapshot)
	if !view.projectSettingsOpen || view.projectSettingsProjectID != "project-1" {
		t.Fatalf("project settings did not open: open=%v id=%q", view.projectSettingsOpen, view.projectSettingsProjectID)
	}
	if refreshed != 1 {
		t.Fatalf("availability refresh calls = %d, want 1", refreshed)
	}

	// Render the modal input and invoke the save callback through the input,
	// verifying the shell maps the draft into the application shape.
	input := view.projectSettingsInput(snapshot)
	if len(input.Projects) != 1 || input.Projects[0].WorkspaceKey != "workspace-7f9c2a" || len(input.Projects[0].Folders) != 2 {
		t.Fatalf("project settings input = %#v", input)
	}
	err := input.OnSave(projectsettingscomponent.Draft{
		WorkspaceKey: "workspace-7f9c2a",
		Name:         "design-review-v2",
		Folders: []projectsettingscomponent.Folder{
			{Path: "/workspace/root", Label: "Workspace", Primary: true},
			{Path: "/workspace/frontend", Label: "Frontend"},
		},
	}, true)
	if err != nil {
		t.Fatalf("save callback: %v", err)
	}
	if saved == nil || saved.Name != "design-review-v2" || len(saved.Folders) != 2 || saved.Folders[0].Path != "/workspace/root" {
		t.Fatalf("saved settings = %#v", saved)
	}
	if view.projectSettingsOpen {
		t.Fatal("Save & Apply should close the project settings modal")
	}

	// Reopen, then Escape closes the modal.
	view.openProjectSettings("project-1")
	if !view.projectSettingsOpen {
		t.Fatal("project settings did not reopen")
	}
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(1280, 900)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
	}
	_ = gtx
	view.closeProjectSettings()
	if view.projectSettingsOpen {
		t.Fatal("closeProjectSettings left modal open")
	}
}

func TestProjectSettingsSaveErrorSurfacesFromBinding(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	view.bind.SaveProjectSettings = func(app.ProjectWorkspaceSettings) error {
		return errors.New("cannot save project")
	}
	snapshot := projectSettingsTestSnapshot(t)
	view.openProjectSettings("project-1")
	input := view.projectSettingsInput(snapshot)
	err := input.OnSave(projectsettingscomponent.Draft{
		WorkspaceKey: "workspace-7f9c2a",
		Name:         "bad",
		Folders:      []projectsettingscomponent.Folder{{Path: "/workspace/root", Primary: true}},
	}, true)
	if err == nil || err.Error() != "cannot save project" {
		t.Fatalf("save error = %v", err)
	}
	if !view.projectSettingsOpen {
		t.Fatal("failed Save & Apply must keep the modal open")
	}
}

func TestProjectSettingsEscapeShortcutCloses(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	snapshot := projectSettingsTestSnapshot(t)
	view.openProjectSettings("project-1")
	gtx, ops, router := layoutTestContext(1280, 900)
	render := func() {
		ops.Reset()
		gtx.Ops = ops
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	render()
	if view.projectSettingsOpen {
		t.Fatal("Escape should close the project settings modal")
	}
}
