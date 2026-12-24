package mcp

import (
	"fmt"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

// SplitToolName splits an `mcp.<server>.<tool>` identifier into server and tool name.
func SplitToolName(full string) (server, toolName string) {
	trimmed := strings.TrimPrefix(full, "mcp.")
	if server, rest, ok := strings.Cut(trimmed, "."); ok && server != "" && rest != "" {
		return server, rest
	}
	return "mcp", full
}

// SafetyLabel maps tool mutability to the conservative display label used by /mcp.
func SafetyLabel(m tool.Mutability) string {
	switch m {
	case tool.MutabilityReadOnly:
		return "read-only"
	case tool.MutabilityMutating:
		return "mutating"
	default:
		return "potentially mutating"
	}
}

// ParseAddDraft parses `<name> <command> [args...]` from the inline add form.
func ParseAddDraft(draft string) (name, command string, args []string, err error) {
	fields := strings.Fields(strings.TrimSpace(draft))
	if len(fields) < 2 {
		return "", "", nil, fmt.Errorf("enter <name> <command> [args...]")
	}
	return fields[0], fields[1], fields[2:], nil
}
