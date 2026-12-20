package cmdpolicy

type Kind uint8

const (
	KindUnknown Kind = iota
	KindHelp
	KindPermission
	KindLow
	KindSkills
	KindGoal
	KindClear
	KindTodo
	KindModel
	KindProvider
	KindAgents
	KindContext
	KindMCP
	KindDiff
	KindArtifact
	KindCall
	KindResume
	KindQuit
)

type Command struct {
	Kind     Kind
	Name     string
	Argument string
	Parts    []string
	Rest     string
}

func (c Command) IsKnown() bool {
	return c.Kind != KindUnknown
}

func Classify(line string) Command {
	parsed := ParseCommand(line)
	kind := KindUnknown
	if spec, ok := Lookup(parsed.Name); ok {
		kind = spec.Kind
	}
	return Command{
		Kind:     kind,
		Name:     parsed.Name,
		Argument: parsed.Argument,
		Parts:    parsed.Parts,
		Rest:     parsed.Rest,
	}
}
