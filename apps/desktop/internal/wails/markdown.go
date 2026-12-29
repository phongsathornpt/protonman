//go:build desktop_wails

package wailsdesktop

import (
	"bytes"
	"html"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer"
	gmhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"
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

// stripACPHandoffBlocks removes <proton-acp-call ...>...</proton-acp-call>
// protocol blocks (and trailing partial opening tags while streaming) outside
// fenced code blocks so internal mesh delegation tags never leak into chat prose.
func stripACPHandoffBlocks(source string) string {
	if !strings.Contains(source, "<proton-acp-call") {
		return source
	}
	var out strings.Builder
	out.Grow(len(source))
	lines := strings.Split(source, "\n")
	var plainBuf strings.Builder
	flushPlain := func() {
		if plainBuf.Len() == 0 {
			return
		}
		out.WriteString(stripRawHandoffTags(plainBuf.String()))
		plainBuf.Reset()
	}
	fenceChar := byte(0)
	fenceLen := 0
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if fenceChar == 0 {
			if fc, fl := detectMarkdownFence(trimmed); fc != 0 {
				flushPlain()
				fenceChar = fc
				fenceLen = fl
				out.WriteString(line)
				if i+1 < len(lines) {
					out.WriteByte('\n')
				}
				continue
			}
			plainBuf.WriteString(line)
			if i+1 < len(lines) {
				plainBuf.WriteByte('\n')
			}
		} else {
			out.WriteString(line)
			if i+1 < len(lines) {
				out.WriteByte('\n')
			}
			if fc, fl := detectMarkdownFence(trimmed); fc == fenceChar && fl >= fenceLen && strings.TrimSpace(trimmed[fl:]) == "" {
				fenceChar = 0
				fenceLen = 0
			}
		}
	}
	flushPlain()
	return strings.TrimSpace(out.String())
}

func detectMarkdownFence(trimmed string) (byte, int) {
	if len(trimmed) < 3 {
		return 0, 0
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0
	}
	count := 0
	for count < len(trimmed) && trimmed[count] == ch {
		count++
	}
	if count >= 3 {
		return ch, count
	}
	return 0, 0
}

func stripRawHandoffTags(s string) string {
	const openTag = "<proton-acp-call"
	const closeTag = "</proton-acp-call>"
	if !strings.Contains(s, openTag) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	pos := 0
	for pos < len(s) {
		rel := strings.Index(s[pos:], openTag)
		if rel < 0 {
			b.WriteString(s[pos:])
			break
		}
		start := pos + rel
		after := start + len(openTag)
		if after < len(s) {
			nextCh := s[after]
			if nextCh != ' ' && nextCh != '\t' && nextCh != '\n' && nextCh != '\r' && nextCh != '>' {
				b.WriteString(s[pos:after])
				pos = after
				continue
			}
		}
		b.WriteString(s[pos:start])
		closeRel := strings.Index(s[after:], closeTag)
		if closeRel < 0 {
			// Incomplete streaming tag at tail: hide until closed.
			break
		}
		pos = after + closeRel + len(closeTag)
		// Trim at most one trailing newline left by the removed block.
		if pos < len(s) && s[pos] == '\r' {
			pos++
		}
		if pos < len(s) && s[pos] == '\n' {
			pos++
		}
	}
	return b.String()
}

// renderAssistantHTML converts untrusted assistant markdown into safe HTML using
// a pooled bytes.Buffer and strict memory caps (no retained Go HTML/AST cache).
func renderAssistantHTML(source string) string {
	source = stripACPHandoffBlocks(source)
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
