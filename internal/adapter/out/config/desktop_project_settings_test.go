package config_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/phongsathornpt/protonman/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/internal/app"
)

func TestUserDesktopProjectSettingsStoreRoundTrip(t *testing.T) {
	home := t.TempDir()
	store := config.NewUserDesktopProjectSettingsStore(home)
	ctx := context.Background()

	empty, err := store.Load(ctx)
	if err != nil {
		t.Fatalf("Load empty: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("empty load = %#v", empty)
	}

	folder := filepath.Join(t.TempDir(), "frontend")
	want := map[string]app.ProjectWorkspaceSettings{
		"workspace-1": {
			WorkspaceKey: "workspace-1",
			Name:         "Design Review",
			Folders: []app.ProjectFolderSettings{
				{Path: filepath.Join(t.TempDir(), "root"), Label: "Workspace", Primary: true},
				{Path: folder, Label: "Frontend", Description: "Dev server at :5173"},
			},
		},
	}
	if err := store.Save(ctx, want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := store.Load(ctx)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	got := loaded["workspace-1"]
	if got.Name != "Design Review" || len(got.Folders) != 2 {
		t.Fatalf("loaded = %#v", got)
	}
	if !got.Folders[0].Primary || got.Folders[1].Path != folder || got.Folders[1].Label != "Frontend" || got.Folders[1].Description != "Dev server at :5173" {
		t.Fatalf("folders = %#v", got.Folders)
	}
}

func TestUserDesktopProjectSettingsStorePreservesPreferences(t *testing.T) {
	home := t.TempDir()
	prefs := config.NewUserDesktopPreferencesStore(home)
	ctx := context.Background()
	if err := prefs.Save(ctx, app.DesktopPreferencesState{PinnedSessions: []string{"session-1"}}); err != nil {
		t.Fatal(err)
	}
	store := config.NewUserDesktopProjectSettingsStore(home)
	root := t.TempDir()
	if err := store.Save(ctx, map[string]app.ProjectWorkspaceSettings{
		"p1": {WorkspaceKey: "p1", Folders: []app.ProjectFolderSettings{{Path: root, Primary: true}}},
	}); err != nil {
		t.Fatal(err)
	}
	loadedPrefs, err := prefs.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(loadedPrefs.PinnedSessions) != 1 || loadedPrefs.PinnedSessions[0] != "session-1" {
		t.Fatalf("preferences were replaced: %#v", loadedPrefs)
	}
}
