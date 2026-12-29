//go:build desktop_mygo

package mygoui

import (
	"io"
	"sync"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
)

const maxTermConnBufferBytes = 512 << 10

// termConn adapts a single terminalservice.Terminals ID to plugins/terminal's
// Options.Conn (io.ReadWriteCloser + Resize(cols, rows int) error) using a
// bounded non-blocking queue so terminalservice's readLoop never stalls.
type termConn struct {
	id   string
	ctrl desktopview.RuntimeController

	mu     sync.Mutex
	cond   *sync.Cond
	buf    []byte
	closed bool
}

func newTermConn(id string, ctrl desktopview.RuntimeController, initial []byte) *termConn {
	c := &termConn{id: id, ctrl: ctrl}
	c.cond = sync.NewCond(&c.mu)
	if len(initial) > 0 {
		if len(initial) > maxTermConnBufferBytes {
			initial = initial[len(initial)-maxTermConnBufferBytes:]
		}
		c.buf = append([]byte(nil), initial...)
	}
	return c
}

func (c *termConn) Read(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for len(c.buf) == 0 && !c.closed {
		c.cond.Wait()
	}
	if len(c.buf) == 0 {
		return 0, io.EOF
	}
	n := copy(p, c.buf)
	if n == len(c.buf) {
		c.buf = c.buf[:0]
	} else {
		remaining := copy(c.buf, c.buf[n:])
		c.buf = c.buf[:remaining]
	}
	return n, nil
}

func (c *termConn) Write(p []byte) (int, error) {
	if c.ctrl != nil && len(p) > 0 {
		cp := append([]byte(nil), p...)
		c.ctrl.WriteTerminal(c.id, cp)
	}
	return len(p), nil
}

func (c *termConn) Resize(cols, rows int) error {
	if c.ctrl != nil && cols > 0 && rows > 0 {
		c.ctrl.ResizeTerminal(c.id, cols, rows)
	}
	return nil
}

func (c *termConn) push(data []byte) {
	if len(data) == 0 {
		return
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	if len(data) >= maxTermConnBufferBytes {
		c.buf = append(c.buf[:0], data[len(data)-maxTermConnBufferBytes:]...)
	} else {
		overflow := len(c.buf) + len(data) - maxTermConnBufferBytes
		if overflow > 0 {
			remaining := copy(c.buf, c.buf[overflow:])
			c.buf = c.buf[:remaining]
		}
		c.buf = append(c.buf, data...)
	}
	c.cond.Signal()
	c.mu.Unlock()
}

func (c *termConn) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.cond.Broadcast()
	c.mu.Unlock()
	return nil
}

type managedGhostty struct {
	term *terminal.Terminal
	conn *termConn
}

type terminalHost struct {
	termSvc *terminalservice.Terminals
	ctrl    desktopview.RuntimeController

	mu        sync.Mutex
	sessions  map[string]*managedGhostty
	errors    map[string]string
	lastTheme string
}

func newTerminalHost(termSvc *terminalservice.Terminals, ctrl desktopview.RuntimeController) *terminalHost {
	h := &terminalHost{
		termSvc:  termSvc,
		ctrl:     ctrl,
		sessions: make(map[string]*managedGhostty),
		errors:   make(map[string]string),
	}
	if termSvc != nil {
		termSvc.SetRawOutputHandler(func(id string, data []byte) {
			h.mu.Lock()
			entry := h.sessions[id]
			h.mu.Unlock()
			if entry != nil && entry.conn != nil {
				entry.conn.push(data)
			}
		})
		termSvc.SetSuppressOutputNotify(true)
	}
	return h
}

func ghosttyTheme(tok CatppuccinTokens) *terminal.Theme {
	return &terminal.Theme{
		Foreground: tok.TermFG,
		Background: tok.TermBG,
		Cursor:     tok.TermCursor,
		CursorText: tok.TermBG,
		Selection:  tok.TermSelection,
		Palette:    tok.TermANSI,
	}
}

func (h *terminalHost) sync(vm model.ViewModel, tok CatppuccinTokens) {
	live := make(map[string]struct{}, len(vm.Terminals))
	for _, t := range vm.Terminals {
		live[t.ID] = struct{}{}
	}
	h.mu.Lock()
	var stale []*managedGhostty
	for id, entry := range h.sessions {
		if _, ok := live[id]; !ok {
			stale = append(stale, entry)
			delete(h.sessions, id)
			delete(h.errors, id)
		}
	}
	themeChanged := h.lastTheme != tok.Name
	h.lastTheme = tok.Name
	var activeEntries []*managedGhostty
	if themeChanged {
		for _, e := range h.sessions {
			activeEntries = append(activeEntries, e)
		}
	}
	h.mu.Unlock()

	for _, e := range stale {
		_ = e.conn.Close()
		_ = e.term.Close()
	}
	if themeChanged {
		tt := ghosttyTheme(tok)
		for _, e := range activeEntries {
			e.term.SetTheme(tt, tt)
		}
	}
}

func (h *terminalHost) getOrCreate(id string, tok CatppuccinTokens) (*terminal.Terminal, string) {
	if id == "" {
		return nil, ""
	}
	h.mu.Lock()
	if entry, ok := h.sessions[id]; ok {
		h.mu.Unlock()
		return entry.term, ""
	}
	if errMsg, ok := h.errors[id]; ok {
		h.mu.Unlock()
		return nil, errMsg
	}
	h.mu.Unlock()

	var hist []byte
	if h.termSvc != nil {
		hist = h.termSvc.RawHistory(id)
	}
	conn := newTermConn(id, h.ctrl, hist)
	tt := ghosttyTheme(tok)
	term, err := terminal.New(terminal.Options{
		Conn:          conn,
		Theme:         tt,
		DarkTheme:     tt,
		NoExitMessage: false,
	})
	if err != nil {
		_ = conn.Close()
		h.mu.Lock()
		h.errors[id] = err.Error()
		h.mu.Unlock()
		return nil, err.Error()
	}

	h.mu.Lock()
	if existing, ok := h.sessions[id]; ok {
		h.mu.Unlock()
		_ = conn.Close()
		_ = term.Close()
		return existing.term, ""
	}
	h.sessions[id] = &managedGhostty{term: term, conn: conn}
	h.mu.Unlock()
	return term, ""
}

func (h *terminalHost) clear(id string) {
	h.mu.Lock()
	entry := h.sessions[id]
	h.mu.Unlock()
	if entry != nil && entry.term != nil {
		entry.term.ClearScrollback()
		entry.term.ClearScreen()
	}
}

func (h *terminalHost) closeID(id string) {
	h.mu.Lock()
	entry := h.sessions[id]
	delete(h.sessions, id)
	delete(h.errors, id)
	h.mu.Unlock()
	if entry != nil {
		_ = entry.conn.Close()
		_ = entry.term.Close()
	}
}

func (h *terminalHost) closeAll() {
	if h.termSvc != nil {
		h.termSvc.SetSuppressOutputNotify(false)
		h.termSvc.SetRawOutputHandler(nil)
	}
	h.mu.Lock()
	entries := make([]*managedGhostty, 0, len(h.sessions))
	for _, e := range h.sessions {
		entries = append(entries, e)
	}
	h.sessions = make(map[string]*managedGhostty)
	h.errors = make(map[string]string)
	h.mu.Unlock()
	for _, e := range entries {
		_ = e.conn.Close()
		_ = e.term.Close()
	}
}
