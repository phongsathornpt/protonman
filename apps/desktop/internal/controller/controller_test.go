//go:build desktop_wails

package controller

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func TestSelectProjectAutoSelectsLatestSession(t *testing.T) {
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	ctrl := &controller{
		ctx:       context.Background(),
		histories: make(map[string]HistoryState),
		state: desktopstate.State{
			ActiveProjectID: "p1",
			ActiveSessionID: "p1-old",
			ActiveAgentID:   ProtonmanAgentID,
			Projects: []desktopstate.ProjectState{
				{ID: "p1", Name: "Alpha"},
				{ID: "p2", Name: "Beta"},
			},
			Sessions: []desktopstate.SessionState{
				{ID: "p1-old", ProjectID: "p1", AgentID: ProtonmanAgentID, LastActivityAt: now},
				{ID: "p2-old", ProjectID: "p2", AgentID: ProtonmanAgentID, LastActivityAt: now.Add(-time.Hour)},
				{ID: "p2-new", ProjectID: "p2", AgentID: ProtonmanAgentID, LastActivityAt: now.Add(time.Minute)},
				{ID: "p2-tie-b", ProjectID: "p2", AgentID: ProtonmanAgentID, LastActivityAt: now.Add(2 * time.Minute)},
				{ID: "p2-tie-a", ProjectID: "p2", AgentID: ProtonmanAgentID, LastActivityAt: now.Add(2 * time.Minute)},
			},
		},
	}
	ctrl.SelectProject("p2")
	if ctrl.state.ActiveProjectID != "p2" {
		t.Fatalf("ActiveProjectID = %q, want p2", ctrl.state.ActiveProjectID)
	}
	if ctrl.state.ActiveSessionID != "p2-tie-a" {
		t.Fatalf("ActiveSessionID = %q, want latest p2-tie-a (tie broken by ID)", ctrl.state.ActiveSessionID)
	}

	ctrl.state.Projects = append(ctrl.state.Projects, desktopstate.ProjectState{ID: "empty", Name: "Empty"})
	ctrl.SelectProject("empty")
	if ctrl.state.ActiveProjectID != "empty" {
		t.Fatalf("ActiveProjectID = %q, want empty", ctrl.state.ActiveProjectID)
	}
	if ctrl.state.ActiveSessionID != "" || ctrl.state.ActiveAgentID != "" {
		t.Fatalf("active session = %q/%q, want cleared for empty project", ctrl.state.ActiveAgentID, ctrl.state.ActiveSessionID)
	}
}

func TestProjectSessionsBuildsLiveWorkspaceIndex(t *testing.T) {
	current := desktopstate.State{
		ActiveSessionID: "session-one",
		ActiveProjectID: "old-project",
		Sessions: []desktopstate.SessionState{
			{
				ID:       "session-one",
				Title:    "Existing title",
				Status:   desktopstate.TaskRunning,
				Timeline: []desktopstate.TimelineItem{{ID: "tool-1", Kind: desktopstate.TimelineTool, Title: "read"}},
			},
		},
	}
	next := projectSessions(current, ProtonmanAgentID, []acpSession{
		{ID: "session-one", Cwd: "/workspace/alpha", UpdatedAt: "2026-09-26T08:30:00Z"},
		{ID: "session-two", Cwd: "/workspace/beta", Title: "Beta work"},
	}, "")

	if next.ActiveSessionID != "session-one" {
		t.Fatalf("active session = %q, want session-one", next.ActiveSessionID)
	}
	if next.ActiveProjectID != "workspace:/workspace/alpha" {
		t.Fatalf("active project = %q", next.ActiveProjectID)
	}
	if len(next.Projects) != 2 {
		t.Fatalf("project count = %d, want 2", len(next.Projects))
	}
	if next.Projects[0].Name != "alpha" || next.Projects[1].Name != "beta" {
		t.Fatalf("project order = %q, %q", next.Projects[0].Name, next.Projects[1].Name)
	}
	first := next.Sessions[0]
	if first.Title != "Existing title" || first.Status != desktopstate.TaskRunning {
		t.Fatalf("existing session state was not preserved: %+v", first)
	}
	if len(first.Timeline) != 1 || first.Timeline[0].ID != "tool-1" {
		t.Fatalf("existing timeline was not preserved: %+v", first.Timeline)
	}
	if first.AgentID != ProtonmanAgentID {
		t.Fatalf("agent ID = %q, want %q", first.AgentID, ProtonmanAgentID)
	}
	if want := time.Date(2026, 9, 26, 8, 30, 0, 0, time.UTC); !first.LastActivityAt.Equal(want) {
		t.Fatalf("last activity = %v, want %v", first.LastActivityAt, want)
	}
}

func TestProjectSessionsReplacesMissingSelection(t *testing.T) {
	current := desktopstate.State{
		ActiveSessionID: "removed",
		Sessions:        []desktopstate.SessionState{{ID: "removed"}},
	}
	next := projectSessions(current, ProtonmanAgentID, []acpSession{{ID: "remaining", Cwd: "/workspace/remaining"}}, "")
	if next.ActiveSessionID != "remaining" {
		t.Fatalf("active session = %q, want remaining", next.ActiveSessionID)
	}
	if next.ActiveProjectID != "workspace:/workspace/remaining" {
		t.Fatalf("active project = %q", next.ActiveProjectID)
	}
}

func TestSessionActionsTargetProtonSession(t *testing.T) {
	ctrl := newTestController()
	ref := desktopstate.SessionRef{AgentID: ProtonmanAgentID, SessionID: "session-1"}
	key := desktopSessionStorageKey(ctrl.state, ref)

	ctrl.RenameSession("session-1", "Scoped title")
	if got := ctrl.customTitles[key]; got != "Scoped title" {
		t.Fatalf("scoped title = %q, want Scoped title", got)
	}
	ctrl.TogglePinSession("session-1")
	if !slices.Contains(ctrl.pinnedSessions, key) {
		t.Fatalf("pin state missing proton key: %#v", ctrl.pinnedSessions)
	}
}

func TestDeriveProjectsKeepsOnePrimaryFolder(t *testing.T) {
	projects := deriveProjects([]desktopstate.SessionState{
		{ID: "one", ProjectID: "project", Workspace: "/workspace", AgentID: ProtonmanAgentID},
		{ID: "two", ProjectID: "project", Workspace: "/workspace", AgentID: ProtonmanAgentID},
	})
	if len(projects) != 1 || len(projects[0].Folders) != 1 {
		t.Fatalf("projects = %+v", projects)
	}
	if !projects[0].Folders[0].Primary {
		t.Fatal("project folder must be primary")
	}
}

func TestNewSessionWorkspaceUsesAuthoritativeOverride(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("PROTONMAN_GIO_WORKSPACE", workspace)
	got, err := newSessionWorkspace(desktopstate.State{})
	if err != nil {
		t.Fatal(err)
	}
	// The desktop must return the canonical path: on macOS t.TempDir() lives
	// under /var, which is a symlink to /private/var, and the child keys its
	// session registry on the resolved form.
	want, err := existingWorkspaceDirectory(workspace)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("workspace = %q, want the canonical %q", got, want)
	}
}

func TestNewSessionWorkspaceRejectsMissingOverride(t *testing.T) {
	t.Setenv("PROTONMAN_GIO_WORKSPACE", filepath.Join(t.TempDir(), "missing"))
	if _, err := newSessionWorkspace(desktopstate.State{}); err == nil {
		t.Fatal("expected missing workspace override to fail")
	}
}

func TestResolveACPBinaryFor(t *testing.T) {
	if got := resolveACPBinaryFor("  /custom/protonman  ", "/app/protonman-desktop", func(string) bool { return true }); got != "/custom/protonman" {
		t.Fatalf("override binary = %q", got)
	}
	candidate := filepath.Join(string(filepath.Separator), "app", "libexec", "protonman")
	got := resolveACPBinaryFor("", filepath.Join(string(filepath.Separator), "app", "protonman-desktop"), func(path string) bool {
		return path == candidate
	})
	if got != candidate {
		t.Fatalf("bundled binary = %q, want %q", got, candidate)
	}
	sibling := filepath.Join(string(filepath.Separator), "app", "protonman")
	got = resolveACPBinaryFor("", filepath.Join(string(filepath.Separator), "app", "protonman-desktop"), func(path string) bool {
		return path == sibling
	})
	if got != sibling {
		t.Fatalf("sibling binary = %q, want %q", got, sibling)
	}
	if got := resolveACPBinaryFor("", "", nil); got != "protonman" {
		t.Fatalf("fallback binary = %q", got)
	}
}

func TestCompactErrorPreservesUTF8(t *testing.T) {
	got := compactError(errorString(strings.Repeat("ก", 130)))
	if !utf8.ValidString(got) {
		t.Fatalf("compacted error is not UTF-8: %q", got)
	}
	if utf8.RuneCountInString(got) != 118 {
		t.Fatalf("compacted rune count = %d, want 118", utf8.RuneCountInString(got))
	}
}

func TestShortIDPreservesUTF8(t *testing.T) {
	got := shortID(strings.Repeat("ก", 10))
	if got != strings.Repeat("ก", 8) {
		t.Fatalf("short ID = %q", got)
	}
}

func TestSessionShortIDStripsWorkspacePrefix(t *testing.T) {
	got := sessionShortID("workspace-bd3be76e23805a62-20261229-124125")
	if got != "bd3be76e" {
		t.Fatalf("sessionShortID = %q, want bd3be76e", got)
	}
	if got := sessionShortID("abc123"); got != "abc123" {
		t.Fatalf("sessionShortID short = %q, want abc123", got)
	}
}

func TestCleanSessionTitleStripsImageMarkers(t *testing.T) {
	got := cleanSessionTitle("[IMAGE_TURN] ช่วยตรวจภาพ [Attached Image: image/png]")
	if got != "[IMAGE_TURN] ช่วยตรวจภาพ" {
		t.Fatalf("cleanSessionTitle = %q", got)
	}
	got = cleanSessionTitle("Check [Attached Resource Image: file:///a.png (image/png)] layout")
	if got != "Check layout" {
		t.Fatalf("cleanSessionTitle resource = %q", got)
	}
}

func TestWorkspaceKeyCanonicalizesSymlinkedPaths(t *testing.T) {
	// macOS exposes /var as a symlink to /private/var. The child canonicalizes
	// through EvalSymlinks before hashing, so the desktop must agree or the
	// same directory produces two workspace keys and resume is rejected.
	real := t.TempDir()
	aliasParent := t.TempDir()
	alias := filepath.Join(aliasParent, "alias")
	if err := os.Symlink(real, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	fromAlias := workspaceKey(alias, "session-1")
	fromReal := workspaceKey(real, "session-1")
	if fromAlias != fromReal {
		t.Fatalf("workspace key mismatch:\n via alias = %q\n via real  = %q", fromAlias, fromReal)
	}
}

func TestExistingWorkspaceDirectoryReturnsResolvedPath(t *testing.T) {
	real := t.TempDir()
	aliasParent := t.TempDir()
	alias := filepath.Join(aliasParent, "alias")
	if err := os.Symlink(real, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	got, err := existingWorkspaceDirectory(alias)
	if err != nil {
		t.Fatalf("existingWorkspaceDirectory: %v", err)
	}
	resolvedReal, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatalf("resolve real: %v", err)
	}
	if got != filepath.Clean(resolvedReal) {
		t.Fatalf("workspace = %q, want the canonical %q", got, filepath.Clean(resolvedReal))
	}
}

func TestExistingWorkspaceDirectoryRejectsMissingPath(t *testing.T) {
	if _, err := existingWorkspaceDirectory(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Fatal("expected an error for a missing workspace directory")
	}
}

func TestExistingWorkspaceDirectoryRejectsFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if _, err := existingWorkspaceDirectory(file); err == nil {
		t.Fatal("expected an error for a non-directory workspace path")
	}
}

func TestWorkspaceKeyFallsBackToSessionID(t *testing.T) {
	if got := workspaceKey("  ", "session-9"); got != "session:session-9" {
		t.Fatalf("workspace key = %q", got)
	}
}

func TestSnapshotCachesUntilRevisionChanges(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	controller.state.Sessions[0].Timeline = []desktopstate.TimelineItem{{Kind: desktopstate.TimelineTool, ID: "item", Text: "before"}}
	controller.revision = 1

	first := controller.Snapshot()
	second := controller.Snapshot()
	if &first.State.Sessions[0] != &second.State.Sessions[0] {
		t.Fatal("unchanged controller revision rebuilt the snapshot")
	}

	controller.mu.Lock()
	desktopstate.Apply(&controller.state, desktopstate.Event{
		Kind:      desktopstate.EventTimelineUpserted,
		SessionID: controller.state.ActiveSessionID,
		Item: desktopstate.TimelineItem{
			Kind: desktopstate.TimelineTool,
			ID:   "item",
			Text: "after",
		},
	})
	controller.revision++
	controller.mu.Unlock()

	third := controller.Snapshot()
	fourth := controller.Snapshot()
	if first.State.Sessions[0].Timeline[0].Text != "before" {
		t.Fatalf("cached snapshot changed with controller state: %#v", first.State.Sessions[0].Timeline)
	}
	if third.State.Sessions[0].Timeline[0].Text != "after" {
		t.Fatalf("refreshed snapshot = %#v", third.State.Sessions[0].Timeline)
	}
	if &third.State.Sessions[0] != &fourth.State.Sessions[0] {
		t.Fatal("refreshed controller revision rebuilt the snapshot twice")
	}
}

func TestSnapshotCacheAdvancesForTimelineRevisionWithoutMutatingPriorSnapshot(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	controller.state.Sessions[0].Timeline = []desktopstate.TimelineItem{{Kind: desktopstate.TimelineAssistant, ID: "item", Text: "before"}}
	controller.revision = 1
	prior := controller.Snapshot()

	controller.mu.Lock()
	controller.state.Sessions[0].Timeline[0].Text = "after"
	controller.state.Sessions[0].HistoryTruncated = true
	// Three classified timeline-only bumps: the cache must advance across the
	// whole gap (delta equality), not just a single revision step.
	for range 3 {
		controller.revision++
		controller.timelineRevision++
	}
	if !controller.advanceSnapshotCacheForTimelineLocked("session-1") {
		controller.mu.Unlock()
		t.Fatal("timeline-only revision did not advance the current snapshot cache")
	}
	controller.mu.Unlock()

	current := controller.Snapshot()
	if got := current.State.Sessions[0].Timeline[0].Text; got != "after" {
		t.Fatalf("current cached timeline text = %q, want after", got)
	}
	if !current.State.Sessions[0].HistoryTruncated {
		t.Fatal("current cached snapshot lost the history truncation state")
	}
	if got := prior.State.Sessions[0].Timeline[0].Text; got != "before" {
		t.Fatalf("prior snapshot was mutated by cache advance: %q", got)
	}
	if prior.State.Sessions[0].HistoryTruncated {
		t.Fatal("prior snapshot inherited the new history truncation state")
	}
	if current.Revision != controller.revision {
		t.Fatalf("snapshot revision = %d, controller revision = %d", current.Revision, controller.revision)
	}
}

func TestSnapshotCacheTimelineAdvanceRejectsUnrelatedRevision(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	controller.revision = 1
	controller.Snapshot()

	controller.mu.Lock()
	controller.revision += 2
	advanced := controller.advanceSnapshotCacheForTimelineLocked("session-1")
	controller.mu.Unlock()
	if advanced {
		t.Fatal("timeline cache advanced across unrelated controller revisions")
	}
}

func TestSnapshotReusesUnchangedActiveTimelineAcrossUnrelatedRevisions(t *testing.T) {
	controller := newTestController()
	timeline := make([]desktopstate.TimelineItem, 1024)
	for index := range timeline {
		timeline[index] = desktopstate.TimelineItem{
			Kind: desktopstate.TimelineAssistant,
			ID:   "item-" + strconv.Itoa(index),
			Rev:  uint64(index + 1),
			Text: "payload " + strconv.Itoa(index),
		}
	}
	controller.state.Sessions[0].Timeline = timeline
	controller.revision = 1
	first := controller.Snapshot()

	controller.mu.Lock()
	controller.state.Sessions[0].Title = "Renamed"
	controller.revision++
	controller.mu.Unlock()
	second := controller.Snapshot()

	if second.Revision == first.Revision || second.State.Sessions[0].Title != "Renamed" {
		t.Fatalf("unrelated revision did not rebuild snapshot: revision=%d title=%q", second.Revision, second.State.Sessions[0].Title)
	}
	if len(second.State.Sessions[0].Timeline) != len(timeline) {
		t.Fatalf("timeline length = %d, want %d", len(second.State.Sessions[0].Timeline), len(timeline))
	}
	if &first.State.Sessions[0].Timeline[0] != &second.State.Sessions[0].Timeline[0] {
		t.Fatal("unchanged active timeline was recopied across unrelated revision")
	}

	controller.mu.Lock()
	controller.state.Sessions[0].Timeline[0].Text = "updated"
	controller.state.Sessions[0].Timeline[0].Rev++
	controller.revision++
	controller.timelineRevision++
	controller.mu.Unlock()
	third := controller.Snapshot()

	if got := third.State.Sessions[0].Timeline[0].Text; got != "updated" {
		t.Fatalf("changed timeline snapshot text = %q, want updated", got)
	}
	if got := second.State.Sessions[0].Timeline[0].Text; got != "payload 0" {
		t.Fatalf("prior snapshot was mutated by timeline rebuild: %q", got)
	}
	if &third.State.Sessions[0].Timeline[0] == &second.State.Sessions[0].Timeline[0] {
		t.Fatal("changed timeline reused previous snapshot backing")
	}
}

func TestSnapshotCacheTimelineAdvanceSharesUnchangedTimeline(t *testing.T) {
	controller := newTestController()
	controller.state.Sessions[0].Timeline = []desktopstate.TimelineItem{{
		Kind: desktopstate.TimelineAssistant, ID: "item", Rev: 7, Text: "stable",
	}}
	controller.revision = 1
	prior := controller.Snapshot()

	controller.mu.Lock()
	controller.state.Sessions[0].Subagents = append(controller.state.Sessions[0].Subagents, desktopstate.SubagentState{ID: "child"})
	controller.state.Sessions[0].HistoryTruncated = true
	controller.revision++
	controller.timelineRevision++
	if !controller.advanceSnapshotCacheForTimelineLocked("session-1") {
		controller.mu.Unlock()
		t.Fatal("timeline-only revision did not advance the snapshot cache")
	}
	controller.mu.Unlock()

	current := controller.Snapshot()
	if &prior.State.Sessions[0].Timeline[0] != &current.State.Sessions[0].Timeline[0] {
		t.Fatal("advance recopied an unchanged timeline")
	}
	if len(current.State.Sessions[0].Subagents) != 1 || current.State.Sessions[0].Subagents[0].ID != "child" {
		t.Fatalf("current subagents = %#v", current.State.Sessions[0].Subagents)
	}
	if len(prior.State.Sessions[0].Subagents) != 0 || prior.State.Sessions[0].HistoryTruncated {
		t.Fatal("advance mutated prior snapshot metadata")
	}
}

func TestStreamFlushSnapshotsStayImmutableAcrossSuccessiveFlushes(t *testing.T) {
	controller := newTestController()
	controller.state.Sessions[0].Timeline = []desktopstate.TimelineItem{{
		ID: "assistant-1", Kind: desktopstate.TimelineAssistant, Text: "before",
	}}
	controller.revision = 1
	prior := controller.Snapshot()

	key := messageStreamKey{sessionID: "session-1", kind: "agent_message_chunk"}
	buffer := &messageStreamBuffer{sessionID: key.sessionID, itemID: "assistant-1", kind: desktopstate.TimelineAssistant}
	controller.messageStreamBuffers[key] = buffer
	buffer.text.WriteString("after-1")
	controller.flushMessageStream(key, buffer)
	first := controller.Snapshot()

	buffer.text.WriteString("")
	buffer.text.Reset()
	buffer.text.WriteString("after-2")
	controller.flushMessageStream(key, buffer)
	second := controller.Snapshot()

	if got := first.State.Sessions[0].Timeline[0].Text; got != "after-1" {
		t.Fatalf("first flush snapshot mutated to %q", got)
	}
	if got := prior.State.Sessions[0].Timeline[0].Text; got != "before" {
		t.Fatalf("initial snapshot mutated to %q", got)
	}
	if got := second.State.Sessions[0].Timeline[0].Text; got != "after-2" {
		t.Fatalf("second flush snapshot text = %q, want after-2", got)
	}
}

type errorString string

func (err errorString) Error() string {
	return string(err)
}

func TestControllerCloseDrainsBackgroundTasks(t *testing.T) {
	controller := newTestController()
	completed := false
	controller.spawn(func() {
		time.Sleep(20 * time.Millisecond)
		completed = true
	})

	controller.Close()
	if !completed {
		t.Fatal("expected Close() to wait for spawned background tasks to complete")
	}
}

type failingPrefRepo struct{}

func (f *failingPrefRepo) Load(context.Context) (preferences.DesktopPreferencesState, error) {
	return preferences.DesktopPreferencesState{}, nil
}

func (f *failingPrefRepo) Save(context.Context, preferences.DesktopPreferencesState) error {
	return errors.New("simulated disk full")
}

func TestControllerPersistPreferenceErrorSurfacesInStatus(t *testing.T) {
	controller := newTestController()
	controller.preferences = preferences.NewDesktopPreferences(&failingPrefRepo{})

	notified := false
	controller.onChange = func() { notified = true }

	controller.SetTheme("dark")
	controller.Close()

	snap := controller.Snapshot()
	if !strings.Contains(snap.Status, "Saving preferences failed") {
		t.Fatalf("expected status to contain preference save failure, got %q", snap.Status)
	}
	if !notified {
		t.Fatal("expected notification when preference persistence fails")
	}
}

type inMemoryPrefRepo struct {
	state preferences.DesktopPreferencesState
}

func (m *inMemoryPrefRepo) Load(context.Context) (preferences.DesktopPreferencesState, error) {
	return m.state, nil
}

func (m *inMemoryPrefRepo) Save(_ context.Context, state preferences.DesktopPreferencesState) error {
	m.state = state
	return nil
}

func TestSetAgentAvailableModelsLockedDoesNotDeadlockWithPreferences(t *testing.T) {
	controller := newTestController()
	controller.preferences = preferences.NewDesktopPreferences(&inMemoryPrefRepo{})

	controller.mu.Lock()
	controller.setAgentAvailableModelsLocked("agent-1", []string{"model-a", "model-b"})
	controller.mu.Unlock()

	controller.Close()

	snap := controller.Snapshot()
	if models := snap.AgentAvailableModels["agent-1"]; len(models) != 2 || models[0] != "model-a" {
		t.Fatalf("unexpected available models: %#v", models)
	}
}

func TestSetModelDoesNotDeadlockWithPreferences(t *testing.T) {
	controller := newTestController()
	controller.preferences = preferences.NewDesktopPreferences(&inMemoryPrefRepo{})

	// SetRuntimeModel now persists defaults only after an active session RPC
	// confirms the selection; exercise preference persistence directly here.
	controller.persistAgentDefaultModel(ProtonmanAgentID, "model-test")
	controller.Close()

	snap := controller.Snapshot()
	if snap.AgentDefaultModels[ProtonmanAgentID] != "model-test" {
		t.Fatalf("unexpected default model: %q", snap.AgentDefaultModels[ProtonmanAgentID])
	}
}

func TestDescribePromptFailureRateLimitUsesFriendlyCopy(t *testing.T) {
	raw := errors.New("ACP error -32603: Internal error: stream model round 1: opencode (free) error (rate_limit, FreeUsageLimitError): Free usage limit reached. Free models work in OpenCode (https://opencode.ai); subscribe to OpenCode Go to keep going: https://opencode.ai/go?utm_source=gateway&utm_medium=refusal&utm_campaign=free-limit")
	presentation := describePromptFailure(raw)
	if presentation.Title != "OpenCode Free Limit Reached" {
		t.Fatalf("title = %q", presentation.Title)
	}
	if presentation.Status != "failed" {
		t.Fatalf("status = %q, want failed", presentation.Status)
	}
	if !strings.Contains(presentation.Text, "switch to another model or provider") || !strings.Contains(presentation.Text, "OpenCode Go") {
		t.Fatalf("message missing actionable guidance: %q", presentation.Text)
	}
	if !strings.HasPrefix(presentation.StatusLine, "Prompt failed · OpenCode Free Limit Reached") {
		t.Fatalf("status line = %q", presentation.StatusLine)
	}
	for _, leaked := range []string{"ACP error", "-32603", "stream model round", "FreeUsageLimitError", "utm_"} {
		if strings.Contains(presentation.Text, leaked) || strings.Contains(presentation.Title, leaked) || strings.Contains(presentation.StatusLine, leaked) {
			t.Fatalf("friendly copy leaked %q: %+v", leaked, presentation)
		}
	}
}

func TestDescribePromptFailureGenericRateLimitUsesFriendlyCopy(t *testing.T) {
	for _, raw := range []string{
		"ACP error -32603: provider returned status 429: slow down",
		"provider error (rate_limit): slow down",
		"Too Many Requests",
	} {
		presentation := describePromptFailure(errors.New(raw))
		if presentation.Title != "Rate Limit Exceeded" {
			t.Fatalf("%q: title = %q", raw, presentation.Title)
		}
		if presentation.Status != "failed" || !strings.Contains(presentation.Text, "Wait a moment, then retry") {
			t.Fatalf("%q: presentation = %+v", raw, presentation)
		}
		for _, leaked := range []string{"ACP error", "-32603", "rate_limit"} {
			if strings.Contains(presentation.Text, leaked) {
				t.Fatalf("%q: friendly copy leaked %q: %q", raw, leaked, presentation.Text)
			}
		}
	}
}

func TestDescribePromptFailurePreservesNonRateLimitDetail(t *testing.T) {
	presentation := describePromptFailure(errors.New("ACP error -32603: model is not configured"))
	if presentation.Title != "" || presentation.Status != "" {
		t.Fatalf("non-rate-limit presentation changed layout: %+v", presentation)
	}
	if !strings.Contains(presentation.Text, "Prompt failed: ACP error -32603: model is not configured") {
		t.Fatalf("fallback detail = %q", presentation.Text)
	}
	if !strings.HasPrefix(presentation.StatusLine, "Prompt failed · ") {
		t.Fatalf("fallback status line = %q", presentation.StatusLine)
	}
}

func TestDescribePromptFailureAuthUsesFailedBanner(t *testing.T) {
	presentation := describePromptFailure(errors.New("ACP error -32603: stream model round 1: mockopenai error (authentication, invalid_api_key): Incorrect API key"))
	if presentation.Title != "Authentication failed" || presentation.Status != "failed" {
		t.Fatalf("auth presentation = %+v", presentation)
	}
	if !strings.Contains(presentation.Text, "Settings → Model Providers") {
		t.Fatalf("auth guidance missing: %q", presentation.Text)
	}
}
