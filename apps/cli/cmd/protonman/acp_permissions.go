package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/acp"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
)

func acpPermissionsControl(runtimeState *appRuntime) acp.PermissionsControl {
	store := app.NewPermissionSettings(config.NewUserPermissionSettingsStore(runtimeState.homeDir))
	var saveMu sync.Mutex
	return acp.PermissionsControl{
		Get: func(ctx context.Context) (acp.ProtonmanPermissionsResult, error) {
			settings, err := store.Load(ctx)
			if err != nil {
				return acp.ProtonmanPermissionsResult{}, fmt.Errorf("load permission settings: %w", err)
			}
			return permissionSettingsResult(settings), nil
		},
		Save: func(ctx context.Context, params acp.ProtonmanPermissionsResult) (acp.ProtonmanPermissionsResult, error) {
			settings, err := permissionSettingsFromResult(params)
			if err != nil {
				return acp.ProtonmanPermissionsResult{}, err
			}
			normalized, err := app.NormalizePermissionSettings(settings)
			if err != nil {
				return acp.ProtonmanPermissionsResult{}, err
			}
			saveMu.Lock()
			defer saveMu.Unlock()
			prev := snapshotRuntimePermissionSettings(runtimeState)
			if err := applyRuntimePermissionSettings(runtimeState, normalized); err != nil {
				return acp.ProtonmanPermissionsResult{}, err
			}
			if err := store.Save(ctx, normalized); err != nil {
				_ = applyRuntimePermissionSettings(runtimeState, prev)
				return acp.ProtonmanPermissionsResult{}, fmt.Errorf("save permission settings: %w", err)
			}
			return permissionSettingsResult(normalized), nil
		},
		InteractiveReviewEnabled: func() bool {
			if runtimeState == nil {
				return true
			}
			runtimeState.configMu.RLock()
			enabled := runtimeState.config.Approval.InteractiveReview
			runtimeState.configMu.RUnlock()
			return enabled
		},
	}
}

func permissionSettingsResult(settings permission.Settings) acp.ProtonmanPermissionsResult {
	rules := make([]acp.PermissionRuleInfo, 0, len(settings.Rules))
	for _, rule := range settings.Rules {
		patternMode := ""
		if rule.PatternMode == permission.PatternModeDomain {
			patternMode = "domain"
		}
		rules = append(rules, acp.PermissionRuleInfo{
			Action:      rule.Action.String(),
			Tool:        string(rule.Tool),
			Pattern:     rule.Pattern,
			PatternMode: patternMode,
		})
	}
	mode := settings.Mode
	if mode == permission.ModeUnknown {
		mode = permission.ModeAsk
	}
	modeValue := mode.String()
	if mode == permission.ModeDeny {
		modeValue = "plan"
	}
	action := settings.Default
	if action == permission.ActionUnknown {
		action = permission.ActionAsk
	}
	return acp.ProtonmanPermissionsResult{
		Mode:           modeValue,
		DefaultAction:  action.String(),
		Rules:          rules,
		ProtectedPaths: append([]string(nil), settings.ProtectedPaths...),
		Approval: acp.PermissionApprovalInfo{
			SessionGrants:          settings.Approval.SessionGrants,
			InteractiveReview:      settings.Approval.InteractiveReview,
			OutsideWorkspaceWrites: settings.Approval.OutsideWorkspaceWrites,
		},
	}
}

func permissionSettingsFromResult(params acp.ProtonmanPermissionsResult) (permission.Settings, error) {
	mode := permission.ModeAsk
	if strings.TrimSpace(params.Mode) != "" {
		parsed, err := permission.ParseMode(params.Mode)
		if err != nil {
			return permission.Settings{}, err
		}
		mode = parsed
	}
	action := permission.ActionAsk
	if strings.TrimSpace(params.DefaultAction) != "" {
		parsed, err := permission.ParseAction(params.DefaultAction)
		if err != nil {
			return permission.Settings{}, err
		}
		action = parsed
	}
	rules := make([]permission.Rule, 0, len(params.Rules))
	for index, raw := range params.Rules {
		ruleAction, err := permission.ParseAction(raw.Action)
		if err != nil {
			return permission.Settings{}, fmt.Errorf("permission rule %d action: %w", index, err)
		}
		tool, err := permission.ParseToolKind(raw.Tool)
		if err != nil {
			return permission.Settings{}, fmt.Errorf("permission rule %d tool: %w", index, err)
		}
		patternMode, err := permission.ParsePatternMode(raw.PatternMode)
		if err != nil {
			return permission.Settings{}, fmt.Errorf("permission rule %d pattern mode: %w", index, err)
		}
		rules = append(rules, permission.Rule{
			Action:      ruleAction,
			Tool:        tool,
			Pattern:     strings.TrimSpace(raw.Pattern),
			PatternMode: patternMode,
		})
	}
	protected := make([]string, 0, len(params.ProtectedPaths))
	for _, raw := range params.ProtectedPaths {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			protected = append(protected, trimmed)
		}
	}
	return permission.Settings{
		Mode:           mode,
		Default:        action,
		Rules:          rules,
		ProtectedPaths: protected,
		Approval: permission.ApprovalConfig{
			SessionGrants:          params.Approval.SessionGrants,
			InteractiveReview:      params.Approval.InteractiveReview,
			OutsideWorkspaceWrites: params.Approval.OutsideWorkspaceWrites,
		},
	}, nil
}

func snapshotRuntimePermissionSettings(runtimeState *appRuntime) permission.Settings {
	if runtimeState == nil {
		return permission.Settings{Approval: permission.DefaultApprovalConfig()}
	}
	runtimeState.configMu.RLock()
	defer runtimeState.configMu.RUnlock()
	return permission.Settings{
		Mode:           runtimeState.config.Mode,
		Default:        runtimeState.config.Permission.Default,
		Rules:          slices.Clone(runtimeState.config.Permission.Rules),
		ProtectedPaths: slices.Clone(runtimeState.config.ProtectedPaths),
		Approval:       runtimeState.config.Approval,
	}
}

func applyRuntimePermissionSettings(runtimeState *appRuntime, settings permission.Settings) error {
	if runtimeState == nil {
		return fmt.Errorf("runtime is unavailable")
	}
	prev := snapshotRuntimePermissionSettings(runtimeState)
	if err := runtimeState.updateProtectedPaths(settings.ProtectedPaths); err != nil {
		return err
	}
	if runtimeState.service != nil {
		if err := runtimeState.service.SetMode(settings.Mode); err != nil {
			_ = runtimeState.updateProtectedPaths(prev.ProtectedPaths)
			return err
		}
		if policy := runtimeState.service.Policy(); policy != nil {
			if err := policy.SetDefault(settings.Default); err != nil {
				_ = runtimeState.service.SetMode(prev.Mode)
				_ = runtimeState.updateProtectedPaths(prev.ProtectedPaths)
				return err
			}
			if err := policy.SetRules(settings.Rules); err != nil {
				_ = policy.SetDefault(prev.Default)
				_ = runtimeState.service.SetMode(prev.Mode)
				_ = runtimeState.updateProtectedPaths(prev.ProtectedPaths)
				return err
			}
		}
		runtimeState.service.SetSessionGrantsEnabled(settings.Approval.SessionGrants)
		runtimeState.service.SetOutsideWorkspaceWritesAsk(settings.Approval.OutsideWorkspaceWrites)
	}
	runtimeState.configMu.Lock()
	runtimeState.config.Permission.Default = settings.Default
	runtimeState.config.Permission.Rules = slices.Clone(settings.Rules)
	runtimeState.config.Mode = settings.Mode
	runtimeState.config.ProtectedPaths = slices.Clone(settings.ProtectedPaths)
	runtimeState.config.Approval = settings.Approval
	runtimeState.configMu.Unlock()
	return nil
}
