//go:build desktop_wails

package wailsdesktop

import (
	"fmt"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
)

func TestRenderAssistantHTMLGFMAndXSSNeutralization(t *testing.T) {
	input := strings.Join([]string{
		"# Title",
		"",
		"Hello **world** and [bad](javascript:alert(1))",
		"",
		"| A | B |",
		"|---|---|",
		"| 1 | 2 |",
		"",
		"> quote note",
		"",
		"<script>alert(1)</script>",
		"<img src=x onerror=alert(2)>",
	}, "\n")

	out := renderAssistantHTML(input)
	for _, want := range []string{"<h1>Title</h1>", "<strong>world</strong>", "<table>", "<blockquote>", "<td>1</td>"} {
		if !strings.Contains(out, want) {
			t.Fatalf("rendered markdown missing %q:\n%s", want, out)
		}
	}
	for _, forbidden := range []string{"<script>", "onerror=", "javascript:"} {
		if strings.Contains(strings.ToLower(out), forbidden) {
			t.Fatalf("rendered markdown leaked unsafe substring %q:\n%s", forbidden, out)
		}
	}
}

func TestRenderAssistantHTMLCapsProseAndHighlighting(t *testing.T) {
	big := strings.Repeat("a", maxMarkdownRenderBytes+128) + "<script>"
	out := renderAssistantHTML(big)
	if !strings.Contains(out, `class="md-trunc-note"`) || !strings.Contains(out, `<pre class="md-plain"`) || !strings.Contains(out, "bytes omitted") || strings.Contains(out, "<script>") {
		t.Fatalf("oversized markdown should show truncation note, omitted count, and escaped plain pre, got prefix %.160s", out)
	}

	// Verify UTF-8 boundary truncation never splits multi-byte runes.
	thai := strings.Repeat("ก", 100)
	got := truncateUTF8Bytes(thai, 10)
	if len(got) != 9 || got != "กกก" {
		t.Fatalf("truncateUTF8Bytes split UTF-8 rune: len=%d got=%q", len(got), got)
	}

	// Verify line cap and byte cap on tool/thinking display output.
	manyLines := strings.Repeat("line\n", maxToolOutputLines+5)
	if trunc := truncateDisplayText(manyLines, maxToolOutputLines, maxToolOutputBytes); !strings.Contains(trunc, "5 more lines omitted") {
		t.Fatalf("expected line truncation marker, got tail %q", trunc[max(0, len(trunc)-60):])
	}
	hugeLine := strings.Repeat("x", maxToolOutputBytes+100)
	if trunc := truncateDisplayText(hugeLine, maxToolOutputLines, maxToolOutputBytes); !strings.Contains(trunc, "100 bytes omitted") {
		t.Fatalf("expected byte truncation marker, got tail %q", trunc[max(0, len(trunc)-60):])
	}

	// Oversized code block skips syntax tokenization.
	bigCode := "```go\n" + strings.Repeat("func foo() {}\n", 800) + "```"
	outCode := renderAssistantHTML(bigCode)
	if strings.Contains(outCode, `class="t-k"`) {
		t.Fatal("oversized code block should not emit syntax highlight spans")
	}

	// Many tokens in a small-enough block stops at maxSyntaxTokens.
	var sb strings.Builder
	sb.WriteString("```go\n")
	for range 700 {
		sb.WriteString("if ")
	}
	sb.WriteString("\n```")
	outTok := renderAssistantHTML(sb.String())
	if got := strings.Count(outTok, `class="t-k"`); got != maxSyntaxTokens {
		t.Fatalf("syntax token span count = %d, want %d", got, maxSyntaxTokens)
	}
}

func TestRenderDiffHTMLCapsLinesAndEscapes(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n")
	for i := range 220 {
		fmt.Fprintf(&sb, "+line %d <tag>\n", i)
	}
	raw := sb.String()
	if !isUnifiedDiff(raw) {
		t.Fatal("expected isUnifiedDiff true")
	}
	out := renderDiffHTML(raw)
	for _, want := range []string{`class="diff-row diff-hdr"`, `class="diff-row diff-hunk"`, `class="diff-row diff-add"`, "&lt;tag&gt;", "more lines omitted"} {
		if !strings.Contains(out, want) {
			t.Fatalf("diff HTML missing %q", want)
		}
	}
	if strings.Contains(out, "<tag>") {
		t.Fatal("diff HTML failed to escape raw HTML")
	}

	// Trailing newline at exact cap must not report a phantom omitted line.
	var exact strings.Builder
	for i := range maxDiffDisplayLines {
		fmt.Fprintf(&exact, "+line %d\n", i)
	}
	if got := renderDiffHTML(exact.String()); strings.Contains(got, "more lines omitted") {
		t.Fatalf("exact %d-line diff with trailing newline should not report omitted lines", maxDiffDisplayLines)
	}
}

func TestTerminalScreenToTextBoundsAndTrims(t *testing.T) {
	scroll := make([][]terminalservice.TerminalCell, 5)
	for i := range scroll {
		scroll[i] = []terminalservice.TerminalCell{{Text: fmt.Sprintf("s%d", i)}, {Text: " "}, {Text: " "}}
	}
	view := [][]terminalservice.TerminalCell{
		{{Text: "v0"}, {Text: " "}},
		{{Text: "v1"}, {Text: ""}},
	}
	out := terminalScreenToText(terminalservice.TerminalScreen{Scrollback: scroll, Viewport: view}, 3)
	want := "s4\nv0\nv1"
	if out != want {
		t.Fatalf("terminalScreenToText = %q, want %q", out, want)
	}
}

func TestTerminalScreenToHTMLColorsAndEscaping(t *testing.T) {
	green := terminalservice.TerminalStyle{FG: terminalservice.TerminalColor{Kind: terminalservice.TerminalColorIndex, Index: 2}, Bold: true}
	red := terminalservice.TerminalStyle{FG: terminalservice.TerminalColor{Kind: terminalservice.TerminalColorIndex, Index: 1}}
	rgb := terminalservice.TerminalStyle{FG: terminalservice.TerminalColor{Kind: terminalservice.TerminalColorRGB, R: 12, G: 34, B: 56}}
	screen := terminalservice.TerminalScreen{
		Viewport: [][]terminalservice.TerminalCell{
			{{Text: "o", Style: green}, {Text: "k", Style: green}, {Text: " "}, {Text: "<script>"}},
			{{Text: "F", Style: red}, {Text: "A", Style: red}, {Text: " ", Style: rgb}, {Text: "x", Style: rgb}},
		},
	}
	got := terminalScreenToHTML(screen, 10)
	for _, want := range []string{`<span class="tf-2 t-bold">ok</span>`, `&lt;script&gt;`, `<span class="tf-1">FA</span>`, `style="color:rgb(12,34,56)"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("terminalScreenToHTML missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "<script>") {
		t.Fatal("terminalScreenToHTML leaked raw <script>")
	}

	rev := terminalservice.TerminalStyle{Reverse: true}
	bgGreen := terminalservice.TerminalStyle{BG: terminalservice.TerminalColor{Kind: terminalservice.TerminalColorIndex, Index: 2}}
	got2 := terminalScreenToHTML(terminalservice.TerminalScreen{
		Viewport: [][]terminalservice.TerminalCell{{{Text: " ", Style: rev}, {Text: "B", Style: bgGreen}}},
	}, 10)
	if !strings.Contains(got2, `class="t-rev"`) || !strings.Contains(got2, `class="tb-2"`) {
		t.Fatalf("missing reverse/indexed bg classes: %q", got2)
	}
}

func TestRenderAssistantHTMLTableWrapFloatingCodeAndExternalLinks(t *testing.T) {
	input := strings.Join([]string{
		"See [docs](https://example.com/docs) and [http](http://example.com).",
		"",
		"| Col A | Col B |",
		"|---|---|",
		"| 1 | 2 |",
		"",
		"```go",
		"func ok() {}",
		"```",
	}, "\n")
	out := renderAssistantHTML(input)
	for _, want := range []string{
		`<div class="table-wrap" tabindex="0" role="region" aria-label="Table"><table>`,
		`</table></div>`,
		`target="_blank" rel="noopener noreferrer" href="https://example.com/docs"`,
		`target="_blank" rel="noopener noreferrer" href="http://example.com"`,
		`class="ic ext-ic"`,
		`<div class="code-head">`,
		`<span class="code-lang">go</span>`,
		`class="code-btn code-copy"`,
		`tabindex="0" role="region" aria-label="go code block"`,
		`<span class="code-line">`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("rendered markdown missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, `class="code-float"`) {
		t.Fatalf("code card must use flex code-head instead of floating code-float:\n%s", out)
	}
	if strings.Contains(out, `code-pre numbered`) || strings.Contains(out, `data-toggle-wrap`) {
		t.Fatalf("1-line code block should omit line numbers and wrap button:\n%s", out)
	}

	// Verify 3+ line code block, block comments, types/functions, and GFM alerts.
	rich := strings.Join([]string{
		"> [!NOTE]",
		"> Heads up with details.",
		"",
		"> [!WARNING]",
		"> Check before deploy.",
		"",
		"```go",
		"/* block comment */",
		"func Run(ctx Context) error {",
		"\treturn nil",
		"}",
		"```",
	}, "\n")
	richOut := renderAssistantHTML(rich)
	for _, want := range []string{
		`class="callout note"`,
		`class="callout warning"`,
		`<span class="code-meta">4 lines</span>`,
		`data-toggle-wrap`,
		`class="code-pre numbered"`,
		`<span class="t-c">/* block comment */</span>`,
		`<span class="t-f">Run</span>`,
		`<span class="t-t">Context</span>`,
		`<span class="t-t">error</span>`,
	} {
		if !strings.Contains(richOut, want) {
			t.Fatalf("rich markdown missing %q:\n%s", want, richOut)
		}
	}
}

func TestRenderAssistantHTMLASTFencesAndLanguageAwareHighlighting(t *testing.T) {
	input := strings.Join([]string{
		"1. First item",
		"",
		"   ```go title=\"demo.go\"",
		"   // don't break",
		"   func one() {}",
		"   ```",
		"",
		"2. Second item",
		"",
		"> Quoted code:",
		"> ```python",
		">     # indented comment",
		"> x = \"ok\"",
		"> ```",
		"",
		"````markdown",
		"```go",
		"func nested() {}",
		"```",
		"````",
		"",
		"    indentedPlain()",
	}, "\n")
	out := renderAssistantHTML(input)
	for _, want := range []string{
		`<ol>`,
		`<li>`,
		`<span class="code-lang">go</span>`,
		`<span class="code-lang">python</span>`,
		`<span class="t-c"># indented comment</span>`,
		`<span class="code-lang">markdown</span>`,
		`func nested() {}`,
		`indentedPlain()`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("AST markdown missing %q:\n%s", want, out)
		}
	}
	if strings.Count(out, `<ol>`) != 1 {
		t.Fatalf("fenced code inside ordered list must not split <ol>:\n%s", out)
	}
	if strings.Count(out, `class="code-card"`) != 4 {
		t.Fatalf("expected 4 code-card blocks (list, blockquote, 4-backtick, indented), got %d:\n%s", strings.Count(out, `class="code-card"`), out)
	}
	if strings.Contains(out, `title="demo.go"`) || strings.Contains(out, `title=&#34;demo.go&#34;`) {
		t.Fatalf("code-lang should extract language token only without info metadata:\n%s", out)
	}
	if strings.Contains(out, `class="t-k">nested</span>`) || strings.Contains(out, `class="t-k">func</span>`) {
		// Wait: Go block inside <ol> has func one(), check nested block stays unhighlighted.
		if strings.Contains(out, `<span class="t-k">func</span> nested`) {
			t.Fatalf("markdown fenced block must skip code tokenization:\n%s", out)
		}
	}

	// Apostrophes, Rust lifetimes, and CSS hex/IDs must not mis-highlight.
	rustOut := renderAssistantHTML("```rust\nlet x: &'a str = \"ok\";\nlet y = 1;\n```")
	if strings.Count(rustOut, `class="t-s"`) != 1 {
		t.Fatalf("Rust lifetime apostrophe bled into string token:\n%s", rustOut)
	}
	cssOut := renderAssistantHTML("```css\n#app { color: #fff; }\n```")
	if strings.Contains(cssOut, `class="t-c"`) {
		t.Fatalf("CSS ID selector must not highlight as comment:\n%s", cssOut)
	}
}
