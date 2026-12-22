package agentui

import (
	"github.com/phongsathornpt/protonman/apps/cli/internal/base/runtimepolicy"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

// RuntimeDefaults holds initial agent runtime controls copied from configuration.
type RuntimeDefaults struct {
	MaxToolCalls     int
	Profile          string
	SubagentsEnabled bool
	ReasoningEffort  domain.ReasoningEffort
}

// RuntimeState owns TUI-local agent controls across Bubble Tea program restarts.
type RuntimeState struct {
	MaxToolCalls     int
	Profile          string
	SubagentsEnabled bool
	ReasoningEffort  domain.ReasoningEffort
}

func NewRuntimeState(defaults RuntimeDefaults, configured bool) RuntimeState {
	state := RuntimeState{MaxToolCalls: runtimepolicy.TurnMaxToolCalls, SubagentsEnabled: true}
	if configured {
		state.MaxToolCalls = defaults.MaxToolCalls
		state.Profile = defaults.Profile
		state.SubagentsEnabled = defaults.SubagentsEnabled
		state.ReasoningEffort = defaults.ReasoningEffort
	}
	return state
}
