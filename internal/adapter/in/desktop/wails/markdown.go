//go:build desktop_wails

package wailsdesktop

import (
	"bytes"
	"html"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	gmhtml "github.com/yuin/goldmark/renderer/html"

	"github.com/phongsathornpt/protonman/internal/app"
)

const (
	maxMarkdownRenderBytes  = 16 << 10
	maxSyntaxHighlightBytes = 8 << 10
	maxSyntaxTokens         = 600
	maxDiffDisplayLines     = 200
	maxTerminalDisplayLines = 200
)

// Single goroutine-safe goldmark instance with unsafe HTML disabled (fail-closed XSS).
var markdownEngine = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(
		gmhtml.WithHardWraps(),
	),
)

// renderAssistantHTML converts untrusted assistant markdown into safe HTML using
// a pooled bytes.Buffer and strict memory caps (no retained Go HTML/AST cache).
func renderAssistantHTML(source string) string {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return ""
	}
	if len(source) > maxMarkdownRenderBytes {
		return `<pre class="md-plain">` + html.EscapeString(source) + `</pre>`
	}
	buf := acquireBuffer()
	defer releaseBuffer(buf)

	parts := splitFencedBlocks(source)
	for _, part := range parts {
		if part.isCode {
			buf.WriteString(`<div class="code-card"><div class="code-float">`)
			if part.lang != "" {
				buf.WriteString(`<span class="code-lang">`)
				buf.WriteString(html.EscapeString(part.lang))
				buf.WriteString(`</span>`)
			}
			buf.WriteString(`<button class="code-copy" type="button" aria-label="Copy code">Copy</button></div><pre class="code-pre"><code>`)
			writeHighlightedCode(buf, part.text)
			buf.WriteString(`</code></pre></div>`)
			continue
		}
		if strings.TrimSpace(part.text) == "" {
			continue
		}
		convertMarkdownInto(buf, part.text)
	}
	return buf.String()
}

func convertMarkdownInto(dst *bytes.Buffer, text string) {
	mdBuf := acquireBuffer()
	defer releaseBuffer(mdBuf)
	if err := markdownEngine.Convert([]byte(text), mdBuf); err != nil {
		dst.WriteString(`<pre class="md-plain">`)
		dst.WriteString(html.EscapeString(text))
		dst.WriteString(`</pre>`)
		return
	}
	rendered := mdBuf.String()
	if strings.Contains(rendered, "<table>") {
		rendered = strings.ReplaceAll(rendered, "<table>", `<div class="table-wrap"><table>`)
		rendered = strings.ReplaceAll(rendered, "</table>", `</table></div>`)
	}
	if strings.Contains(rendered, `<a href="http`) {
		rendered = strings.ReplaceAll(rendered, `<a href="https://`, `<a target="_blank" rel="noopener noreferrer" href="https://`)
		rendered = strings.ReplaceAll(rendered, `<a href="http://`, `<a target="_blank" rel="noopener noreferrer" href="http://`)
	}
	dst.WriteString(rendered)
}

type mdBlock struct {
	isCode bool
	lang   string
	text   string
}

func splitFencedBlocks(source string) []mdBlock {
	if !strings.Contains(source, "```") && !strings.Contains(source, "~~~") {
		return []mdBlock{{text: source}}
	}
	lines := strings.Split(source, "\n")
	var out []mdBlock
	var cur []string
	inCode := false
	fence := byte(0)
	lang := ""

	flush := func(code bool) {
		if len(cur) == 0 && !code {
			return
		}
		out = append(out, mdBlock{
			isCode: code,
			lang:   lang,
			text:   strings.Join(cur, "\n"),
		})
		cur = nil
	}

	for _, line := range lines {
		tr := strings.TrimSpace(line)
		if !inCode {
			if strings.HasPrefix(tr, "```") || strings.HasPrefix(tr, "~~~") {
				flush(false)
				inCode = true
				fence = tr[0]
				lang = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(tr, "```"), "~~~"))
				continue
			}
			cur = append(cur, line)
		} else {
			if len(tr) >= 3 && tr[0] == fence && strings.Trim(tr, string(fence)) == "" {
				flush(true)
				inCode = false
				fence = 0
				lang = ""
				continue
			}
			cur = append(cur, line)
		}
	}
	flush(inCode)
	return out
}

// writeHighlightedCode emits compact <span class="t-*"> tokens only up to
// maxSyntaxHighlightBytes / maxSyntaxTokens; larger blocks fall back to a
// single escaped text node to keep WebKit DOM memory bounded.
func writeHighlightedCode(buf *bytes.Buffer, code string) {
	if len(code) > maxSyntaxHighlightBytes {
		buf.WriteString(html.EscapeString(code))
		return
	}
	tokens := 0
	i := 0
	n := len(code)
	for i < n {
		if tokens >= maxSyntaxTokens {
			buf.WriteString(html.EscapeString(code[i:]))
			return
		}
		c := code[i]
		// Line comment
		if c == '/' && i+1 < n && code[i+1] == '/' {
			end := strings.IndexByte(code[i:], '\n')
			if end < 0 {
				end = n - i
			}
			writeToken(buf, "t-c", code[i:i+end])
			i += end
			tokens++
			continue
		}
		if c == '#' && (i == 0 || code[i-1] == '\n') {
			end := strings.IndexByte(code[i:], '\n')
			if end < 0 {
				end = n - i
			}
			writeToken(buf, "t-c", code[i:i+end])
			i += end
			tokens++
			continue
		}
		// Strings
		if c == '"' || c == '\'' || c == '`' {
			j := i + 1
			for j < n {
				if code[j] == '\\' && c != '`' && j+1 < n {
					j += 2
					continue
				}
				if code[j] == c {
					j++
					break
				}
				j++
			}
			writeToken(buf, "t-s", code[i:j])
			i = j
			tokens++
			continue
		}
		// Numbers
		if c >= '0' && c <= '9' {
			j := i + 1
			for j < n && ((code[j] >= '0' && code[j] <= '9') || code[j] == '.' || code[j] == 'x' || (code[j] >= 'a' && code[j] <= 'f') || (code[j] >= 'A' && code[j] <= 'F')) {
				j++
			}
			writeToken(buf, "t-n", code[i:j])
			i = j
			tokens++
			continue
		}
		// Identifiers / keywords
		r, size := utf8.DecodeRuneInString(code[i:])
		if unicode.IsLetter(r) || r == '_' {
			j := i + size
			for j < n {
				nr, ns := utf8.DecodeRuneInString(code[j:])
				if !unicode.IsLetter(nr) && !unicode.IsDigit(nr) && nr != '_' {
					break
				}
				j += ns
			}
			word := code[i:j]
			if isCodeKeyword(word) {
				writeToken(buf, "t-k", word)
				tokens++
			} else {
				buf.WriteString(html.EscapeString(word))
			}
			i = j
			continue
		}
		buf.WriteString(html.EscapeString(code[i : i+size]))
		i += size
	}
}

func writeToken(buf *bytes.Buffer, cls, text string) {
	buf.WriteString(`<span class="`)
	buf.WriteString(cls)
	buf.WriteString(`">`)
	buf.WriteString(html.EscapeString(text))
	buf.WriteString(`</span>`)
}

func isCodeKeyword(word string) bool {
	switch word {
	case "func", "return", "if", "else", "for", "range", "switch", "case", "default",
		"break", "continue", "defer", "go", "select", "chan", "type", "struct",
		"interface", "map", "package", "import", "var", "const", "true", "false", "nil",
		"def", "class", "async", "await", "let", "function", "export", "from", "try", "catch",
		"fn", "pub", "mut", "impl", "match", "where", "enum", "use":
		return true
	default:
		return false
	}
}

func isUnifiedDiff(text string) bool {
	return strings.HasPrefix(text, "@@ ") || strings.Contains(text, "\n@@ ") || strings.HasPrefix(text, "diff --git ") || strings.HasPrefix(text, "--- ")
}

func renderDiffHTML(source string) string {
	buf := acquireBuffer()
	defer releaseBuffer(buf)
	buf.WriteString(`<pre class="diff-view">`)
	rest := source
	rendered := 0
	omitted := 0
	for {
		line, next, ok := strings.Cut(rest, "\n")
		if !ok && line == "" {
			break
		}
		cls := "diff-ctx"
		switch {
		case strings.HasPrefix(line, "diff --git "), strings.HasPrefix(line, "index "), strings.HasPrefix(line, "--- "), strings.HasPrefix(line, "+++ "):
			cls = "diff-hdr"
		case strings.HasPrefix(line, "@@"):
			cls = "diff-hunk"
		case strings.HasPrefix(line, "+"):
			cls = "diff-add"
		case strings.HasPrefix(line, "-"):
			cls = "diff-del"
		}
		buf.WriteString(`<span class="`)
		buf.WriteString(cls)
		buf.WriteString(`">`)
		buf.WriteString(html.EscapeString(line))
		buf.WriteString("\n</span>")
		rendered++
		if !ok {
			break
		}
		if rendered >= maxDiffDisplayLines {
			if next != "" {
				omitted = 1 + strings.Count(next, "\n")
			}
			break
		}
		rest = next
	}
	if omitted > 0 {
		buf.WriteString(`<span class="diff-hdr">... `)
		buf.WriteString(itoa(omitted))
		buf.WriteString(` more lines omitted</span>`)
	}
	buf.WriteString(`</pre>`)
	return buf.String()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		digits[i] = '-'
	}
	return string(digits[i:])
}

// terminalScreenToText extracts a bounded plain-text tail from app.TerminalScreen
// so the terminal pane requires zero JS library (memory-first P0).
func terminalScreenToText(screen app.TerminalScreen, maxLines int) string {
	if maxLines <= 0 {
		maxLines = maxTerminalDisplayLines
	}
	total := len(screen.Scrollback) + len(screen.Viewport)
	if total == 0 {
		return ""
	}
	start := max(0, total-maxLines)
	buf := acquireBuffer()
	defer releaseBuffer(buf)
	for idx := start; idx < total; idx++ {
		var row []app.TerminalCell
		if idx < len(screen.Scrollback) {
			row = screen.Scrollback[idx]
		} else {
			row = screen.Viewport[idx-len(screen.Scrollback)]
		}
		lineStart := buf.Len()
		for _, cell := range row {
			if cell.Wide == 2 {
				continue
			}
			if cell.Text == "" {
				buf.WriteByte(' ')
			} else {
				buf.WriteString(cell.Text)
			}
		}
		// Trim trailing spaces to keep DOM text compact.
		b := buf.Bytes()
		end := len(b)
		for end > lineStart && b[end-1] == ' ' {
			end--
		}
		buf.Truncate(end)
		if idx+1 < total {
			buf.WriteByte('\n')
		}
	}
	return buf.String()
}

// terminalScreenToHTML renders a bounded tail of app.TerminalScreen into safe
// escaped HTML with run-length coalesced SGR color spans (0 KB JS).
func terminalScreenToHTML(screen app.TerminalScreen, maxLines int) string {
	if maxLines <= 0 {
		maxLines = maxTerminalDisplayLines
	}
	total := len(screen.Scrollback) + len(screen.Viewport)
	if total == 0 {
		return ""
	}
	start := max(0, total-maxLines)
	buf := acquireBuffer()
	defer releaseBuffer(buf)

	for idx := start; idx < total; idx++ {
		var row []app.TerminalCell
		if idx < len(screen.Scrollback) {
			row = screen.Scrollback[idx]
		} else {
			row = screen.Viewport[idx-len(screen.Scrollback)]
		}
		// Find last non-empty visible cell so trailing blanks are trimmed cleanly.
		last := len(row) - 1
		for last >= 0 {
			c := row[last]
			if c.Wide == 2 || (c.Text != "" && c.Text != " ") || c.Style.BG.Kind != app.TerminalColorDefault {
				break
			}
			last--
		}
		var openClass, openInline string
		hasSpan := false
		for ci := 0; ci <= last; ci++ {
			cell := row[ci]
			if cell.Wide == 2 {
				continue
			}
			cls, inline := terminalStyleAttrs(cell.Style)
			if cls != openClass || inline != openInline {
				if hasSpan {
					buf.WriteString("</span>")
					hasSpan = false
				}
				if cls != "" || inline != "" {
					buf.WriteString("<span")
					if cls != "" {
						buf.WriteString(` class="`)
						buf.WriteString(cls)
						buf.WriteByte('"')
					}
					if inline != "" {
						buf.WriteString(` style="`)
						buf.WriteString(inline)
						buf.WriteByte('"')
					}
					buf.WriteByte('>')
					hasSpan = true
				}
				openClass, openInline = cls, inline
			}
			if cell.Text == "" {
				buf.WriteByte(' ')
			} else {
				buf.WriteString(html.EscapeString(cell.Text))
			}
		}
		if hasSpan {
			buf.WriteString("</span>")
		}
		if idx+1 < total {
			buf.WriteByte('\n')
		}
	}
	return buf.String()
}

func terminalStyleAttrs(st app.TerminalStyle) (string, string) {
	var classes []string
	var inline []string
	fg := st.FG
	bg := st.BG
	if st.Reverse {
		if fg.Kind == app.TerminalColorDefault && bg.Kind == app.TerminalColorDefault {
			classes = append(classes, "t-rev")
		} else {
			fg, bg = bg, fg
		}
	}
	switch fg.Kind {
	case app.TerminalColorIndex:
		if fg.Index < 16 {
			classes = append(classes, "tf-"+itoa(int(fg.Index)))
		}
	case app.TerminalColorRGB:
		inline = append(inline, "color:rgb("+itoa(int(fg.R))+","+itoa(int(fg.G))+","+itoa(int(fg.B))+")")
	}
	switch bg.Kind {
	case app.TerminalColorIndex:
		if bg.Index < 16 {
			classes = append(classes, "tb-"+itoa(int(bg.Index)))
		}
	case app.TerminalColorRGB:
		inline = append(inline, "background:rgb("+itoa(int(bg.R))+","+itoa(int(bg.G))+","+itoa(int(bg.B))+")")
	}
	if st.Bold {
		classes = append(classes, "t-bold")
	}
	if st.Dim {
		classes = append(classes, "t-dim")
	}
	if st.Italic {
		classes = append(classes, "t-it")
	}
	if st.Underline {
		classes = append(classes, "t-ul")
	}
	return strings.Join(classes, " "), strings.Join(inline, ";")
}
