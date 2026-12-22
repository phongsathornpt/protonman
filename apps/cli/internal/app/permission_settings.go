package app

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
)

const (
	maxPermissionRules        = 256
	maxProtectedPaths         = 64
	maxPermissionPatternBytes = 2048
)

// PermissionSettingsRepository persists the user-level permission settings
// exposed by the desktop Permissions settings page.
type PermissionSettingsRepository interface {
	Load(context.Context) (permission.Settings, error)
	Save(context.Context, permission.Settings) error
}

// PermissionSettings owns validation and persistence of permission settings.
type PermissionSettings struct {
	repository PermissionSettingsRepository
}

func NewPermissionSettings(repository PermissionSettingsRepository) PermissionSettings {
	return PermissionSettings{repository: repository}
}

func (p PermissionSettings) Available() bool {
	return p.repository != nil
}

func (p PermissionSettings) Load(ctx context.Context) (permission.Settings, error) {
	if p.repository == nil {
		return permission.Settings{}, fmt.Errorf("permission settings repository is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	settings, err := p.repository.Load(ctx)
	if err != nil {
		return permission.Settings{}, err
	}
	return NormalizePermissionSettings(settings)
}

func (p PermissionSettings) Save(ctx context.Context, settings permission.Settings) error {
	if p.repository == nil {
		return fmt.Errorf("permission settings repository is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	normalized, err := NormalizePermissionSettings(settings)
	if err != nil {
		return err
	}
	return p.repository.Save(ctx, normalized)
}

// NormalizePermissionSettings validates and clones permission settings. Rules
// are normalized through the same policy compiler used by the runtime so the
// persisted representation matches live evaluation semantics.
func NormalizePermissionSettings(settings permission.Settings) (permission.Settings, error) {
	mode := settings.Mode
	if mode == permission.ModeUnknown {
		mode = permission.ModeAsk
	}
	if !mode.Valid() {
		return permission.Settings{}, fmt.Errorf("invalid permission mode %v", mode)
	}
	action := settings.Default
	if action == permission.ActionUnknown {
		action = permission.ActionAsk
	}
	if !action.Valid() {
		return permission.Settings{}, fmt.Errorf("invalid permission default action %v", action)
	}
	if len(settings.Rules) > maxPermissionRules {
		return permission.Settings{}, fmt.Errorf("too many permission rules (max %d)", maxPermissionRules)
	}
	policy, err := permission.NewPolicy(permission.Config{Default: action, Rules: settings.Rules})
	if err != nil {
		return permission.Settings{}, err
	}
	normalizedRules := make([]permission.Rule, 0, len(settings.Rules))
	for _, rule := range policy.Rules() {
		if slices.ContainsFunc(normalizedRules, func(existing permission.Rule) bool {
			return existing.Action == rule.Action && existing.Tool == rule.Tool &&
				existing.Pattern == rule.Pattern && existing.PatternMode == rule.PatternMode
		}) {
			continue
		}
		normalizedRules = append(normalizedRules, rule)
	}
	if len(settings.ProtectedPaths) > maxProtectedPaths {
		return permission.Settings{}, fmt.Errorf("too many protected paths (max %d)", maxProtectedPaths)
	}
	protected := make([]string, 0, len(settings.ProtectedPaths))
	for _, raw := range settings.ProtectedPaths {
		path := strings.TrimSpace(raw)
		if path == "" {
			return permission.Settings{}, fmt.Errorf("protected path must not be empty")
		}
		if len(path) > maxPermissionPatternBytes {
			return permission.Settings{}, fmt.Errorf("protected path %q exceeds %d bytes", path, maxPermissionPatternBytes)
		}
		if strings.ContainsAny(path, "\r\n") {
			return permission.Settings{}, fmt.Errorf("protected path must be a single line")
		}
		if slices.Contains(protected, path) {
			continue
		}
		protected = append(protected, path)
	}
	return permission.Settings{
		Mode:           mode,
		Default:        action,
		Rules:          normalizedRules,
		ProtectedPaths: protected,
		Approval:       settings.Approval,
	}, nil
}

// ClonePermissionSettings returns a deep copy of permission settings.
func ClonePermissionSettings(settings permission.Settings) permission.Settings {
	settings.Rules = slices.Clone(settings.Rules)
	settings.ProtectedPaths = slices.Clone(settings.ProtectedPaths)
	return settings
}
