package terminalservice

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// maxVTRepliesBytes bounds terminal replies queued for a child process so a
	// chatty or stuck program cannot grow the reply buffer without limit.
	maxVTRepliesBytes = 4096
	// maxCellTextBytes bounds one grapheme cluster stored in a cell. Combining
	// marks append to the previous cell, so unbounded output could otherwise
	// grow a single cell indefinitely.
	maxCellTextBytes = 32
	// maxCSIParam saturates parsed CSI parameters well above any supported
	// terminal dimension while keeping conversions fixed-width and bounded.
	maxCSIParam = 1 << 20
)

type vtParseState uint8

const (
	vtStateNormal vtParseState = iota
	vtStateEscape
	vtStateCSI
	vtStateOSC
	vtStateOSCEscape
	vtStateCharset
)

type vtSavePoint struct {
	grid        [][]TerminalCell
	cursorX     int
	cursorY     int
	top         int
	bottom      int
	wrapPending bool
	alt         bool
}

// vtScreen is a bounded VT100/xterm-compatible screen model. It intentionally
// ignores clipboard/OSC side effects and supports the subset required by
// interactive shells and full-screen terminal programs: cursor movement,
// erase/insert/delete operations, scroll regions, alternate screen, SGR
// colors/styles, and bounded scrollback.
type vtScreen struct {
	cols          int
	rows          int
	grid          [][]TerminalCell
	scrollback    [][]TerminalCell
	cursorX       int
	cursorY       int
	savedX        int
	savedY        int
	top           int
	bottom        int
	wrapPending   bool
	autowrap      bool
	cursorVisible bool
	style         TerminalStyle
	alt           bool
	mainSaved     *vtSavePoint
	scrollbackMax int
	state         vtParseState
	csiParams     []byte
	oscEsc        bool
	replies       []byte
	utf8Pending   []byte
}

func newVTScreen(cols, rows int) *vtScreen {
	if cols < 1 {
		cols = 80
	}
	if rows < 1 {
		rows = 24
	}
	s := &vtScreen{
		cols:          cols,
		rows:          rows,
		autowrap:      true,
		cursorVisible: true,
		scrollbackMax: 200,
	}
	s.grid = newVTGrid(cols, rows)
	s.top, s.bottom = 0, rows-1
	return s
}

func newVTGrid(cols, rows int) [][]TerminalCell {
	grid := make([][]TerminalCell, rows)
	for y := range grid {
		grid[y] = newVTRow(cols)
	}
	return grid
}

func newVTRow(cols int) []TerminalCell {
	row := make([]TerminalCell, cols)
	for i := range row {
		row[i].Text = " "
	}
	return row
}

func blankCell() TerminalCell { return TerminalCell{Text: " "} }

func (s *vtScreen) setScrollbackMax(max int) {
	if max < 0 {
		max = 0
	}
	s.scrollbackMax = max
	if len(s.scrollback) > max {
		s.scrollback = append([][]TerminalCell(nil), s.scrollback[len(s.scrollback)-max:]...)
	}
}

func (s *vtScreen) feed(data []byte) {
	for _, b := range data {
		s.feedByte(b)
	}
}

func (s *vtScreen) clearScrollback() {
	s.scrollback = nil
}

func (s *vtScreen) takeReplies() []byte {
	if len(s.replies) == 0 {
		return nil
	}
	out := append([]byte(nil), s.replies...)
	s.replies = s.replies[:0]
	return out
}

func (s *vtScreen) feedByte(b byte) {
	if len(s.utf8Pending) > 0 {
		s.utf8Pending = append(s.utf8Pending, b)
		if !utf8.FullRune(s.utf8Pending) {
			return
		}
		r, size := utf8.DecodeRune(s.utf8Pending)
		if r == utf8.RuneError && size <= 1 {
			// Invalid sequence: drop one byte and continue decoding.
			if s.state == vtStateNormal {
				s.putRune(utf8.RuneError)
			}
			s.utf8Pending = s.utf8Pending[1:]
			if len(s.utf8Pending) > 0 && s.state != vtStateNormal {
				// Escape/OSC states are ASCII-only; drop buffered bytes.
				s.utf8Pending = s.utf8Pending[:0]
			}
			return
		}
		s.utf8Pending = s.utf8Pending[size:]
		if len(s.utf8Pending) == 0 {
			if s.state == vtStateNormal {
				s.putRune(r)
			}
		}
		return
	}
	if b >= 0x80 {
		s.utf8Pending = append(s.utf8Pending[:0], b)
		if !utf8.FullRune(s.utf8Pending) {
			return
		}
		r, size := utf8.DecodeRune(s.utf8Pending)
		s.utf8Pending = s.utf8Pending[size:]
		if s.state == vtStateNormal {
			s.putRune(r)
		}
		return
	}
	switch s.state {
	case vtStateNormal:
		s.feedNormal(b)
	case vtStateEscape:
		s.feedEscape(b)
	case vtStateCSI:
		s.feedCSI(b)
	case vtStateOSC:
		if b == 0x07 {
			s.state = vtStateNormal
		} else if b == 0x1b {
			s.state = vtStateOSCEscape
		}
	case vtStateOSCEscape:
		if b == '\\' {
			s.state = vtStateNormal
		} else {
			s.state = vtStateOSC
		}
	case vtStateCharset:
		s.state = vtStateNormal
	}
}

func (s *vtScreen) feedNormal(b byte) {
	switch b {
	case 0x1b:
		s.state = vtStateEscape
	case '\r':
		s.cursorX = 0
		s.wrapPending = false
	case '\n', '\v', '\f':
		s.lineFeed()
	case '\b':
		if s.cursorX > 0 {
			s.cursorX--
		}
		s.wrapPending = false
	case '\t':
		next := (s.cursorX/8 + 1) * 8
		if next > s.cols-1 {
			next = s.cols - 1
		}
		s.cursorX = next
		s.wrapPending = false
	case 0x07:
		// bell
	default:
		if b >= 0x20 && b < 0x7f {
			s.putRune(rune(b))
		}
	}
}

func (s *vtScreen) feedEscape(b byte) {
	s.state = vtStateNormal
	switch b {
	case '[':
		s.state = vtStateCSI
		s.csiParams = s.csiParams[:0]
	case ']':
		s.state = vtStateOSC
	case '(', ')', '*', '+':
		s.state = vtStateCharset
	case '7':
		s.savedX, s.savedY = s.cursorX, s.cursorY
	case '8':
		s.cursorX, s.cursorY = clampInt(s.savedX, 0, s.cols-1), clampInt(s.savedY, 0, s.rows-1)
		s.wrapPending = false
	case 'D':
		s.lineFeed()
	case 'E':
		s.cursorX = 0
		s.lineFeed()
	case 'M':
		s.reverseIndex()
	case 'c':
		s.reset()
	}
}

func (s *vtScreen) reset() {
	rows := s.rows
	cols := s.cols
	maxScrollback := s.scrollbackMax
	next := newVTScreen(cols, rows)
	next.scrollbackMax = maxScrollback
	*s = *next
}

func (s *vtScreen) feedCSI(b byte) {
	if b >= 0x40 && b <= 0x7e {
		s.handleCSI(string(s.csiParams), b)
		s.state = vtStateNormal
		s.csiParams = s.csiParams[:0]
		return
	}
	if len(s.csiParams) < 128 {
		s.csiParams = append(s.csiParams, b)
	}
}

func parseCSIParams(raw string) (prefix byte, params []int, intermediates string) {
	raw = strings.TrimLeft(raw, " ")
	for len(raw) > 0 && (raw[0] == '?' || raw[0] == '>' || raw[0] == '!') {
		prefix = raw[0]
		raw = raw[1:]
	}
	if idx := strings.IndexAny(raw, " !\"#$%&'()*+,-./"); idx >= 0 {
		intermediates = raw[idx:]
		raw = raw[:idx]
	}
	if raw == "" {
		return prefix, []int{0}, intermediates
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool { return r == ';' || r == ':' })
	params = make([]int, 0, len(fields))
	for _, field := range fields {
		params = append(params, parseCSIParam(field))
	}
	return prefix, params, intermediates
}

// parseCSIParam parses one decimal CSI parameter without architecture-sized
// integer conversion. Empty or non-numeric fields parse as zero (the CSI
// default), and very large values saturate instead of overflowing.
func parseCSIParam(field string) int {
	if field == "" {
		return 0
	}
	n := 0
	for i := 0; i < len(field); i++ {
		c := field[i]
		if c < '0' || c > '9' {
			return 0
		}
		if n >= maxCSIParam {
			continue
		}
		n = n*10 + int(c-'0')
		if n > maxCSIParam {
			n = maxCSIParam
		}
	}
	return n
}

func (s *vtScreen) appendReply(reply string) {
	if len(s.replies)+len(reply) > maxVTRepliesBytes {
		return
	}
	s.replies = append(s.replies, reply...)
}

func csiParam(params []int, index, fallback int) int {
	if index >= len(params) || params[index] == 0 {
		return fallback
	}
	return params[index]
}

func (s *vtScreen) handleCSI(raw string, final byte) {
	prefix, params, intermediates := parseCSIParams(raw)
	_ = intermediates
	if prefix == '?' {
		s.handlePrivateMode(params, final)
		return
	}
	if prefix == '>' || prefix == '=' {
		return
	}
	switch final {
	case 'A':
		s.cursorY = max(0, s.cursorY-csiParam(params, 0, 1))
		s.wrapPending = false
	case 'B':
		s.cursorY = min(s.rows-1, s.cursorY+csiParam(params, 0, 1))
		s.wrapPending = false
	case 'C':
		s.cursorX = min(s.cols-1, s.cursorX+csiParam(params, 0, 1))
		s.wrapPending = false
	case 'D':
		s.cursorX = max(0, s.cursorX-csiParam(params, 0, 1))
		s.wrapPending = false
	case 'E':
		s.cursorY = min(s.rows-1, s.cursorY+csiParam(params, 0, 1))
		s.cursorX = 0
		s.wrapPending = false
	case 'F':
		s.cursorY = max(0, s.cursorY-csiParam(params, 0, 1))
		s.cursorX = 0
		s.wrapPending = false
	case 'G', '`':
		s.cursorX = clampInt(csiParam(params, 0, 1)-1, 0, s.cols-1)
		s.wrapPending = false
	case 'd':
		s.cursorY = clampInt(csiParam(params, 0, 1)-1, 0, s.rows-1)
		s.wrapPending = false
	case 'H', 'f':
		s.cursorY = clampInt(csiParam(params, 0, 1)-1, 0, s.rows-1)
		s.cursorX = clampInt(csiParam(params, 1, 1)-1, 0, s.cols-1)
		s.wrapPending = false
	case 'J':
		s.eraseDisplay(csiParam(params, 0, 0))
	case 'K':
		s.eraseLine(csiParam(params, 0, 0))
	case 'L':
		s.insertLines(csiParam(params, 0, 1))
	case 'M':
		s.deleteLines(csiParam(params, 0, 1))
	case 'P':
		s.deleteChars(csiParam(params, 0, 1))
	case '@':
		s.insertChars(csiParam(params, 0, 1))
	case 'X':
		s.eraseChars(csiParam(params, 0, 1))
	case 'S':
		s.scrollUp(csiParam(params, 0, 1))
	case 'T':
		s.scrollDown(csiParam(params, 0, 1))
	case 'r':
		top := csiParam(params, 0, 1) - 1
		bottom := csiParam(params, 1, s.rows) - 1
		top = clampInt(top, 0, s.rows-1)
		bottom = clampInt(bottom, 0, s.rows-1)
		if top < bottom {
			s.top, s.bottom = top, bottom
		} else {
			s.top, s.bottom = 0, s.rows-1
		}
		s.cursorX, s.cursorY = 0, 0
		s.wrapPending = false
	case 'm':
		s.applySGR(params)
	case 'n':
		switch csiParam(params, 0, 0) {
		case 5:
			s.appendReply("\x1b[0n")
		case 6:
			s.appendReply(fmt.Sprintf("\x1b[%d;%dR", s.cursorY+1, s.cursorX+1))
		}
	case 'c':
		s.appendReply("\x1b[?1;2c")
	case 's':
		s.savedX, s.savedY = s.cursorX, s.cursorY
	case 'u':
		s.cursorX, s.cursorY = clampInt(s.savedX, 0, s.cols-1), clampInt(s.savedY, 0, s.rows-1)
		s.wrapPending = false
	case 'h', 'l':
		// ANSI modes (insert mode, newline mode) are not needed by the
		// renderer; ignore them instead of corrupting state.
	case 'g':
		// tab stops
	}
	_ = prefix
}

func (s *vtScreen) handlePrivateMode(params []int, final byte) {
	for _, p := range params {
		switch p {
		case 25:
			s.cursorVisible = final == 'h'
		case 7:
			s.autowrap = final == 'h'
		case 47, 1047, 1049:
			if final == 'h' {
				s.enterAltScreen()
			} else {
				s.leaveAltScreen()
			}
		}
	}
}

func (s *vtScreen) enterAltScreen() {
	if s.alt {
		return
	}
	s.mainSaved = &vtSavePoint{
		grid: s.grid, cursorX: s.cursorX, cursorY: s.cursorY,
		top: s.top, bottom: s.bottom, wrapPending: s.wrapPending, alt: false,
	}
	s.grid = newVTGrid(s.cols, s.rows)
	s.cursorX, s.cursorY = 0, 0
	s.top, s.bottom = 0, s.rows-1
	s.wrapPending = false
	s.alt = true
}

func (s *vtScreen) leaveAltScreen() {
	if !s.alt || s.mainSaved == nil {
		s.alt = false
		return
	}
	saved := s.mainSaved
	s.mainSaved = nil
	s.alt = false
	if saved.grid != nil && len(saved.grid) == s.rows && len(saved.grid[0]) == s.cols {
		s.grid = saved.grid
		s.cursorX, s.cursorY = saved.cursorX, saved.cursorY
		s.top, s.bottom = saved.top, saved.bottom
		s.wrapPending = saved.wrapPending
	} else {
		// The main buffer was resized while the alternate screen was active;
		// preserve the resized main screen rather than restoring a stale grid.
		s.grid = newVTGrid(s.cols, s.rows)
		s.cursorX, s.cursorY = 0, 0
		s.top, s.bottom = 0, s.rows-1
		s.wrapPending = false
	}
}

func (s *vtScreen) applySGR(params []int) {
	if len(params) == 0 {
		params = []int{0}
	}
	for i := 0; i < len(params); i++ {
		p := params[i]
		switch {
		case p == 0:
			s.style = TerminalStyle{}
		case p == 1:
			s.style.Bold = true
		case p == 2:
			s.style.Dim = true
		case p == 3:
			s.style.Italic = true
		case p == 4:
			s.style.Underline = true
		case p == 7:
			s.style.Reverse = true
		case p == 22:
			s.style.Bold, s.style.Dim = false, false
		case p == 23:
			s.style.Italic = false
		case p == 24:
			s.style.Underline = false
		case p == 27:
			s.style.Reverse = false
		case p >= 30 && p <= 37:
			s.style.FG = TerminalColor{Kind: TerminalColorIndex, Index: uint8(p - 30)}
		case p == 39:
			s.style.FG = TerminalColor{}
		case p >= 40 && p <= 47:
			s.style.BG = TerminalColor{Kind: TerminalColorIndex, Index: uint8(p - 40)}
		case p == 49:
			s.style.BG = TerminalColor{}
		case p >= 90 && p <= 97:
			s.style.FG = TerminalColor{Kind: TerminalColorIndex, Index: uint8(p - 90 + 8)}
		case p >= 100 && p <= 107:
			s.style.BG = TerminalColor{Kind: TerminalColorIndex, Index: uint8(p - 100 + 8)}
		case p == 38 || p == 48:
			target := &s.style.FG
			if p == 48 {
				target = &s.style.BG
			}
			if i+1 < len(params) {
				switch params[i+1] {
				case 5:
					if i+2 < len(params) {
						*target = TerminalColor{Kind: TerminalColorIndex, Index: clampByte(params[i+2])}
						i += 2
					}
				case 2:
					if i+4 < len(params) {
						*target = TerminalColor{Kind: TerminalColorRGB, R: clampByte(params[i+2]), G: clampByte(params[i+3]), B: clampByte(params[i+4])}
						i += 4
					}
				}
			}
		}
	}
}

func (s *vtScreen) lineFeed() {
	s.wrapPending = false
	if s.cursorY >= s.bottom {
		s.scrollUp(1)
		return
	}
	if s.cursorY < s.rows-1 {
		s.cursorY++
	}
}

func (s *vtScreen) reverseIndex() {
	s.wrapPending = false
	if s.cursorY <= s.top {
		s.scrollDown(1)
		return
	}
	if s.cursorY > 0 {
		s.cursorY--
	}
}

func (s *vtScreen) scrollUp(n int) {
	if n < 1 {
		n = 1
	}
	top, bottom := s.top, s.bottom
	if top < 0 || bottom >= s.rows || top >= bottom {
		return
	}
	if n > bottom-top+1 {
		n = bottom - top + 1
	}
	for range n {
		removed := s.grid[top]
		if !s.alt && top == 0 && s.scrollbackMax > 0 {
			s.scrollback = append(s.scrollback, append([]TerminalCell(nil), removed...))
			if len(s.scrollback) > s.scrollbackMax {
				dropSB := len(s.scrollback) - s.scrollbackMax
				copy(s.scrollback, s.scrollback[dropSB:])
				for i := s.scrollbackMax; i < len(s.scrollback); i++ {
					s.scrollback[i] = nil
				}
				s.scrollback = s.scrollback[:s.scrollbackMax]
			}
		}
		copy(s.grid[top:bottom], s.grid[top+1:bottom+1])
		s.grid[bottom] = newVTRow(s.cols)
	}
}

func (s *vtScreen) scrollDown(n int) {
	if n < 1 {
		n = 1
	}
	top, bottom := s.top, s.bottom
	if top < 0 || bottom >= s.rows || top >= bottom {
		return
	}
	if n > bottom-top+1 {
		n = bottom - top + 1
	}
	for range n {
		copy(s.grid[top+1:bottom+1], s.grid[top:bottom])
		s.grid[top] = newVTRow(s.cols)
	}
}

func (s *vtScreen) eraseDisplay(mode int) {
	switch mode {
	case 0:
		s.eraseLine(0)
		for y := s.cursorY + 1; y < s.rows; y++ {
			s.grid[y] = newVTRow(s.cols)
		}
	case 1:
		s.eraseLine(1)
		for y := 0; y < s.cursorY; y++ {
			s.grid[y] = newVTRow(s.cols)
		}
	case 2, 3:
		for y := 0; y < s.rows; y++ {
			s.grid[y] = newVTRow(s.cols)
		}
		if mode == 3 {
			s.scrollback = nil
		}
	}
}

func (s *vtScreen) eraseLine(mode int) {
	row := s.grid[s.cursorY]
	start, end := 0, s.cols
	switch mode {
	case 0:
		start = s.cursorX
	case 1:
		end = s.cursorX + 1
	case 2:
	default:
		return
	}
	for x := max(0, start); x < min(s.cols, end); x++ {
		row[x] = blankCell()
	}
}

func (s *vtScreen) insertLines(n int) {
	if len(s.grid) == 0 || s.cursorY < s.top || s.cursorY > s.bottom {
		return
	}
	if n < 1 {
		n = 1
	}
	if n > s.bottom-s.cursorY+1 {
		n = s.bottom - s.cursorY + 1
	}
	for y := s.bottom; y >= s.cursorY+n; y-- {
		s.grid[y] = s.grid[y-n]
	}
	for y := s.cursorY; y < s.cursorY+n; y++ {
		s.grid[y] = newVTRow(s.cols)
	}
}

func (s *vtScreen) deleteLines(n int) {
	if len(s.grid) == 0 || s.cursorY < s.top || s.cursorY > s.bottom {
		return
	}
	if n < 1 {
		n = 1
	}
	if n > s.bottom-s.cursorY+1 {
		n = s.bottom - s.cursorY + 1
	}
	for y := s.cursorY; y <= s.bottom-n; y++ {
		s.grid[y] = s.grid[y+n]
	}
	for y := s.bottom - n + 1; y <= s.bottom; y++ {
		s.grid[y] = newVTRow(s.cols)
	}
}

func (s *vtScreen) insertChars(n int) {
	if n < 1 {
		n = 1
	}
	row := s.grid[s.cursorY]
	if n > s.cols-s.cursorX {
		n = s.cols - s.cursorX
	}
	copy(row[s.cursorX+n:], row[s.cursorX:s.cols-n])
	for x := s.cursorX; x < s.cursorX+n; x++ {
		row[x] = blankCell()
	}
}

func (s *vtScreen) deleteChars(n int) {
	if n < 1 {
		n = 1
	}
	row := s.grid[s.cursorY]
	if n > s.cols-s.cursorX {
		n = s.cols - s.cursorX
	}
	copy(row[s.cursorX:], row[s.cursorX+n:])
	for x := s.cols - n; x < s.cols; x++ {
		row[x] = blankCell()
	}
}

func (s *vtScreen) eraseChars(n int) {
	if n < 1 {
		n = 1
	}
	for x := s.cursorX; x < min(s.cols, s.cursorX+n); x++ {
		s.grid[s.cursorY][x] = blankCell()
	}
}

func (s *vtScreen) putRune(r rune) {
	if r == 0 {
		return
	}
	width := terminalRuneWidth(r)
	if width == 0 {
		// Combining mark: append to the previous visible cell.
		if s.cursorX > 0 {
			cell := &s.grid[s.cursorY][s.cursorX-1]
			if cell.Wide == 2 && s.cursorX > 1 {
				cell = &s.grid[s.cursorY][s.cursorX-2]
			}
			mark := string(r)
			if len(cell.Text)+len(mark) <= maxCellTextBytes {
				cell.Text += mark
			}
		}
		return
	}
	if s.wrapPending && s.autowrap {
		s.cursorX = 0
		s.lineFeed()
	}
	if width == 2 && s.cursorX == s.cols-1 {
		if s.autowrap {
			s.cursorX = 0
			s.lineFeed()
		} else {
			s.cursorX = max(0, s.cols-2)
		}
	}
	cell := TerminalCell{Text: string(r), Style: s.style, Wide: uint8(width - 1)}
	if width == 2 && s.cursorX+1 < s.cols {
		cell.Wide = 1
		s.grid[s.cursorY][s.cursorX] = cell
		s.grid[s.cursorY][s.cursorX+1] = TerminalCell{Text: "", Wide: 2, Style: s.style}
		s.cursorX += 2
	} else {
		cell.Wide = 0
		s.grid[s.cursorY][s.cursorX] = cell
		s.cursorX++
	}
	if s.cursorX >= s.cols {
		s.cursorX = s.cols - 1
		s.wrapPending = true
	} else {
		s.wrapPending = false
	}
}

func terminalRuneWidth(r rune) int {
	if r == 0 || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Cf, r) {
		return 0
	}
	if r >= 0x1100 && (r <= 0x115f || r == 0x2329 || r == 0x232a ||
		(r >= 0x2e80 && r <= 0xa4cf && r != 0x303f) ||
		(r >= 0xac00 && r <= 0xd7a3) ||
		(r >= 0xf900 && r <= 0xfaff) ||
		(r >= 0xfe10 && r <= 0xfe19) ||
		(r >= 0xfe30 && r <= 0xfe6f) ||
		(r >= 0xff00 && r <= 0xff60) ||
		(r >= 0xffe0 && r <= 0xffe6) ||
		(r >= 0x1f300 && r <= 0x1faff) ||
		(r >= 0x20000 && r <= 0x3fffd)) {
		return 2
	}
	return 1
}

func (s *vtScreen) resize(cols, rows int) {
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	if cols == s.cols && rows == s.rows {
		return
	}
	oldCols, oldRows := s.cols, s.rows
	if cols != oldCols {
		for y := range s.grid {
			row := make([]TerminalCell, cols)
			for x := range row {
				if x < oldCols && x < len(s.grid[y]) {
					row[x] = s.grid[y][x]
				} else {
					row[x] = blankCell()
				}
			}
			s.grid[y] = row
		}
	}
	if rows < oldRows {
		drop := oldRows - rows
		if !s.alt && s.scrollbackMax > 0 {
			for y := 0; y < drop && y < len(s.grid); y++ {
				s.scrollback = append(s.scrollback, append([]TerminalCell(nil), s.grid[y]...))
			}
			if len(s.scrollback) > s.scrollbackMax {
				dropSB := len(s.scrollback) - s.scrollbackMax
				copy(s.scrollback, s.scrollback[dropSB:])
				for i := s.scrollbackMax; i < len(s.scrollback); i++ {
					s.scrollback[i] = nil
				}
				s.scrollback = s.scrollback[:s.scrollbackMax]
			}
		}
		if drop >= len(s.grid) {
			s.grid = nil
		} else {
			s.grid = append([][]TerminalCell(nil), s.grid[drop:]...)
		}
		s.cursorY = max(0, s.cursorY-drop)
	} else if rows > oldRows {
		for len(s.grid) < rows {
			s.grid = append(s.grid, newVTRow(cols))
		}
	}
	s.cols, s.rows = cols, rows
	s.top, s.bottom = 0, rows-1
	s.cursorX = clampInt(s.cursorX, 0, cols-1)
	s.cursorY = clampInt(s.cursorY, 0, rows-1)
	s.wrapPending = false
	if s.mainSaved != nil {
		s.mainSaved.top, s.mainSaved.bottom = 0, rows-1
	}
}

func (s *vtScreen) snapshot() TerminalScreen {
	viewport := make([][]TerminalCell, len(s.grid))
	for y, row := range s.grid {
		viewport[y] = slices.Clone(row)
	}
	scrollback := make([][]TerminalCell, len(s.scrollback))
	for y, row := range s.scrollback {
		scrollback[y] = slices.Clone(row)
	}
	return TerminalScreen{
		Cols: s.cols, Rows: s.rows,
		Viewport: viewport, Scrollback: scrollback,
		CursorX: s.cursorX, CursorY: s.cursorY,
		CursorVisible: s.cursorVisible,
		Alternate:     s.alt,
	}
}

func clampInt(value, lo, hi int) int {
	if value < lo {
		return lo
	}
	if value > hi {
		return hi
	}
	return value
}

// clampByte bounds an SGR color component before narrowing it to uint8.
func clampByte(value int) uint8 {
	if value < 0 {
		return 0
	}
	if value > 255 {
		return 255
	}
	return uint8(value)
}
