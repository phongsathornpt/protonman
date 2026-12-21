package toolcall

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/internal/core/permission"
	"github.com/phongsathornpt/protonman/internal/core/tool"
	"github.com/phongsathornpt/protonman/internal/core/workspace"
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

func TestOutsideWorkspaceWritesForcesAskInAlwaysApprove(t *testing.T) {
	wsDir := t.TempDir()
	outsideDir := t.TempDir()
	ws, err := workspace.New(wsDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	editHandler := &fakeHandler{definition: tool.Definition{
		Name:                "edit",
		Description:         "fake edit",
		Kind:                tool.KindEdit,
		Mutability:          tool.MutabilityMutating,
		PermissionDetailKey: "filePath",
	}}
	prompts := 0
	service := newTestService(t, editHandler, permission.Config{},
		WithMode(permission.ModeAlwaysApprove),
		WithWorkspaceMutationGate(ws),
		WithOutsideWorkspaceWritesAsk(true),
		WithPrompt(func(context.Context, permission.Request) (permission.Resolution, error) {
			prompts++
			return permission.Resolution{Action: permission.ActionAllow}, nil
		}),
	)

	outsideCall, _ := tool.NewCall("e1", "edit", json.RawMessage(`{"filePath":"`+filepath.ToSlash(filepath.Join(outsideDir, "file.txt"))+`"}`))
	if _, err := service.Call(context.Background(), outsideCall); err != nil {
		t.Fatal(err)
	}
	if prompts != 1 {
		t.Fatalf("prompts for outside write = %d, want 1", prompts)
	}

	insideCall, _ := tool.NewCall("e2", "edit", json.RawMessage(`{"filePath":"inside.txt"}`))
	if _, err := service.Call(context.Background(), insideCall); err != nil {
		t.Fatal(err)
	}
	if prompts != 1 {
		t.Fatalf("prompts for inside write = %d, want 1", prompts)
	}

	service.SetOutsideWorkspaceWritesAsk(false)
	if _, err := service.Call(context.Background(), outsideCall); err != nil {
		t.Fatal(err)
	}
	if prompts != 1 {
		t.Fatalf("prompts with outside write ask disabled = %d, want 1", prompts)
	}

	service.SetOutsideWorkspaceWritesAsk(true)
	service.SetAuthorizedRoots(outsideDir)
	if _, err := service.Call(context.Background(), outsideCall); err != nil {
		t.Fatal(err)
	}
	if prompts != 1 {
		t.Fatalf("prompts inside overridden authorized root = %d, want 1", prompts)
	}

	bashHandler := &fakeHandler{definition: tool.Definition{
		Name:                "bash",
		Description:         "fake bash",
		Kind:                tool.KindBash,
		Mutability:          tool.MutabilityMutating,
		PermissionDetailKey: "command",
	}}
	bashPrompts := 0
	bashService := newTestService(t, bashHandler, permission.Config{},
		WithMode(permission.ModeAlwaysApprove),
		WithWorkspaceMutationGate(ws),
		WithOutsideWorkspaceWritesAsk(true),
		WithPrompt(func(context.Context, permission.Request) (permission.Resolution, error) {
			bashPrompts++
			return permission.Resolution{Action: permission.ActionDeny, Reason: "blocked"}, nil
		}),
	)
	outsideBash, _ := tool.NewCall("b1", "bash", json.RawMessage(`{"command":"touch `+filepath.ToSlash(filepath.Join(outsideDir, "x"))+`"}`))
	_, err = bashService.Call(context.Background(), outsideBash)
	if err == nil || !strings.Contains(err.Error(), "blocked") || bashPrompts != 1 {
		t.Fatalf("outside bash err=%v prompts=%d", err, bashPrompts)
	}
}

func TestOutsideWorkspaceWritesGuardsSymlinksAndUnresolvableHome(t *testing.T) {
	wsDir := t.TempDir()
	outsideDir := t.TempDir()
	linkPath := filepath.Join(wsDir, "link")
	if err := os.Symlink(outsideDir, linkPath); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	danglingPath := filepath.Join(wsDir, "dangling")
	if err := os.Symlink(filepath.Join(outsideDir, "missing"), danglingPath); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	ws, err := workspace.New(wsDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	editHandler := &fakeHandler{definition: tool.Definition{
		Name:                "edit",
		Description:         "fake edit",
		Kind:                tool.KindEdit,
		Mutability:          tool.MutabilityMutating,
		PermissionDetailKey: "filePath",
	}}
	prompts := 0
	service := newTestService(t, editHandler, permission.Config{},
		WithMode(permission.ModeAlwaysApprove),
		WithWorkspaceMutationGate(ws),
		WithOutsideWorkspaceWritesAsk(true),
		WithPrompt(func(context.Context, permission.Request) (permission.Resolution, error) {
			prompts++
			return permission.Resolution{Action: permission.ActionAllow}, nil
		}),
	)

	// Symlinked directory pointing outside workspace (non-existent child file).
	symlinkTarget := filepath.ToSlash(filepath.Join(linkPath, "new.txt"))
	symlinkCall, _ := tool.NewCall("s1", "edit", json.RawMessage(`{"filePath":"`+symlinkTarget+`"}`))
	if _, err := service.Call(context.Background(), symlinkCall); err != nil {
		t.Fatal(err)
	}
	if prompts != 1 {
		t.Fatalf("prompts for symlink escape (ws) = %d, want 1", prompts)
	}

	// Same symlink check with explicit authorized roots (must canonicalize before lexical check).
	service.SetAuthorizedRoots(wsDir)
	if _, err := service.Call(context.Background(), symlinkCall); err != nil {
		t.Fatal(err)
	}
	if prompts != 2 {
		t.Fatalf("prompts for symlink escape (authorizedRoots) = %d, want 2", prompts)
	}

	// Dangling symlink pointing outside workspace must fail closed and ask.
	danglingCall, _ := tool.NewCall("s2", "edit", json.RawMessage(`{"filePath":"`+filepath.ToSlash(filepath.Join(danglingPath, "x.txt"))+`"}`))
	if _, err := service.Call(context.Background(), danglingCall); err != nil {
		t.Fatal(err)
	}
	if prompts != 3 {
		t.Fatalf("prompts for dangling symlink = %d, want 3", prompts)
	}

	// Bash touching through symlinked dir must also escalate to ask.
	bashHandler := &fakeHandler{definition: tool.Definition{
		Name:                "bash",
		Description:         "fake bash",
		Kind:                tool.KindBash,
		Mutability:          tool.MutabilityMutating,
		PermissionDetailKey: "command",
	}}
	bashPrompts := 0
	bashService := newTestService(t, bashHandler, permission.Config{},
		WithMode(permission.ModeAlwaysApprove),
		WithWorkspaceMutationGate(ws),
		WithOutsideWorkspaceWritesAsk(true),
		WithPrompt(func(context.Context, permission.Request) (permission.Resolution, error) {
			bashPrompts++
			return permission.Resolution{Action: permission.ActionDeny, Reason: "blocked"}, nil
		}),
	)
	bashService.SetAuthorizedRoots(wsDir)
	symlinkBash, _ := tool.NewCall("b2", "bash", json.RawMessage(`{"command":"touch `+symlinkTarget+`"}`))
	_, err = bashService.Call(context.Background(), symlinkBash)
	if err == nil || !strings.Contains(err.Error(), "blocked") || bashPrompts != 1 {
		t.Fatalf("symlink bash err=%v prompts=%d", err, bashPrompts)
	}

	// Unresolvable ~/ target (empty HOME) must fail closed and ask.
	t.Setenv("HOME", "")
	homeCall, _ := tool.NewCall("h1", "edit", json.RawMessage(`{"filePath":"~/outside.txt"}`))
	if _, err := service.Call(context.Background(), homeCall); err != nil {
		t.Fatal(err)
	}
	if prompts != 4 {
		t.Fatalf("prompts for unresolvable ~/ = %d, want 4", prompts)
	}
}
