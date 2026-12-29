package rules

import (
	"fmt"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
)

// SaveDraft parses draft for action, saves the rule, and removes prev only
// after saving the replacement succeeds.
func SaveDraft(
	action permission.Action,
	draft string,
	prev *permission.Rule,
	addRule func(permission.Rule) error,
	deleteRule func(permission.Rule) error,
	refresh func() []permission.Rule,
) (status, errMsg string, updated []permission.Rule, ok bool) {
	rule, err := ParseDraft(action, draft)
	if err != nil {
		return "", err.Error(), nil, false
	}
	if addRule != nil {
		if err := addRule(rule); err != nil {
			return "", err.Error(), nil, false
		}
	}
	// Fail-safe edit: remove the old rule only after saving the replacement succeeds.
	if prev != nil && *prev != rule && deleteRule != nil {
		if err := deleteRule(*prev); err != nil {
			if refresh != nil {
				updated = refresh()
			}
			return "", err.Error(), updated, false
		}
	}
	if refresh != nil {
		updated = refresh()
	}
	verb := "Added"
	if prev != nil {
		verb = "Updated"
	}
	return fmt.Sprintf("%s %s %s %s", verb, rule.Action.String(), rule.Tool, rule.Pattern), "", updated, true
}

// DeleteSelected removes filtered[selected] and refreshes the rule list.
func DeleteSelected(
	filtered []permission.Rule,
	selected int,
	deleteRule func(permission.Rule) error,
	refresh func() []permission.Rule,
) (status, errMsg string, updated []permission.Rule, ok bool) {
	if len(filtered) == 0 {
		return "", "", nil, false
	}
	target := filtered[min(max(0, selected), len(filtered)-1)]
	if deleteRule != nil {
		if err := deleteRule(target); err != nil {
			return "", err.Error(), nil, false
		}
	}
	if refresh != nil {
		updated = refresh()
	}
	return fmt.Sprintf("Deleted %s %s %s", target.Action.String(), target.Tool, target.Pattern), "", updated, true
}
