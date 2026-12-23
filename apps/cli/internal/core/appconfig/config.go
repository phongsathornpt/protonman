// Package appconfig defines pure runtime, agent, and provenance configuration
// types shared across configuration loaders, application ports, and inbound UI
// adapters without exposing filesystem loading adapters.
package appconfig

import (
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/base/runtimepolicy"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

// AgentDefinitionConfig is the persisted custom agent definition. Empty fields
// inherit from the built-in definition (if the ID matches one) or runtime defaults.
type AgentDefinitionConfig struct {
	Mode            string                 `json:"mode,omitempty"`
	Description     string                 `json:"description,omitempty"`
	SystemPrompt    string                 `json:"system_prompt,omitempty"`
	Provider        string                 `json:"provider,omitempty"`
	Model           string                 `json:"model,omitempty"`
	Variant         string                 `json:"variant,omitempty"`
	ReasoningEffort domain.ReasoningEffort `json:"reasoning_effort,omitempty"`
	Hidden          bool                   `json:"hidden,omitempty"`
	Mutating        bool                   `json:"mutating,omitempty"`
}

// AgentConfig specifies autonomous agent execution settings.
type AgentConfig struct {
	SubagentsEnabled     bool                                 `json:"subagents_enabled"`
	Subagents            map[string]modelconfig.SubagentRoute `json:"subagents,omitempty"`
	MaxToolCalls         int                                  `json:"max_tool_calls"`
	Profile              string                               `json:"profile"`
	Runtime              string                               `json:"runtime,omitempty"`
	ReasoningEffort      domain.ReasoningEffort               `json:"reasoning_effort"`
	MaxLiveSubagents     int                                  `json:"max_live_subagents"`
	MaxRetainedSubagents int                                  `json:"max_retained_subagents"`
	Definitions          map[string]AgentDefinitionConfig     `json:"definitions,omitempty"`
	SubagentDepth        int                                  `json:"subagent_depth,omitempty"`
	SubagentMaxRuntime   time.Duration                        `json:"-"`
	SubagentWaitTimeout  time.Duration                        `json:"-"`
	SubagentQueueTimeout time.Duration                        `json:"-"`
	CompletedResultTTL   time.Duration                        `json:"-"`
}

// RuntimeConfig specifies execution and network time bounds.
type RuntimeConfig struct {
	TurnTimeout           time.Duration `json:"-"`
	RoundTimeout          time.Duration `json:"-"`
	ToolPermissionTimeout time.Duration `json:"-"`
	ToolExecutionTimeout  time.Duration `json:"-"`
	ModelRequestTimeout   time.Duration `json:"-"`
	ModelDiscoveryTimeout time.Duration `json:"-"`
	WebFetchTimeout       time.Duration `json:"-"`
	ModelCatalogTTL       time.Duration `json:"-"`
}

// DefaultRuntimeConfig returns the default shared runtime policy.
func DefaultRuntimeConfig() RuntimeConfig {
	return RuntimeConfig{
		TurnTimeout:           runtimepolicy.TurnTimeout,
		RoundTimeout:          runtimepolicy.RoundTimeout,
		ToolPermissionTimeout: runtimepolicy.ToolPermissionTimeout,
		ToolExecutionTimeout:  runtimepolicy.ToolExecutionTimeout,
		ModelRequestTimeout:   runtimepolicy.ModelRequestTimeout,
		ModelDiscoveryTimeout: runtimepolicy.ModelDiscoveryTimeout,
		WebFetchTimeout:       runtimepolicy.WebFetchTimeout,
		ModelCatalogTTL:       runtimepolicy.ModelCatalogTTL,
	}
}

// ValueSource identifies which configuration layer last set a field.
type ValueSource string

const (
	SourceDefault ValueSource = "default"
	SourceUser    ValueSource = "user"
	SourceProject ValueSource = "project"
)

const (
	FieldModelDefault          = "model.default"
	FieldModelProvider         = "model.provider"
	FieldAgentProfile          = "agent.profile"
	FieldAgentSubagentsEnabled = "agent.subagents_enabled"
	FieldAgentReasoningEffort  = "agent.reasoning_effort"
	FieldAgentMaxToolCalls     = "agent.max_tool_calls"
	FieldAgentSubagentDepth    = "agent.subagent_depth"
	FieldUIPermissionMode      = "ui.permission_mode"
	FieldSkillsActive          = "skills.active"
)

// CloneProvenance snapshots configuration provenance before crossing ownership boundaries.
func CloneProvenance(in map[string]ValueSource) map[string]ValueSource {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]ValueSource, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}
