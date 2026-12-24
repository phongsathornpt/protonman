package config

import (
	"context"
	"fmt"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/agentprofile"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/shared/appdirs"
)

// UserAgentProfileSettingsStore persists user-level agent profile and subagent
// override settings in ~/.protonman/config.json for the desktop Profiles page.
type UserAgentProfileSettingsStore struct{ homeDir string }

func NewUserAgentProfileSettingsStore(homeDir string) *UserAgentProfileSettingsStore {
	return &UserAgentProfileSettingsStore{homeDir: homeDir}
}

func (s *UserAgentProfileSettingsStore) Load(ctx context.Context) (app.AgentProfileSettings, error) {
	if err := ctx.Err(); err != nil {
		return app.AgentProfileSettings{}, err
	}
	dirs, err := appdirs.Resolve(s.homeDir)
	if err != nil {
		return app.AgentProfileSettings{}, err
	}
	doc, exists, err := readDocument(dirs.Config, "config file", false)
	if err != nil {
		return app.AgentProfileSettings{}, err
	}
	settings := app.AgentProfileSettings{
		SubagentsEnabled: true,
		Profile:          string(agentprofile.ProfileUniversal),
		Runtime:          "protonman",
		ReasoningEffort:  domain.ReasoningDefault,
		Subagents:        make(map[string]modelconfig.SubagentRoute),
	}
	if !exists {
		return settings, nil
	}
	if doc.Agent.SubagentsEnabled != nil {
		settings.SubagentsEnabled = *doc.Agent.SubagentsEnabled
	}
	if doc.Agent.Profile != nil && strings.TrimSpace(*doc.Agent.Profile) != "" {
		settings.Profile = strings.TrimSpace(*doc.Agent.Profile)
	}
	if doc.Agent.Runtime != nil && strings.TrimSpace(*doc.Agent.Runtime) != "" {
		settings.Runtime = strings.ToLower(strings.TrimSpace(*doc.Agent.Runtime))
	}
	if doc.Agent.ReasoningEffort != nil {
		effort, parseErr := domain.ParseReasoningEffort(*doc.Agent.ReasoningEffort)
		if parseErr != nil {
			return app.AgentProfileSettings{}, fmt.Errorf("agent.reasoning_effort: %w", parseErr)
		}
		settings.ReasoningEffort = effort
	}
	for rawProfile, raw := range doc.Agent.Subagents {
		effort := domain.ReasoningDefault
		if raw.ReasoningEffort != nil {
			parsed, parseErr := domain.ParseReasoningEffort(*raw.ReasoningEffort)
			if parseErr != nil {
				return app.AgentProfileSettings{}, fmt.Errorf("agent.subagents.%s.reasoning_effort: %w", rawProfile, parseErr)
			}
			effort = parsed
		}
		settings.Subagents[rawProfile] = modelconfig.SubagentRoute{
			Runtime:         strings.ToLower(strings.TrimSpace(raw.Runtime)),
			Provider:        modelconfig.ProviderName(strings.TrimSpace(raw.Provider)),
			Model:           modelconfig.ModelID(strings.TrimSpace(raw.Model)),
			ReasoningEffort: effort,
		}
	}
	return settings, nil
}

func (s *UserAgentProfileSettingsStore) Save(ctx context.Context, settings app.AgentProfileSettings) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	normalized, err := app.NormalizeAgentProfileSettings(settings)
	if err != nil {
		return err
	}
	dirs, err := appdirs.Resolve(s.homeDir)
	if err != nil {
		return err
	}
	return modifyUserConfigFile(dirs.Home, false, func(doc *fileDocument) {
		doc.Agent.SubagentsEnabled = boolPointer(normalized.SubagentsEnabled)
		doc.Agent.Profile = stringPointer(normalized.Profile)
		if normalized.Runtime == "" || normalized.Runtime == "protonman" {
			doc.Agent.Runtime = nil
		} else {
			doc.Agent.Runtime = stringPointer(normalized.Runtime)
		}
		if normalized.ReasoningEffort == domain.ReasoningDefault {
			doc.Agent.ReasoningEffort = stringPointer("auto")
		} else {
			doc.Agent.ReasoningEffort = stringPointer(string(normalized.ReasoningEffort))
		}
		if len(normalized.Subagents) == 0 {
			doc.Agent.Subagents = nil
			return
		}
		subagents := make(map[string]fileSubagent, len(normalized.Subagents))
		for profile, route := range normalized.Subagents {
			entry := fileSubagent{
				Runtime:  route.Runtime,
				Provider: route.Provider.String(),
				Model:    route.Model.String(),
			}
			if route.ReasoningEffort != domain.ReasoningDefault {
				entry.ReasoningEffort = stringPointer(string(route.ReasoningEffort))
			}
			subagents[profile] = entry
		}
		doc.Agent.Subagents = subagents
	})
}

func stringPointer(value string) *string {
	return &value
}
