// Package config loads layered Protonman configuration files.
package config

import (
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/appconfig"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/platform/sandbox"
	"github.com/phongsathornpt/protonman/packages/shared/appdirs"
)

// Options controls which configuration layers are considered.
type Options struct {
	// HomeDir is the user's home directory. An empty value resolves through
	// os.UserHomeDir.
	HomeDir string
	// WorkDir is the workspace directory. An empty value resolves through
	// os.Getwd.
	WorkDir string
	// ProjectTrusted allows project-local config to contribute rules. An
	// untrusted project file is detected and reported but never loaded.
	ProjectTrusted bool
	// ProjectScope reuses a project namespace already resolved by bootstrap.
	ProjectScope *appdirs.ProjectScope
}

// ProviderConfig is the persisted provider connection schema.
type ProviderConfig = modelconfig.Provider

// ProviderSaveOptions controls how a provider update affects model defaults.
type ProviderSaveOptions struct {
	// DefaultModel is persisted as the active model when Activate is true.
	DefaultModel string
	// PreviousName removes the old provider key when a provider is renamed.
	PreviousName string
	// Activate makes the saved provider and model the active defaults.
	Activate bool
}

// ModelConfig is the persisted active model selection.
type ModelConfig = modelconfig.Selection

// SubagentModelConfig is the persisted per-profile model/reasoning override.
type SubagentModelConfig = modelconfig.SubagentRoute

// AgentDefinitionConfig is the persisted OpenCode-style custom agent
// definition. Empty fields are inherited from the built-in definition (if the
// ID matches one) or left to runtime defaults.
type AgentDefinitionConfig = appconfig.AgentDefinitionConfig

// AgentConfig specifies autonomous agent execution settings.
type AgentConfig = appconfig.AgentConfig

// RuntimeConfig specifies execution and network time bounds.
type RuntimeConfig = appconfig.RuntimeConfig

// DefaultRuntimeConfig returns the default shared runtime policy.
func DefaultRuntimeConfig() RuntimeConfig {
	return appconfig.DefaultRuntimeConfig()
}

type ValueSource = appconfig.ValueSource

const (
	SourceDefault = appconfig.SourceDefault
	SourceUser    = appconfig.SourceUser
	SourceProject = appconfig.SourceProject
)

const (
	FieldModelDefault          = appconfig.FieldModelDefault
	FieldModelProvider         = appconfig.FieldModelProvider
	FieldAgentProfile          = appconfig.FieldAgentProfile
	FieldAgentSubagentsEnabled = appconfig.FieldAgentSubagentsEnabled
	FieldAgentReasoningEffort  = appconfig.FieldAgentReasoningEffort
	FieldAgentMaxToolCalls     = appconfig.FieldAgentMaxToolCalls
	FieldAgentSubagentDepth    = appconfig.FieldAgentSubagentDepth
	FieldUIPermissionMode      = appconfig.FieldUIPermissionMode
	FieldSkillsActive          = appconfig.FieldSkillsActive
)

// SkillsConfig specifies configured skill settings.
type SkillsConfig struct {
	Active []string `json:"active,omitempty"`
}

// Snapshot is the effective configuration after layered loading.
type Snapshot struct {
	// Permission is the static permission policy configuration.
	Permission permission.Config
	// Approval holds narrow interactive-permission behavior switches.
	Approval permission.ApprovalConfig
	// Mode is the configured initial permission mode.
	Mode permission.Mode
	// ProtectedPaths are workspace-relative paths that file tools must hide or reject.
	ProtectedPaths []string
	// Sandbox is the requested OS confinement profile. Off is the default.
	Sandbox sandbox.Name
	// Providers are configured AI model providers (e.g. protonman, openai).
	Providers map[string]ProviderConfig
	// Model defines default active model preferences.
	Model ModelConfig
	// Agent defines execution bounds and subagent policy.
	Agent AgentConfig
	// Skills defines active skills preference.
	Skills SkillsConfig
	// Runtime defines shared execution and network policies.
	Runtime RuntimeConfig
	// Sources lists files that were loaded successfully.
	Sources []string
	// Provenance records the configuration layer that last set selected fields.
	Provenance map[string]ValueSource
	// Warnings reports safe skips, such as an untrusted project config.
	Warnings []string
}
