package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/acp"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/workspace"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
)

func TestPermissionSettingsWireConversionRoundTrip(t *testing.T) {
	wire := acp.ProtonmanPermissionsResult{
		Mode:          "plan",
		DefaultAction: "ask",
		Rules: []acp.PermissionRuleInfo{
			{Action: "deny", Tool: "bash", Pattern: "rm -rf /", PatternMode: "glob"},
			{Action: "allow", Tool: "web", Pattern: "docs.example.com", PatternMode: "domain"},
		},
		ProtectedPaths: []string{".env", "**/*.pem"},
		Approval: acp.PermissionApprovalInfo{
			SessionGrants:          false,
			InteractiveReview:      true,
			OutsideWorkspaceWrites: false,
		},
	}
	settings, err := permissionSettingsFromResult(wire)
	if err != nil {
		t.Fatal(err)
	}
	if settings.Mode != permission.ModeDeny || len(settings.Rules) != 2 || settings.Rules[1].PatternMode != permission.PatternModeDomain {
		t.Fatalf("parsed settings = %#v", settings)
	}
	back := permissionSettingsResult(settings)
	if back.Mode != "plan" || back.DefaultAction != "ask" || len(back.Rules) != 2 || len(back.ProtectedPaths) != 2 {
		t.Fatalf("round trip = %#v", back)
	}
	if back.Approval.SessionGrants || !back.Approval.InteractiveReview || back.Approval.OutsideWorkspaceWrites {
		t.Fatalf("approval round trip = %#v", back.Approval)
	}
}

func TestApplyRuntimePermissionSettingsUpdatesConfigAndService(t *testing.T) {
	runtimeState := &appRuntime{
		service: &toolcall.Service{},
		config:  config.DefaultSnapshot(),
	}
	settings := permission.Settings{
		Mode:           permission.ModeAlwaysApprove,
		Default:        permission.ActionDeny,
		Rules:          []permission.Rule{{Action: permission.ActionAllow, Tool: permission.ToolRead, Pattern: "src/**"}},
		ProtectedPaths: []string{".env"},
		Approval:       permission.ApprovalConfig{SessionGrants: false, InteractiveReview: false, OutsideWorkspaceWrites: true},
	}
	if err := applyRuntimePermissionSettings(runtimeState, settings); err != nil {
		t.Fatal(err)
	}
	if runtimeState.service.Mode() != permission.ModeAlwaysApprove || runtimeState.service.SessionGrantsEnabled() {
		t.Fatalf("service mode=%v grants=%v", runtimeState.service.Mode(), runtimeState.service.SessionGrantsEnabled())
	}
	runtimeState.configMu.RLock()
	defer runtimeState.configMu.RUnlock()
	if runtimeState.config.Mode != permission.ModeAlwaysApprove || runtimeState.config.Permission.Default != permission.ActionDeny {
		t.Fatalf("config permission = %#v mode=%v", runtimeState.config.Permission, runtimeState.config.Mode)
	}
	if len(runtimeState.config.ProtectedPaths) != 1 || runtimeState.config.ProtectedPaths[0] != ".env" {
		t.Fatalf("config protected paths = %#v", runtimeState.config.ProtectedPaths)
	}
	if runtimeState.config.Approval.SessionGrants || runtimeState.config.Approval.InteractiveReview || !runtimeState.config.Approval.OutsideWorkspaceWrites {
		t.Fatalf("config approval = %#v", runtimeState.config.Approval)
	}
}

type emptyTestRegistry struct{}

func (emptyTestRegistry) Lookup(string) (tool.Handler, bool) { return nil, false }
func (emptyTestRegistry) Definitions() []tool.Definition     { return nil }

func TestApplyRuntimePermissionSettingsUpdatesWorkspacesAndRollsBack(t *testing.T) {
	primaryDir := t.TempDir()
	sessionDir := t.TempDir()
	primaryWS, err := workspace.New(primaryDir, []string{".git/**"})
	if err != nil {
		t.Fatal(err)
	}
	sessionWS, err := workspace.New(sessionDir, []string{".git/**"})
	if err != nil {
		t.Fatal(err)
	}
	policy, err := permission.NewPolicy(permission.Config{Default: permission.ActionAsk})
	if err != nil {
		t.Fatal(err)
	}
	service, err := toolcall.NewService(emptyTestRegistry{}, policy, toolcall.WithMode(permission.ModeAsk))
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultSnapshot()
	cfg.Mode = permission.ModeAsk
	cfg.ProtectedPaths = []string{".git/**"}
	runtimeState := &appRuntime{
		service:       service,
		config:        cfg,
		workspaceRoot: primaryWS,
	}
	runtimeState.trackSessionWorkspace(sessionWS)

	next := permission.Settings{
		Mode:           permission.ModeAlwaysApprove,
		Default:        permission.ActionAsk,
		ProtectedPaths: []string{".env", "**/*.pem"},
		Approval:       permission.ApprovalConfig{SessionGrants: false, InteractiveReview: true, OutsideWorkspaceWrites: false},
	}
	if err := applyRuntimePermissionSettings(runtimeState, next); err != nil {
		t.Fatal(err)
	}
	if service.OutsideWorkspaceWritesAsk() {
		t.Fatal("OutsideWorkspaceWritesAsk stayed true after disabling")
	}
	if !primaryWS.IsProtected(filepath.Join(primaryDir, ".env")) || !sessionWS.IsProtected(filepath.Join(sessionDir, "secret.pem")) {
		t.Fatal("live workspaces did not receive updated protected paths")
	}

	invalid := next
	invalid.Mode = permission.ModeDeny
	invalid.ProtectedPaths = []string{filepath.Join(t.TempDir(), "outside.env")}
	if err := applyRuntimePermissionSettings(runtimeState, invalid); err == nil {
		t.Fatal("expected invalid outside protected path to fail")
	}
	if service.Mode() != permission.ModeAlwaysApprove || !primaryWS.IsProtected(filepath.Join(primaryDir, ".env")) {
		t.Fatal("failed apply mutated live runtime state")
	}

	// Simulate store.Save failure using a regular file as homeDir so config save fails.
	blockingFile := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blockingFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	runtimeState.homeDir = blockingFile
	control := acpPermissionsControl(runtimeState)
	if _, err := control.Save(context.Background(), acp.ProtonmanPermissionsResult{
		Mode:           "plan",
		DefaultAction:  "deny",
		ProtectedPaths: []string{"secrets/**"},
		Approval:       acp.PermissionApprovalInfo{SessionGrants: true, InteractiveReview: false, OutsideWorkspaceWrites: true},
	}); err == nil {
		t.Fatal("expected save failure with non-directory homeDir")
	}
	if service.Mode() != permission.ModeAlwaysApprove || service.OutsideWorkspaceWritesAsk() || !primaryWS.IsProtected(filepath.Join(primaryDir, ".env")) {
		t.Fatal("save failure did not roll back live runtime state")
	}
}
