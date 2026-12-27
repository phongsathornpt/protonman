package preferences

import (
	"context"
	"fmt"
	"sync"
	"testing"
)

type memoryPreferencesRepo struct {
	mu    sync.Mutex
	state DesktopPreferencesState
}

func (m *memoryPreferencesRepo) Load(ctx context.Context) (DesktopPreferencesState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state, nil
}

func (m *memoryPreferencesRepo) Save(ctx context.Context, s DesktopPreferencesState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state = s
	return nil
}

func TestDesktopPreferencesTogglePin(t *testing.T) {
	ctx := context.Background()
	repo := &memoryPreferencesRepo{}
	prefs := NewDesktopPreferences(repo)

	// Initial load
	_, err := prefs.Load(ctx)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	pinned, err := prefs.TogglePin(ctx, "session-1")
	if err != nil || !pinned {
		t.Fatalf("expected pinned=true, got pinned=%v, err=%v", pinned, err)
	}

	snap := prefs.Snapshot()
	if len(snap.PinnedSessions) != 1 || snap.PinnedSessions[0] != "session-1" {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}

	// Toggle off
	pinned, err = prefs.TogglePin(ctx, "session-1")
	if err != nil || pinned {
		t.Fatalf("expected pinned=false, got pinned=%v, err=%v", pinned, err)
	}
	snap = prefs.Snapshot()
	if len(snap.PinnedSessions) != 0 {
		t.Fatalf("expected 0 pinned sessions, got %+v", snap)
	}
}

func TestDesktopPreferencesCustomTitleAndFilter(t *testing.T) {
	ctx := context.Background()
	repo := &memoryPreferencesRepo{}
	prefs := NewDesktopPreferences(repo)
	_, _ = prefs.Load(ctx)

	if err := prefs.SetCustomTitle(ctx, "sess-1", "Custom Title"); err != nil {
		t.Fatalf("SetCustomTitle: %v", err)
	}
	if err := prefs.SetFilterMode(ctx, "running"); err != nil {
		t.Fatalf("SetFilterMode: %v", err)
	}

	snap := prefs.Snapshot()
	if snap.CustomTitles["sess-1"] != "Custom Title" {
		t.Fatalf("expected custom title, got %v", snap.CustomTitles["sess-1"])
	}
	if snap.FilterMode != "running" {
		t.Fatalf("expected filterMode=running, got %s", snap.FilterMode)
	}

	// Remove session
	if err := prefs.RemoveSession(ctx, "sess-1"); err != nil {
		t.Fatalf("RemoveSession: %v", err)
	}
	snap = prefs.Snapshot()
	if _, ok := snap.CustomTitles["sess-1"]; ok {
		t.Fatal("expected custom title to be removed")
	}
}

func TestDesktopPreferencesSetTheme(t *testing.T) {
	ctx := context.Background()
	repo := &memoryPreferencesRepo{}
	prefs := NewDesktopPreferences(repo)
	_, _ = prefs.Load(ctx)

	if err := prefs.SetTheme(ctx, "slate-dark"); err != nil {
		t.Fatalf("SetTheme: %v", err)
	}

	snap := prefs.Snapshot()
	if snap.Theme != "slate-dark" {
		t.Fatalf("expected theme=slate-dark, got %s", snap.Theme)
	}

	if repo.state.Theme != "slate-dark" {
		t.Fatalf("expected repo theme=slate-dark, got %s", repo.state.Theme)
	}
}

func TestDesktopPreferencesConcurrentWrites(t *testing.T) {
	ctx := context.Background()
	repo := &memoryPreferencesRepo{}
	prefs := NewDesktopPreferences(repo)
	_, _ = prefs.Load(ctx)

	const goroutines = 20
	var wg sync.WaitGroup
	wg.Add(goroutines)

	for i := range goroutines {
		go func(idx int) {
			defer wg.Done()
			sessID := fmt.Sprintf("session-%d", idx)
			_, _ = prefs.TogglePin(ctx, sessID)
			_ = prefs.SetCustomTitle(ctx, sessID, fmt.Sprintf("Title %d", idx))
			_ = prefs.SetTheme(ctx, fmt.Sprintf("theme-%d", idx))
		}(i)
	}
	wg.Wait()

	snap := prefs.Snapshot()
	repo.mu.Lock()
	repoSnap := repo.state
	repo.mu.Unlock()

	if len(snap.PinnedSessions) != goroutines {
		t.Fatalf("expected %d pinned sessions, got %d", goroutines, len(snap.PinnedSessions))
	}
	if len(repoSnap.PinnedSessions) != goroutines {
		t.Fatalf("expected repo to have %d pinned sessions, got %d", goroutines, len(repoSnap.PinnedSessions))
	}
	if len(snap.CustomTitles) != goroutines {
		t.Fatalf("expected %d custom titles, got %d", goroutines, len(snap.CustomTitles))
	}
	if len(repoSnap.CustomTitles) != goroutines {
		t.Fatalf("expected repo to have %d custom titles, got %d", goroutines, len(repoSnap.CustomTitles))
	}
}

func TestDesktopPreferencesRightBarStatePersistsAndPrunes(t *testing.T) {
	ctx := context.Background()
	repo := &memoryPreferencesRepo{}
	prefs := NewDesktopPreferences(repo)
	if _, err := prefs.Load(ctx); err != nil {
		t.Fatalf("Load: %v", err)
	}
	state := DesktopRightBarState{
		Open:             true,
		WidthDp:          412,
		ViewMode:         "Tools",
		ToolsFilter:      "Failed",
		InspectorTab:     9,
		ActiveTerminalID: "term-2",
		ExpandedToolIDs:  []string{"t1", "t1", "", "t2", "too-long-" + string(make([]byte, 200))},
		UserClosed:       true,
	}
	if err := prefs.SetRightBarState(ctx, "session-1", state); err != nil {
		t.Fatalf("SetRightBarState: %v", err)
	}
	if err := prefs.SetRightBarState(ctx, "session-2", DesktopRightBarState{Open: false, UserClosed: true, ToolsCollapsed: true}); err != nil {
		t.Fatalf("SetRightBarState session2: %v", err)
	}
	got := prefs.Snapshot().RightBar["session-1"]
	if !got.Open || got.WidthDp != 412 || got.ViewMode != "tools" || got.ToolsFilter != "failed" || got.InspectorTab != 2 {
		t.Fatalf("normalized state = %+v", got)
	}
	if got.UserClosed {
		t.Fatal("open state must clear UserClosed")
	}
	if len(got.ExpandedToolIDs) != 2 || got.ExpandedToolIDs[0] != "t1" || got.ExpandedToolIDs[1] != "t2" {
		t.Fatalf("expanded ids = %#v, want deduplicated bounded ids", got.ExpandedToolIDs)
	}
	snap := prefs.Snapshot()
	snap.RightBar["session-1"].ExpandedToolIDs[0] = "mutated"
	if prefs.Snapshot().RightBar["session-1"].ExpandedToolIDs[0] != "t1" {
		t.Fatal("Snapshot leaked mutable right-bar slice")
	}
	if err := prefs.RemoveSession(ctx, "session-1"); err != nil {
		t.Fatalf("RemoveSession: %v", err)
	}
	if _, ok := prefs.Snapshot().RightBar["session-1"]; ok {
		t.Fatal("RemoveSession kept right-bar state")
	}

	// Bounded map: overflowing sessions drop deterministic old keys.
	for i := 0; i < 140; i++ {
		key := fmt.Sprintf("bulk-%03d", i)
		_ = prefs.SetRightBarState(ctx, key, DesktopRightBarState{Open: true})
	}
	if count := len(prefs.Snapshot().RightBar); count > 128 {
		t.Fatalf("right bar map len = %d, want <= 128", count)
	}
}

func TestAgentDefaultAndProfileModelsRoundTripAndClear(t *testing.T) {
	ctx := context.Background()
	repo := &memoryPreferencesRepo{}
	prefs := NewDesktopPreferences(repo)

	if err := prefs.SetAgentDefaultModel(ctx, "Antigravity", "gemini-2.5-flash"); err != nil {
		t.Fatalf("SetAgentDefaultModel: %v", err)
	}
	if err := prefs.SetAgentProfileModel(ctx, "Agility", "claude-sonnet-4"); err != nil {
		t.Fatalf("SetAgentProfileModel: %v", err)
	}
	snap := prefs.Snapshot()
	if snap.AgentDefaultModels["antigravity"] != "gemini-2.5-flash" {
		t.Fatalf("AgentDefaultModels = %#v", snap.AgentDefaultModels)
	}
	if snap.AgentProfileModels["agility"] != "claude-sonnet-4" {
		t.Fatalf("AgentProfileModels = %#v", snap.AgentProfileModels)
	}
	if err := prefs.SetAgentDefaultModel(ctx, "antigravity", ""); err != nil {
		t.Fatalf("clear SetAgentDefaultModel: %v", err)
	}
	if err := prefs.SetAgentProfileModel(ctx, "agility", ""); err != nil {
		t.Fatalf("clear SetAgentProfileModel: %v", err)
	}
	snap = prefs.Snapshot()
	if _, ok := snap.AgentDefaultModels["antigravity"]; ok {
		t.Fatalf("expected antigravity default model cleared, got %#v", snap.AgentDefaultModels)
	}
	if _, ok := snap.AgentProfileModels["agility"]; ok {
		t.Fatalf("expected agility profile model cleared, got %#v", snap.AgentProfileModels)
	}
}

func TestDesktopPreferencesExpandedProjectsRoundTripAndBounds(t *testing.T) {
	ctx := context.Background()
	repo := &memoryPreferencesRepo{}
	prefs := NewDesktopPreferences(repo)
	if _, err := prefs.Load(ctx); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if prefs.Snapshot().ExpandedProjectsSet {
		t.Fatal("fresh preferences should have ExpandedProjectsSet=false")
	}

	if err := prefs.SetExpandedProjects(ctx, []string{" p1 ", "p1", "", "p2", "too-long-" + string(make([]byte, 200))}); err != nil {
		t.Fatalf("SetExpandedProjects: %v", err)
	}
	snap := prefs.Snapshot()
	if !snap.ExpandedProjectsSet {
		t.Fatal("expected ExpandedProjectsSet=true after save")
	}
	if len(snap.ExpandedProjects) != 2 || snap.ExpandedProjects[0] != "p1" || snap.ExpandedProjects[1] != "p2" {
		t.Fatalf("ExpandedProjects = %#v, want [p1 p2]", snap.ExpandedProjects)
	}
	snap.ExpandedProjects[0] = "mutated"
	if prefs.Snapshot().ExpandedProjects[0] != "p1" {
		t.Fatal("Snapshot leaked mutable ExpandedProjects slice")
	}

	// Explicit empty slice preserves ExpandedProjectsSet=true.
	if err := prefs.SetExpandedProjects(ctx, nil); err != nil {
		t.Fatalf("SetExpandedProjects nil: %v", err)
	}
	snap = prefs.Snapshot()
	if !snap.ExpandedProjectsSet || len(snap.ExpandedProjects) != 0 {
		t.Fatalf("expected explicit empty expanded set, got set=%v ids=%#v", snap.ExpandedProjectsSet, snap.ExpandedProjects)
	}

	// Bounds to maxPersistedExpandedProjects.
	many := make([]string, 0, 80)
	for i := range 80 {
		many = append(many, fmt.Sprintf("proj-%02d", i))
	}
	_ = prefs.SetExpandedProjects(ctx, many)
	if got := len(prefs.Snapshot().ExpandedProjects); got != maxPersistedExpandedProjects {
		t.Fatalf("bounded expanded len = %d, want %d", got, maxPersistedExpandedProjects)
	}
}
