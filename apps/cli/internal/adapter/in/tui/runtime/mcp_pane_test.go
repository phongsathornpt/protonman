package runtime

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	mcppane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/mcp"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

type stubMCPRegistry struct {
	defs []tool.Definition
}

func (r *stubMCPRegistry) Lookup(string) (tool.Handler, bool) { return nil, false }
func (r *stubMCPRegistry) Definitions() []tool.Definition {
	return append([]tool.Definition(nil), r.defs...)
}

func TestMCPPaneGroupsToolsAndSupportsExpandRefreshAndClose(t *testing.T) {
	reg := &stubMCPRegistry{defs: []tool.Definition{
		{Name: "read", Kind: tool.KindRead, Description: "builtin read"},
		{Name: "mcp.github.create_issue", Kind: tool.KindMCP, Description: "Open a GitHub issue", Mutability: tool.MutabilityMutating},
		{Name: "mcp.github.get_file", Kind: tool.KindMCP, Description: "Fetch file content", Mutability: tool.MutabilityReadOnly},
		{Name: "mcp.github.list_pull_requests", Kind: tool.KindMCP, Description: "List PRs", Mutability: tool.MutabilityReadOnly},
		{Name: "mcp.github.search_code", Kind: tool.KindMCP, Description: "Search repo code", Mutability: tool.MutabilityReadOnly},
		{Name: "mcp.playwright.screenshot", Kind: tool.KindMCP, Description: "Capture page", Mutability: tool.MutabilityReadOnly},
	}}

	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.registry = reg
	m.resize(120, 36)

	_ = m.executeCommand("/mcp")
	if !m.panes.bottom.has(mcpViewID) {
		t.Fatal("expected /mcp to open MCP pane")
	}
	m.reconcileLayout()
	m.primeViewCaches()
	plain := ansi.Strip(m.View().Content)
	for _, want := range []string{
		"MCP servers",
		"2 connected · 5 tools",
		"github",
		"playwright",
		"+1 more",
		"external data",
		"potentially mutating",
	} {
		if !strings.Contains(plain, want) {
			t.Fatalf("/mcp view missing %q:\n%s", want, plain)
		}
	}
	lines := strings.Split(plain, "\n")
	if len(lines) != 36 || !strings.Contains(lines[len(lines)-1], "esc exit") {
		t.Fatalf("expected footer pinned on row 35 of 36 rows (got %d):\n%s", len(lines), lines[len(lines)-1])
	}

	// Enter expands selected server tool list with distinct safety labels.
	pv := m.panes.bottom.top().(*mcpPaneView)
	pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Code: tea.KeyEnter})
	expanded := ansi.Strip(pv.Render(newPaneRenderContext(m)))
	if !strings.Contains(expanded, "create_issue") || !strings.Contains(expanded, "read-only") || !strings.Contains(expanded, "mutating") {
		t.Fatalf("expanded github tools missing safety metadata:\n%s", expanded)
	}
	// Unspecified mutability must stay labeled "potentially mutating".
	reg.defs = append(reg.defs, tool.Definition{Name: "mcp.github.raw_rpc", Kind: tool.KindMCP, Mutability: tool.MutabilityUnspecified})
	pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Text: "r", Code: 'r'})
	expanded = ansi.Strip(pv.Render(newPaneRenderContext(m)))
	if !strings.Contains(expanded, "potentially mutating") {
		t.Fatalf("unspecified tool missing potentially mutating label:\n%s", expanded)
	}
	// Render must not mutate scrollOffset even when clamped.
	pv.scrollOffset = 999
	_ = pv.Render(newPaneRenderContext(m))
	if pv.scrollOffset != 999 {
		t.Fatalf("Render mutated scrollOffset to %d, want 999", pv.scrollOffset)
	}

	// Refresh picks up new registry entries.
	reg.defs = append(reg.defs, tool.Definition{Name: "mcp.docs.search_pages", Kind: tool.KindMCP, Mutability: tool.MutabilityReadOnly})
	pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Text: "r", Code: 'r'})
	if got := len(pv.snapshot.Servers); got != 3 {
		t.Fatalf("servers after refresh = %d, want 3", got)
	}

	// Escape closes.
	res := pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Code: tea.KeyEscape})
	if res.action.kind != paneActionClose || res.action.paneID != mcpViewID {
		t.Fatalf("escape action = %+v, want close %q", res.action, mcpViewID)
	}
}

func TestMCPPaneEmptyStateAndNarrowWidth(t *testing.T) {
	m := newBubbleModel(context.Background(), nil, &stubMCPRegistry{}, nil, nil, newPermissionBridge(), "/tmp/proton")
	m.resize(60, 24)
	_ = m.executeCommand("/mcp")
	m.reconcileLayout()
	m.primeViewCaches()
	plain := ansi.Strip(m.View().Content)
	if !strings.Contains(plain, "No MCP servers connected in this session.") {
		t.Fatalf("expected honest empty state:\n%s", plain)
	}
	assertLinesWithinWidth(t, "mcp narrow", m.View().Content, 60)

	pv := &mcpPaneView{snapshot: mcppane.Snapshot{Servers: []mcppane.Server{{Name: "a"}, {Name: "b"}}}, selected: 99}
	_ = pv.Render(paneRenderContext{width: 120, height: 36})
	if pv.selected != 99 {
		t.Fatalf("Render mutated selected to %d, want 99", pv.selected)
	}
}

func TestMCPPaneAddAndDeletePersistsViaIntegrationsPort(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	attachTestApplication(t, m)
	m.resize(120, 36)
	m.openMCPPane()

	pv := m.panes.bottom.top().(*mcpPaneView)
	ctx := newPaneRenderContext(m)
	pv.HandlePaneKey(ctx, tea.KeyPressMsg{Text: "a", Code: 'a'})
	for _, r := range "docs npx -y mcp-docs" {
		pv.HandlePaneKey(ctx, tea.KeyPressMsg{Text: string(r), Code: r})
	}
	pv.HandlePaneKey(ctx, tea.KeyPressMsg{Code: tea.KeyEnter})
	if pv.errorNote != "" {
		t.Fatalf("unexpected add error: %s", pv.errorNote)
	}
	if len(pv.snapshot.Servers) != 1 || pv.snapshot.Servers[0].Name != "docs" || pv.snapshot.Servers[0].Status != "saved" {
		t.Fatalf("saved servers = %+v, want [docs saved]", pv.snapshot.Servers)
	}

	pv.HandlePaneKey(ctx, tea.KeyPressMsg{Text: "d", Code: 'd'})
	if pv.errorNote != "" {
		t.Fatalf("unexpected delete error: %s", pv.errorNote)
	}
	if len(pv.snapshot.Servers) != 0 {
		t.Fatalf("expected 0 servers after delete, got %+v", pv.snapshot.Servers)
	}
}
