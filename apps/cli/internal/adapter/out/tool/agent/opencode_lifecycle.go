package agenttool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
)

// NewWaitTool exposes the no-argument wait tool. It waits for the next
// background activity for the caller's session and returns it inline.
func NewWaitTool(coordinator *agent.Coordinator) tool.Handler {
	return waitToolHandler{coordinator: coordinator}
}

type waitToolHandler struct{ coordinator *agent.Coordinator }

func (waitToolHandler) Definition() tool.Definition {
	return tool.Definition{
		Name:        tool.NameWait,
		Description: "Pause until a background job you started finishes. Call it only when you have no other work. It returns as soon as a job finishes, with that job's result, when a user message or automation arrives, or right away if nothing is running. A result returned here isn't sent again as a <background-result>. It returns with the jobs still running and how long each has run after the bounded wait timeout; call it again to keep waiting.",
		Kind:        tool.KindAgent,
		Mutability:  tool.MutabilityReadOnly,
		Safety: tool.SafetyContract{
			MutationDomain: tool.MutationDomainNone, MutationSafety: tool.MutationSafetyNone,
			CheckpointPolicy: tool.CheckpointPolicyNone, Boundary: tool.BoundaryPolicyNone,
		},
		ExecutionTimeoutPolicy: tool.ExecutionTimeoutCallerBounded,
		InputSchema:            tool.NoArgumentsSchema(),
		OutputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"timed_out": map[string]any{"type": "boolean"},
				"event":     map[string]any{"type": []any{"object", "null"}},
				"events":    map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
				"cursor":    map[string]any{"type": "integer", "minimum": 0},
				"truncated": map[string]any{"type": "boolean"},
				"output":    map[string]any{"type": "string"},
			},
			"required":             []string{"timed_out", "event", "events", "cursor", "truncated", "output"},
			"additionalProperties": false,
		},
	}
}

func (h waitToolHandler) Execute(ctx context.Context, call tool.Call) (tool.Result, error) {
	if h.coordinator == nil {
		return tool.Result{}, tool.NewToolError(tool.ErrorCodeExecution, "subagent coordinator is not configured")
	}
	ref := waitScope(agent.TurnRefFromContext(ctx))
	wr := h.coordinator.PollActivityDeltaForTurn(ref)
	if len(wr.Events) == 0 && !h.coordinator.HasLiveForTurn(ref) {
		return h.result(call, agent.ActivityWaitResult{Events: []agent.Event{}}, false), nil
	}
	if len(wr.Events) == 0 {
		var err error
		wr, err = h.coordinator.WaitActivityDeltaForTurn(ctx, ref, 0)
		if err != nil {
			return tool.Result{}, tool.WrapToolError(tool.ErrorCodeExecution, "wait for background work", err)
		}
	}
	return h.result(call, wr, wr.TimedOut), nil
}

func waitScope(ref agent.TurnRef) agent.TurnRef {
	if strings.TrimSpace(ref.SessionID) != "" {
		return agent.TurnRef{SessionID: ref.SessionID}
	}
	return ref
}

func (h waitToolHandler) result(call tool.Call, wr agent.ActivityWaitResult, timedOut bool) tool.Result {
	blocks := make([]string, 0, len(wr.Events))
	lines := make([]string, 0, len(wr.Events)+1)
	for _, event := range wr.Events {
		switch event.Kind {
		case agent.EventAgentCompleted, agent.EventAgentFailed:
			h.coordinator.SuppressAgentResult(event.AgentID)
			status, _ := h.coordinator.Get(event.AgentID)
			if status.State != agent.StateCanceled {
				if block, ok := waitBackgroundResult(h.coordinator, event.AgentID); ok {
					blocks = append(blocks, block)
				}
			}
			lines = append(lines, fmt.Sprintf("%s · %s", event.AgentID, event.Kind))
		}
	}
	if wr.Event != nil && len(wr.Events) == 0 {
		h.coordinator.SuppressAgentResult(wr.Event.AgentID)
		if status, _ := h.coordinator.Get(wr.Event.AgentID); status.State != agent.StateCanceled {
			if block, ok := waitBackgroundResult(h.coordinator, wr.Event.AgentID); ok {
				blocks = append(blocks, block)
			}
		}
		lines = append(lines, fmt.Sprintf("%s · %s", wr.Event.AgentID, wr.Event.Kind))
	}
	if len(lines) == 0 {
		if timedOut {
			lines = append(lines, "Background work is still running; wait timed out.")
		} else {
			lines = append(lines, "No background work is running.")
		}
	}
	output := strings.Join(lines, "\n")
	if len(blocks) > 0 {
		output = strings.Join(blocks, "\n")
	}
	payload, err := json.Marshal(map[string]any{
		"timed_out": timedOut, "event": wr.Event, "events": wr.Events,
		"cursor": wr.Cursor, "truncated": wr.Truncated, "output": output,
	})
	if err != nil {
		payload = []byte(`{}`)
	}
	return tool.Result{CallID: call.ID, ToolName: call.Name, Output: output, StructuredOutput: payload}
}

func waitBackgroundResult(coordinator *agent.Coordinator, agentID string) (string, bool) {
	if coordinator == nil {
		return "", false
	}
	status, result, ok := coordinator.Lookup(agentID)
	if !ok || result == nil {
		return "", false
	}
	state := "completed"
	if result.Err != nil {
		state = "failed"
		if strings.Contains(strings.ToLower(result.Err.Error()), "context canceled") {
			state = "canceled"
		}
	} else if status.State == agent.StateCanceled {
		state = "canceled"
	}
	body := strings.TrimSpace(result.Conclusion)
	if body == "" {
		body = strings.TrimSpace(result.Summary)
	}
	if blockers := result.Blockers; len(blockers) > 0 {
		blockerText := strings.Join(blockers, "\n")
		if body == "" {
			body = blockerText
		} else {
			body += "\n\n" + blockerText
		}
	}
	if result.Err != nil {
		text := strings.TrimSpace(result.Err.Error())
		if text != "" {
			if body == "" {
				body = text
			} else {
				body += "\n\n" + text
			}
		}
	}
	if body == "" {
		body = "Subagent completed without a text response."
	}
	description := strings.TrimSpace(result.Description)
	if description == "" {
		description = strings.TrimSpace(result.Agent)
	}
	if description == "" {
		description = "subagent task"
	}
	return fmt.Sprintf("<background-result kind=\"subagent\" sessionID=\"%s\" state=\"%s\" description=\"%s\">\n%s\n</background-result>",
		agentID, state, description, body), true
}

// NewCancelTool exposes the cancel tool: it cancels background work by ID.
func NewCancelTool(coordinator *agent.Coordinator) tool.Handler {
	return cancelToolHandler{coordinator: coordinator}
}

type cancelToolHandler struct{ coordinator *agent.Coordinator }

func (cancelToolHandler) Definition() tool.Definition {
	return tool.Definition{
		Name:        tool.NameCancel,
		Description: "Cancel background work by the id from its <background-result> tag or the call that started it. A cancelled job sends no <background-result>; this call's result is the last word on it.",
		Kind:        tool.KindAgent,
		Mutability:  tool.MutabilityMutating,
		Safety: tool.SafetyContract{
			MutationDomain: tool.MutationDomainAgentState, MutationSafety: tool.MutationSafetyNone,
			CheckpointPolicy: tool.CheckpointPolicyNone, Boundary: tool.BoundaryPolicyNone,
		},
		ExecutionTimeoutPolicy: tool.ExecutionTimeoutCallerBounded,
		PermissionDetailKey:    "ids",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"ids": map[string]any{
					"type":        "array",
					"minItems":    1,
					"items":       map[string]any{"type": "string"},
					"description": "Ids of the background work to cancel.",
				},
			},
			"required":             []string{"ids"},
			"additionalProperties": false,
		},
		OutputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"cancelled": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"finished":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"missing":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			},
			"required":             []string{"cancelled", "finished", "missing"},
			"additionalProperties": false,
		},
	}
}

func (h cancelToolHandler) PermissionDetail(arguments json.RawMessage) string {
	var input struct {
		IDs []string `json:"ids"`
	}
	if json.Unmarshal(arguments, &input) != nil {
		return ""
	}
	ids := make([]string, 0, len(input.IDs))
	for _, id := range input.IDs {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	return strings.Join(ids, ", ")
}

func (h cancelToolHandler) Execute(ctx context.Context, call tool.Call) (tool.Result, error) {
	if h.coordinator == nil {
		return tool.Result{}, tool.NewToolError(tool.ErrorCodeExecution, "subagent coordinator is not configured")
	}
	var input struct {
		IDs []string `json:"ids"`
	}
	if err := json.Unmarshal(call.Arguments, &input); err != nil {
		return tool.Result{}, tool.WrapToolError(tool.ErrorCodeInvalidArguments, "decode cancel arguments", err)
	}
	if len(input.IDs) == 0 {
		return tool.Result{}, tool.NewToolError(tool.ErrorCodeInvalidArguments, "ids is required")
	}
	ref := agent.TurnRefFromContext(ctx)
	cancelled := make([]string, 0, len(input.IDs))
	finished := make([]string, 0, len(input.IDs))
	missing := make([]string, 0, len(input.IDs))
	lines := make([]string, 0, len(input.IDs))
	for _, rawID := range input.IDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		status, ok := h.coordinator.Get(id)
		if !ok {
			missing = append(missing, id)
			lines = append(lines, fmt.Sprintf("No running background work with id %s.", id))
			continue
		}
		if ref.SessionID != "" && status.SessionID != "" && status.SessionID != ref.SessionID {
			missing = append(missing, id)
			lines = append(lines, fmt.Sprintf("No running background work with id %s.", id))
			continue
		}
		if status.State.Terminal() {
			finished = append(finished, id)
			lines = append(lines, fmt.Sprintf("%s had already finished.", id))
			continue
		}
		if err := h.coordinator.Cancel(id); err != nil {
			return tool.Result{}, tool.WrapToolError(tool.ErrorCodeExecution, "cancel background work", err)
		}
		h.coordinator.SuppressAgentResult(id)
		cancelled = append(cancelled, id)
		lines = append(lines, fmt.Sprintf("Cancelled %s.", id))
	}
	payload, err := json.Marshal(map[string]any{"cancelled": cancelled, "finished": finished, "missing": missing})
	if err != nil {
		return tool.Result{}, tool.WrapToolError(tool.ErrorCodeExecution, "encode cancel result", err)
	}
	return tool.Result{CallID: call.ID, ToolName: call.Name, Output: strings.Join(lines, "\n"), StructuredOutput: payload}, nil
}
