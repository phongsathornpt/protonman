package history

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
)

func TestAssistantIncrementalMarkdownMatchesFullRenderer(t *testing.T) {
	chunks := []string{
		"# Heading\n",
		"\nParagraph with **bold",
		" text** and `code`.\n",
		"- first item\n- second item\n",
		"> quote\n",
		"```go\n",
		"fmt.Println(\"hello\")\n",
		"```\n",
		"[link](https://example.com)",
	}
	cell := &AssistantCell{}
	var text string
	for i, chunk := range chunks {
		text += chunk
		cell.Text = text
		trimmed := strings.TrimRight(text, "\n")
		got := cell.RenderWidth(50)
		want := decorateAssistantLines(textview.RenderMarkdownLines(trimmed, 48), 0)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("chunk %d incremental render mismatch\ngot:  %#v\nwant: %#v", i, got, want)
		}
	}
}

func TestAssistantStreamingBufferRecoversFromDirectTextReplacement(t *testing.T) {
	state := NewHistoryState(1000)
	state.AppendAssistantDelta("hello")
	assistant := state.Active().(*AssistantCell)
	assistant.Text = "replacement"
	state.AppendAssistantDelta(" tail")
	if assistant.Text != "replacement tail" {
		t.Fatalf("assistant text = %q, want replacement tail", assistant.Text)
	}
}

func TestCommitActiveSealsAssistantStreamingBuffer(t *testing.T) {
	state := NewHistoryState(1000)
	state.AppendAssistantDelta("hello")
	state.AppendAssistantDelta(" world")
	assistant := state.Active().(*AssistantCell)
	if !assistant.streamActive {
		t.Fatal("assistant stream buffer was not active before commit")
	}
	state.CommitActive()
	if assistant.Text != "hello world" {
		t.Fatalf("assistant text = %q, want hello world", assistant.Text)
	}
	if assistant.streamActive || assistant.streamBuilder.Len() != 0 {
		t.Fatal("assistant stream buffer remained active after commit")
	}
}

func TestRenderTailContentLinesMatchesJoined(t *testing.T) {
	state := NewHistoryState(1000)
	state.SetWidth(60)
	for i := 0; i < 40; i++ {
		state.Append(&UserCell{Text: "line content for tail comparison"})
	}
	state.AppendAssistantDelta("streaming line 1\nstreaming line 2\npartial")
	joined, omittedStr := state.RenderTailContent(12)
	lines, omittedLines := state.RenderTailContentLines(12)
	if omittedLines != omittedStr {
		t.Fatalf("omitted mismatch: lines=%v string=%v", omittedLines, omittedStr)
	}
	if strings.Join(lines, "\n") != joined {
		t.Fatalf("tail lines mismatch:\nlines=%q\njoined=%q", strings.Join(lines, "\n"), joined)
	}
}

func TestAssistantIncrementalMarkdownPreservesTrailingNewlineSemantics(t *testing.T) {
	for _, text := range []string{
		"line",
		"line\n",
		"line\n\n",
		"line\n\n\n",
		"```go\nfmt.Println(1)\n",
	} {
		cell := &AssistantCell{Text: text}
		got := cell.RenderWidth(48)
		trimmed := strings.TrimRight(text, "\n")
		wantMarkdown := textview.RenderMarkdownLines(trimmed, 46)
		want := decorateAssistantLines(wantMarkdown, 0)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("trailing newline render mismatch for %q\ngot:  %#v\nwant: %#v", text, got, want)
		}
	}
}

func TestAssistantIncrementalMarkdownResetsForWidthAndMutation(t *testing.T) {
	cell := &AssistantCell{Text: "first line\nsecond line with **bold**"}
	_ = cell.RenderWidth(60)
	cell.Text += "\nthird line"
	wide := cell.RenderWidth(60)
	cell.Text = "replacement text\nwith a different prefix"
	narrow := cell.RenderWidth(24)
	if len(wide) == 0 || len(narrow) == 0 {
		t.Fatal("incremental assistant renderer returned no lines")
	}
	joined := strings.Join(narrow, "\n")
	if strings.Contains(joined, "first line") || !strings.Contains(joined, "replacement") {
		t.Fatalf("incremental cache survived replacement: %q", joined)
	}
}

func TestAssistantStreamingThaiMatchesFullRender(t *testing.T) {
	const text = "กำลังแยกกลุ่ม failure ว่าเป็น TDZ, bun-adapter, หรือ logic จริง"
	full := (&AssistantCell{Text: text}).RenderWidth(80)
	streamed := &AssistantCell{}
	for _, chunk := range []string{"กำลังแยก", "กลุ่ม failure ", "ว่าเป็น TDZ, ", "bun-adapter, หรือ logic จริง"} {
		streamed.appendDelta(chunk)
		for _, line := range streamed.RenderWidth(80) {
			if !utf8.ValidString(line) {
				t.Fatalf("stream render contains invalid UTF-8: %q", line)
			}
		}
	}
	if got := streamed.RenderWidth(80); !reflect.DeepEqual(got, full) {
		t.Fatalf("streamed render=%q full=%q", got, full)
	}
}

func TestAssistantCacheTailStartsOnUTF8Boundary(t *testing.T) {
	text := strings.Repeat("กำลัง", 30)
	tail := assistantCacheTail(text)
	if !utf8.ValidString(tail) {
		t.Fatalf("assistant cache tail is invalid UTF-8: %q", tail)
	}
	if len(tail) > 64 {
		t.Fatalf("assistant cache tail bytes=%d want <=64", len(tail))
	}
}

func TestUserCellRendersAttachmentPills(t *testing.T) {
	// Default ASCII profile
	cell := UserCell{Text: "[Attached Image: image/png]"}
	rendered := cell.RenderWidth(80)
	if len(rendered) == 0 {
		t.Fatal("expected rendered output for attachment cell")
	}
	if !strings.Contains(rendered[0], "#") || !strings.Contains(rendered[0], "image/png") {
		t.Fatalf("rendered line = %q, want ASCII image attachment icon and mime", rendered[0])
	}

	fileCell := UserCell{Text: "[Attached File: document.pdf]"}
	fileRendered := fileCell.RenderWidth(80)
	if len(fileRendered) == 0 {
		t.Fatal("expected rendered output for file attachment cell")
	}
	if !strings.Contains(fileRendered[0], "@") || !strings.Contains(fileRendered[0], "document.pdf") {
		t.Fatalf("rendered line = %q, want ASCII file attachment icon and name", fileRendered[0])
	}

	// Explicit Unicode profile
	unicodeCell := UserCell{Text: "[Attached Image: image/png]", Icons: tuistyle.UnicodeIcons}
	unicodeRendered := unicodeCell.RenderWidth(80)
	if !strings.Contains(unicodeRendered[0], tuistyle.UnicodeIcons.Image) || !strings.Contains(unicodeRendered[0], "image/png") {
		t.Fatalf("rendered line = %q, want Unicode image attachment icon and mime", unicodeRendered[0])
	}
}

func TestProseCellsNormalizeThaiDisplayOnly(t *testing.T) {
	decomposed := "ค\u0e4d\u0e32" // ํ + า -> ำ
	composed := "คำ"

	user := UserCell{Text: decomposed + "\n[Attached File: " + decomposed + ".txt]"}
	userRendered := strings.Join(user.RenderWidth(80), "\n")
	if !strings.Contains(userRendered, composed) {
		t.Fatalf("UserCell display did not normalize Thai prose: %q", userRendered)
	}
	if !strings.Contains(userRendered, decomposed+".txt") {
		t.Fatalf("UserCell attachment line was modified: %q", userRendered)
	}
	if got := user.RawLines()[0]; got != decomposed {
		t.Fatalf("UserCell RawLines altered prose: got %q, want %q", got, decomposed)
	}

	sys := SystemCell{Text: decomposed}
	if got := strings.Join(sys.RenderWidth(80), "\n"); !strings.Contains(got, composed) {
		t.Fatalf("SystemCell display did not normalize Thai: %q", got)
	}
	if got := sys.RawLines()[0]; got != decomposed {
		t.Fatalf("SystemCell RawLines altered text: got %q, want %q", got, decomposed)
	}

	mem := MemoryActivityCell{Text: decomposed}
	if got := strings.Join(mem.RenderWidth(80), "\n"); !strings.Contains(got, composed) {
		t.Fatalf("MemoryActivityCell display did not normalize Thai: %q", got)
	}
	if got := mem.RawLines()[0]; !strings.Contains(got, decomposed) {
		t.Fatalf("MemoryActivityCell RawLines altered text: got %q", got)
	}
}

func TestAssistantIncrementalMarkdownKeepsCacheWarmWithCR(t *testing.T) {
	chunks := []string{
		"# Title\r",
		"\nfirst **bold** line\r\n",
		"second line\r\r\n",
		"```go\r\nfmt.Println(1)\r\n```\r\n",
		"tail",
	}
	cell := &AssistantCell{}
	var full strings.Builder
	prevProcessed := 0
	for i, chunk := range chunks {
		full.WriteString(chunk)
		cell.appendDelta(chunk)
		got := cell.RenderWidth(60)
		want := decorateAssistantLines(textview.RenderMarkdownLines(full.String(), 58), 0)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("chunk %d CRLF render mismatch\ngot:  %#v\nwant: %#v", i, got, want)
		}
		if cell.renderCache.processed < prevProcessed {
			t.Fatalf("chunk %d reset incremental cache: processed %d < %d", i, cell.renderCache.processed, prevProcessed)
		}
		prevProcessed = cell.renderCache.processed
	}
	if prevProcessed == 0 {
		t.Fatal("expected incremental cache to advance for CRLF content")
	}
	if !strings.Contains(cell.Text, "\r\n") {
		t.Fatalf("expected raw cell text to retain CRLF, got %q", cell.Text)
	}
}
