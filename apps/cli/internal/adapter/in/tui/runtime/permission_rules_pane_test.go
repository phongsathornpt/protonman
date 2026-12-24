package runtime

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
)

func TestPermissionRulesPaneAddDeleteAndTabs(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	attachTestApplication(t, m)
	m.resize(120, 36)
	m.projectTrusted = false

	_ = m.executeCommand("/permission rules")
	if !m.panes.bottom.has(permissionRulesViewID) {
		t.Fatal("expected /permission rules to open rules pane")
	}

	pv := m.panes.bottom.top().(*permissionRulesPaneView)
	// Add an allow rule via inline input.
	pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Text: "a", Code: 'a'})
	for _, r := range "bash go test ./..." {
		pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Text: string(r), Code: r})
	}
	pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Code: tea.KeyEnter})
	if pv.errorNote != "" {
		t.Fatalf("unexpected error adding rule: %s", pv.errorNote)
	}

	m.requestRelayout()
	m.reconcileLayout()
	m.primeViewCaches()
	plain := ansi.Strip(m.View().Content)
	for _, want := range []string{
		"Permission rules · user",
		"allow (1)",
		"ask (0)",
		"deny (0)",
		"bash",
		"go test ./...",
		"deny › ask › allow",
	} {
		if !strings.Contains(plain, want) {
			t.Fatalf("rules pane missing %q:\n%s", want, plain)
		}
	}
	lines := strings.Split(plain, "\n")
	if len(lines) != 36 || !strings.Contains(lines[len(lines)-1], "esc close") {
		t.Fatalf("expected footer pinned at row 35 of 36 rows (got %d):\n%s", len(lines), lines[len(lines)-1])
	}

	// Switch to deny tab and check empty state.
	pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Code: tea.KeyLeft})
	denyView := ansi.Strip(pv.Render(newPaneRenderContext(m)))
	if !strings.Contains(denyView, "No deny rules configured.") {
		t.Fatalf("expected empty deny tab:\n%s", denyView)
	}

	// Switch back to allow tab, edit the added rule, then delete it.
	pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Code: tea.KeyRight})
	pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Text: "e", Code: 'e'})
	if !pv.adding || pv.editingRule == nil {
		t.Fatal("expected e to enter inline edit mode")
	}
	pv.addDraft = "read go.mod"
	pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Code: tea.KeyEnter})
	if pv.errorNote != "" {
		t.Fatalf("unexpected error editing rule: %s", pv.errorNote)
	}
	rules := m.currentPermissionRules()
	if len(rules) != 1 || rules[0].Tool != permission.ToolRead || rules[0].Pattern != "go.mod" {
		t.Fatalf("rules after edit = %+v, want [allow read go.mod]", rules)
	}

	pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Text: "d", Code: 'd'})
	if got := len(m.currentPermissionRules()); got != 0 {
		t.Fatalf("remaining rules = %d, want 0", got)
	}
	// Narrow width fallback must not overflow.
	m.resize(60, 24)
	m.primeViewCaches()
	assertLinesWithinWidth(t, "permission rules narrow", m.View().Content, 60)
}

func TestPermissionModeRShortcutOpensRulesPane(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.openPermissionModePane()
	mv := m.panes.bottom.top().(*permissionModePaneView)
	res := mv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Text: "r", Code: 'r'})
	if res.action.kind != paneActionOpenPermissionRules {
		t.Fatalf("action = %+v, want paneActionOpenPermissionRules", res.action)
	}
}
