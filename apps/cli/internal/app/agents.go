package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/agentcatalog"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/agentprofile"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/port"
)

// Agents owns inbound lifecycle/control access to the subagent coordinator.
type Agents struct {
	coordinator *agent.Coordinator
	sessionID   string
}

// SubagentModelResolverSpec contains immutable runtime inputs used to build
// configured per-profile subagent language models.
type SubagentModelResolverSpec struct {
	Providers      map[string]modelconfig.Provider
	Overrides      map[string]modelconfig.SubagentRoute
	SessionID      string
	RequestTimeout time.Duration
	ModelFactory   LanguageModelFactory
}

// BuildSubagentModelResolver validates configured provider/model pairs and
// prebuilds immutable language-model overrides. Missing profiles dynamically
// inherit the current Universal model inside the coordinator.
func BuildSubagentModelResolver(spec SubagentModelResolverSpec) (*agent.ModelResolver, error) {
	if len(spec.Overrides) == 0 {
		return nil, nil
	}
	overrides := make(map[agentprofile.Profile]port.LanguageModel, len(spec.Overrides))
	for rawProfile, configured := range spec.Overrides {
		profile, err := agentprofile.ParseSubagentProfile(rawProfile)
		if err != nil {
			return nil, fmt.Errorf("subagent model %q: %w", rawProfile, err)
		}
		if strings.TrimSpace(configured.Provider.String()) == "" && strings.TrimSpace(configured.Model.String()) == "" {
			continue
		}
		providerKey, provider, ok := lookupProvider(spec.Providers, configured.Provider.String())
		if !ok {
			return nil, fmt.Errorf("agent.subagents.%s: provider %q is not configured", profile, configured.Provider)
		}
		if spec.ModelFactory == nil {
			return nil, fmt.Errorf("agent.subagents.%s: language-model factory is unavailable", profile)
		}
		languageModel := spec.ModelFactory.Build(LanguageModelRequest{
			ProviderName: providerKey, ProviderType: provider.Type, BaseURL: provider.BaseURL, APIKey: provider.APIKey,
			ModelID: configured.Model.String(), SessionID: spec.SessionID, AgentProfile: string(profile), RequestTimeout: spec.RequestTimeout,
		})
		if languageModel == nil {
			return nil, fmt.Errorf("agent.subagents.%s: provider %q requires credentials", profile, providerKey)
		}
		overrides[profile] = languageModel
	}
	if len(overrides) == 0 {
		return nil, nil
	}
	return agent.NewModelResolver(overrides)
}

// BuildSubagentReasoningResolver validates and snapshots per-profile reasoning overrides.
// Profiles configured as auto/default inherit the current global/profile policy.
func BuildSubagentReasoningResolver(configured map[string]modelconfig.SubagentRoute) (*agent.ReasoningResolver, error) {
	if len(configured) == 0 {
		return nil, nil
	}
	overrides := make(map[agentprofile.Profile]domain.ReasoningEffort, len(configured))
	for rawProfile, subagentConfig := range configured {
		profile, err := agentprofile.ParseSubagentProfile(rawProfile)
		if err != nil {
			return nil, fmt.Errorf("subagent reasoning %q: %w", rawProfile, err)
		}
		if subagentConfig.ReasoningEffort != domain.ReasoningDefault {
			overrides[profile] = subagentConfig.ReasoningEffort
		}
	}
	if len(overrides) == 0 {
		return nil, nil
	}
	return agent.NewReasoningResolver(overrides)
}

// BuildSubagentRuntimeResolver validates and snapshots per-profile external ACP
// runtime routes. Empty or "protonman" entries continue using the built-in loop.
func BuildSubagentRuntimeResolver(configured map[string]modelconfig.SubagentRoute) (*agent.RuntimeResolver, error) {
	if len(configured) == 0 {
		return nil, nil
	}
	overrides := make(map[agentprofile.Profile]string, len(configured))
	for rawProfile, subagentConfig := range configured {
		profile, err := agentprofile.ParseSubagentProfile(rawProfile)
		if err != nil {
			return nil, fmt.Errorf("subagent runtime %q: %w", rawProfile, err)
		}
		runtimeID := strings.ToLower(strings.TrimSpace(subagentConfig.Runtime))
		if runtimeID != "" && runtimeID != agent.InternalRuntimeID {
			overrides[profile] = runtimeID
		}
	}
	if len(overrides) == 0 {
		return nil, nil
	}
	return agent.NewRuntimeResolver(overrides)
}

// AgentModelSelectorSpec contains immutable inputs used to build provider-
// neutral models for explicit model references supplied to subagents or agent
// definitions.
type AgentModelSelectorSpec struct {
	Providers      map[string]modelconfig.Provider
	SessionID      string
	RequestTimeout time.Duration
	ModelFactory   LanguageModelFactory
}

// BuildAgentModelSelector returns a resolver that builds a model for an
// explicit provider/model[#variant] reference. Variants are accepted for
// configuration compatibility; providers without variant support ignore them.
func BuildAgentModelSelector(spec AgentModelSelectorSpec) agent.AgentModelResolverFunc {
	return func(rawRef string, fallback port.LanguageModel) (port.LanguageModel, error) {
		ref, err := agentcatalog.ParseModelRef(rawRef)
		if err != nil {
			return nil, err
		}
		if ref.Provider == "" || ref.Model == "" {
			return fallback, nil
		}
		if spec.ModelFactory == nil {
			return nil, fmt.Errorf("language-model factory is unavailable")
		}
		providerKey, provider, ok := lookupProvider(spec.Providers, ref.Provider)
		if !ok {
			return nil, fmt.Errorf("model %q: provider %q is not configured", rawRef, ref.Provider)
		}
		languageModel := spec.ModelFactory.Build(LanguageModelRequest{
			ProviderName: providerKey, ProviderType: provider.Type, BaseURL: provider.BaseURL, APIKey: provider.APIKey,
			ModelID: ref.Model, SessionID: spec.SessionID, AgentProfile: "subagent", RequestTimeout: spec.RequestTimeout,
		})
		if languageModel == nil {
			return nil, fmt.Errorf("model %q: provider %q requires credentials", rawRef, providerKey)
		}
		return languageModel, nil
	}
}

func lookupProvider(providers map[string]modelconfig.Provider, requested string) (string, modelconfig.Provider, bool) {
	requested = strings.TrimSpace(requested)
	if provider, ok := providers[requested]; ok {
		return requested, provider, true
	}
	for key, provider := range providers {
		if strings.EqualFold(key, requested) {
			return key, provider, true
		}
	}
	return "", modelconfig.Provider{}, false
}

func NewAgents(coordinator *agent.Coordinator) Agents { return Agents{coordinator: coordinator} }

func NewAgentsForSession(coordinator *agent.Coordinator, sessionID string) Agents {
	return Agents{coordinator: coordinator, sessionID: strings.TrimSpace(sessionID)}
}
func (a Agents) ForSession(sessionID string) Agents {
	a.sessionID = strings.TrimSpace(sessionID)
	return a
}
func (a Agents) Available() bool { return a.coordinator != nil }
func (a Agents) Subscribe(buffer int) (<-chan agent.Event, func()) {
	if a.coordinator == nil {
		ch := make(chan agent.Event)
		close(ch)
		return ch, func() {}
	}
	return a.coordinator.Subscribe(buffer)
}
func (a Agents) Enabled() bool { return a.coordinator != nil && a.coordinator.Enabled() }
func (a Agents) SetEnabled(enabled bool) {
	if a.coordinator != nil {
		a.coordinator.SetEnabled(enabled)
	}
}
func (a Agents) List() []agent.AgentStatus {
	if a.coordinator == nil {
		return nil
	}
	if a.sessionID != "" {
		return a.coordinator.ListSession(a.sessionID)
	}
	return a.coordinator.List()
}
func (a Agents) CancelSessionAndWait(ctx context.Context) (int, error) {
	if a.coordinator == nil {
		return 0, nil
	}
	return a.coordinator.CancelSessionAndWait(ctx, a.sessionID)
}
func (a Agents) CancelTurn(parentID string, policy agent.CancelPolicy) int {
	if a.coordinator == nil {
		return 0
	}
	return a.coordinator.CancelTurn(agent.TurnRef{SessionID: a.sessionID, TurnID: parentID}, policy)
}
func (a Agents) CancelByParent(parentID string) int {
	if a.coordinator == nil {
		return 0
	}
	if a.sessionID != "" {
		return a.coordinator.CancelByTurn(agent.TurnRef{SessionID: a.sessionID, TurnID: parentID})
	}
	return a.coordinator.CancelByParent(parentID)
}
func (a Agents) SendMessage(ctx context.Context, agentID, message string) (agent.Handle, error) {
	if a.coordinator == nil {
		return agent.Handle{}, fmt.Errorf("subagent coordinator is unavailable")
	}
	return a.coordinator.SendMessage(ctx, agent.AgentRef{SessionID: a.sessionID, AgentID: strings.TrimSpace(agentID)}, message)
}

func (a Agents) LookupResult(agentID string) (*agent.Result, bool) {
	if a.coordinator == nil {
		return nil, false
	}
	_, result, ok := a.coordinator.LookupRef(agent.AgentRef{SessionID: a.sessionID, AgentID: strings.TrimSpace(agentID)})
	return result, ok && result != nil
}

func (a Agents) CancelAgent(id string) error {
	if a.coordinator == nil {
		return fmt.Errorf("subagent coordinator is unavailable")
	}
	return a.coordinator.Cancel(strings.TrimSpace(id))
}

func (a Agents) HasAgent(id string) bool {
	if a.coordinator == nil {
		return false
	}
	if a.sessionID != "" {
		_, ok := a.coordinator.GetRef(agent.AgentRef{SessionID: a.sessionID, AgentID: id})
		return ok
	}
	for _, status := range a.coordinator.List() {
		if status.ID == id {
			return true
		}
	}
	return false
}

func (a Agents) SetLanguageModel(languageModel port.LanguageModel) {
	if a.coordinator != nil {
		a.coordinator.SetLanguageModel(languageModel)
	}
}

func (a Agents) SetPermissionMode(mode permission.Mode) {
	if a.coordinator != nil {
		a.coordinator.SetPermissionMode(mode)
	}
}
func (a Agents) SetReasoningEffort(effort domain.ReasoningEffort) {
	if a.coordinator != nil {
		a.coordinator.SetReasoningEffort(effort)
	}
}
func (a Agents) SetPrompt(prompt toolcall.PermissionPrompt) {
	if a.coordinator != nil {
		a.coordinator.SetPrompt(prompt)
	}
}
func (a Agents) SetCallGuard(guard toolcall.CallGuard) {
	if a.coordinator != nil {
		a.coordinator.SetCallGuard(guard)
	}
}
