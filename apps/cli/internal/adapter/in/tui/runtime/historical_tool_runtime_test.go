package runtime

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	tuihistory "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/history"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
)

func TestLoadInitialMessagesProjectsHistoricalToolsAsCompactDisclosure(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.icons = style.UnicodeIcons
	m.loadInitialMessages([]model.Message{
		{Role: model.RoleUser, Content: "smell disk space, list top ten who use too much dispace"},
		{Role: model.RoleAssistant, Content: "Historical tool bash result:\nFilesystem        Size    Used   Avail\n/dev/disk3s1     228Gi   203Gi   413Mi\n"},
		{Role: model.RoleAssistant, Content: "Historical tool bash result:\n129G\t/Users/gg\n"},
		{Role: model.RoleAssistant, Content: "Historical tool git failed [permission_denied]: no permission prompt is configured"},
		{Role: model.RoleAssistant, Content: "Historical tool edit completed with no text output."},
		{Role: model.RoleAssistant, Content: "normal assistant message"},
	})

	cells := m.historyState.Cells()
	if len(cells) != 6 {
		t.Fatalf("cells = %d, want user + 4 historical tools + assistant: %#v", len(cells), cells)
	}
	for index, want := range []struct {
		name, status, text string
	}{
		{"bash", "completed", "Filesystem        Size    Used   Avail\n/dev/disk3s1     228Gi   203Gi   413Mi\n"},
		{"bash", "completed", "129G\t/Users/gg\n"},
		{"git", "failed", "[permission_denied]: no permission prompt is configured"},
		{"edit", "completed", ""},
	} {
		cell, ok := cells[index+1].(*tuihistory.HistoricalToolCell)
		if !ok {
			t.Fatalf("cell %d = %T, want *HistoricalToolCell", index+1, cells[index+1])
		}
		if cell.Name != want.name || cell.Status != want.status || cell.Text != want.text {
			t.Fatalf("cell %d = %#v, want name=%q status=%q text=%q", index+1, cell, want.name, want.status, want.text)
		}
		if cell.IsExpanded() {
			t.Fatalf("historical cell %d should start collapsed", index+1)
		}
	}
	if _, ok := cells[5].(*tuihistory.AssistantCell); !ok {
		t.Fatalf("normal assistant cell = %T, want *AssistantCell", cells[5])
	}

	rendered := ansi.Strip(m.historyState.RenderContent())
	if !strings.Contains(rendered, "▶ $ bash · completed") || !strings.Contains(rendered, "    Filesystem Size Used Avail") {
		t.Fatalf("collapsed render missing compact disclosure: %q", rendered)
	}
	if strings.Contains(rendered, "/dev/disk3s1") {
		t.Fatalf("collapsed render leaked full historical output: %q", rendered)
	}
	if !strings.Contains(rendered, "git · failed") || !strings.Contains(rendered, "    [permission_denied]") {
		t.Fatalf("failed historical preview missing: %q", rendered)
	}
	if !strings.Contains(rendered, "edit · completed") || !strings.Contains(rendered, "    no output") {
		t.Fatalf("no-output historical row missing: %q", rendered)
	}

	// Escape enters transcript navigation with the expandable historical
	// cells in order; Space toggles the focused (last) expandable row.
	m.resize(80, 24)
	m.Update(testKey(tea.KeyEsc))
	if !m.navMode {
		t.Fatal("escape did not enter transcript navigation")
	}
	collapsibles := m.historyState.CollapsibleCells()
	if len(collapsibles) != 3 {
		t.Fatalf("collapsible cells = %d, want 3 (no-output row is not expandable)", len(collapsibles))
	}
	// Focus starts on the last collapsible (failed git); move up to the
	// second bash result and expand it.
	m.Update(testText("k"))
	m.Update(testText(" "))
	binCell := cells[2].(*tuihistory.HistoricalToolCell)
	if !binCell.IsExpanded() {
		t.Fatal("space did not expand the focused historical tool")
	}
	m.historyState.InvalidateCache()
	expanded := ansi.Strip(m.historyState.RenderContent())
	if !strings.Contains(expanded, "▼ $ bash · completed") || !strings.Contains(expanded, "    129G    /Users/gg") {
		t.Fatalf("expanded historical render missing tab-aligned output: %q", expanded)
	}
}
