package agenttool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/agentcatalog"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/workspace"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
)

// openCodeSubagentHandler exposes the background-first subagent tool:
// input {agent, description, prompt, model?, sessionID?}; output
// {sessionID, status:"running", output}. Lifecycle inspection lives in the
// separate wait/cancel tools while follow-ups reuse the sessionID.
type openCodeSubagentHandler struct {
	coordinator *agent.Coordinator
	catalog     *agentcatalog.Catalog
	parentID    string
	workspace   *workspace.Workspace
	registry    tool.Registry
}

// NewSubagent creates the OpenCode-style subagent tool with built-in agents.
func NewSubagent(coordinator *agent.Coordinator, parentIDs ...string) tool.Handler {
	catalog, err := agentcatalog.DefaultCatalog()
	if err != nil {
		catalog = nil
	}
	return NewSubagentWithCatalog(coordinator, catalog, parentIDs...)
}

// NewSubagentWithCatalog creates the subagent tool using the supplied agent
// catalog (built-ins plus configured custom agents).
func NewSubagentWithCatalog(coordinator *agent.Coordinator, catalog *agentcatalog.Catalog, parentIDs ...string) tool.Handler {
	if catalog == nil {
		catalog, _ = agentcatalog.DefaultCatalog()
	}
	parentID := ""
	if len(parentIDs) > 0 {
		parentID = parentIDs[0]
	}
	return openCodeSubagentHandler{coordinator: coordinator, catalog: catalog, parentID: parentID}
}

// NewSessionSubagent keeps delegated calls on the invoking session's tools.
func NewSessionSubagent(coordinator *agent.Coordinator, catalog *agentcatalog.Catalog, ws *workspace.Workspace, registry tool.Registry) tool.Handler {
	return openCodeSubagentHandler{coordinator: coordinator, catalog: catalog, workspace: ws, registry: registry}
}

func (h openCodeSubagentHandler) Definition() tool.Definition {
	return tool.Definition{
		Name:                   tool.NameSubagent,
		Description:            h.description(),
		Kind:                   tool.KindAgent,
		Mutability:             tool.MutabilityMutating,
		Safety:                 tool.SafetyContract{MutationDomain: tool.MutationDomainAgentState, MutationSafety: tool.MutationSafetyNone, CheckpointPolicy: tool.CheckpointPolicyNone, Boundary: tool.BoundaryPolicyNone},
		ExecutionTimeoutPolicy: tool.ExecutionTimeoutCallerBounded,
		PermissionDetailKey:    "description",
		InputSchema:            openCodeSubagentInputSchema(),
		OutputSchema:           openCodeSubagentOutputSchema(),
	}
}

func (h openCodeSubagentHandler) description() string {
	var b strings.Builder
	b.WriteString("Spawns an agent in a child session to work on the specified task. Subagents always run in the background: the call returns immediately with a sessionID, and you receive a `<background-result kind=\"subagent\">` message each time the child goes idle, including after later work. Keep working on non-overlapping tasks, or briefly tell the user what you launched and end your response. Do not sleep, poll, or proactively check on the child's progress. New child sessions start with fresh context, so include all relevant context and instructions when you don't pass a sessionID. Pass the returned sessionID to continue that specific child conversation. A follow-up to a running child joins its current run.")
	if h.catalog != nil {
		if subs := h.catalog.Subagents(); len(subs) > 0 {
			b.WriteString("\n\nAvailable subagents:")
			for _, def := range subs {
				b.WriteString("\n")
				b.WriteString(def.Explain())
				for _, alias := range def.Aliases {
					// An explicit project agent ID takes precedence over an alias.
					if target, ok := h.catalog.Get(alias); ok && target.ID == def.ID {
						b.WriteString(" (alias: " + alias + ")")
					}
				}
			}
		}
	}
	return b.String()
}

func openCodeSubagentInputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"agent": map[string]any{
				"type":        "string",
				"description": "The type of specialized agent to use for this task.",
			},
			"description": map[string]any{
				"type":        "string",
				"description": "A short 3-5 word label for the task, displayed to the user.",
			},
			"prompt": map[string]any{
				"type":        "string",
				"description": "The task for the subagent to perform.",
			},
			"model": map[string]any{
				"type":        "string",
				"description": "Optional explicit model as providerID/modelID or providerID/modelID#variant. Omit to inherit the agent or parent model.",
			},
			"sessionID": map[string]any{
				"type":        "string",
				"description": "Send a follow-up to an existing subagent, running or finished. Omit to start a new one.",
			},
		},
		"required":             []string{"agent", "description", "prompt"},
		"additionalProperties": false,
	}
}

func openCodeSubagentOutputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"sessionID": map[string]any{"type": "string"},
			"status":    map[string]any{"type": "string", "enum": []string{"running"}},
			"output":    map[string]any{"type": "string"},
		},
		"required":             []string{"sessionID", "status", "output"},
		"additionalProperties": false,
	}
}

type openCodeSubagentInput struct {
	Agent       string `json:"agent"`
	Description string `json:"description"`
	Prompt      string `json:"prompt"`
	Model       string `json:"model,omitempty"`
	SessionID   string `json:"sessionID,omitempty"`
}

func (h openCodeSubagentHandler) PermissionDetail(arguments json.RawMessage) string {
	var input openCodeSubagentInput
	if json.Unmarshal(arguments, &input) != nil {
		return "subagent task"
	}
	agentID := strings.TrimSpace(input.Agent)
	if agentID == "" {
		agentID = "subagent"
	}
	description := strings.TrimSpace(input.Description)
	if description == "" {
		description = "task"
	}
	return fmt.Sprintf("[%s] %s", agentID, description)
}

func (h openCodeSubagentHandler) Execute(ctx context.Context, call tool.Call) (tool.Result, error) {
	if h.coordinator == nil {
		return tool.Result{}, tool.NewToolError(tool.ErrorCodeExecution, "subagent coordinator is not configured")
	}
	var input openCodeSubagentInput
	if err := json.Unmarshal(call.Arguments, &input); err != nil {
		return tool.Result{}, tool.WrapToolError(tool.ErrorCodeInvalidArguments, "decode subagent arguments", err)
	}
	input.Agent = strings.TrimSpace(input.Agent)
	input.Description = strings.TrimSpace(input.Description)
	input.Prompt = strings.TrimSpace(input.Prompt)
	input.Model = strings.TrimSpace(input.Model)
	input.SessionID = strings.TrimSpace(input.SessionID)
	if input.Agent == "" {
		return tool.Result{}, tool.NewToolError(tool.ErrorCodeInvalidArguments, "agent is required")
	}
	if input.Description == "" {
		return tool.Result{}, tool.NewToolError(tool.ErrorCodeInvalidArguments, "description is required")
	}
	if input.Prompt == "" {
		return tool.Result{}, tool.NewToolError(tool.ErrorCodeInvalidArguments, "prompt is required")
	}
	if input.Model != "" {
		if _, err := agentcatalog.ParseModelRef(input.Model); err != nil {
			return tool.Result{}, tool.NewToolError(tool.ErrorCodeInvalidArguments, err.Error())
		}
	}
	if h.workspace != nil {
		ctx = agent.WithChildWorkspace(ctx, h.workspace, h.registry)
	}
	turnRef := agent.TurnRefFromContext(ctx)
	if turnRef.SessionID == "" {
		// Compatibility for direct tool-call tests without session context.
		turnRef.SessionID = h.parentID
	}

	var def agentcatalog.Definition
	if h.catalog != nil {
		var ok bool
		def, ok = h.catalog.Get(input.Agent)
		if !ok {
			return tool.Result{}, tool.NewToolError(tool.ErrorCodeInvalidArguments, fmt.Sprintf("unknown agent: %s", input.Agent))
		}
	} else {
		return tool.Result{}, tool.NewToolError(tool.ErrorCodeExecution, "agent catalog is unavailable")
	}
	if !def.SpawnableAsSubagent() {
		return tool.Result{}, tool.NewToolError(tool.ErrorCodeInvalidArguments, fmt.Sprintf("agent %s cannot run as a subagent", input.Agent))
	}
	profile := legacyProfileForAgent(def)
	reasoningEffort := def.ReasoningEffort
	if spec, ok := agent.SpecForProfile(profile); ok && reasoningEffort == spec.Reasoning {
		// Built-in profile defaults remain overridable by configured
		// per-profile/global reasoning resolution.
		reasoningEffort = ""
	}
	if input.SessionID != "" {
		status, ok := h.coordinator.Get(input.SessionID)
		if !ok {
			return tool.Result{}, tool.NewToolError(tool.ErrorCodeNotFound, fmt.Sprintf("subagent %q not found", input.SessionID))
		}
		if turnRef.SessionID != "" && status.SessionID != "" && status.SessionID != turnRef.SessionID {
			return tool.Result{}, tool.NewToolError(tool.ErrorCodePermissionDenied, fmt.Sprintf("session %s is not a child of the current session", input.SessionID))
		}
		opts := agent.FollowUpOptions{
			Agent:           def.ID,
			Description:     input.Description,
			Profile:         profile,
			SystemPrompt:    def.SystemPrompt,
			Model:           input.Model,
			ReasoningEffort: reasoningEffort,
		}
		handle, err := h.coordinator.SendMessageWithOptions(ctx, agent.AgentRef{SessionID: status.SessionID, AgentID: status.ID}, input.Prompt, opts)
		if err != nil {
			return tool.Result{}, tool.WrapToolError(tool.ErrorCodeExecution, "message subagent", err)
		}
		return h.runningResult(call, handle.ID, input.Description)
	}
	turnID := turnRef.TurnID
	if turnID == "" {
		turnID = h.parentID
	}
	modelRef := input.Model
	if modelRef == "" && def.Model != nil {
		modelRef = def.Model.String()
	}
	request := agent.Request{
		SessionID:       turnRef.SessionID,
		ParentID:        turnID,
		Profile:         profile,
		Task:            input.Prompt,
		Agent:           def.ID,
		Description:     input.Description,
		SystemPrompt:    def.SystemPrompt,
		Model:           modelRef,
		ReasoningEffort: reasoningEffort,
		Depth:           turnRef.Depth + 1,
	}
	handle, err := h.coordinator.Spawn(ctx, request)
	if err != nil {
		return tool.Result{}, tool.WrapToolError(tool.ErrorCodeExecution, "spawn subagent", err)
	}
	return h.runningResult(call, handle.ID, input.Description)
}

func legacyProfileForAgent(def agentcatalog.Definition) agent.Profile {
	switch def.ID {
	case "explore", "agility":
		return agent.ProfileAgility
	case "intelligence":
		return agent.ProfileIntelligence
	}
	if !def.Mutating {
		return agent.ProfileAgility
	}
	return agent.ProfileStrength
}

func (h openCodeSubagentHandler) runningResult(call tool.Call, sessionID, description string) (tool.Result, error) {
	text := backgroundResultText(sessionID, description)
	payload, err := json.Marshal(map[string]any{
		"sessionID": sessionID,
		"status":    "running",
		"output":    text,
	})
	if err != nil {
		return tool.Result{}, tool.WrapToolError(tool.ErrorCodeExecution, "encode subagent result", err)
	}
	return tool.Result{
		CallID:           call.ID,
		ToolName:         call.Name,
		Output:           text,
		StructuredOutput: payload,
	}, nil
}

func backgroundResultText(sessionID, description string) string {
	lines := []string{
		fmt.Sprintf("The subagent is working in the background (sessionID: %s). You will receive a <background-result kind=\"subagent\"> message when it goes idle, and again after each later round of work.", sessionID),
		"DO NOT sleep, poll, proactively check on its progress, or duplicate this subagent's work.",
		"Work on non-overlapping tasks, or briefly tell the user what you launched and end your response.",
		"To send it follow-ups or change its instructions while it runs, call subagent again with this sessionID.",
	}
	if strings.TrimSpace(description) != "" {
		lines = append(lines, "Description: "+strings.TrimSpace(description))
	}
	return strings.Join(lines, "\n")
}
