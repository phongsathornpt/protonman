package userstores

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

type memoryProjectSettingsRepository struct {
	state map[string]ProjectWorkspaceSettings
	saved map[string]ProjectWorkspaceSettings
	err   error
}

func (r *memoryProjectSettingsRepository) Load(context.Context) (map[string]ProjectWorkspaceSettings, error) {
	if r.err != nil {
		return nil, r.err
	}
	return CloneProjectSettings(r.state), nil
}

func (r *memoryProjectSettingsRepository) Save(_ context.Context, items map[string]ProjectWorkspaceSettings) error {
	if r.err != nil {
		return r.err
	}
	r.saved = CloneProjectSettings(items)
	return nil
}

func TestProjectSettingsNormalizesFolders(t *testing.T) {
	primary := filepath.Join(t.TempDir(), "project")
	frontend := filepath.Join(t.TempDir(), "frontend")
	normalized, err := NormalizeProjectWorkspaceSettings("project-1", ProjectWorkspaceSettings{
		Name: "  Design Review  ",
		Folders: []ProjectFolderSettings{
			{Path: primary + string(filepath.Separator)},
			{Path: frontend, Label: "Frontend", Description: " Dev server "},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if normalized.WorkspaceKey != "project-1" || normalized.Name != "Design Review" {
		t.Fatalf("normalized metadata = %#v", normalized)
	}
	if len(normalized.Folders) != 2 {
		t.Fatalf("folders = %#v", normalized.Folders)
	}
	if !normalized.Folders[0].Primary || normalized.Folders[0].Label != "Workspace" {
		t.Fatalf("primary folder = %#v", normalized.Folders[0])
	}
	if normalized.Folders[0].Path != filepath.Clean(primary) {
		t.Fatalf("primary path = %q, want clean %q", normalized.Folders[0].Path, filepath.Clean(primary))
	}
	if normalized.Folders[1].Primary || normalized.Folders[1].Label != "Frontend" || normalized.Folders[1].Description != "Dev server" {
		t.Fatalf("secondary folder = %#v", normalized.Folders[1])
	}
}

func TestProjectSettingsRejectsInvalidFolders(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		item ProjectWorkspaceSettings
	}{
		{name: "empty folders", item: ProjectWorkspaceSettings{}},
		{name: "relative path", item: ProjectWorkspaceSettings{Folders: []ProjectFolderSettings{{Path: "relative"}}}},
		{name: "duplicate path", item: ProjectWorkspaceSettings{Folders: []ProjectFolderSettings{{Path: dir, Primary: true}, {Path: dir}}}},
		{name: "multiple primary", item: ProjectWorkspaceSettings{Folders: []ProjectFolderSettings{{Path: dir, Primary: true}, {Path: filepath.Join(dir, "second"), Primary: true}}}},
		{name: "key mismatch", item: ProjectWorkspaceSettings{WorkspaceKey: "other", Folders: []ProjectFolderSettings{{Path: dir}}}},
		{name: "too long name", item: ProjectWorkspaceSettings{Name: strings.Repeat("x", maxProjectNameRunes+1), Folders: []ProjectFolderSettings{{Path: dir}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NormalizeProjectWorkspaceSettings("project-1", tc.item); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestProjectSettingsServiceLoadsAndSavesClones(t *testing.T) {
	dir := t.TempDir()
	repo := &memoryProjectSettingsRepository{state: map[string]ProjectWorkspaceSettings{
		"project-1": {WorkspaceKey: "project-1", Name: "Project", Folders: []ProjectFolderSettings{{Path: dir, Primary: true}}},
	}}
	service := NewProjectSettings(repo)
	if !service.Available() {
		t.Fatal("service should be available with a repository")
	}
	loaded, err := service.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	loaded["project-1"].Folders[0].Path = "/mutated"
	if repo.state["project-1"].Folders[0].Path != dir {
		t.Fatal("Load did not return a defensive copy")
	}

	update := map[string]ProjectWorkspaceSettings{
		"project-1": {Name: "Updated", Folders: []ProjectFolderSettings{{Path: dir}}},
	}
	if err := service.Save(context.Background(), update); err != nil {
		t.Fatal(err)
	}
	update["project-1"].Folders[0].Path = "/mutated"
	if repo.saved["project-1"].Folders[0].Path != dir || !repo.saved["project-1"].Folders[0].Primary {
		t.Fatalf("saved settings = %#v", repo.saved)
	}
}

func TestProjectSettingsUnavailable(t *testing.T) {
	service := NewProjectSettings(nil)
	if service.Available() {
		t.Fatal("zero service must be unavailable")
	}
	if _, err := service.Load(context.Background()); err == nil {
		t.Fatal("expected unavailable error")
	}
	if err := service.Save(context.Background(), nil); err == nil {
		t.Fatal("expected unavailable error")
	}
}
