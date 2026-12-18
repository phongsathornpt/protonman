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

	rightbarcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/rightbar"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	"github.com/phongsathornpt/protonman/internal/app"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func rightBarTestShell(saved map[string]app.DesktopRightBarState) (*Shell, *[]app.DesktopRightBarState) {
	view := New(NewTheme("dark"), Bindings{})
	savedCalls := make([]app.DesktopRightBarState, 0, 4)
	view.bind.SaveRightBarState = func(agentID, sessionID string, state app.DesktopRightBarState) {
		savedCalls = append(savedCalls, state)
	}
	if saved != nil {
		// Sessions are selected before layout; tests inject the persisted map
		// through a controller snapshot below.
	}
	return view, &savedCalls
}

func rightBarTestSnapshot(saved map[string]app.DesktopRightBarState, sessions ...desktopstate.SessionState) controller.Snapshot {
	active := ""
	if len(sessions) > 0 {
		active = sessions[0].ID
	}
	return controller.Snapshot{
		Connection:     controller.ConnectionConnected,
		HistoryState:   controller.HistoryStateLoaded,
		RightBarStates: saved,
		State: desktopstate.State{
			ActiveProjectID: "project",
			ActiveSessionID: active,
			Projects:        []desktopstate.ProjectState{{ID: "project", Name: "Protonman"}},
			Sessions:        sessions,
		},
	}
}

func TestRightBarLoadsPersistedStateAndAutoOpensOnBusyToolActivity(t *testing.T) {
	sessionA := desktopstate.SessionState{ID: "session-a", AgentID: controller.ProtonmanAgentID, ProjectID: "project", Workspace: "/workspace", Status: desktopstate.TaskIdle}
	saved := map[string]app.DesktopRightBarState{
		controller.SessionStorageKey(rightBarTestSnapshot(nil, sessionA).State, sessionA.Ref()): {Open: true, WidthDp: 410, ViewMode: "tools", ToolsFilter: "failed", InspectorTab: 1, TerminalHidden: true, ExpandedToolIDs: []string{"t1"}},
	}
	view, _ := rightBarTestShell(saved)
	view.syncRightBar(rightBarTestSnapshot(saved, sessionA))
	state := view.rightBarComponent.State()
	if !state.Open || state.ViewMode != rightbarcomponent.ModeTools || state.ToolsFilter != rightbarcomponent.FilterFailed || state.InspectorTab != 1 || !state.TerminalHidden {
		t.Fatalf("restored right bar state = %+v", state)
	}
	if view.inspectorWidth != unit.Dp(410) {
		t.Fatalf("restored width = %v, want 410", view.inspectorWidth)
	}
	if len(state.ExpandedToolIDs) != 1 || state.ExpandedToolIDs[0] != "t1" {
		t.Fatalf("restored expanded tools = %+v", state.ExpandedToolIDs)
	}

	// Switching to a fresh session defaults to open overview to match the shell.
	sessionB := desktopstate.SessionState{ID: "session-b", AgentID: controller.ProtonmanAgentID, ProjectID: "project", Workspace: "/workspace", Status: desktopstate.TaskRunning}
	view.syncRightBar(rightBarTestSnapshot(saved, sessionB))
	if !view.rightBarComponent.Open() || view.rightBarComponent.State().ViewMode != rightbarcomponent.ModeOverview || !view.inspectorComponent.ShouldShowForWidth(1180, true) {
		t.Fatalf("new session state = %+v, want open overview", view.rightBarComponent.State())
	}

	// Explicit close must stick across later tool activity and session switches.
	view.rightBarComponent.SetOpen(false)
	sessionB.Timeline = append(sessionB.Timeline, desktopstate.TimelineItem{ID: "tool-1", Kind: desktopstate.TimelineTool, Title: "bash", Status: "running"})
	view.syncRightBar(rightBarTestSnapshot(saved, sessionB))
	if view.rightBarComponent.Open() || view.inspectorComponent.ShouldShowForWidth(1180, true) {
		t.Fatal("auto-open overrode an explicit user close")
	}

	// A persisted UserClosed=true stays closed when switching to that session.
	sessionC := desktopstate.SessionState{ID: "session-c", AgentID: controller.ProtonmanAgentID, ProjectID: "project", Workspace: "/workspace", Status: desktopstate.TaskIdle}
	saved[controller.SessionStorageKey(rightBarTestSnapshot(nil, sessionC).State, sessionC.Ref())] = app.DesktopRightBarState{Open: false, UserClosed: true}
	view.syncRightBar(rightBarTestSnapshot(saved, sessionC))
	if view.rightBarComponent.Open() || view.inspectorComponent.ShouldShowForWidth(1180, true) {
		t.Fatalf("explicitly closed session reopened: state=%+v", view.rightBarComponent.State())
	}
}

func TestRightBarPrunesToolCountsForRemovedSessions(t *testing.T) {
	view, _ := rightBarTestShell(nil)
	sessionA := desktopstate.SessionState{ID: "session-a", AgentID: controller.ProtonmanAgentID, ProjectID: "project"}
	sessionB := desktopstate.SessionState{ID: "session-b", AgentID: controller.ProtonmanAgentID, ProjectID: "project"}
	view.syncRightBar(rightBarTestSnapshot(nil, sessionA, sessionB))
	keyA := controller.SessionStorageKey(rightBarTestSnapshot(nil, sessionA).State, sessionA.Ref())
	view.rightBarToolCount[keyA] = 3
	view.rightBarToolCount["deleted-session"] = 9
	// Switching to the remaining session prunes entries that no longer belong
	// to any live session.
	view.syncRightBar(rightBarTestSnapshot(nil, sessionB))
	if _, ok := view.rightBarToolCount["deleted-session"]; ok {
		t.Fatal("stale session counter was not pruned")
	}
	if _, ok := view.rightBarToolCount[keyA]; ok {
		t.Fatal("removed session counter was not pruned")
	}
}

func TestRightBarToggleAndPersistenceCallback(t *testing.T) {
	view, savedCalls := rightBarTestShell(nil)
	session := desktopstate.SessionState{ID: "session-a", AgentID: controller.ProtonmanAgentID, ProjectID: "project", Workspace: "/workspace"}
	snapshot := rightBarTestSnapshot(nil, session)
	view.syncRightBar(snapshot)
	if !view.rightBarComponent.Open() || !view.inspectorComponent.ShouldShowForWidth(1180, true) {
		t.Fatal("right bar should start open for a fresh session")
	}
	view.toggleRightBar(1180)
	if view.rightBarComponent.Open() || view.inspectorComponent.ShouldShowForWidth(1180, true) {
		t.Fatal("first toggle did not close the right bar and legacy visibility mirror")
	}
	if len(*savedCalls) == 0 || (*savedCalls)[len(*savedCalls)-1].Open || !(*savedCalls)[len(*savedCalls)-1].UserClosed {
		t.Fatalf("toggle did not persist closed state: %+v", *savedCalls)
	}
	view.toggleRightBar(1180)
	if !view.rightBarComponent.Open() || !view.inspectorComponent.ShouldShowForWidth(1180, true) {
		t.Fatal("second toggle did not reopen the right bar and legacy visibility mirror")
	}
	if len(*savedCalls) == 0 || !(*savedCalls)[len(*savedCalls)-1].Open {
		t.Fatalf("toggle did not persist open state: %+v", *savedCalls)
	}
	// Right-bar close is handled by the component during layout; render once
	// so its callbacks are bound like the real app event loop.
	gtx, _, _ := layoutTestContext(336, 760)
	_ = view.layoutRightBar(gtx, session, snapshot, false)
	view.rightBarComponent.SetOpen(false)
	if view.rightBarComponent.Open() || view.inspectorComponent.ShouldShowForWidth(1180, true) {
		t.Fatal("closing the bar did not clear visibility")
	}

	// Width drags are persisted as debounced app state with the current width.
	view.inspectorWidth = 440
	view.rightBarComponent.SetOpen(true)
	view.rightBarWidthDirty = true
	view.flushRightBarWidth()
	if view.rightBarSessionKey != controller.SessionStorageKey(rightBarTestSnapshot(nil, session).State, session.Ref()) {
		t.Fatalf("right bar session key = %q", view.rightBarSessionKey)
	}
	last := (*savedCalls)[len(*savedCalls)-1]
	if !last.Open || last.WidthDp != 440 {
		t.Fatalf("width flush saved = %+v, want open width 440", last)
	}
}

func TestRightBarSnapshotPropagatesActiveTerminalID(t *testing.T) {
	view := New(NewTheme("dark"), Bindings{})
	session := desktopstate.SessionState{ID: "session-a", AgentID: controller.ProtonmanAgentID, ProjectID: "project"}
	controllerSnapshot := rightBarTestSnapshot(nil, session)
	controllerSnapshot.Terminals = []app.TerminalSnapshot{
		{ID: "term-1", SessionID: session.ID, Title: "Terminal 1", Running: true},
		{ID: "term-2", SessionID: session.ID, Title: "Terminal 2", Running: true},
	}
	controllerSnapshot.TerminalActiveID = "term-2"
	got := view.rightBarSnapshot(session, controllerSnapshot)
	if got.ActiveTerminalID != "term-2" {
		t.Fatalf("snapshot active terminal = %q, want term-2", got.ActiveTerminalID)
	}
	if len(got.Terminals) != 2 {
		t.Fatalf("snapshot terminals = %d, want 2", len(got.Terminals))
	}
}

func TestRightBarToolProjectionCacheReusesAndInvalidatesByRevision(t *testing.T) {
	view := New(NewTheme("dark"), Bindings{})
	session := desktopstate.SessionState{
		ID: "session-a", AgentID: controller.ProtonmanAgentID, ProjectID: "project",
		Timeline: []desktopstate.TimelineItem{
			{ID: "t1", Kind: desktopstate.TimelineTool, Title: "bash", Text: "first", Status: "in_progress", Rev: 1},
		},
	}
	controllerSnapshot := rightBarTestSnapshot(nil, session)
	first := view.rightBarSnapshot(session, controllerSnapshot)
	if len(first.Tools) != 1 || first.Tools[0].Target != "first" || first.Tools[0].Status != "running" {
		t.Fatalf("first projection = %+v", first.Tools)
	}
	if view.rightBarToolCache.Len() != 1 {
		t.Fatalf("right bar tool cache entries = %d, want 1", view.rightBarToolCache.Len())
	}
	// Unchanged revision reuses the cached projection.
	second := view.rightBarSnapshot(session, controllerSnapshot)
	if second.Tools[0].Name != "bash" || second.Tools[0].Output != "first" {
		t.Fatalf("second projection = %+v", second.Tools[0])
	}
	// Status change without a revision bump still invalidates.
	session.Timeline[0].Status = "completed"
	third := view.rightBarSnapshot(session, controllerSnapshot)
	if third.Tools[0].Status != "completed" || third.Tools[0].StatusLabel != "Completed" {
		t.Fatalf("status update projection = %+v", third.Tools[0])
	}
	// Content change bumps Rev and must rebuild output/target.
	session.Timeline[0].Text = "second\nline"
	session.Timeline[0].Rev = 2
	fourth := view.rightBarSnapshot(session, controllerSnapshot)
	if fourth.Tools[0].Target != "second" || fourth.Tools[0].Output != "second\nline" {
		t.Fatalf("rev update projection = %+v", fourth.Tools[0])
	}
	// Unversioned items always rebuild instead of serving stale cached text.
	unversioned := desktopstate.SessionState{
		ID: "session-a", AgentID: controller.ProtonmanAgentID, ProjectID: "project",
		Timeline: []desktopstate.TimelineItem{
			{ID: "t2", Kind: desktopstate.TimelineTool, Title: "read", Text: "alpha", Status: "completed"},
		},
	}
	before := view.rightBarSnapshot(unversioned, controllerSnapshot)
	unversioned.Timeline[0].Text = "beta"
	after := view.rightBarSnapshot(unversioned, controllerSnapshot)
	if before.Tools[0].Target != "alpha" || after.Tools[0].Target != "beta" || after.Tools[0].Output != "beta" {
		t.Fatalf("unversioned projection = before %+v after %+v", before.Tools[0], after.Tools[0])
	}
	// Switching sessions drops projections that may retain old output.
	other := desktopstate.SessionState{ID: "session-b", AgentID: controller.ProtonmanAgentID, ProjectID: "project"}
	view.syncRightBar(rightBarTestSnapshot(nil, other))
	if view.rightBarToolCache.Len() != 0 {
		t.Fatalf("session switch retained %d right bar projections", view.rightBarToolCache.Len())
	}
}

func TestRightBarToolProjectionBuildsStatusDurationAndDiff(t *testing.T) {
	view := New(NewTheme("dark"), Bindings{})
	view.bind.SaveRightBarState = func(string, string, app.DesktopRightBarState) {}
	session := desktopstate.SessionState{
		ID: "session-a", AgentID: controller.ProtonmanAgentID, ProjectID: "project", Workspace: "/workspace",
		Timeline: []desktopstate.TimelineItem{
			{ID: "t1", Kind: desktopstate.TimelineTool, Title: "bash", Text: "$ go test ./...\nok", Status: "in_progress",
				StartedAt: time.Now().Add(-1500 * time.Millisecond)},
			{ID: "t2", Kind: desktopstate.TimelineTool, Title: "edit", Text: "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old\n+new", Status: "completed",
				StartedAt: time.Unix(100, 0), FinishedAt: time.Unix(101, 0)},
			{ID: "t3", Kind: desktopstate.TimelineTool, Title: "read", Text: "missing", Status: "failed"},
		},
	}
	snapshot := view.rightBarSnapshot(session, rightBarTestSnapshot(nil, session))
	if len(snapshot.Tools) != 3 {
		t.Fatalf("tools = %d, want 3", len(snapshot.Tools))
	}
	if snapshot.Tools[0].Status != "running" || snapshot.Tools[0].Duration == "" {
		t.Fatalf("running tool = %+v", snapshot.Tools[0])
	}
	if !snapshot.Tools[1].IsDiff || snapshot.Tools[1].Additions != 1 || snapshot.Tools[1].Deletions != 1 || snapshot.Tools[1].Duration != "1.0s" {
		t.Fatalf("diff tool = %+v", snapshot.Tools[1])
	}
	if snapshot.Tools[2].Status != "failed" {
		t.Fatalf("failed tool = %+v", snapshot.Tools[2])
	}
}

func TestRightBarLayoutRendersEveryViewMode(t *testing.T) {
	view := New(NewTheme("dark"), Bindings{})
	view.bind.SaveRightBarState = func(string, string, app.DesktopRightBarState) {}
	session := desktopstate.SessionState{
		ID: "session-a", AgentID: controller.ProtonmanAgentID, ProjectID: "project", Workspace: "/workspace",
		Status: desktopstate.TaskIdle,
		Timeline: []desktopstate.TimelineItem{
			{ID: "t1", Kind: desktopstate.TimelineTool, Title: "bash", Text: "$ go test ./...", Status: "completed"},
		},
	}
	snapshot := rightBarTestSnapshot(nil, session)
	view.syncRightBar(snapshot)
	modes := []rightbarcomponent.State{
		{Open: true, ViewMode: rightbarcomponent.ModeOverview},
		{Open: true, ViewMode: rightbarcomponent.ModeTools, ExpandedToolIDs: []string{"t1"}},
		{Open: true, ViewMode: rightbarcomponent.ModeTerminal, ActiveTerminalID: "term-1"},
		{Open: true, ViewMode: rightbarcomponent.ModeInspector, InspectorTab: 1},
	}
	for _, state := range modes {
		view.rightBarComponent.LoadState("session-a", state)
		gtx, _, _ := layoutTestContext(336, 760)
		dims := view.layoutRightBar(gtx, session, snapshot, false)
		if dims.Size.X < 280 || dims.Size.Y < 700 {
			t.Fatalf("mode %s dims = %v", state.ViewMode, dims.Size)
		}
	}
}

func TestRightBarToolIdentitySplitsTypeAndTarget(t *testing.T) {
	view := New(NewTheme("dark"), Bindings{})
	session := desktopstate.SessionState{
		ID: "session-a", AgentID: controller.ProtonmanAgentID, ProjectID: "project", Workspace: "/workspace",
		Timeline: []desktopstate.TimelineItem{
			{ID: "t1", Kind: desktopstate.TimelineTool, Title: "read: internal/shell/view.go", Text: "package shell", Status: "completed"},
			{ID: "t2", Kind: desktopstate.TimelineTool, Title: "bash: go test ./...", Text: "$ go test ./...\nok", Status: "running"},
		},
	}
	snapshot := view.rightBarSnapshot(session, rightBarTestSnapshot(nil, session))
	if len(snapshot.Tools) != 2 {
		t.Fatalf("tools = %d, want 2", len(snapshot.Tools))
	}
	if snapshot.Tools[0].Name != "read" || snapshot.Tools[0].Target != "internal/shell/view.go" {
		t.Fatalf("read tool = %+v, want compact type and path target", snapshot.Tools[0])
	}
	if snapshot.Tools[1].Name != "bash" || snapshot.Tools[1].Target != "go test ./..." {
		t.Fatalf("bash tool = %+v, want compact type and command target", snapshot.Tools[1])
	}
}

func TestClickingTerminalInRightBarKeepsPanelOpenAndShowsTerminal(t *testing.T) {
	started := 0
	var savedCalls []app.DesktopRightBarState
	view := New(NewTheme("dark"), Bindings{})
	view.bind.SaveRightBarState = func(agentID, sessionID string, state app.DesktopRightBarState) {
		savedCalls = append(savedCalls, state)
	}
	view.bind.StartTerminal = func() {
		started++
	}
	view.sidebarData.SetVisible(true)
	session := desktopstate.SessionState{
		ID: "session-a", AgentID: controller.ProtonmanAgentID, ProjectID: "project", Workspace: "/workspace",
		Status: desktopstate.TaskIdle,
	}
	snapshot := rightBarTestSnapshot(nil, session)

	const width, height = 1360, 800
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(width, height)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	render := func() {
		ops.Reset()
		gtx.Ops = &ops
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}

	// Initial frames: fresh session with no persisted RightBarStates shows the rightbar.
	render()
	render()
	if !view.resolvePanes(unit.Dp(width)).showInspector {
		t.Fatal("rightbar should start visible for a fresh session")
	}

	// Click the "Terminal" row in Overview (x in rightbar [1000..1360], y in row 1 [131..167]).
	router.Queue(
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(1180, 149)},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Release, Position: f32.Pt(1180, 149)},
	)
	render()
	render()

	if started != 1 {
		t.Fatalf("StartTerminal calls = %d, want 1", started)
	}
	state := view.rightBarComponent.State()
	if state.ViewMode != rightbarcomponent.ModeTerminal {
		t.Fatalf("ViewMode = %q, want %q", state.ViewMode, rightbarcomponent.ModeTerminal)
	}
	if !state.Open {
		t.Fatalf("rightBarComponent.Open() = false after clicking Terminal; state=%+v saved=%+v", state, savedCalls)
	}
	if !view.resolvePanes(unit.Dp(width)).showInspector {
		t.Fatalf("rightbar disappeared after clicking Terminal; state=%+v saved=%+v", state, savedCalls)
	}
	if len(savedCalls) == 0 || !savedCalls[len(savedCalls)-1].Open || savedCalls[len(savedCalls)-1].ViewMode != rightbarcomponent.ModeTerminal {
		t.Fatalf("saved rightbar state = %+v, want open terminal", savedCalls)
	}

	// Returning to Overview and clicking Terminal again while a terminal exists
	// must reuse it instead of spawning another shell.
	snapshot.Terminals = []app.TerminalSnapshot{{ID: "term-1", Title: "zsh", Running: true}}
	state.ViewMode = rightbarcomponent.ModeOverview
	view.rightBarComponent.LoadState(view.rightBarSessionKey, state)
	render()
	router.Queue(
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(1180, 149)},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Release, Position: f32.Pt(1180, 149)},
	)
	render()
	render()
	if started != 1 {
		t.Fatalf("StartTerminal calls with existing terminal = %d, want 1", started)
	}
	if got := view.rightBarComponent.State(); !got.Open || got.ViewMode != rightbarcomponent.ModeTerminal {
		t.Fatalf("state after reopening existing terminal = %+v, want open terminal", got)
	}
}

func TestRightBarSnapshotPropagatesActiveTerminalIDAndClearsOnEmptySession(t *testing.T) {
	view, _ := rightBarTestShell(nil)
	session := desktopstate.SessionState{ID: "session-a", AgentID: controller.ProtonmanAgentID, ProjectID: "project", Workspace: "/workspace"}
	snapshot := rightBarTestSnapshot(nil, session)
	snapshot.TerminalActiveID = "term-2"
	view.syncRightBar(snapshot)
	view.rightBarWidthDirty = true

	rbSnap := view.rightBarSnapshot(session, snapshot)
	if rbSnap.ActiveTerminalID != "term-2" {
		t.Fatalf("ActiveTerminalID = %q, want term-2", rbSnap.ActiveTerminalID)
	}

	// When no session is selected, stale tracking fields must be cleared so
	// subsequent flushes never target a removed session.
	empty := rightBarTestSnapshot(nil)
	view.syncRightBar(empty)
	if view.rightBarSessionKey != "" || view.rightBarSessionID != "" || view.rightBarAgentID != "" || view.rightBarWidthDirty {
		t.Fatalf("stale rightbar session state remained: key=%q agent=%q session=%q dirty=%v",
			view.rightBarSessionKey, view.rightBarAgentID, view.rightBarSessionID, view.rightBarWidthDirty)
	}
}
