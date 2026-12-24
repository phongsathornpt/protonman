package config

import (
	"context"
	"fmt"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/packages/shared/appdirs"
)

// UserPermissionSettingsStore persists user-level permission settings in
// ~/.protonman/config.json for the desktop Permissions page.
type UserPermissionSettingsStore struct{ homeDir string }

func NewUserPermissionSettingsStore(homeDir string) *UserPermissionSettingsStore {
	return &UserPermissionSettingsStore{homeDir: homeDir}
}

func (s *UserPermissionSettingsStore) Load(ctx context.Context) (permission.Settings, error) {
	if err := ctx.Err(); err != nil {
		return permission.Settings{}, err
	}
	dirs, err := appdirs.Resolve(s.homeDir)
	if err != nil {
		return permission.Settings{}, err
	}
	doc, exists, err := readDocument(dirs.Config, "config file", false)
	if err != nil {
		return permission.Settings{}, err
	}
	settings := permission.Settings{
		Mode:     permission.ModeAsk,
		Default:  permission.ActionAsk,
		Rules:    make([]permission.Rule, 0),
		Approval: permission.DefaultApprovalConfig(),
	}
	if !exists {
		return settings, nil
	}
	if strings.TrimSpace(doc.Permission.Default) != "" {
		action, parseErr := permission.ParseAction(doc.Permission.Default)
		if parseErr != nil {
			return permission.Settings{}, fmt.Errorf("permission.default: %w", parseErr)
		}
		settings.Default = action
	}
	for index, rawRule := range doc.Permission.Rules {
		rule, decodeErr := decodeRule(rawRule)
		if decodeErr != nil {
			return permission.Settings{}, fmt.Errorf("permission.rules[%d]: %w", index, decodeErr)
		}
		settings.Rules = append(settings.Rules, rule)
	}
	if approval := doc.Permission.Approval; approval != nil {
		if approval.SessionGrants != nil {
			settings.Approval.SessionGrants = *approval.SessionGrants
		}
		if approval.InteractiveReview != nil {
			settings.Approval.InteractiveReview = *approval.InteractiveReview
		}
		if approval.OutsideWorkspaceWrites != nil {
			settings.Approval.OutsideWorkspaceWrites = *approval.OutsideWorkspaceWrites
		}
	}
	settings.ProtectedPaths = append([]string(nil), doc.Workspace.ProtectedPaths...)
	if strings.TrimSpace(doc.UI.PermissionMode) != "" {
		mode, parseErr := permission.ParseMode(doc.UI.PermissionMode)
		if parseErr != nil {
			return permission.Settings{}, fmt.Errorf("ui.permission_mode: %w", parseErr)
		}
		settings.Mode = mode
	}
	return settings, nil
}

func (s *UserPermissionSettingsStore) Save(ctx context.Context, settings permission.Settings) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	normalized, err := app.NormalizePermissionSettings(settings)
	if err != nil {
		return err
	}
	dirs, err := appdirs.Resolve(s.homeDir)
	if err != nil {
		return err
	}
	approval := &filePermissionApproval{
		SessionGrants:          boolPointer(normalized.Approval.SessionGrants),
		InteractiveReview:      boolPointer(normalized.Approval.InteractiveReview),
		OutsideWorkspaceWrites: boolPointer(normalized.Approval.OutsideWorkspaceWrites),
	}
	return modifyUserConfigFile(dirs.Home, false, func(doc *fileDocument) {
		doc.Permission.Default = normalized.Default.String()
		doc.Permission.Approval = approval
		doc.Permission.Rules = make([]fileRule, 0, len(normalized.Rules))
		for _, rule := range normalized.Rules {
			doc.Permission.Rules = append(doc.Permission.Rules, permissionRuleToFileRule(rule))
		}
		doc.Workspace.ProtectedPaths = append([]string(nil), normalized.ProtectedPaths...)
		doc.UI.PermissionMode = permissionModeSetting(normalized.Mode)
	})
}

func boolPointer(value bool) *bool {
	return &value
}

func permissionModeSetting(mode permission.Mode) string {
	if mode == permission.ModeDeny {
		return "plan"
	}
	return mode.String()
}

func permissionRuleToFileRule(rule permission.Rule) fileRule {
	patternMode := ""
	if rule.PatternMode == permission.PatternModeDomain {
		patternMode = "domain"
	}
	pattern := permission.NormalizePattern(rule.Tool, rule.PatternMode, rule.Pattern)
	if rule.PatternMode != permission.PatternModeDomain && (strings.EqualFold(strings.TrimSpace(pattern), "all") || strings.TrimSpace(pattern) == "") {
		pattern = "*"
	}
	return fileRule{
		Action:      rule.Action.String(),
		Tool:        string(rule.Tool),
		Pattern:     pattern,
		PatternMode: patternMode,
	}
}
