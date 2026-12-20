//go:build desktop || desktop_gio

package controller

import (
	"context"
	"testing"
)

func TestPermissionSettingsWireConversion(t *testing.T) {
	snapshot := PermissionSettingsSnapshot{
		Mode:          "plan",
		DefaultAction: "ask",
		Rules: []PermissionRuleSnapshot{
			{Action: "deny", Tool: "bash", Pattern: "rm -rf /", PatternMode: "glob"},
		},
		ProtectedPaths: []string{".env"},
		Approval: PermissionApprovalSnapshot{
			SessionGrants:          false,
			InteractiveReview:      true,
			OutsideWorkspaceWrites: false,
		},
	}
	wire := permissionSettingsToWire(snapshot)
	back := permissionSettingsFromWire(wire)
	if back.Mode != "plan" || back.DefaultAction != "ask" || len(back.Rules) != 1 || back.Rules[0].Action != "deny" {
		t.Fatalf("round trip = %#v", back)
	}
	if len(back.ProtectedPaths) != 1 || back.ProtectedPaths[0] != ".env" {
		t.Fatalf("protected paths = %#v", back.ProtectedPaths)
	}
	if back.Approval != snapshot.Approval {
		t.Fatalf("approval = %#v, want %#v", back.Approval, snapshot.Approval)
	}
	clone := clonePermissionSettingsSnapshot(snapshot)
	clone.Rules[0].Pattern = "mutated"
	clone.ProtectedPaths[0] = "mutated"
	if snapshot.Rules[0].Pattern != "rm -rf /" || snapshot.ProtectedPaths[0] != ".env" {
		t.Fatal("clone mutated original snapshot")
	}
}

func TestSavePermissionSettingsRequiresConnectedRuntime(t *testing.T) {
	ctrl := &controller{ctx: context.Background(), permissionSettings: defaultPermissionSettingsSnapshot()}
	if err := ctrl.SavePermissionSettings(defaultPermissionSettingsSnapshot()); err == nil {
		t.Fatal("expected unavailable runtime error")
	}
	if ctrl.permissionSettings.Mode != "ask" {
		t.Fatalf("default mode = %q, want ask", ctrl.permissionSettings.Mode)
	}
	done := make(chan error, 1)
	ctrl.SavePermissionSettingsAsync(defaultPermissionSettingsSnapshot(), func(err error) {
		done <- err
	})
	if err := <-done; err == nil {
		t.Fatal("expected unavailable runtime error from async save")
	}
	if ctrl.permissionSettingsSaving {
		t.Fatal("permissionSettingsSaving should remain false after failed async save")
	}
}
