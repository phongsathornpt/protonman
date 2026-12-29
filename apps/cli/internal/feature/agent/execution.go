package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/prompt"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/turn"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/skill"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/port"
)

func (c *Coordinator) executeEntry(ctx context.Context, req Request, runtimeID string, languageModel port.LanguageModel, reasoningEffort domain.ReasoningEffort, runtimeSpec childToolRuntime, inbox *messageInbox, timeout time.Duration) (Result, error) {
	if runtimeID != "" && runtimeID != InternalRuntimeID {
		return c.executeExternal(ctx, req, runtimeID, reasoningEffort, inbox, timeout)
	}
	return c.executeWithRuntime(ctx, req, languageModel, reasoningEffort, runtimeSpec, inbox)
}

func (c *Coordinator) executeExternal(ctx context.Context, req Request, runtimeID string, reasoningEffort domain.ReasoningEffort, inbox *messageInbox, timeout time.Duration) (Result, error) {
	if inbox != nil {
		defer inbox.close()
	}
	base := Result{
		SessionID: req.SessionID, AgentID: req.ID, Profile: req.Profile,
		Agent: req.Agent, Description: req.Description, Provider: runtimeID,
	}
	if err := ctx.Err(); err != nil {
		return base, err
	}
	c.agentsMu.RLock()
	executor := c.externalExecutor
	c.agentsMu.RUnlock()
	if executor == nil {
		return base, fmt.Errorf("profile %s is configured to run on external ACP runtime %q, which requires Protonman Desktop (ACP mode); in TUI/headless mode, switch it to protonman or provider/model in ~/.protonman/config.json", req.Profile, runtimeID)
	}
	cwd := ""
	if ws := c.executionWorkspace(ctx).ws; ws != nil {
		cwd = ws.Root()
	}
	var (
		callSeq    uint64
		pendingMu  sync.Mutex
		pendingIDs = make(map[string][]string)
	)
	onProgress := func(p ExternalProgress) {
		switch p.Kind {
		case "thought", "text":
			if p.Text != "" {
				c.emit(ctx, Event{
					Kind: EventAgentProgress, SessionID: req.SessionID, AgentID: req.ID,
					ParentID: req.ParentID, Profile: req.Profile, ProgressKind: p.Kind, Text: p.Text,
				})
			}
		case "tool_call":
			name := strings.TrimSpace(p.ToolName)
			if name == "" {
				name = runtimeID + "_tool"
			}
			rawID := strings.TrimSpace(p.ToolCallID)
			var callID string
			if rawID != "" {
				callID = fmt.Sprintf("%s-ext-%s", req.ID, rawID)
			} else {
				callID = fmt.Sprintf("%s-ext-%d", req.ID, atomic.AddUint64(&callSeq, 1))
				pendingMu.Lock()
				pendingIDs[name] = append(pendingIDs[name], callID)
				pendingMu.Unlock()
			}
			args, _ := json.Marshal(map[string]string{"title": p.ToolTitle})
			call, err := tool.NewCall(callID, name, args)
			if err != nil {
				return
			}
			c.emit(ctx, Event{
				Kind: EventAgentProgress, SessionID: req.SessionID, AgentID: req.ID,
				ParentID: req.ParentID, Profile: req.Profile, Call: &call,
				ProgressKind: "tool_call", ToolStatus: "in_progress",
			})
		case "tool_result":
			name := strings.TrimSpace(p.ToolName)
			if name == "" {
				name = runtimeID + "_tool"
			}
			rawID := strings.TrimSpace(p.ToolCallID)
			var callID string
			if rawID != "" {
				callID = fmt.Sprintf("%s-ext-%s", req.ID, rawID)
			} else {
				pendingMu.Lock()
				if q := pendingIDs[name]; len(q) > 0 {
					callID = q[0]
					pendingIDs[name] = q[1:]
				}
				pendingMu.Unlock()
				if callID == "" {
					callID = fmt.Sprintf("%s-ext-%d", req.ID, atomic.AddUint64(&callSeq, 1))
				}
			}
			args, _ := json.Marshal(map[string]string{"title": p.ToolTitle})
			call, err := tool.NewCall(callID, name, args)
			if err != nil {
				return
			}
			status := strings.TrimSpace(p.ToolStatus)
			if status == "" {
				status = "completed"
			}
			c.emit(ctx, Event{
				Kind: EventAgentProgress, SessionID: req.SessionID, AgentID: req.ID,
				ParentID: req.ParentID, Profile: req.Profile, Call: &call,
				ProgressKind: "tool_result", ToolStatus: status, ToolOutput: p.ToolOutput,
			})
		}
	}
	extRes, err := executor.Execute(ctx, ExternalRequest{
		SessionID:       req.SessionID,
		AgentID:         req.ID,
		ParentID:        req.ParentID,
		Profile:         req.Profile,
		Agent:           req.Agent,
		Runtime:         runtimeID,
		Task:            req.Task,
		Context:         req.Context,
		Cwd:             cwd,
		Mutating:        req.Profile.IsMutating(),
		ReasoningEffort: reasoningEffort,
		Timeout:         timeout,
	}, onProgress)
	if extRes.Model != "" {
		base.Model = extRes.Model
	}
	if len(extRes.Evidence) > 0 {
		base.Evidence = append([]EvidenceRef(nil), extRes.Evidence...)
	}
	if len(extRes.ChangedTargets) > 0 {
		base.ChangedTargets = append([]string(nil), extRes.ChangedTargets...)
	}
	base.Rounds = 1
	if err != nil {
		return base, err
	}
	if extRes.Err != nil {
		return base, extRes.Err
	}
	conclusion, findings, blockers := parseChildSemanticResult(extRes.FinalText, base.Evidence)
	base.Conclusion = conclusion
	base.Findings = findings
	base.Blockers = blockers
	base.Summary = conclusion
	return base, nil
}

func (c *Coordinator) execute(ctx context.Context, req Request) (Result, error) {
	c.agentsMu.RLock()
	languageModel := c.languageModel
	reasoningEffort := c.reasoningEffort
	runtimeSpec := childToolRuntime{
		permissionMode: c.permissionMode, prompt: c.prompt, guard: c.guard,
		permissionTimeout: c.toolPermissionTimeout, executionTimeout: c.toolExecutionTimeout, observer: c.toolObserver,
	}
	c.agentsMu.RUnlock()
	return c.executeWithRuntime(ctx, req, languageModel, reasoningEffort, runtimeSpec, nil)
}

func (c *Coordinator) executeWithRuntime(ctx context.Context, req Request, languageModel port.LanguageModel, reasoningEffort domain.ReasoningEffort, runtimeSpec childToolRuntime, inbox *messageInbox) (Result, error) {
	if inbox != nil {
		defer inbox.close()
	}
	if err := ctx.Err(); err != nil {
		return Result{SessionID: req.SessionID, AgentID: req.ID, Profile: req.Profile, Agent: req.Agent, Description: req.Description}, err
	}

	scope := c.executionWorkspace(ctx)
	parentRegistry := scope.registry
	c.agentsMu.RLock()
	skillCatalog := c.skillRegistry
	catalog := c.catalog
	maxDepth := c.maxDepth
	c.agentsMu.RUnlock()
	permMode := runtimeSpec.permissionMode
	prompter := runtimeSpec.prompt
	guard := runtimeSpec.guard

	// 1. Build agent-scoped tools and an isolated skill activation session.
	childSkills := selectSubagentSkills(skillCatalog, req)
	var scopedRegistry tool.Registry
	if def, ok := catalog.Get(req.Agent); ok {
		scopedRegistry = FilterRegistryForDefinition(parentRegistry, def, req.Depth, maxDepth)
	} else {
		scopedRegistry = FilterRegistryForProfile(parentRegistry, req.Profile)
	}
	scopedRegistry = bindSkillRegistry(scopedRegistry, childSkills)

	// 2. Build scoped tool service. Child agents inherit the parent permission
	// mode regardless of profile. Capability scoping limits which tools a
	// profile can see, but it must not silently upgrade ask/auto to
	// always-approve for network or other policy-sensitive reads.
	serviceMode := permMode
	if !serviceMode.Valid() {
		serviceMode = permission.ModeAuto
	}

	policy := c.policy
	if policy == nil {
		p, err := permission.NewPolicy(permission.Config{})
		if err != nil {
			return Result{SessionID: req.SessionID, AgentID: req.ID, Profile: req.Profile, Agent: req.Agent, Description: req.Description}, fmt.Errorf("create default policy: %w", err)
		}
		policy = p
	}

	serviceOpts := []toolcall.Option{
		toolcall.WithMode(serviceMode),
		toolcall.WithPermissionTimeout(runtimeSpec.permissionTimeout),
		toolcall.WithExecutionTimeout(runtimeSpec.executionTimeout),
	}
	if runtimeSpec.observer != nil {
		serviceOpts = append(serviceOpts, toolcall.WithObserver(runtimeSpec.observer))
	}
	if scope.ws != nil {
		serviceOpts = append(serviceOpts, toolcall.WithWorkspaceMutationGate(scope.ws))
	}
	if prompter != nil {
		serviceOpts = append(serviceOpts, toolcall.WithPrompt(prompter))
	}

	service, err := toolcall.NewService(
		scopedRegistry,
		policy,
		serviceOpts...,
	)
	if err != nil {
		return Result{SessionID: req.SessionID, AgentID: req.ID, Profile: req.Profile, Agent: req.Agent, Description: req.Description}, fmt.Errorf("create scoped tool service: %w", err)
	}
	if guard != nil {
		service.SetCallGuard(guard)
	}

	// 3. Resolve turn runner
	var runner turn.Runner
	if c.runnerFactory != nil {
		r, rerr := c.runnerFactory(req.Profile, service)
		if rerr != nil {
			return Result{SessionID: req.SessionID, AgentID: req.ID, Profile: req.Profile, Agent: req.Agent, Description: req.Description}, fmt.Errorf("create turn runner: %w", rerr)
		}
		runner = r
	} else {
		if languageModel == nil {
			return Result{SessionID: req.SessionID, AgentID: req.ID, Profile: req.Profile, Agent: req.Agent, Description: req.Description}, errors.New("language model is required for subagent execution")
		}
		rolePrompt := resolveChildRolePrompt(req)
		promptSpec := prompt.Spec{Profile: string(req.Profile), Role: rolePrompt}
		if scope.ws != nil {
			promptSpec.Workspace = scope.ws.Root()
		}
		loopOptions := []turn.Option{
			turn.WithSystemPromptSpec(promptSpec),
			turn.WithMaxToolCalls(c.maxToolCalls),
			turn.WithWorkspacePolicy(scope.ws),
		}
		if def, ok := catalog.Get(req.Agent); ok {
			if def.GroundingEvidence != "" {
				loopOptions = append(loopOptions, turn.WithGroundingEvidence(def.GroundingEvidence))
			}
			if def.ReasoningEffort != "" {
				loopOptions = append(loopOptions, turn.WithReasoningEffort(def.ReasoningEffort))
			}
		} else if spec, ok := SpecForProfile(req.Profile); ok {
			loopOptions = append(loopOptions, turn.WithGroundingEvidence(spec.GroundingEvidence), turn.WithReasoningEffort(spec.Reasoning))
		}
		if reasoningEffort != domain.ReasoningDefault {
			loopOptions = append(loopOptions, turn.WithExplicitReasoningEffort(reasoningEffort))
		}
		if childSkills != nil {
			loopOptions = append(loopOptions, turn.WithSkillRegistry(childSkills))
		}
		loop, lerr := turn.NewLoop(languageModel, service, loopOptions...)
		if lerr != nil {
			return Result{SessionID: req.SessionID, AgentID: req.ID, Profile: req.Profile, Agent: req.Agent, Description: req.Description}, fmt.Errorf("create turn loop: %w", lerr)
		}
		runner = loop
	}

	// 4. Build messages. The turn loop owns the managed system prompt via
	// WithSystemPromptSpec; only user/task content enters history here.
	var messages []domain.Message
	if len(req.History) > 0 {
		messages = append(messages, domain.CloneMessages(req.History)...)
		messages = append(messages, domain.Message{Role: domain.RoleUser, Content: req.Task})
	} else {
		messages = []domain.Message{
			{Role: domain.RoleUser, Content: formatUserPrompt(req)},
		}
	}

	// 5. Run turn(s) and retain successful execution evidence for the parent.
	// Messages queued while the child is active are injected as follow-up user
	// turns until the inbox closes.
	evidence := make([]EvidenceRef, 0)
	changedTargets := make([]string, 0)
	seenEvidence := make(map[string]struct{})
	seenChanges := make(map[string]struct{})
	sink := func(_ context.Context, te turn.Event) error {
		switch te.Kind {
		case turn.EventReasoningDelta:
			if te.Text != "" {
				c.emit(ctx, Event{
					Kind: EventAgentProgress, SessionID: req.SessionID, AgentID: req.ID,
					ParentID: req.ParentID, Profile: req.Profile, ProgressKind: "thought", Text: te.Text,
				})
			}
		case turn.EventTextDelta:
			if te.Text != "" {
				c.emit(ctx, Event{
					Kind: EventAgentProgress, SessionID: req.SessionID, AgentID: req.ID,
					ParentID: req.ParentID, Profile: req.Profile, ProgressKind: "text", Text: te.Text,
				})
			}
		case turn.EventToolCall:
			call := te.Call
			c.emit(ctx, Event{
				Kind:         EventAgentProgress,
				SessionID:    req.SessionID,
				AgentID:      req.ID,
				ParentID:     req.ParentID,
				Profile:      req.Profile,
				Call:         &call,
				ProgressKind: "tool_call",
				ToolStatus:   "in_progress",
			})
		case turn.EventToolResult:
			call := te.Call
			status := "completed"
			output := te.Result.Output
			if te.Err != nil || te.Result.Denied || te.Result.Failure != nil {
				status = "failed"
				if output == "" && te.Result.Failure != nil {
					output = te.Result.Failure.Message
				}
				if output == "" && te.Err != nil {
					output = te.Err.Error()
				}
			}
			c.emit(ctx, Event{
				Kind: EventAgentProgress, SessionID: req.SessionID, AgentID: req.ID,
				ParentID: req.ParentID, Profile: req.Profile, Call: &call,
				ProgressKind: "tool_result", ToolStatus: status, ToolOutput: output,
			})
			if te.Err != nil || te.Result.Denied || te.Result.Failure != nil {
				break
			}
			target := strings.TrimSpace(te.Call.Target())
			key := te.Call.Name + "\x00" + target
			if _, exists := seenEvidence[key]; !exists {
				seenEvidence[key] = struct{}{}
				evidence = append(evidence, EvidenceRef{Tool: te.Call.Name, Target: target})
			}
			if handler, ok := scopedRegistry.Lookup(te.Call.Name); ok {
				def := handler.Definition()
				workspaceDomain := def.Safety.MutationDomain == tool.MutationDomainWorkspace || def.Safety.MutationDomain == tool.MutationDomainWorkspacePolicy
				if workspaceDomain && tool.EffectiveCallMutability(def, te.Call.Arguments) == tool.MutabilityMutating {
					changed := target
					if changed == "" {
						changed = te.Call.Name
					}
					if _, exists := seenChanges[changed]; !exists {
						seenChanges[changed] = struct{}{}
						changedTargets = append(changedTargets, changed)
					}
				}
			}
		}
		return nil
	}

	conversation := messages
	totalRounds := 0
	lastResult := turn.Result{}
	for {
		turnResult, err := runner.Run(ctx, conversation, sink)
		totalRounds += turnResult.Rounds
		lastResult = turnResult
		if err != nil {
			base := Result{
				SessionID: req.SessionID, AgentID: req.ID, Profile: req.Profile,
				Agent: req.Agent, Description: req.Description,
				Rounds: totalRounds, Verification: turnResult.Verification,
				Evidence: evidence, ChangedTargets: changedTargets,
			}
			base.Conversation = append([]domain.Message(nil), conversation...)
			return base, err
		}
		if inbox == nil {
			break
		}
		// Atomically close the inbox when no follow-up is queued so a later
		// SendMessage falls through to a continuation worker instead of
		// queueing into a finished execution.
		pending, _ := inbox.drainOrClose()
		if len(pending) == 0 {
			break
		}
		if reply := strings.TrimSpace(turnResult.Message.Content); reply != "" {
			c.emit(ctx, Event{
				Kind: EventAgentProgress, SessionID: req.SessionID, AgentID: req.ID,
				ParentID: req.ParentID, Profile: req.Profile, ProgressKind: "reply", Text: reply,
			})
		}
		if turnResult.Message.Content != "" || len(turnResult.Message.ToolCalls) > 0 {
			assistant := turnResult.Message
			if assistant.Role == "" {
				assistant.Role = domain.RoleAssistant
			}
			conversation = append(conversation, assistant)
		}
		for _, text := range pending {
			conversation = append(conversation, domain.Message{Role: domain.RoleUser, Content: text})
		}
	}
	if lastResult.Message.Content != "" || len(lastResult.Message.ToolCalls) > 0 {
		assistant := lastResult.Message
		if assistant.Role == "" {
			assistant.Role = domain.RoleAssistant
		}
		conversation = append(conversation, assistant)
	}
	base := Result{
		SessionID: req.SessionID, AgentID: req.ID, Profile: req.Profile,
		Agent: req.Agent, Description: req.Description,
		Rounds: totalRounds, Verification: lastResult.Verification,
		Evidence: evidence, ChangedTargets: changedTargets,
	}
	conclusion, findings, blockers := parseChildSemanticResult(lastResult.Message.Content, evidence)
	base.Conclusion = conclusion
	base.Findings = findings
	base.Blockers = blockers
	base.Summary = conclusion
	base.Conversation = append([]domain.Message(nil), conversation...)

	if req.Profile == ProfileIntelligence && lastResult.Verification.Mutated && !lastResult.Verification.Verified {
		base.Blockers = append(base.Blockers, "changes were not verified after the final mutation")
		return base, ErrUnverifiedChanges
	}
	if req.Profile == ProfileStrength && lastResult.Verification.Mutated && !lastResult.Verification.Verified {
		const warning = "Warning: changes were not verified after the final mutation."
		base.Blockers = append(base.Blockers, "changes were not verified after the final mutation")
		base.Summary = truncateSummary(base.Conclusion+"\n\n"+warning, maxSummaryBytes)
	}

	return base, nil
}

type skillRegistryBinder interface {
	BindSkillRegistry(*skill.Registry) tool.Handler
}

func bindSkillRegistry(registry tool.Registry, skills *skill.Registry) tool.Registry {
	if registry == nil || skills == nil {
		return registry
	}
	scoped, ok := registry.(*scopedRegistry)
	if !ok {
		return registry
	}
	for name, handler := range scoped.handlers {
		if binder, ok := handler.(skillRegistryBinder); ok {
			scoped.handlers[name] = binder.BindSkillRegistry(skills)
		}
	}
	return scoped
}

func formatUserPrompt(req Request) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("Task: %s\n", req.Task))
	if req.Context != "" {
		b.WriteString(fmt.Sprintf("\nContext:\n%s\n", req.Context))
	}
	return b.String()
}

func truncateSummary(summary string, maxBytes int) string {
	const suffix = "\n... [output truncated]"
	if maxBytes <= 0 {
		return ""
	}
	summary = strings.ToValidUTF8(summary, "�")
	if len(summary) <= maxBytes {
		return summary
	}
	if maxBytes <= len(suffix) {
		return suffix[:maxBytes]
	}
	cut := maxBytes - len(suffix)
	for cut > 0 && !utf8.ValidString(summary[:cut]) {
		cut--
	}
	return summary[:cut] + suffix
}
