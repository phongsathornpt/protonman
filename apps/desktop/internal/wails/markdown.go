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
	lineCount := 1
	if code == "" {
		lineCount = 0
	} else {
		lineCount = 1 + strings.Count(code, "\n")
	}
	numbered := lineCount >= 3

	buf := acquireBuffer()
	defer releaseBuffer(buf)
	buf.WriteString(`<div class="code-card"><div class="code-head">`)
	if lang != "" {
		buf.WriteString(`<span class="code-lang">`)
		buf.WriteString(html.EscapeString(lang))
		buf.WriteString(`</span>`)
	}
	if lineCount >= 3 {
		buf.WriteString(`<span class="code-meta">`)
		buf.WriteString(itoa(lineCount))
		buf.WriteString(` lines</span>`)
	}
	buf.WriteString(`<div class="code-actions">`)
	if lineCount >= 2 {
		buf.WriteString(`<button class="code-btn" type="button" data-toggle-wrap aria-label="Toggle line wrapping"><svg class="ic ic-xs" aria-hidden="true"><use href="#i-wrap"></use></svg><span>Wrap</span></button>`)
	}
	buf.WriteString(`<button class="code-btn code-copy" type="button" aria-label="Copy code">Copy</button></div></div><pre class="code-pre`)
	if numbered {
		buf.WriteString(` numbered`)
	}
	buf.WriteString(`" tabindex="0" role="region" aria-label="`)
	if lang != "" {
		buf.WriteString(html.EscapeString(lang))
		buf.WriteString(` code block`)
	} else {
		buf.WriteString(`Code block`)
	}
	buf.WriteString(`"><code>`)
	writeCodeLinesHighlighted(buf, code, lang)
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
	if strings.Contains(rendered, "<blockquote>") {
		rendered = transformGFMAlerts(rendered)
	}
	if strings.Contains(rendered, `<a href="http`) {
		rendered = strings.ReplaceAll(rendered, `<a href="https://`, `<a target="_blank" rel="noopener noreferrer" href="https://`)
		rendered = strings.ReplaceAll(rendered, `<a href="http://`, `<a target="_blank" rel="noopener noreferrer" href="http://`)
		rendered = addExternalLinkIcons(rendered)
	}
	dst.WriteString(rendered)
}

func transformGFMAlerts(rendered string) string {
	alerts := []struct {
		marker string
		tone   string
		icon   string
		label  string
	}{
		{"[!NOTE]", "note", "i-info", "Note"},
		{"[!TIP]", "tip", "i-spark", "Tip"},
		{"[!IMPORTANT]", "note", "i-info", "Important"},
		{"[!WARNING]", "warning", "i-warn", "Warning"},
		{"[!CAUTION]", "danger", "i-warn", "Caution"},
	}
	out := rendered
	for _, al := range alerts {
		for _, sep := range []string{"<br>\n", "<br/>\n", "<br />\n", "<br>", "\n", "</p>\n"} {
			needle := "<blockquote>\n<p>" + al.marker + sep
			if !strings.Contains(out, needle) {
				continue
			}
			var b strings.Builder
			b.WriteString(`<div class="callout `)
			b.WriteString(al.tone)
			b.WriteString(`"><span class="callout-title"><svg class="ic ic-xs" aria-hidden="true"><use href="#`)
			b.WriteString(al.icon)
			b.WriteString(`"></use></svg> `)
			b.WriteString(al.label)
			b.WriteString(`</span>`)
			if sep == "</p>\n" {
				b.WriteString("\n")
			} else {
				b.WriteString("<p>")
			}
			for {
				idx := strings.Index(out, needle)
				if idx < 0 {
					break
				}
				closeIdx := strings.Index(out[idx:], "</blockquote>")
				if closeIdx < 0 {
					break
				}
				closeAbs := idx + closeIdx
				inner := out[idx+len(needle) : closeAbs]
				out = out[:idx] + b.String() + inner + "</div>" + out[closeAbs+len("</blockquote>"):]
			}
		}
	}
	return out
}

func addExternalLinkIcons(rendered string) string {
	var b strings.Builder
	b.Grow(len(rendered) + 128)
	rest := rendered
	for {
		start := strings.Index(rest, `<a target="_blank" rel="noopener noreferrer" href="`)
		if start < 0 {
			b.WriteString(rest)
			break
		}
		b.WriteString(rest[:start])
		end := strings.Index(rest[start:], `</a>`)
		if end < 0 {
			b.WriteString(rest[start:])
			break
		}
		b.WriteString(rest[start : start+end])
		b.WriteString(`<svg class="ic ext-ic" aria-hidden="true"><use href="#i-external"></use></svg></a>`)
		rest = rest[start+end+len("</a>"):]
	}
	return b.String()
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

func langUsesBlockComments(lang string) bool {
	switch lang {
	case "go", "js", "javascript", "ts", "typescript", "jsx", "tsx", "c", "h",
		"cpp", "cc", "cxx", "java", "kt", "kotlin", "swift", "rs", "rust",
		"css", "scss", "less", "cs", "csharp", "php", "dart", "scala", "sql":
		return true
	default:
		return false
	}
}

func writeCodeLinesHighlighted(buf *bytes.Buffer, code, lang string) {
	if code == "" {
		return
	}
	hlBuf := acquireBuffer()
	defer releaseBuffer(hlBuf)
	writeHighlightedCode(hlBuf, code, lang)
	// Split highlighted HTML per physical line while preserving spanning token classes.
	lines := strings.Split(hlBuf.String(), "\n")
	openClass := ""
	for i, ln := range lines {
		buf.WriteString(`<span class="code-line">`)
		if openClass != "" {
			buf.WriteString(`<span class="`)
			buf.WriteString(openClass)
			buf.WriteString(`">`)
		}
		buf.WriteString(ln)
		openClass = trackOpenSpanClass(openClass, ln)
		if openClass != "" {
			buf.WriteString(`</span>`)
		}
		buf.WriteString(`</span>`)
		if i+1 < len(lines) {
			buf.WriteByte('\n')
		}
	}
}

func trackOpenSpanClass(current, line string) string {
	cls := current
	rest := line
	for {
		openIdx := strings.Index(rest, `<span class="`)
		closeIdx := strings.Index(rest, `</span>`)
		if openIdx < 0 && closeIdx < 0 {
			break
		}
		if closeIdx >= 0 && (openIdx < 0 || closeIdx < openIdx) {
			cls = ""
			rest = rest[closeIdx+len("</span>"):]
			continue
		}
		after := rest[openIdx+len(`<span class="`):]
		q := strings.IndexByte(after, '"')
		if q < 0 {
			break
		}
		cls = after[:q]
		rest = after[q+1:]
	}
	return cls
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
	blockComments := langUsesBlockComments(normLang)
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
		// Block comments (/* ... */).
		if blockComments && c == '/' && i+1 < n && code[i+1] == '*' {
			end := strings.Index(code[i+2:], "*/")
			if end < 0 {
				writeToken(buf, "t-c", code[i:])
				return
			}
			writeToken(buf, "t-c", code[i:i+2+end+2])
			i += 2 + end + 2
			tokens++
			continue
		}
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
		// Identifiers / keywords / types / function calls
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
			switch {
			case isCodeKeywordForLang(word, normLang):
				writeToken(buf, "t-k", word)
				tokens++
			case normLang != "" && j < n && code[j] == '(' && normLang != "json" && normLang != "yaml" && normLang != "yml":
				writeToken(buf, "t-f", word)
				tokens++
			case normLang != "" && isCodeTypeToken(word, normLang):
				writeToken(buf, "t-t", word)
				tokens++
			default:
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

func isCodeTypeToken(word, lang string) bool {
	if lang == "json" || lang == "yaml" || lang == "yml" || lang == "sh" || lang == "bash" || lang == "zsh" || lang == "shell" {
		return false
	}
	switch word {
	case "string", "bool", "byte", "rune", "error", "any", "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64", "float32", "float64", "number", "boolean",
		"void", "never", "unknown", "String", "Vec", "Option", "Result", "Promise", "Map", "Set":
		return true
	}
	r, size := utf8.DecodeRuneInString(word)
	if !unicode.IsUpper(r) || size >= len(word) {
		return false
	}
	hasLower := false
	for _, ch := range word[size:] {
		if unicode.IsLower(ch) {
			hasLower = true
			break
		}
	}
	return hasLower
}

func isCodeKeywordForLang(word, lang string) bool {
	switch lang {
	case "json":
		return word == "true" || word == "false" || word == "null"
	case "yaml", "yml":
		return word == "true" || word == "false" || word == "null"
	case "sh", "bash", "zsh", "shell", "console":
		switch word {
		case "if", "then", "else", "elif", "fi", "for", "in", "do", "done", "case", "esac", "while", "export", "return", "local", "function":
			return true
		}
		return false
	case "sql":
		switch strings.ToLower(word) {
		case "select", "from", "where", "insert", "into", "values", "update", "set", "delete", "join", "left", "right", "inner", "on", "group", "by", "order", "limit", "as", "and", "or", "not", "null", "true", "false", "create", "table", "index":
			return true
		}
		return false
	case "py", "python":
		switch word {
		case "def", "class", "return", "if", "elif", "else", "for", "in", "while", "import", "from", "as", "try", "except", "finally", "with", "async", "await", "yield", "pass", "break", "continue", "True", "False", "None", "and", "or", "not", "lambda", "match", "case":
			return true
		}
		return false
	default:
		return isCodeKeyword(word)
	}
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
	buf.WriteString(`<pre class="diff-view" tabindex="0" role="region" aria-label="Diff"><span class="diff-inner">`)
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
		buf.WriteString(`<span class="diff-row `)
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
		buf.WriteString(`<span class="diff-row diff-hdr">... `)
		buf.WriteString(itoa(omitted))
		buf.WriteString(` more lines omitted</span>`)
	}
	buf.WriteString(`</span></pre>`)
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
