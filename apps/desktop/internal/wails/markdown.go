//go:build desktop_wails

package wailsdesktop

import (
	"bytes"
	"html"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer"
	gmhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
)

const (
	maxMarkdownRenderBytes  = 64 << 10
	maxRawFallbackBytes     = 64 << 10
	maxSyntaxHighlightBytes = 8 << 10
	maxSyntaxTokens         = 600
	maxDiffDisplayLines     = 200
	maxToolOutputLines      = 250
	maxToolOutputBytes      = 16 << 10
	maxThinkingDisplayLines = 400
	maxThinkingDisplayBytes = 32 << 10
	maxTerminalDisplayLines = 200
)

// Single goroutine-safe goldmark instance with unsafe HTML disabled (fail-closed XSS)
// and AST-level code-card rendering so fenced blocks inside lists/blockquotes and
// 4-backtick nested markdown fences preserve CommonMark structure.
var markdownEngine = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(
		gmhtml.WithHardWraps(),
		renderer.WithNodeRenderers(util.Prioritized(&codeCardRenderer{}, 100)),
	),
)

type codeCardRenderer struct{}

func (r *codeCardRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindFencedCodeBlock, r.renderFencedCodeBlock)
	reg.Register(ast.KindCodeBlock, r.renderCodeBlock)
}

func (r *codeCardRenderer) renderFencedCodeBlock(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.FencedCodeBlock)
	lang := strings.TrimSpace(string(n.Language(source)))
	writeCodeCardNode(w, n, source, lang)
	return ast.WalkSkipChildren, nil
}

func (r *codeCardRenderer) renderCodeBlock(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.CodeBlock)
	writeCodeCardNode(w, n, source, "")
	return ast.WalkSkipChildren, nil
}

func writeCodeCardNode(w util.BufWriter, n ast.Node, source []byte, lang string) {
	codeBuf := acquireBuffer()
	defer releaseBuffer(codeBuf)
	lines := n.Lines()
	for i := range lines.Len() {
		seg := lines.At(i)
		codeBuf.Write(seg.Value(source))
	}
	code := strings.TrimSuffix(codeBuf.String(), "\n")

	buf := acquireBuffer()
	defer releaseBuffer(buf)
	buf.WriteString(`<div class="code-card"><div class="code-float">`)
	if lang != "" {
		buf.WriteString(`<span class="code-lang">`)
		buf.WriteString(html.EscapeString(lang))
		buf.WriteString(`</span>`)
	}
	buf.WriteString(`<button class="code-copy" type="button" aria-label="Copy code">Copy</button></div><pre class="code-pre" tabindex="0" role="region" aria-label="`)
	if lang != "" {
		buf.WriteString(html.EscapeString(lang))
		buf.WriteString(` code block`)
	} else {
		buf.WriteString(`Code block`)
	}
	buf.WriteString(`"><code>`)
	writeHighlightedCode(buf, code, lang)
	buf.WriteString(`</code></pre></div>`)
	_, _ = w.Write(buf.Bytes())
}

// renderAssistantHTML converts untrusted assistant markdown into safe HTML using
// a pooled bytes.Buffer and strict memory caps (no retained Go HTML/AST cache).
func renderAssistantHTML(source string) string {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return ""
	}
	if len(source) > maxMarkdownRenderBytes {
		shown := source
		omitted := 0
		if len(shown) > maxRawFallbackBytes {
			shown = truncateUTF8Bytes(source, maxRawFallbackBytes)
			omitted = len(source) - len(shown)
		}
		note := `<div class="md-trunc-note" role="note">Formatted preview disabled for large message (&gt;64 KB). Showing raw text.`
		if omitted > 0 {
			note += ` (` + itoa(omitted) + ` bytes omitted)`
		}
		note += `</div>`
		return note + `<pre class="md-plain" tabindex="0" role="region" aria-label="Raw message">` + html.EscapeString(shown) + `</pre>`
	}
	buf := acquireBuffer()
	defer releaseBuffer(buf)
	convertMarkdownInto(buf, source)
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
		rendered = strings.ReplaceAll(rendered, "<table>", `<div class="table-wrap" tabindex="0" role="region" aria-label="Table"><table>`)
		rendered = strings.ReplaceAll(rendered, "</table>", `</table></div>`)
	}
	if strings.Contains(rendered, `<a href="http`) {
		rendered = strings.ReplaceAll(rendered, `<a href="https://`, `<a target="_blank" rel="noopener noreferrer" href="https://`)
		rendered = strings.ReplaceAll(rendered, `<a href="http://`, `<a target="_blank" rel="noopener noreferrer" href="http://`)
	}
	dst.WriteString(rendered)
}

func isLineIndentStart(code string, idx int) bool {
	for j := idx - 1; j >= 0; j-- {
		if code[j] == '\n' {
			return true
		}
		if code[j] != ' ' && code[j] != '\t' {
			return false
		}
	}
	return true
}

func langUsesHashComments(lang string) bool {
	switch lang {
	case "py", "python", "sh", "bash", "zsh", "shell", "console", "yaml", "yml",
		"toml", "rb", "ruby", "pl", "perl", "r", "make", "makefile", "dockerfile",
		"docker", "tf", "hcl", "terraform", "ini", "conf", "nix", "elixir", "ex",
		"exs", "graphql", "gql", "cmake", "ps1", "powershell", "awk", "env", "dotenv":
		return true
	default:
		return false
	}
}

func langUsesSlashComments(lang string) bool {
	switch lang {
	case "py", "python", "yaml", "yml", "toml", "sh", "bash", "zsh", "shell",
		"sql", "md", "markdown", "text", "txt", "plain", "env", "dotenv", "ini",
		"make", "makefile", "dockerfile", "docker", "rb", "ruby", "r":
		return false
	default:
		return true
	}
}

func langSkipsHighlighting(lang string) bool {
	switch lang {
	case "text", "txt", "plain", "md", "markdown", "diff", "patch", "log", "csv", "tsv":
		return true
	default:
		return false
	}
}

// writeHighlightedCode emits compact <span class="t-*"> tokens only up to
// maxSyntaxHighlightBytes / maxSyntaxTokens; larger blocks fall back to a
// single escaped text node to keep WebKit DOM memory bounded.
func writeHighlightedCode(buf *bytes.Buffer, code, lang string) {
	normLang := strings.ToLower(strings.TrimSpace(lang))
	if len(code) > maxSyntaxHighlightBytes || langSkipsHighlighting(normLang) {
		buf.WriteString(html.EscapeString(code))
		return
	}
	hashComments := langUsesHashComments(normLang)
	slashComments := langUsesSlashComments(normLang)
	dashComments := normLang == "sql"
	tokens := 0
	i := 0
	n := len(code)
	for i < n {
		if tokens >= maxSyntaxTokens {
			buf.WriteString(html.EscapeString(code[i:]))
			return
		}
		c := code[i]
		// Line comments (language-aware; supports indented # comments).
		if slashComments && c == '/' && i+1 < n && code[i+1] == '/' {
			end := strings.IndexByte(code[i:], '\n')
			if end < 0 {
				end = n - i
			}
			writeToken(buf, "t-c", code[i:i+end])
			i += end
			tokens++
			continue
		}
		if hashComments && c == '#' && isLineIndentStart(code, i) {
			end := strings.IndexByte(code[i:], '\n')
			if end < 0 {
				end = n - i
			}
			writeToken(buf, "t-c", code[i:i+end])
			i += end
			tokens++
			continue
		}
		if dashComments && c == '-' && i+1 < n && code[i+1] == '-' {
			end := strings.IndexByte(code[i:], '\n')
			if end < 0 {
				end = n - i
			}
			writeToken(buf, "t-c", code[i:i+end])
			i += end
			tokens++
			continue
		}
		// Strings (require same-line closing quote for ' and " so apostrophes / lifetimes never bleed).
		if c == '"' || c == '\'' || c == '`' {
			j := i + 1
			closed := false
			for j < n {
				ch := code[j]
				if ch == '\n' && c != '`' {
					break
				}
				if ch == '\\' && c != '`' && j+1 < n {
					j += 2
					continue
				}
				if ch == c {
					j++
					closed = true
					break
				}
				j++
			}
			if closed {
				writeToken(buf, "t-s", code[i:j])
				i = j
				tokens++
				continue
			}
			buf.WriteByte(c)
			i++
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
	buf.WriteString(`<pre class="diff-view" tabindex="0" role="region" aria-label="Diff">`)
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

func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func truncateDisplayText(s string, maxLines, maxBytes int) string {
	if s == "" {
		return ""
	}
	origLen := len(s)
	truncatedLines := 0
	out := s
	if maxLines > 0 {
		seen := 0
		idx := 0
		for idx < len(out) {
			nl := strings.IndexByte(out[idx:], '\n')
			if nl < 0 {
				break
			}
			seen++
			idx += nl + 1
			if seen >= maxLines {
				if rem := strings.TrimSuffix(out[idx:], "\n"); rem != "" {
					truncatedLines = 1 + strings.Count(rem, "\n")
					out = out[:idx]
				}
				break
			}
		}
	}
	byteCut := false
	if maxBytes > 0 && len(out) > maxBytes {
		out = truncateUTF8Bytes(out, maxBytes)
		byteCut = true
	}
	if len(out) == origLen {
		return s
	}
	if truncatedLines > 0 && !byteCut {
		return strings.TrimRight(out, "\n") + "\n... (" + itoa(truncatedLines) + " more lines omitted)"
	}
	return out + "\n... (" + itoa(origLen-len(out)) + " bytes omitted)"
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

// terminalScreenToText extracts a bounded plain-text tail from terminalservice.TerminalScreen
// so the terminal pane requires zero JS library (memory-first P0).
func terminalScreenToText(screen terminalservice.TerminalScreen, maxLines int) string {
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
		var row []terminalservice.TerminalCell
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

// terminalScreenToHTML renders a bounded tail of terminalservice.TerminalScreen into safe
// escaped HTML with run-length coalesced SGR color spans (0 KB JS).
func terminalScreenToHTML(screen terminalservice.TerminalScreen, maxLines int) string {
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

	var prevStyle terminalservice.TerminalStyle
	var prevCursor bool
	var cachedClass, cachedInline string
	for idx := start; idx < total; idx++ {
		var row []terminalservice.TerminalCell
		inViewport := idx >= len(screen.Scrollback)
		vpRow := idx - len(screen.Scrollback)
		if !inViewport {
			row = screen.Scrollback[idx]
		} else {
			row = screen.Viewport[vpRow]
		}
		cursorRow := screen.CursorVisible && inViewport && vpRow == screen.CursorY
		// Find last non-empty visible cell so trailing blanks are trimmed cleanly.
		last := len(row) - 1
		for last >= 0 {
			c := row[last]
			if c.Wide == 2 || (c.Text != "" && c.Text != " ") || c.Style.BG.Kind != terminalservice.TerminalColorDefault {
				break
			}
			last--
		}
		if cursorRow && screen.CursorX > last {
			last = screen.CursorX
		}
		var openClass, openInline string
		hasSpan := false
		for ci := 0; ci <= last; ci++ {
			var cell terminalservice.TerminalCell
			if ci < len(row) {
				cell = row[ci]
			}
			if cell.Wide == 2 {
				continue
			}
			isCursor := cursorRow && ci == screen.CursorX
			if ci == 0 || cell.Style != prevStyle || isCursor != prevCursor {
				cachedClass, cachedInline = terminalStyleAttrs(cell.Style)
				if isCursor {
					if cachedClass != "" {
						cachedClass += " t-cur"
					} else {
						cachedClass = "t-cur"
					}
				}
				prevStyle = cell.Style
				prevCursor = isCursor
			}
			cls, inline := cachedClass, cachedInline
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

func terminalStyleAttrs(st terminalservice.TerminalStyle) (string, string) {
	var classes []string
	var inline []string
	fg := st.FG
	bg := st.BG
	if st.Reverse {
		if fg.Kind == terminalservice.TerminalColorDefault && bg.Kind == terminalservice.TerminalColorDefault {
			classes = append(classes, "t-rev")
		} else {
			fg, bg = bg, fg
		}
	}
	switch fg.Kind {
	case terminalservice.TerminalColorIndex:
		if fg.Index < 16 {
			classes = append(classes, "tf-"+itoa(int(fg.Index)))
		}
	case terminalservice.TerminalColorRGB:
		inline = append(inline, "color:rgb("+itoa(int(fg.R))+","+itoa(int(fg.G))+","+itoa(int(fg.B))+")")
	}
	switch bg.Kind {
	case terminalservice.TerminalColorIndex:
		if bg.Index < 16 {
			classes = append(classes, "tb-"+itoa(int(bg.Index)))
		}
	case terminalservice.TerminalColorRGB:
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
