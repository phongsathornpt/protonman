//go:build desktop_wails

package wailsdesktop

import (
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/model"
)

func buildProfileSettingsView(snap controller.Snapshot) model.ProfileSettingsView {
	base := controller.EnsureProfileDefaults(snap.ProfileSettings)
	subProfileVMs := make([]model.SubagentProfileView, 0, len(base.Subagents))
	for _, sp := range base.Subagents {
		extModel := ""
		if snap.AgentProfileModels != nil {
			extModel = strings.TrimSpace(snap.AgentProfileModels[strings.ToLower(strings.TrimSpace(sp.Profile))])
		}
		subProfileVMs = append(subProfileVMs, model.SubagentProfileView{
			Profile:          sp.Profile,
			ShortLabel:       sp.ShortLabel,
			Description:      sp.Description,
			Mutating:         sp.Mutating,
			DefaultReasoning: sp.DefaultReasoning,
			Runtime:          sp.Runtime,
			Provider:         sp.Provider,
			Model:            sp.Model,
			ExtModel:         extModel,
			ReasoningEffort:  sp.ReasoningEffort,
		})
	}
	agentModels := make(map[string][]string, len(snap.AgentAvailableModels))
	for k, v := range snap.AgentAvailableModels {
		if len(v) > 0 {
			agentModels[strings.ToLower(strings.TrimSpace(k))] = append([]string(nil), v...)
		}
	}
	agentDefaults := make(map[string]string, len(snap.AgentDefaultModels))
	for k, v := range snap.AgentDefaultModels {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			agentDefaults[strings.ToLower(strings.TrimSpace(k))] = trimmed
		}
	}
	agentLoading := make(map[string]bool, len(snap.AgentModelsLoading))
	for k, v := range snap.AgentModelsLoading {
		if v {
			agentLoading[strings.ToLower(strings.TrimSpace(k))] = true
		}
	}
	agentErrs := make(map[string]string, len(snap.AgentModelsError))
	for k, v := range snap.AgentModelsError {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			agentErrs[strings.ToLower(strings.TrimSpace(k))] = trimmed
		}
	}
	provLoading := make(map[string]bool, len(snap.ProviderModelsLoading))
	for k, v := range snap.ProviderModelsLoading {
		if v {
			provLoading[strings.ToLower(strings.TrimSpace(k))] = true
		}
	}
	rootProvider := strings.TrimSpace(snap.ActiveProvider)
	rootModel := strings.TrimSpace(snap.ActiveModel)
	if rootModel == "" {
		rootModel = agentDefaults[controller.ProtonmanAgentID]
	}
	if rootProvider == "" {
		for _, p := range snap.Providers {
			if p.IsActive {
				rootProvider = strings.TrimSpace(p.ID)
				if rootModel == "" {
					rootModel = strings.TrimSpace(p.DefaultModel)
				}
				break
			}
		}
	}
	rootRuntime := strings.ToLower(strings.TrimSpace(base.Runtime))
	if rootRuntime == "" {
		rootRuntime = controller.ProtonmanAgentID
	}
	rootExtModel := ""
	if rootRuntime != controller.ProtonmanAgentID {
		rootExtModel = agentDefaults[rootRuntime]
	}
	disconnected := snap.Connection != controller.ConnectionConnected && snap.Connection != ""
	return model.ProfileSettingsView{
		SubagentsEnabled:      base.SubagentsEnabled || !snap.ProfileSettingsLoaded,
		Profile:               base.Profile,
		Runtime:               base.Runtime,
		ReasoningEffort:       base.ReasoningEffort,
		RootProvider:          rootProvider,
		RootModel:             rootModel,
		RootExtModel:          rootExtModel,
		AgentModels:           agentModels,
		AgentDefaultModels:    agentDefaults,
		AgentModelsLoading:    agentLoading,
		AgentModelsError:      agentErrs,
		ProviderModelsLoading: provLoading,
		Subagents:             subProfileVMs,
		Loaded:                snap.ProfileSettingsLoaded,
		Saving:                snap.ProfileSettingsSaving,
		Unsupported:           snap.ProfileSettingsUnsupported,
		Disconnected:          disconnected,
		Error:                 snap.ProfileSettingsError,
	}
}

func attachProviderModels(providers []model.ProviderItemView, cache map[string][]string) {
	if len(providers) == 0 || len(cache) == 0 {
		return
	}
	for i := range providers {
		if models := cache[strings.ToLower(strings.TrimSpace(providers[i].ID))]; len(models) > 0 {
			providers[i].Models = append([]string(nil), models...)
		} else if models := cache[providers[i].ID]; len(models) > 0 {
			providers[i].Models = append([]string(nil), models...)
		}
	}
}
