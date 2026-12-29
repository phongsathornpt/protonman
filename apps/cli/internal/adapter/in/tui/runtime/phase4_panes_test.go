package runtime

import (
	"errors"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/paneutil"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	questiontool "github.com/phongsathornpt/protonman/apps/cli/internal/core/question"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
)

func TestAgentsPaneMessageSentErrorSurfaces(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(100, 30)
	pv := &agentsPaneView{
		sendMessage: func(id, text string) tea.Cmd {
			return func() tea.Msg { return agentMessageSentMsg{id: id, err: errors.New("agent stopped")} }
		},
	}
	m.panes.bottom.push(pv)
	m.agentSnapshot = []agent.AgentStatus{{ID: "agi-1", Profile: agent.ProfileAgility, State: agent.StateRunning}}
	ctx := newPaneRenderContext(m)
	pv.HandlePaneKey(ctx, tea.KeyPressMsg{Text: "m", Code: 'm'})
	for _, r := range "ping" {
		pv.HandlePaneKey(ctx, tea.KeyPressMsg{Text: string(r), Code: r})
	}
	res := pv.HandlePaneKey(ctx, tea.KeyPressMsg{Code: tea.KeyEnter})
	if res.cmd == nil {
		t.Fatal("expected sendMessage cmd")
	}
	m.Update(res.cmd())
	if !strings.Contains(pv.statusNote, "agent stopped") {
		t.Fatalf("statusNote = %q, want agent stopped", pv.statusNote)
	}
	if !strings.Contains(plainTranscript(m), "agent stopped") {
		t.Fatalf("transcript missing send agent message error:\n%s", plainTranscript(m))
	}
}

func TestSessionResumeShortcutsAndLowConcurrencyPanes(t *testing.T) {
	now := time.Now()
	items := []sessionListItem{
		{summary: app.SessionSummary{ID: "s1", Title: "Alpha task", UpdatedAt: now}},
		{summary: app.SessionSummary{ID: "s2", Title: "Beta task", UpdatedAt: now.Add(-time.Minute)}},
	}
	listItems := []list.Item{items[0], items[1]}
	picker := paneutil.NewMinimalList(listItems, paneutil.NoopDelegate{}, 80, 7)
	sv := &sessionResumePaneView{picker: picker, items: items, initialized: true}
	ctx := paneRenderContext{width: 100, height: 30}

	sv.HandlePaneKey(ctx, tea.KeyPressMsg{Text: "/", Code: '/'})
	sv.HandlePanePaste(ctx, tea.PasteMsg{Content: "Beta\n"})
	if sv.picker.FilterValue() != "Beta" || !sv.picker.SettingFilter() {
		t.Fatalf("session filter paste got value=%q setting=%v", sv.picker.FilterValue(), sv.picker.SettingFilter())
	}
	// Exit filter typing -> FilterApplied; first esc clears filter, q closes when unfiltered.
	sv.HandlePaneKey(ctx, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !sv.picker.IsFiltered() {
		t.Fatal("expected filter applied after enter")
	}
	res := sv.HandlePaneKey(ctx, tea.KeyPressMsg{Code: tea.KeyEscape})
	if res.action.kind == paneActionClose || sv.picker.IsFiltered() {
		t.Fatalf("esc should clear filter first: action=%+v filtered=%v", res.action, sv.picker.IsFiltered())
	}
	res = sv.HandlePaneKey(ctx, tea.KeyPressMsg{Text: "q", Code: 'q'})
	if res.action.kind != paneActionClose || res.action.paneID != sessionResumeViewID {
		t.Fatalf("q on unfiltered session resume got %+v, want close", res.action)
	}

	lv := &lowConcurrencyPaneView{index: 0, effective: true, modelID: "gpt-test"}
	lv.HandlePaneKey(ctx, tea.KeyPressMsg{Code: tea.KeyDown})
	res = lv.HandlePaneKey(ctx, tea.KeyPressMsg{Code: tea.KeyEnter})
	if res.action.kind != paneActionSetLowConcurrency || res.action.lowConcurrency != modelconfig.LowConcurrencySetting(1) {
		t.Fatalf("lowConcurrency apply got %+v", res.action)
	}
	if res = lv.HandlePaneKey(ctx, tea.KeyPressMsg{Text: "q", Code: 'q'}); res.action.kind != paneActionClose {
		t.Fatalf("lowConcurrency q got %+v, want close", res.action)
	}

	sh := &shortcutsPaneView{}
	compact := ansi.Strip(sh.Render(paneRenderContext{width: 80, height: 20}))
	full := ansi.Strip(sh.Render(paneRenderContext{width: 100, height: 32, subagentsEnabled: true}))
	if !strings.Contains(compact, "Shortcuts") || !strings.Contains(full, "pgup/pgdn") {
		t.Fatalf("shortcuts render missing expected rows:\ncompact=%s\nfull=%s", compact, full)
	}
	if res = sh.HandlePaneKey(ctx, tea.KeyPressMsg{Text: "?", Code: '?'}); res.action.kind != paneActionClose {
		t.Fatalf("shortcuts ? got %+v, want close", res.action)
	}
}

func TestPasteIsolationLeavesComposerUntouched(t *testing.T) {
	const original = "keep composer draft"
	cases := []struct {
		name  string
		setup func(*bubbleModel) bottomPaneView
		check func(*testing.T, bottomPaneView)
	}{
		{
			name: "question write-in",
			setup: func(*bubbleModel) bottomPaneView {
				return &questionPaneView{
					items:       []questiontool.QuestionItem{{Question: "Why?", Options: []string{"A"}}},
					index:       1,
					writeInMode: true,
				}
			},
			check: func(t *testing.T, v bottomPaneView) {
				if got := v.(*questionPaneView).writeInText; got != "pasted text" {
					t.Fatalf("writeInText = %q", got)
				}
			},
		},
		{
			name:  "mcp add draft",
			setup: func(*bubbleModel) bottomPaneView { return &mcpPaneView{adding: true} },
			check: func(t *testing.T, v bottomPaneView) {
				if got := v.(*mcpPaneView).addDraft; got != "pasted text" {
					t.Fatalf("mcp addDraft = %q", got)
				}
			},
		},
		{
			name:  "rules add draft",
			setup: func(*bubbleModel) bottomPaneView { return &permissionRulesPaneView{adding: true} },
			check: func(t *testing.T, v bottomPaneView) {
				if got := v.(*permissionRulesPaneView).addDraft; got != "pasted text" {
					t.Fatalf("rules addDraft = %q", got)
				}
			},
		},
		{
			name:  "diff comment draft",
			setup: func(*bubbleModel) bottomPaneView { return &diffPaneView{commenting: true} },
			check: func(t *testing.T, v bottomPaneView) {
				if got := v.(*diffPaneView).commentDraft; got != "pasted text" {
					t.Fatalf("diff commentDraft = %q", got)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
			m.resize(100, 30)
			m.panes.bottom.prompt().SetValue(original)
			pv := tc.setup(m)
			m.panes.bottom.push(pv)
			m.Update(tea.PasteMsg{Content: "pasted\ntext"})
			tc.check(t, pv)
			if got := m.panes.bottom.prompt().Value(); got != original {
				t.Fatalf("composer was modified by %s paste: got %q, want %q", tc.name, got, original)
			}
		})
	}
}
