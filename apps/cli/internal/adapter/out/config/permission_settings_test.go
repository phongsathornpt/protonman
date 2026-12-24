package config_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/packages/shared/userprefs"
)

func TestUserPermissionSettingsStoreRoundTrip(t *testing.T) {
	home := t.TempDir()
	store := config.NewUserPermissionSettingsStore(home)
	ctx := context.Background()

	defaults, err := store.Load(ctx)
	if err != nil {
		t.Fatalf("Load defaults: %v", err)
	}
	if defaults.Mode != permission.ModeAsk || defaults.Default != permission.ActionAsk {
		t.Fatalf("defaults = %#v", defaults)
	}
	if !defaults.Approval.SessionGrants || !defaults.Approval.InteractiveReview || !defaults.Approval.OutsideWorkspaceWrites {
		t.Fatalf("default approval = %#v, want all enabled", defaults.Approval)
	}

	want := permission.Settings{
		Mode:    permission.ModeDeny,
		Default: permission.ActionAsk,
		Rules: []permission.Rule{
			{Action: permission.ActionDeny, Tool: permission.ToolBash, Pattern: "rm -rf /", PatternMode: permission.PatternModeGlob},
			{Action: permission.ActionAllow, Tool: permission.ToolWeb, Pattern: "docs.example.com", PatternMode: permission.PatternModeDomain},
		},
		ProtectedPaths: []string{".env", "**/*.pem"},
		Approval: permission.ApprovalConfig{
			SessionGrants:          false,
			InteractiveReview:      true,
			OutsideWorkspaceWrites: false,
		},
	}
	if err := store.Save(ctx, want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := store.Load(ctx)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Mode != want.Mode || got.Default != want.Default || len(got.Rules) != 2 || len(got.ProtectedPaths) != 2 {
		t.Fatalf("loaded = %#v", got)
	}
	if got.Rules[0].Action != permission.ActionDeny || got.Rules[0].Tool != permission.ToolBash || got.Rules[0].Pattern != "rm -rf /" {
		t.Fatalf("rule 0 = %#v", got.Rules[0])
	}
	if got.Rules[1].PatternMode != permission.PatternModeDomain || got.Rules[1].Pattern != "docs.example.com" {
		t.Fatalf("rule 1 = %#v", got.Rules[1])
	}
	if got.Approval != want.Approval {
		t.Fatalf("approval = %#v, want %#v", got.Approval, want.Approval)
	}
	if got.ProtectedPaths[0] != ".env" || got.ProtectedPaths[1] != "**/*.pem" {
		t.Fatalf("protected paths = %#v", got.ProtectedPaths)
	}
}

func TestUserPermissionSettingsStorePreservesOtherPreferences(t *testing.T) {
	home := t.TempDir()
	ctx := context.Background()
	if err := userprefs.SaveKey(ctx, home, "desktop.preferences.v1", json.RawMessage(`{"pinnedSessions":["session-1"]}`)); err != nil {
		t.Fatal(err)
	}
	store := config.NewUserPermissionSettingsStore(home)
	if err := store.Save(ctx, permission.Settings{
		Mode:     permission.ModeAlwaysApprove,
		Default:  permission.ActionAsk,
		Approval: permission.DefaultApprovalConfig(),
	}); err != nil {
		t.Fatal(err)
	}
	raw, ok, err := userprefs.LoadKey(ctx, home, "desktop.preferences.v1")
	if err != nil || !ok {
		t.Fatalf("LoadKey = %s, %v, %v", raw, ok, err)
	}
	var loaded struct {
		PinnedSessions []string `json:"pinnedSessions"`
	}
	if err := json.Unmarshal(raw, &loaded); err != nil {
		t.Fatal(err)
	}
	if len(loaded.PinnedSessions) != 1 || loaded.PinnedSessions[0] != "session-1" {
		t.Fatalf("preferences lost: %#v", loaded)
	}
}
