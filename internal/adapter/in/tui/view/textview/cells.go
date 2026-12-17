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
func Width(text string) int { return ActiveWidthMethod().StringWidth(text) }

func widthWith(method ansi.Method, text string) int { return method.StringWidth(text) }

// Truncate clips text to at most width terminal cells without splitting a
// grapheme cluster or an ANSI escape sequence.
func Truncate(text string, width int) string {
	return truncateWith(ActiveWidthMethod(), text, width)
}

func truncateWith(method ansi.Method, text string, width int) string {
	if width <= 0 || text == "" {
		return ""
	}
	if widthWith(method, text) <= width {
		return text
	}
	var out strings.Builder
	used := 0
	cut := false
	for _, token := range tokenizeTerminal(method, text) {
		if token.width == 0 {
			// Preserve trailing ANSI escapes so styles and hyperlinks close
			// even when the visible text was clipped.
			out.WriteString(token.text)
			continue
		}
		if !cut && used+token.width <= width {
			out.WriteString(token.text)
			used += token.width
			continue
		}
		cut = true
	}
	return out.String()
}

// TruncateEllipsis clips text to width terminal cells and appends an ellipsis when truncated.
func TruncateEllipsis(text string, width int) string {
	return truncateEllipsisWith(ActiveWidthMethod(), text, width)
}

func truncateEllipsisWith(method ansi.Method, text string, width int) string {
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
	var out strings.Builder
	used := 0
	started := left <= 0
	for _, token := range tokenizeTerminal(method, text) {
		if token.width == 0 {
			if started {
				out.WriteString(token.text)
			}
			continue
		}
		next := used + token.width
		if next <= left {
			used = next
			continue
		}
		if used >= right {
			used = next
			continue
		}
		started = true
		if used >= left && next <= right {
			out.WriteString(token.text)
		}
		used = next
	}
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
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if widthWith(method, line) > width {
			lines[i] = truncateWith(method, line, width)
		}
	}
	return strings.Join(lines, "\n")
}

type terminalToken struct {
	text  string
	width int
}

func tokenizeTerminal(method ansi.Method, text string) []terminalToken {
	if text == "" {
		return nil
	}
	tokens := make([]terminalToken, 0, len(text)/2)
	for index := 0; index < len(text); {
		// Escape sequences and control bytes have no printable width. Parse
		// them as a unit so their bytes are never mistaken for text boundaries.
		if c := text[index]; c == 0x1b || c < 0x20 || c == 0x7f {
			seq, width, n, _ := method.DecodeSequenceInString(text[index:], ansi.NormalState, nil)
			if n <= 0 {
				tokens = append(tokens, terminalToken{text: text[index : index+1], width: 0})
				index++
				continue
			}
			tokens = append(tokens, terminalToken{text: seq, width: width})
			index += n
			continue
		}
		// Group printable text by grapheme cluster, then measure the cluster
		// with the active method. This keeps Thai/spacing-mark clusters and
		// emoji ZWJ sequences intact while matching the Bubble Tea renderer's
		// cell math.
		cluster, width := ansi.FirstGraphemeCluster(text[index:], method)
		if cluster == "" {
			r, size := utf8.DecodeRuneInString(text[index:])
			if size <= 0 {
				break
			}
			cluster = string(r)
			index += size
			tokens = append(tokens, terminalToken{text: cluster, width: widthWith(method, cluster)})
			continue
		}
		tokens = append(tokens, terminalToken{text: cluster, width: width})
		index += len(cluster)
	}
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
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if widthWith(method, line) > width {
			line = truncateWith(method, line, width)
		}
		lines[i] = padRightWith(method, line, width)
	}
	return strings.Join(lines, "\n")
}
