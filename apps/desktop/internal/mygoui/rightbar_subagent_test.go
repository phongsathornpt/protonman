//go:build desktop_mygo

package mygoui

import (
	"bytes"
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func TestRightBarSubagentOrderingAndStatusHelpers(t *testing.T) {
	items := []model.SubagentView{
		{ID: "done-1", Profile: "agility", Status: "completed"},
		{ID: "run-1", Profile: "strength", Status: "running"},
		{ID: "fail-1", Profile: "intelligence", Status: "failed"},
		{ID: "run-2", Profile: "agility", Status: "in_progress"},
	}
	ordered := orderedSubagents(items)
	if ordered[0].ID != "run-1" || ordered[1].ID != "run-2" || ordered[2].ID != "done-1" || ordered[3].ID != "fail-1" {
		t.Fatalf("unexpected active-first ordering: %+v", ordered)
	}

	if lbl, tone, run := subagentStatusMeta("in_progress"); lbl != "Working" || tone != "accent" || !run {
		t.Fatalf("in_progress => (%q, %q, %v)", lbl, tone, run)
	}
	if lbl, tone, run := subagentStatusMeta("completed"); lbl != "Done" || tone != "ok" || run {
		t.Fatalf("completed => (%q, %q, %v)", lbl, tone, run)
	}
	if lbl, tone, run := subagentStatusMeta("queued"); lbl != "Queued" || tone != "warn" || run {
		t.Fatalf("queued => (%q, %q, %v)", lbl, tone, run)
	}

	verb, target, _ := formatRecentToolSummary(model.ToolSummary{Verb: "Subagent", Target: "subagent", Icon: "i-agent"})
	if verb != "" || target != "Subagent" {
		t.Fatalf("expected deduplicated subagent tool label, got verb=%q target=%q", verb, target)
	}
	if got := formatToolSubtitleLabel("The subagent is working in the background (sessionID: explore-1)."); got != "Background" {
		t.Fatalf("expected concise Background subtitle, got %q", got)
	}
}

func TestRightBarSubagentWorkingAndCollapsedPreview(t *testing.T) {
	fc := newFakeController(t.TempDir())
	sess := &fc.snap.State.Sessions[0]
	sess.Subagents = []desktopstate.SubagentState{
		{
			ID:      "sa-done",
			Profile: "intelligence",
			Task:    "Audit rightbar layout",
			Summary: "Audit rightbar layout", // identical to task; must stay hidden
			Status:  "completed",
			Steps: []desktopstate.SubagentStepState{
				{ID: "d1", Title: "Read rightbar.go", Status: "completed"},
				{ID: "d2", Title: "Verify contrast ratios", Status: "completed"},
			},
		},
		{
			ID:      "sa-run",
			Profile: "agility",
			Runtime: "antigravity",
			Task:    "Scan codebase architecture and PTY/WebSocket flow",
			Summary: "Tracing backend layers and frontend bindings",
			Status:  "running",
			Steps: []desktopstate.SubagentStepState{
				{ID: "s1", Title: "List .", Status: "completed"},
				{ID: "s2", Title: "Read internal/domain/session.go", Status: "completed"},
				{ID: "s3", Title: "Read internal/usecase/terminal_service.go", Status: "completed"},
				{ID: "s4", Title: "Search WebSocket upgrade handler", Status: "completed"},
				{ID: "s5", Title: "Read pkg/pty/runner.go", Status: "completed"},
				{ID: "s6", Title: "Read frontend/src/hooks/useTerminal.ts", Status: "completed"},
				{ID: "s7", Title: "Inspect cmd/app/main.go for wiring", Status: "running"},
			},
		},
	}
	sess.Timeline = append(sess.Timeline, desktopstate.TimelineItem{
		Kind:   desktopstate.TimelineTool,
		ID:     "t-sa",
		Title:  "Subagent",
		Status: "running",
		Text:   "The subagent is working in the background (sessionID: explore-1).",
	})

	st := newAppStore(fc, "mocha", nil)
	st.activeView.Set("session")
	st.rightBarOpen.Set(true)
	st.rightBarTab.Set("overview")
	st.syncNow()

	tt := ui.NewTester(func() {
		applyWindowTheme(ui.Current(), "mocha")
		ui.Box().Style(style.Width(310), style.Height(760), style.Background(st.tokens.Get().SurfaceLow)).Children(func() {
			renderRightBarOverview(st)
		})
	}, 310, 760)
	tt.SetScale(2)
	tt.Frame()

	// Expanded state: active-first, friendly labels, capped step list, progress counter.
	if !tt.HasText("1/2 active") {
		t.Fatalf("expected '1/2 active' section badge, texts=%v", tt.Texts())
	}
	if !tt.HasText("Working") || !tt.HasText("Done") {
		t.Fatalf("expected friendly Working/Done labels, texts=%v", tt.Texts())
	}
	if !tt.HasText("6/7") || !tt.HasText("+1 earlier step") {
		t.Fatalf("expected 6/7 progress and '+1 earlier step', texts=%v", tt.Texts())
	}
	if !tt.HasText("Background") {
		t.Fatalf("expected concise 'Background' subtitle for subagent recent tool, texts=%v", tt.Texts())
	}
	runRect, ok1 := tt.Find("Scan codebase architecture and PTY/WebSocket flow")
	doneRect, ok2 := tt.Find("Audit rightbar layout")
	if !ok1 || !ok2 || runRect.Y >= doneRect.Y {
		t.Fatalf("expected running subagent rendered above completed one (run=%v %.1f, done=%v %.1f)", ok1, runRect.Y, ok2, doneRect.Y)
	}

	if out := os.Getenv("PROTONMAN_CAPTURE_RIGHTBAR_SA"); out != "" {
		img := tt.Image()
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// Collapse running card and confirm 1-line live current step preview remains visible.
	if err := tt.Click("Scan codebase architecture and PTY/WebSocket flow"); err != nil {
		t.Fatalf("collapse running subagent: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Inspect cmd/app/main.go for wiring") || !tt.HasText("6/7") {
		t.Fatalf("expected live current step preview when collapsed, texts=%v", tt.Texts())
	}
	if tt.HasText("+1 earlier step") {
		t.Fatalf("expected full step list hidden when collapsed, texts=%v", tt.Texts())
	}
	if out := os.Getenv("PROTONMAN_CAPTURE_RIGHTBAR_SA_COLLAPSED"); out != "" {
		img := tt.Image()
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
