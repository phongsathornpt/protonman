package history

const (
	defaultHistoryWidth = 80
	// defaultHistoryMaxLines is the fallback scrollback bound for direct
	// constructors (tests). The TUI runtime passes the authoritative
	// runtimepolicy.TUITranscriptMaxLines value into NewHistoryState; this
	// presentation package must not import runtime policy.
	defaultHistoryMaxLines = 1000
)

// HistoryCellKind identifies the semantic role of one transcript cell.
type HistoryCellKind uint8

const (
	// HistoryCellUnknown is the invalid zero value.
	HistoryCellUnknown HistoryCellKind = iota
	HistoryCellUser
	HistoryCellAssistant
	HistoryCellTool
	HistoryCellSystem
	HistoryCellMemory
	HistoryCellError
	HistoryCellReasoning
)

// String returns the human-readable spelling of a history cell kind.
func (k HistoryCellKind) String() string {
	switch k {
	case HistoryCellUser:
		return "user"
	case HistoryCellAssistant:
		return "assistant"
	case HistoryCellTool:
		return "tool"
	case HistoryCellSystem:
		return "system"
	case HistoryCellMemory:
		return "memory"
	case HistoryCellError:
		return "error"
	case HistoryCellReasoning:
		return "reasoning"
	default:
		return "unknown"
	}
}

// HistoryCell is the renderable unit of TUI conversation history.
//
// Rich rendering and raw/copy-friendly output intentionally live behind the
// same abstraction so specialized cells can evolve without teaching the root
// Bubble Tea model about every presentation type.
type HistoryCell interface {
	Kind() HistoryCellKind
	RenderWidth(width int) []string
	RawLines() []string
	LineCount() int
}

// tailRenderableCell can render only the newest maxLines rendered lines
// plus the cell's total rendered line count, avoiding a full render of a
// long streaming cell when only the viewport tail is visible. The returned
// lines must be a suffix of the full RenderWidth output.
type tailRenderableCell interface {
	renderTailWidth(width int, maxLines int) (lines []string, total int)
}

// CollapsibleCell is a HistoryCell that can be expanded or collapsed inline.
type CollapsibleCell interface {
	HistoryCell
	IsExpanded() bool
	SetExpanded(expanded bool)
	ToggleExpanded()
	CanExpand() bool
}

func renderHistoryCell(cell HistoryCell, width int) []string {
	return cell.RenderWidth(width)
}
