package rules

import (
	"fmt"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
)

// Tabs enumerates permission rule actions shown in the rules editor.
var Tabs = []permission.Action{permission.ActionAllow, permission.ActionAsk, permission.ActionDeny}

// ParseDraft parses `<tool> <pattern>` (with optional `domain:` prefix) into a Rule.
func ParseDraft(action permission.Action, draft string) (permission.Rule, error) {
	fields := strings.Fields(strings.TrimSpace(draft))
	if len(fields) == 0 {
		return permission.Rule{}, fmt.Errorf("enter <tool> <pattern>, e.g. bash go test ./...")
	}
	toolKind := permission.ToolKind(strings.ToLower(fields[0]))
	if !permission.ValidToolKind(toolKind) {
		return permission.Rule{}, fmt.Errorf("unknown tool kind %q (use read, edit, bash, grep, git, web, mcp, or *)", fields[0])
	}
	pattern := "*"
	if len(fields) > 1 {
		pattern = strings.TrimSpace(strings.Join(fields[1:], " "))
	}
	mode := permission.PatternModeGlob
	if strings.HasPrefix(strings.ToLower(pattern), "domain:") {
		mode = permission.PatternModeDomain
		pattern = strings.TrimSpace(pattern[len("domain:"):])
	}
	return permission.Rule{
		Action:      action,
		Tool:        toolKind,
		Pattern:     pattern,
		PatternMode: mode,
	}, nil
}

// FormatDraft renders an existing rule back into inline editor syntax.
func FormatDraft(rule permission.Rule) string {
	pat := rule.Pattern
	if strings.TrimSpace(pat) == "" {
		pat = "*"
	}
	if rule.PatternMode == permission.PatternModeDomain {
		pat = "domain:" + pat
	}
	return string(rule.Tool) + " " + pat
}
