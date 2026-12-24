package config_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/packages/shared/userprefs"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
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
	want := map[string]userstores.ProjectWorkspaceSettings{
		"workspace-1": {
			WorkspaceKey: "workspace-1",
			Name:         "Design Review",
			Folders: []userstores.ProjectFolderSettings{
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
	ctx := context.Background()
	if err := userprefs.SaveKey(ctx, home, "desktop.preferences.v1", json.RawMessage(`{"pinnedSessions":["session-1"]}`)); err != nil {
		t.Fatal(err)
	}
	store := config.NewUserDesktopProjectSettingsStore(home)
	root := t.TempDir()
	if err := store.Save(ctx, map[string]userstores.ProjectWorkspaceSettings{
		"p1": {WorkspaceKey: "p1", Folders: []userstores.ProjectFolderSettings{{Path: root, Primary: true}}},
	}); err != nil {
		t.Fatal(err)
	}
	raw, ok, err := userprefs.LoadKey(ctx, home, "desktop.preferences.v1")
	if err != nil || !ok {
		t.Fatalf("LoadKey = %s, %v, %v", raw, ok, err)
	}
	var loadedPrefs struct {
		PinnedSessions []string `json:"pinnedSessions"`
	}
	if err := json.Unmarshal(raw, &loadedPrefs); err != nil {
		t.Fatal(err)
	}
	if len(loadedPrefs.PinnedSessions) != 1 || loadedPrefs.PinnedSessions[0] != "session-1" {
		t.Fatalf("preferences were replaced: %#v", loadedPrefs)
	}
}
