package history

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
)

func TestHistoricalToolCellCompactDisclosure(t *testing.T) {
	cell := &HistoricalToolCell{
		Name:   "bash",
		Status: "completed",
		Text:   "Filesystem        Size    Used   Avail Capacity\n/dev/disk3s1     228Gi   203Gi   413Mi   100%\n",
	}
	collapsed := ansi.Strip(strings.Join(cell.RenderWidth(80), "\n"))
	if !strings.Contains(collapsed, "▶ $ bash · completed") {
		t.Fatalf("collapsed header = %q", collapsed)
	}
	if !strings.Contains(collapsed, "    Filesystem Size Used Avail Capacity") {
		t.Fatalf("collapsed preview missing first line: %q", collapsed)
	}
	if strings.Contains(collapsed, "/dev/disk3s1") {
		t.Fatalf("collapsed cell leaked full output: %q", collapsed)
	}

	cell.ToggleExpanded()
	if !cell.IsExpanded() {
		t.Fatal("cell did not expand after toggle")
	}
	expanded := ansi.Strip(strings.Join(cell.RenderWidth(80), "\n"))
	if !strings.Contains(expanded, "▼ $ bash · completed") {
		t.Fatalf("expanded header = %q", expanded)
	}
	if !strings.Contains(expanded, "    /dev/disk3s1") {
		t.Fatalf("expanded cell missing output: %q", expanded)
	}
	if strings.Contains(expanded, "    Filesystem") == false {
		t.Fatalf("expanded cell missing first line: %q", expanded)
	}
}

func TestHistoricalToolCellExpandsTerminalTabs(t *testing.T) {
	cell := &HistoricalToolCell{
		Name:   "bash",
		Status: "completed",
		Text:   "129G\t/Users/gg\n 36G\t/Users/gg/Library\n",
	}
	collapsed := ansi.Strip(strings.Join(cell.RenderWidth(80), "\n"))
	if !strings.Contains(collapsed, "    129G /Users/gg") {
		t.Fatalf("collapsed preview = %q", collapsed)
	}
	cell.ToggleExpanded()
	expanded := ansi.Strip(strings.Join(cell.RenderWidth(80), "\n"))
	if !strings.Contains(expanded, "    129G    /Users/gg") || !strings.Contains(expanded, "     36G    /Users/gg/Library") {
		t.Fatalf("expanded tab output = %q", expanded)
	}
}

func TestHistoricalToolCellFailureAndNoOutput(t *testing.T) {
	failed := &HistoricalToolCell{
		Name:   "git",
		Status: "failed",
		Text:   "[permission_denied]: no permission prompt is configured",
	}
	rendered := ansi.Strip(strings.Join(failed.RenderWidth(80), "\n"))
	if !strings.Contains(rendered, "⌥ git · failed") || !strings.Contains(rendered, "    [permission_denied]: no permission prompt is configured") {
		t.Fatalf("failed cell = %q", rendered)
	}
	if !failed.CanExpand() {
		t.Fatal("failed cell with error text should be expandable")
	}

	empty := &HistoricalToolCell{Name: "edit", Status: "completed"}
	emptyRendered := ansi.Strip(strings.Join(empty.RenderWidth(80), "\n"))
	if empty.CanExpand() {
		t.Fatal("no-output cell should not be expandable")
	}
	if !strings.Contains(emptyRendered, "+ edit · completed") || !strings.Contains(emptyRendered, "    no output") {
		t.Fatalf("empty cell = %q", emptyRendered)
	}
	if strings.Contains(emptyRendered, "▶") {
		t.Fatalf("empty cell should not show a fold arrow: %q", emptyRendered)
	}
}

func TestHistoricalToolCellASCIIConstraints(t *testing.T) {
	cell := &HistoricalToolCell{
		Name:   "bash",
		Status: "completed",
		Text:   "output",
		Icons:  tuistyle.ASCIIIcons,
	}
	rendered := ansi.Strip(strings.Join(cell.RenderWidth(80), "\n"))
	if !strings.Contains(rendered, "> $ bash · completed") {
		t.Fatalf("ASCII header = %q", rendered)
	}
	if lines := cell.RawLines(); len(lines) < 2 || lines[0] != "bash completed" {
		t.Fatalf("raw lines = %#v", lines)
	}
}

func TestHistoricalToolCellNavigationState(t *testing.T) {
	state := NewHistoryState(100)
	cell := &HistoricalToolCell{Name: "bash", Status: "completed", Text: "output\nsecond line"}
	empty := &HistoricalToolCell{Name: "edit", Status: "completed"}
	state.Append(cell)
	state.Append(empty)

	collapsibles := state.CollapsibleCells()
	if len(collapsibles) != 1 {
		t.Fatalf("collapsible count = %d, want 1", len(collapsibles))
	}
	state.SetHighlightedCell(cell)
	if !cell.Highlighted || empty.Highlighted {
		t.Fatalf("highlight state: tool=%v empty=%v", cell.Highlighted, empty.Highlighted)
	}
	rendered := ansi.Strip(strings.Join(state.RenderLines(), "\n"))
	if !strings.Contains(rendered, "» ▶ $ bash · completed") {
		t.Fatalf("highlighted cell = %q", rendered)
	}
	if got := state.CollapsibleCellAtLine(0); got != cell {
		t.Fatalf("cell at line 0 = %T, want historical tool", got)
	}
}
