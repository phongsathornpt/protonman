package config

import (
	"fmt"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/agentcatalog"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/platform/sandbox"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func mergeAgentDefinition(definitions map[string]AgentDefinitionConfig, rawID string, raw fileAgentDefinition) error {
	id := agentcatalog.NormalizeID(rawID)
	if err := agentcatalog.ValidateID(id); err != nil {
		return fmt.Errorf("agent.definitions.%s: %w", rawID, err)
	}
	current, existed := definitions[id]
	if !existed {
		if builtin, ok := agentcatalog.BuiltinDefinition(id); ok {
			current.Mode = string(builtin.Mode)
			current.Mutating = builtin.Mutating
		} else {
			current.Mode = string(agentcatalog.ModeAll)
			current.Mutating = true
		}
	}
	prefix := "agent.definitions." + rawID
	if raw.Mode != nil {
		mode, err := agentcatalog.ParseMode(*raw.Mode)
		if err != nil {
			return fmt.Errorf("%s.mode: %w", prefix, err)
		}
		current.Mode = string(mode)
	}
	if raw.Description != nil {
		current.Description = strings.TrimSpace(*raw.Description)
	}
	if raw.SystemPrompt != nil {
		current.SystemPrompt = strings.TrimSpace(*raw.SystemPrompt)
	}
	if raw.Provider != nil {
		current.Provider = strings.TrimSpace(*raw.Provider)
	}
	if raw.Model != nil {
		modelValue := strings.TrimSpace(*raw.Model)
		if hash := strings.IndexByte(modelValue, '#'); hash >= 0 {
			if raw.Variant == nil {
				current.Variant = strings.TrimSpace(modelValue[hash+1:])
			}
			modelValue = modelValue[:hash]
		}
		if raw.Provider == nil && strings.TrimSpace(current.Provider) == "" {
			if slash := strings.IndexByte(modelValue, '/'); slash > 0 {
				current.Provider = strings.TrimSpace(modelValue[:slash])
				modelValue = strings.TrimSpace(modelValue[slash+1:])
			}
		}
		current.Model = modelValue
	}
	if raw.Variant != nil {
		current.Variant = strings.TrimSpace(*raw.Variant)
	}
	if (strings.TrimSpace(current.Provider) == "") != (strings.TrimSpace(current.Model) == "") {
		return fmt.Errorf("%s: provider and model must both be set or both be omitted", prefix)
	}
	if raw.ReasoningEffort != nil {
		effort, err := domain.ParseReasoningEffort(*raw.ReasoningEffort)
		if err != nil {
			return fmt.Errorf("%s.reasoning_effort: %w", prefix, err)
		}
		current.ReasoningEffort = effort
	}
	if raw.Hidden != nil {
		current.Hidden = *raw.Hidden
	}
	if raw.Mutating != nil {
		current.Mutating = *raw.Mutating
	}
	definitions[id] = current
	return nil
}

func mergeDocument(document fileDocument, snapshot *Snapshot, source ValueSource) error {
	if document.Permission.Default != "" {
		defaultAction, err := permission.ParseAction(document.Permission.Default)
		if err != nil {
			return fmt.Errorf("permission.default: %w", err)
		}
		snapshot.Permission.Default = defaultAction
	}
	for index, rawRule := range document.Permission.Rules {
		rule, err := decodeRule(rawRule)
		if err != nil {
			return fmt.Errorf("permission.rules[%d]: %w", index, err)
		}
		snapshot.Permission.Rules = append(snapshot.Permission.Rules, rule)
	}
	if approval := document.Permission.Approval; approval != nil {
		if approval.SessionGrants != nil {
			snapshot.Approval.SessionGrants = *approval.SessionGrants
		}
		if approval.InteractiveReview != nil {
			snapshot.Approval.InteractiveReview = *approval.InteractiveReview
		}
		if approval.OutsideWorkspaceWrites != nil {
			snapshot.Approval.OutsideWorkspaceWrites = *approval.OutsideWorkspaceWrites
		}
	}
	for _, protectedPath := range document.Workspace.ProtectedPaths {
		protectedPath = strings.TrimSpace(protectedPath)
		if protectedPath == "" {
			return fmt.Errorf("workspace.protected_paths contains an empty path")
		}
		snapshot.ProtectedPaths = append(snapshot.ProtectedPaths, protectedPath)
	}
	if document.UI.PermissionMode != "" {
		mode, err := permission.ParseMode(document.UI.PermissionMode)
		if err != nil {
			return fmt.Errorf("ui.permission_mode: %w", err)
		}
		snapshot.Mode = mode
		snapshot.Provenance[FieldUIPermissionMode] = source
	}
	if document.Sandbox.Profile != "" {
		name, err := sandbox.ParseName(document.Sandbox.Profile)
		if err != nil {
			return fmt.Errorf("sandbox.profile: %w", err)
		}
		snapshot.Sandbox = name
	}
	if len(document.Providers) > 0 {
		if snapshot.Providers == nil {
			snapshot.Providers = make(map[string]ProviderConfig)
		}
		for name, provider := range document.Providers {
			snapshot.Providers[name] = provider.config()
		}
	}
	if document.Model.Default != "" {
		snapshot.Model.Default = document.Model.Default
		snapshot.Provenance[FieldModelDefault] = source
	}
	if document.Model.Provider != "" {
		snapshot.Model.Provider = document.Model.Provider
		snapshot.Provenance[FieldModelProvider] = source
	}
	if document.Agent.SubagentsEnabled != nil {
		snapshot.Agent.SubagentsEnabled = *document.Agent.SubagentsEnabled
		snapshot.Provenance[FieldAgentSubagentsEnabled] = source
	}
	if len(document.Agent.Subagents) > 0 {
		if snapshot.Agent.Subagents == nil {
			snapshot.Agent.Subagents = make(map[string]SubagentModelConfig)
		}
		for profile, raw := range document.Agent.Subagents {
			if !validSubagentModelProfile(profile) {
				return fmt.Errorf("agent.subagents.%s: unsupported profile; expected strength, agility, or intelligence", profile)
			}
			runtimeID := strings.ToLower(strings.TrimSpace(raw.Runtime))
			provider := strings.TrimSpace(raw.Provider)
			modelID := strings.TrimSpace(raw.Model)
			if runtimeID != "" && !app.IsValidRuntimeID(runtimeID) {
				return fmt.Errorf("agent.subagents.%s.runtime: invalid runtime id %q", profile, raw.Runtime)
			}
			if (provider == "") != (modelID == "") {
				return fmt.Errorf("agent.subagents.%s: provider and model must both be set or both be omitted", profile)
			}
			if runtimeID != "" && runtimeID != "protonman" && provider != "" {
				return fmt.Errorf("agent.subagents.%s: external runtime %q cannot be combined with provider/model overrides", profile, runtimeID)
			}
			current := snapshot.Agent.Subagents[profile]
			if runtimeID != "" {
				if runtimeID == "protonman" {
					current.Runtime = ""
				} else {
					current.Runtime = runtimeID
					// A later config layer switching to an external runtime replaces any inherited model route.
					current.Provider = ""
					current.Model = ""
				}
			}
			if provider != "" {
				current.Runtime = ""
				current.Provider = modelconfig.ProviderName(provider)
				current.Model = modelconfig.ModelID(modelID)
			}
			if current.Runtime != "" && (current.Provider != "" || current.Model != "") {
				return fmt.Errorf("agent.subagents.%s: external runtime %q cannot be combined with provider/model overrides", profile, current.Runtime)
			}
			if raw.ReasoningEffort != nil {
				effort, err := domain.ParseReasoningEffort(*raw.ReasoningEffort)
				if err != nil {
					return fmt.Errorf("agent.subagents.%s.reasoning_effort: %w", profile, err)
				}
				current.ReasoningEffort = effort
			}
			if current.Runtime != "" || current.Provider != "" || current.Model != "" || current.ReasoningEffort != domain.ReasoningDefault {
				snapshot.Agent.Subagents[profile] = current
			}
		}
	}
	if len(document.Agent.Definitions) > 0 {
		if snapshot.Agent.Definitions == nil {
			snapshot.Agent.Definitions = make(map[string]AgentDefinitionConfig)
		}
		for rawID, raw := range document.Agent.Definitions {
			if err := mergeAgentDefinition(snapshot.Agent.Definitions, rawID, raw); err != nil {
				return err
			}
		}
	}
	if document.Agent.SubagentDepth != nil {
		if *document.Agent.SubagentDepth <= 0 {
			return fmt.Errorf("agent.subagent_depth must be positive")
		}
		snapshot.Agent.SubagentDepth = *document.Agent.SubagentDepth
		snapshot.Provenance[FieldAgentSubagentDepth] = source
	}
	if document.Agent.MaxToolCalls != nil {
		if *document.Agent.MaxToolCalls < 0 {
			return fmt.Errorf("agent.max_tool_calls must be non-negative")
		}
		snapshot.Agent.MaxToolCalls = *document.Agent.MaxToolCalls
		snapshot.Provenance[FieldAgentMaxToolCalls] = source
	}
	if document.Agent.Profile != nil {
		snapshot.Agent.Profile = strings.TrimSpace(*document.Agent.Profile)
		snapshot.Provenance[FieldAgentProfile] = source
	}
	if document.Agent.Runtime != nil {
		runtimeID := strings.ToLower(strings.TrimSpace(*document.Agent.Runtime))
		if runtimeID == "" {
			runtimeID = "protonman"
		} else if !app.IsValidRuntimeID(runtimeID) {
			return fmt.Errorf("agent.runtime: invalid runtime id %q", *document.Agent.Runtime)
		}
		snapshot.Agent.Runtime = runtimeID
	}
	if document.Agent.ReasoningEffort != nil {
		effort, err := domain.ParseReasoningEffort(*document.Agent.ReasoningEffort)
		if err != nil {
			return fmt.Errorf("agent.reasoning_effort: %w", err)
		}
		snapshot.Agent.ReasoningEffort = effort
		snapshot.Provenance[FieldAgentReasoningEffort] = source
	}
	if document.Agent.MaxLiveSubagents != nil {
		if *document.Agent.MaxLiveSubagents <= 0 {
			return fmt.Errorf("agent.max_live_subagents must be positive")
		}
		snapshot.Agent.MaxLiveSubagents = *document.Agent.MaxLiveSubagents
	}
	if document.Agent.MaxRetainedSubagents != nil {
		if *document.Agent.MaxRetainedSubagents <= 0 {
			return fmt.Errorf("agent.max_retained_subagents must be positive")
		}
		snapshot.Agent.MaxRetainedSubagents = *document.Agent.MaxRetainedSubagents
	}
	if document.Agent.SubagentMaxRuntime != nil {
		d, err := parsePositiveDuration("agent.subagent_max_runtime", *document.Agent.SubagentMaxRuntime)
		if err != nil {
			return err
		}
		snapshot.Agent.SubagentMaxRuntime = d
	}
	if document.Agent.SubagentWaitTimeout != nil {
		d, err := parsePositiveDuration("agent.subagent_wait_timeout", *document.Agent.SubagentWaitTimeout)
		if err != nil {
			return err
		}
		snapshot.Agent.SubagentWaitTimeout = d
	}
	if document.Agent.SubagentQueueTimeout != nil {
		d, err := parsePositiveDuration("agent.subagent_queue_timeout", *document.Agent.SubagentQueueTimeout)
		if err != nil {
			return err
		}
		snapshot.Agent.SubagentQueueTimeout = d
	}
	if document.Agent.CompletedResultTTL != nil {
		d, err := parsePositiveDuration("agent.completed_result_ttl", *document.Agent.CompletedResultTTL)
		if err != nil {
			return err
		}
		snapshot.Agent.CompletedResultTTL = d
	}

	for field, target := range map[string]struct {
		raw *string
		set func(time.Duration)
	}{
		"runtime.turn_timeout":            {document.Runtime.TurnTimeout, func(d time.Duration) { snapshot.Runtime.TurnTimeout = d }},
		"runtime.round_timeout":           {document.Runtime.RoundTimeout, func(d time.Duration) { snapshot.Runtime.RoundTimeout = d }},
		"runtime.tool_permission_timeout": {document.Runtime.ToolPermissionTimeout, func(d time.Duration) { snapshot.Runtime.ToolPermissionTimeout = d }},
		"runtime.tool_execution_timeout":  {document.Runtime.ToolExecutionTimeout, func(d time.Duration) { snapshot.Runtime.ToolExecutionTimeout = d }},
		"runtime.model_request_timeout":   {document.Runtime.ModelRequestTimeout, func(d time.Duration) { snapshot.Runtime.ModelRequestTimeout = d }},
		"runtime.model_discovery_timeout": {document.Runtime.ModelDiscoveryTimeout, func(d time.Duration) { snapshot.Runtime.ModelDiscoveryTimeout = d }},
		"runtime.webFetchTimeout":         {document.Runtime.WebFetchTimeout, func(d time.Duration) { snapshot.Runtime.WebFetchTimeout = d }},
		"runtime.model_catalog_ttl":       {document.Runtime.ModelCatalogTTL, func(d time.Duration) { snapshot.Runtime.ModelCatalogTTL = d }},
	} {
		if target.raw == nil {
			continue
		}
		d, err := parsePositiveDuration(field, *target.raw)
		if err != nil {
			return err
		}
		target.set(d)
	}
	if document.Skills != nil {
		snapshot.Skills.Active = append([]string(nil), document.Skills.Active...)
		snapshot.Provenance[FieldSkillsActive] = source
	}
	return nil
}

func parsePositiveDuration(field, raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, fmt.Errorf("%s must not be empty", field)
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", field, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("%s must be greater than zero", field)
	}
	return d, nil
}

// SaveUserProviderConfig persists or updates a provider configuration in ~/.protonman/config.json.
func decodeRule(raw fileRule) (permission.Rule, error) {
	// Grok defaults omitted rule actions to deny. Keeping that default avoids
	// turning a partially written rule into an accidental allow.
	action := permission.ActionDeny
	if strings.TrimSpace(raw.Action) != "" {
		parsedAction, err := permission.ParseAction(raw.Action)
		if err != nil {
			return permission.Rule{}, fmt.Errorf("action: %w", err)
		}
		action = parsedAction
	}
	toolKind, err := permission.ParseToolKind(raw.Tool)
	if err != nil {
		return permission.Rule{}, fmt.Errorf("tool: %w", err)
	}
	patternMode, err := permission.ParsePatternMode(raw.PatternMode)
	if err != nil {
		return permission.Rule{}, fmt.Errorf("pattern_mode: %w", err)
	}
	pattern := raw.Pattern
	if strings.EqualFold(strings.TrimSpace(pattern), "all") {
		pattern = "*"
	}
	return permission.Rule{
		Action:      action,
		Tool:        toolKind,
		Pattern:     pattern,
		PatternMode: patternMode,
	}, nil
}

func validSubagentModelProfile(profile string) bool {
	switch profile {
	case "strength", "agility", "intelligence":
		return true
	default:
		return false
	}
}
