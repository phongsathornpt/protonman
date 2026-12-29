//go:build desktop_wails

package controller

import (
	"encoding/json"
	"testing"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
)

func sessionUpdateEvent(t *testing.T, sessionID string, update map[string]any) acpclient.Event {
	t.Helper()
	params, err := json.Marshal(map[string]any{"sessionId": sessionID, "update": update})
	if err != nil {
		t.Fatal(err)
	}
	return acpclient.Event{Method: "session/update", Params: params}
}

func TestHandleACPStandardSubagentUpdate(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "subagent_update",
		"sessionId":     "child-1",
		"title":         "Strength",
		"description":   "Implement ACP fixes",
		"state":         map[string]any{"state": "running"},
		"_meta":         map[string]any{"protonman": map[string]any{"summary": "editing files"}},
	}))
	if got := controller.state.Sessions[0].Subagents; len(got) != 1 ||
		got[0].ID != "child-1" || got[0].Profile != "strength" ||
		got[0].Task != "Implement ACP fixes" || got[0].Status != "running" ||
		got[0].Summary != "editing files" {
		t.Fatalf("subagent state = %#v", got)
	}

	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "subagent_update",
		"sessionId":     "child-1",
		"state":         map[string]any{"state": "idle", "stopReason": "end_turn"},
	}))
	got := controller.state.Sessions[0].Subagents
	if len(got) != 1 || got[0].Status != "completed" || got[0].Profile != "strength" ||
		got[0].Task != "Implement ACP fixes" || got[0].Summary != "editing files" {
		t.Fatalf("updated subagent state = %#v", got)
	}
}

func TestHandleACPCurrentModeUpdateReadsCurrentModeId(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "current_mode_update",
		"currentModeId": "plan",
	}))
	if got := controller.state.Sessions[0].Runtime.PermissionMode; got != "plan" {
		t.Fatalf("permission mode = %q, want plan", got)
	}

	// Older Protonman servers emitted modeId; keep the compatibility fallback.
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "current_mode_update",
		"modeId":        "ask",
	}))
	if got := controller.state.Sessions[0].Runtime.PermissionMode; got != "ask" {
		t.Fatalf("legacy modeId permission mode = %q, want ask", got)
	}
}

func TestHandleACPChildSessionUpdatesDoNotPolluteParentTimeline(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "subagent_update",
		"sessionId":     "child-1",
		"title":         "Agility",
		"description":   "Inspect code",
		"state":         map[string]any{"state": "running"},
	}))
	controller.handleACPEvent(sessionUpdateEvent(t, "child-1", map[string]any{
		"sessionUpdate": "agent_thought_chunk",
		"content":       map[string]any{"type": "text", "text": "child internal thought"},
	}))
	controller.handleACPEvent(sessionUpdateEvent(t, "child-1", map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": "child result"},
	}))
	controller.handleACPEvent(sessionUpdateEvent(t, "child-1", map[string]any{
		"sessionUpdate": "session_message_chunk",
		"messageId":     "msg-1",
		"content":       map[string]any{"type": "text", "text": "incoming task"},
	}))
	controller.mu.Lock()
	controller.flushMessageStreamsLocked("session-1")
	timeline := controller.state.Sessions[0].Timeline
	controller.mu.Unlock()
	if len(timeline) != 0 {
		t.Fatalf("parent timeline = %#v, want child thought/message chunks isolated from parent transcript", timeline)
	}
}

func TestHandleACPChildToolCallsRouteIntoSubagentSteps(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "subagent_update",
		"sessionId":     "child-1",
		"title":         "Agility",
		"description":   "Inspect timeline",
		"state":         map[string]any{"state": "running"},
	}))
	controller.handleACPEvent(sessionUpdateEvent(t, "child-1", map[string]any{
		"sessionUpdate": "tool_call",
		"toolCallId":    "call-1",
		"title":         "Read composer_external_drop.go",
	}))
	controller.handleACPEvent(sessionUpdateEvent(t, "child-1", map[string]any{
		"sessionUpdate": "tool_call_update",
		"toolCallId":    "call-1",
		"status":        "completed",
	}))
	controller.handleACPEvent(sessionUpdateEvent(t, "child-1", map[string]any{
		"sessionUpdate": "tool_call",
		"toolCallId":    "call-2",
		"title":         "Tracing drag-drop hit targets",
	}))
	session := controller.state.Sessions[0]
	if len(session.Timeline) != 0 {
		t.Fatalf("parent timeline = %#v, want child tool calls nested under subagent", session.Timeline)
	}
	if len(session.Subagents) != 1 {
		t.Fatalf("subagents = %#v, want 1", session.Subagents)
	}
	steps := session.Subagents[0].Steps
	if len(steps) != 2 {
		t.Fatalf("steps = %#v, want 2", steps)
	}
	if steps[0].ID != "call-1" || steps[0].Title != "Read composer_external_drop.go" || steps[0].Status != "completed" {
		t.Fatalf("first step = %#v", steps[0])
	}
	if steps[1].ID != "call-2" || steps[1].Status != "running" {
		t.Fatalf("second step = %#v", steps[1])
	}
	controller.handleACPEvent(sessionUpdateEvent(t, "child-1", map[string]any{
		"sessionUpdate": "tool_call",
		"toolCallId":    "call-3",
		"title":         "Wrote patch.go",
		"status":        "completed",
	}))
	steps = controller.state.Sessions[0].Subagents[0].Steps
	if len(steps) != 3 || steps[2].Status != "completed" {
		t.Fatalf("explicit tool_call status overwritten: %#v", steps)
	}
}

func TestHandleACPLiveMessageChunkSetsStartedAt(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": "<think>checking"},
	}))
	timeline := controller.state.Sessions[0].Timeline
	if len(timeline) != 1 || timeline[0].StartedAt.IsZero() {
		t.Fatalf("live assistant chunk StartedAt = %#v, want non-zero", timeline)
	}
	controller.clearMessageStreamsLocked("session-1")
	timeline = controller.state.Sessions[0].Timeline
	if timeline[0].Streaming || timeline[0].FinishedAt.IsZero() {
		t.Fatalf("cleared assistant stream = %#v, want Streaming=false and non-zero FinishedAt", timeline[0])
	}
}
