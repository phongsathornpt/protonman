//go:build desktop_mygo

package mygoui

import (
	"bytes"
	"image/png"
	"os"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func TestTimelineMotionTokensFollowUXTimingRules(t *testing.T) {
	if timelineFollowAnim.Duration < 150*time.Millisecond || timelineFollowAnim.Duration > 300*time.Millisecond {
		t.Fatalf("timelineFollowAnim duration %v outside 150-300ms", timelineFollowAnim.Duration)
	}
	for name, tr := range map[string]*ui.Transition{
		"fold":    timelineFoldAnim,
		"working": timelineWorkingAnim,
		"pill":    timelinePillAnim,
	} {
		if tr.Animation.Duration < 150*time.Millisecond || tr.Animation.Duration > 300*time.Millisecond {
			t.Errorf("%s enter duration %v outside 150-300ms", name, tr.Animation.Duration)
		}
		if tr.ExitDuration <= 0 || tr.ExitDuration >= tr.Animation.Duration {
			t.Errorf("%s exit duration %v should be faster than enter %v", name, tr.ExitDuration, tr.Animation.Duration)
		}
	}
	if timelineHoverAnim.Animation.Duration > 150*time.Millisecond {
		t.Fatalf("hover duration %v too slow", timelineHoverAnim.Animation.Duration)
	}
}

func TestTimelineFoldHoldsListPlaceAndTogglesChevron(t *testing.T) {
	fc := newFakeController(t.TempDir())
	st := newAppStore(fc, "mocha", nil)
	st.activeView.Set("session")
	st.syncNow()

	held := 0
	st.mu.Lock()
	st.holdTimeline = func() { held++ }
	st.mu.Unlock()

	grp := model.TimelineEntry{
		ID:           "ag-1",
		Kind:         "activity-group",
		GroupSummary: "Explored 2 items",
		GroupMeta:    "1 thought",
		GroupDiffAdd: 42,
		GroupDiffDel: 18,
		Duration:     "2.4s",
		GroupSteps: []model.TimelineEntry{
			{ID: "t1", Kind: "thinking", Thinking: "Checking repo layout"},
			{ID: "tool1", Kind: "tool", GroupTools: []model.ToolStepView{{ID: "s1", Verb: "Read", Target: "README.md", Icon: "i-file", Meta: "L1–40", Status: "completed", Duration: "0.1s"}}},
		},
	}

	tt := ui.NewTester(func() {
		applyWindowTheme(ui.Current(), "mocha")
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(st.tokens.Get().Surface), s.Padding(16, 24)).Children(func() {
			renderActivityGroup(st, st.tokens.Get(), nil, grp)
		})
	}, 820, 320)
	tt.Frame()

	// Completed groups default collapsed with metadata and diff summary.
	if st.isToolOpen("ag-1", false) {
		t.Fatal("expected completed activity group collapsed by default")
	}
	if !tt.HasText("· 1 thought") || !tt.HasText("+42") || !tt.HasText("-18") || !tt.HasText("(2.4s)") {
		t.Fatalf("expected metadata, diff stats, and duration, texts=%v", tt.Texts())
	}

	if err := tt.Click("Toggle activity group: Explored 2 items"); err != nil {
		t.Fatalf("expand activity group: %v", err)
	}
	tt.Frame()
	if held != 1 {
		t.Fatalf("expected HoldPlace invoked once on expand, got %d", held)
	}
	if !st.isToolOpen("ag-1", false) {
		t.Fatal("expected activity group open after toggle")
	}
	if !tt.HasText("README.md") || !tt.HasText("L1–40") {
		t.Fatalf("expected nested Read row and line meta when open, texts=%v", tt.Texts())
	}

	if err := tt.Click("Toggle activity group: Explored 2 items"); err != nil {
		t.Fatalf("collapse activity group: %v", err)
	}
	tt.Frame()
	if held != 2 {
		t.Fatalf("expected HoldPlace invoked twice, got %d", held)
	}
	if st.isToolOpen("ag-1", false) {
		t.Fatal("expected activity group closed after second toggle")
	}
}

func TestMinimalProseInlineDedupAndStates(t *testing.T) {
	fc := newFakeController(t.TempDir())
	st := newAppStore(fc, "mocha", nil)
	st.activeView.Set("session")
	st.syncNow()

	dedupEntry := model.TimelineEntry{
		ID:     "single-sub",
		Kind:   "tool",
		Title:  "Subagent",
		Status: "completed",
		Text:   "The subagent is working in the background (sessionID: explore-1).\n<background-result kind=\"subagent\">hidden</background-result>\nDO NOT sleep, poll, proactively check\nDone scanning.",
	}
	if cleaned := cleanToolOutputPreview(dedupEntry.Text); cleaned != "The subagent is working in the background (sessionID: explore-1).\nDone scanning." {
		t.Fatalf("unexpected cleaned subagent output: %q", cleaned)
	}

	// Render full showcase (Completed expanded, Running open, Failed open, Subagent, Deduped tools).
	completed := model.TimelineEntry{
		ID:           "ag-done",
		Kind:         "activity-group",
		GroupSummary: "Explored 3 items, edited 1 file, ran 1 command",
		GroupMeta:    "1 thought",
		GroupDiffAdd: 42,
		GroupDiffDel: 18,
		Duration:     "2.4s",
		GroupSteps: []model.TimelineEntry{
			{ID: "th1", Kind: "thinking", Thinking: "Checking rightbar subagent status mapping and card styles.", Duration: "0.6s"},
			{ID: "ls1", Kind: "tool", GroupTools: []model.ToolStepView{{ID: "ls", Verb: "List", Target: "ls", Icon: "i-folder", Status: "completed", Duration: "0.1s"}}},
			{ID: "rd1", Kind: "tool", GroupTools: []model.ToolStepView{{ID: "rd", Verb: "Read", Target: "rightbar.go", Icon: "i-file", Meta: "L449–511", Status: "completed", Duration: "0.1s"}}},
			{ID: "gr1", Kind: "tool", GroupTools: []model.ToolStepView{{ID: "gr", Verb: "Grep", Target: `"subagentStatusMeta"`, Icon: "i-search", Meta: "3 matches", Status: "completed", Duration: "0.2s"}}},
			{ID: "ed1", Kind: "tool", GroupTools: []model.ToolStepView{{ID: "ed", Verb: "Edited", Target: "rightbar.go", Icon: "i-diff", DiffAdd: 42, DiffDel: 18, Status: "completed", Duration: "0.2s", Text: "--- a/rightbar.go\n+++ b/rightbar.go\n@@ -449,2 +449,3 @@\n-old\n+new\n+better"}}},
			{ID: "rn1", Kind: "tool", GroupTools: []model.ToolStepView{{ID: "rn", Verb: "Ran", Target: "go test ./internal/mygoui/...", Icon: "i-terminal", Command: "go test ./internal/mygoui/...", Status: "completed", Duration: "1.2s", Text: "PASS\nok  ./internal/mygoui  1.2s"}}},
		},
	}
	failed := model.TimelineEntry{
		ID:           "ag-fail",
		Kind:         "activity-group",
		GroupSummary: "Ran 1 command",
		GroupFailed:  1,
		Duration:     "1.5s",
		GroupSteps: []model.TimelineEntry{
			{ID: "f1", Kind: "tool", GroupTools: []model.ToolStepView{{ID: "f-rn", Verb: "Ran", Target: "go test ./internal/mygoui/...", Icon: "i-terminal", Command: "go test ./internal/mygoui/...", ExitCode: 1, HasExitCode: true, Status: "failed", Duration: "1.5s", Text: "--- FAIL: TestRightBarSubagent\nFAIL"}}},
		},
	}
	running := model.TimelineEntry{
		ID:           "ag-run",
		Kind:         "activity-group",
		GroupSummary: "Exploring 2 items",
		GroupActive:  true,
		GroupLive:    "Read timeline.go",
		Duration:     "0.9s",
		GroupSteps: []model.TimelineEntry{
			{ID: "r1", Kind: "tool", GroupTools: []model.ToolStepView{{ID: "r-rd", Verb: "Read", Target: "timeline.go", Icon: "i-file", Status: "running"}}},
		},
	}
	sa := model.SubagentView{
		ID:      "sa-1",
		Profile: "agility",
		Task:    "Trace tool rendering pipeline",
		Status:  "running",
		Steps: []model.SubagentStepView{
			{ID: "s1", Title: "Read timeline.go", Status: "completed"},
			{ID: "s2", Title: "Read markdown_render.go", Status: "running"},
		},
	}

	// Default expanded on failed & running; completed collapsed.
	st.toggleToolOpen("ag-done", false) // open completed to inspect expanded tree
	tt := ui.NewTester(func() {
		applyWindowTheme(ui.Current(), "mocha")
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(st.tokens.Get().Surface), s.Padding(16, 24), s.Gap(14)).Children(func() {
			tok := st.tokens.Get()
			renderActivityGroup(st, tok, nil, completed)
			renderSubagentCard(st, tok, sa, "sa-card-1")
			renderActivityGroup(st, tok, nil, failed)
			renderTimelineEntry(st, tok, nil, dedupEntry)
			renderActivityGroup(st, tok, nil, running)
		})
	}, 820, 740)
	tt.SetScale(2)
	tt.Frame()

	if desktopview.IsUnifiedDiff("--- FAIL: TestRightBarSubagent\nFAIL") {
		t.Fatal("go test failure output must not be classified as unified diff")
	}
	if !desktopview.IsUnifiedDiff("--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-a\n+b") {
		t.Fatal("valid unified diff must be detected")
	}
	if !redundantToolTarget("List", "ls") || !redundantToolTarget("Subagent", "subagent") || redundantToolTarget("Read", "rightbar.go") {
		t.Fatal("unexpected redundantToolTarget classification")
	}
	// Case-insensitive & alias dedup check: "List" + "ls" and "Subagent" + "subagent" must NOT print twice.
	for _, txt := range tt.Texts() {
		if txt == "subagent" || txt == "ls" {
			t.Fatalf("expected redundant tool target hidden, found %q in texts=%v", txt, tt.Texts())
		}
	}
	if !tt.HasText("1 failed") || !tt.HasText("exit 1") || !tt.HasText("Ran output") {
		t.Fatalf("expected failed count, exit 1 pill, and Ran output header, texts=%v", tt.Texts())
	}
	if !tt.HasText("Working") || !tt.HasText("1/2") {
		t.Fatalf("expected unified subagent status/progress, texts=%v", tt.Texts())
	}

	if out := os.Getenv("PROTONMAN_CAPTURE_INLINE_TOOLS"); out != "" {
		img := tt.Image()
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// Collapse running group and verify GroupLive hint appears.
	if err := tt.Click("Toggle activity group: Exploring 2 items"); err != nil {
		t.Fatalf("collapse running group: %v", err)
	}
	tt.Frame()
	if !tt.HasText("· Read timeline.go") {
		t.Fatalf("expected live step preview when running group is collapsed, texts=%v", tt.Texts())
	}
}
