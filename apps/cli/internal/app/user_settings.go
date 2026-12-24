package app

import (
	"fmt"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

// UserSettingsRepository persists portable user-level preferences.
type UserSettingsRepository interface {
	SaveSubagentsEnabled(bool) error
	SaveReasoningEffort(domain.ReasoningEffort) error
	SaveMaxToolCalls(int) error
	SavePermissionRule(permission.Rule) error
	DeletePermissionRule(permission.Rule) error
	SaveActiveSkills([]string) error
}

// UserSettings owns mutations to portable user-level Protonman preferences.
type UserSettings struct{ repository UserSettingsRepository }

func NewUserSettings(repository UserSettingsRepository) UserSettings {
	return UserSettings{repository: repository}
}

func (u UserSettings) SaveSubagentsEnabled(enabled bool) error {
	if u.repository == nil {
		return fmt.Errorf("user settings repository is unavailable")
	}
	return u.repository.SaveSubagentsEnabled(enabled)
}

func (u UserSettings) SaveReasoningEffort(effort domain.ReasoningEffort) error {
	if u.repository == nil {
		return fmt.Errorf("user settings repository is unavailable")
	}
	return u.repository.SaveReasoningEffort(effort)
}

func (u UserSettings) SaveMaxToolCalls(maxToolCalls int) error {
	if u.repository == nil {
		return fmt.Errorf("user settings repository is unavailable")
	}
	return u.repository.SaveMaxToolCalls(maxToolCalls)
}

func (u UserSettings) SavePermissionRule(rule permission.Rule) error {
	if u.repository == nil {
		return fmt.Errorf("user settings repository is unavailable")
	}
	return u.repository.SavePermissionRule(rule)
}

func (u UserSettings) DeletePermissionRule(rule permission.Rule) error {
	if u.repository == nil {
		return fmt.Errorf("user settings repository is unavailable")
	}
	return u.repository.DeletePermissionRule(rule)
}

func (u UserSettings) SaveActiveSkills(activeSkills []string) error {
	if u.repository == nil {
		return fmt.Errorf("user settings repository is unavailable")
	}
	return u.repository.SaveActiveSkills(activeSkills)
}
