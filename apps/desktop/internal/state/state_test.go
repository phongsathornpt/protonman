package desktop

import (
	"testing"
	"time"
)

func TestReduceSessionLifecycle(t *testing.T) {
	state := State{Sessions: []SessionState{{ID: "s1", Status: TaskIdle}}}

	state = Reduce(state, Event{Kind: EventPromptQueued, SessionID: "s1"})
	assertStatus(t, state, "s1", TaskQueued)

	state = Reduce(state, Event{Kind: EventPromptStarted, SessionID: "s1"})
	assertStatus(t, state, "s1", TaskRunning)

	state = Reduce(state, Event{Kind: EventPermissionRequested, SessionID: "s1"})
	assertStatus(t, state, "s1", TaskWaitingPermission)

	state = Reduce(state, Event{Kind: EventPermissionResolved, SessionID: "s1"})
	assertStatus(t, state, "s1", TaskRunning)

	state = Reduce(state, Event{Kind: EventPromptCompleted, SessionID: "s1"})
	assertStatus(t, state, "s1", TaskCompleted)
}

func TestReducePreservesIndependentSessionLifecycle(t *testing.T) {
	state := State{Sessions: []SessionState{
		{ID: "a", Status: TaskIdle},
		{ID: "b", Status: TaskIdle},
	}}

	state = Reduce(state, Event{Kind: EventPromptStarted, SessionID: "a"})
	state = Reduce(state, Event{Kind: EventPermissionRequested, SessionID: "b"})

	assertStatus(t, state, "a", TaskRunning)
	assertStatus(t, state, "b", TaskWaitingPermission)
}

func TestReduceSessionSelectionRequiresKnownSession(t *testing.T) {
	state := State{Sessions: []SessionState{{ID: "known"}}}

	state = Reduce(state, Event{Kind: EventSessionSelected, SessionID: "missing"})
	if state.ActiveSessionID != "" {
		t.Fatalf("unknown session selected: %q", state.ActiveSessionID)
	}

	state = Reduce(state, Event{Kind: EventSessionSelected, SessionID: "known"})
	if state.ActiveSessionID != "known" {
		t.Fatalf("active session = %q, want known", state.ActiveSessionID)
	}
}

func TestApplyRoutesCollidingSessionIDsByAgent(t *testing.T) {
	state := State{Sessions: []SessionState{
		{ID: "shared", AgentID: "protonman", Status: TaskIdle},
		{ID: "shared", AgentID: "cline", Status: TaskIdle},
	}}

	Apply(&state, Event{Kind: EventPromptStarted, AgentID: "cline", SessionID: "shared"})
	Apply(&state, Event{
		Kind:      EventTimelineAppended,
		AgentID:   "cline",
		SessionID: "shared",
		Item:      TimelineItem{ID: "cline-message", Kind: TimelineAssistant, Text: "cline output"},
	})

	if state.Sessions[0].Status != TaskIdle || len(state.Sessions[0].Timeline) != 0 {
		t.Fatalf("other agent session changed: %#v", state.Sessions[0])
	}
	if state.Sessions[1].Status != TaskRunning || len(state.Sessions[1].Timeline) != 1 || state.Sessions[1].Timeline[0].Text != "cline output" {
		t.Fatalf("target agent session was not updated: %#v", state.Sessions[1])
	}

	Apply(&state, Event{Kind: EventSessionSelected, AgentID: "cline", SessionID: "shared"})
	if state.ActiveSessionID != "shared" || state.ActiveAgentID != "cline" {
		t.Fatalf("active session ref = (%q,%q), want (cline,shared)", state.ActiveAgentID, state.ActiveSessionID)
	}
	presentation := ClonePresentationState(state)
	if len(presentation.Sessions[0].Timeline) != 0 || len(presentation.Sessions[1].Timeline) != 1 {
		t.Fatalf("presentation detached wrong active session: %#v", presentation.Sessions)
	}
}

func TestReduceDoesNotAliasTimeline(t *testing.T) {
	original := State{Sessions: []SessionState{{
		ID:       "s1",
		Timeline: []TimelineItem{{Kind: TimelineStatus, Text: "original"}},
	}}}

	next := Reduce(original, Event{
		Kind:      EventTimelineAppended,
		SessionID: "s1",
		Item:      TimelineItem{Kind: TimelineAssistant, Text: "new"},
	})

	if len(original.Sessions[0].Timeline) != 1 {
		t.Fatalf("original timeline mutated: %#v", original.Sessions[0].Timeline)
	}
	if len(next.Sessions[0].Timeline) != 2 {
		t.Fatalf("next timeline length = %d, want 2", len(next.Sessions[0].Timeline))
	}
}

func TestReduceTracksPermissionInbox(t *testing.T) {
	state := State{Sessions: []SessionState{{ID: "s1", Status: TaskRunning}}}
	permission := PermissionRequest{
		RequestID: "rpc-7",
		SessionID: "s1",
		Title:     "Bash",
		Options:   []PermissionOption{{ID: "allow", Name: "Allow once", Kind: "allow_once"}},
	}

	state = Reduce(state, Event{Kind: EventPermissionRequested, SessionID: "s1", Permission: permission})
	assertStatus(t, state, "s1", TaskWaitingPermission)
	if len(state.PermissionInbox) != 1 || state.PermissionInbox[0].RequestID != "rpc-7" {
		t.Fatalf("permission inbox = %#v", state.PermissionInbox)
	}

	state = Reduce(state, Event{Kind: EventPermissionRequested, SessionID: "s1", Permission: permission})
	if len(state.PermissionInbox) != 1 {
		t.Fatalf("duplicate permission request added: %#v", state.PermissionInbox)
	}

	state = Reduce(state, Event{Kind: EventPermissionResolved, SessionID: "s1", RequestID: "rpc-7"})
	assertStatus(t, state, "s1", TaskRunning)
	if len(state.PermissionInbox) != 0 {
		t.Fatalf("permission inbox not cleared: %#v", state.PermissionInbox)
	}
}

func TestReduceDoesNotAliasPermissionOptions(t *testing.T) {
	original := State{PermissionInbox: []PermissionRequest{{
		RequestID: "r1",
		Options:   []PermissionOption{{ID: "o1", Name: "Allow once"}},
	}}}

	next := Reduce(original, Event{})
	next.PermissionInbox[0].Options[0].Name = "changed"
	if original.PermissionInbox[0].Options[0].Name != "Allow once" {
		t.Fatal("permission options aliased between states")
	}
}

func TestCloneStateDoesNotAliasNestedData(t *testing.T) {
	original := State{
		Projects: []ProjectState{{ID: "project", Folders: []ProjectFolder{{Path: "/workspace"}}}},
		Sessions: []SessionState{{
			ID:        "session",
			Timeline:  []TimelineItem{{ID: "item"}},
			Subagents: []SubagentState{{ID: "agent"}},
			Context: SessionContextState{
				Todo:   TodoState{Items: []TodoItemState{{ID: "todo"}}},
				Memory: MemoryState{Workspace: []MemoryEntryState{{ID: "memory"}}},
			},
		}},
		PermissionInbox: []PermissionRequest{{RequestID: "permission", Options: []PermissionOption{{ID: "allow"}}}},
		Integrations:    []MCPIntegrationState{{Name: "mcp", Args: []string{"arg"}}},
	}

	clone := CloneState(original)
	clone.Projects[0].Folders[0].Path = "/changed"
	clone.Sessions[0].Timeline[0].ID = "changed"
	clone.Sessions[0].Subagents[0].ID = "changed"
	clone.Sessions[0].Context.Todo.Items[0].ID = "changed"
	clone.Sessions[0].Context.Memory.Workspace[0].ID = "changed"
	clone.PermissionInbox[0].Options[0].ID = "changed"
	clone.Integrations[0].Args[0] = "changed"

	if original.Projects[0].Folders[0].Path != "/workspace" ||
		original.Sessions[0].Timeline[0].ID != "item" ||
		original.Sessions[0].Subagents[0].ID != "agent" ||
		original.Sessions[0].Context.Todo.Items[0].ID != "todo" ||
		original.Sessions[0].Context.Memory.Workspace[0].ID != "memory" ||
		original.PermissionInbox[0].Options[0].ID != "allow" ||
		original.Integrations[0].Args[0] != "arg" {
		t.Fatal("CloneState aliased nested state")
	}
}

func TestClonePresentationStateDetachesRenderedAndNavigationData(t *testing.T) {
	original := State{
		ActiveSessionID: "active",
		Projects: []ProjectState{{
			ID:       "project",
			Folders:  []ProjectFolder{{Path: "/workspace"}},
			AgentIDs: []string{"agent"},
		}},
		Sessions: []SessionState{
			{
				ID:                    "active",
				AdditionalDirectories: []string{"/shared"},
				Timeline:              []TimelineItem{{ID: "item"}},
				HistoryTruncated:      true,
				Subagents:             []SubagentState{{ID: "child"}},
				Context: SessionContextState{
					Todo:   TodoState{Items: []TodoItemState{{ID: "todo"}}},
					Memory: MemoryState{Workspace: []MemoryEntryState{{ID: "memory"}}},
				},
			},
			{
				ID:                    "inactive",
				AgentID:               "agent",
				ProjectID:             "project",
				Title:                 "Inactive session",
				Workspace:             "/inactive",
				LastActivityAt:        time.Date(2026, 10, 2, 10, 0, 0, 0, time.UTC),
				Status:                TaskCompleted,
				HistoryTruncated:      true,
				AdditionalDirectories: []string{"/inactive-shared"},
				Timeline:              []TimelineItem{{ID: "inactive-item"}},
				Subagents:             []SubagentState{{ID: "inactive-child"}},
				Context: SessionContextState{
					Todo:   TodoState{Items: []TodoItemState{{ID: "inactive-todo"}}},
					Memory: MemoryState{Workspace: []MemoryEntryState{{ID: "inactive-memory"}}},
				},
			},
		},
		PermissionInbox: []PermissionRequest{{RequestID: "permission", Options: []PermissionOption{{ID: "allow"}}}},
		Integrations:    []MCPIntegrationState{{Name: "mcp", Args: []string{"arg"}, Env: []string{"KEY=value"}}},
	}

	clone := ClonePresentationState(original)
	clone.Projects[0].Folders[0].Path = "/changed"
	clone.Projects[0].AgentIDs[0] = "changed-agent"
	clone.Sessions[0].AdditionalDirectories[0] = "/changed-shared"
	clone.Sessions[0].Timeline[0].ID = "changed-item"
	clone.Sessions[0].Subagents[0].ID = "changed-child"
	clone.Sessions[0].Context.Todo.Items[0].ID = "changed-todo"
	clone.Sessions[0].Context.Memory.Workspace[0].ID = "changed-memory"
	clone.PermissionInbox[0].Options[0].ID = "changed-permission"
	clone.Integrations[0].Args[0] = "changed-arg"
	clone.Integrations[0].Env[0] = "CHANGED=value"
	inactive := clone.Sessions[1]

	if original.Projects[0].Folders[0].Path != "/workspace" ||
		original.Projects[0].AgentIDs[0] != "agent" ||
		original.Sessions[0].AdditionalDirectories[0] != "/shared" ||
		original.Sessions[0].Timeline[0].ID != "item" ||
		original.Sessions[0].Subagents[0].ID != "child" ||
		original.Sessions[0].Context.Todo.Items[0].ID != "todo" ||
		original.Sessions[0].Context.Memory.Workspace[0].ID != "memory" ||
		original.PermissionInbox[0].Options[0].ID != "allow" ||
		original.Integrations[0].Args[0] != "arg" ||
		original.Integrations[0].Env[0] != "KEY=value" {
		t.Fatal("ClonePresentationState aliased detached state")
	}
	if inactive.ID != "inactive" || inactive.AgentID != "agent" || inactive.ProjectID != "project" || inactive.Title != "Inactive session" || inactive.Status != TaskCompleted || !inactive.LastActivityAt.Equal(time.Date(2026, 10, 2, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("inactive navigation metadata = %+v", inactive)
	}
	if inactive.AdditionalDirectories != nil || inactive.Timeline != nil || inactive.Subagents != nil ||
		inactive.Context.Goal != "" || inactive.Context.Todo.Items != nil || inactive.Context.Memory.Workspace != nil || inactive.Context.Memory.Global != nil ||
		inactive.Runtime != (RuntimeSettingsState{}) || !inactive.HistoryTruncated || !clone.Sessions[0].HistoryTruncated {
		t.Fatalf("inactive presentation state retained non-navigation data: %+v", inactive)
	}
}

func TestClonePresentationStateWithActiveTimelineSharesProvidedTimeline(t *testing.T) {
	shared := []TimelineItem{{ID: "shared", Text: "timeline"}}
	original := State{
		ActiveSessionID: "active",
		Sessions: []SessionState{
			{
				ID:                    "active",
				Timeline:              []TimelineItem{{ID: "live", Text: "live"}},
				Subagents:             []SubagentState{{ID: "child"}},
				AdditionalDirectories: []string{"/shared"},
			},
			{ID: "inactive", Timeline: []TimelineItem{{ID: "hidden"}}},
		},
	}

	clone := ClonePresentationStateWithActiveTimeline(original, shared)
	if &clone.Sessions[0].Timeline[0] != &shared[0] {
		t.Fatal("active timeline did not reuse the provided detached slice")
	}
	if len(clone.Sessions[1].Timeline) != 0 {
		t.Fatalf("inactive timeline retained in presentation clone: %#v", clone.Sessions[1].Timeline)
	}
	clone.Sessions[0].Subagents[0].ID = "changed"
	clone.Sessions[0].AdditionalDirectories[0] = "/changed"
	if original.Sessions[0].Subagents[0].ID != "child" || original.Sessions[0].AdditionalDirectories[0] != "/shared" {
		t.Fatal("presentation clone aliased non-timeline active session fields")
	}
}

func TestApplyCopiesEventOwnedSlices(t *testing.T) {
	state := State{Sessions: []SessionState{{ID: "s1"}}}
	todo := TodoState{Items: []TodoItemState{{ID: "todo", Text: "ship"}}}
	memory := MemoryState{Workspace: []MemoryEntryState{{ID: "memory", Value: "keep"}}}
	integrations := []MCPIntegrationState{{Name: "docs", Args: []string{"--stdio"}}}
	permission := PermissionRequest{
		RequestID: "permission",
		Options:   []PermissionOption{{ID: "allow", Name: "Allow"}},
	}
	providers := []ProviderState{
		{ID: "protonman", Name: "Protonman"},
	}

	Apply(&state, Event{Kind: EventSessionContextUpdated, SessionID: "s1", Context: SessionContextState{Todo: todo}})
	Apply(&state, Event{Kind: EventSessionMemoryUpdated, SessionID: "s1", Memory: memory})
	Apply(&state, Event{Kind: EventIntegrationsReplaced, Integrations: integrations})
	Apply(&state, Event{Kind: EventPermissionRequested, SessionID: "s1", Permission: permission})
	Apply(&state, Event{Kind: EventProvidersUpdated, Providers: providers})

	todo.Items[0].Text = "changed"
	memory.Workspace[0].Value = "changed"
	integrations[0].Args[0] = "changed"
	permission.Options[0].Name = "changed"
	providers[0].Name = "changed"

	session := state.Sessions[0]
	if session.Context.Todo.Items[0].Text != "ship" ||
		session.Context.Memory.Workspace[0].Value != "keep" ||
		state.Integrations[0].Args[0] != "--stdio" ||
		state.PermissionInbox[0].Options[0].Name != "Allow" ||
		state.Providers[0].Name != "Protonman" {
		t.Fatalf("Apply retained event-owned slices: %#v", state)
	}
}

func TestCloneStateClonesTimelineAttachments(t *testing.T) {
	original := State{Sessions: []SessionState{{
		ID: "s1",
		Timeline: []TimelineItem{{
			ID: "u1", Kind: TimelineUser,
			Attachments: []AttachmentState{{Name: "mocha.png", Path: "/tmp/mocha.png"}},
		}},
	}}}
	clone := CloneState(original)
	clone.Sessions[0].Timeline[0].Attachments[0].Name = "changed"
	if original.Sessions[0].Timeline[0].Attachments[0].Name != "mocha.png" {
		t.Fatal("CloneState aliased timeline attachments")
	}
}

func assertStatus(t *testing.T, state State, id string, want TaskStatus) {
	t.Helper()
	for _, session := range state.Sessions {
		if session.ID == id {
			if session.Status != want {
				t.Fatalf("session %s status = %q, want %q", id, session.Status, want)
			}
			return
		}
	}
	t.Fatalf("session %s not found", id)
}
