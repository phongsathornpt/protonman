//go:build desktop || desktop_gio

package shell

import (
	"strings"
	"testing"

	"gioui.org/x/markdown"
	"gioui.org/x/richtext"
)

func renderSpanContents(t *testing.T, source string) string {
	t.Helper()
	renderer := markdown.NewRenderer()
	spans, err := renderer.Render([]byte(source))
	if err != nil {
		t.Fatalf("render markdown: %v", err)
	}
	var b strings.Builder
	for _, span := range spans {
		b.WriteString(span.Content)
	}
	return b.String()
}

func TestMarkdownSoftbreakSpacesKeepWordSeparation(t *testing.T) {
	// Regression: the upstream renderer emits softbreak-separated lines as
	// adjacent spans with no separator, jamming path lists together
	// ("doc.gointernal/..."). Preprocessing must restore the space.
	source := "internal/base/doc.go\ninternal/base/strutil/truncate.go\n"
	got := renderSpanContents(t, markdownSoftbreakSpaces(source))
	if !strings.Contains(got, "doc.go internal") {
		t.Fatalf("rendered contents = %q, want softbreak rendered as space separator", got)
	}

	paragraphs := renderSpanContents(t, markdownSoftbreakSpaces("word word\nnext line\n\nnew para\n"))
	if !strings.Contains(paragraphs, "word word next line") {
		t.Fatalf("paragraph contents = %q, want words separated", paragraphs)
	}
	if !strings.Contains(paragraphs, "\n\n") {
		t.Fatalf("paragraph break lost: %q", paragraphs)
	}
}

func TestBreakOpportunitiesOnlyLongSlashText(t *testing.T) {
	short := "a/b/c"
	if got := breakOpportunities(short); got != short {
		t.Fatalf("short text changed: %q", got)
	}
	long := strings.Repeat("internal/platform/sandbox/", 8)
	got := breakOpportunities(long)
	if !strings.Contains(got, "/\u200b") {
		t.Fatalf("long path text lacks break opportunities: %q", got[:60])
	}
	if strings.Count(got, "\u200b") != strings.Count(long, "/") {
		t.Fatalf("break opportunities = %d, want one per slash", strings.Count(got, "\u200b"))
	}
	plain := strings.Repeat("x", 200)
	if got := breakOpportunities(plain); got != plain {
		t.Fatal("slash-free long text changed")
	}
}

func TestMarkdownSoftbreakSpacesPreserveBlocksWithoutLiteralBackslash(t *testing.T) {
	source := "### 4. Security & Safety\n\n- **Fail-closed permissions:** deny > ask > allow.\n- Second item\n\nParagraph first line\nsecond line continues.\n"
	rendered := renderSpanContents(t, markdownSoftbreakSpaces(source))
	if strings.Contains(rendered, "\\") {
		t.Fatalf("rendered markdown contains literal backslash: %q", rendered)
	}
	for _, want := range []string{"4. Security & Safety", "Fail-closed permissions:", "Second item", "Paragraph first line second line continues."} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("rendered markdown missing %q: %q", want, rendered)
		}
	}
}

func TestMarkdownSpanPostprocessingKeepsSpacingAndLineBreaks(t *testing.T) {
	spans := []richtext.SpanStyle{
		{Content: "Commit "},
		{Content: "Cart/Product"},
		{Content: " now\nNext → line\n"},
	}
	preserveMarkdownSpanSpaces(spans)
	spans = splitMarkdownLineBreakSpans(spans)
	var joined strings.Builder
	for _, span := range spans {
		if strings.ContainsRune(span.Content, '\n') && span.Content != "\n" {
			t.Fatalf("span %q still mixes text and a newline", span.Content)
		}
		joined.WriteString(span.Content)
	}
	if got, want := joined.String(), "Commit Cart/Product now\nNext → line\n"; got != want {
		t.Fatalf("postprocessed span text = %q, want %q", got, want)
	}
}
