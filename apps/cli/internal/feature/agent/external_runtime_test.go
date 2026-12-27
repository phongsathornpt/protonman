package agent

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/workspace"
)

type stubExternalExecutor struct {
	mu      sync.Mutex
	calls   []ExternalRequest
	execute func(ctx context.Context, req ExternalRequest, onProgress func(ExternalProgress)) (ExternalResult, error)
}

func (s *stubExternalExecutor) Execute(ctx context.Context, req ExternalRequest, onProgress func(ExternalProgress)) (ExternalResult, error) {
	s.mu.Lock()
	s.calls = append(s.calls, req)
	s.mu.Unlock()
	if s.execute != nil {
		return s.execute(ctx, req, onProgress)
	}
	return ExternalResult{FinalText: "done"}, nil
}

func TestCoordinatorExternalRuntimeExecutionAndFailClosed(t *testing.T) {
	resolver, err := NewRuntimeResolver(map[Profile]string{
		ProfileAgility: "antigravity",
	})
	if err != nil {
		t.Fatalf("NewRuntimeResolver: %v", err)
	}

	// Fail closed when executor is missing.
	coordNoExec := NewCoordinator(nil, nil, nil, nil, WithRuntimeResolver(resolver))
	defer coordNoExec.Close()
	handle, err := coordNoExec.Spawn(context.Background(), Request{
		SessionID: "s1",
		Profile:   ProfileAgility,
		Task:      "trace startup",
	})
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	waitRes, err := coordNoExec.Wait(context.Background(), handle.ID, 5*time.Second)
	if err != nil || waitRes.State != StateFailed || waitRes.Result == nil || !strings.Contains(waitRes.Result.Err.Error(), "requires Protonman Desktop (ACP mode)") {
		t.Fatalf("expected fail-closed failure, got state=%s res=%+v err=%v", waitRes.State, waitRes.Result, err)
	}

	// Execute via external executor and verify progress + evidence propagation.
	exec := &stubExternalExecutor{
		execute: func(_ context.Context, req ExternalRequest, onProgress func(ExternalProgress)) (ExternalResult, error) {
			if req.Runtime != "antigravity" || req.Mutating {
				t.Fatalf("unexpected external request: %+v", req)
			}
			onProgress(ExternalProgress{Kind: "thought", Text: "scanning"})
			onProgress(ExternalProgress{Kind: "tool_call", ToolName: "read", ToolTitle: "read main.go"})
			onProgress(ExternalProgress{Kind: "tool_result", ToolName: "read", ToolTitle: "read main.go", ToolStatus: "completed", ToolOutput: "ok"})
			onProgress(ExternalProgress{Kind: "text", Text: "found entrypoint"})
			return ExternalResult{
				FinalText: "found entrypoint",
				Model:     "gemini-flash",
				Evidence:  []EvidenceRef{{Tool: "read", Target: "main.go"}},
			}, nil
		},
	}
	coord := NewCoordinator(nil, nil, nil, nil, WithRuntimeResolver(resolver), WithExternalExecutor(exec))
	defer coord.Close()
	project, err := workspace.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithChildWorkspace(t.Context(), project, nil)
	handle, err = coord.Spawn(ctx, Request{
		SessionID: "s1",
		Profile:   ProfileAgility,
		Task:      "find entrypoint",
	})
	if err != nil {
		t.Fatalf("Spawn external: %v", err)
	}
	waitRes, err = coord.Wait(context.Background(), handle.ID, 5*time.Second)
	if err != nil || waitRes.State != StateCompleted || waitRes.Result == nil {
		t.Fatalf("expected completed external run, got state=%s res=%+v err=%v", waitRes.State, waitRes.Result, err)
	}
	if waitRes.Result.Provider != "antigravity" || waitRes.Result.Model != "gemini-flash" || waitRes.Result.Conclusion != "found entrypoint" {
		t.Fatalf("unexpected result metadata: %+v", waitRes.Result)
	}
	if len(waitRes.Result.Evidence) != 1 || waitRes.Result.Evidence[0].Target != "main.go" {
		t.Fatalf("unexpected evidence: %+v", waitRes.Result.Evidence)
	}
	if len(exec.calls) != 1 {
		t.Fatalf("expected 1 external call, got %d", len(exec.calls))
	}
	if got := exec.calls[0].Cwd; got != project.Root() {
		t.Fatalf("external cwd = %q, want session workspace %q", got, project.Root())
	}
}
