package runtime

import (
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	contextpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/context"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/skill"
)

func TestContextPaneCommandTogglesAndRendersUsageGrid(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.activeModel = "claude-sonnet-4"
	m.activeProvider = "protonman"
	m.skills = skill.NewRegistry(skill.Skill{Name: "golang-code-style", Description: "Go rules", Scope: skill.ScopeUser})
	_ = m.skills.Activate("golang-code-style")
	m.appendUser(strings.Repeat("explain architecture ", 10))
	m.appendAssistant(strings.Repeat("here is the clean layered summary ", 20))
	m.appendToolCall(tool.Call{ID: "c1", Name: "read", Arguments: json.RawMessage(`{"path":"go.mod"}`)})
	m.appendToolResult(tool.Result{CallID: "c1", ToolName: "read", Output: strings.Repeat("module protonman\n", 15)}, nil)
	m.resize(120, 36)

	_ = m.executeCommand("/context")
	if !m.panes.bottom.has(contextViewID) {
		t.Fatal("expected /context to open context pane")
	}

	m.reconcileLayout()
	m.primeViewCaches()
	plain := ansi.Strip(m.View().Content)
	for _, want := range []string{
		"Context Usage",
		"Estimated usage",
		"User messages:",
		"Agent responses:",
		"Tool calls:",
		"System context · auto-loaded",
		"Related: /model · /skills · /todo · /clear",
		"1 active",
	} {
		if !strings.Contains(plain, want) {
			t.Fatalf("/context view missing %q:\n%s", want, plain)
		}
	}

	// Narrow width fallback must not overflow.
	m.resize(60, 24)
	m.primeViewCaches()
	assertLinesWithinWidth(t, "context narrow", m.View().Content, 60)

	// Escape closes the pane.
	res := m.panes.bottom.top().(*contextPaneView).HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Code: tea.KeyEscape})
	if res.action.kind != paneActionClose || res.action.paneID != contextViewID {
		t.Fatalf("escape action = %+v, want close %q", res.action, contextViewID)
	}

	// Second /context toggles off.
	_ = m.executeCommand("/context")
	if m.panes.bottom.has(contextViewID) {
		t.Fatal("expected second /context to close context pane")
	}
}

func TestContextGridAllocationsStayWithinGridCapacity(t *testing.T) {
	u, a, tl := contextpane.GridAllocations(contextpane.Snapshot{
		WindowTokens:    1000,
		UserTokens:      800,
		AssistantTokens: 700,
		ToolTokens:      500,
	})
	if sum := u + a + tl; sum != contextpane.GridCells {
		t.Fatalf("overflow allocations = (%d,%d,%d) sum=%d, want %d", u, a, tl, sum, contextpane.GridCells)
	}

	u, a, tl = contextpane.GridAllocations(contextpane.Snapshot{WindowTokens: 0, UserTokens: 100})
	if u != 0 || a != 0 || tl != 0 {
		t.Fatalf("unknown window allocations = (%d,%d,%d), want all zero", u, a, tl)
	}
}

func TestContextPaneRenderDoesNotMutateScrollOffset(t *testing.T) {
	pv := &contextPaneView{
		snapshot:     contextpane.Snapshot{ModelLabel: "m", WindowTokens: 200000, SystemItems: []string{"AGENTS.md"}},
		scrollOffset: 999,
	}
	_ = pv.Render(paneRenderContext{width: 120, height: 36})
	if pv.scrollOffset != 999 {
		t.Fatalf("Render mutated scrollOffset to %d, want 999", pv.scrollOffset)
	}
}
