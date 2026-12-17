package config_test

import (
	"context"
	"testing"

	"github.com/phongsathornpt/protonman/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/internal/app"
)

func TestUserDesktopPreferencesStore(t *testing.T) {
	tempHome := t.TempDir()
	store := config.NewUserDesktopPreferencesStore(tempHome)
	ctx := context.Background()

	// Initial load from empty config
	state, err := store.Load(ctx)
	if err != nil {
		t.Fatalf("Load on empty config: %v", err)
	}
	if len(state.PinnedSessions) != 0 {
		t.Fatalf("expected 0 pinned sessions, got %d", len(state.PinnedSessions))
	}

	// Save preferences
	toSave := app.DesktopPreferencesState{
		PinnedSessions: []string{"sess-abc", "sess-xyz"},
		CustomTitles:   map[string]string{"sess-abc": "Feature A"},
		FilterMode:     "pinned",
	}
	if err := store.Save(ctx, toSave); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Reload and verify
	loaded, err := store.Load(ctx)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if len(loaded.PinnedSessions) != 2 || loaded.PinnedSessions[0] != "sess-abc" {
		t.Fatalf("unexpected pinned sessions: %+v", loaded.PinnedSessions)
	}
	if loaded.CustomTitles["sess-abc"] != "Feature A" {
		t.Fatalf("unexpected custom title: %+v", loaded.CustomTitles)
	}
	if loaded.FilterMode != "pinned" {
		t.Fatalf("unexpected filterMode: %s", loaded.FilterMode)
	}
	loaded.RightBar = map[string]app.DesktopRightBarState{
		"sess-abc": {Open: true, WidthDp: 420, ViewMode: "tools", ToolsFilter: "failed", InspectorTab: 1, ExpandedToolIDs: []string{"tool-1"}},
	}
	if err := store.Save(ctx, loaded); err != nil {
		t.Fatalf("Save with right bar: %v", err)
	}
	reloaded, err := store.Load(ctx)
	if err != nil {
		t.Fatalf("Load with right bar: %v", err)
	}
	rb := reloaded.RightBar["sess-abc"]
	if !rb.Open || rb.WidthDp != 420 || rb.ViewMode != "tools" || len(rb.ExpandedToolIDs) != 1 {
		t.Fatalf("right bar preference did not round-trip: %+v", rb)
	}
}
