package app

import (
	"context"
	"fmt"
	"maps"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/agentprofile"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

// AgentProfileSettings owns the user-level Universal and delegated subagent
// (strength/agility/intelligence) settings exposed by the desktop Profiles tab.
type AgentProfileSettings struct {
	SubagentsEnabled bool
	Profile          string
	Runtime          string
	ReasoningEffort  domain.ReasoningEffort
	Subagents        map[string]modelconfig.SubagentRoute
}

// IsValidRuntimeID reports whether id is empty or a valid lowercase ACP runtime ID.
func IsValidRuntimeID(id string) bool {
	if id == "" {
		return true
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if i == 0 {
			if !isLower && !isDigit {
				return false
			}
			continue
		}
		if !isLower && !isDigit && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// AgentProfileSettingsRepository persists user-level agent profile settings.
type AgentProfileSettingsRepository interface {
	Load(context.Context) (AgentProfileSettings, error)
	Save(context.Context, AgentProfileSettings) error
}

// AgentProfileSettingsService owns validation and persistence of profile settings.
type AgentProfileSettingsService struct {
	repository AgentProfileSettingsRepository
}

func NewAgentProfileSettings(repository AgentProfileSettingsRepository) AgentProfileSettingsService {
	return AgentProfileSettingsService{repository: repository}
}

func (s AgentProfileSettingsService) Available() bool {
	return s.repository != nil
}

func (s AgentProfileSettingsService) Load(ctx context.Context) (AgentProfileSettings, error) {
	if s.repository == nil {
		return AgentProfileSettings{}, fmt.Errorf("agent profile settings repository is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	settings, err := s.repository.Load(ctx)
	if err != nil {
		return AgentProfileSettings{}, err
	}
	return NormalizeAgentProfileSettings(settings)
}

func (s AgentProfileSettingsService) Save(ctx context.Context, settings AgentProfileSettings) error {
	if s.repository == nil {
		return fmt.Errorf("agent profile settings repository is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	normalized, err := NormalizeAgentProfileSettings(settings)
	if err != nil {
		return err
	}
	return s.repository.Save(ctx, normalized)
}

// NormalizeAgentProfileSettings validates and clones agent profile settings.
// Empty/default subagent overrides are pruned so config files stay minimal.
func NormalizeAgentProfileSettings(settings AgentProfileSettings) (AgentProfileSettings, error) {
	profile := string(agentprofile.ProfileUniversal)
	if raw := strings.TrimSpace(settings.Profile); raw != "" {
		parsed, err := agentprofile.ParseProfile(raw)
		if err != nil {
			return AgentProfileSettings{}, err
		}
		profile = string(parsed)
	}
	rootRuntime := strings.ToLower(strings.TrimSpace(settings.Runtime))
	if rootRuntime == "" {
		rootRuntime = "protonman"
	}
	if !IsValidRuntimeID(rootRuntime) {
		return AgentProfileSettings{}, fmt.Errorf("agent.runtime: invalid runtime id %q", settings.Runtime)
	}
	effort := settings.ReasoningEffort
	if !effort.Valid() {
		return AgentProfileSettings{}, fmt.Errorf("agent.reasoning_effort: unsupported reasoning effort %q", effort)
	}
	normalizedSubagents := make(map[string]modelconfig.SubagentRoute)
	for rawKey, route := range settings.Subagents {
		subProfile, err := agentprofile.ParseSubagentProfile(rawKey)
		if err != nil {
			return AgentProfileSettings{}, fmt.Errorf("agent.subagents.%s: %w", rawKey, err)
		}
		runtimeID := strings.ToLower(strings.TrimSpace(route.Runtime))
		if runtimeID == "protonman" {
			runtimeID = ""
		}
		if !IsValidRuntimeID(runtimeID) {
			return AgentProfileSettings{}, fmt.Errorf("agent.subagents.%s.runtime: invalid runtime id %q", subProfile, route.Runtime)
		}
		provider := strings.TrimSpace(route.Provider.String())
		modelID := strings.TrimSpace(route.Model.String())
		if runtimeID != "" {
			if provider != "" || modelID != "" {
				return AgentProfileSettings{}, fmt.Errorf("agent.subagents.%s: external runtime %q cannot be combined with provider/model overrides", subProfile, runtimeID)
			}
		} else if (provider == "") != (modelID == "") {
			return AgentProfileSettings{}, fmt.Errorf("agent.subagents.%s: provider and model must both be set or both be omitted", subProfile)
		}
		if !route.ReasoningEffort.Valid() {
			return AgentProfileSettings{}, fmt.Errorf("agent.subagents.%s.reasoning_effort: unsupported reasoning effort %q", subProfile, route.ReasoningEffort)
		}
		if runtimeID == "" && provider == "" && modelID == "" && route.ReasoningEffort == domain.ReasoningDefault {
			continue
		}
		normalizedSubagents[string(subProfile)] = modelconfig.SubagentRoute{
			Runtime:         runtimeID,
			Provider:        modelconfig.ProviderName(strings.ToLower(provider)),
			Model:           modelconfig.ModelID(modelID),
			ReasoningEffort: route.ReasoningEffort,
		}
	}
	return AgentProfileSettings{
		SubagentsEnabled: settings.SubagentsEnabled,
		Profile:          profile,
		Runtime:          rootRuntime,
		ReasoningEffort:  effort,
		Subagents:        normalizedSubagents,
	}, nil
}

// CloneAgentProfileSettings returns a deep copy of agent profile settings.
func CloneAgentProfileSettings(settings AgentProfileSettings) AgentProfileSettings {
	settings.Subagents = maps.Clone(settings.Subagents)
	return settings
}
