package cmdpolicy

import "strings"

// Spec holds canonical slash-command metadata owned by the runtime command policy.
type Spec struct {
	Name     string
	Kind     Kind
	EchoUser bool
}

var specs = []Spec{
	{Name: "help", Kind: KindHelp},
	{Name: "permission", Kind: KindPermission},
	{Name: "low", Kind: KindLow},
	{Name: "model", Kind: KindModel},
	{Name: "provider", Kind: KindProvider},
	{Name: "skills", Kind: KindSkills},
	{Name: "agents", Kind: KindAgents},
	{Name: "context", Kind: KindContext},
	{Name: "mcp", Kind: KindMCP},
	{Name: "diff", Kind: KindDiff},
	{Name: "artifact", Kind: KindArtifact},
	{Name: "goal", Kind: KindGoal},
	{Name: "todo", Kind: KindTodo},
	{Name: "clear", Kind: KindClear},
	{Name: "resume", Kind: KindResume},
	{Name: "call", Kind: KindCall},
	{Name: "quit", Kind: KindQuit},
}

// Specs returns a copy of all canonical slash-command specifications.
func Specs() []Spec {
	return append([]Spec(nil), specs...)
}

// Lookup resolves a canonical command spec by name.
func Lookup(name string) (Spec, bool) {
	canonical := CanonicalName(name)
	for _, spec := range specs {
		if spec.Name == canonical {
			return spec, true
		}
	}
	return Spec{}, false
}

// CanonicalName normalizes a command name for lookup and classification.
func CanonicalName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// IsCommandLine reports whether line uses valid slash/colon command syntax.
func IsCommandLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < 2 {
		return false
	}
	if trimmed[0] != '/' && trimmed[0] != ':' {
		return false
	}
	if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "::") {
		return false
	}
	body := strings.TrimSpace(trimmed[1:])
	if body == "" {
		return false
	}
	parts := strings.SplitN(body, " ", 2)
	name := parts[0]
	if name == "" {
		return false
	}
	if strings.Contains(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, ".") {
		return false
	}
	for _, r := range name {
		if !isValidCommandRune(r) {
			return false
		}
	}
	return true
}

func isValidCommandRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_'
}

// ParsedCommand holds the tokenized components of a slash command line.
type ParsedCommand struct {
	Name     string
	Argument string
	Rest     string
	Parts    []string
}

// ParseCommand parses a slash/colon command line into name, first argument, and trailing text.
func ParseCommand(line string) ParsedCommand {
	if !IsCommandLine(line) {
		return ParsedCommand{}
	}
	trimmed := strings.TrimSpace(line)
	body := strings.TrimSpace(trimmed[1:])
	parts := strings.SplitN(body, " ", 3)
	if len(parts) == 0 {
		return ParsedCommand{}
	}
	parsed := ParsedCommand{Name: CanonicalName(parts[0]), Parts: parts}
	if len(parts) > 1 {
		parsed.Argument = strings.TrimSpace(parts[1])
	}
	if len(body) > len(parts[0]) {
		parsed.Rest = strings.TrimSpace(body[len(parts[0]):])
	}
	return parsed
}
