package main

import (
	"testing"

	"github.com/phongsathornpt/protonman/internal/adapter/in/acp"
	"github.com/phongsathornpt/protonman/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/internal/core/permission"
	"github.com/phongsathornpt/protonman/internal/engine/toolcall"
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
