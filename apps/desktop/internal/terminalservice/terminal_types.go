package terminalservice

// TerminalColorKind identifies how a terminal cell color resolves.
type TerminalColorKind uint8

const (
	TerminalColorDefault TerminalColorKind = iota
	TerminalColorIndex
	TerminalColorRGB
)

// TerminalColor is a terminal SGR color. Default colors resolve from the
// desktop theme; indexed colors resolve from the ANSI palette; RGB colors are
// explicit truecolor values.
type TerminalColor struct {
	Kind  TerminalColorKind
	Index uint8
	R     uint8
	G     uint8
	B     uint8
}

// TerminalStyle is the SGR attribute set attached to one terminal cell.
type TerminalStyle struct {
	FG        TerminalColor
	BG        TerminalColor
	Bold      bool
	Dim       bool
	Italic    bool
	Underline bool
	Reverse   bool
}

// TerminalCell is one character cell in a terminal screen. Text may hold a
// grapheme cluster; Wide marks the first and second cells of a wide rune.
type TerminalCell struct {
	Text  string
	Wide  uint8 // 0 normal, 1 first half, 2 continuation
	Style TerminalStyle
}

// TerminalScreen is a presentation-neutral snapshot of a terminal's visible
// viewport plus bounded scrollback history.
type TerminalScreen struct {
	Cols          int
	Rows          int
	Viewport      [][]TerminalCell
	Scrollback    [][]TerminalCell
	CursorX       int
	CursorY       int
	CursorVisible bool
	Alternate     bool
}

// TerminalSnapshot is the immutable per-frame view of one user terminal.
type TerminalSnapshot struct {
	ID          string
	SessionID   string
	Title       string
	Command     string
	Cwd         string
	Running     bool
	HasExitCode bool
	ExitCode    int
	Cols        int
	Rows        int
	Revision    uint64
	Screen      TerminalScreen
}

// TerminalPolicy bounds the interactive terminal service. The composition
// root supplies values from internal/base/runtimepolicy so the application
// layer does not reach into base defaults.
type TerminalPolicy struct {
	MaxInstances    int
	DefaultCols     int
	DefaultRows     int
	MinCols         int
	MinRows         int
	MaxCols         int
	MaxRows         int
	ScrollbackLines int
	ReadBufferBytes int
}

// TerminalStartOptions configures a new local interactive shell process.
type TerminalStartOptions struct {
	Cwd  string
	Cols int
	Rows int
}

// TerminalProcess is the outbound process boundary for one PTY-backed shell.
// Implementations own process-tree termination and PTY resize semantics.
type TerminalProcess interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	Resize(cols, rows int) error
	Kill() error
	Close() error
	Wait() (int, error)
	Command() string
}

// TerminalProcessFactory starts PTY-backed processes. The composition root
// supplies the concrete platform adapter; the application owns lifecycle.
type TerminalProcessFactory interface {
	StartTerminal(TerminalStartOptions) (TerminalProcess, error)
}
