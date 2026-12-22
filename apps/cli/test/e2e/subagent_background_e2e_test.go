package e2e_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
	agenttool "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/agent"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/builtin"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/turn"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
)

// TestE2EBackgroundResultDeliveredOnNextRun verifies the background-first
// lifecycle end to end: subagent returns immediately, the parent turn ends
// while the child is still running, and the completed child result is delivered
// as a user-role <background-result> message on the next run exactly once.
func TestE2EBackgroundResultDeliveredOnNextRun(t *testing.T) {
	server := newMockLLMServer(t)
	release := make(chan struct{})
	var runnerCalls atomic.Int32
	coord := agent.NewCoordinator(nil, nil, nil, nil,
		agent.WithMaxRuntime(3*time.Second),
		agent.WithRunnerFactory(func(agent.Profile, *toolcall.Service) (turn.Runner, error) {
			return &functionLifecycleRunner{run: func(ctx context.Context, messages []model.Message, _ turn.Sink) (turn.Result, error) {
				runnerCalls.Add(1)
				select {
				case <-release:
					return turn.Result{Message: model.Message{Role: model.RoleAssistant, Content: "background child result"}}, nil
				case <-ctx.Done():
					return turn.Result{}, ctx.Err()
				}
			}}, nil
		}),
	)
	defer coord.Close()
	base, err := builtin.NewRegistry(
		agenttool.NewSubagent(coord),
		agenttool.NewWaitTool(coord),
		agenttool.NewCancelTool(coord),
	)
	if err != nil {
		t.Fatal(err)
	}
	registry := agenttool.NewCapabilityRegistry(base, coord)
	policy, err := permission.NewPolicy(permission.Config{})
	if err != nil {
		t.Fatal(err)
	}
	service, err := toolcall.NewService(registry, policy, toolcall.WithMode(permission.ModeAlwaysApprove))
	if err != nil {
		t.Fatal(err)
	}
	conversation, err := app.BuildConversation(service, nil, app.NewAgents(coord), app.ConversationSpec{
		ProviderName: "protonman",
		BaseURL:      server.URL(),
		APIKey:       "mock-api-key",
		ModelID:      "mock-model",
		MaxToolCalls: 8,
		ModelFactory: model.Factory{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer closeIfNotClosed(release)

	ctx := agent.WithTurnRef(context.Background(), agent.TurnRef{SessionID: "session-bg", TurnID: "turn-1"})
	args, _ := json.Marshal(map[string]any{
		"agent": "general", "description": "Inspect background", "prompt": "Inspect background work",
	})
	server.AddToolCallResponse("delegate-1", "subagent", string(args))
	server.AddTextResponse("Launched background task.")
	first, err := conversation.Run(ctx, []model.Message{{Role: model.RoleUser, Content: "start background"}}, nil)
	if err != nil {
		t.Fatalf("first turn: %v", err)
	}
	if !strings.Contains(first.Message.Content, "Launched background task.") {
		t.Fatalf("first response = %q", first.Message.Content)
	}
	statuses := coord.List()
	if len(statuses) != 1 {
		t.Fatalf("spawned agents = %+v, want one", statuses)
	}
	childID := statuses[0].ID
	if statuses[0].State.Terminal() {
		t.Fatalf("child finished before parent turn ended: %+v", statuses[0])
	}
	if got := runnerCalls.Load(); got != 1 {
		t.Fatalf("child runner calls = %d, want 1", got)
	}
	firstRequests := server.Requests()
	if len(firstRequests) != 2 {
		t.Fatalf("first turn requests = %d, want 2 (spawn + final)", len(firstRequests))
	}
	if requestHasBackgroundResult(firstRequests[1]) {
		t.Fatalf("first turn unexpectedly waited for child result: %#v", firstRequests[1]["messages"])
	}

	close(release)
	if _, err := coord.Wait(context.Background(), childID, 2*time.Second); err != nil {
		t.Fatalf("wait child: %v", err)
	}

	server.AddTextResponse("Integrated background result.")
	ctx2 := agent.WithTurnRef(context.Background(), agent.TurnRef{SessionID: "session-bg", TurnID: "turn-2"})
	second, err := conversation.Run(ctx2, []model.Message{{Role: model.RoleUser, Content: "continue"}}, nil)
	if err != nil {
		t.Fatalf("second turn: %v", err)
	}
	if !strings.Contains(second.Message.Content, "Integrated background result.") {
		t.Fatalf("second response = %q", second.Message.Content)
	}
	requests := server.Requests()
	if len(requests) != 3 {
		t.Fatalf("requests after second turn = %d, want 3", len(requests))
	}
	secondRequest := requests[2]
	foundBackground := false
	for _, message := range requestMessages(t, secondRequest) {
		role, _ := message["role"].(string)
		if role == "system" {
			continue
		}
		content, _ := message["content"].(string)
		if !strings.Contains(content, "<background-result") {
			continue
		}
		if role != "user" {
			t.Fatalf("background result role = %q, want user", role)
		}
		foundBackground = true
		for _, want := range []string{
			`kind="subagent"`, `sessionID="` + childID + `"`, `state="completed"`,
			`description="Inspect background"`, "background child result",
		} {
			if !strings.Contains(content, want) {
				t.Fatalf("background result missing %q: %s", want, content)
			}
		}
	}
	if !foundBackground {
		t.Fatalf("second turn request missing background result: %#v", secondRequest["messages"])
	}

	// The same result must not be delivered twice on a later run.
	server.AddTextResponse("Nothing new.")
	ctx3 := agent.WithTurnRef(context.Background(), agent.TurnRef{SessionID: "session-bg", TurnID: "turn-3"})
	if _, err := conversation.Run(ctx3, []model.Message{{Role: model.RoleUser, Content: "continue again"}}, nil); err != nil {
		t.Fatalf("third turn: %v", err)
	}
	requests = server.Requests()
	if len(requests) != 4 {
		t.Fatalf("requests after third turn = %d, want 4", len(requests))
	}
	if requestHasBackgroundResult(requests[3]) {
		t.Fatalf("background result was delivered more than once: %#v", requests[3]["messages"])
	}
}

func closeIfNotClosed(ch chan struct{}) {
	if ch == nil {
		return
	}
	select {
	case <-ch:
	default:
		close(ch)
	}
}

func requestHasBackgroundResult(request map[string]any) bool {
	for _, message := range requestMessagesForTest(request) {
		if role, _ := message["role"].(string); role == "system" {
			continue
		}
		content, _ := message["content"].(string)
		if strings.Contains(content, "<background-result kind=") {
			return true
		}
	}
	return false
}

func requestMessagesForTest(request map[string]any) []map[string]any {
	raw, _ := request["messages"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if message, ok := item.(map[string]any); ok {
			out = append(out, message)
		}
	}
	return out
}
