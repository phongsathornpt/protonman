//go:build desktop || desktop_gio

package shell

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func TestBuildTranscriptRowsGroupsConsecutiveTools(t *testing.T) {
	session := desktopstate.SessionState{
		ID: "s1",
		Timeline: []desktopstate.TimelineItem{
			{ID: "u1", Kind: desktopstate.TimelineUser, Text: "start"},
			{ID: "a1", Kind: desktopstate.TimelineAssistant, Text: "working"},
			{ID: "t1", Kind: desktopstate.TimelineTool, Title: "read", Status: "completed"},
			{ID: "t2", Kind: desktopstate.TimelineTool, Title: "bash", Status: "completed"},
			{ID: "a2", Kind: desktopstate.TimelineAssistant, Text: "done"},
			{ID: "t3", Kind: desktopstate.TimelineTool, Title: "grep", Status: "running"},
		},
		Subagents: []desktopstate.SubagentState{{ID: "sub1", Profile: "agility", Status: "running"}},
	}

	rows := buildTranscriptRows(session)
	if len(rows) != 5 {
		t.Fatalf("rows = %d, want user + assistant + activity(2 tools) + assistant + activity(1 tool + 1 agent)", len(rows))
	}
	if rows[2].kind != transcriptRowActivity || rows[2].toolCount() != 2 {
		t.Fatalf("first activity row = %#v, want 2 grouped tools", rows[2])
	}
	if rows[4].kind != transcriptRowActivity || rows[4].toolCount() != 1 || !rows[4].hasSubagents || rows[4].agentCount != 1 {
		t.Fatalf("second activity row = %#v, want 1 tool and 1 subagent", rows[4])
	}
}

func TestActivityGroupCollapsesWhenHeaderClicked(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	row := transcriptRow{
		kind:     transcriptRowActivity,
		index:    0,
		toolsEnd: 1,
	}
	session := desktopstate.SessionState{
		ID: "s1",
		Timeline: []desktopstate.TimelineItem{
			{ID: "t1", Kind: desktopstate.TimelineTool, Title: "read", Text: "output", Status: "completed"},
		},
	}
	ctx := func() layout.Context {
		gtx, _, _ := layoutTestContext(700, 500)
		gtx.Constraints = layout.Constraints{Max: image.Pt(700, 500)}
		return gtx
	}
	expanded := view.layoutActivityGroup(ctx(), session, row)
	key := activityGroupKey(session, row)
	view.activityButton(key).Click()
	collapsed := view.layoutActivityGroup(ctx(), session, row)
	if collapsed.Size.Y >= expanded.Size.Y {
		t.Fatalf("collapsed activity height = %d, expanded = %d; clicking the activity header should hide its body", collapsed.Size.Y, expanded.Size.Y)
	}
	view.activityButton(key).Click()
	reopened := view.layoutActivityGroup(ctx(), session, row)
	if reopened.Size.Y <= collapsed.Size.Y {
		t.Fatalf("reopened activity height = %d, collapsed = %d; clicking again should reveal the body", reopened.Size.Y, collapsed.Size.Y)
	}
}

func TestGoalStripOnlyRendersWithGoal(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	session := desktopstate.SessionState{ID: "s1", Context: desktopstate.SessionContextState{Goal: "Ship the redesign"}}
	snapshot := controller.Snapshot{State: desktopstate.State{ActiveSessionID: "s1", Sessions: []desktopstate.SessionState{session}}}
	gtx, _, _ := layoutTestContext(700, 80)
	if dims := view.layoutGoalStrip(gtx, snapshot); dims.Size.Y <= 0 {
		t.Fatal("goal strip height should be positive when a goal is active")
	}
	session.Context.Goal = ""
	snapshot.State.Sessions = []desktopstate.SessionState{session}
	gtx2, _, _ := layoutTestContext(700, 80)
	if dims := view.layoutGoalStrip(gtx2, snapshot); dims.Size.Y != 0 {
		t.Fatalf("goal strip height = %d, want zero without a goal", dims.Size.Y)
	}
}

func TestEmptyLandingAndSessionSkeletonRender(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	session := desktopstate.SessionState{ID: "s1", WorkspaceName: "Protonman", Runtime: desktopstate.RuntimeSettingsState{Model: "coding-model"}}
	snapshot := controller.Snapshot{Connection: controller.ConnectionConnected, State: desktopstate.State{Integrations: []desktopstate.MCPIntegrationState{{Name: "docs"}}}}
	gtx, _, _ := layoutTestContext(900, 600)
	landing := view.layoutEmptyState(gtx, session, snapshot)
	if landing.Size.X <= 0 || landing.Size.Y <= 0 {
		t.Fatalf("empty landing dims = %v, want positive", landing.Size)
	}
	gtx2, _, _ := layoutTestContext(900, 600)
	skeleton := view.layoutSessionSkeleton(gtx2)
	if skeleton.Size.Y <= 0 {
		t.Fatal("session skeleton should render with positive height")
	}
}

func TestInspectorSummarySnapshotCarriesSessionContext(t *testing.T) {
	session := desktopstate.SessionState{
		ID:      "s1",
		AgentID: controller.ProtonmanAgentID,
		Runtime: desktopstate.RuntimeSettingsState{Model: "coding-model", Reasoning: "high", PermissionMode: "plan"},
		Context: desktopstate.SessionContextState{
			Goal: "Refine the desktop",
			Todo: desktopstate.TodoState{Items: []desktopstate.TodoItemState{
				{ID: "1", Text: "One", Status: "completed"},
				{ID: "2", Text: "Two", Status: "in_progress"},
				{ID: "3", Text: "Three", Status: "pending"},
			}},
		},
	}
	snapshot := controller.Snapshot{Connection: controller.ConnectionConnected}
	summary := inspectorSummarySnapshot(session, snapshot)
	if !summary.Connected || summary.Goal != "Refine the desktop" || summary.Model != "coding-model" ||
		summary.Reasoning != "high" || summary.PermissionMode != "plan" ||
		summary.TodoCompleted != 1 || summary.TodoTotal != 3 {
		t.Fatalf("inspector summary = %+v, want populated session context", summary)
	}
}

func TestPermissionOptionRowResolvesClickedOption(t *testing.T) {
	resolved := ""
	view := New(NewTheme("mocha"), Bindings{ResolvePermission: func(requestID, optionID string) {
		resolved = requestID + ":" + optionID
	}})
	request := desktopstate.PermissionRequest{
		RequestID: "perm-1",
		SessionID: "s1",
		Title:     "Run command",
		Options:   []desktopstate.PermissionOption{{ID: "allow_once", Name: "Allow once"}},
	}
	view.permissionButtons[request.RequestID] = map[string]*widget.Clickable{"allow_once": {}}
	view.permissionButtons[request.RequestID]["allow_once"].Click()
	gtx, _, _ := layoutTestContext(700, 400)
	dims := view.layoutPermissionPanel(gtx, desktopstate.State{}, request)
	if dims.Size.Y <= 0 {
		t.Fatal("permission card should render with positive height")
	}
	if resolved != "perm-1:allow_once" {
		t.Fatalf("resolved = %q, want perm-1:allow_once", resolved)
	}
}

func TestSidebarPointerClickReachesSessionWithComposerVisible(t *testing.T) {
	selected := ""
	view := New(NewTheme("mocha"), Bindings{SelectSession: func(agentID, sessionID string) {
		selected = sessionID
	}})
	snapshot := desktopCaptureSnapshot()
	var ops op.Ops
	router := &input.Router{}
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(1360, 820)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(2, 0),
		Source:      router.Source(),
	}
	render := func() {
		ops.Reset()
		gtx.Ops = &ops
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()
	router.Queue(
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(120, 202)},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Release, Position: f32.Pt(120, 202)},
	)
	render()
	if selected != "session" {
		t.Fatalf("sidebar session pointer click selected %q, want session; a full-window input tag or overlay is swallowing clicks", selected)
	}
}

func TestActivitySummaryAndElapsedMatchReferenceCopy(t *testing.T) {
	tools := []desktopstate.TimelineItem{
		{Title: "read: frontend/src/App.tsx", StartedAt: time.Unix(100, 0), FinishedAt: time.Unix(101, 0)},
		{Title: "bash: go test ./...", StartedAt: time.Unix(101, 0), FinishedAt: time.Unix(104, 0)},
		{Title: "edit: backend/main.go", StartedAt: time.Unix(104, 0), FinishedAt: time.Unix(106, 0)},
	}
	if got := summarizeActivitySteps(tools, nil); got != "Explored 1 file, ran 1 command, edited 1 file" {
		t.Fatalf("summarizeActivitySteps = %q, want reference operation summary", got)
	}
	if got := activityElapsed(tools, time.Unix(110, 0)); got != "0:06" {
		t.Fatalf("activityElapsed = %q, want 0:06", got)
	}
	done := desktopstate.TimelineItem{StartedAt: time.Unix(100, 0), FinishedAt: time.Unix(107, 0)}
	if got := formatThoughtDuration(done); got != "7s" {
		t.Fatalf("formatThoughtDuration = %q, want 7s", got)
	}
}

func TestActivityGroupDefaultsExpandedWithLeftBorderSteps(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	session := desktopstate.SessionState{
		ID: "s1",
		Timeline: []desktopstate.TimelineItem{
			{ID: "t1", Kind: desktopstate.TimelineTool, Title: "read: a.go", Status: "completed", StartedAt: time.Unix(10, 0), FinishedAt: time.Unix(11, 0)},
		},
	}
	rows := buildTranscriptRows(session)
	if len(rows) != 1 || rows[0].kind != transcriptRowActivity {
		t.Fatalf("rows = %#v, want activity row", rows)
	}
	gtx, _, _ := layoutTestContext(700, 500)
	gtx.Constraints = layout.Constraints{Max: image.Pt(700, 500)}
	dims := view.layoutActivityGroup(gtx, session, rows[0])
	if dims.Size.Y < 50 {
		t.Fatalf("activity height = %d, want expanded default body", dims.Size.Y)
	}
	if _, explicit := view.activityExpanded[activityGroupKey(session, rows[0])]; explicit {
		t.Fatal("default expansion must not require explicit state")
	}
}

func TestCalloutCardRendersWithReferenceAccent(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	source := "Before\n\n> **Layout invariant:** the overlay only draws inside the conversation pane.\n\nAfter"
	blocks := view.responseBlocks(conversationCacheKey{sessionID: "s1", itemID: "a1"}, source)
	if len(blocks) != 3 || blocks[1].Kind != markdownBlockCallout {
		t.Fatalf("blocks = %#v, want text + callout + text", blocks)
	}
	spans := view.calloutSpans(blocks[1].Text)
	if len(spans) != 2 {
		t.Fatalf("callout spans = %#v, want bold lead and muted body", spans)
	}
	if spans[0].Font.Weight != font.SemiBold || spans[0].Color != view.theme.Colors.OnSurface {
		t.Fatalf("bold lead span = %#v, want foreground semibold", spans[0])
	}
	if spans[1].Color != view.theme.Colors.OnSurfaceVariant {
		t.Fatalf("body span color = %v, want muted foreground", spans[1].Color)
	}
	gtx, _, _ := layoutTestContext(600, 400)
	gtx.Constraints = layout.Constraints{Max: image.Pt(600, 400)}
	dims := view.layoutRichResponse(gtx, conversationCacheKey{sessionID: "s1", itemID: "a1"}, blocks, view.theme.Colors.OnSurface)
	if dims.Size.Y <= 0 {
		t.Fatal("callout response layout height should be positive")
	}
}

func TestShimmerPulseChangesOverTime(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	first := view.shimmerColor(time.Unix(1, 0), 0.10)
	second := view.shimmerColor(time.Unix(1, 0).Add(400*time.Millisecond), 0.10)
	if first == second {
		t.Fatalf("shimmer color did not change over time: %v", first)
	}
	spans := view.shimmerSpans(time.Unix(1, 0), "Thinking… 0:12", textLabelSmall, font.Normal)
	varied := false
	for i := 1; i < len(spans); i++ {
		if spans[i].Color != spans[0].Color {
			varied = true
			break
		}
	}
	if !varied {
		t.Fatalf("shimmer spans = %#v, want a moving gradient across the label", spans)
	}
	gtx, _, _ := layoutTestContext(300, 40)
	dims := view.layoutShimmerLabel(gtx, "Thinking… 0:12", textLabelSmall, font.Normal, 1)
	if dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("shimmer label dims = %v, want positive", dims.Size)
	}
}

func TestSubagentDetailRendersStepCountAndNestedRows(t *testing.T) {
	subagent := desktopstate.SubagentState{
		ID: "sub-1", Profile: "agility", Status: "running",
		Task: "Read composer_external_drop.go",
		Steps: []desktopstate.SubagentStepState{
			{ID: "1", Title: "Read composer_external_drop.go", Status: "completed"},
			{ID: "2", Title: "Tracing drag-drop hit targets across conversation layouts", Status: "running"},
		},
	}
	steps := subagentStepViews(subagent)
	if len(steps) != 2 {
		t.Fatalf("subagent steps = %#v, want 2", steps)
	}
	if steps[0].Verb != "Read" || steps[0].Detail != "composer_external_drop.go" || steps[0].Running {
		t.Fatalf("first step = %#v", steps[0])
	}
	if steps[1].Verb != "Tracing" || !steps[1].Running {
		t.Fatalf("second step = %#v", steps[1])
	}
	view := New(NewTheme("mocha"), Bindings{})
	gtx, _, _ := layoutTestContext(700, 300)
	gtx.Constraints = layout.Constraints{Max: image.Pt(700, 300)}
	expanded := view.layoutSubagentItem(gtx, "s1", subagent, true)
	key := "s1:subagent:sub-1"
	view.subagentExpanded[key] = false
	gtx2, _, _ := layoutTestContext(700, 300)
	gtx2.Constraints = layout.Constraints{Max: image.Pt(700, 300)}
	collapsed := view.layoutSubagentItem(gtx2, "s1", subagent, true)
	if collapsed.Size.Y >= expanded.Size.Y {
		t.Fatalf("collapsed subagent height = %d, expanded = %d; nested steps should collapse", collapsed.Size.Y, expanded.Size.Y)
	}
}

func TestCalloutSpansParsesInlineCodeAndKeepsUnbalancedBacktick(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	spans := view.calloutSpans("**Important:** use `rightBarComponent`.")
	foundCode := false
	for _, sp := range spans {
		if sp.Content == "rightBarComponent" {
			foundCode = true
			if sp.Color != view.theme.Colors.Primary {
				t.Fatalf("inline code color = %v, want primary %v", sp.Color, view.theme.Colors.Primary)
			}
			if sp.Font.Typeface != view.theme.MonoFont(font.Normal).Typeface {
				t.Fatalf("inline code typeface = %q, want mono", sp.Font.Typeface)
			}
		}
		if sp.Content == "`" {
			t.Fatalf("raw backtick leaked into callout spans: %+v", spans)
		}
	}
	if !foundCode {
		t.Fatalf("expected inline code span for rightBarComponent in %+v", spans)
	}

	unbalanced := view.calloutSpans("Keep literal `tick")
	if len(unbalanced) != 1 || unbalanced[0].Content != "Keep literal `tick" {
		t.Fatalf("unbalanced backtick spans = %+v, want literal text", unbalanced)
	}
}

func TestDiffLineExpandsToFullWidth(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	gtx, _, _ := layoutTestContext(420, 80)
	gtx.Constraints = layout.Constraints{Max: image.Pt(420, 80)}
	addDims := view.layoutDiffLine(gtx, "+new")
	if addDims.Size.X != 420 {
		t.Fatalf("added diff line width = %d, want full width 420", addDims.Size.X)
	}
	delDims := view.layoutDiffLine(gtx, "-old")
	if delDims.Size.X != 420 {
		t.Fatalf("deleted diff line width = %d, want full width 420", delDims.Size.X)
	}
}

func TestSummarizeActivityStepsIncludesSubagentsAndOtherTools(t *testing.T) {
	tools := []desktopstate.TimelineItem{
		{Title: "read: a.go"},
		{Title: "bash: go test ./..."},
		{Title: "edit: b.go"},
		{Title: "web: https://example.com"},
	}
	agents := []desktopstate.SubagentState{{ID: "sub-1", Profile: "agility", Status: "running"}}
	got := summarizeActivitySteps(tools, agents)
	want := "Explored 1 file, ran 1 command, edited 1 file, 1 step, 1 subagent"
	if got != want {
		t.Fatalf("summarizeActivitySteps = %q, want %q", got, want)
	}
	// Leading clause must be capitalized even when there are no read/explore tools.
	if gotNoExplore := summarizeActivitySteps(tools[1:3], agents); gotNoExplore != "Ran 1 command, edited 1 file, 1 subagent" {
		t.Fatalf("summarizeActivitySteps(no explore) = %q, want capitalized lead", gotNoExplore)
	}
}

func TestCompletedSubagentDefaultsCollapsedAndRunningExpanded(t *testing.T) {
	steps := []desktopstate.SubagentStepState{
		{ID: "1", Title: "Read a.go", Status: "completed"},
		{ID: "2", Title: "Wrote b.go", Status: "completed"},
	}
	done := desktopstate.SubagentState{ID: "sub-done", Profile: "strength", Status: "completed", Task: "Apply patch", Steps: steps}
	running := desktopstate.SubagentState{ID: "sub-run", Profile: "agility", Status: "running", Task: "Trace layout", Steps: steps}

	view := New(NewTheme("mocha"), Bindings{})
	gtx1, _, _ := layoutTestContext(700, 300)
	gtx1.Constraints = layout.Constraints{Max: image.Pt(700, 300)}
	doneDims := view.layoutSubagentItem(gtx1, "s1", done, true)

	gtx2, _, _ := layoutTestContext(700, 300)
	gtx2.Constraints = layout.Constraints{Max: image.Pt(700, 300)}
	runDims := view.layoutSubagentItem(gtx2, "s1", running, true)

	if runDims.Size.Y <= doneDims.Size.Y {
		t.Fatalf("running subagent height (%d) must exceed default-collapsed completed subagent height (%d)", runDims.Size.Y, doneDims.Size.Y)
	}
}

func TestShimmerLabelClampsToSingleLine(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	gtx, _, _ := layoutTestContext(140, 200)
	gtx.Constraints = layout.Constraints{Max: image.Pt(140, 200)}
	gtx.Now = time.Unix(2, 0)
	dims := view.layoutShimmerLabel(gtx, "Explored 12 files, ran 5 commands, edited 8 files, 3 subagents", textLabelSmall, font.Normal, 1)
	maxLine := gtx.Sp(unit.Sp(float32(textLabelSmall) * 1.4))
	if dims.Size.Y > maxLine {
		t.Fatalf("single-line shimmer height = %d, want <= %d", dims.Size.Y, maxLine)
	}
}
