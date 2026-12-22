//go:build desktop_wails

package controller

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

type fakeProjectSettingsRepository struct {
	state map[string]userstores.ProjectWorkspaceSettings
	saved map[string]userstores.ProjectWorkspaceSettings
	err   error
}

func (r *fakeProjectSettingsRepository) Load(context.Context) (map[string]userstores.ProjectWorkspaceSettings, error) {
	if r.err != nil {
		return nil, r.err
	}
	return userstores.CloneProjectSettings(r.state), nil
}

func (r *fakeProjectSettingsRepository) Save(_ context.Context, items map[string]userstores.ProjectWorkspaceSettings) error {
	if r.err != nil {
		return r.err
	}
	r.saved = userstores.CloneProjectSettings(items)
	return nil
}

func TestControllerLoadsProjectSettingsAndAvailability(t *testing.T) {
	primary := t.TempDir()
	frontend := t.TempDir()
	missing := filepath.Join(t.TempDir(), "missing")
	repo := &fakeProjectSettingsRepository{state: map[string]userstores.ProjectWorkspaceSettings{
		"project-1": {
			WorkspaceKey: "project-1",
			Name:         "Design Review",
			Folders: []userstores.ProjectFolderSettings{
				{Path: primary, Label: "Workspace", Description: "ACP cwd · project root", Primary: true},
				{Path: frontend, Label: "Frontend", Description: "Dev server"},
				{Path: missing, Label: "Backend", Description: "API server"},
			},
		},
	}}
	ctrl := &controller{
		ctx: context.Background(),
		state: desktopstate.State{
			Projects: []desktopstate.ProjectState{{
				ID: "project-1", Name: "Old", Folders: []desktopstate.ProjectFolder{{Path: primary, Primary: true}},
			}},
		},
	}
	ctrl.SetProjectSettings(userstores.NewProjectSettings(repo))
	if ctrl.projectSettingsError != "" {
		t.Fatalf("project settings error = %q", ctrl.projectSettingsError)
	}
	ctrl.mu.RLock()
	project := ctrl.state.Projects[0]
	ctrl.mu.RUnlock()
	if project.Name != "Design Review" || project.WorkspaceKey != "project-1" || len(project.Folders) != 3 {
		t.Fatalf("overlaid project = %#v", project)
	}
	if project.Folders[0].Label != "Workspace" || !project.Folders[0].Primary || !project.Folders[0].Available {
		t.Fatalf("primary folder = %#v", project.Folders[0])
	}
	if project.Folders[1].Label != "Frontend" || !project.Folders[1].Available {
		t.Fatalf("frontend folder = %#v", project.Folders[1])
	}
	if project.Folders[2].Available {
		t.Fatalf("missing folder should be unavailable: %#v", project.Folders[2])
	}

	if err := os.RemoveAll(frontend); err != nil {
		t.Fatal(err)
	}
	ctrl.RefreshProjectAvailability()
	ctrl.mu.RLock()
	frontendAvailable := ctrl.state.Projects[0].Folders[1].Available
	ctrl.mu.RUnlock()
	if frontendAvailable {
		t.Fatal("removed frontend folder should become unavailable")
	}
}

func TestSaveProjectSettingsPersistsWithoutChangingExistingSessionContext(t *testing.T) {
	primary := t.TempDir()
	frontend := t.TempDir()
	repo := &fakeProjectSettingsRepository{}
	ctrl := &controller{
		ctx: context.Background(),
		state: desktopstate.State{
			ActiveProjectID: "project-1",
			ActiveSessionID: "session-1",
			Projects: []desktopstate.ProjectState{{
				ID: "project-1", Name: "Old", Folders: []desktopstate.ProjectFolder{{Path: primary, Primary: true}},
			}},
			Sessions: []desktopstate.SessionState{{
				ID: "session-1", ProjectID: "project-1", Workspace: primary,
				AdditionalDirectories: []string{"/old/extra"},
			}},
		},
	}
	ctrl.SetProjectSettings(userstores.NewProjectSettings(repo))
	err := ctrl.SaveProjectSettings(userstores.ProjectWorkspaceSettings{
		WorkspaceKey: "project-1",
		Name:         "Renamed",
		Folders: []userstores.ProjectFolderSettings{
			{Path: primary, Label: "Workspace", Primary: true},
			{Path: frontend, Label: "Frontend", Description: "Dev target"},
		},
	})
	if err != nil {
		t.Fatalf("SaveProjectSettings: %v", err)
	}
	if len(repo.saved) != 1 || repo.saved["project-1"].Name != "Renamed" {
		t.Fatalf("saved settings = %#v", repo.saved)
	}
	ctrl.mu.RLock()
	project := ctrl.state.Projects[0]
	session := ctrl.state.Sessions[0]
	ctrl.mu.RUnlock()
	if project.Name != "Renamed" || len(project.Folders) != 2 || project.Folders[1].Label != "Frontend" {
		t.Fatalf("updated project = %#v", project)
	}
	if session.Workspace != primary {
		t.Fatalf("existing session workspace changed: %q", session.Workspace)
	}
	if len(session.AdditionalDirectories) != 1 || session.AdditionalDirectories[0] != "/old/extra" {
		t.Fatalf("existing session additional dirs changed: %#v", session.AdditionalDirectories)
	}
}

func TestSaveProjectSettingsRejectsInvalidAndReportsError(t *testing.T) {
	repo := &fakeProjectSettingsRepository{err: errors.New("disk full")}
	ctrl := &controller{
		ctx: context.Background(),
		state: desktopstate.State{
			ActiveProjectID: "project-1",
			Projects:        []desktopstate.ProjectState{{ID: "project-1", Name: "P"}},
		},
	}
	ctrl.SetProjectSettings(userstores.NewProjectSettings(repo))
	if err := ctrl.SaveProjectSettings(userstores.ProjectWorkspaceSettings{
		WorkspaceKey: "project-1",
		Folders:      []userstores.ProjectFolderSettings{{Path: "relative/path"}},
	}); err == nil {
		t.Fatal("expected relative path validation error")
	}
	valid := filepath.Join(t.TempDir(), "root")
	if err := ctrl.SaveProjectSettings(userstores.ProjectWorkspaceSettings{
		WorkspaceKey: "project-1",
		Folders:      []userstores.ProjectFolderSettings{{Path: valid, Primary: true}},
	}); err == nil {
		t.Fatal("expected persistence error")
	}
	ctrl.mu.RLock()
	message := ctrl.projectSettingsError
	ctrl.mu.RUnlock()
	if message == "" {
		t.Fatal("project settings error was not surfaced in controller state")
	}
}

func TestRemoveProjectDeletesConfigAndKeepsSessions(t *testing.T) {
	primary := t.TempDir()
	secondary := t.TempDir()
	repo := &fakeProjectSettingsRepository{
		state: map[string]userstores.ProjectWorkspaceSettings{
			"project-1": {
				WorkspaceKey: "project-1",
				Name:         "P1",
				Folders:      []userstores.ProjectFolderSettings{{Path: primary, Primary: true}},
			},
			"project-2": {
				WorkspaceKey: "project-2",
				Name:         "P2",
				Folders:      []userstores.ProjectFolderSettings{{Path: secondary, Primary: true}},
			},
		},
	}
	ctrl := &controller{
		ctx: context.Background(),
		state: desktopstate.State{
			ActiveProjectID: "project-1",
			ActiveSessionID: "session-1",
			Projects: []desktopstate.ProjectState{
				{ID: "project-1", WorkspaceKey: "project-1", Name: "P1"},
				{ID: "project-2", WorkspaceKey: "project-2", Name: "P2"},
			},
			Sessions: []desktopstate.SessionState{
				{ID: "session-1", ProjectID: "project-1", Workspace: primary},
			},
		},
	}
	ctrl.SetProjectSettings(userstores.NewProjectSettings(repo))
	if err := ctrl.RemoveProject("project-1"); err != nil {
		t.Fatalf("RemoveProject: %v", err)
	}
	if _, stillSaved := repo.saved["project-1"]; stillSaved {
		t.Fatalf("project-1 was not removed from saved config: %#v", repo.saved)
	}
	if _, kept := repo.saved["project-2"]; !kept {
		t.Fatalf("project-2 was unexpectedly removed: %#v", repo.saved)
	}
	ctrl.mu.RLock()
	defer ctrl.mu.RUnlock()
	if len(ctrl.state.Projects) != 1 || ctrl.state.Projects[0].ID != "project-2" {
		t.Fatalf("remaining projects = %#v, want [project-2]", ctrl.state.Projects)
	}
	if ctrl.state.ActiveProjectID != "project-2" || ctrl.state.ActiveSessionID != "" {
		t.Fatalf("active state = (%q, %q), want (project-2, \"\")", ctrl.state.ActiveProjectID, ctrl.state.ActiveSessionID)
	}
	if len(ctrl.state.Sessions) != 1 {
		t.Fatalf("existing session history should stay preserved: %#v", ctrl.state.Sessions)
	}
}

func TestStrictPrimaryFolderResolution(t *testing.T) {
	primary := t.TempDir()
	secondary := t.TempDir()
	project := desktopstate.ProjectState{
		ID: "project-1",
		Folders: []desktopstate.ProjectFolder{
			{Path: filepath.Join(t.TempDir(), "missing-primary"), Primary: true},
			{Path: secondary, Primary: false},
		},
	}
	if _, err := newSessionWorkspaceForProject(project, true); err == nil {
		t.Fatal("missing primary folder must block new sessions instead of falling back to secondary")
	}
	project.Folders[0].Path = primary
	resolved, err := newSessionWorkspaceForProject(project, true)
	if err != nil {
		t.Fatal(err)
	}
	want, err := existingWorkspaceDirectory(primary)
	if err != nil {
		t.Fatal(err)
	}
	if resolved != want {
		t.Fatalf("primary workspace = %q, want canonical %q", resolved, want)
	}
	if _, err := newSessionWorkspace(desktopstate.State{ActiveProjectID: "project-1", Projects: []desktopstate.ProjectState{project}}); err != nil {
		t.Fatalf("newSessionWorkspace with valid primary: %v", err)
	}
}
