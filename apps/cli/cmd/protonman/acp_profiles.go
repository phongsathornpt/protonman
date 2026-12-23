package main

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"sync"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/acp"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/agentprofile"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func acpProfilesControl(runtimeState *appRuntime) acp.ProfilesControl {
	store := app.NewAgentProfileSettings(config.NewUserAgentProfileSettingsStore(runtimeState.homeDir))
	var saveMu sync.Mutex
	return acp.ProfilesControl{
		Get: func(ctx context.Context) (acp.ProtonmanProfilesResult, error) {
			settings, err := store.Load(ctx)
			if err != nil {
				return acp.ProtonmanProfilesResult{}, fmt.Errorf("load profile settings: %w", err)
			}
			return profileSettingsResult(settings), nil
		},
		Save: func(ctx context.Context, params acp.ProtonmanProfilesResult) (acp.ProtonmanProfilesResult, error) {
			settings, err := profileSettingsFromResult(params)
			if err != nil {
				return acp.ProtonmanProfilesResult{}, err
			}
			normalized, err := app.NormalizeAgentProfileSettings(settings)
			if err != nil {
				return acp.ProtonmanProfilesResult{}, err
			}
			saveMu.Lock()
			defer saveMu.Unlock()

			runtimeState.configMu.RLock()
			providers := maps.Clone(runtimeState.config.Providers)
			requestTimeout := runtimeState.config.Runtime.ModelRequestTimeout
			sessionID := runtimeState.sessionID
			runtimeState.configMu.RUnlock()

			var modelFactory app.LanguageModelFactory
			if runtimeState.application.ModelFactory != nil {
				modelFactory = runtimeState.application.ModelFactory
			}
			modelResolver, err := app.BuildSubagentModelResolver(app.SubagentModelResolverSpec{
				Providers:      providers,
				Overrides:      normalized.Subagents,
				SessionID:      sessionID,
				RequestTimeout: requestTimeout,
				ModelFactory:   modelFactory,
			})
			if err != nil {
				return acp.ProtonmanProfilesResult{}, fmt.Errorf("%w (choose a configured provider or clear both provider and model to inherit Universal)", err)
			}
			reasoningResolver, err := app.BuildSubagentReasoningResolver(normalized.Subagents)
			if err != nil {
				return acp.ProtonmanProfilesResult{}, err
			}
			runtimeResolver, err := app.BuildSubagentRuntimeResolver(normalized.Subagents)
			if err != nil {
				return acp.ProtonmanProfilesResult{}, err
			}
			if err := store.Save(ctx, normalized); err != nil {
				return acp.ProtonmanProfilesResult{}, fmt.Errorf("save profile settings: %w", err)
			}
			if runtimeState.coordinator != nil {
				runtimeState.coordinator.SetEnabled(normalized.SubagentsEnabled)
				runtimeState.coordinator.SetReasoningEffort(normalized.ReasoningEffort)
				runtimeState.coordinator.SetModelResolver(modelResolver)
				runtimeState.coordinator.SetReasoningResolver(reasoningResolver)
				runtimeState.coordinator.SetRuntimeResolver(runtimeResolver)
			}
			runtimeState.configMu.Lock()
			runtimeState.config.Agent.SubagentsEnabled = normalized.SubagentsEnabled
			runtimeState.config.Agent.Profile = normalized.Profile
			runtimeState.config.Agent.Runtime = normalized.Runtime
			runtimeState.config.Agent.ReasoningEffort = normalized.ReasoningEffort
			runtimeState.config.Agent.Subagents = maps.Clone(normalized.Subagents)
			runtimeState.configMu.Unlock()
			return profileSettingsResult(normalized), nil
		},
	}
}

func profileSettingsResult(settings app.AgentProfileSettings) acp.ProtonmanProfilesResult {
	effort := "auto"
	if settings.ReasoningEffort != domain.ReasoningDefault {
		effort = string(settings.ReasoningEffort)
	}
	subagents := make([]acp.SubagentProfileInfo, 0, len(agentprofile.SubagentProfiles()))
	for _, profile := range agentprofile.SubagentProfiles() {
		spec, _ := agentprofile.SpecForProfile(profile)
		route := settings.Subagents[string(profile)]
		subEffort := "auto"
		if route.ReasoningEffort != domain.ReasoningDefault {
			subEffort = string(route.ReasoningEffort)
		}
		defaultEffort := string(spec.Reasoning)
		if spec.Reasoning == domain.ReasoningDefault {
			defaultEffort = "auto"
		}
		subagents = append(subagents, acp.SubagentProfileInfo{
			Profile:          string(profile),
			ShortLabel:       profile.ShortLabel(),
			Description:      spec.Description,
			Mutating:         spec.Mutating,
			DefaultReasoning: defaultEffort,
			Runtime:          route.Runtime,
			Provider:         route.Provider.String(),
			Model:            route.Model.String(),
			ReasoningEffort:  subEffort,
		})
	}
	profileName := strings.TrimSpace(settings.Profile)
	if profileName == "" {
		profileName = string(agentprofile.ProfileUniversal)
	}
	rootRuntime := strings.ToLower(strings.TrimSpace(settings.Runtime))
	if rootRuntime == "" {
		rootRuntime = "protonman"
	}
	return acp.ProtonmanProfilesResult{
		SubagentsEnabled: settings.SubagentsEnabled,
		Profile:          profileName,
		Runtime:          rootRuntime,
		ReasoningEffort:  effort,
		Subagents:        subagents,
	}
}

func profileSettingsFromResult(params acp.ProtonmanProfilesResult) (app.AgentProfileSettings, error) {
	effort, err := domain.ParseReasoningEffort(params.ReasoningEffort)
	if err != nil {
		return app.AgentProfileSettings{}, fmt.Errorf("agent.reasoning_effort: %w", err)
	}
	subagents := make(map[string]modelconfig.SubagentRoute, len(params.Subagents))
	for _, item := range params.Subagents {
		subEffort, parseErr := domain.ParseReasoningEffort(item.ReasoningEffort)
		if parseErr != nil {
			return app.AgentProfileSettings{}, fmt.Errorf("agent.subagents.%s.reasoning_effort: %w", item.Profile, parseErr)
		}
		subagents[item.Profile] = modelconfig.SubagentRoute{
			Runtime:         strings.ToLower(strings.TrimSpace(item.Runtime)),
			Provider:        modelconfig.ProviderName(strings.TrimSpace(item.Provider)),
			Model:           modelconfig.ModelID(strings.TrimSpace(item.Model)),
			ReasoningEffort: subEffort,
		}
	}
	return app.AgentProfileSettings{
		SubagentsEnabled: params.SubagentsEnabled,
		Profile:          strings.TrimSpace(params.Profile),
		Runtime:          strings.ToLower(strings.TrimSpace(params.Runtime)),
		ReasoningEffort:  effort,
		Subagents:        subagents,
	}, nil
}
