//go:build desktop || desktop_gio

package sidebar

import (
	"fmt"
	"testing"
	"time"

	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func TestComponentCachesSidebarRowsAndRebuildsOnStatusChange(t *testing.T) {
	activity := time.Date(2026, 9, 30, 10, 0, 0, 0, time.UTC)
	model := Model{
		State: desktopstate.State{
			Projects: []desktopstate.ProjectState{{ID: "workspace", Name: "Workspace"}},
			Sessions: []desktopstate.SessionState{
				{ID: "older", ProjectID: "workspace", AgentID: "protonman", Title: "Older", Status: desktopstate.TaskIdle, LastActivityAt: activity},
				{ID: "newer", ProjectID: "workspace", AgentID: "protonman", Title: "Newer", Status: desktopstate.TaskRunning, LastActivityAt: activity.Add(time.Minute)},
			},
		},
		Pinned:       []string{"older"},
		CustomTitles: map[string]string{"older": "Pinned title"},
		Revision:     1,
	}
	component := New()
	first := component.Rows(model)
	second := component.Rows(model)
	if len(first) != 2 || &first[0] != &second[0] {
		t.Fatalf("rows = %#v; unchanged model should reuse the cached projection", first)
	}
	if first[0].SessionID != "newer" || first[1].SessionID != "older" {
		t.Fatalf("unexpected sidebar row order: %#v", first)
	}
	if first[1].Title != "Pinned title" || !first[1].Pinned {
		t.Fatalf("custom title/pin flags not applied: %#v", first[1])
	}
	if first[0].ProjectName != "Workspace" {
		t.Fatalf("project name = %q, want Workspace", first[0].ProjectName)
	}

	model.State.Sessions[1].Status = desktopstate.TaskFailed
	model.Revision++
	updated := component.Rows(model)
	if &first[0] == &updated[0] || updated[0].Status != "failed" {
		t.Fatalf("visible status change did not rebuild rows: %#v", updated)
	}
}

func TestDisplayRowsShowsActiveProjectAndSearchesAcrossProjects(t *testing.T) {
	component := New()
	rows := []Row{
		{Kind: SessionRow, ProjectID: "p1", ProjectName: "Alpha", SessionID: "s1", Title: "Fix authentication bug", Status: "Idle"},
		{Kind: SessionRow, ProjectID: "p1", ProjectName: "Alpha", SessionID: "s2", Title: "Database migration", Status: "Idle"},
		{Kind: SessionRow, ProjectID: "p2", ProjectName: "Beta", SessionID: "s3", Title: "Migration rollback plan", Status: "Idle"},
	}

	active := component.DisplayRows(rows, "", "all", "p1")
	if len(active) != 2 || active[0].SessionID != "s1" || active[1].SessionID != "s2" {
		t.Fatalf("active project rows = %#v, want p1 sessions in recency order", active)
	}
	for _, row := range active {
		if row.ShowProject || row.Kind != SessionRow {
			t.Fatalf("active project row = %#v, want flat session without project tag", row)
		}
	}
	if cached := component.DisplayRows(rows, "", "all", "p1"); len(cached) != 2 || &active[0] != &cached[0] {
		t.Fatal("unchanged presentation did not reuse display rows")
	}

	other := component.DisplayRows(rows, "", "all", "p2")
	if len(other) != 1 || other[0].SessionID != "s3" {
		t.Fatalf("p2 rows = %#v, want only p2 session", other)
	}

	matched := component.DisplayRows(rows, "migration", "all", "p1")
	if len(matched) != 2 || matched[0].SessionID != "s2" || matched[1].SessionID != "s3" {
		t.Fatalf("search rows = %#v, want flat matches across all projects", matched)
	}
	for _, row := range matched {
		if row.Kind != SessionRow || !row.ShowProject {
			t.Fatalf("flat search row = %#v, want session row with project tag", row)
		}
	}
}

func TestDisplayRowsFiltersAndPinnedDeduplication(t *testing.T) {
	component := New()
	rows := []Row{
		{Kind: SessionRow, ProjectID: "p1", ProjectName: "P1", SessionID: "pinned-idle", Title: "Pinned Idle", Status: "Idle", Pinned: true},
		{Kind: SessionRow, ProjectID: "p1", ProjectName: "P1", SessionID: "running", Title: "Running", Status: "Running"},
		{Kind: SessionRow, ProjectID: "p1", ProjectName: "P1", SessionID: "idle", Title: "Idle", Status: "Idle"},
		{Kind: SessionRow, ProjectID: "p2", ProjectName: "P2", SessionID: "other-pinned", Title: "Other pinned", Status: "Idle", Pinned: true},
	}

	all := component.DisplayRows(rows, "", "all", "p1")
	if len(all) != 4 || all[0].Kind != PinnedHeaderRow || all[0].SessionCount != 1 || all[1].SessionID != "pinned-idle" {
		t.Fatalf("all rows = %#v, want Pinned header + pinned row from active project", all)
	}
	if all[2].SessionID != "running" || all[3].SessionID != "idle" {
		t.Fatalf("regular rows = %#v, want remaining active-project sessions flat by recency", all[2:])
	}
	for _, row := range append(all[1:2], all[2:]...) {
		if row.ProjectID != "p1" {
			t.Fatalf("active-project sidebar leaked row from another project: %#v", row)
		}
		if row.SessionID == "pinned-idle" && row.ShowProject {
			t.Fatalf("pinned section row should not show project tag: %#v", row)
		}
	}
	for _, row := range all[2:] {
		if row.SessionID == "pinned-idle" {
			t.Fatalf("pinned session duplicated in regular list: %#v", all)
		}
	}

	component.SetPinnedCollapsed(true)
	collapsed := component.DisplayRows(rows, "", "all", "p1")
	if len(collapsed) != 3 || collapsed[0].Kind != PinnedHeaderRow || collapsed[1].SessionID != "running" {
		t.Fatalf("collapsed rows = %#v, want pinned header + regular sessions", collapsed)
	}
	component.SetPinnedCollapsed(false)

	running := component.DisplayRows(rows, "", "running", "p1")
	if len(running) != 1 || running[0].SessionID != "running" {
		t.Fatalf("running filter rows = %#v, want flat running result within active project", running)
	}
	pinned := component.DisplayRows(rows, "", "pinned", "p1")
	if len(pinned) != 1 || pinned[0].SessionID != "pinned-idle" {
		t.Fatalf("pinned filter rows = %#v, want only active-project pinned session once", pinned)
	}
}

func TestSyncSessionButtonsKeepsACPIdentitiesSeparateAndPrunesRemoved(t *testing.T) {
	component := New()
	state := desktopstate.State{
		Projects: []desktopstate.ProjectState{{ID: "p1", Name: "Project"}},
		Sessions: []desktopstate.SessionState{
			{ID: "shared", AgentID: "protonman"},
			{ID: "shared", AgentID: "reviewer"},
		},
	}
	component.SyncSessionButtons(state, 1)
	protonKey := SessionWidgetKey("shared", "protonman")
	reviewerKey := SessionWidgetKey("shared", "reviewer")
	if component.SessionButton(protonKey) == component.SessionButton(reviewerKey) {
		t.Fatal("same ACP session ID shared its sidebar clickable")
	}
	if !component.HasProjectMenuButton("p1") {
		t.Fatal("expected project menu button for p1")
	}
	component.SyncSessionButtons(desktopstate.State{}, 2)
	if component.HasSessionButton(protonKey) || component.HasPinButton(protonKey) || component.HasMenuButton(protonKey) {
		t.Fatal("removed session retained sidebar widget state")
	}
	if component.HasProjectMenuButton("p1") {
		t.Fatal("removed project retained sidebar menu button")
	}
}

func TestRowsOrderSessionsByRecencyAndHideIdleBadges(t *testing.T) {
	activity := time.Date(2026, 9, 26, 8, 0, 0, 0, time.UTC)
	model := Model{
		State: desktopstate.State{
			Projects: []desktopstate.ProjectState{{ID: "project", Name: "Project"}},
			Sessions: []desktopstate.SessionState{
				{ID: "older", ProjectID: "project", AgentID: "protonman", Title: "hi", Status: desktopstate.TaskIdle, LastActivityAt: activity},
				{ID: "newer", ProjectID: "project", AgentID: "protonman", Title: "hi", Status: desktopstate.TaskIdle, LastActivityAt: activity.Add(time.Hour)},
				{ID: "unknown", ProjectID: "project", AgentID: "protonman", Title: "proton", Status: desktopstate.TaskIdle},
			},
		},
	}

	rows := BuildRows(model).Rows()
	if len(rows) != 3 {
		t.Fatalf("rows = %+v, want three flat session rows", rows)
	}
	if rows[0].SessionID != "newer" || rows[1].SessionID != "older" || rows[2].SessionID != "unknown" {
		t.Fatalf("session order = %q, %q, %q; want newest activity first", rows[0].SessionID, rows[1].SessionID, rows[2].SessionID)
	}
	if got := StatusLabel("idle"); got != "" {
		t.Fatalf("idle status label = %q, want hidden", got)
	}
	if got := StatusLabel("waiting_permission"); got != "Needs input" {
		t.Fatalf("permission status label = %q, want Needs input", got)
	}
	if got := StatusLabel("waiting_user"); got != "Needs input" {
		t.Fatalf("user input status label = %q, want Needs input", got)
	}
	if got := StatusLabel("running"); got != "Running" {
		t.Fatalf("running status label = %q, want Running", got)
	}
	if got := StatusLabel("failed"); got != "Failed" {
		t.Fatalf("failed status label = %q, want Failed", got)
	}
	if got := StatusLabel("completed"); got != "" {
		t.Fatalf("completed status label = %q, want empty", got)
	}
	now := activity.Add(3 * time.Minute)
	if got := SessionSubtitle(rows[1], now); got != "3m" {
		t.Fatalf("activity subtitle = %q, want compact 3m", got)
	}
	if got := SessionSubtitle(rows[2], now); got != "" {
		t.Fatalf("session without a timestamp should render no subtitle, got %q", got)
	}

	model.State.Sessions[0].LastActivityAt = activity.Add(2 * time.Hour)
	cache := BuildRows(model)
	model.State.Sessions[0].LastActivityAt = activity.Add(4 * time.Hour)
	if cache.Matches(model) {
		t.Fatal("rows cache matched after a session activity timestamp changed")
	}
}

func indexOfSession(rows []Row, sessionID string) int {
	for i, row := range rows {
		if row.Kind == SessionRow && row.SessionID == sessionID {
			return i
		}
	}
	return -1
}

// The active session keeps its sidebar position when a prompt updates its
// activity timestamp, while other sessions still re-sort by recency.
func TestActiveSessionKeepsPositionWhenItsActivityUpdates(t *testing.T) {
	activity := time.Date(2026, 9, 30, 10, 0, 0, 0, time.UTC)
	model := Model{
		State: desktopstate.State{
			Projects: []desktopstate.ProjectState{{ID: "workspace", Name: "Workspace"}},
			Sessions: []desktopstate.SessionState{
				{ID: "first", ProjectID: "workspace", AgentID: "protonman", Title: "First", LastActivityAt: activity.Add(2 * time.Minute)},
				{ID: "second", ProjectID: "workspace", AgentID: "protonman", Title: "Second", LastActivityAt: activity.Add(time.Minute)},
				{ID: "active", ProjectID: "workspace", AgentID: "protonman", Title: "Active", LastActivityAt: activity},
			},
			ActiveSessionID: "active",
		},
		Revision: 1,
	}
	component := New()

	before := indexOfSession(component.Rows(model), "active")
	if before != 2 {
		t.Fatalf("active session index = %d, want 2", before)
	}

	model.State.Sessions[2].LastActivityAt = activity.Add(time.Hour)
	model.Revision++
	after := indexOfSession(component.Rows(model), "active")
	if after != before {
		t.Fatalf("active session moved from index %d to %d; it must keep its sidebar position", before, after)
	}
}

func TestNonActiveSessionsStillSortByRecency(t *testing.T) {
	activity := time.Date(2026, 9, 30, 10, 0, 0, 0, time.UTC)
	model := Model{
		State: desktopstate.State{
			Projects: []desktopstate.ProjectState{{ID: "workspace", Name: "Workspace"}},
			Sessions: []desktopstate.SessionState{
				{ID: "active", ProjectID: "workspace", AgentID: "protonman", Title: "Active", LastActivityAt: activity},
				{ID: "b", ProjectID: "workspace", AgentID: "protonman", Title: "B", LastActivityAt: activity.Add(time.Minute)},
				{ID: "c", ProjectID: "workspace", AgentID: "protonman", Title: "C", LastActivityAt: activity.Add(2 * time.Minute)},
			},
			ActiveSessionID: "active",
		},
		Revision: 1,
	}
	component := New()
	if got := indexOfSession(component.Rows(model), "active"); got != 2 {
		t.Fatalf("active session index = %d, want 2", got)
	}

	model.State.Sessions[1].LastActivityAt = activity.Add(3 * time.Hour)
	model.Revision++
	rows := component.Rows(model)

	if got := indexOfSession(rows, "active"); got != 2 {
		t.Fatalf("active session index = %d, want 2; it must not move", got)
	}
	b, c := indexOfSession(rows, "b"), indexOfSession(rows, "c")
	if b < 0 || c < 0 || b > c {
		t.Fatalf("session order = %#v, want b re-sorted ahead of c", rows)
	}
}

func TestRowsCacheMatchesIgnoresSelectionChangesToPreventSwapping(t *testing.T) {
	activity := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	modelA := Model{
		State: desktopstate.State{
			Projects: []desktopstate.ProjectState{{ID: "p1", Name: "Project 1"}},
			Sessions: []desktopstate.SessionState{
				{ID: "s1", ProjectID: "p1", AgentID: "protonman", Title: "One", LastActivityAt: activity},
				{ID: "s2", ProjectID: "p1", AgentID: "protonman", Title: "Two", LastActivityAt: activity.Add(time.Minute)},
			},
			ActiveSessionID: "s1",
		},
	}
	cache := BuildRows(modelA)
	if !cache.Matches(modelA) {
		t.Fatal("cache should match identical modelA")
	}

	modelB := modelA
	modelB.State.ActiveSessionID = "s2"
	if !cache.Matches(modelB) {
		t.Fatal("cache should match when only ActiveSessionID changes")
	}
}

func TestClickSessionDoesNotSwapPosition(t *testing.T) {
	activity := time.Date(2026, 9, 30, 10, 0, 0, 0, time.UTC)
	model := Model{
		State: desktopstate.State{
			Projects: []desktopstate.ProjectState{{ID: "workspace", Name: "Workspace"}},
			Sessions: []desktopstate.SessionState{
				{ID: "s1", ProjectID: "workspace", AgentID: "protonman", Title: "First", LastActivityAt: activity},
				{ID: "s2", ProjectID: "workspace", AgentID: "protonman", Title: "Second", LastActivityAt: activity.Add(time.Minute)},
			},
			ActiveSessionID: "s1",
		},
		Revision: 1,
	}
	component := New()

	rows1 := component.Rows(model)
	s2IdxBefore := indexOfSession(rows1, "s2")
	s1IdxBefore := indexOfSession(rows1, "s1")
	if s2IdxBefore != 0 || s1IdxBefore != 1 {
		t.Fatalf("initial order: s2=%d, s1=%d; want s2=0, s1=1", s2IdxBefore, s1IdxBefore)
	}

	model.State.Sessions[0].LastActivityAt = activity.Add(time.Hour)
	model.Revision++
	rows2 := component.Rows(model)
	if indexOfSession(rows2, "s1") != s1IdxBefore {
		t.Fatalf("active session s1 moved when activity updated: %d vs %d", indexOfSession(rows2, "s1"), s1IdxBefore)
	}

	model.State.ActiveSessionID = "s2"
	model.Revision++
	rows3 := component.Rows(model)
	if indexOfSession(rows3, "s2") != s2IdxBefore || indexOfSession(rows3, "s1") != s1IdxBefore {
		t.Fatalf("sessions swapped or moved on click! before: s2=%d, s1=%d; after: s2=%d, s1=%d",
			s2IdxBefore, s1IdxBefore, indexOfSession(rows3, "s2"), indexOfSession(rows3, "s1"))
	}

	model.State.Sessions[1].LastActivityAt = activity.Add(2 * time.Hour)
	model.Revision++
	rows4 := component.Rows(model)
	if indexOfSession(rows4, "s2") != s2IdxBefore || indexOfSession(rows4, "s1") != s1IdxBefore {
		t.Fatalf("sessions swapped or moved when s2 received prompt! before: s2=%d, s1=%d; after: s2=%d, s1=%d",
			s2IdxBefore, s1IdxBefore, indexOfSession(rows4, "s2"), indexOfSession(rows4, "s1"))
	}
}

func TestSortSessionsDeterministicTieBreaker(t *testing.T) {
	model := Model{
		State: desktopstate.State{
			Projects: []desktopstate.ProjectState{{ID: "p1", Name: "Project"}},
			Sessions: []desktopstate.SessionState{
				{ID: "beta", ProjectID: "p1", AgentID: "protonman", Title: "Beta"},
				{ID: "alpha", ProjectID: "p1", AgentID: "protonman", Title: "Alpha"},
				{ID: "gamma", ProjectID: "p1", AgentID: "protonman", Title: "Gamma"},
			},
		},
	}
	rows := BuildRows(model).Rows()
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	if rows[0].SessionID != "alpha" || rows[1].SessionID != "beta" || rows[2].SessionID != "gamma" {
		t.Fatalf("sessions not sorted deterministically by ID: %s, %s, %s", rows[0].SessionID, rows[1].SessionID, rows[2].SessionID)
	}
}

func TestEmptySessionTitleFallsBackToUntitled(t *testing.T) {
	model := Model{
		State: desktopstate.State{
			Projects: []desktopstate.ProjectState{{ID: "p1", Name: "Project"}},
			Sessions: []desktopstate.SessionState{
				{ID: "s1", ProjectID: "p1", AgentID: "protonman", Title: ""},
				{ID: "s2", ProjectID: "p1", AgentID: "protonman", Title: "   "},
			},
		},
	}
	rows := BuildRows(model).Rows()
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}
	for i := 0; i < 2; i++ {
		if rows[i].Title != "Untitled conversation" {
			t.Fatalf("row %d title = %q, want 'Untitled conversation'", i, rows[i].Title)
		}
	}
}

func TestEnsureVisibleAdjustsListPosition(t *testing.T) {
	component := New()
	rows := make([]Row, 20)
	for i := range rows {
		rows[i] = Row{Kind: SessionRow, SessionID: fmt.Sprintf("s%d", i)}
	}

	component.EnsureVisible("s15", rows)
	if component.ScrollPosition().First <= 0 {
		t.Fatalf("expected scroll position to advance for s15, got %d", component.ScrollPosition().First)
	}

	component.EnsureVisible("s2", rows)
	if component.ScrollPosition().First > 2 {
		t.Fatalf("expected scroll position to scroll up for s2, got %d", component.ScrollPosition().First)
	}
}

func TestMatchesQueryMatchesSessionIDAndProjectName(t *testing.T) {
	row := Row{Kind: SessionRow, SessionID: "session-12345-abc", Title: "General Chat", Subtitle: "Protonman", ProjectID: "p1", ProjectName: "Alpha App"}
	if !matchesQuery(row, "12345") {
		t.Fatal("expected matchesQuery to match SessionID substring")
	}
	if !matchesQuery(row, "alpha") {
		t.Fatal("expected matchesQuery to match ProjectName substring")
	}
	if matchesQuery(row, "nonexistent") {
		t.Fatal("expected matchesQuery to not match nonexistent query")
	}
}

func TestActiveProjectIDResolvesFallbacks(t *testing.T) {
	state := desktopstate.State{
		ActiveSessionID: "s2",
		Projects: []desktopstate.ProjectState{
			{ID: "p1", Name: "P1"},
			{ID: "p2", Name: "P2"},
		},
		Sessions: []desktopstate.SessionState{
			{ID: "s1", ProjectID: "p1"},
			{ID: "s2", ProjectID: "p2"},
		},
	}
	if got := activeProjectID(state); got != "p2" {
		t.Fatalf("activeProjectID from active session = %q, want p2", got)
	}
	state.ActiveSessionID = ""
	if got := activeProjectID(state); got != "p1" {
		t.Fatalf("activeProjectID fallback = %q, want p1", got)
	}
	state.ActiveProjectID = "p2"
	if got := activeProjectID(state); got != "p2" {
		t.Fatalf("activeProjectID explicit = %q, want p2", got)
	}
}

func TestCompactWorkspacePathShortensHomeDirectory(t *testing.T) {
	t.Setenv("HOME", "/Users/gg")
	tests := []struct {
		path string
		want string
	}{
		{"/Users/gg/Documents/projectTHORN/proton", "~/Documents/projectTHORN/proton"},
		{"/Users/gg", "~"},
		{"/Users/gg/work/beta", "~/work/beta"},
		{"/opt/workspace/app", "/opt/workspace/app"},
		{"", "No workspace folder"},
	}
	for _, tc := range tests {
		if got := compactWorkspacePath(tc.path); got != tc.want {
			t.Errorf("compactWorkspacePath(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}
