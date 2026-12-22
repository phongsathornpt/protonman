package app

import (
	"context"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
)

type memoryPermissionSettingsRepository struct {
	settings permission.Settings
	saved    permission.Settings
	err      error
}

func (r *memoryPermissionSettingsRepository) Load(context.Context) (permission.Settings, error) {
	if r.err != nil {
		return permission.Settings{}, r.err
	}
	return ClonePermissionSettings(r.settings), nil
}

func (r *memoryPermissionSettingsRepository) Save(_ context.Context, settings permission.Settings) error {
	if r.err != nil {
		return r.err
	}
	r.saved = ClonePermissionSettings(settings)
	return nil
}

func TestPermissionSettingsNormalizesRulesAndProtectedPaths(t *testing.T) {
	settings, err := NormalizePermissionSettings(permission.Settings{
		Mode:    permission.ModeAlwaysApprove,
		Default: permission.ActionAsk,
		Rules: []permission.Rule{
			{Action: permission.ActionDeny, Tool: permission.ToolBash, Pattern: "rm -rf /", PatternMode: permission.PatternModeGlob},
			{Action: permission.ActionAllow, Tool: permission.ToolRead, Pattern: "src/**"},
			{Action: permission.ActionDeny, Tool: permission.ToolBash, Pattern: "rm -rf /", PatternMode: permission.PatternModeGlob},
		},
		ProtectedPaths: []string{" .env ", "**/*.pem", ".env"},
		Approval:       permission.DefaultApprovalConfig(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if settings.Mode != permission.ModeAlwaysApprove || settings.Default != permission.ActionAsk {
		t.Fatalf("settings mode/default = %v/%v", settings.Mode, settings.Default)
	}
	if len(settings.Rules) != 2 {
		t.Fatalf("rules = %#v, want deduped 2", settings.Rules)
	}
	if settings.Rules[1].Tool != permission.ToolRead || settings.Rules[1].Pattern != "src/**" || settings.Rules[1].PatternMode != permission.PatternModeGlob {
		t.Fatalf("normalized read rule = %#v", settings.Rules[1])
	}
	if len(settings.ProtectedPaths) != 2 || settings.ProtectedPaths[0] != ".env" {
		t.Fatalf("protected paths = %#v", settings.ProtectedPaths)
	}
}

func TestPermissionSettingsRejectsInvalidInputs(t *testing.T) {
	cases := []permission.Settings{
		{Default: permission.ActionAsk, Rules: []permission.Rule{{Action: permission.ActionAllow, Tool: "unknown", Pattern: "*"}}},
		{Default: permission.ActionAsk, ProtectedPaths: []string{""}},
		{Default: permission.ActionAsk, ProtectedPaths: []string{"line1\nline2"}},
	}
	for index, settings := range cases {
		if _, err := NormalizePermissionSettings(settings); err == nil {
			t.Fatalf("case %d: expected validation error", index)
		}
	}
}

func TestPermissionSettingsServiceRoundTripClones(t *testing.T) {
	repo := &memoryPermissionSettingsRepository{settings: permission.Settings{
		Mode:           permission.ModeDeny,
		Default:        permission.ActionAsk,
		Rules:          []permission.Rule{{Action: permission.ActionDeny, Tool: permission.ToolBash, Pattern: "*"}},
		ProtectedPaths: []string{".env"},
		Approval:       permission.DefaultApprovalConfig(),
	}}
	service := NewPermissionSettings(repo)
	if !service.Available() {
		t.Fatal("service should be available")
	}
	loaded, err := service.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	loaded.Rules[0].Pattern = "mutated"
	loaded.ProtectedPaths[0] = "mutated"
	if repo.settings.Rules[0].Pattern != "*" || repo.settings.ProtectedPaths[0] != ".env" {
		t.Fatal("Load did not return defensive copy")
	}
	update := permission.Settings{
		Mode:           permission.ModeAlwaysApprove,
		Default:        permission.ActionDeny,
		Rules:          []permission.Rule{{Action: permission.ActionAllow, Tool: permission.ToolRead, Pattern: "src/**"}},
		ProtectedPaths: []string{"secrets/**"},
		Approval:       permission.DefaultApprovalConfig(),
	}
	if err := service.Save(context.Background(), update); err != nil {
		t.Fatal(err)
	}
	update.Rules[0].Pattern = "mutated"
	if repo.saved.Rules[0].Pattern != "src/**" || repo.saved.Mode != permission.ModeAlwaysApprove {
		t.Fatalf("saved = %#v", repo.saved)
	}
}
