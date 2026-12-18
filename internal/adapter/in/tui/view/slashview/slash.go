package slashview

import (
	"strings"

	tuistyle "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/style"
)

type ArgumentMode uint8

const (
	ArgumentNone ArgumentMode = iota
	ArgumentWord
	ArgumentRest
)

type Command struct {
	Name        string
	Description string
	Argument    ArgumentMode
	EchoUser    bool
	PrefixTag   string
	Scope       string
}

func (c Command) FilterValue() string {
	return c.Name + " " + c.Description
}

func (c Command) Title() string {
	if c.PrefixTag != "" {
		return c.PrefixTag + " " + c.Name
	}
	return "/" + c.Name
}

func (c Command) DisplayDescription() string {
	if c.Scope != "" {
		return c.Description + " · " + c.Scope
	}
	return c.Description
}

func Catalog() []Command {
	return []Command{
		{Name: "help", Description: "list commands"},
		{Name: "permission", Description: "select permission mode or manage rules", Argument: ArgumentWord},
		{Name: "low", Description: "inspect or set low concurrency mode", Argument: ArgumentWord},
		{Name: "model", Description: "open model setup or select active model", Argument: ArgumentWord},
		{Name: "provider", Description: "select or configure model providers", Argument: ArgumentRest},
		{Name: "skills", Description: "browse, activate, or toggle agent skills", Argument: ArgumentRest},
		{Name: "agents", Description: "inspect live and retained subagents"},
		{Name: "context", Description: "inspect estimated session context usage"},
		{Name: "mcp", Description: "inspect connected MCP servers and tools"},
		{Name: "diff", Description: "review working tree, turn, or commit diffs"},
		{Name: "artifact", Description: "browse and preview generated files"},
		{Name: "goal", Description: "show, set, and execute the active goal", Argument: ArgumentRest},
		{Name: "todo", Description: "show the TODO pane", Argument: ArgumentWord},
		{Name: "clear", Description: "clear conversation history while preserving session settings"},
		{Name: "resume", Description: "resume a previous session or open session picker", Argument: ArgumentRest},
		{Name: "call", Description: "run a registered tool", Argument: ArgumentRest},
		{Name: "quit", Description: "leave Protonman"},
	}
}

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

type ParsedCommand struct {
	Name     string
	Argument string
	Rest     string
	Parts    []string
}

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

func LookupCommand(name string) (Command, bool) {
	name = CanonicalName(name)
	for _, command := range Catalog() {
		if command.Name == name {
			return command, true
		}
	}
	return Command{}, false
}

func CanonicalName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func FuzzyContains(target, query string) bool {
	target = strings.ToLower(target)
	query = strings.ToLower(query)
	if strings.Contains(target, query) {
		return true
	}
	targetRunes := []rune(target)
	ti := 0
	for _, q := range query {
		found := false
		for ti < len(targetRunes) {
			if targetRunes[ti] == q {
				ti++
				found = true
				break
			}
			ti++
		}
		if !found {
			return false
		}
	}
	return true
}

func (c Command) Matches(query string) bool {
	if query == "" || FuzzyContains(c.Name, query) {
		return true
	}
	return false
}

type ContextKind uint8

const (
	ContextCommand ContextKind = iota
	ContextSkill
	ContextLowConcurrency
)

type Context struct {
	Kind   ContextKind
	Prefix string
	Lead   string
	Query  string
}

func ParseContext(value string) (Context, bool) {
	if !strings.HasPrefix(value, "/") && !strings.HasPrefix(value, ":") {
		return Context{}, false
	}
	prefix := value[:1]
	body := value[1:]
	if strings.HasPrefix(body, "low ") {
		rest := strings.TrimSpace(strings.TrimPrefix(body, "low "))
		return Context{Kind: ContextLowConcurrency, Prefix: prefix, Lead: prefix + "low ", Query: rest}, true
	}
	for _, cmd := range []string{"skills"} {
		if !strings.HasPrefix(body, cmd+" ") {
			continue
		}
		rest := strings.TrimPrefix(body, cmd+" ")
		lead := prefix + cmd + " "
		for _, verb := range []string{"toggle", "deactivate", "disable", "remove", "off", "activate", "enable", "on"} {
			if strings.HasPrefix(rest, verb+" ") {
				return Context{Kind: ContextSkill, Prefix: prefix, Lead: lead + verb + " ", Query: strings.TrimPrefix(rest, verb+" ")}, true
			}
			if rest == verb {
				return Context{}, false
			}
		}
		return Context{Kind: ContextSkill, Prefix: prefix, Lead: lead, Query: rest}, true
	}
	if strings.Contains(body, " ") {
		return Context{}, false
	}
	if strings.Contains(body, "/") || strings.Contains(body, "\\") || strings.Contains(body, ".") {
		return Context{}, false
	}
	for _, r := range body {
		if !isValidCommandRune(r) {
			return Context{}, false
		}
	}
	return Context{Kind: ContextCommand, Prefix: prefix, Lead: prefix, Query: body}, true
}

type Skill struct {
	Name        string
	Description string
	Scope       string
	Active      bool
}

func Matches(context Context, catalog []Command, skills []Skill, icons tuistyle.IconSet) []Command {
	icons = tuistyle.OrUnicodeIcons(icons)
	if context.Kind == ContextLowConcurrency {
		options := []Command{
			{Name: "auto", Description: "use provider/model recommendation"},
			{Name: "on", Description: "force low concurrency for this model"},
			{Name: "off", Description: "disable low concurrency"},
		}
		matches := make([]Command, 0, len(options))
		for _, option := range options {
			if context.Query == "" || FuzzyContains(option.Name, context.Query) {
				matches = append(matches, option)
			}
		}
		return matches
	}
	if context.Kind == ContextSkill {
		matches := make([]Command, 0, len(skills))
		for _, skill := range skills {
			if context.Query != "" && !FuzzyContains(skill.Name, context.Query) && !FuzzyContains(skill.Description, context.Query) {
				continue
			}
			tag := strings.TrimSpace(icons.TodoPending)
			if skill.Active {
				tag = strings.TrimSpace(icons.TodoActive)
			}
			matches = append(matches, Command{Name: skill.Name, Description: skill.Description, PrefixTag: tag, Scope: skill.Scope})
		}
		return matches
	}
	matches := make([]Command, 0, len(catalog)+len(skills))
	for _, command := range catalog {
		if command.Matches(context.Query) {
			matches = append(matches, command)
		}
	}
	for _, skill := range skills {
		if !skill.Active {
			continue
		}
		if context.Query != "" && !FuzzyContains(skill.Name, context.Query) && !FuzzyContains(skill.Description, context.Query) {
			continue
		}
		matches = append(matches, Command{
			Name:        skill.Name,
			Description: skill.Description,
			PrefixTag:   strings.TrimSpace(icons.Skill),
			Argument:    ArgumentRest,
			EchoUser:    true,
		})
	}
	return matches
}
