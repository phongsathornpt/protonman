package terminalservice

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"
)

var (
	ErrTerminalsUnavailable = errors.New("terminal service unavailable")
	ErrTerminalClosed       = errors.New("terminal service closed")
	ErrTerminalLimit        = errors.New("terminal limit reached")
	ErrTerminalNotFound     = errors.New("terminal not found")
)

// Terminals owns local interactive PTY terminals. It is independent of ACP:
// terminal processes are local shells scoped to an authorized workspace and
// live only for the desktop process lifetime. State (screen cells, scrollback,
// lifecycle) is bounded and process output is never logged.
type Terminals struct {
	factory TerminalProcessFactory
	policy  TerminalPolicy

	mu                   sync.Mutex
	closed               bool
	starting             int
	nextID               uint64
	order                []string
	terminals            map[string]*managedTerminal
	onChange             func()
	rawHandler           func(id string, data []byte)
	suppressOutputNotify bool
}

const maxTerminalRawTailBytes = 64 * 1024

type managedTerminal struct {
	id        string
	sessionID string
	title     string
	cwd       string

	mu                 sync.Mutex
	proc               TerminalProcess
	command            string
	cols               int
	rows               int
	screen             *vtScreen
	screenSnap         TerminalScreen
	screenSnapRevision uint64
	rawTail            []byte
	running            bool
	closed             bool
	hasExitCode        bool
	exitCode           int
	revision           uint64
}

// NewTerminals builds a terminal service over the supplied process factory and
// bounded-resource policy.
func NewTerminals(factory TerminalProcessFactory, policy TerminalPolicy) *Terminals {
	if policy.ReadBufferBytes <= 0 {
		policy.ReadBufferBytes = 8 * 1024
	}
	return &Terminals{
		factory:   factory,
		policy:    policy,
		terminals: make(map[string]*managedTerminal),
	}
}

// SetOnChange installs the notification callback invoked when terminal output,
// exit status, or layout changes. It is safe to call before or after use.
func (t *Terminals) SetOnChange(fn func()) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.onChange = fn
	t.mu.Unlock()
}

func (t *Terminals) notify() {
	if t == nil {
		return
	}
	t.mu.Lock()
	fn := t.onChange
	t.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// SetRawOutputHandler installs an optional callback receiving raw PTY bytes
// emitted by managed terminals. When set, each terminal retains up to 64 KB
// of recent raw output so a newly attached native terminal view can replay
// the initial prompt without waiting for new output.
func (t *Terminals) SetRawOutputHandler(fn func(id string, data []byte)) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.rawHandler = fn
	if fn == nil {
		t.suppressOutputNotify = false
	}
	t.mu.Unlock()
}

// SetSuppressOutputNotify disables Go-side VT screen parsing and per-chunk
// onChange notifications when a native terminal view renders raw PTY output
// directly. Lifecycle events (start, exit, resize, clear, close) still notify.
func (t *Terminals) SetSuppressOutputNotify(suppress bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.suppressOutputNotify = suppress
	t.mu.Unlock()
}

// RawHistory returns a copy of the bounded raw PTY byte tail retained for id.
func (t *Terminals) RawHistory(id string) []byte {
	term, err := t.lookup(id)
	if err != nil {
		return nil
	}
	term.mu.Lock()
	defer term.mu.Unlock()
	if len(term.rawTail) == 0 {
		return nil
	}
	out := make([]byte, len(term.rawTail))
	copy(out, term.rawTail)
	return out
}

func appendRawTail(dst, chunk []byte, limit int) []byte {
	if limit <= 0 || len(chunk) == 0 {
		return dst
	}
	if len(chunk) >= limit {
		out := make([]byte, limit)
		copy(out, chunk[len(chunk)-limit:])
		return out
	}
	total := len(dst) + len(chunk)
	if total <= limit {
		return append(dst, chunk...)
	}
	drop := total - limit
	copy(dst, dst[drop:])
	return append(dst[:len(dst)-drop], chunk...)
}

// Start launches a new local interactive shell for sessionID in cwd.
func (t *Terminals) Start(sessionID, cwd, shellPath string, cols, rows int) (TerminalSnapshot, error) {
	if t == nil || t.factory == nil {
		return TerminalSnapshot{}, ErrTerminalsUnavailable
	}
	return t.StartWithFactory(t.factory, sessionID, cwd, shellPath, cols, rows)
}

// StartWithFactory launches a shell through a caller-supplied process factory,
// letting a session route its PTY through a remote transport while sharing the
// same bounded screen/scrollback/lifecycle ownership.
func (t *Terminals) StartWithFactory(factory TerminalProcessFactory, sessionID, cwd, shellPath string, cols, rows int) (TerminalSnapshot, error) {
	if t == nil || factory == nil {
		return TerminalSnapshot{}, ErrTerminalsUnavailable
	}
	sessionID = strings.TrimSpace(sessionID)
	cwd = strings.TrimSpace(cwd)
	if sessionID == "" || cwd == "" {
		return TerminalSnapshot{}, errors.New("terminal requires an active session workspace")
	}
	if cols <= 0 {
		cols = t.policy.DefaultCols
	}
	if rows <= 0 {
		rows = t.policy.DefaultRows
	}
	cols = clampInt(cols, t.policy.MinCols, t.policy.MaxCols)
	rows = clampInt(rows, t.policy.MinRows, t.policy.MaxRows)

	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return TerminalSnapshot{}, ErrTerminalClosed
	}
	if t.policy.MaxInstances > 0 && len(t.terminals)+t.starting >= t.policy.MaxInstances {
		t.mu.Unlock()
		return TerminalSnapshot{}, fmt.Errorf("%w (%d)", ErrTerminalLimit, t.policy.MaxInstances)
	}
	t.starting++
	t.nextID++
	id := fmt.Sprintf("term-%d", t.nextID)
	title := fmt.Sprintf("Terminal %d", t.nextID)
	t.mu.Unlock()

	proc, err := factory.StartTerminal(TerminalStartOptions{Cwd: cwd, Cols: cols, Rows: rows})
	if err != nil {
		t.mu.Lock()
		t.starting--
		t.mu.Unlock()
		return TerminalSnapshot{}, fmt.Errorf("start terminal: %w", err)
	}
	screen := newVTScreen(cols, rows)
	screen.setScrollbackMax(t.policy.ScrollbackLines)
	term := &managedTerminal{
		id: id, sessionID: sessionID, title: title, cwd: cwd,
		proc: proc, command: proc.Command(), cols: cols, rows: rows,
		screen: screen, running: true,
	}
	t.mu.Lock()
	t.starting--
	if t.closed {
		t.mu.Unlock()
		_ = proc.Close()
		return TerminalSnapshot{}, ErrTerminalClosed
	}
	t.terminals[id] = term
	t.order = append(t.order, id)
	t.mu.Unlock()

	go t.readLoop(term, proc)
	go t.waitLoop(term, proc)

	snap, err := t.terminalSnapshot(term)
	if err != nil {
		return TerminalSnapshot{}, err
	}
	t.notify()
	return snap, nil
}

func (t *Terminals) readLoop(term *managedTerminal, proc TerminalProcess) {
	defer func() {
		if recovered := recover(); recovered != nil {
			t.markTerminalExited(term, -1)
		}
		_ = proc.Close()
	}()
	buf := make([]byte, t.policy.ReadBufferBytes)
	for {
		n, err := proc.Read(buf)
		if n > 0 {
			t.mu.Lock()
			rawFn := t.rawHandler
			suppress := rawFn != nil && t.suppressOutputNotify
			t.mu.Unlock()
			var rawCopy []byte
			if rawFn != nil {
				rawCopy = make([]byte, n)
				copy(rawCopy, buf[:n])
			}
			var replies []byte
			term.mu.Lock()
			if !term.closed && term.screen != nil {
				if !suppress {
					term.screen.feed(buf[:n])
					term.revision++
					replies = term.screen.takeReplies()
				}
				if rawFn != nil {
					term.rawTail = appendRawTail(term.rawTail, rawCopy, maxTerminalRawTailBytes)
				}
			}
			closed := term.closed
			term.mu.Unlock()
			if closed {
				return
			}
			if len(replies) > 0 {
				_, _ = proc.Write(replies)
			}
			if rawFn != nil {
				rawFn(term.id, rawCopy)
			}
			if !suppress {
				t.notify()
			}
		}
		if err != nil {
			return
		}
	}
}

func (t *Terminals) waitLoop(term *managedTerminal, proc TerminalProcess) {
	defer func() {
		if recovered := recover(); recovered != nil {
			t.markTerminalExited(term, -1)
		}
	}()
	code, _ := proc.Wait()
	t.markTerminalExited(term, code)
}

func (t *Terminals) markTerminalExited(term *managedTerminal, code int) {
	term.mu.Lock()
	if term.closed {
		term.mu.Unlock()
		return
	}
	term.running = false
	term.hasExitCode = true
	term.exitCode = code
	term.revision++
	term.mu.Unlock()
	t.notify()
}

// Write forwards user input bytes to the terminal PTY.
func (t *Terminals) Write(id string, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	term, err := t.lookup(id)
	if err != nil {
		return err
	}
	term.mu.Lock()
	if term.closed {
		term.mu.Unlock()
		return ErrTerminalClosed
	}
	if !term.running {
		term.mu.Unlock()
		return errors.New("terminal is not running")
	}
	proc := term.proc
	term.mu.Unlock()
	if proc == nil {
		return ErrTerminalUnavailable
	}
	_, err = proc.Write(data)
	return err
}

var ErrTerminalUnavailable = errors.New("terminal process unavailable")

// Resize updates the PTY geometry and screen buffer dimensions.
func (t *Terminals) Resize(id string, cols, rows int) error {
	term, err := t.lookup(id)
	if err != nil {
		return err
	}
	cols = clampInt(cols, t.policy.MinCols, t.policy.MaxCols)
	rows = clampInt(rows, t.policy.MinRows, t.policy.MaxRows)
	term.mu.Lock()
	if term.closed {
		term.mu.Unlock()
		return ErrTerminalClosed
	}
	if cols == term.cols && rows == term.rows {
		term.mu.Unlock()
		return nil
	}
	term.cols, term.rows = cols, rows
	if term.screen != nil {
		term.screen.resize(cols, rows)
	}
	term.revision++
	proc := term.proc
	running := term.running
	term.mu.Unlock()
	if proc != nil && running {
		if err := proc.Resize(cols, rows); err != nil {
			return err
		}
	}
	t.notify()
	return nil
}

// ClearScrollback drops the retained scrollback history for one terminal while
// leaving the visible screen and running process intact.
func (t *Terminals) ClearScrollback(id string) error {
	term, err := t.lookup(id)
	if err != nil {
		return err
	}
	term.mu.Lock()
	if term.closed || term.screen == nil {
		term.mu.Unlock()
		return ErrTerminalClosed
	}
	term.screen.clearScrollback()
	term.rawTail = nil
	term.revision++
	term.mu.Unlock()
	t.notify()
	return nil
}

// Kill terminates the terminal process tree but keeps its retained output and
// exit status visible in the terminal list until closed.
func (t *Terminals) Kill(id string) error {
	term, err := t.lookup(id)
	if err != nil {
		return err
	}
	term.mu.Lock()
	proc := term.proc
	running := term.running
	term.mu.Unlock()
	if proc == nil || !running {
		return nil
	}
	return proc.Kill()
}

// Close terminates and removes a terminal.
func (t *Terminals) Close(id string) error {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	term, ok := t.terminals[id]
	if ok {
		delete(t.terminals, id)
		t.order = removeOrderID(t.order, id)
	}
	t.mu.Unlock()
	if !ok {
		return ErrTerminalNotFound
	}
	t.closeTerminal(term)
	t.notify()
	return nil
}

// CloseSession terminates and removes every terminal owned by sessionID.
func (t *Terminals) CloseSession(sessionID string) {
	if t == nil {
		return
	}
	sessionID = strings.TrimSpace(sessionID)
	var closing []*managedTerminal
	t.mu.Lock()
	kept := make([]string, 0, len(t.order))
	for _, id := range t.order {
		term := t.terminals[id]
		if term != nil && term.sessionID == sessionID {
			closing = append(closing, term)
			delete(t.terminals, id)
			continue
		}
		if term != nil {
			kept = append(kept, id)
		}
	}
	t.order = kept
	t.mu.Unlock()
	for _, term := range closing {
		t.closeTerminal(term)
	}
	if len(closing) > 0 {
		t.notify()
	}
}

// CloseAll terminates every terminal and prevents new terminals from starting.
func (t *Terminals) CloseAll() {
	if t == nil {
		return
	}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	t.closed = true
	// Drop the callback so a closed service cannot retain the UI/controller
	// graph through the notification closure.
	t.onChange = nil
	t.rawHandler = nil
	t.suppressOutputNotify = false
	closing := make([]*managedTerminal, 0, len(t.terminals))
	for _, id := range t.order {
		if term := t.terminals[id]; term != nil {
			closing = append(closing, term)
		}
	}
	t.terminals = make(map[string]*managedTerminal)
	t.order = nil
	t.mu.Unlock()
	for _, term := range closing {
		t.closeTerminal(term)
	}
}

func (t *Terminals) closeTerminal(term *managedTerminal) {
	term.mu.Lock()
	if term.closed {
		term.mu.Unlock()
		return
	}
	term.closed = true
	term.running = false
	proc := term.proc
	term.mu.Unlock()
	if proc != nil {
		_ = proc.Kill()
		_ = proc.Close()
	}
}

// RunningCount reports how many terminals are currently running across all sessions.
func (t *Terminals) RunningCount() int {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	count := 0
	for _, term := range t.terminals {
		if term != nil && term.running {
			count++
		}
	}
	return count
}

// Snapshot returns the terminals owned by sessionID in creation order.
func (t *Terminals) Snapshot(sessionID string) []TerminalSnapshot {
	if t == nil {
		return nil
	}
	sessionID = strings.TrimSpace(sessionID)
	t.mu.Lock()
	terms := make([]*managedTerminal, 0, len(t.order))
	for _, id := range t.order {
		if term := t.terminals[id]; term != nil && term.sessionID == sessionID {
			terms = append(terms, term)
		}
	}
	t.mu.Unlock()
	out := make([]TerminalSnapshot, 0, len(terms))
	for _, term := range terms {
		if snap, err := t.terminalSnapshot(term); err == nil {
			out = append(out, snap)
		}
	}
	return out
}

func (t *Terminals) lookup(id string) (*managedTerminal, error) {
	if t == nil {
		return nil, ErrTerminalsUnavailable
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil, ErrTerminalClosed
	}
	term := t.terminals[id]
	if term == nil {
		return nil, ErrTerminalNotFound
	}
	return term, nil
}

func (t *Terminals) terminalSnapshot(term *managedTerminal) (TerminalSnapshot, error) {
	term.mu.Lock()
	defer term.mu.Unlock()
	if term.screen == nil || term.closed {
		return TerminalSnapshot{}, ErrTerminalClosed
	}
	if term.screenSnap.Rows == 0 || term.screenSnapRevision != term.revision {
		term.screenSnap = term.screen.snapshot()
		term.screenSnapRevision = term.revision
	}
	return TerminalSnapshot{
		ID: term.id, SessionID: term.sessionID,
		Title: term.title, Command: term.command, Cwd: term.cwd,
		Running: term.running, HasExitCode: term.hasExitCode, ExitCode: term.exitCode,
		Cols: term.cols, Rows: term.rows,
		Revision: term.revision,
		Screen:   term.screenSnap,
	}, nil
}

func removeOrderID(order []string, id string) []string {
	for i, candidate := range order {
		if candidate == id {
			last := len(order) - 1
			copy(order[i:], order[i+1:])
			order[last] = ""
			return order[:last]
		}
	}
	return order
}

// TerminalDisplayTitle formats a terminal row title from its command and
// workspace basename, keeping the result bounded for compact chrome.
func TerminalDisplayTitle(snapshot TerminalSnapshot, maxBytes int) string {
	command := strings.TrimSpace(snapshot.Command)
	if command == "" {
		command = "shell"
	}
	workspace := strings.TrimRight(strings.TrimSpace(snapshot.Cwd), "/\\")
	if idx := strings.LastIndexAny(workspace, "/\\"); idx >= 0 && idx+1 < len(workspace) {
		workspace = workspace[idx+1:]
	}
	title := command
	if workspace != "" {
		title += " · " + workspace
	}
	if maxBytes > 0 && len(title) > maxBytes {
		title = title[:maxBytes]
		for len(title) > 0 && !utf8.ValidString(title) {
			title = title[:len(title)-1]
		}
	}
	return title
}
