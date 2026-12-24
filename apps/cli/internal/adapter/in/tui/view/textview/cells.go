package textview

import (
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

var activeWidthMethod atomic.Uint32

// ActiveWidthMethod reports the cell-width accounting currently in use. It
// mirrors the Bubble Tea renderer: wcwidth until the terminal negotiates DEC
// mode 2027 (Unicode core), then grapheme-cluster width.
func ActiveWidthMethod() ansi.Method {
	if ansi.Method(activeWidthMethod.Load()) == ansi.GraphemeWidth {
		return ansi.GraphemeWidth
	}
	return ansi.WcWidth
}

// SetWidthMethod switches cell-width accounting and reports whether the method
// changed. Callers that cache rendered rows must invalidate those caches when
// this returns true.
func SetWidthMethod(method ansi.Method) bool {
	normalized := ansi.WcWidth
	if method == ansi.GraphemeWidth {
		normalized = ansi.GraphemeWidth
	}
	return activeWidthMethod.Swap(uint32(normalized)) != uint32(normalized)
}

// Width returns the visible terminal-cell width of text, ignoring ANSI control
// sequences, using whichever accounting the active renderer negotiated.
// Wcwidth is the default; grapheme width applies after DEC mode 2027 is
// enabled. Keeping both in sync prevents rows from exceeding terminal width
// and wrapping onto following lines.
func Width(text string) int { return widthWith(ActiveWidthMethod(), text) }

func widthWith(method ansi.Method, text string) int {
	if isPrintableASCII(text) {
		return len(text)
	}
	return method.StringWidth(text)
}

// Truncate clips text to at most width terminal cells without splitting a
// grapheme cluster or an ANSI escape sequence.
func Truncate(text string, width int) string {
	return truncateWith(ActiveWidthMethod(), text, width)
}

func truncateWith(method ansi.Method, text string, width int) string {
	out, _, _ := truncateWithStatus(method, text, width)
	return out
}

// truncateWithStatus clips text in one forward pass and reports the visible
// width of the result plus whether truncation occurred. Zero-width escape
// sequences after the cut are retained so styles and hyperlinks still close.
func truncateWithStatus(method ansi.Method, text string, width int) (out string, visible int, truncated bool) {
	if width <= 0 || text == "" {
		return "", 0, text != ""
	}
	if isPrintableASCII(text) {
		if len(text) <= width {
			return text, len(text), false
		}
		return text[:width], width, true
	}
	used := 0
	keepEnd := 0
	cutAt := -1
	scanTerminalTokens(method, text, func(token string, tokenWidth int, end int) bool {
		if tokenWidth == 0 {
			keepEnd = end
			return true
		}
		if used+tokenWidth > width {
			cutAt = end
			return false
		}
		used += tokenWidth
		keepEnd = end
		return true
	})
	if cutAt < 0 {
		return text, used, false
	}
	var trailing strings.Builder
	appendTrailingZeroWidth(&trailing, method, text, cutAt)
	if trailing.Len() == 0 {
		return text[:keepEnd], used, true
	}
	var b strings.Builder
	b.Grow(keepEnd + trailing.Len())
	b.WriteString(text[:keepEnd])
	b.WriteString(trailing.String())
	return b.String(), used, true
}

// TruncateEllipsis clips text to width terminal cells and appends an ellipsis when truncated.
func TruncateEllipsis(text string, width int) string {
	return truncateEllipsisWith(ActiveWidthMethod(), text, width)
}

func truncateEllipsisWith(method ansi.Method, text string, width int) string {
	if width <= 0 {
		return ""
	}
	if _, _, truncated := truncateWithStatus(method, text, width); !truncated {
		return text
	}
	const ellipsis = "…"
	ellipsisWidth := widthWith(method, ellipsis)
	if width <= ellipsisWidth {
		return truncateWith(method, ellipsis, width)
	}
	return truncateWith(method, text, width-ellipsisWidth) + ellipsis
}

// TruncateLeftEllipsis clips text from the left while preserving its most useful suffix.
func TruncateLeftEllipsis(text string, width int) string {
	method := ActiveWidthMethod()
	if width <= 0 {
		return ""
	}
	if widthWith(method, text) <= width {
		return text
	}
	const ellipsis = "…"
	ellipsisWidth := widthWith(method, ellipsis)
	if width <= ellipsisWidth {
		return truncateWith(method, ellipsis, width)
	}
	return ellipsis + suffixByWidth(method, text, width-ellipsisWidth)
}

// Cut returns the cells in the half-open interval [left, right), preserving
// ANSI escape sequences and never splitting a grapheme cluster. Wide clusters
// that cross either boundary are omitted rather than emitted partially.
func Cut(text string, left, right int) string {
	return cutWith(ActiveWidthMethod(), text, left, right)
}

func cutWith(method ansi.Method, text string, left, right int) string {
	if right <= left || right <= 0 || text == "" {
		return ""
	}
	if isPrintableASCII(text) {
		start := max(0, left)
		end := min(len(text), right)
		if start >= end {
			return ""
		}
		return text[start:end]
	}
	var out strings.Builder
	used := 0
	started := left <= 0
	scanTerminalTokens(method, text, func(token string, tokenWidth int, end int) bool {
		if tokenWidth == 0 {
			if started {
				out.WriteString(token)
			}
			return true
		}
		next := used + tokenWidth
		if next <= left {
			used = next
			return true
		}
		if used >= right {
			appendTrailingZeroWidth(&out, method, text, end)
			return false
		}
		started = true
		if used >= left && next <= right {
			out.WriteString(token)
		}
		used = next
		if used >= right {
			appendTrailingZeroWidth(&out, method, text, end)
			return false
		}
		return true
	})
	return out.String()
}

// PadRight pads text with spaces until it occupies width terminal cells.
func PadRight(text string, width int) string {
	return padRightWith(ActiveWidthMethod(), text, width)
}

func padRightWith(method ansi.Method, text string, width int) string {
	if width <= 0 {
		return ""
	}
	visible := widthWith(method, text)
	if visible >= width {
		return text
	}
	return text + strings.Repeat(" ", width-visible)
}

// PadLeft pads text on the left with spaces until it occupies width terminal cells.
func PadLeft(text string, width int) string {
	return padLeftWith(ActiveWidthMethod(), text, width)
}

func padLeftWith(method ansi.Method, text string, width int) string {
	if width <= 0 {
		return ""
	}
	visible := widthWith(method, text)
	if visible >= width {
		return text
	}
	return strings.Repeat(" ", width-visible) + text
}

// TruncateLines clips every line of text to at most width terminal cells while
// preserving line breaks.
func TruncateLines(text string, width int) string {
	method := ActiveWidthMethod()
	if width <= 0 {
		return ""
	}
	if text == "" {
		return ""
	}
	if !strings.ContainsRune(text, '\n') {
		return truncateWith(method, text, width)
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if isPrintableASCII(line) {
			if len(line) > width {
				lines[i] = line[:width]
			}
			continue
		}
		if clipped, _, truncated := truncateWithStatus(method, line, width); truncated {
			lines[i] = clipped
		}
	}
	return strings.Join(lines, "\n")
}

type terminalToken struct {
	text  string
	width int
}

// scanTerminalTokens decodes terminal text into grapheme clusters and control
// sequences without allocating a token slice. Returning false from visit stops
// the scan early.
func scanTerminalTokens(method ansi.Method, text string, visit func(token string, width int, end int) bool) {
	for index := 0; index < len(text); {
		token, width, next := nextTerminalToken(method, text, index)
		if !visit(token, width, next) {
			return
		}
		index = next
	}
}

func nextTerminalToken(method ansi.Method, text string, index int) (token string, width int, next int) {
	c := text[index]
	// Escape sequences and control bytes have no printable width. Parse them
	// as a unit so their bytes are never mistaken for text boundaries.
	if c == 0x1b || c < 0x20 || c == 0x7f {
		seq, seqWidth, n, _ := method.DecodeSequenceInString(text[index:], ansi.NormalState, nil)
		if n <= 0 {
			return text[index : index+1], 0, index + 1
		}
		return seq, seqWidth, index + n
	}
	// Printable ASCII is always one cell and a complete grapheme cluster
	// unless followed by a combining mark (which is non-ASCII).
	if c >= 0x20 && c < 0x7f && (index+1 >= len(text) || text[index+1] < 0x80) {
		return text[index : index+1], 1, index + 1
	}
	// Group printable text by grapheme cluster, then measure the cluster
	// with the active method. This keeps Thai/spacing-mark clusters and
	// emoji ZWJ sequences intact while matching the Bubble Tea renderer's
	// cell math.
	cluster, clusterWidth := ansi.FirstGraphemeCluster(text[index:], method)
	if cluster == "" {
		r, size := utf8.DecodeRuneInString(text[index:])
		if size <= 0 {
			return "", 0, len(text)
		}
		cluster = text[index : index+size]
		_ = r
		return cluster, widthWith(method, cluster), index + size
	}
	return cluster, clusterWidth, index + len(cluster)
}

// appendTrailingZeroWidth preserves ANSI/control sequences that follow the
// visible cut point without decoding the remaining printable text.
func appendTrailingZeroWidth(out *strings.Builder, method ansi.Method, text string, from int) {
	for index := from; index < len(text); {
		c := text[index]
		if c >= 0x20 && c != 0x7f {
			index++
			continue
		}
		seq, width, n, _ := method.DecodeSequenceInString(text[index:], ansi.NormalState, nil)
		if n <= 0 {
			index++
			continue
		}
		if width == 0 {
			out.WriteString(seq)
		}
		index += n
	}
}

func tokenizeTerminal(method ansi.Method, text string) []terminalToken {
	if text == "" {
		return nil
	}
	tokens := make([]terminalToken, 0, len(text)/2)
	scanTerminalTokens(method, text, func(token string, width int, end int) bool {
		tokens = append(tokens, terminalToken{text: token, width: width})
		return true
	})
	return tokens
}

func suffixByWidth(method ansi.Method, text string, width int) string {
	if width <= 0 {
		return ""
	}
	tokens := tokenizeTerminal(method, text)
	remaining := width
	start := len(tokens)
	for index := len(tokens) - 1; index >= 0; index-- {
		token := tokens[index]
		if token.width == 0 {
			start = index
			continue
		}
		if token.width > remaining {
			break
		}
		remaining -= token.width
		start = index
	}
	if start >= len(tokens) {
		return ""
	}
	var out strings.Builder
	for _, token := range tokens[start:] {
		out.WriteString(token.text)
	}
	return out.String()
}

// FitLines clips every line to width terminal cells and right-pads each line
// with spaces to occupy exactly width cells. Use it to normalize rendered
// panes whose own layout/padding was computed with grapheme-width helpers.
func FitLines(text string, width int) string {
	method := ActiveWidthMethod()
	if width <= 0 {
		return ""
	}
	if text == "" {
		return strings.Repeat(" ", width)
	}
	if isPrintableASCII(text) && !strings.ContainsRune(text, '\n') {
		if len(text) > width {
			return text[:width]
		}
		if len(text) < width {
			return text + strings.Repeat(" ", width-len(text))
		}
		return text
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if isPrintableASCII(line) {
			if len(line) > width {
				lines[i] = line[:width]
			} else if len(line) < width {
				lines[i] = line + strings.Repeat(" ", width-len(line))
			}
			continue
		}
		clipped, visible, truncated := truncateWithStatus(method, line, width)
		if truncated {
			line = clipped
		}
		if visible < width {
			line += strings.Repeat(" ", width-visible)
		}
		lines[i] = line
	}
	return strings.Join(lines, "\n")
}

// FitLineGrid formats exactly height rows of width terminal cells from lines.
// Rows are clipped/padded with the same width accounting as FitLines, missing
// rows are filled with blank rows, and the result is built in one pass to
// avoid the per-line render/wrap allocations of a generic layout pass.
func FitLineGrid(lines []string, width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	method := ActiveWidthMethod()
	spaces := strings.Repeat(" ", width)
	var out strings.Builder
	out.Grow(height * (width + 1))
	for row := 0; row < height; row++ {
		if row > 0 {
			out.WriteByte('\n')
		}
		var line string
		if row < len(lines) {
			line = lines[row]
		}
		if isPrintableASCII(line) {
			if len(line) > width {
				out.WriteString(line[:width])
			} else {
				out.WriteString(line)
				out.WriteString(spaces[len(line):])
			}
			continue
		}
		clipped, visible, truncated := truncateWithStatus(method, line, width)
		if truncated {
			line = clipped
		}
		out.WriteString(line)
		if visible < width {
			out.WriteString(spaces[visible:])
		}
	}
	return out.String()
}

func isPrintableASCII(text string) bool {
	for index := 0; index < len(text); index++ {
		value := text[index]
		if value < 0x20 || value >= 0x7f {
			return false
		}
	}
	return true
}
