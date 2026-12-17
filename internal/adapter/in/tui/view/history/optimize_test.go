package history

import (
	"fmt"
	"strings"
	"testing"

	tuistyle "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/internal/core/tool"
	"github.com/phongsathornpt/protonman/internal/feature/agent"
)

func totalRenders(cells []*countingCell) int {
	total := 0
	for _, c := range cells {
		total += c.renders
	}
	return total
}

// A single append after a warm cache must render only the new cell (once
// for its eager line count, once for the cache build), not the whole
// scrollback.
func TestIncrementalCacheAppendRendersOnlyNewCell(t *testing.T) {
	state := NewHistoryState(10000)
	var cells []*countingCell
	for i := 0; i < 50; i++ {
		cell := &countingCell{text: fmt.Sprintf("cell %d", i)}
		cells = append(cells, cell)
		state.Append(cell)
	}
	_ = state.RenderContent()
	before := totalRenders(cells)

	extra := &countingCell{text: "extra"}
	state.Append(extra)
	got := state.RenderContent()
	if !strings.Contains(got, "extra") || !strings.Contains(got, "cell 49") {
		t.Fatalf("incremental content missing lines: %q", got[len(got)-40:])
	}
	if delta := totalRenders(cells) - before; delta != 0 {
		t.Fatalf("append re-rendered %d previously-committed cells, want 0", delta)
	}
	if extra.renders == 0 {
		t.Fatal("expected the new cell to be rendered by the cache build")
	}
}

// The incremental cache must reproduce a from-scratch render after
// in-place mutations of committed cells.
func TestIncrementalCacheMatchesFullRebuildAfterMutations(t *testing.T) {
	state := NewHistoryState(10000)
	state.Append(&UserCell{Text: "question"})
	state.Append(&ToolCell{Name: "read", ToolKind: tool.KindRead, Target: "a.go"})
	state.Append(&ToolCell{Name: "read", ToolKind: tool.KindRead, Target: "b.go"})
	state.Append(&ToolCell{CallID: "call-1", Name: "read", ToolKind: tool.KindRead, Target: "c.go", Running: true})
	run := &AgentRunCell{AgentID: "worker-1", Profile: agent.ProfileStrength, Task: "fix", State: agent.StateRunning}
	state.Append(run)
	state.Append(&AssistantCell{Text: "before **bold**\n\n```go\ncode()\n```"})
	_ = state.RenderContent() // warm cache

	// In-place completion of a middle running tool cell.
	state.CompleteToolCall("call-1", "read", &ToolCell{CallID: "call-1", Name: "read", ToolKind: tool.KindRead, Target: "c.go", Summary: "12 lines"})
	// In-place lifecycle update of a committed agent run.
	run.Activity = "searching the repo"
	state.TouchAgentRun("worker-1")
	// Trailing appends after the mutations (routine-group boundary).
	state.Append(&ToolCell{Name: "read", ToolKind: tool.KindRead, Target: "d.go"})
	state.Append(&SystemCell{Text: "tail"})

	fresh := NewHistoryState(10000)
	for _, cell := range state.Committed() {
		fresh.Append(cell)
	}
	if got, want := state.RenderContent(), fresh.RenderContent(); got != want {
		t.Fatalf("incremental render mismatch\n got: %q\nwant: %q", got, want)
	}
	if got, want := state.Raw(), fresh.Raw(); got != want {
		t.Fatalf("raw render mismatch\n got: %q\nwant: %q", got, want)
	}
	if got, want := state.LineCount(), fresh.LineCount(); got != want {
		t.Fatalf("line count mismatch: got %d want %d", got, want)
	}
	if got, want := state.RenderLinesAt(40), fresh.RenderLinesAt(40); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("alternate-width render mismatch\n got: %q\nwant: %q", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Trimming at the cap must consume cached counts: popping a cell never
// re-renders it.
func TestTrimDoesNotRerenderPoppedCells(t *testing.T) {
	state := NewHistoryState(10)
	var cells []*countingCell
	for i := 0; i < 10; i++ {
		cell := &countingCell{text: fmt.Sprintf("m%d", i)}
		cells = append(cells, cell)
		state.Append(cell)
	}
	before := totalRenders(cells)
	extra := &countingCell{text: "overflow"}
	state.Append(extra) // forces one pop
	if delta := totalRenders(cells) - before; delta != 0 {
		t.Fatalf("trim re-rendered popped/committed cells %d times, want 0", delta)
	}
	if got := len(state.Committed()); got != 10 {
		t.Fatalf("committed=%d after trim, want 10", got)
	}
	if state.LineCount() != 10 {
		t.Fatalf("LineCount=%d after trim, want 10", state.LineCount())
	}
}

// Reasoning deltas mutate only the active cell; the committed cache must
// stay warm across them.
func TestReasoningTouchLeavesCommittedCacheWarm(t *testing.T) {
	state := NewHistoryState(10000)
	var cells []*countingCell
	for i := 0; i < 20; i++ {
		cell := &countingCell{text: fmt.Sprintf("c%d", i)}
		cells = append(cells, cell)
		state.Append(cell)
	}
	_ = state.RenderContent()
	before := totalRenders(cells)

	reasoning := state.StartReasoning("*", tuistyle.IconSet{})
	reasoning.Content += "thinking hard\nmore thought"
	state.TouchActive()
	_ = state.RenderContent()
	if delta := totalRenders(cells) - before; delta != 0 {
		t.Fatalf("reasoning delta re-rendered committed cells %d times, want 0", delta)
	}
}

func TestAssistantTailRenderMatchesFullSuffix(t *testing.T) {
	cases := []string{
		strings.Repeat("A paragraph with **bold**, `code`, and a [link](https://example.com).\n", 40),
		"intro\n\n```go\n" + strings.Repeat("statement()\n", 30), // unterminated fence
		"# Heading\n\n- one\n- two\n\n" + strings.Repeat("tail line\n", 20),
	}
	for ci, text := range cases {
		cell := &AssistantCell{}
		for _, chunk := range strings.SplitAfter(text, "\n") {
			cell.appendDelta(chunk)
		}
		full := cell.RenderWidth(80)
		for _, maxLines := range []int{1, 3, 10, 30, 500} {
			tail, total := cell.renderTailWidth(80, maxLines)
			if total != len(full) {
				t.Fatalf("case %d maxLines=%d: total=%d, want %d", ci, maxLines, total, len(full))
			}
			want := full
			if len(want) > maxLines {
				want = want[len(want)-maxLines:]
			}
			if strings.Join(tail, "\n") != strings.Join(want, "\n") {
				t.Fatalf("case %d maxLines=%d tail mismatch\n got: %q\nwant: %q", ci, maxLines, tail, want)
			}
			// Full render must remain stable after tail renders.
			if again := cell.RenderWidth(80); strings.Join(again, "\n") != strings.Join(full, "\n") {
				t.Fatalf("case %d: full renderchanged after tail render", ci)
			}
		}
	}
}

func TestReasoningTailRenderIsSuffixOfFull(t *testing.T) {
	state := NewHistoryState(10000)
	state.Append(&UserCell{Text: "question"})
	reasoning := state.StartReasoning("*", tuistyle.IconSet{})
	reasoning.Content = strings.Repeat("thought line with enough words to wrap around the viewport width repeatedly\n", 40)
	full := state.RenderLinesAt(80)
	for _, maxLines := range []int{2, 5, 24} {
		tail, truncated := state.RenderTailContentAt(80, maxLines)
		if !truncated {
			t.Fatalf("maxLines=%d: expected truncation", maxLines)
		}
		want := strings.Join(full[len(full)-maxLines:], "\n")
		if tail != want {
			t.Fatalf("maxLines=%d reasoning tail mismatch\n got: %q\nwant: %q", maxLines, tail, want)
		}
	}
}

func TestReasoningStreamingRenderMatchesDirectContent(t *testing.T) {
	content := strings.Repeat("thought line with several words in it\n", 30) + "partial tail"
	streamed := &ReasoningCell{Streaming: true, Expanded: true}
	for _, chunk := range strings.SplitAfter(content, "\n") {
		streamed.AppendContent(chunk)
	}
	direct := &ReasoningCell{Streaming: true, Expanded: true, Content: content}
	if got, want := streamed.RenderWidth(60), direct.RenderWidth(60); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("streamed reasoning render mismatch\nwant %d lines, got %d", len(want), len(got))
	}
	// A second render after more deltas must extend, not duplicate, body lines.
	streamed.AppendContent(" continued\nnext line\n")
	direct.AppendContent(" continued\nnext line\n")
	if got, want := streamed.RenderWidth(60), direct.RenderWidth(60); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("extended reasoning render mismatch")
	}
	streamed.sealStream()
	if streamed.Content != direct.Content {
		t.Fatalf("sealed reasoning content mismatch")
	}
}

func TestSealStreamKeepsTextAndAllowsResume(t *testing.T) {
	cell := &AssistantCell{}
	cell.appendDelta("hello ")
	cell.appendDelta("world")
	cell.sealStream()
	if cell.Text != "hello world" {
		t.Fatalf("sealed text=%q", cell.Text)
	}
	cell.appendDelta(" again")
	if cell.Text != "hello world again" {
		t.Fatalf("resumed text=%q", cell.Text)
	}
	lines := cell.RenderWidth(80)
	if len(lines) == 0 || !strings.Contains(lines[0], "hello world again") {
		t.Fatalf("resumed render=%q", lines)
	}
}

func TestRawTailContentDoesNotMaterializeFullCommittedRaw(t *testing.T) {
	state := NewHistoryState(10000)
	for i := 0; i < 50; i++ {
		state.Append(&SystemCell{Text: fmt.Sprintf("line %d", i)})
	}
	tail, truncated := state.RawTailContent(4)
	if !truncated {
		t.Fatal("expected truncated raw tail")
	}
	want := "line 46\nline 47\nline 48\nline 49"
	if tail != want {
		t.Fatalf("raw tail = %q, want %q", tail, want)
	}
	if state.rawTextValid || state.cachedRawText != "" {
		t.Fatalf("RawTailContent materialized full raw transcript: valid=%v bytes=%d", state.rawTextValid, len(state.cachedRawText))
	}
}

func TestTrimKeepsSurvivingRenderCacheWithoutRerendering(t *testing.T) {
	state := NewHistoryState(10)
	cells := make([]*countingCell, 10)
	for i := range cells {
		cells[i] = &countingCell{text: fmt.Sprintf("cell-%d", i)}
		state.Append(cells[i])
	}
	if got := state.RenderContent(); got == "" {
		t.Fatal("expected initial render")
	}
	before := totalRenders(cells)
	state.Append(&SystemCell{Text: "overflow"})
	got := state.RenderContent()
	if !strings.Contains(got, "cell-2") || !strings.Contains(got, "cell-9") || !strings.Contains(got, "overflow") {
		t.Fatalf("trimmed render missing content: %q", got)
	}
	if delta := totalRenders(cells) - before; delta != 0 {
		t.Fatalf("trim/rebuild re-rendered surviving committed cells %d times, want 0", delta)
	}
	if state.LineCount() > 10 {
		t.Fatalf("LineCount=%d exceeds cap", state.LineCount())
	}
}

func TestCommittedBackingStaysBoundedAfterManyTrims(t *testing.T) {
	state := NewHistoryState(100)
	for i := 0; i < 5000; i++ {
		state.Append(&SystemCell{Text: fmt.Sprintf("line %d", i)})
	}
	if len(state.committedCounts) != len(state.committed) {
		t.Fatalf("counts/committed misaligned: %d vs %d", len(state.committedCounts), len(state.committed))
	}
	if cap(state.committed) > 4096 {
		t.Fatalf("committed backing cap=%d after bounded trims, want < 4096", cap(state.committed))
	}
	if state.LineCount() > 100 {
		t.Fatalf("LineCount=%d exceeds cap 100", state.LineCount())
	}
}
