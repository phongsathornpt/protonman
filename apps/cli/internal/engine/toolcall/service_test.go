package toolcall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/workspace"
	usecase "github.com/phongsathornpt/protonman/packages/proton-sdk/usecase"
)

type fakeHandler struct {
	definition       tool.Definition
	calls            int
	err              error
	firstErr         error
	waitForContext   bool
	shouldPanic      bool
	structuredOutput json.RawMessage
	sha256           string
}

func (h *fakeHandler) Definition() tool.Definition {
	return h.definition
}

func (h *fakeHandler) Execute(ctx context.Context, call tool.Call) (tool.Result, error) {
	h.calls++
	result := tool.Result{
		CallID:           call.ID,
		ToolName:         call.Name,
		Output:           "executed",
		StructuredOutput: append(json.RawMessage(nil), h.structuredOutput...),
		SHA256:           h.sha256,
	}
	if h.shouldPanic {
		panic("handler secret")
	}
	if h.waitForContext {
		<-ctx.Done()
		return result, ctx.Err()
	}
	if h.calls == 1 && h.firstErr != nil {
		return result, h.firstErr
	}
	return result, h.err
}

type fakeRegistry struct {
	handler *fakeHandler
}

func (r *fakeRegistry) Lookup(name string) (tool.Handler, bool) {
	if r.handler.definition.Name != name {
		return nil, false
	}
	return r.handler, true
}

func (r *fakeRegistry) Definitions() []tool.Definition {
	return []tool.Definition{r.handler.definition}
}

type refreshingValidatorRegistry struct {
	handler          *fakeHandler
	replacement      *fakeHandler
	validatorLookups int
}

func (r *refreshingValidatorRegistry) Lookup(name string) (tool.Handler, bool) {
	if r.handler == nil || r.handler.definition.Name != name {
		return nil, false
	}
	return r.handler, true
}

func (r *refreshingValidatorRegistry) Definitions() []tool.Definition {
	if r.handler == nil {
		return []tool.Definition{}
	}
	return []tool.Definition{r.handler.definition}
}

func (r *refreshingValidatorRegistry) LookupSnapshot(name string) (tool.HandlerSnapshot, bool) {
	if r.handler == nil || r.handler.definition.Name != name {
		return tool.HandlerSnapshot{}, false
	}
	validators, err := compileDefinitionValidators(r.handler.Definition())
	if err != nil {
		return tool.HandlerSnapshot{}, false
	}
	snapshot := tool.HandlerSnapshot{
		Handler: r.handler, Definition: r.handler.Definition(),
		InputValidator: validators.input, OutputValidator: validators.output,
		ValidatorsCompiled: true,
	}
	if r.replacement != nil {
		r.handler = r.replacement
		r.replacement = nil
	}
	return snapshot, true
}

func (r *refreshingValidatorRegistry) CompiledValidators(name string) (*usecase.ToolSchemaValidator, *usecase.ToolSchemaValidator, bool) {
	r.validatorLookups++
	if r.handler == nil || r.handler.definition.Name != name {
		return nil, nil, false
	}
	validators, err := compileDefinitionValidators(r.handler.Definition())
	if err != nil {
		return nil, nil, false
	}
	return validators.input, validators.output, true
}

type cachedValidatorRegistry struct {
	handler *fakeHandler
}

func (r cachedValidatorRegistry) Lookup(name string) (tool.Handler, bool) {
	if r.handler == nil || r.handler.definition.Name != name {
		return nil, false
	}
	return r.handler, true
}

func (r cachedValidatorRegistry) Definitions() []tool.Definition {
	return []tool.Definition{r.handler.definition}
}

func (r cachedValidatorRegistry) CompiledValidators(string) (*usecase.ToolSchemaValidator, *usecase.ToolSchemaValidator, bool) {
	return nil, nil, true
}

func TestNewServiceReusesRegistryCompiledValidators(t *testing.T) {
	handler := &fakeHandler{definition: tool.Definition{
		Name:        "cached",
		Description: "cached contract",
		Kind:        tool.KindRead,
		Mutability:  tool.MutabilityReadOnly,
		InputSchema: map[string]any{"type": "object", "required": "malformed"},
	}}
	policy, err := permission.NewPolicy(permission.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewService(cachedValidatorRegistry{handler: handler}, policy); err != nil {
		t.Fatalf("NewService() recompiled cached schema: %v", err)
	}
}

func newTestService(t *testing.T, handler *fakeHandler, policyConfig permission.Config, options ...Option) *Service {
	t.Helper()
	policy, err := permission.NewPolicy(policyConfig)
	if err != nil {
		t.Fatalf("NewPolicy() error = %v", err)
	}
	service, err := NewService(&fakeRegistry{handler: handler}, policy, options...)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	return service
}

func testCall(t *testing.T) tool.Call {
	t.Helper()
	call, err := tool.NewCall("call-1", "bash", json.RawMessage(`{"command":"printf ok"}`))
	if err != nil {
		t.Fatalf("NewCall() error = %v", err)
	}
	return call
}

func TestCallDeniedBeforeHandler(t *testing.T) {
	handler := &fakeHandler{
		definition: tool.Definition{
			Name:                "bash",
			Description:         "fake shell",
			Kind:                tool.KindBash,
			PermissionDetailKey: "command",
		},
	}
	service := newTestService(t, handler, permission.Config{
		Rules: []permission.Rule{{
			Action:  permission.ActionDeny,
			Tool:    permission.ToolBash,
			Pattern: "printf *",
		}},
	})

	result, err := service.Call(context.Background(), testCall(t))
	if !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("Call() error = %v, want permission denied", err)
	}
	if !result.Denied {
		t.Fatal("Call() result.Denied = false, want true")
	}
	if result.Failure == nil || result.Failure.Code != tool.ErrorCodePermissionDenied {
		t.Fatalf("Call() failure = %#v, want permission_denied", result.Failure)
	}
	if handler.calls != 0 {
		t.Fatalf("handler calls = %d, want 0", handler.calls)
	}
}

func TestCallPromptsAndExecutesOnce(t *testing.T) {
	handler := &fakeHandler{
		definition: tool.Definition{
			Name:                "bash",
			Description:         "fake shell",
			Kind:                tool.KindBash,
			PermissionDetailKey: "command",
		},
	}
	promptCalls := 0
	service := newTestService(t, handler, permission.Config{}, WithPrompt(func(_ context.Context, request permission.Request) (permission.Resolution, error) {
		promptCalls++
		if request.Detail != "printf ok" {
			t.Fatalf("prompt detail = %q, want printf ok", request.Detail)
		}
		return permission.Resolution{
			Action: permission.ActionAllow,
			Reason: "test approval",
		}, nil
	}))

	result, err := service.Call(context.Background(), testCall(t))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if result.Output != "executed" {
		t.Fatalf("Call() output = %q, want executed", result.Output)
	}
	if promptCalls != 1 || handler.calls != 1 {
		t.Fatalf("prompt calls = %d, handler calls = %d, want 1 and 1", promptCalls, handler.calls)
	}
}

func TestCallPolicyAllowSkipsPrompt(t *testing.T) {
	handler := &fakeHandler{
		definition: tool.Definition{
			Name:                "bash",
			Description:         "fake shell",
			Kind:                tool.KindBash,
			PermissionDetailKey: "command",
		},
	}
	service := newTestService(t, handler, permission.Config{
		Rules: []permission.Rule{{
			Action: permission.ActionAllow,
			Tool:   permission.ToolBash,
		}},
	}, WithPrompt(func(context.Context, permission.Request) (permission.Resolution, error) {
		t.Fatal("prompt called for statically allowed request")
		return permission.Resolution{}, nil
	}))

	if _, err := service.Call(context.Background(), testCall(t)); err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if handler.calls != 1 {
		t.Fatalf("handler calls = %d, want 1", handler.calls)
	}
}

func TestCallSessionGrantDoesNotChangeMode(t *testing.T) {
	handler := &fakeHandler{
		definition: tool.Definition{
			Name:                "bash",
			Description:         "fake shell",
			Kind:                tool.KindBash,
			PermissionDetailKey: "command",
		},
	}
	promptCalls := 0
	service := newTestService(t, handler, permission.Config{}, WithPrompt(func(context.Context, permission.Request) (permission.Resolution, error) {
		promptCalls++
		return permission.Resolution{
			Action: permission.ActionAllow,
			Scope:  permission.GrantScopeSession,
		}, nil
	}))

	if _, err := service.Call(context.Background(), testCall(t)); err != nil {
		t.Fatalf("first Call() error = %v", err)
	}
	if _, err := service.Call(context.Background(), testCall(t)); err != nil {
		t.Fatalf("second Call() error = %v", err)
	}
	if promptCalls != 1 {
		t.Fatalf("prompt calls = %d, want 1", promptCalls)
	}
	if service.Mode() != permission.ModeAsk {
		t.Fatalf("service mode = %s, want ask", service.Mode())
	}
}

func TestCallDenyModeOverridesSessionGrant(t *testing.T) {
	handler := &fakeHandler{
		definition: tool.Definition{
			Name:                "bash",
			Description:         "fake shell",
			Kind:                tool.KindBash,
			PermissionDetailKey: "command",
		},
	}
	service := newTestService(t, handler, permission.Config{}, WithPrompt(func(context.Context, permission.Request) (permission.Resolution, error) {
		return permission.Resolution{
			Action: permission.ActionAllow,
			Scope:  permission.GrantScopeSession,
		}, nil
	}))

	if _, err := service.Call(context.Background(), testCall(t)); err != nil {
		t.Fatalf("first Call() error = %v", err)
	}
	if err := service.SetMode(permission.ModeDeny); err != nil {
		t.Fatalf("SetMode() error = %v", err)
	}
	result, err := service.Call(context.Background(), testCall(t))
	if !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("Call() error = %v, want permission denied", err)
	}
	if !result.Denied {
		t.Fatal("Call() result.Denied = false, want true")
	}
	if handler.calls != 1 {
		t.Fatalf("handler calls = %d, want 1", handler.calls)
	}
}

func TestCallPropagatesPermissionPromptCancellation(t *testing.T) {
	handler := &fakeHandler{
		definition: tool.Definition{
			Name:                "bash",
			Description:         "fake shell",
			Kind:                tool.KindBash,
			PermissionDetailKey: "command",
		},
	}
	service := newTestService(t, handler, permission.Config{}, WithPrompt(func(context.Context, permission.Request) (permission.Resolution, error) {
		return permission.Resolution{}, context.Canceled
	}))

	result, err := service.Call(context.Background(), testCall(t))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Call() error = %v, want context canceled", err)
	}
	if result.Failure == nil || result.Failure.Code != tool.ErrorCodeCanceled {
		t.Fatalf("Call() failure = %#v, want canceled", result.Failure)
	}
	if handler.calls != 0 {
		t.Fatalf("handler calls = %d, want 0", handler.calls)
	}
}

func TestCallAppliesExecutionTimeout(t *testing.T) {
	handler := &fakeHandler{
		definition: tool.Definition{
			Name:                "bash",
			Description:         "fake shell",
			Kind:                tool.KindBash,
			PermissionDetailKey: "command",
		},
		waitForContext: true,
	}
	service := newTestService(t, handler, permission.Config{
		Rules: []permission.Rule{{
			Action: permission.ActionAllow,
			Tool:   permission.ToolBash,
		}},
	}, WithExecutionTimeout(20*time.Millisecond))

	result, err := service.Call(context.Background(), testCall(t))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Call() error = %v, want deadline exceeded", err)
	}
	if result.Failure == nil || result.Failure.Code != tool.ErrorCodeDeadlineExceeded {
		t.Fatalf("Call() failure = %#v, want deadline_exceeded", result.Failure)
	}
}

func TestCallStartsExecutionTimeoutAfterPermission(t *testing.T) {
	handler := &fakeHandler{
		definition: tool.Definition{
			Name:                "bash",
			Description:         "fake shell",
			Kind:                tool.KindBash,
			PermissionDetailKey: "command",
		},
		waitForContext: true,
	}
	permissionDelay := 30 * time.Millisecond
	service := newTestService(t, handler, permission.Config{},
		WithPermissionTimeout(200*time.Millisecond),
		WithExecutionTimeout(20*time.Millisecond),
		WithPrompt(func(ctx context.Context, _ permission.Request) (permission.Resolution, error) {
			select {
			case <-time.After(permissionDelay):
				return permission.Resolution{Action: permission.ActionAllow}, nil
			case <-ctx.Done():
				return permission.Resolution{}, ctx.Err()
			}
		}),
	)

	startedAt := time.Now()
	result, err := service.Call(context.Background(), testCall(t))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Call() error = %v, want execution deadline exceeded", err)
	}
	if result.Failure == nil || result.Failure.Code != tool.ErrorCodeDeadlineExceeded {
		t.Fatalf("Call() failure = %#v, want deadline_exceeded", result.Failure)
	}
	if handler.calls != 1 {
		t.Fatalf("handler calls = %d, want 1 after permission", handler.calls)
	}
	if elapsed := time.Since(startedAt); elapsed < permissionDelay {
		t.Fatalf("Call() completed in %s, want permission delay to elapse", elapsed)
	}
}

func TestCallAppliesPermissionTimeoutBeforeHandler(t *testing.T) {
	handler := &fakeHandler{
		definition: tool.Definition{
			Name:                "bash",
			Description:         "fake shell",
			Kind:                tool.KindBash,
			PermissionDetailKey: "command",
		},
	}
	service := newTestService(t, handler, permission.Config{},
		WithPermissionTimeout(20*time.Millisecond),
		WithPrompt(func(ctx context.Context, _ permission.Request) (permission.Resolution, error) {
			<-ctx.Done()
			return permission.Resolution{}, ctx.Err()
		}),
	)

	result, err := service.Call(context.Background(), testCall(t))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Call() error = %v, want permission deadline exceeded", err)
	}
	if result.Failure == nil || result.Failure.Code != tool.ErrorCodeDeadlineExceeded {
		t.Fatalf("Call() failure = %#v, want deadline_exceeded", result.Failure)
	}
	if handler.calls != 0 {
		t.Fatalf("handler calls = %d, want 0 before permission completes", handler.calls)
	}
}

func TestCallRecoversHandlerPanic(t *testing.T) {
	handler := &fakeHandler{
		definition: tool.Definition{
			Name:        "bash",
			Description: "fake shell",
			Kind:        tool.KindBash,
		},
		shouldPanic: true,
	}
	service := newTestService(t, handler, permission.Config{
		Rules: []permission.Rule{{
			Action: permission.ActionAllow,
			Tool:   permission.ToolBash,
		}},
	})

	result, err := service.Call(context.Background(), testCall(t))
	if err == nil {
		t.Fatal("Call() error = nil, want recovered handler failure")
	}
	if got, want := err.Error(), "execute bash: tool handler panicked"; got != want {
		t.Fatalf("Call() error = %q, want %q", got, want)
	}
	if result.Failure == nil || result.Failure.Code != tool.ErrorCodeExecution {
		t.Fatalf("Call() failure = %#v, want execution_error", result.Failure)
	}
}

func TestAuthorizeDowngradesIneligibleSessionScope(t *testing.T) {
	handler := &fakeHandler{definition: tool.Definition{Name: "bash", Description: "fake shell", Kind: tool.KindBash, PermissionDetailKey: "command"}}
	service := newTestService(t, handler, permission.Config{}, WithPrompt(func(context.Context, permission.Request) (permission.Resolution, error) {
		return permission.Resolution{Action: permission.ActionAllow, Scope: permission.GrantScopeSession}, nil
	}))
	resolution, err := service.authorize(context.Background(), permission.Request{
		ToolName: "bash", ToolKind: permission.ToolBash, Detail: "touch file.go",
		Effect: tool.CommandEffectMutating, Risk: tool.CommandRiskNormal,
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolution.Scope != permission.GrantScopeOnce {
		t.Fatalf("scope = %s, want once for ineligible session grant", resolution.Scope)
	}
}

func TestCallSessionGrantFingerprintIncludesArguments(t *testing.T) {
	handler := &fakeHandler{definition: tool.Definition{Name: "read", Description: "fake reader", Kind: tool.KindRead, Mutability: tool.MutabilityReadOnly, PermissionDetailKey: "path"}}
	promptCalls := 0
	service := newTestService(t, handler, permission.Config{}, WithPrompt(func(context.Context, permission.Request) (permission.Resolution, error) {
		promptCalls++
		return permission.Resolution{Action: permission.ActionAllow, Scope: permission.GrantScopeSession}, nil
	}))
	first, _ := tool.NewCall("read-1", "read", json.RawMessage(`{"path":"main.go","offset":0}`))
	second, _ := tool.NewCall("read-2", "read", json.RawMessage(`{"path":"main.go","offset":128}`))
	if _, err := service.Call(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Call(context.Background(), second); err != nil {
		t.Fatal(err)
	}
	if promptCalls != 2 {
		t.Fatalf("prompt calls = %d, want 2 for same detail with different arguments", promptCalls)
	}
}

func TestCallSessionGrantIsNarrowToExactRequest(t *testing.T) {
	handler := &fakeHandler{
		definition: tool.Definition{
			Name:                "bash",
			Description:         "fake shell",
			Kind:                tool.KindBash,
			PermissionDetailKey: "command",
		},
	}
	promptCalls := 0
	service := newTestService(t, handler, permission.Config{}, WithPrompt(func(context.Context, permission.Request) (permission.Resolution, error) {
		promptCalls++
		return permission.Resolution{
			Action: permission.ActionAllow,
			Scope:  permission.GrantScopeSession,
		}, nil
	}))

	if _, err := service.Call(context.Background(), testCall(t)); err != nil {
		t.Fatalf("first Call() error = %v", err)
	}
	otherCall, err := tool.NewCall("call-2", "bash", json.RawMessage(`{"command":"printf other"}`))
	if err != nil {
		t.Fatalf("NewCall() error = %v", err)
	}
	if _, err := service.Call(context.Background(), otherCall); err != nil {
		t.Fatalf("second Call() error = %v", err)
	}
	if promptCalls != 2 {
		t.Fatalf("prompt calls = %d, want 2", promptCalls)
	}
}

func TestCloneDoesNotCopySessionGrants(t *testing.T) {
	handler := &fakeHandler{
		definition: tool.Definition{
			Name:                "bash",
			Description:         "fake shell",
			Kind:                tool.KindBash,
			PermissionDetailKey: "command",
		},
	}
	promptCalls := 0
	service := newTestService(t, handler, permission.Config{}, WithPrompt(func(context.Context, permission.Request) (permission.Resolution, error) {
		promptCalls++
		return permission.Resolution{
			Action: permission.ActionAllow,
			Scope:  permission.GrantScopeSession,
		}, nil
	}))

	if _, err := service.Call(context.Background(), testCall(t)); err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	clone := service.Clone()
	if clone == nil {
		t.Fatal("Clone() returned nil")
	}
	if _, err := clone.Call(context.Background(), testCall(t)); err != nil {
		t.Fatalf("clone Call() error = %v", err)
	}
	if promptCalls != 2 {
		t.Fatalf("prompt calls = %d, want 2", promptCalls)
	}
}

func TestCallPropagatesStructuredHandlerFailure(t *testing.T) {
	handler := &fakeHandler{
		definition: tool.Definition{
			Name:                "read",
			Description:         "fake reader",
			Kind:                tool.KindRead,
			PermissionDetailKey: "path",
		},
		err: tool.WrapToolError(tool.ErrorCodeNotFound, "read target missing", errors.New("no such file")),
	}
	service := newTestService(t, handler, permission.Config{
		Rules: []permission.Rule{{
			Action: permission.ActionAllow,
			Tool:   permission.ToolRead,
		}},
	})
	call, err := tool.NewCall("call-1", "read", json.RawMessage(`{"path":"missing.txt"}`))
	if err != nil {
		t.Fatalf("NewCall() error = %v", err)
	}

	result, err := service.Call(context.Background(), call)
	if err == nil {
		t.Fatal("Call() error = nil, want handler error")
	}
	if result.Failure == nil || result.Failure.Code != tool.ErrorCodeNotFound {
		t.Fatalf("Call() failure = %#v, want not_found", result.Failure)
	}
}

type fakeDetailedHandler struct {
	fakeHandler
	customDetail string
}

func (h *fakeDetailedHandler) PermissionDetail(_ json.RawMessage) string {
	return h.customDetail
}

func TestCallUsesDetailProvider(t *testing.T) {
	handler := &fakeDetailedHandler{
		fakeHandler: fakeHandler{
			definition: tool.Definition{
				Name:                "edit",
				Description:         "fake patch",
				Kind:                tool.KindEdit,
				PermissionDetailKey: "patch",
			},
		},
		customDetail: "main.go",
	}
	policyConfig := permission.Config{
		Rules: []permission.Rule{{
			Action:  permission.ActionAllow,
			Tool:    permission.ToolEdit,
			Pattern: "*.go",
		}},
	}
	policy, err := permission.NewPolicy(policyConfig)
	if err != nil {
		t.Fatalf("NewPolicy() error = %v", err)
	}

	// Supply handler via a registry that returns fakeDetailedHandler
	call, err := tool.NewCall("call-patch", "edit", json.RawMessage(`{"action":"patch","patch":"*** Begin Patch\n*** End Patch"}`))
	if err != nil {
		t.Fatalf("NewCall() error = %v", err)
	}

	customRegistry := &customHandlerRegistry{handler: handler}
	serviceWithCustom, err := NewService(customRegistry, policy)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}

	result, err := serviceWithCustom.Call(context.Background(), call)
	if err != nil {
		t.Fatalf("Call() error = %v, want allow from custom detail matching *.go", err)
	}
	if result.Output != "executed" {
		t.Fatalf("result output = %q, want executed", result.Output)
	}
}

type customHandlerRegistry struct {
	handler tool.Handler
}

func (r *customHandlerRegistry) Lookup(name string) (tool.Handler, bool) {
	if r.handler.Definition().Name != name {
		return nil, false
	}
	return r.handler, true
}

func (r *customHandlerRegistry) Definitions() []tool.Definition {
	return []tool.Definition{r.handler.Definition()}
}

func TestTaskMetadataPermissionDistinguishesStatusFromStructuralChanges(t *testing.T) {
	handler := &fakeHandler{definition: tool.Definition{Name: "todo", Description: "update tasks", Kind: tool.KindTask, Mutability: tool.MutabilityMutating}}
	prompted := 0
	service := newTestService(t, handler, permission.Config{}, WithMode(permission.ModeAsk), WithPrompt(func(context.Context, permission.Request) (permission.Resolution, error) {
		prompted++
		return permission.Resolution{Action: permission.ActionAllow, Scope: permission.GrantScopeSession}, nil
	}))

	statusCall, err := tool.NewCall("todo-status", "todo", json.RawMessage(`{"action":"update","expected_revision":1,"operations":[{"op":"set_status","id":"a","status":"completed"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Call(context.Background(), statusCall); err != nil {
		t.Fatalf("status-only task call: %v", err)
	}
	if prompted != 0 {
		t.Fatalf("status-only task metadata prompted %d times, want 0", prompted)
	}

	for index, args := range []json.RawMessage{
		json.RawMessage(`{"expected_revision":1,"operations":[{"op":"add","id":"b","text":"new","status":"pending"}]}`),
		json.RawMessage(`{"expected_revision":1,"operations":[{"op":"set_text","id":"a","text":"renamed"}]}`),
		json.RawMessage(`{"expected_revision":1,"operations":[{"op":"remove","id":"a"}]}`),
		json.RawMessage(`{"expected_revision":1,"operations":[{"op":"set_status","id":"a","status":"completed"},{"op":"remove","id":"b"}]}`),
	} {
		var object map[string]any
		if err := json.Unmarshal(args, &object); err != nil {
			t.Fatal(err)
		}
		object["action"] = "update"
		canonicalArgs, _ := json.Marshal(object)
		call, err := tool.NewCall(fmt.Sprintf("todo-structural-%d", index), "todo", canonicalArgs)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.Call(context.Background(), call); err != nil {
			t.Fatalf("structural task call %d: %v", index, err)
		}
	}
	if prompted != 4 {
		t.Fatalf("structural task metadata prompted %d times, want 4", prompted)
	}
	if err := service.SetMode(permission.ModeDeny); err != nil {
		t.Fatal(err)
	}
	statusCall.ID = "todo-status-denied"
	if _, err := service.Call(context.Background(), statusCall); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("deny mode error = %v", err)
	}
}

func TestTodoGetMetadataAutoAllowedInAskMode(t *testing.T) {
	handler := &fakeHandler{definition: tool.Definition{Name: "todo", Description: "read tasks", Kind: tool.KindTask, Mutability: tool.MutabilityReadOnly}}
	prompted := 0
	service := newTestService(t, handler, permission.Config{}, WithMode(permission.ModeAsk), WithPrompt(func(context.Context, permission.Request) (permission.Resolution, error) {
		prompted++
		return permission.Resolution{Action: permission.ActionAllow}, nil
	}))
	call, err := tool.NewCall("todo-get", "todo", json.RawMessage(`{"action":"get"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Call(context.Background(), call); err != nil {
		t.Fatalf("todo get: %v", err)
	}
	if prompted != 0 {
		t.Fatalf("todo get prompted %d times, want 0", prompted)
	}
}

type slowCallerBoundedHandler struct{}

func (slowCallerBoundedHandler) Definition() tool.Definition {
	return tool.Definition{
		Name:                   "subagent",
		Description:            "long-running orchestration",
		Kind:                   tool.KindRead,
		Mutability:             tool.MutabilityMutating,
		ExecutionTimeoutPolicy: tool.ExecutionTimeoutCallerBounded,
	}
}

func (slowCallerBoundedHandler) Execute(ctx context.Context, call tool.Call) (tool.Result, error) {
	select {
	case <-time.After(30 * time.Millisecond):
		return tool.Result{CallID: call.ID, ToolName: call.Name, Output: "done"}, nil
	case <-ctx.Done():
		return tool.Result{}, ctx.Err()
	}
}

type singleHandlerRegistry struct{ handler tool.Handler }

func (r singleHandlerRegistry) Lookup(name string) (tool.Handler, bool) {
	if r.handler == nil || r.handler.Definition().Name != name {
		return nil, false
	}
	return r.handler, true
}
func (r singleHandlerRegistry) Definitions() []tool.Definition {
	return []tool.Definition{r.handler.Definition()}
}

func TestCallerBoundedToolBypassesGenericExecutionTimeout(t *testing.T) {
	policy, err := permission.NewPolicy(permission.Config{Default: permission.ActionAllow})
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(singleHandlerRegistry{handler: slowCallerBoundedHandler{}}, policy, WithExecutionTimeout(10*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	call, err := tool.NewCall("delegate-1", "subagent", json.RawMessage(`{"action":"wait"}`))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, err := service.Call(ctx, call); err != nil {
		t.Fatalf("Call() error = %v, caller-bounded tool should not use service timeout", err)
	}
	if elapsed := time.Since(started); elapsed < 25*time.Millisecond {
		t.Fatalf("Call() elapsed = %v, test did not exceed generic timeout", elapsed)
	}
}

func TestServiceValidatesInputSchemaBeforePermissionAndExecution(t *testing.T) {
	handler := &fakeHandler{definition: tool.Definition{
		Name: "read", Description: "read file", Kind: tool.KindRead,
		InputSchema: map[string]any{
			"type":                 "object",
			"properties":           map[string]any{"path": map[string]any{"type": "string"}},
			"required":             []string{"path"},
			"additionalProperties": false,
		},
	}}
	prompted := 0
	service := newTestService(t, handler, permission.Config{}, WithMode(permission.ModeAsk), WithPrompt(func(context.Context, permission.Request) (permission.Resolution, error) {
		prompted++
		return permission.Resolution{Action: permission.ActionAllow}, nil
	}))
	invalid, _ := tool.NewCall("bad-input", "read", json.RawMessage(`{}`))
	result, err := service.Call(context.Background(), invalid)
	var toolErr *tool.ToolError
	if !errors.As(err, &toolErr) || toolErr.Code != tool.ErrorCodeInvalidArguments {
		t.Fatalf("invalid input error = %v", err)
	}
	if result.Failure == nil || result.Failure.Code != tool.ErrorCodeInvalidArguments {
		t.Fatalf("invalid input failure = %#v", result.Failure)
	}
	if prompted != 0 || handler.calls != 0 {
		t.Fatalf("invalid input prompted=%d handler_calls=%d, want both 0", prompted, handler.calls)
	}

	valid, _ := tool.NewCall("good-input", "read", json.RawMessage(`{"path":"README.md"}`))
	if _, err := service.Call(context.Background(), valid); err != nil {
		t.Fatalf("valid input call: %v", err)
	}
	if prompted != 1 || handler.calls != 1 {
		t.Fatalf("valid input prompted=%d handler_calls=%d, want both 1", prompted, handler.calls)
	}
}

func TestServiceUsesCurrentValidatorAfterDynamicSchemaRefresh(t *testing.T) {
	handler := &fakeHandler{definition: tool.Definition{
		Name: "dynamic", Description: "dynamic tool", Kind: tool.KindRead,
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"old": map[string]any{"type": "string"}},
			"required":   []string{"old"}, "additionalProperties": false,
		},
	}}
	registry := &refreshingValidatorRegistry{handler: handler}
	policy, err := permission.NewPolicy(permission.Config{
		Rules: []permission.Rule{{Action: permission.ActionAllow, Tool: permission.ToolRead}},
	})
	if err != nil {
		t.Fatalf("NewPolicy() error = %v", err)
	}
	service, err := NewService(registry, policy)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}

	handler.definition.InputSchema = map[string]any{
		"type":       "object",
		"properties": map[string]any{"current": map[string]any{"type": "string"}},
		"required":   []string{"current"}, "additionalProperties": false,
	}
	currentCall, err := tool.NewCall("current-schema", "dynamic", json.RawMessage(`{"current":"value"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Call(context.Background(), currentCall); err != nil {
		t.Fatalf("Call() rejected refreshed schema: %v", err)
	}

	staleCall, err := tool.NewCall("stale-schema", "dynamic", json.RawMessage(`{"old":"value"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Call(context.Background(), staleCall); err == nil {
		t.Fatal("Call() accepted arguments from the replaced schema")
	}
	if handler.calls != 1 {
		t.Fatalf("handler calls = %d, want only the refreshed-schema call", handler.calls)
	}
	if registry.validatorLookups != 0 {
		t.Fatalf("registry validator lookups = %d, want snapshot validators", registry.validatorLookups)
	}
}

func TestServiceKeepsLookupSnapshotValidatorBoundToHandler(t *testing.T) {
	oldHandler := &fakeHandler{definition: tool.Definition{
		Name: "dynamic", Description: "dynamic tool", Kind: tool.KindRead,
		InputSchema: map[string]any{
			"type": "object", "properties": map[string]any{"old": map[string]any{"type": "string"}},
			"required": []string{"old"}, "additionalProperties": false,
		},
	}}
	newHandler := &fakeHandler{definition: tool.Definition{
		Name: "dynamic", Description: "dynamic tool", Kind: tool.KindRead,
		InputSchema: map[string]any{
			"type": "object", "properties": map[string]any{"current": map[string]any{"type": "string"}},
			"required": []string{"current"}, "additionalProperties": false,
		},
	}}
	registry := &refreshingValidatorRegistry{handler: oldHandler}
	policy, err := permission.NewPolicy(permission.Config{
		Rules: []permission.Rule{{Action: permission.ActionAllow, Tool: permission.ToolRead}},
	})
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(registry, policy)
	if err != nil {
		t.Fatal(err)
	}
	registry.replacement = newHandler
	call, err := tool.NewCall("old-snapshot", "dynamic", json.RawMessage(`{"old":"value"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Call(context.Background(), call); err != nil {
		t.Fatalf("Call() mixed handler and validator generations: %v", err)
	}
	if oldHandler.calls != 1 || newHandler.calls != 0 {
		t.Fatalf("handler calls old=%d new=%d, want only old handler", oldHandler.calls, newHandler.calls)
	}
	if registry.validatorLookups != 0 {
		t.Fatalf("registry validator lookups = %d, want atomic snapshot", registry.validatorLookups)
	}
}

func TestServiceValidatesStructuredOutputSchema(t *testing.T) {
	handler := &fakeHandler{
		definition: tool.Definition{
			Name: "structured", Description: "structured output", Kind: tool.KindRead,
			OutputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"count": map[string]any{"type": "number"}},
				"required":   []any{"count"},
			},
		},
		structuredOutput: json.RawMessage(`{"count":3}`),
	}
	service := newTestService(t, handler, permission.Config{Rules: []permission.Rule{{Action: permission.ActionAllow, Tool: permission.ToolRead}}})
	call, err := tool.NewCall("call-structured", "structured", json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Call(context.Background(), call); err != nil {
		t.Fatalf("Call() error = %v", err)
	}

	handler.structuredOutput = json.RawMessage(`{"count":"three"}`)
	result, err := service.Call(context.Background(), call)
	if err == nil {
		t.Fatal("Call() error = nil, want output schema failure")
	}
	if result.Failure == nil || result.Failure.Code != tool.ErrorCodeInvalidOutput {
		t.Fatalf("failure = %#v, want invalid_output", result.Failure)
	}
	if !strings.Contains(err.Error(), "at '/count'") || !strings.Contains(err.Error(), "want number") {
		t.Fatalf("output schema error missing validation detail: %v", err)
	}
}

func TestDestructiveBashSessionGrantIsOneShot(t *testing.T) {
	handler := &fakeHandler{definition: tool.Definition{Name: "bash", Description: "fake shell", Kind: tool.KindBash, PermissionDetailKey: "command"}}
	promptCalls := 0
	service := newTestService(t, handler, permission.Config{}, WithPrompt(func(_ context.Context, req permission.Request) (permission.Resolution, error) {
		promptCalls++
		if req.Risk != tool.CommandRiskDestructive {
			t.Fatalf("request risk = %q, want destructive", req.Risk)
		}
		return permission.Resolution{Action: permission.ActionAllow, Scope: permission.GrantScopeSession}, nil
	}))
	call, err := tool.NewCall("danger-1", "bash", json.RawMessage(`{"command":"git reset --hard HEAD"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Call(context.Background(), call); err != nil {
		t.Fatal(err)
	}
	call.ID = "danger-2"
	if _, err := service.Call(context.Background(), call); err != nil {
		t.Fatal(err)
	}
	if promptCalls != 2 {
		t.Fatalf("prompt calls = %d, want 2 for destructive one-shot approvals", promptCalls)
	}
}

func TestRemoteDestructiveRiskReachesPermissionPrompt(t *testing.T) {
	handler := &fakeHandler{definition: tool.Definition{Name: "bash", Description: "fake shell", Kind: tool.KindBash, PermissionDetailKey: "command"}}
	service := newTestService(t, handler, permission.Config{}, WithPrompt(func(_ context.Context, req permission.Request) (permission.Resolution, error) {
		if req.Risk != tool.CommandRiskRemoteDestructive {
			t.Fatalf("request risk = %q, want remote destructive", req.Risk)
		}
		if req.Scope != tool.CommandScopeRemote {
			t.Fatalf("request scope = %q, want remote", req.Scope)
		}
		return permission.Resolution{Action: permission.ActionAllow, Scope: permission.GrantScopeOnce}, nil
	}))
	call, err := tool.NewCall("force-push", "bash", json.RawMessage(`{"command":"git push --force origin main"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Call(context.Background(), call); err != nil {
		t.Fatal(err)
	}
}

func TestServiceWorkspaceMutationGateBlocksMutatingHandler(t *testing.T) {
	ws, err := workspace.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	release, err := ws.AcquireMutation(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	handler := &fakeHandler{definition: tool.Definition{Name: "bash", Description: "fake shell", Kind: tool.KindBash, Mutability: tool.MutabilityMutating, PermissionDetailKey: "command"}}
	service := newTestService(t, handler, permission.Config{}, WithMode(permission.ModeAlwaysApprove), WithWorkspaceMutationGate(ws))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	call, _ := tool.NewCall("gate-mut", "bash", json.RawMessage(`{"command":"touch file.txt"}`))
	if _, err := service.Call(ctx, call); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Call() error = %v, want mutation gate deadline", err)
	}
	if handler.calls != 0 {
		t.Fatalf("handler calls = %d, want 0 while gate is held", handler.calls)
	}
}

func TestServiceWorkspaceMutationGateDoesNotBlockReadOnlyCall(t *testing.T) {
	ws, err := workspace.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	release, err := ws.AcquireMutation(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	handler := &fakeHandler{definition: tool.Definition{Name: "read", Description: "fake read", Kind: tool.KindRead, Mutability: tool.MutabilityReadOnly, PermissionDetailKey: "path"}}
	service := newTestService(t, handler, permission.Config{}, WithMode(permission.ModeAlwaysApprove), WithWorkspaceMutationGate(ws))
	call, _ := tool.NewCall("gate-read", "read", json.RawMessage(`{"path":"file.txt"}`))
	if _, err := service.Call(context.Background(), call); err != nil {
		t.Fatalf("read-only call blocked by mutation gate: %v", err)
	}
	if handler.calls != 1 {
		t.Fatalf("handler calls = %d, want 1", handler.calls)
	}
}

func TestCallNormalizesZeroArgumentPayloadsBeforeValidation(t *testing.T) {
	for _, raw := range []string{`{}`, ``, `   `, `null`, `{"reason":"checking tasks"}`, `{"query":"running"}`} {
		t.Run(fmt.Sprintf("%q", raw), func(t *testing.T) {
			handler := &fakeHandler{definition: tool.Definition{
				Name: "zero", Description: "zero args", Kind: tool.KindRead,
				Mutability: tool.MutabilityReadOnly, InputSchema: tool.NoArgumentsSchema(),
			}}
			service := newTestService(t, handler, permission.Config{}, WithMode(permission.ModeAlwaysApprove))
			call := tool.Call{ID: "zero-1", Name: "zero", Arguments: json.RawMessage(raw)}
			if _, err := service.Call(context.Background(), call); err != nil {
				t.Fatalf("Call(%q) error = %v", raw, err)
			}
			if handler.calls != 1 {
				t.Fatalf("handler calls = %d, want 1", handler.calls)
			}
		})
	}
}

func TestCallRejectsNonObjectZeroArgumentPayloads(t *testing.T) {
	for _, raw := range []string{`[]`, `""`, `1`, `true`} {
		t.Run(raw, func(t *testing.T) {
			handler := &fakeHandler{definition: tool.Definition{
				Name: "zero", Description: "zero args", Kind: tool.KindRead,
				Mutability: tool.MutabilityReadOnly, InputSchema: tool.NoArgumentsSchema(),
			}}
			service := newTestService(t, handler, permission.Config{}, WithMode(permission.ModeAlwaysApprove))
			call, err := tool.NewCall("zero-1", "zero", json.RawMessage(raw))
			if err != nil {
				t.Fatalf("NewCall(%q) error = %v", raw, err)
			}
			result, err := service.Call(context.Background(), call)
			if err == nil || result.Failure == nil || result.Failure.Code != tool.ErrorCodeInvalidArguments {
				t.Fatalf("Call(%q) result=%#v err=%v, want invalid_arguments", raw, result, err)
			}
			if handler.calls != 0 {
				t.Fatalf("handler calls = %d, want 0", handler.calls)
			}
		})
	}
}

func TestServiceRecoversReadOnlyPaginationOnce(t *testing.T) {
	recoveryArgs := json.RawMessage(`{"path":"file.txt"}`)
	handler := &fakeHandler{definition: tool.Definition{
		Name: "read", Description: "read", Kind: tool.KindRead, Mutability: tool.MutabilityReadOnly,
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}, "required": []string{"path"}, "additionalProperties": false},
	}, firstErr: tool.NewToolError(tool.ErrorCodeStaleContinuation, "stale").WithRecovery(tool.Recovery{Action: tool.RecoveryRestartPagination, Tool: "read", Arguments: recoveryArgs})}
	service := newTestService(t, handler, permission.Config{}, WithMode(permission.ModeAlwaysApprove))
	call, err := tool.NewCall("read-1", "read", json.RawMessage(`{"path":"file.txt"}`))
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.Call(context.Background(), call)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if handler.calls != 2 {
		t.Fatalf("handler calls = %d, want 2", handler.calls)
	}
	if result.Failure != nil || result.Output != "executed" {
		t.Fatalf("result = %#v", result)
	}
}

func TestServiceEmitsRecoveryLifecycleEvents(t *testing.T) {
	recoveryArgs := json.RawMessage(`{"path":"file.txt"}`)
	handler := &fakeHandler{definition: tool.Definition{
		Name: "read", Description: "read", Kind: tool.KindRead, Mutability: tool.MutabilityReadOnly,
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}, "required": []string{"path"}, "additionalProperties": false},
	}, firstErr: tool.NewToolError(tool.ErrorCodeStaleContinuation, "stale").WithRecovery(tool.Recovery{Action: tool.RecoveryRestartPagination, Tool: "read", Arguments: recoveryArgs})}
	observer := &recordingObserver{}
	service := newTestService(t, handler, permission.Config{}, WithMode(permission.ModeAlwaysApprove), WithObserver(observer))
	call, _ := tool.NewCall("read-recovery-events", "read", json.RawMessage(`{"path":"file.txt"}`))
	if _, err := service.Call(context.Background(), call); err != nil {
		t.Fatal(err)
	}
	events := observer.Events()
	var attempted, succeeded bool
	for _, event := range events {
		switch event.Kind {
		case EventRecoveryAttempted:
			attempted = event.RecoveryAction == tool.RecoveryRestartPagination
		case EventRecoverySucceeded:
			succeeded = event.RecoveryAction == tool.RecoveryRestartPagination
		}
	}
	if !attempted || !succeeded {
		t.Fatalf("recovery events = %#v", events)
	}
}

func TestServiceAddRuleDynamicallyAllowsSubsequentCalls(t *testing.T) {
	handler := &fakeHandler{definition: tool.Definition{
		Name: "read", Description: "read", Kind: tool.KindRead, Mutability: tool.MutabilityReadOnly,
		PermissionDetailKey: "path",
	}}
	// Default ask mode, no prompt configured -> fails closed with ErrPermissionDenied
	service := newTestService(t, handler, permission.Config{Default: permission.ActionAsk}, WithMode(permission.ModeAsk))
	call, _ := tool.NewCall("read-1", "read", json.RawMessage(`{"path":"src/safe.go"}`))

	// First call denied because mode is ask and no prompt is set
	result, err := service.Call(context.Background(), call)
	if err == nil || !result.Denied {
		t.Fatalf("expected first call to be denied without prompt, got: result=%#v, err=%v", result, err)
	}
	if handler.calls != 0 {
		t.Fatalf("handler calls = %d, want 0", handler.calls)
	}

	// Add static allow rule dynamically
	err = service.AddRule(permission.Rule{
		Action:      permission.ActionAllow,
		Tool:        permission.ToolRead,
		Pattern:     "src/safe.go",
		PatternMode: permission.PatternModeGlob,
	})
	if err != nil {
		t.Fatalf("AddRule error = %v", err)
	}

	// Second call with same target now succeeds immediately without asking
	call2, _ := tool.NewCall("read-2", "read", json.RawMessage(`{"path":"src/safe.go"}`))
	result2, err := service.Call(context.Background(), call2)
	if err != nil || result2.Denied {
		t.Fatalf("expected second call to be allowed by dynamically added rule, got: result=%#v, err=%v", result2, err)
	}
	if handler.calls != 1 {
		t.Fatalf("handler calls = %d, want 1", handler.calls)
	}

	// Different target still asks (denies without prompt)
	call3, _ := tool.NewCall("read-3", "read", json.RawMessage(`{"path":"src/other.go"}`))
	result3, err := service.Call(context.Background(), call3)
	if err == nil || !result3.Denied {
		t.Fatalf("expected different target to be denied, got: result=%#v, err=%v", result3, err)
	}
	if handler.calls != 1 {
		t.Fatalf("handler calls = %d, want 1", handler.calls)
	}
}

type recoveryRegistry struct {
	handlers []tool.Handler
}

func (r recoveryRegistry) Lookup(name string) (tool.Handler, bool) {
	for _, handler := range r.handlers {
		if handler.Definition().Name == name {
			return handler, true
		}
	}
	return nil, false
}

func (r recoveryRegistry) Definitions() []tool.Definition {
	definitions := make([]tool.Definition, 0, len(r.handlers))
	for _, handler := range r.handlers {
		definitions = append(definitions, handler.Definition())
	}
	return definitions
}

func workspaceReadSafety() tool.SafetyContract {
	return tool.SafetyContract{
		MutationDomain: tool.MutationDomainNone, MutationSafety: tool.MutationSafetyNone,
		CheckpointPolicy: tool.CheckpointPolicyNone, Boundary: tool.BoundaryPolicyWorkspaceRead,
	}
}

func TestServiceRefreshResourcePreservesOriginalFailureAndAttachesEvidence(t *testing.T) {
	recoveryArgs := json.RawMessage(`{"path":"file.txt"}`)
	edit := &fakeHandler{definition: tool.Definition{
		Name: "edit", Description: "fake edit", Kind: tool.KindEdit, Mutability: tool.MutabilityMutating,
	}, firstErr: tool.NewToolError(tool.ErrorCodeInvalidArguments, "read before overwrite").WithRecovery(tool.Recovery{
		Action: tool.RecoveryRefreshResource, Tool: "read", Arguments: recoveryArgs,
	})}
	reader := &fakeHandler{definition: tool.Definition{
		Name: "read", Description: "fake reader", Kind: tool.KindRead,
		Mutability: tool.MutabilityReadOnly, Safety: workspaceReadSafety(), PermissionDetailKey: "path",
		InputSchema: map[string]any{
			"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}},
			"required": []string{"path"}, "additionalProperties": false,
		},
	}, sha256: strings.Repeat("a", 64)}
	policy, err := permission.NewPolicy(permission.Config{Default: permission.ActionAllow})
	if err != nil {
		t.Fatal(err)
	}
	observer := &recordingObserver{}
	service, err := NewService(recoveryRegistry{handlers: []tool.Handler{edit, reader}}, policy, WithMode(permission.ModeAlwaysApprove), WithObserver(observer))
	if err != nil {
		t.Fatal(err)
	}
	call, _ := tool.NewCall("edit-refresh", "edit", json.RawMessage(`{}`))
	result, err := service.Call(context.Background(), call)
	if err == nil {
		t.Fatal("Call() error = nil, want original edit failure")
	}
	if edit.calls != 1 || reader.calls != 1 {
		t.Fatalf("handler calls edit=%d read=%d, want 1 and 1", edit.calls, reader.calls)
	}
	if result.Failure == nil || result.Failure.Code != tool.ErrorCodeInvalidArguments {
		t.Fatalf("result failure = %#v", result.Failure)
	}
	evidence := result.Failure.RecoveryEvidence
	if evidence == nil || evidence.Action != tool.RecoveryRefreshResource || evidence.Tool != "read" || evidence.Output != "executed" || evidence.SHA256 != strings.Repeat("a", 64) {
		t.Fatalf("recovery evidence = %#v", evidence)
	}
	if result.Output != "" || result.ToolName != "edit" || result.CallID != call.ID {
		t.Fatalf("refresh masqueraded as edit success: %#v", result)
	}
	var succeeded bool
	for _, event := range observer.Events() {
		succeeded = succeeded || event.Kind == EventRecoverySucceeded && event.RecoveryAction == tool.RecoveryRefreshResource
	}
	if !succeeded {
		t.Fatalf("refresh recovery events = %#v", observer.Events())
	}
}

func TestServiceDiscoverResourcePreservesNotFoundAndAttachesEvidence(t *testing.T) {
	recoveryArgs := json.RawMessage(`{"path":"internal/base/runtimepolicy"}`)
	reader := &fakeHandler{definition: tool.Definition{
		Name: "read", Description: "fake reader", Kind: tool.KindRead, Mutability: tool.MutabilityReadOnly,
		Safety: workspaceReadSafety(),
	}, firstErr: tool.NewToolError(tool.ErrorCodeNotFound, `not found: "internal/base/runtimepolicy/runtimepolicy.go"`).WithRecovery(tool.Recovery{
		Action: tool.RecoveryDiscoverResource, Tool: "ls", Arguments: recoveryArgs,
	})}
	lister := &fakeHandler{definition: tool.Definition{
		Name: "ls", Description: "fake lister", Kind: tool.KindRead, Mutability: tool.MutabilityReadOnly,
		Safety: workspaceReadSafety(), PermissionDetailKey: "path",
		InputSchema: map[string]any{
			"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}},
			"additionalProperties": false,
		},
	}}
	policy, err := permission.NewPolicy(permission.Config{Default: permission.ActionAllow})
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(recoveryRegistry{handlers: []tool.Handler{reader, lister}}, policy, WithMode(permission.ModeAlwaysApprove))
	if err != nil {
		t.Fatal(err)
	}
	call, _ := tool.NewCall("read-missing", "read", json.RawMessage(`{"path":"internal/base/runtimepolicy/runtimepolicy.go"}`))
	result, err := service.Call(context.Background(), call)
	if err == nil {
		t.Fatal("Call() error = nil, want original not_found")
	}
	if reader.calls != 1 || lister.calls != 1 {
		t.Fatalf("handler calls read=%d ls=%d, want 1 and 1", reader.calls, lister.calls)
	}
	if result.Failure == nil || result.Failure.Code != tool.ErrorCodeNotFound {
		t.Fatalf("result failure = %#v, want not_found", result.Failure)
	}
	evidence := result.Failure.RecoveryEvidence
	if evidence == nil || evidence.Action != tool.RecoveryDiscoverResource || evidence.Tool != "ls" || evidence.Output != "executed" {
		t.Fatalf("discovery evidence = %#v", evidence)
	}
	if result.Output != "" || result.ToolName != "read" || result.CallID != call.ID {
		t.Fatalf("discovery masqueraded as read success: %#v", result)
	}
}

func TestServiceRecoversWithDedicatedWorkspaceReadTool(t *testing.T) {
	recoveryArgs := json.RawMessage(`{"path":"screen.png","view":"image"}`)
	bash := &fakeHandler{definition: tool.Definition{
		Name: "bash", Description: "fake shell", Kind: tool.KindBash,
		Mutability: tool.MutabilityMutating, PermissionDetailKey: "command",
	}, firstErr: tool.NewToolError(tool.ErrorCodeInvalidArguments, "use read").WithRecovery(tool.Recovery{
		Action: tool.RecoveryUseDedicatedTool, Tool: "read", Arguments: recoveryArgs,
	})}
	reader := &fakeHandler{definition: tool.Definition{
		Name: "read", Description: "fake reader", Kind: tool.KindRead,
		Mutability: tool.MutabilityReadOnly, Safety: workspaceReadSafety(), PermissionDetailKey: "path",
		InputSchema: map[string]any{
			"type": "object", "properties": map[string]any{
				"path": map[string]any{"type": "string"}, "view": map[string]any{"type": "string"},
			}, "required": []string{"path"}, "additionalProperties": false,
		},
	}}
	policy, err := permission.NewPolicy(permission.Config{Default: permission.ActionAllow})
	if err != nil {
		t.Fatal(err)
	}
	observer := &recordingObserver{}
	service, err := NewService(recoveryRegistry{handlers: []tool.Handler{bash, reader}}, policy, WithMode(permission.ModeAlwaysApprove), WithObserver(observer))
	if err != nil {
		t.Fatal(err)
	}
	call, _ := tool.NewCall("bash-image", "bash", json.RawMessage(`{"command":"python3 inspect.py"}`))
	result, err := service.Call(context.Background(), call)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if bash.calls != 1 || reader.calls != 1 {
		t.Fatalf("handler calls bash=%d read=%d, want 1 and 1", bash.calls, reader.calls)
	}
	if result.CallID != call.ID || result.ToolName != call.Name || result.Output != "executed" {
		t.Fatalf("recovered result = %#v", result)
	}
	var attempted, succeeded bool
	for _, event := range observer.Events() {
		switch event.Kind {
		case EventRecoveryAttempted:
			attempted = attempted || event.RecoveryAction == tool.RecoveryUseDedicatedTool
		case EventRecoverySucceeded:
			succeeded = succeeded || event.RecoveryAction == tool.RecoveryUseDedicatedTool
		}
	}
	if !attempted || !succeeded {
		t.Fatalf("dedicated recovery events = %#v", observer.Events())
	}
}

func TestDedicatedToolRecoveryRespectsTargetPermission(t *testing.T) {
	recoveryArgs := json.RawMessage(`{"path":"secret.txt"}`)
	bash := &fakeHandler{definition: tool.Definition{
		Name: "bash", Description: "fake shell", Kind: tool.KindBash, Mutability: tool.MutabilityMutating,
	}, firstErr: tool.NewToolError(tool.ErrorCodeInvalidArguments, "use read").WithRecovery(tool.Recovery{
		Action: tool.RecoveryUseDedicatedTool, Tool: "read", Arguments: recoveryArgs,
	})}
	reader := &fakeHandler{definition: tool.Definition{
		Name: "read", Description: "fake reader", Kind: tool.KindRead,
		Mutability: tool.MutabilityReadOnly, Safety: workspaceReadSafety(), PermissionDetailKey: "path",
		InputSchema: map[string]any{
			"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}},
			"required": []string{"path"}, "additionalProperties": false,
		},
	}}
	policy, err := permission.NewPolicy(permission.Config{Rules: []permission.Rule{
		{Action: permission.ActionAllow, Tool: permission.ToolBash},
		{Action: permission.ActionDeny, Tool: permission.ToolRead},
	}})
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(recoveryRegistry{handlers: []tool.Handler{bash, reader}}, policy, WithMode(permission.ModeAlwaysApprove))
	if err != nil {
		t.Fatal(err)
	}
	call, _ := tool.NewCall("bash-secret", "bash", json.RawMessage(`{"command":"python3 inspect.py"}`))
	result, err := service.Call(context.Background(), call)
	if !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("Call() error = %v, want permission denied", err)
	}
	if reader.calls != 0 || !result.Denied {
		t.Fatalf("reader calls=%d result=%#v, want denied before target execution", reader.calls, result)
	}
}

func TestServiceRecordsCanonicalToolNameInTelemetry(t *testing.T) {
	handler := &fakeHandler{definition: tool.Definition{
		Name: tool.NameRead, Description: "read", Kind: tool.KindRead, Mutability: tool.MutabilityReadOnly,
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}, "required": []string{"path"}, "additionalProperties": false},
	}}
	observer := &recordingObserver{}
	service := newTestService(t, handler, permission.Config{}, WithMode(permission.ModeAlwaysApprove), WithObserver(observer))
	call, _ := tool.NewCall("read-call", tool.NameRead, json.RawMessage(`{"path":"README.md"}`))
	result, err := service.Call(context.Background(), call)
	if err != nil {
		t.Fatal(err)
	}
	if result.ToolName != tool.NameRead {
		t.Fatalf("result tool name = %q, want read", result.ToolName)
	}
	for _, event := range observer.Events() {
		if event.ToolName != "" && event.ToolName != tool.NameRead {
			t.Fatalf("non-canonical tool name in telemetry: %#v", event)
		}
	}
}

func TestCallSchemaFailurePublishesActionableDiagnostic(t *testing.T) {
	handler := &fakeHandler{definition: tool.Definition{
		Name: "typed", Description: "typed input", Kind: tool.KindRead,
		Mutability: tool.MutabilityReadOnly,
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{"path": map[string]any{"type": "string"}},
			"required":   []string{"path"}, "additionalProperties": false,
		},
	}}
	service := newTestService(t, handler, permission.Config{}, WithMode(permission.ModeAlwaysApprove))
	call, err := tool.NewCall("typed-1", "typed", json.RawMessage(`{"path":42}`))
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.Call(context.Background(), call)
	if err == nil || result.Failure == nil {
		t.Fatalf("Call() result=%#v err=%v, want schema failure", result, err)
	}
	if result.Failure.Code != tool.ErrorCodeInvalidArguments {
		t.Fatalf("failure code=%q", result.Failure.Code)
	}
	if strings.TrimSpace(result.Failure.Diagnostic) == "" {
		t.Fatalf("failure diagnostic missing: %#v", result.Failure)
	}
	if result.Failure.Diagnostic == result.Failure.Message {
		t.Fatalf("diagnostic did not add schema detail: %#v", result.Failure)
	}
	if handler.calls != 0 {
		t.Fatalf("handler calls=%d, want 0", handler.calls)
	}
}
