//go:build desktop || desktop_gio

package shell

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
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
	collapsed := view.layoutActivityGroup(ctx(), session, row)
	key := activityGroupKey(session, row)
	view.activityButton(key).Click()
	expanded := view.layoutActivityGroup(ctx(), session, row)
	if expanded.Size.Y <= collapsed.Size.Y {
		t.Fatalf("expanded activity height = %d, collapsed = %d; clicking the activity header should reveal its body", expanded.Size.Y, collapsed.Size.Y)
	}
	view.activityButton(key).Click()
	recollapsed := view.layoutActivityGroup(ctx(), session, row)
	if recollapsed.Size.Y >= expanded.Size.Y {
		t.Fatalf("recollapsed activity height = %d, expanded = %d; clicking again should hide the body", recollapsed.Size.Y, expanded.Size.Y)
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
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(120, 355)},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Release, Position: f32.Pt(120, 355)},
	)
	render()
	if selected != "session" {
		t.Fatalf("sidebar session pointer click selected %q, want session; a full-window input tag or overlay is swallowing clicks", selected)
	}
}
