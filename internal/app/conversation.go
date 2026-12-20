// Package app exposes application use-case boundaries to inbound adapters.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/phongsathornpt/protonman/internal/core/agentprofile"
	"github.com/phongsathornpt/protonman/internal/core/modelcatalog"
	"github.com/phongsathornpt/protonman/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/internal/core/workspace"
	"github.com/phongsathornpt/protonman/internal/engine/prompt"
	"github.com/phongsathornpt/protonman/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/internal/engine/turn"
	"github.com/phongsathornpt/protonman/internal/feature/agent"
	"github.com/phongsathornpt/protonman/internal/feature/skill"
	"github.com/phongsathornpt/protonman/pkg/proton-sdk/domain"
)

// Conversation executes one model/tool turn over an existing message history.
// Run treats the supplied messages and nested payloads as immutable; implementations
// must snapshot before retaining or mutating them. Inbound adapters depend on this
// port instead of the concrete turn loop.
type Conversation interface {
	Run(context.Context, []domain.Message, turn.Sink) (turn.Result, error)
}

// Event and Result are application-level aliases used by inbound adapters.
type Event = turn.Event
type Result = turn.Result
type Sink = turn.Sink

const (
	EventTextDelta      = turn.EventTextDelta
	EventReasoningDelta = turn.EventReasoningDelta
	EventToolCall       = turn.EventToolCall
	EventToolResult     = turn.EventToolResult
	EventMemoryActivity = turn.EventMemoryActivity
	EventCompaction     = turn.EventCompaction
	EventRetryScheduled = turn.EventRetryScheduled
	EventUsage          = turn.EventUsage
	EventCompleted      = turn.EventCompleted
	EventFailed         = turn.EventFailed
)

var (
	ErrEmptyResponse           = turn.ErrEmptyResponse
	ErrToolDispatchUnavailable = turn.ErrToolDispatchUnavailable
	ErrUnresolvedToolCall      = turn.ErrUnresolvedToolCall
)

// ModelContextWindow returns the context window size of the conversation's model, if known.
func ModelContextWindow(conversation Conversation) int {
	loop, ok := conversation.(*turn.Loop)
	if !ok || loop == nil {
		return 0
	}
	return loop.ContextWindow()
}

// ReasoningPolicy returns the explicit reasoning policy when the underlying
// conversation supports session-local reasoning control.
func ReasoningPolicy(conversation Conversation) (domain.ReasoningEffort, bool) {
	loop, ok := conversation.(*turn.Loop)
	if !ok || loop == nil {
		return domain.ReasoningDefault, false
	}
	return loop.ReasoningPolicy()
}

// CloneConversationWithReasoning returns an independent conversation with a
// session-local reasoning policy.
func CloneConversationWithReasoning(conversation Conversation, effort domain.ReasoningEffort, explicit bool) (Conversation, error) {
	loop, ok := conversation.(*turn.Loop)
	if !ok || loop == nil {
		return nil, fmt.Errorf("conversation does not support reasoning overrides")
	}
	return loop.CloneWithReasoningEffort(effort, explicit)
}

// CloneConversationWithGoal returns an independent conversation with only the
// managed active goal changed. The model client and tool service are reused.
func CloneConversationWithGoal(conversation Conversation, goal string) (Conversation, error) {
	loop, ok := conversation.(*turn.Loop)
	if !ok || loop == nil {
		return nil, fmt.Errorf("conversation does not support active goals")
	}
	return loop.CloneWithActiveGoal(goal)
}

// CloneConversationWithTools returns an independent conversation bound to a
// different tool-call service.
func CloneConversationWithTools(conversation Conversation, tools *toolcall.Service) (Conversation, error) {
	loop, ok := conversation.(*turn.Loop)
	if !ok || loop == nil {
		return nil, fmt.Errorf("conversation does not support tool rebinding")
	}
	return loop.CloneWithTools(tools)
}

// ConversationSpec contains runtime inputs required to construct a primary
// conversation. Provider discovery and UI state stay outside this boundary.
type ConversationSpec struct {
	ProviderName    string
	ProviderType    string
	BaseURL         string
	APIKey          string
	ModelID         string
	SessionID       string
	Workspace       string
	WorkspacePolicy *workspace.Workspace
	ActiveGoal      string
	AgentProfile    string
	ReasoningEffort domain.ReasoningEffort
	MaxToolCalls    int
	RequestTimeout  time.Duration
	TurnTimeout     time.Duration
	RoundTimeout    time.Duration
	ModelFactory    LanguageModelFactory
	RemoteModel     *modelcatalog.RemoteModel
	LowConcurrency  modelconfig.LowConcurrencySetting
}

// BuildConversation centralizes model, prompt, and turn-loop construction for
// primary inbound adapters such as TUI, ACP bootstrap, and headless mode.
func BuildConversation(service ToolService, skills *skill.Registry, agents Agents, spec ConversationSpec) (Conversation, error) {
	if service == nil {
		return nil, fmt.Errorf("build conversation: tool-call service is required")
	}
	toolService, ok := service.(*toolcall.Service)
	if !ok || toolService == nil {
		return nil, fmt.Errorf("build conversation: unsupported tool-call service implementation %T", service)
	}
	modelID := strings.TrimSpace(spec.ModelID)
	if modelID == "" {
		return nil, nil
	}
	if spec.ModelFactory == nil {
		return nil, fmt.Errorf("build conversation: language-model factory is required")
	}
	request := LanguageModelRequest{
		ProviderName: spec.ProviderName, ProviderType: spec.ProviderType, BaseURL: spec.BaseURL, APIKey: spec.APIKey,
		ModelID: modelID, SessionID: spec.SessionID, AgentProfile: spec.AgentProfile, RequestTimeout: spec.RequestTimeout,
		RemoteModel: spec.RemoteModel, LowConcurrency: spec.LowConcurrency,
	}
	languageModel := spec.ModelFactory.Build(request)
	if languageModel == nil {
		return nil, nil
	}
	// Children inherit the coordinator's language model. Root-only model
	// decoration, such as durable-memory retrieval, must not leak into child
	// turns, so hand the coordinator the undecorated base when one is exposed.
	agents.SetLanguageModel(subagentLanguageModel(spec.ModelFactory, request, languageModel))
	promptSpec, loopOptions, err := primaryConversationPolicy(spec)
	if err != nil {
		return nil, err
	}
	loopOptions = append([]turn.Option{turn.WithSystemPromptSpec(promptSpec)}, loopOptions...)
	if spec.WorkspacePolicy != nil {
		loopOptions = append(loopOptions, turn.WithWorkspacePolicy(spec.WorkspacePolicy))
	}
	if skills != nil {
		loopOptions = append(loopOptions, turn.WithSkillRegistry(skills))
	}
	if runtimeContext := newSubagentRuntimeContextProvider(agents); runtimeContext != nil {
		loopOptions = append(loopOptions, turn.WithRuntimeContextProvider(runtimeContext))
	}
	return turn.NewLoop(languageModel, toolService, loopOptions...)
}

func primaryConversationPolicy(spec ConversationSpec) (prompt.Spec, []turn.Option, error) {
	promptSpec := prompt.Spec{Workspace: spec.Workspace, ActiveGoal: strings.TrimSpace(spec.ActiveGoal)}
	options := []turn.Option{
		turn.WithMaxToolCalls(spec.MaxToolCalls),
		turn.WithTurnTimeout(spec.TurnTimeout),
		turn.WithRoundTimeout(spec.RoundTimeout),
	}
	if profileName := strings.TrimSpace(spec.AgentProfile); profileName != "" {
		profile, err := agentprofile.ParseProfile(profileName)
		if err != nil {
			return prompt.Spec{}, nil, fmt.Errorf("build conversation profile: %w", err)
		}
		promptSpec.Profile = string(profile)
		if profileSpec, ok := agentprofile.SpecForProfile(profile); ok {
			options = append(options,
				turn.WithGroundingEvidence(profileSpec.GroundingEvidence),
				turn.WithReasoningEffort(profileSpec.Reasoning),
			)
		}
	}
	if spec.ReasoningEffort != domain.ReasoningDefault {
		options = append(options, turn.WithExplicitReasoningEffort(spec.ReasoningEffort))
	}
	return promptSpec, options, nil
}

type subagentRuntimeContextProvider struct {
	coordinator *agent.Coordinator
	synthesis   *agent.SynthesisCoordinator
}

func newSubagentRuntimeContextProvider(agents Agents) *subagentRuntimeContextProvider {
	if agents.coordinator == nil {
		return nil
	}
	return &subagentRuntimeContextProvider{
		coordinator: agents.coordinator,
		synthesis:   agent.NewSynthesisCoordinator(agents.coordinator),
	}
}

func backgroundScope(ctx context.Context) agent.TurnRef {
	ref := agent.TurnRefFromContext(ctx)
	if strings.TrimSpace(ref.SessionID) != "" {
		return agent.TurnRef{SessionID: ref.SessionID}
	}
	return ref
}

func (p *subagentRuntimeContextProvider) Active(ctx context.Context) bool {
	if p == nil || p.coordinator == nil {
		return false
	}
	ref := backgroundScope(ctx)
	if ref.SessionID == "" && ref.TurnID == "" {
		return false
	}
	return p.coordinator.HasLiveForTurn(ref)
}

func (p *subagentRuntimeContextProvider) Pending(ctx context.Context) bool {
	// Delegated work is background-first: it never blocks parent completion.
	return false
}

func (p *subagentRuntimeContextProvider) DrainAtTurnStart(ctx context.Context) ([]domain.Message, error) {
	return p.Drain(ctx)
}

func (p *subagentRuntimeContextProvider) Drain(ctx context.Context) ([]domain.Message, error) {
	if p == nil || p.synthesis == nil {
		return nil, nil
	}
	ref := backgroundScope(ctx)
	if ref.SessionID == "" && ref.TurnID == "" {
		return nil, nil
	}
	batch, err := p.synthesis.DrainReady(ref)
	if err != nil {
		return nil, err
	}
	return p.consumeBatch(ctx, batch)
}

func (p *subagentRuntimeContextProvider) Await(ctx context.Context) ([]domain.Message, error) {
	if p == nil || p.synthesis == nil || p.coordinator == nil {
		return nil, nil
	}
	ref := backgroundScope(ctx)
	if ref.SessionID == "" && ref.TurnID == "" {
		return nil, nil
	}
	for {
		ready, err := p.synthesis.DrainReady(ref)
		if err != nil {
			return nil, err
		}
		if len(ready.Results) > 0 {
			return p.consumeBatch(ctx, ready)
		}
		if !p.coordinator.HasBlockingLiveForTurn(ref) {
			return nil, nil
		}
		batch, err := p.synthesis.Drain(ctx, ref, time.Hour)
		if err != nil {
			return nil, err
		}
		if len(batch.Results) > 0 {
			return p.consumeBatch(ctx, batch)
		}
	}
}

func (p *subagentRuntimeContextProvider) consumeBatch(ctx context.Context, batch agent.SynthesisBatch) ([]domain.Message, error) {
	messages, err := synthesisBatchMessages(batch)
	if err != nil {
		return nil, err
	}
	if len(messages) > 0 {
		p.synthesis.MarkConsumed(ctx, batch)
	}
	return messages, nil
}

func (p *subagentRuntimeContextProvider) Finalize(ctx context.Context) {
	// Background children outlive the parent turn; explicit cancel or session
	// teardown owns their cancellation, and session-scoped synthesis state is
	// retained so results are delivered at most once across turns.
}

type runtimeSubagentResult struct {
	AgentID        string                 `json:"agent_id"`
	Profile        agent.Profile          `json:"profile"`
	Status         string                 `json:"status"`
	Conclusion     string                 `json:"conclusion,omitempty"`
	Findings       []agent.Finding        `json:"findings,omitempty"`
	Verification   turn.VerificationState `json:"verification"`
	Evidence       []agent.EvidenceRef    `json:"evidence"`
	ChangedTargets []string               `json:"changed_targets"`
	Blockers       []string               `json:"blockers,omitempty"`
}

const runtimeSubagentBlockerBytes = 2048

func runtimeSubagentStatus(result agent.Result) string {
	if result.Err == nil {
		return "completed"
	}
	if errors.Is(result.Err, context.Canceled) {
		return "canceled"
	}
	return "failed"
}

func runtimeSubagentBlockers(result agent.Result) []string {
	values := append([]string(nil), result.Blockers...)
	if result.Err != nil {
		text := strings.TrimSpace(strings.ToValidUTF8(result.Err.Error(), ""))
		if text == "" {
			text = "delegated work failed"
		}
		values = append(values, text)
	}
	if len(values) == 0 {
		return nil
	}
	budget := runtimeSubagentBlockerBytes
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(strings.ToValidUTF8(value, ""))
		if value == "" || budget <= 0 {
			continue
		}
		if len(value) > budget {
			cut := max(0, budget-len("..."))
			for cut > 0 && !utf8.ValidString(value[:cut]) {
				cut--
			}
			value = value[:cut] + "..."
		}
		out = append(out, value)
		budget -= len(value)
	}
	return out
}

func runtimeSubagentConclusion(result agent.Result) string {
	if conclusion := strings.TrimSpace(result.Conclusion); conclusion != "" {
		return conclusion
	}
	return strings.TrimSpace(result.Summary)
}

func synthesisBatchMessages(batch agent.SynthesisBatch) ([]domain.Message, error) {
	if len(batch.Results) == 0 {
		return nil, nil
	}
	_ = json.Marshal // keep encoding/json imported for compatibility helpers
	blocks := make([]string, 0, len(batch.Results))
	for _, item := range batch.Results {
		status := runtimeSubagentStatus(item.Result)
		body := runtimeSubagentConclusion(item.Result)
		if blockers := runtimeSubagentBlockers(item.Result); len(blockers) > 0 {
			if body == "" {
				body = strings.Join(blockers, "\n")
			} else {
				body += "\n\n" + strings.Join(blockers, "\n")
			}
		}
		if strings.TrimSpace(body) == "" {
			body = "Subagent completed without a text response."
		}
		description := strings.TrimSpace(item.Result.Description)
		if description == "" {
			description = strings.TrimSpace(item.Result.Agent)
		}
		if description == "" {
			description = "subagent task"
		}
		blocks = append(blocks, fmt.Sprintf(
			"<background-result kind=\"subagent\" sessionID=\"%s\" state=\"%s\" description=\"%s\">\n%s\n</background-result>",
			item.Result.AgentID, status, description, body,
		))
	}
	return []domain.Message{{ID: domain.NewMessageID(), Role: domain.RoleUser, Content: strings.Join(blocks, "\n")}}, nil
}
