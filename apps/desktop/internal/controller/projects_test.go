//go:build desktop_wails

package controller

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

func TestProjectSessionsPreservesProtonSessions(t *testing.T) {
	state := desktopstate.State{
		ActiveSessionID: "proton-session",
		ActiveProjectID: "project",
		Projects: []desktopstate.ProjectState{{
			ID: "project", Name: "Project", DefaultAgentID: ProtonmanAgentID, AgentIDs: []string{ProtonmanAgentID},
		}},
		Sessions: []desktopstate.SessionState{
			{ID: "proton-session", ProjectID: "project", AgentID: ProtonmanAgentID, Title: "Proton"},
		},
	}
	next := projectSessions(state, ProtonmanAgentID, []acpSession{
		{ID: "proton-session", Title: "Proton updated"},
		{ID: "proton-new", Title: "New proton", WorkspaceKey: "project"},
	}, "")
	if len(next.Sessions) != 2 {
		t.Fatalf("sessions = %#v", next.Sessions)
	}
	if next.Sessions[0].AgentID != ProtonmanAgentID || next.Sessions[0].Title != "Proton updated" {
		t.Fatalf("proton projection = %#v", next.Sessions[0])
	}
}

func TestUnifiedLocalProjectsAcrossRuntimes(t *testing.T) {
	dir := t.TempDir()
	hexKey := sessionWorkspaceKey(canonicalWorkspacePath(dir))
	state := desktopstate.State{
		Projects: []desktopstate.ProjectState{{
			ID:             hexKey,
			Name:           "proton-legacy",
			WorkspaceKey:   hexKey,
			DefaultAgentID: ProtonmanAgentID,
			AgentIDs:       []string{ProtonmanAgentID},
			Folders:        []desktopstate.ProjectFolder{{Path: dir, Primary: true, Label: "Workspace"}},
		}},
	}
	state = projectSessions(state, ProtonmanAgentID, []acpSession{
		{ID: "pm-1", Cwd: dir, WorkspaceKey: hexKey, WorkspaceName: "proton"},
	}, "")
	state = projectSessions(state, "antigravity", []acpSession{
		{ID: "agy-1", Cwd: dir},
		{ID: "agy-empty", Cwd: ""},
	}, dir)
	state = addLocalSession(state, "pm-2", dir, ProtonmanAgentID)
	state = projectSessions(state, "ssh:dev", []acpSession{
		{ID: "ssh-1", Cwd: dir},
	}, "")

	wantLocalID := "workspace:" + canonicalWorkspacePath(dir)
	var localMatches, unscopedMatches, remoteMatches int
	for _, p := range state.Projects {
		switch p.ID {
		case wantLocalID:
			localMatches++
			if !slices.Contains(p.AgentIDs, ProtonmanAgentID) || !slices.Contains(p.AgentIDs, "antigravity") {
				t.Fatalf("unified project missing agents: %#v", p.AgentIDs)
			}
			if p.WorkspaceKey != hexKey {
				t.Fatalf("unified project workspaceKey = %q, want legacy %q", p.WorkspaceKey, hexKey)
			}
		case UnscopedProjectID:
			unscopedMatches++
			if p.Name != UnscopedProjectName {
				t.Fatalf("unscoped project name = %q, want %q", p.Name, UnscopedProjectName)
			}
		case "ssh:dev:" + wantLocalID:
			remoteMatches++
		default:
			t.Fatalf("unexpected project entry: %#v", p)
		}
	}
	if localMatches != 1 || unscopedMatches != 1 || remoteMatches != 1 {
		t.Fatalf("counts local=%d unscoped=%d remote=%d projects=%#v", localMatches, unscopedMatches, remoteMatches, state.Projects)
	}
	if state.Projects[len(state.Projects)-1].ID != UnscopedProjectID {
		t.Fatalf("unscoped project must sort last: %#v", state.Projects)
	}
	for _, s := range state.Sessions {
		if s.ID == "agy-empty" && s.ProjectID != UnscopedProjectID {
			t.Fatalf("empty cwd third-party session should be unscoped, got %#v", s)
		}
		if s.ID == "pm-1" && s.WorkspaceKey != hexKey {
			t.Fatalf("protonman session workspaceKey mutated: %#v", s)
		}
	}
}

func TestLegacyProjectSettingsOverlayAndSavePreserveHexKey(t *testing.T) {
	dir := t.TempDir()
	extra := t.TempDir()
	canon := canonicalWorkspacePath(dir)
	hexKey := sessionWorkspaceKey(canon)
	repo := &fakeProjectSettingsRepository{state: map[string]userstores.ProjectWorkspaceSettings{
		hexKey: {
			WorkspaceKey: hexKey,
			Name:         "Proton Core",
			Folders: []userstores.ProjectFolderSettings{
				{Path: dir, Label: "Workspace", Primary: true},
				{Path: extra, Label: "Docs"},
			},
		},
	}}
	ctrl := &controller{
		ctx: context.Background(),
		state: desktopstate.State{
			Projects: []desktopstate.ProjectState{{
				ID:             "workspace:" + canon,
				Name:           filepath.Base(dir),
				WorkspaceKey:   "workspace:" + canon,
				DefaultAgentID: "antigravity",
				Folders:        []desktopstate.ProjectFolder{{Path: dir, Primary: true}},
			}},
		},
	}
	ctrl.SetProjectSettings(userstores.NewProjectSettings(repo))
	proj := ctrl.state.Projects[0]
	if proj.Name != "Proton Core" || proj.WorkspaceKey != hexKey || len(proj.Folders) != 2 {
		t.Fatalf("legacy settings did not overlay unified project: %#v", proj)
	}
	if err := ctrl.SaveProjectSettings(userstores.ProjectWorkspaceSettings{
		WorkspaceKey: proj.ID,
		Name:         "Proton Core v2",
		Folders:      []userstores.ProjectFolderSettings{{Path: dir, Label: "Workspace", Primary: true}},
	}); err != nil {
		t.Fatalf("SaveProjectSettings failed: %v", err)
	}
	if len(repo.saved) != 1 {
		t.Fatalf("expected legacy key updated in place, saved=%#v", repo.saved)
	}
	if got, ok := repo.saved[hexKey]; !ok || got.Name != "Proton Core v2" {
		t.Fatalf("legacy key entry = (%#v, %v)", got, ok)
	}
	if err := ctrl.SaveProjectSettings(userstores.ProjectWorkspaceSettings{
		WorkspaceKey: UnscopedProjectID,
		Name:         "Nope",
		Folders:      []userstores.ProjectFolderSettings{{Path: dir, Primary: true}},
	}); err == nil {
		t.Fatal("expected SaveProjectSettings to reject UnscopedProjectID")
	}
}
