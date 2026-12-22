package terminalservice

import (
	"strings"
	"testing"
)

func screenText(screen *vtScreen) string {
	lines := make([]string, len(screen.grid))
	for y, row := range screen.grid {
		var b strings.Builder
		for _, cell := range row {
			if cell.Wide == 2 {
				continue
			}
			if cell.Text == "" {
				b.WriteByte(' ')
			} else {
				b.WriteString(cell.Text)
			}
		}
		lines[y] = strings.TrimRight(b.String(), " ")
	}
	return strings.Join(lines, "\n")
}

func TestVTScreenParsesTextCursorMovementAndColors(t *testing.T) {
	screen := newVTScreen(20, 4)
	screen.feed([]byte("hello\r\nworld"))
	if got := screen.grid[0][0].Text; got != "h" {
		t.Fatalf("first cell = %q, want h", got)
	}
	if got := screen.grid[1][0].Text; got != "w" {
		t.Fatalf("second row = %q, want w", got)
	}
	// Move cursor to row 1 col 3 (1-based), emit SGR red and text, then
	// erase to end of line.
	screen.feed([]byte("\x1b[2;3H\x1b[31mX\x1b[0m\x1b[K"))
	text := strings.TrimRight(screenText(screen), "\n")
	want := "hello\nwoX"
	if text != want {
		t.Fatalf("screen text = %q, want %q", text, want)
	}
	cell := screen.grid[1][2]
	if cell.Text != "X" || cell.Style.FG.Kind != TerminalColorIndex || cell.Style.FG.Index != 1 {
		t.Fatalf("styled cell = %+v", cell)
	}
}

func TestVTScreenClampsExtendedSGRColors(t *testing.T) {
	screen := newVTScreen(10, 2)
	screen.feed([]byte("\x1b[38;5;300mA\x1b[38;2;999;12;260mB"))
	indexed := screen.grid[0][0].Style.FG
	if indexed.Kind != TerminalColorIndex || indexed.Index != 255 {
		t.Fatalf("indexed color = %+v, want index 255", indexed)
	}
	rgb := screen.grid[0][1].Style.FG
	if rgb.Kind != TerminalColorRGB || rgb.R != 255 || rgb.G != 12 || rgb.B != 255 {
		t.Fatalf("rgb color = %+v, want 255,12,255", rgb)
	}
}

func TestVTScreenBoundsCombiningMarkCellText(t *testing.T) {
	screen := newVTScreen(4, 2)
	screen.feed([]byte("a"))
	for range 1000 {
		screen.feed([]byte("\u0301"))
	}
	text := screen.grid[0][0].Text
	if len(text) > maxCellTextBytes {
		t.Fatalf("combining cell text length = %d, want <= %d", len(text), maxCellTextBytes)
	}
	if !strings.HasPrefix(text, "a") {
		t.Fatalf("combining cell text = %q, want base rune preserved", text)
	}
}

func TestVTScreenParsesLargeAndOverflowingCSIParams(t *testing.T) {
	_, params, _ := parseCSIParams("300;400")
	if len(params) != 2 || params[0] != 300 || params[1] != 400 {
		t.Fatalf("parsed params = %v, want [300 400]", params)
	}
	_, huge, _ := parseCSIParams("999999999999999999999999")
	if len(huge) != 1 || huge[0] != maxCSIParam {
		t.Fatalf("overflow params = %v, want [%d]", huge, maxCSIParam)
	}
	if got := parseCSIParam("12x"); got != 0 {
		t.Fatalf("non-numeric param = %d, want 0", got)
	}
	screen := newVTScreen(320, 20)
	screen.feed([]byte("\x1b[1;300HX"))
	if got := screen.grid[0][299].Text; got != "X" {
		t.Fatalf("cursor column 300 placed %q, want X", got)
	}
}

func TestVTScreenCapsQueuedReplies(t *testing.T) {
	screen := newVTScreen(10, 2)
	for range 2000 {
		screen.feed([]byte("\x1b[6n"))
	}
	if len(screen.replies) > maxVTRepliesBytes {
		t.Fatalf("queued replies = %d bytes, want <= %d", len(screen.replies), maxVTRepliesBytes)
	}
}

func TestVTScreenScrollbackAndAlternateScreen(t *testing.T) {
	screen := newVTScreen(12, 2)
	screen.setScrollbackMax(2)
	screen.feed([]byte("one\r\ntwo\r\nthree\r\nfour"))
	if len(screen.scrollback) != 2 {
		t.Fatalf("scrollback len = %d, want 2", len(screen.scrollback))
	}
	if got := screenText(screen); !strings.Contains(got, "three") || !strings.Contains(got, "four") {
		t.Fatalf("visible screen = %q, want latest lines", got)
	}
	// Alternate screen switches buffers and restores the main grid.
	screen.feed([]byte("\x1b[?1049hALT"))
	if !screen.alt || !strings.Contains(screenText(screen), "ALT") {
		t.Fatalf("alt screen did not activate: alt=%v text=%q", screen.alt, screenText(screen))
	}
	screen.feed([]byte("\x1b[?1049l"))
	if screen.alt || strings.Contains(screenText(screen), "ALT") {
		t.Fatalf("alt screen did not restore: alt=%v text=%q", screen.alt, screenText(screen))
	}
}

func TestVTScreenUTF8CombiningWideAndReplies(t *testing.T) {
	screen := newVTScreen(10, 3)
	// Split a multi-byte Thai rune across feeds and include a combining mark.
	data := []byte("ก")
	screen.feed(data[:1])
	screen.feed(data[1:])
	screen.feed([]byte("e\u0301"))
	if got := screen.grid[0][0].Text; got != "กe\u0301" && !strings.HasPrefix(got, "ก") {
		t.Fatalf("UTF-8 cells = %q", got)
	}
	screen.feed([]byte("\x1b[6n"))
	reply := string(screen.takeReplies())
	if reply != "\x1b[1;3R" {
		t.Fatalf("cursor position reply = %q, want \\x1b[1;3R", reply)
	}
	// OSC 52 (clipboard write) must be ignored (no reply, no side effect).
	screen.feed([]byte("\x1b]52;c;Zm9v\x07OK"))
	if got := screenText(screen); !strings.Contains(got, "OK") {
		t.Fatalf("text after OSC = %q", got)
	}
}

func TestVTScreenResizePreservesBottomContent(t *testing.T) {
	screen := newVTScreen(10, 4)
	screen.feed([]byte("a\r\nb\r\nc\r\nd"))
	screen.resize(6, 2)
	if screen.cols != 6 || screen.rows != 2 || len(screen.grid) != 2 {
		t.Fatalf("resize geometry = %dx%d rows=%d", screen.cols, screen.rows, len(screen.grid))
	}
	text := screenText(screen)
	if !strings.Contains(text, "c") || !strings.Contains(text, "d") {
		t.Fatalf("resized screen = %q, want bottom content", text)
	}
	if len(screen.scrollback) == 0 {
		t.Fatal("shrinking rows should preserve dropped lines in scrollback")
	}
}

func TestVTScreenScrollRegionAndErase(t *testing.T) {
	screen := newVTScreen(10, 4)
	screen.feed([]byte("1\r\n2\r\n3\r\n4"))
	screen.feed([]byte("\x1b[2;3r\x1b[3;1H\nX"))
	// Newline at bottom of region scrolls rows 2..3 only; first and last rows stay.
	if screen.grid[0][0].Text != "1" || screen.grid[3][0].Text != "4" {
		t.Fatalf("scroll region escaped: %q", screenText(screen))
	}
	if screen.grid[2][0].Text != "X" {
		t.Fatalf("row 3 after region scroll = %q", screen.grid[2][0].Text)
	}
	screen.feed([]byte("\x1b[r\x1b[2J"))
	if strings.TrimSpace(screenText(screen)) != "" {
		t.Fatalf("erase display did not clear: %q", screenText(screen))
	}
}
