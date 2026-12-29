package history

import (
	"fmt"
	"strings"
	"testing"

	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
)

func totalRenders(cells []*countingCell) int {
	total := 0
	for _, c := range cells {
		total += c.renders
	}
	return total
}

// A single append after a warm cache must render only the new cell, once,
// and not re-render any previously committed scrollback.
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
	if extra.renders != 1 {
		t.Fatalf("new cell rendered %d times, want 1", extra.renders)
	}
}

func tailTestState() *HistoryState {
	state := NewHistoryState(1000)
	for i := 0; i < 12; i++ {
		state.Append(&UserCell{Text: fmt.Sprintf("question %d with enough words to wrap across a couple of lines", i)})
		state.Append(&AssistantCell{Text: fmt.Sprintf("answer %d with **markdown** and `code`\nsecond line", i)})
	}
	state.Append(&ToolCell{Name: "read", ToolKind: tool.KindRead, Target: "a.go"})
	state.Append(&ToolCell{Name: "read", ToolKind: tool.KindRead, Target: "b.go"})
	state.Append(&SystemCell{Text: "tail system"})
	state.AppendAssistantDelta(strings.Repeat("live streamed **answer** line\n", 6))
	return state
}

func TestRenderTailContentMatchesFullSuffixAtMainWidth(t *testing.T) {
	for _, maxLines := range []int{1, 2, 3, 5, 9, 17, 50, 500} {
		state := tailTestState()
		state.SetWidth(64)
		got, truncated := state.RenderTailContentAt(64, maxLines)
		full := state.RenderLines()
		want := strings.Join(full, "\n")
		wantTruncated := false
		if len(full) > maxLines {
			want = strings.Join(full[len(full)-maxLines:], "\n")
			wantTruncated = true
		}
		if truncated != wantTruncated {
			t.Fatalf("maxLines=%d truncated=%v, want %v", maxLines, truncated, wantTruncated)
		}
		if got != want {
			t.Fatalf("maxLines=%d tail mismatch\n got: %q\nwant: %q", maxLines, got, want)
		}
	}
}

func TestRenderTailContentMatchesFullSuffixWithRoutineGroupsAndEmptyCells(t *testing.T) {
	build := func() *HistoryState {
		state := NewHistoryState(1000)
		state.Append(&SystemCell{Text: "first"})
		for i := 0; i < 4; i++ {
			state.Append(&ToolCell{Name: "read", ToolKind: tool.KindRead, Target: fmt.Sprintf("%d.go", i)})
		}
		state.Append(&SystemCell{Text: "middle"})
		state.Append(&ToolCell{Name: "grep", ToolKind: tool.KindGrep, Target: "pattern"})
		state.Append(&AssistantCell{Text: "tail answer\nwith lines"})
		return state
	}
	full := build().RenderLines()
	for _, maxLines := range []int{1, 2, 3, 4, 5, 8, len(full)} {
		state := build()
		got, truncated := state.RenderTailContentAt(state.renderWidth, maxLines)
		wantLines := full
		wantTruncated := false
		if len(full) > maxLines {
			wantLines = full[len(full)-maxLines:]
			wantTruncated = true
		}
		if truncated != wantTruncated {
			t.Fatalf("maxLines=%d truncated=%v, want %v", maxLines, truncated, wantTruncated)
		}
		if want := strings.Join(wantLines, "\n"); got != want {
			t.Fatalf("maxLines=%d tail mismatch\n got: %q\nwant: %q", maxLines, got, want)
		}
	}
}

func TestTailRenderMatchesFullSuffixAcrossCachedRequests(t *testing.T) {
	build := func() *HistoryState {
		state := NewHistoryState(1000)
		state.Append(&UserCell{Text: "question with enough words to wrap across lines at narrow widths"})
		state.Append(&AssistantCell{Text: "answer with **markdown** and `code`\nsecond line"})
		state.Append(&ToolCell{Name: "read", ToolKind: tool.KindRead, Target: "a.go"})
		state.Append(&ToolCell{Name: "read", ToolKind: tool.KindRead, Target: "b.go"})
		state.Append(&ToolCell{Name: "read", ToolKind: tool.KindRead, Target: "c.go"})
		state.Append(zeroLineCell{})
		state.Append(&SystemCell{Text: "middle"})
		state.Append(&ToolCell{Name: "grep", ToolKind: tool.KindGrep, Target: "pattern"})
		state.Append(&ToolCell{Name: "grep", ToolKind: tool.KindGrep, Target: "other"})
		state.AppendAssistantDelta(strings.Repeat("streamed **tail** line with details\n", 4))
		return state
	}
	for _, width := range []int{80, 41} {
		fullState := build()
		fullState.SetWidth(width)
		full := fullState.RenderLines()
		state := build()
		state.SetWidth(width)
		requests := []int{3, 1, 5, len(full) + 2, len(full), len(full) - 1, 2, 7, 4, 9, 6, len(full) + 1, 1}
		for _, maxLines := range requests {
			got, truncated := state.RenderTailContentAt(width, maxLines)
			wantLines := full
			wantTruncated := false
			if len(full) > maxLines {
				wantLines = full[len(full)-maxLines:]
				wantTruncated = true
			}
			if truncated != wantTruncated || got != strings.Join(wantLines, "\n") {
				t.Fatalf("width=%d maxLines=%d mismatch\n got (%q, %v)\nwant (%q, %v)",
					width, maxLines, got, truncated, strings.Join(wantLines, "\n"), wantTruncated)
			}
		}
	}
}

func TestTailRenderAfterWidthChangeAvoidsFullCommittedCacheBuild(t *testing.T) {
	state := NewHistoryState(1000)
	cells := make([]*countingCell, 60)
	for i := range cells {
		cells[i] = &countingCell{text: fmt.Sprintf("cell-%02d", i)}
		state.Append(cells[i])
	}
	_ = state.RenderContent()
	state.SetWidth(48)
	before := make([]int, len(cells))
	for i, cell := range cells {
		before[i] = cell.renders
	}

	tail, truncated := state.RenderTailContent(5)
	want := "cell-57\n\ncell-58\n\ncell-59"
	if !truncated || tail != want {
		t.Fatalf("tail=(%q, %v), want (%q, true)", tail, truncated, want)
	}
	if state.cacheValid {
		t.Fatal("tail render built the full committed cache after a width change")
	}
	if state.committedLinesValid {
		t.Fatal("tail render computed the full committed line total")
	}
	rendered := 0
	rendersAfterTail := 0
	for i, cell := range cells {
		if cell.renders > before[i] {
			rendered++
		}
		rendersAfterTail += cell.renders
	}
	if rendered > 3 {
		t.Fatalf("tail render touched %d cells, want at most the 3 newest", rendered)
	}
	if tail2, truncated2 := state.RenderTailContent(5); tail2 != want || !truncated2 {
		t.Fatalf("cached tail=(%q, %v), want (%q, true)", tail2, truncated2, want)
	}
	totalRenders := 0
	for _, cell := range cells {
		totalRenders += cell.renders
	}
	if totalRenders != rendersAfterTail {
		t.Fatalf("second tail render re-rendered committed cells: before=%d after=%d", rendersAfterTail, totalRenders)
	}
}

func TestTailRenderUsesWarmCommittedCacheWithoutRerendering(t *testing.T) {
	state := NewHistoryState(1000)
	cells := make([]*countingCell, 30)
	for i := range cells {
		cells[i] = &countingCell{text: fmt.Sprintf("cell-%02d", i)}
		state.Append(cells[i])
	}
	_ = state.RenderContent()
	before := totalRenders(cells)

	tail, truncated := state.RenderTailContent(5)
	want := "cell-27\n\ncell-28\n\ncell-29"
	if !truncated || tail != want {
		t.Fatalf("tail=(%q, %v), want (%q, true)", tail, truncated, want)
	}
	tail, truncated = state.RenderTailContent(3)
	want = "cell-28\n\ncell-29"
	if !truncated || tail != want {
		t.Fatalf("tail=(%q, %v), want (%q, true)", tail, truncated, want)
	}
	if delta := totalRenders(cells) - before; delta != 0 {
		t.Fatalf("tail render re-rendered warm committed cache %d times, want 0", delta)
	}
}

func TestTailRenderReusesCacheAcrossMaxLinesAndActiveDeltas(t *testing.T) {
	state := tailTestState()
	state.SetWidth(64)
	type tailResult struct {
		content   string
		truncated bool
	}
	collected := make(map[int]tailResult)
	for _, maxLines := range []int{5, 12, 5, 40} {
		got, truncated := state.RenderTailContent(maxLines)
		collected[maxLines] = tailResult{content: got, truncated: truncated}
	}
	fullBefore := state.RenderLines()
	for maxLines, got := range collected {
		wantLines := fullBefore
		wantTruncated := false
		if len(wantLines) > maxLines {
			wantLines = wantLines[len(wantLines)-maxLines:]
			wantTruncated = true
		}
		if got.truncated != wantTruncated || got.content != strings.Join(wantLines, "\n") {
			t.Fatalf("maxLines=%d tail mismatch: got (%q, %v), want (%q, %v)",
				maxLines, got.content, got.truncated, strings.Join(wantLines, "\n"), wantTruncated)
		}
	}

	state.AppendAssistantDelta("brand new live line\n")
	tail, truncated := state.RenderTailContent(17)
	fullAfter := state.RenderLines()
	want := strings.Join(fullAfter[len(fullAfter)-17:], "\n")
	if !truncated || tail != want {
		t.Fatalf("tail after active delta mismatch\n got: %q\nwant: %q", tail, want)
	}
}

func TestTailRenderInvalidatesOnCommittedMutation(t *testing.T) {
	state := NewHistoryState(1000)
	state.Append(&SystemCell{Text: "first"})
	state.Append(&ToolCell{CallID: "call-1", Name: "read", ToolKind: tool.KindRead, Target: "a.go", Running: true})
	_ = state.RenderContent()
	before, _ := state.RenderTailContent(100)
	state.CompleteToolCall("call-1", "read", &ToolCell{
		CallID: "call-1", Name: "read", ToolKind: tool.KindRead, Target: "a.go", Summary: "42 lines",
	})
	after, truncated := state.RenderTailContent(100)
	full := strings.Join(state.RenderLines(), "\n")
	if truncated || after != full {
		t.Fatalf("tail after mutation did not match full render\n got: %q\nwant: %q", after, full)
	}
	if after == before {
		t.Fatal("tail render reused stale committed content after in-place completion")
	}
}

type zeroLineCell struct{}

func (zeroLineCell) Kind() HistoryCellKind    { return HistoryCellSystem }
func (zeroLineCell) RenderWidth(int) []string { return nil }
func (zeroLineCell) RawLines() []string       { return nil }
func (zeroLineCell) LineCount() int           { return 0 }

func TestRenderTailContentMatchesFullSuffixWithEmptyLeadingCell(t *testing.T) {
	build := func() *HistoryState {
		state := NewHistoryState(1000)
		state.Append(zeroLineCell{})
		state.Append(&SystemCell{Text: "after empty"})
		state.Append(&SystemCell{Text: "tail"})
		return state
	}
	full := build().RenderLines()
	for maxLines := 1; maxLines <= len(full)+1; maxLines++ {
		state := build()
		got, truncated := state.RenderTailContent(maxLines)
		wantLines := full
		wantTruncated := false
		if len(full) > maxLines {
			wantLines = full[len(full)-maxLines:]
			wantTruncated = true
		}
		if truncated != wantTruncated || got != strings.Join(wantLines, "\n") {
			t.Fatalf("maxLines=%d tail=(%q, %v), want (%q, %v)",
				maxLines, got, truncated, strings.Join(wantLines, "\n"), wantTruncated)
		}
	}
}

func TestSetWidthDefersCommittedRenderUntilNeeded(t *testing.T) {
	build := func() *HistoryState {
		state := NewHistoryState(1000)
		for i := 0; i < 8; i++ {
			state.Append(&UserCell{Text: fmt.Sprintf("question %d with enough words to wrap at narrow widths", i)})
			state.Append(&AssistantCell{Text: fmt.Sprintf("answer %d with **markdown** and `code` and a longer line", i)})
		}
		state.Append(&ToolCell{Name: "read", ToolKind: tool.KindRead, Target: "a.go"})
		state.Append(&ToolCell{Name: "read", ToolKind: tool.KindRead, Target: "b.go"})
		return state
	}
	lazy := build()
	_ = lazy.RenderContent()
	lazy.SetWidth(42)
	if lazy.committedLinesValid {
		t.Fatal("SetWidth eagerly rebuilt the committed line total")
	}
	fresh := build()
	fresh.SetWidth(42)
	if got, want := lazy.LineCount(), fresh.LineCount(); got != want {
		t.Fatalf("LineCount after lazy resize = %d, want %d", got, want)
	}
	if !lazy.committedLinesValid {
		t.Fatal("LineCount did not establish a valid committed line total")
	}
	if got, want := lazy.RenderContent(), fresh.RenderContent(); got != want {
		t.Fatalf("render after lazy resize mismatch\n got: %q\nwant: %q", got, want)
	}
}

func TestAppendAfterTrimRendersNewCellOnce(t *testing.T) {
	state := NewHistoryState(10)
	for i := 0; i < 10; i++ {
		state.Append(&countingCell{text: fmt.Sprintf("cell-%d", i)})
	}
	_ = state.RenderContent()
	state.Append(&countingCell{text: "overflow"}) // trims the oldest cell
	survivors := state.Committed()
	renderCount := func() int {
		total := 0
		for _, cell := range survivors {
			if counted, ok := cell.(*countingCell); ok {
				total += counted.renders
			}
		}
		return total
	}
	survivorRenders := renderCount()
	next := &countingCell{text: "next"}
	state.Append(next)
	got := state.RenderContent()
	if !strings.Contains(got, "next") || !strings.Contains(got, "overflow") {
		t.Fatalf("render after trim/append missing content: %q", got)
	}
	if next.renders != 1 {
		t.Fatalf("new cell rendered %d times after trim, want 1", next.renders)
	}
	if delta := renderCount() - survivorRenders; delta != 0 {
		t.Fatalf("append after trim re-rendered surviving cells %d times, want 0", delta)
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

func TestCompleteToolCallSkipsEagerRebuildForNonRoutineCells(t *testing.T) {
	state := NewHistoryState(1000)
	state.Append(&ExecCell{CallID: "exec-1", Name: "bash", Command: "echo 1", Running: true})
	state.Append(&ExecCell{CallID: "exec-2", Name: "bash", Command: "echo 2", Running: true})
	trailing := make([]*countingCell, 20)
	for i := range trailing {
		trailing[i] = &countingCell{text: fmt.Sprintf("after-%d", i)}
		state.Append(trailing[i])
	}
	_ = state.RenderContent()
	before := totalRenders(trailing)

	state.CompleteToolCall("exec-1", "bash", &ExecCell{CallID: "exec-1", Name: "bash", Command: "echo 1", Stdout: "1\n"})
	state.CompleteToolCall("exec-2", "bash", &ExecCell{CallID: "exec-2", Name: "bash", Command: "echo 2", Stdout: "2\n"})
	if !state.committedLinesValid {
		t.Fatal("expected committedLinesValid to stay true for non-routine completions")
	}
	if delta := totalRenders(trailing) - before; delta != 0 {
		t.Fatalf("CompleteToolCall eagerly re-rendered trailing cells %d times, want 0", delta)
	}
	_ = state.RenderContent()
	if got := state.LineCount(); got <= 0 {
		t.Fatalf("expected positive LineCount, got %d", got)
	}
}

func TestCompleteToolCallRebuildsRoutineGroupSafely(t *testing.T) {
	state := NewHistoryState(1000)
	state.Append(&ToolCell{Name: "read", ToolKind: tool.KindRead, Target: "a.go"})
	state.Append(&ToolCell{CallID: "read-2", Name: "read", ToolKind: tool.KindRead, Target: "b.go", Running: true})
	state.Append(&SystemCell{Text: "tail"})
	_ = state.RenderContent()

	state.CompleteToolCall("read-2", "read", &ToolCell{CallID: "read-2", Name: "read", ToolKind: tool.KindRead, Target: "b.go"})

	fresh := NewHistoryState(1000)
	for _, cell := range state.Committed() {
		fresh.Append(cell)
	}
	if got, want := state.RenderContent(), fresh.RenderContent(); got != want {
		t.Fatalf("routine group completion render mismatch\ngot:  %q\nwant: %q", got, want)
	}
	if got, want := state.LineCount(), fresh.LineCount(); got != want {
		t.Fatalf("routine group completion LineCount=%d, want %d", got, want)
	}
}

func TestRenderTailContentAtAlternateWidthAvoidsFullAltRender(t *testing.T) {
	state := NewHistoryState(1000)
	state.SetWidth(80)
	cells := make([]*countingCell, 40)
	for i := range cells {
		cells[i] = &countingCell{text: fmt.Sprintf("cell-%02d", i)}
		state.Append(cells[i])
	}
	_ = state.RenderContent()
	before := make([]int, len(cells))
	for i, c := range cells {
		before[i] = c.renders
	}

	got, truncated := state.RenderTailContentAt(76, 5)
	if !truncated || got != "cell-37\n\ncell-38\n\ncell-39" {
		t.Fatalf("alt-width tail=(%q, %v), want (%q, true)", got, truncated, "cell-37\n\ncell-38\n\ncell-39")
	}
	if state.altRenderValid {
		t.Fatal("tail render at alternate width built full altRender cache")
	}
	rendered := 0
	for i, c := range cells {
		if c.renders > before[i] {
			rendered++
		}
	}
	if rendered > 3 {
		t.Fatalf("alt-width tail render touched %d cells, want at most 3", rendered)
	}

	afterFirst := totalRenders(cells)
	got2, truncated2 := state.RenderTailContentAt(76, 5)
	if !truncated2 || got2 != got {
		t.Fatalf("second alt-width tail=(%q, %v), want (%q, true)", got2, truncated2, got)
	}
	if totalRenders(cells) != afterFirst {
		t.Fatal("second alt-width tail render did not hit tailRender cache")
	}
}

func TestUpdateAgentRunSkipsInvalidationWhenUnchanged(t *testing.T) {
	state := NewHistoryState(1000)
	run := &AgentRunCell{AgentID: "a1", Profile: agent.ProfileStrength, Task: "work", State: agent.StateRunning, Activity: "searching"}
	state.Append(run)
	trailing := &countingCell{text: "after"}
	state.Append(trailing)
	_ = state.RenderContent()
	rev, _ := state.Revisions()
	before := trailing.renders

	if !state.UpdateAgentRun("a1", func(*AgentRunCell) bool { return false }) {
		t.Fatal("expected agent run to be found")
	}
	revAfter, _ := state.Revisions()
	if revAfter != rev {
		t.Fatalf("unchanged UpdateAgentRun bumped committedRevision from %d to %d", rev, revAfter)
	}
	_ = state.RenderContent()
	if trailing.renders != before {
		t.Fatalf("unchanged UpdateAgentRun re-rendered trailing cell")
	}

	if !state.UpdateAgentRun("a1", func(c *AgentRunCell) bool {
		c.Activity = "editing"
		return true
	}) {
		t.Fatal("expected agent run to be found")
	}
	revChanged, _ := state.Revisions()
	if revChanged <= rev {
		t.Fatalf("changed UpdateAgentRun did not bump committedRevision")
	}
}

func TestRetryPatchCellCompactsMultipleRecoveryReads(t *testing.T) {
	state := NewHistoryState(1000)
	patch := &PatchCell{CallID: "p1", Name: "edit", Paths: []string{"a.go"}, Retrying: true, Attempts: 1}
	state.Append(patch)
	state.Append(&ToolCell{Name: "read", ToolKind: tool.KindRead, Target: "a.go"})
	state.Append(&SystemCell{Text: "keep-me"})
	state.Append(&ToolCell{Name: "read", ToolKind: tool.KindRead, Target: "a.go"})
	state.Append(&ToolCell{Name: "read", ToolKind: tool.KindRead, Target: "b.go"})

	retried, ok := state.RetryPatchCell("p2", "edit", []string{"a.go"})
	if !ok || retried != patch || patch.Attempts != 2 || patch.CallID != "p2" {
		t.Fatalf("RetryPatchCell=(%v, %v), attempts=%d callID=%q", retried, ok, patch.Attempts, patch.CallID)
	}
	committed := state.Committed()
	if len(committed) != 3 {
		t.Fatalf("committed len=%d, want 3 (patch, keep-me, read b.go)", len(committed))
	}
	if _, ok := committed[1].(*SystemCell); !ok {
		t.Fatalf("committed[1] = %T, want *SystemCell", committed[1])
	}
	if tc, ok := committed[2].(*ToolCell); !ok || tc.Target != "b.go" {
		t.Fatalf("committed[2] = %#v, want read b.go", committed[2])
	}
	if len(state.committedCounts) != len(committed) {
		t.Fatalf("committedCounts len=%d != committed len=%d", len(state.committedCounts), len(committed))
	}
}
