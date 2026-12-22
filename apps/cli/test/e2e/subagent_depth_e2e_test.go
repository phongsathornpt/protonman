package e2e_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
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

// TestE2ESubagentDepthLimitStepByStep walks root -> child (depth 1) ->
// grandchild (depth 2) and verifies the configured depth limit blocks depth 3.
func TestE2ESubagentDepthLimitStepByStep(t *testing.T) {
	var mu sync.Mutex
	spawned := make(map[string]string)
	var depthTwoErr error
	childDone := make(chan struct{}, 2)

	var coord *agent.Coordinator
	coord = agent.NewCoordinator(nil, nil, nil, nil,
		agent.WithSubagentDepth(2),
		agent.WithMaxRuntime(2*time.Second),
		agent.WithRunnerFactory(func(profile agent.Profile, service *toolcall.Service) (turn.Runner, error) {
			return &functionLifecycleRunner{run: func(ctx context.Context, messages []model.Message, _ turn.Sink) (turn.Result, error) {
				prompt := messages[len(messages)-1].Content
				ref := agent.TurnRefFromContext(ctx)
				switch {
				case strings.Contains(prompt, "grandchild"):
					// At depth 2 the subagent tool should not be published; a direct
					// attempt through the unscoped handler must still be rejected by
					// the coordinator depth guard.
					return turn.Result{Message: model.Message{Role: model.RoleAssistant, Content: "grandchild done"}}, nil
				case strings.Contains(prompt, "root-child"):
					// depth 1 general agent may spawn a nested child up to the limit.
					args, _ := json.Marshal(map[string]any{
						"agent": "general", "description": "Nested work", "prompt": "grandchild task",
					})
					call, _ := tool.NewCall("nested-spawn", tool.NameSubagent, args)
					result, err := service.Call(ctx, call)
					if err != nil {
						mu.Lock()
						depthTwoErr = err
						mu.Unlock()
					} else if result.Failure != nil {
						mu.Lock()
						depthTwoErr = &toolCallFailure{message: result.Failure.Message}
						mu.Unlock()
					} else {
						var payload struct {
							SessionID string `json:"sessionID"`
						}
						_ = json.Unmarshal(result.StructuredOutput, &payload)
						mu.Lock()
						spawned["grandchild"] = payload.SessionID
						mu.Unlock()
					}
					// Now attempt a depth-3 spawn directly with the child context.
					args3, _ := json.Marshal(map[string]any{
						"agent": "general", "description": "Too deep", "prompt": "great grandchild",
					})
					call3, _ := tool.NewCall("too-deep", tool.NameSubagent, args3)
					ctx3 := agent.WithTurnRef(ctx, agent.TurnRef{SessionID: ref.SessionID, TurnID: ref.TurnID, Depth: 2})
					deepResult, deepErr := agenttool.NewSubagent(coord).Execute(ctx3, call3)
					mu.Lock()
					if deepErr == nil && deepResult.Failure == nil {
						depthTwoErr = &toolCallFailure{message: "depth 3 spawn unexpectedly succeeded"}
					} else if deepErr != nil {
						depthTwoErr = deepErr
					} else {
						depthTwoErr = &toolCallFailure{message: deepResult.Failure.Message}
					}
					mu.Unlock()
					childDone <- struct{}{}
					return turn.Result{Message: model.Message{Role: model.RoleAssistant, Content: "child done"}}, nil
				default:
					return turn.Result{Message: model.Message{Role: model.RoleAssistant, Content: "root result"}}, nil
				}
			}}, nil
		}),
	)
	defer coord.Close()

	registry, err := builtin.NewRegistry(
		agenttool.NewSubagent(coord),
		agenttool.NewWaitTool(coord),
		agenttool.NewCancelTool(coord),
	)
	if err != nil {
		t.Fatal(err)
	}
	coord.SetParentRegistry(registry)
	policy, err := permission.NewPolicy(permission.Config{})
	if err != nil {
		t.Fatal(err)
	}
	service, err := toolcall.NewService(registry, policy, toolcall.WithMode(permission.ModeAlwaysApprove))
	if err != nil {
		t.Fatal(err)
	}
	ctx := agent.WithTurnRef(context.Background(), agent.TurnRef{SessionID: "session-depth", TurnID: "turn-root"})
	result := callAgentToolContext(t, ctx, service, "root-spawn", "subagent", map[string]any{
		"agent": "general", "description": "Root child", "prompt": "root-child task",
	})
	childID := spawnResultSessionID(t, result)
	if status, ok := coord.Get(childID); !ok || status.Depth != 1 || status.Agent != "general" {
		t.Fatalf("child status = %+v found=%v", status, ok)
	}
	select {
	case <-childDone:
	case <-time.After(2 * time.Second):
		t.Fatal("child did not complete nested spawn attempt")
	}
	mu.Lock()
	grandchildID := spawned["grandchild"]
	deepErr := depthTwoErr
	mu.Unlock()
	if grandchildID == "" {
		t.Fatalf("depth 2 nested spawn failed: %v", deepErr)
	}
	grandchildStatus, ok := coord.Get(grandchildID)
	if !ok || grandchildStatus.Depth != 2 {
		t.Fatalf("grandchild status = %+v found=%v", grandchildStatus, ok)
	}
	if deepErr == nil || !strings.Contains(deepErr.Error(), "depth limit reached") {
		t.Fatalf("depth 3 attempt error = %v, want depth limit reached", deepErr)
	}
}

type toolCallFailure struct{ message string }

func (e *toolCallFailure) Error() string { return e.message }
