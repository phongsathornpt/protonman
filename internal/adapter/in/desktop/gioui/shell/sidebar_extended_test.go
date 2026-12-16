//go:build desktop || desktop_gio

package shell

import (
	"image"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func testLayoutContext() layout.Context {
	var ops op.Ops
	var router input.Router
	return layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(1180, 760)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Now(),
		Source:      router.Source(),
	}
}

func TestBuildSidebarRowsWithOptions_PinnedAndCustomTitles(t *testing.T) {
	activity := time.Date(2026, 9, 27, 8, 0, 0, 0, time.UTC)
	state := desktopstate.State{
		Projects: []desktopstate.ProjectState{
			{ID: "p1", Name: "Project Alpha"},
			{ID: "p2", Name: "Project Beta"},
		},
		Sessions: []desktopstate.SessionState{
			{ID: "s1", ProjectID: "p1", AgentID: controller.ProtonmanAgentID, Title: "Default S1", Status: desktopstate.TaskIdle, LastActivityAt: activity},
			{ID: "s2", ProjectID: "p1", AgentID: controller.ProtonmanAgentID, Title: "Pinned S2", Status: desktopstate.TaskRunning, LastActivityAt: activity.Add(time.Minute)},
			{ID: "s3", ProjectID: "p2", AgentID: controller.ProtonmanAgentID, Title: "Default S3", Status: desktopstate.TaskCompleted, LastActivityAt: activity.Add(2 * time.Minute)},
		},
	}
	pinnedSessions := []string{"s2"}
	customTitles := map[string]string{"s1": "Custom Title For S1"}

	rows, cache := buildSidebarRowsWithOptions(state, pinnedSessions, customTitles)

	// Flat session projection sorted by recency; project scoping/pinned grouping
	// happens in DisplayRows.
	if len(rows) != 3 {
		t.Fatalf("expected 3 flat session rows, got %d: %#v", len(rows), rows)
	}
	if rows[0].Kind != sidebarSessionRow || rows[0].SessionID != "s3" || rows[0].ProjectName != "Project Beta" {
		t.Fatalf("row 0 = %+v, want newest s3 with project name", rows[0])
	}
	if rows[1].SessionID != "s2" || !rows[1].Pinned {
		t.Fatalf("row 1 = %+v, want pinned s2", rows[1])
	}
	if rows[2].SessionID != "s1" || rows[2].Title != "Custom Title For S1" {
		t.Fatalf("row 2 does not have custom title: %+v", rows[2])
	}

	if !cache.matchesWithOptions(state, pinnedSessions, customTitles) {
		t.Fatal("cache should match original inputs")
	}
	if cache.matchesWithOptions(state, []string{"s1"}, customTitles) {
		t.Fatal("cache should not match when pinned sessions change")
	}
	diffTitles := map[string]string{"s1": "Different Title"}
	if cache.matchesWithOptions(state, pinnedSessions, diffTitles) {
		t.Fatal("cache should not match when custom titles change")
	}
}

func TestSidebarCacheMatchesProtonOnlySessions(t *testing.T) {
	state := desktopstate.State{
		Projects: []desktopstate.ProjectState{{ID: "p1", Name: "Project"}},
		Sessions: []desktopstate.SessionState{{ID: "s1", ProjectID: "p1", AgentID: controller.ProtonmanAgentID, Title: "Review"}},
	}
	_, cache := buildSidebarRowsWithOptions(state, nil, nil)

	if !cache.matchesWithOptions(state, nil, nil) {
		t.Fatal("cache should match identical inputs")
	}
}

func TestSidebarCachePinnedEqualityTreatsNilAndEmptyAlike(t *testing.T) {
	state := desktopstate.State{
		Projects: []desktopstate.ProjectState{{ID: "p1", Name: "Project"}},
		Sessions: []desktopstate.SessionState{{ID: "s1", ProjectID: "p1", AgentID: controller.ProtonmanAgentID, Title: "T"}},
	}
	_, cache := buildSidebarRowsWithOptions(state, nil, nil)

	if !cache.matchesWithOptions(state, []string{}, nil) {
		t.Fatal("nil and empty pinned sets should compare equal")
	}
	if cache.matchesWithOptions(state, []string{"s1"}, nil) {
		t.Fatal("cache matched after the pinned set changed")
	}
}
