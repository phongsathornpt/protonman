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
		subProfileVMs = append(subProfileVMs, model.SubagentProfileView{
			Profile:          sp.Profile,
			ShortLabel:       sp.ShortLabel,
			Description:      sp.Description,
			Mutating:         sp.Mutating,
			DefaultReasoning: sp.DefaultReasoning,
			Runtime:          sp.Runtime,
			Provider:         sp.Provider,
			Model:            sp.Model,
			ReasoningEffort:  sp.ReasoningEffort,
		})
	}
	disconnected := snap.Connection != controller.ConnectionConnected && snap.Connection != ""
	return model.ProfileSettingsView{
		SubagentsEnabled: base.SubagentsEnabled || !snap.ProfileSettingsLoaded,
		Profile:          base.Profile,
		Runtime:          base.Runtime,
		ReasoningEffort:  base.ReasoningEffort,
		Subagents:        subProfileVMs,
		Loaded:           snap.ProfileSettingsLoaded,
		Saving:           snap.ProfileSettingsSaving,
		Unsupported:      snap.ProfileSettingsUnsupported,
		Disconnected:     disconnected,
		Error:            snap.ProfileSettingsError,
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
