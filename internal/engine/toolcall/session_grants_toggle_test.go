package toolcall

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/phongsathornpt/protonman/internal/core/permission"
	"github.com/phongsathornpt/protonman/internal/core/tool"
)

func TestSessionGrantsCanBeDisabledLive(t *testing.T) {
	handler := &fakeHandler{definition: tool.Definition{
		Name:                "read",
		Description:         "fake reader",
		Kind:                tool.KindRead,
		Mutability:          tool.MutabilityReadOnly,
		PermissionDetailKey: "path",
	}}
	promptCalls := 0
	service := newTestService(t, handler, permission.Config{}, WithPrompt(func(context.Context, permission.Request) (permission.Resolution, error) {
		promptCalls++
		return permission.Resolution{Action: permission.ActionAllow, Scope: permission.GrantScopeSession}, nil
	}))
	call, err := tool.NewCall("read-1", "read", json.RawMessage(`{"path":"main.go"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Call(context.Background(), call); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Call(context.Background(), call); err != nil {
		t.Fatal(err)
	}
	if promptCalls != 1 {
		t.Fatalf("prompt calls with grants enabled = %d, want 1", promptCalls)
	}

	service.SetSessionGrantsEnabled(false)
	if service.SessionGrantsEnabled() {
		t.Fatal("SessionGrantsEnabled() = true after disabling")
	}
	if _, err := service.Call(context.Background(), call); err != nil {
		t.Fatal(err)
	}
	if promptCalls != 2 {
		t.Fatalf("prompt calls with grants disabled = %d, want 2", promptCalls)
	}
	clone := service.Clone()
	if clone.SessionGrantsEnabled() {
		t.Fatal("Clone did not preserve disabled session grants")
	}
}
