package agent

import (
	"context"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/turn"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func TestCoordinatorEmitsSubagentProgressDetails(t *testing.T) {
	call := tool.Call{ID: "call-1", Name: "read", Arguments: []byte(`{"path":"README.md"}`)}
	coord := NewCoordinator(nil, emptyRegistry{}, nil, nil, WithRunnerFactory(func(Profile, *toolcall.Service) (turn.Runner, error) {
		return &mockRunner{runFunc: func(ctx context.Context, _ []domain.Message, sink turn.Sink) (turn.Result, error) {
			_ = sink(ctx, turn.Event{Kind: turn.EventReasoningDelta, Text: "thinking"})
			_ = sink(ctx, turn.Event{Kind: turn.EventTextDelta, Text: "working"})
			_ = sink(ctx, turn.Event{Kind: turn.EventToolCall, Call: call})
			_ = sink(ctx, turn.Event{Kind: turn.EventToolResult, Call: call, Result: tool.Result{CallID: call.ID, ToolName: call.Name, Output: "ok"}})
			return turn.Result{Message: domain.Message{Role: domain.RoleAssistant, Content: "done"}}, nil
		}}, nil
	}))
	defer coord.Close()
	events, unsubscribe := coord.Subscribe(64)
	defer unsubscribe()
	handle, err := coord.Spawn(context.Background(), Request{SessionID: "s1", Profile: ProfileAgility, Task: "task"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := coord.Wait(context.Background(), handle.ID, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	deadline := time.After(time.Second)
	for !seen["thought"] || !seen["text"] || !seen["tool_call"] || !seen["tool_result"] {
		select {
		case ev := <-events:
			if ev.AgentID == handle.ID && ev.Kind == EventAgentProgress {
				seen[ev.ProgressKind] = true
			}
		case <-deadline:
			t.Fatalf("progress kinds = %#v", seen)
		}
	}
}
