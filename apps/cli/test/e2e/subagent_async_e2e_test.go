package e2e_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
	agenttool "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/agent"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/builtin"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/turn"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
)

type functionLifecycleRunner struct {
	run func(context.Context, []model.Message, turn.Sink) (turn.Result, error)
}

func (r functionLifecycleRunner) Run(ctx context.Context, messages []model.Message, sink turn.Sink) (turn.Result, error) {
	return r.run(ctx, messages, sink)
}

type asyncLifecycleRunner struct {
	release <-chan struct{}
	content string
}

func (r asyncLifecycleRunner) Run(ctx context.Context, _ []model.Message, _ turn.Sink) (turn.Result, error) {
	select {
	case <-r.release:
		return turn.Result{Message: model.Message{Role: model.RoleAssistant, Content: r.content}, Rounds: 2}, nil
	case <-ctx.Done():
		return turn.Result{}, ctx.Err()
	}
}

func agentLifecycleService(t *testing.T, coord *agent.Coordinator) *toolcall.Service {
	t.Helper()
	registry, err := builtin.NewRegistry(
		agenttool.NewSubagent(coord),
		agenttool.NewWaitTool(coord),
		agenttool.NewCancelTool(coord),
	)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := permission.NewPolicy(permission.Config{})
	if err != nil {
		t.Fatal(err)
	}
	service, err := toolcall.NewService(registry, policy, toolcall.WithMode(permission.ModeAsk))
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func callAgentTool(t *testing.T, service *toolcall.Service, id, name string, args map[string]any) tool.Result {
	t.Helper()
	return callAgentToolContext(t, context.Background(), service, id, name, args)
}

func callAgentToolContext(t *testing.T, ctx context.Context, service *toolcall.Service, id, name string, args map[string]any) tool.Result {
	t.Helper()
	encoded, _ := json.Marshal(args)
	call, err := tool.NewCall(id, name, encoded)
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.Call(ctx, call)
	if err != nil {
		t.Fatalf("%s error: %v", name, err)
	}
	return result
}

func spawnResultSessionID(t *testing.T, result tool.Result) string {
	t.Helper()
	var payload struct {
		SessionID string `json:"sessionID"`
		Status    string `json:"status"`
	}
	if err := json.Unmarshal(result.StructuredOutput, &payload); err != nil {
		t.Fatalf("spawn structured=%s err=%v", result.StructuredOutput, err)
	}
	if payload.SessionID == "" || payload.Status != "running" {
		t.Fatalf("spawn payload=%+v output=%s", payload, result.Output)
	}
	return payload.SessionID
}

func TestE2EAsyncSubagentWaitDoesNotCancel(t *testing.T) {
	release := make(chan struct{})
	coord := agent.NewCoordinator(nil, nil, nil, nil,
		agent.WithDefaultWaitTimeout(20*time.Millisecond),
		agent.WithMaxRuntime(time.Second),
		agent.WithRunnerFactory(func(agent.Profile, *toolcall.Service) (turn.Runner, error) {
			return asyncLifecycleRunner{release: release, content: "persistent result"}, nil
		}),
	)
	defer coord.Close()
	service := agentLifecycleService(t, coord)
	ctx := agent.WithTurnRef(context.Background(), agent.TurnRef{SessionID: "session-async", TurnID: "turn-async"})

	spawn := callAgentToolContext(t, ctx, service, "spawn", "subagent", map[string]any{
		"agent": "explore", "description": "Inspect asynchronously", "prompt": "inspect asynchronously",
	})
	agentID := spawnResultSessionID(t, spawn)

	wait := callAgentToolContext(t, ctx, service, "wait-1", "wait", map[string]any{})
	if !strings.Contains(string(wait.StructuredOutput), `"timed_out":true`) {
		t.Fatalf("first wait=%s structured=%s", wait.Output, wait.StructuredOutput)
	}
	if status, ok := coord.Get(agentID); !ok || status.State.Terminal() {
		t.Fatalf("wait timeout canceled child: %+v found=%v", status, ok)
	}

	close(release)
	wait = callAgentToolContext(t, ctx, service, "wait-2", "wait", map[string]any{})
	if !strings.Contains(string(wait.StructuredOutput), `"timed_out":false`) || !strings.Contains(string(wait.Output), agentID) {
		t.Fatalf("completed wait=%s structured=%s", wait.Output, wait.StructuredOutput)
	}
	if !strings.Contains(wait.Output, "<background-result") || !strings.Contains(wait.Output, "persistent result") {
		t.Fatalf("wait did not return inline result: %s", wait.Output)
	}
	status, result, ok := coord.Lookup(agentID)
	if !ok || status.State != agent.StateCompleted || result == nil || !strings.Contains(result.Conclusion, "persistent result") {
		t.Fatalf("child status=%+v result=%+v ok=%v", status, result, ok)
	}
}

func TestE2EAsyncSubagentExplicitCancel(t *testing.T) {
	coord := agent.NewCoordinator(nil, nil, nil, nil,
		agent.WithRunnerFactory(func(agent.Profile, *toolcall.Service) (turn.Runner, error) {
			return asyncLifecycleRunner{release: make(chan struct{}), content: "never"}, nil
		}),
	)
	defer coord.Close()
	service := agentLifecycleService(t, coord)
	ctx := agent.WithTurnRef(context.Background(), agent.TurnRef{SessionID: "session-cancel", TurnID: "turn-cancel"})
	spawn := callAgentToolContext(t, ctx, service, "spawn", "subagent", map[string]any{
		"agent": "general", "description": "Cancel me", "prompt": "cancel me",
	})
	agentID := spawnResultSessionID(t, spawn)
	cancel := callAgentToolContext(t, ctx, service, "cancel", "cancel", map[string]any{"ids": []string{agentID}})
	if !strings.Contains(cancel.Output, "Cancelled") || !strings.Contains(string(cancel.StructuredOutput), `"cancelled":["`+agentID+`"]`) {
		t.Fatalf("cancel=%s structured=%s", cancel.Output, cancel.StructuredOutput)
	}
	if _, err := coord.Wait(context.Background(), agentID, time.Second); err != nil {
		t.Fatal(err)
	}
	if status, ok := coord.Get(agentID); !ok || status.State != agent.StateCanceled {
		t.Fatalf("status after cancel = %+v ok=%v", status, ok)
	}
	synthesis := agent.NewSynthesisCoordinator(coord)
	batch, err := synthesis.DrainReady(agent.TurnRef{SessionID: "session-cancel"})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Results) != 0 {
		t.Fatalf("cancelled child was delivered as background result: %+v", batch.Results)
	}
}

func TestE2EAgentWaitIsScopedToSession(t *testing.T) {
	releaseA := make(chan struct{})
	releaseB := make(chan struct{})
	coord := agent.NewCoordinator(nil, nil, nil, nil,
		agent.WithDefaultWaitTimeout(20*time.Millisecond),
		agent.WithMaxRuntime(time.Second),
		agent.WithRunnerFactory(func(agent.Profile, *toolcall.Service) (turn.Runner, error) {
			return &functionLifecycleRunner{run: func(ctx context.Context, messages []model.Message, _ turn.Sink) (turn.Result, error) {
				release := releaseB
				content := "session B done"
				for _, message := range messages {
					if strings.Contains(message.Content, "session A") {
						release = releaseA
						content = "session A done"
						break
					}
				}
				select {
				case <-release:
					return turn.Result{Message: model.Message{Role: model.RoleAssistant, Content: content}}, nil
				case <-ctx.Done():
					return turn.Result{}, ctx.Err()
				}
			}}, nil
		}),
	)
	defer coord.Close()
	service := agentLifecycleService(t, coord)
	ctxA := agent.WithTurnRef(context.Background(), agent.TurnRef{SessionID: "session-a", TurnID: "turn-a"})
	ctxB := agent.WithTurnRef(context.Background(), agent.TurnRef{SessionID: "session-b", TurnID: "turn-b"})

	spawnA := callAgentToolContext(t, ctxA, service, "spawn-a", "subagent", map[string]any{
		"agent": "explore", "description": "Parent A", "prompt": "session A task",
	})
	spawnB := callAgentToolContext(t, ctxB, service, "spawn-b", "subagent", map[string]any{
		"agent": "explore", "description": "Parent B", "prompt": "session B task",
	})
	childA := spawnResultSessionID(t, spawnA)
	childB := spawnResultSessionID(t, spawnB)

	close(releaseB)
	if _, err := coord.Wait(context.Background(), childB, time.Second); err != nil {
		t.Fatalf("wait for session B child: %v", err)
	}
	waitA := callAgentToolContext(t, ctxA, service, "wait-a-1", "wait", map[string]any{})
	waitPayload := string(waitA.StructuredOutput)
	if !strings.Contains(waitPayload, `"timed_out":true`) || strings.Contains(waitPayload, childB) {
		t.Fatalf("unrelated session woke session A: %s", waitA.StructuredOutput)
	}

	// Cross-session follow-up and cancellation must be rejected.
	foreignArgs, _ := json.Marshal(map[string]any{
		"agent": "explore", "description": "Parent B", "prompt": "hijack", "sessionID": childB,
	})
	foreignCall, _ := tool.NewCall("follow-b", tool.NameSubagent, foreignArgs)
	foreign, foreignErr := service.Call(ctxA, foreignCall)
	if foreignErr == nil && foreign.Failure == nil {
		t.Fatalf("cross-session follow-up unexpectedly succeeded: %s", foreign.Output)
	}
	foreignText := foreign.Output
	if foreignErr != nil {
		foreignText = foreignErr.Error()
	} else if foreign.Failure != nil {
		foreignText = foreign.Failure.Message
	}
	if !strings.Contains(foreignText, "not a child") {
		t.Fatalf("cross-session follow-up error = %q", foreignText)
	}
	cancelForeign := callAgentToolContext(t, ctxA, service, "cancel-b", "cancel", map[string]any{"ids": []string{childB}})
	if !strings.Contains(string(cancelForeign.StructuredOutput), `"missing":["`+childB+`"]`) {
		t.Fatalf("cross-session cancel = %s", cancelForeign.StructuredOutput)
	}

	close(releaseA)
	waitA = callAgentToolContext(t, ctxA, service, "wait-a-2", "wait", map[string]any{})
	if !strings.Contains(string(waitA.StructuredOutput), `"timed_out":false`) || !strings.Contains(waitA.Output, childA) {
		t.Fatalf("session A completion wait=%s structured=%s", waitA.Output, waitA.StructuredOutput)
	}
	if !strings.Contains(waitA.Output, "session A done") || strings.Contains(waitA.Output, "session B done") {
		t.Fatalf("session A wait leaked unrelated result: %s", waitA.Output)
	}
}
