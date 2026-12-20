package acp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/phongsathornpt/protonman/internal/app"
	"github.com/phongsathornpt/protonman/internal/core/permission"
	"github.com/phongsathornpt/protonman/internal/core/tool"
	"github.com/phongsathornpt/protonman/internal/engine/toolcall"
)

func TestDispatchPermissionsGetAndSave(t *testing.T) {
	saved := 0
	server, err := New(nil, nil, nil)
	if err == nil {
		t.Fatal("expected nil dependencies to fail")
	}
	// Build a minimal server with a valid service/registry for dispatch tests.
	registry := acpRegistry{handler: acpHandler{definition: tool.Definition{Name: "read", Description: "read", Kind: tool.KindRead}}}
	policy, _ := permission.NewPolicy(permission.Config{})
	service, err := toolcall.NewService(registry, policy, toolcall.WithMode(permission.ModeAsk))
	if err != nil {
		t.Fatal(err)
	}
	control := PermissionsControl{
		Get: func(context.Context) (ProtonmanPermissionsResult, error) {
			return ProtonmanPermissionsResult{Mode: "ask", DefaultAction: "ask", Approval: PermissionApprovalInfo{SessionGrants: true, InteractiveReview: true, OutsideWorkspaceWrites: true}}, nil
		},
		Save: func(_ context.Context, params ProtonmanPermissionsResult) (ProtonmanPermissionsResult, error) {
			saved++
			params.Mode = "plan"
			return params, nil
		},
	}
	server, err = New(service, registry, nil, WithPermissionsControl(control))
	if err != nil {
		t.Fatal(err)
	}
	result, handled, err := server.dispatchPermissions(context.Background(), RPCRequest{Method: methodPermissionsGet})
	if err != nil || !handled {
		t.Fatalf("get handled=%v err=%v", handled, err)
	}
	got, ok := result.(ProtonmanPermissionsResult)
	if !ok || got.Mode != "ask" || got.Rules == nil || got.ProtectedPaths == nil {
		t.Fatalf("get result = %#v", result)
	}

	params, _ := json.Marshal(ProtonmanPermissionsResult{
		Mode: "ask", DefaultAction: "ask",
		Rules:    []PermissionRuleInfo{{Action: "allow", Tool: "read", Pattern: "src/**"}},
		Approval: PermissionApprovalInfo{SessionGrants: false, InteractiveReview: false, OutsideWorkspaceWrites: true},
	})
	result, handled, err = server.dispatchPermissions(context.Background(), RPCRequest{Method: methodPermissionsSave, Params: params})
	if err != nil || !handled {
		t.Fatalf("save handled=%v err=%v", handled, err)
	}
	got, ok = result.(ProtonmanPermissionsResult)
	if !ok || saved != 1 || got.Mode != "plan" || len(got.Rules) != 1 {
		t.Fatalf("save result = %#v saved=%d", result, saved)
	}

	// Resident sessions receive live behavior switches.
	sess := NewSession("session-1", "/tmp", service, registry, nil, nil, app.Agents{})
	server.mu.Lock()
	server.sessions["session-1"] = sess
	server.mu.Unlock()
	server.applySessionPermissionState(got)
	if sess.service.SessionGrantsEnabled() {
		t.Fatal("session grants were not disabled on resident session")
	}
}

func TestPermissionsControlUnavailable(t *testing.T) {
	registry := acpRegistry{handler: acpHandler{definition: tool.Definition{Name: "read", Description: "read", Kind: tool.KindRead}}}
	policy, _ := permission.NewPolicy(permission.Config{})
	service, _ := toolcall.NewService(registry, policy)
	server, err := New(service, registry, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, handled, err := server.dispatchPermissions(context.Background(), RPCRequest{Method: methodPermissionsGet}); !handled || err == nil {
		t.Fatalf("unavailable get handled=%v err=%v", handled, err)
	}
	if server.interactiveReviewEnabled() != true {
		t.Fatal("interactive review should default to enabled")
	}
}
