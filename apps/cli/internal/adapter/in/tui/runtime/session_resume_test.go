package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/session"
)

type sessionResumeTestRepo struct {
	summaries []session.Summary
	err       error
	calls     int
}

func (r *sessionResumeTestRepo) Load(context.Context, string) (session.State, bool, error) {
	return session.State{}, false, nil
}

func (r *sessionResumeTestRepo) LatestSession(context.Context, string) (string, session.State, bool, error) {
	return "", session.State{}, false, nil
}

func (r *sessionResumeTestRepo) Save(context.Context, string, session.State) error { return nil }
func (r *sessionResumeTestRepo) Delete(context.Context, string) error              { return nil }
func (r *sessionResumeTestRepo) List(context.Context, string) ([]string, error)    { return nil, nil }

func (r *sessionResumeTestRepo) ListSummaries(context.Context, session.ListOptions) ([]session.Summary, error) {
	r.calls++
	if r.err != nil {
		return nil, r.err
	}
	return append([]session.Summary(nil), r.summaries...), nil
}

func TestSessionResumePaneRendersCompactRowsWithMetaAndCurrentMarker(t *testing.T) {
	now := time.Now()
	repo := &sessionResumeTestRepo{summaries: []session.Summary{
		{
			ID:            "session-secret-old",
			Title:         "Preview fallback",
			WorkspaceName: "Beta",
			UpdatedAt:     now.Add(-2*time.Hour - 5*time.Second),
			MessageCount:  3,
			Preview:       "last user preview",
		},
		{
			ID:            "session-secret-new",
			Title:         "Fix sidebar",
			WorkspaceName: "Protonman",
			UpdatedAt:     now.Add(-10*time.Minute - 5*time.Second),
			AgentProfile:  "strength",
			Preview:       "details",
		},
	}}
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.sessions = app.NewSessions(repo)
	m.sessionID = "session-secret-old"
	m.resize(100, 30)

	m.executeCommand("/resume")
	view, ok := m.panes.bottom.find(sessionResumeViewID).(*sessionResumePaneView)
	if !ok || view == nil {
		t.Fatal("session resume pane did not open")
	}
	if len(view.items) != 2 || view.items[0].summary.ID != "session-secret-new" || view.items[1].summary.ID != "session-secret-old" {
		t.Fatalf("resume items = %+v, want recency order across workspaces", view.items)
	}
	if view.picker.Index() != 1 || !view.items[1].isCurrent {
		t.Fatalf("initial selection = %d current=%v, want current session selected", view.picker.Index(), view.items[1].isCurrent)
	}
	for _, item := range view.items {
		if strings.Contains(item.FilterValue(), "session-secret") {
			t.Fatalf("filter value exposed raw session ID: %q", item.FilterValue())
		}
	}

	rendered := ansi.Strip(view.Render(newPaneRenderContext(m)))
	for _, want := range []string{"Fix sidebar", "Protonman", "10m ago", "strength", "Preview fallback", "Beta", "2h ago", "universal"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("rendered sessions pane missing %q:\n%s", want, rendered)
		}
	}
	lines := strings.Split(rendered, "\n")
	var currentLine string
	for _, line := range lines {
		if strings.Contains(line, "Preview fallback") {
			currentLine = line
			if strings.Contains(line, "session-secret") {
				t.Fatalf("session row leaked raw ID: %q", line)
			}
		}
		if strings.Contains(line, "Fix sidebar") && strings.Contains(line, "session-secret") {
			t.Fatalf("session row leaked raw ID: %q", line)
		}
	}
	if currentLine == "" || !strings.Contains(currentLine, "[current]") {
		t.Fatalf("current session row missing [current] marker: %q\n%s", currentLine, rendered)
	}
	for _, line := range lines {
		if strings.Contains(line, "Fix sidebar") && strings.Contains(line, "[current]") {
			t.Fatalf("non-current row was marked current: %q", line)
		}
	}
	if !strings.Contains(rendered, "session-secret-old ·") {
		t.Fatalf("selected detail status missing selected session ID:\n%s", rendered)
	}
}

func TestSessionResumeLoadFailureShowsInlineErrorAndRetryWithoutTranscript(t *testing.T) {
	repo := &sessionResumeTestRepo{err: errors.New("disk offline")}
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.sessions = app.NewSessions(repo)
	m.sessionID = "current"
	before := plainTranscript(m)

	m.executeCommand("/resume")
	view, ok := m.panes.bottom.find(sessionResumeViewID).(*sessionResumePaneView)
	if !ok || view == nil {
		t.Fatal("session resume pane did not open on error")
	}
	if view.err == "" {
		t.Fatal("expected inline error state")
	}
	if got := plainTranscript(m); got != before {
		t.Fatalf("resume load error appended transcript: before=%q after=%q", before, got)
	}
	rendered := ansi.Strip(view.Render(newPaneRenderContext(m)))
	for _, want := range []string{"Could not load sessions", "disk offline", "retry"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("error pane missing %q:\n%s", want, rendered)
		}
	}

	repo.err = nil
	repo.summaries = []session.Summary{{
		ID: "recovered", Title: "Back online", WorkspaceName: "Protonman", UpdatedAt: time.Now(), AgentProfile: "universal",
	}}
	res := view.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Text: "r", Code: 'r'})
	if !res.handled || res.action.kind != paneActionReloadSessions {
		t.Fatalf("retry key result = %+v, want reload action", res)
	}
	_ = m.applyPaneAction(res.action)
	if view.err != "" || len(view.items) != 1 || view.items[0].summary.ID != "recovered" {
		t.Fatalf("retry did not reload sessions: err=%q items=%+v", view.err, view.items)
	}
	if got := plainTranscript(m); got != before {
		t.Fatalf("retry appended transcript: before=%q after=%q", before, got)
	}
	reloaded := ansi.Strip(view.Render(newPaneRenderContext(m)))
	if !strings.Contains(reloaded, "Back online") {
		t.Fatalf("reloaded pane missing session:\n%s", reloaded)
	}
}

func TestSessionResumeNoSessionsShowsEmptyPaneWithoutTranscriptNotice(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.sessions = app.NewMemorySessions()
	before := plainTranscript(m)

	m.executeCommand("/resume")
	view, ok := m.panes.bottom.find(sessionResumeViewID).(*sessionResumePaneView)
	if !ok || view == nil {
		t.Fatal("session resume pane did not open when there are no sessions")
	}
	if got := plainTranscript(m); got != before {
		t.Fatalf("empty /resume appended transcript: before=%q after=%q", before, got)
	}
	rendered := ansi.Strip(view.Render(newPaneRenderContext(m)))
	if !strings.Contains(rendered, "No sessions found.") {
		t.Fatalf("empty pane missing message:\n%s", rendered)
	}
	res := view.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Text: "q", Code: 'q'})
	if res.action.kind != paneActionClose {
		t.Fatalf("q on empty pane action = %+v, want close", res.action)
	}
}
