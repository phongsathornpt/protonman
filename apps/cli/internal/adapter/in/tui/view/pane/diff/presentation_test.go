package diffpane

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestRenderRowsScrolledPatchMatchesWindow(t *testing.T) {
	var lines []string
	for i := 0; i < 200; i++ {
		lines = append(lines, fmt.Sprintf("+line %03d", i))
	}
	snap := Snapshot{
		Width:        100,
		Height:       24, // maxBodyRows = 8
		ActiveTab:    TabWorkingTree,
		Selected:     0,
		ScrollOffset: 50,
		Files: []FileSummary{
			{Status: "M", Path: "big.go", Additions: 200, Patch: strings.Join(lines, "\n")},
		},
	}

	rows := RenderRows(snap)
	joined := ansi.Strip(strings.Join(rows, "\n"))
	// headerRows = 2 (summary + file), blank separator = 1 -> offset 50 starts at patch line 47.
	if !strings.Contains(joined, "+line 047") {
		t.Fatalf("expected scrolled window to include +line 047, got:\n%s", joined)
	}
	if !strings.Contains(joined, "+line 054") {
		t.Fatalf("expected scrolled window to include +line 054, got:\n%s", joined)
	}
	if strings.Contains(joined, "+line 046") || strings.Contains(joined, "+line 055") {
		t.Fatalf("scrolled window leaked lines outside viewport:\n%s", joined)
	}
}

func TestRenderRowsZeroOffsetIncludesHeaderAndSeparator(t *testing.T) {
	snap := Snapshot{
		Width:        100,
		Height:       24,
		ActiveTab:    TabWorkingTree,
		Selected:     0,
		ScrollOffset: 0,
		Files: []FileSummary{
			{Status: "M", Path: "small.go", Additions: 2, Patch: "@@ -1 +1 @@\n+hello\n+world"},
		},
	}
	rows := RenderRows(snap)
	joined := ansi.Strip(strings.Join(rows, "\n"))
	if !strings.Contains(joined, "small.go") || !strings.Contains(joined, "@@ -1 +1 @@") || !strings.Contains(joined, "+world") {
		t.Fatalf("unexpected top view:\n%s", joined)
	}
}
