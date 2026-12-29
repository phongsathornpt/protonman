//go:build desktop_wails

package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/envconfig"
)

func newTestController() *controller {
	client := &acpclient.Client{}
	profile := DefaultACPAgentProfile()
	return &controller{
		ctx:                 context.Background(),
		state:               desktopstate.State{ActiveSessionID: "session-1", ActiveAgentID: ProtonmanAgentID, Sessions: []desktopstate.SessionState{{ID: "session-1", AgentID: ProtonmanAgentID, Status: desktopstate.TaskIdle}}},
		profile:             CloneACPAgentProfile(profile),
		client:              client,
		connection:          ConnectionConnected,
		status:              "Connected",
		histories:           make(map[string]HistoryState),
		historyStaging:      make(map[string][]desktopstate.Event),
		historyStagingBytes: make(map[string]int), historyStagingTruncated: make(map[string]bool),
		timelineBytes:        make(map[string]int),
		messageStreams:       make(map[messageStreamKey]string),
		messageStreamBuffers: make(map[messageStreamKey]*messageStreamBuffer),
		messageSequence:      make(map[string]uint64),
		permissionWait:       make(map[string]chan string),
	}
}

func sessionChunkEvent(sessionID, kind, text string) acpclient.Event {
	payload := map[string]any{
		"sessionId": sessionID,
		"update": map[string]any{
			"sessionUpdate": kind,
			"content":       map[string]any{"type": "text", "text": text},
		},
	}
	params, _ := json.Marshal(payload)
	return acpclient.Event{Method: "session/update", Params: params}
}

func TestSessionUpdateChunksAccumulate(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	controller.handleACPEvent(sessionChunkEvent("session-1", "user_message_chunk", "Hel"))
	controller.handleACPEvent(sessionChunkEvent("session-1", "user_message_chunk", "lo"))
	controller.handleACPEvent(sessionChunkEvent("session-1", "agent_message_chunk", " Wor"))
	controller.handleACPEvent(sessionChunkEvent("session-1", "agent_message_chunk", "ld"))

	toolParams, _ := json.Marshal(map[string]any{
		"sessionId": "session-1",
		"update": map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    "tool-1",
			"title":         "Read file",
			"status":        "in_progress",
		},
	})
	controller.handleACPEvent(acpclient.Event{Method: "session/update", Params: toolParams})
	controller.handleACPEvent(sessionChunkEvent("session-1", "agent_message_chunk", "Next"))
	controller.mu.Lock()
	controller.flushMessageStreamsLocked("session-1")
	controller.mu.Unlock()

	timeline := controller.state.Sessions[0].Timeline
	if len(timeline) != 4 {
		t.Fatalf("timeline length = %d, want 4: %#v", len(timeline), timeline)
	}
	if timeline[0].Kind != desktopstate.TimelineUser || timeline[0].Text != "Hello" {
		t.Fatalf("user timeline = %#v", timeline[0])
	}
	if timeline[0].Streaming {
		t.Fatal("user message stream remained active after the tool transition")
	}
	if timeline[1].Kind != desktopstate.TimelineAssistant || timeline[1].Text != " World" {
		t.Fatalf("assistant timeline = %#v", timeline[1])
	}
	if timeline[1].Streaming {
		t.Fatal("assistant message stream remained active after the tool transition")
	}
	if timeline[2].ID != "tool-1" || timeline[2].Text != "" {
		t.Fatalf("tool timeline = %#v", timeline[2])
	}
	if timeline[3].Kind != desktopstate.TimelineAssistant || timeline[3].Text != "Next" {
		t.Fatalf("post-tool assistant timeline = %#v", timeline[3])
	}
	if timeline[1].Streaming {
		t.Fatal("tool transition did not complete the prior assistant stream")
	}
	if !timeline[3].Streaming {
		t.Fatal("new assistant stream was not marked active")
	}
	if timeline[0].ID == timeline[1].ID || timeline[1].ID == timeline[3].ID {
		t.Fatalf("message streams reused IDs: %q, %q, %q", timeline[0].ID, timeline[1].ID, timeline[3].ID)
	}
}

func TestAssistantChunksFlushWithoutWaitingForNextProtocolEvent(t *testing.T) {
	controller := newTestController()
	notified := make(chan struct{}, 1)
	controller.onChange = func() {
		select {
		case notified <- struct{}{}:
		default:
		}
	}
	controller.handleACPEvent(sessionChunkEvent("session-1", "agent_message_chunk", "streamed text"))

	select {
	case <-notified:
	case <-time.After(time.Second):
		t.Fatal("streaming text was not flushed to the desktop")
	}
	controller.mu.RLock()
	got := controller.state.Sessions[0].Timeline
	controller.mu.RUnlock()
	if len(got) != 1 || got[0].Text != "streamed text" || !got[0].Streaming {
		t.Fatalf("streaming timeline = %#v", got)
	}
	controller.mu.Lock()
	controller.clearMessageStreamsLocked("session-1")
	controller.mu.Unlock()
}

func TestStreamFlushAdvancesSnapshotCacheAndKeepsPreviousSnapshotImmutable(t *testing.T) {
	controller := newTestController()
	controller.state.Sessions[0].Timeline = []desktopstate.TimelineItem{{
		ID: "assistant-1", Kind: desktopstate.TimelineAssistant, Text: "before",
	}}
	controller.revision = 1
	prior := controller.Snapshot()

	key := messageStreamKey{sessionID: "session-1", kind: "agent_message_chunk"}
	buffer := &messageStreamBuffer{sessionID: key.sessionID, itemID: "assistant-1", kind: desktopstate.TimelineAssistant}
	buffer.text.WriteString("after")
	controller.messageStreamBuffers[key] = buffer
	controller.flushMessageStream(key, buffer)

	current := controller.Snapshot()
	if got := current.State.Sessions[0].Timeline[0].Text; got != "after" {
		t.Fatalf("flushed snapshot text = %q, want after", got)
	}
	if got := prior.State.Sessions[0].Timeline[0].Text; got != "before" {
		t.Fatalf("stream flush mutated a previously returned snapshot: %q", got)
	}
	if current.Revision != prior.Revision+1 {
		t.Fatalf("stream snapshot revision = %d, prior revision = %d", current.Revision, prior.Revision)
	}
}

func TestSessionUpdateTextAcceptsACPContentShapes(t *testing.T) {
	for _, test := range []struct {
		name string
		raw  string
		want string
	}{
		{name: "text block", raw: `{"type":"text","text":"hello"}`, want: "hello"},
		{name: "text block array", raw: `[{"type":"text","text":"hello"}]`, want: "hello"},
		{name: "wrapped update", raw: `[{"type":"content","content":{"type":"text","text":"hello"}}]`, want: "hello"},
		{name: "wrapped object", raw: `{"content":{"type":"text","text":"hello"}}`, want: "hello"},
		{name: "whitespace padded array", raw: " \n [{\"type\":\"text\",\"text\":\"hello\"}] \t", want: "hello"},
		{name: "null", raw: "null", want: ""},
		{name: "unsupported scalar", raw: "true", want: ""},
		{name: "malformed object", raw: "{", want: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := sessionUpdateText(json.RawMessage(test.raw)); got != test.want {
				t.Fatalf("text = %q, want %q", got, test.want)
			}
		})
	}
}

func TestStaleClientEventsAreIgnored(t *testing.T) {
	controller := newTestController()
	controller.handleACPEventFrom(&acpclient.Client{}, sessionChunkEvent("session-1", "agent_message_chunk", "stale"))
	if len(controller.state.Sessions[0].Timeline) != 0 {
		t.Fatalf("stale client event changed state: %#v", controller.state.Sessions[0].Timeline)
	}
}

func TestUnknownSessionEventsDoNotAllocateTransientState(t *testing.T) {
	controller := newTestController()
	controller.handleACPEvent(sessionChunkEvent("removed-session", "agent_message_chunk", "orphaned"))

	if len(controller.messageStreams) != 0 || len(controller.messageSequence) != 0 {
		t.Fatalf("unknown session retained stream state: streams=%v sequence=%v", controller.messageStreams, controller.messageSequence)
	}
	if len(controller.state.Sessions[0].Timeline) != 0 {
		t.Fatalf("unknown session changed visible timeline: %#v", controller.state.Sessions[0].Timeline)
	}
}

func TestUnknownSessionPermissionRequestsAreRejected(t *testing.T) {
	controller := newTestController()
	request := acpclient.Request{
		ID:     json.RawMessage(`"permission-1"`),
		Method: requestPermissionMethod,
		Params: json.RawMessage(`{"sessionId":"removed-session","options":[{"optionId":"allow","name":"Allow"}]}`),
	}
	if _, err := controller.handlePermissionRequest(context.Background(), request); err == nil {
		t.Fatal("permission request for an unknown session was accepted")
	}
	if len(controller.permissionWait) != 0 || len(controller.state.PermissionInbox) != 0 {
		t.Fatalf("unknown permission request retained state: waiters=%v inbox=%v", controller.permissionWait, controller.state.PermissionInbox)
	}
}

func TestSelectSessionRetainsImmediatelyPreviousLoadedHistory(t *testing.T) {
	controller := newTestController()
	controller.client = nil
	controller.state.ActiveSessionID = "session-1"
	controller.state.Sessions = append(controller.state.Sessions, desktopstate.SessionState{
		ID: "session-2", AgentID: ProtonmanAgentID,
		Timeline:  []desktopstate.TimelineItem{{ID: "old", Kind: desktopstate.TimelineAssistant, Text: "cached history"}},
		Subagents: []desktopstate.SubagentState{{ID: "child", Summary: "cached result"}},
		Context:   desktopstate.SessionContextState{Goal: "cached goal", Memory: desktopstate.MemoryState{Workspace: []desktopstate.MemoryEntryState{{Value: "cached memory"}}}},
		Runtime:   desktopstate.RuntimeSettingsState{Model: "cached model"},
	})
	controller.state.Sessions = append(controller.state.Sessions, desktopstate.SessionState{
		ID: "session-3", AgentID: ProtonmanAgentID,
		Timeline: []desktopstate.TimelineItem{{ID: "older", Kind: desktopstate.TimelineAssistant, Text: "older history"}},
	})
	controller.state.Sessions[0].Timeline = []desktopstate.TimelineItem{{ID: "current", Kind: desktopstate.TimelineAssistant, Text: "active history"}}
	controller.state.Sessions[0].Subagents = []desktopstate.SubagentState{{ID: "previous-child", Summary: "previous result"}}
	controller.state.Sessions[0].Context = desktopstate.SessionContextState{
		Goal:   "previous goal",
		Memory: desktopstate.MemoryState{Workspace: []desktopstate.MemoryEntryState{{Value: "previous memory"}}},
	}
	controller.state.Sessions[0].Runtime = desktopstate.RuntimeSettingsState{Model: "previous model"}
	controller.histories["session-1"] = HistoryStateLoaded
	controller.histories["session-2"] = HistoryStateLoaded
	controller.histories["session-3"] = HistoryStateLoaded
	controller.messageStreams[messageStreamKey{sessionID: "session-1", kind: "agent_message_chunk"}] = "stream"

	controller.selectSession("session-2")

	if len(controller.state.Sessions[0].Timeline) != 1 {
		t.Fatalf("previous transcript retained %d items, want 1", len(controller.state.Sessions[0].Timeline))
	}
	if len(controller.state.Sessions[0].Subagents) != 1 {
		t.Fatalf("previous subagent history retained %d items, want 1", len(controller.state.Sessions[0].Subagents))
	}
	if controller.state.Sessions[0].Context.Goal != "previous goal" || len(controller.state.Sessions[0].Context.Memory.Workspace) != 1 || controller.state.Sessions[0].Runtime.Model != "previous model" {
		t.Fatal("previous session inspector state was not retained")
	}
	if controller.histories["session-1"] != HistoryStateLoaded {
		t.Fatalf("previous history state = %v, want loaded", controller.histories["session-1"])
	}
	if controller.state.Sessions[1].Timeline[0].Text != "cached history" {
		t.Fatal("selected session history was evicted")
	}
	if len(controller.state.Sessions[2].Timeline) != 0 || controller.histories["session-3"] != HistoryStateUnloaded {
		t.Fatal("older inactive history was not evicted")
	}
	if _, ok := controller.messageStreams[messageStreamKey{sessionID: "session-1", kind: "agent_message_chunk"}]; ok {
		t.Fatal("inactive stream retained")
	}

	controller.selectSession("session-1")
	if got := controller.state.Sessions[0].Timeline[0].Text; got != "active history" {
		t.Fatalf("reselected session history = %q, want retained history", got)
	}
	if controller.histories["session-1"] != HistoryStateLoaded {
		t.Fatalf("reselected history state = %v, want loaded", controller.histories["session-1"])
	}
}

func TestSelectSessionEvictsPreviousHistoryWhileItCanReceiveUpdates(t *testing.T) {
	controller := newTestController()
	controller.client = nil
	controller.state.ActiveSessionID = "session-1"
	controller.state.Sessions[0].Status = desktopstate.TaskRunning
	controller.state.Sessions[0].Timeline = []desktopstate.TimelineItem{{ID: "current", Kind: desktopstate.TimelineAssistant, Text: "active history"}}
	controller.state.Sessions = append(controller.state.Sessions, desktopstate.SessionState{ID: "session-2", AgentID: ProtonmanAgentID})
	controller.histories["session-1"] = HistoryStateLoaded
	controller.histories["session-2"] = HistoryStateLoaded

	controller.selectSession("session-2")

	if len(controller.state.Sessions[0].Timeline) != 0 || controller.histories["session-1"] != HistoryStateUnloaded {
		t.Fatal("inactive running session history was retained despite dropped updates")
	}
}

func TestApplyStagedHistoryEventsMatchesIncrementalApplication(t *testing.T) {
	events := []desktopstate.Event{
		{
			Kind: desktopstate.EventTimelineAppended, SessionID: "session-a",
			Item: desktopstate.TimelineItem{ID: "assistant-1", Kind: desktopstate.TimelineAssistant, Text: "hello", Streaming: true},
		},
		{
			Kind: desktopstate.EventTimelineUpserted, SessionID: "session-a",
			Item: desktopstate.TimelineItem{ID: "assistant-1", Kind: desktopstate.TimelineAssistant, Text: " world"},
		},
		{
			Kind: desktopstate.EventTimelineAppended, SessionID: "session-a",
			Item: desktopstate.TimelineItem{ID: "tool-1", Kind: desktopstate.TimelineTool, Title: "read", Status: "completed"},
		},
		{
			Kind: desktopstate.EventSubagentUpserted, SessionID: "session-a",
			Subagent: desktopstate.SubagentState{ID: "child-1", Profile: "strength", Summary: "done"},
		},
	}
	incremental := benchmarkController()
	batched := benchmarkController()
	incremental.state.Sessions[0].Timeline = nil
	batched.state.Sessions[0].Timeline = nil

	incremental.mu.Lock()
	for _, event := range events {
		incremental.applyTimelineEventLocked(event)
	}
	incremental.mu.Unlock()
	batched.mu.Lock()
	batched.applyStagedHistoryEventsLocked("session-a", events)
	batched.mu.Unlock()

	if !reflect.DeepEqual(incremental.state.Sessions[0], batched.state.Sessions[0]) {
		t.Fatalf("batched session state differs from incremental application:\n got: %#v\nwant: %#v", batched.state.Sessions[0], incremental.state.Sessions[0])
	}
	if !reflect.DeepEqual(incremental.timelineBytes, batched.timelineBytes) {
		t.Fatalf("batched timeline accounting = %#v, want %#v", batched.timelineBytes, incremental.timelineBytes)
	}
}

func TestInactiveSessionUpdatesDoNotRetainTimeline(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "different-session"
	controller.handleACPEvent(sessionChunkEvent("session-1", "agent_message_chunk", strings.Repeat("old transcript ", 100)))

	if len(controller.state.Sessions[0].Timeline) != 0 {
		t.Fatalf("inactive session retained timeline update: %#v", controller.state.Sessions[0].Timeline)
	}
	if len(controller.messageStreams) != 0 {
		t.Fatalf("inactive session retained stream state: %#v", controller.messageStreams)
	}
}

func TestInactiveLoadingSessionDoesNotRetainStreamUpdates(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	controller.state.Sessions = append(controller.state.Sessions, desktopstate.SessionState{
		ID: "session-2", AgentID: ProtonmanAgentID,
	})
	controller.histories["session-2"] = HistoryStateLoading

	controller.handleACPEvent(sessionChunkEvent("session-2", "agent_message_chunk", strings.Repeat("inactive chunk ", 256)))

	if len(controller.historyStaging["session-2"]) != 0 || controller.historyStagingBytes["session-2"] != 0 {
		t.Fatalf("inactive history load retained staged updates: events=%d bytes=%d", len(controller.historyStaging["session-2"]), controller.historyStagingBytes["session-2"])
	}
	if len(controller.messageStreams) != 0 || len(controller.messageStreamBuffers) != 0 {
		t.Fatalf("inactive history load retained stream state: streams=%v buffers=%v", controller.messageStreams, controller.messageStreamBuffers)
	}
}

func TestSelectingAnotherSessionReleasesInactiveHistoryStaging(t *testing.T) {
	controller := newTestController()
	controller.state.Sessions = append(controller.state.Sessions, desktopstate.SessionState{
		ID: "session-2", AgentID: ProtonmanAgentID,
	})
	controller.histories["session-2"] = HistoryStateLoading
	controller.historyLoads = make(map[string]*sessionHistoryLoad)
	loadCtx, cancelLoad := context.WithCancel(context.Background())
	controller.historyLoads["session-2"] = &sessionHistoryLoad{cancel: cancelLoad}
	controller.historyStaging["session-2"] = []desktopstate.Event{{
		Kind: desktopstate.EventTimelineAppended, SessionID: "session-2",
		Item: desktopstate.TimelineItem{Text: strings.Repeat("x", 1024)},
	}}
	controller.historyStagingBytes["session-2"] = 1200
	controller.historyStagingTruncated["session-2"] = true

	controller.mu.Lock()
	controller.pruneInactiveSessionHistoryLocked("session-1", "")
	controller.mu.Unlock()

	if _, ok := controller.historyStaging["session-2"]; ok {
		t.Fatal("inactive session staging events were retained")
	}
	if _, ok := controller.historyStagingBytes["session-2"]; ok {
		t.Fatal("inactive session staging byte count was retained")
	}
	if _, ok := controller.historyStagingTruncated["session-2"]; ok {
		t.Fatal("inactive session truncation flag was retained")
	}
	if controller.histories["session-2"] != HistoryStateUnloaded {
		t.Fatalf("cancelled history state = %v, want unloaded", controller.histories["session-2"])
	}
	if _, ok := controller.historyLoads["session-2"]; ok {
		t.Fatal("inactive history request was retained")
	}
	select {
	case <-loadCtx.Done():
	default:
		t.Fatal("inactive history request context was not cancelled")
	}
}

func TestPruneSessionRuntimeRemovesEveryTransientEntryForDeletedSessions(t *testing.T) {
	controller := newTestController()
	controller.state.PermissionInbox = []desktopstate.PermissionRequest{{RequestID: "live-permission", SessionID: "session-1"}}
	controller.histories["session-1"] = HistoryStateLoaded
	controller.histories["removed"] = HistoryStateLoaded
	controller.timelineBytes["removed"] = 128
	controller.historyLoads = make(map[string]*sessionHistoryLoad)
	removedLoadCtx, cancelRemovedLoad := context.WithCancel(context.Background())
	controller.historyLoads["removed"] = &sessionHistoryLoad{cancel: cancelRemovedLoad}
	controller.historyStaging["removed"] = []desktopstate.Event{{Kind: desktopstate.EventTimelineAppended}}
	controller.historyStagingBytes["removed"] = 128
	controller.messageSequence["removed"] = 4
	controller.messageSequence["session-1"] = 2
	controller.messageStreams[messageStreamKey{sessionID: "removed", kind: "agent_message_chunk"}] = "old-stream"
	controller.messageStreams[messageStreamKey{sessionID: "session-1", kind: "agent_message_chunk"}] = "live-stream"
	controller.messageStreams[messageStreamKey{agentID: "reviewer", sessionID: "session-1", kind: "agent_message_chunk"}] = "orphaned-colliding-stream"
	controller.messageStreamBuffers[messageStreamKey{agentID: "reviewer", sessionID: "session-1", kind: "agent_message_chunk"}] = &messageStreamBuffer{}
	controller.permissionWait["live-permission"] = make(chan string, 1)
	removedWaiter := make(chan string, 1)
	controller.permissionWait["removed-permission"] = removedWaiter
	questionKey := SessionRefStorageKey(desktopstate.SessionRef{AgentID: "reviewer", SessionID: "removed-question"})
	controller.state.QuestionInbox = []desktopstate.QuestionRequest{{RequestID: questionKey, AgentID: "reviewer", SessionID: "session-1"}}
	questionWaiter := make(chan desktopstate.QuestionResponse, 1)
	if controller.questionWait == nil {
		controller.questionWait = make(map[string]chan desktopstate.QuestionResponse)
	}
	controller.questionWait[questionKey] = questionWaiter
	controller.runtimeMutation = "removed"

	controller.mu.Lock()
	controller.pruneSessionRuntimeLocked()
	controller.mu.Unlock()

	if _, ok := controller.histories["removed"]; ok {
		t.Fatal("deleted session history state was retained")
	}
	if _, ok := controller.historyStaging["removed"]; ok {
		t.Fatal("deleted session staged events were retained")
	}
	if _, ok := controller.historyStagingBytes["removed"]; ok {
		t.Fatal("deleted session staging byte count was retained")
	}
	if _, ok := controller.timelineBytes["removed"]; ok {
		t.Fatal("deleted session timeline byte count was retained")
	}
	if _, ok := controller.historyLoads["removed"]; ok {
		t.Fatal("deleted session history load was retained")
	}
	select {
	case <-removedLoadCtx.Done():
	default:
		t.Fatal("deleted session history load was not cancelled")
	}
	if _, ok := controller.messageSequence["removed"]; ok {
		t.Fatal("deleted session sequence was retained")
	}
	if _, ok := controller.messageStreams[messageStreamKey{sessionID: "removed", kind: "agent_message_chunk"}]; ok {
		t.Fatal("deleted session stream was retained")
	}
	if _, ok := controller.messageStreams[messageStreamKey{sessionID: "session-1", kind: "agent_message_chunk"}]; !ok {
		t.Fatal("live session stream was pruned")
	}
	if _, ok := controller.messageStreams[messageStreamKey{agentID: "reviewer", sessionID: "session-1", kind: "agent_message_chunk"}]; ok {
		t.Fatal("same-ID stream for a removed agent was retained")
	}
	if _, ok := controller.permissionWait["removed-permission"]; ok {
		t.Fatal("orphaned permission waiter was retained")
	}
	if outcome := <-removedWaiter; outcome != "" {
		t.Fatalf("orphaned permission outcome = %q, want cancellation", outcome)
	}
	if controller.permissionWait["live-permission"] == nil {
		t.Fatal("live permission waiter was pruned")
	}
	if len(controller.state.QuestionInbox) != 0 || controller.questionWait[questionKey] != nil {
		t.Fatal("question for a removed agent/session was retained")
	}
	if response := <-questionWaiter; response.Status != "declined" || response.Answer != "session ended" {
		t.Fatalf("orphaned question response = %+v", response)
	}
	if controller.runtimeMutation != "" {
		t.Fatalf("deleted session runtime mutation = %q", controller.runtimeMutation)
	}
}

func TestStaleClientSessionUpdateIgnored(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	stale := &acpclient.Client{}
	controller.handleACPEventFrom(stale, sessionChunkEvent("session-1", "agent_message_chunk", "wrong owner"))
	controller.handleACPEventFrom(controller.client, sessionChunkEvent("session-1", "agent_message_chunk", "owned"))
	controller.mu.Lock()
	controller.flushMessageStreamsLocked("session-1")
	controller.mu.Unlock()

	if len(controller.state.Sessions[0].Timeline) != 1 || controller.state.Sessions[0].Timeline[0].Text != "owned" {
		t.Fatalf("proton timeline = %#v", controller.state.Sessions[0].Timeline)
	}
}

func TestPruneSessionRuntimeCleansQuestionsWithoutPermissionWaiters(t *testing.T) {
	controller := newTestController()
	requestID := SessionRefStorageKey(desktopstate.SessionRef{AgentID: "reviewer", SessionID: "removed"})
	waiter := make(chan desktopstate.QuestionResponse, 1)
	controller.state.QuestionInbox = []desktopstate.QuestionRequest{{RequestID: requestID, AgentID: "reviewer", SessionID: "removed"}}
	controller.questionWait = map[string]chan desktopstate.QuestionResponse{requestID: waiter}

	controller.mu.Lock()
	controller.pruneSessionRuntimeLocked()
	controller.mu.Unlock()

	if len(controller.state.QuestionInbox) != 0 {
		t.Fatalf("orphaned question inbox = %#v, want empty", controller.state.QuestionInbox)
	}
	if _, ok := controller.questionWait[requestID]; ok {
		t.Fatal("orphaned question waiter was retained without permission waiters")
	}
	select {
	case response := <-waiter:
		if response.Status != "declined" || response.Answer != "session ended" {
			t.Fatalf("orphaned question response = %+v, want session-ended decline", response)
		}
	default:
		t.Fatal("orphaned question waiter was not released")
	}
}

func TestFinishSessionHistoryAppliesStagedEvents(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	controller.contextRefresh = &sessionRefreshTracker{inFlight: map[string]bool{"session-1": true}}
	controller.memoryRefresh = &sessionRefreshTracker{inFlight: map[string]bool{"session-1": true}}
	controller.runtimeRefresh = &sessionRefreshTracker{inFlight: map[string]bool{"session-1": true}}
	controller.skillsRefresh = &sessionRefreshTracker{inFlight: map[string]bool{"session-1": true}}
	client := controller.client
	controller.histories["session-1"] = HistoryStateLoading
	controller.historyStaging["session-1"] = []desktopstate.Event{{
		Kind:      desktopstate.EventTimelineAppended,
		SessionID: "session-1",
		Item:      desktopstate.TimelineItem{ID: "history-1", Kind: desktopstate.TimelineAssistant, Text: "history "},
	}, {
		Kind:      desktopstate.EventTimelineUpserted,
		SessionID: "session-1",
		Item:      desktopstate.TimelineItem{ID: "history-1", Kind: desktopstate.TimelineAssistant, Text: "loaded", Streaming: true},
	}}

	controller.finishSessionHistoryLoad(client, "session-1", nil)

	if got := controller.histories["session-1"]; got != HistoryStateLoaded {
		t.Fatalf("history state = %v, want loaded", got)
	}
	if got := controller.state.Sessions[0].Timeline; len(got) != 1 || got[0].Text != "history loaded" || got[0].Streaming {
		t.Fatalf("staged history = %#v", got)
	}
	if len(controller.historyStaging["session-1"]) != 0 {
		t.Fatalf("history staging was not cleared: %#v", controller.historyStaging["session-1"])
	}
}

func TestHistoryReplayChunksBecomeSeparateTimelineItems(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	controller.contextRefresh = &sessionRefreshTracker{inFlight: map[string]bool{"session-1": true}}
	controller.memoryRefresh = &sessionRefreshTracker{inFlight: map[string]bool{"session-1": true}}
	controller.runtimeRefresh = &sessionRefreshTracker{inFlight: map[string]bool{"session-1": true}}
	controller.skillsRefresh = &sessionRefreshTracker{inFlight: map[string]bool{"session-1": true}}
	controller.histories["session-1"] = HistoryStateLoading

	// Replay sends one whole stored message per notification; consecutive
	// assistant messages must not merge into a single timeline item.
	controller.handleACPEvent(sessionChunkEvent("session-1", "agent_message_chunk", "Historical tool read failed [permission_denied]: no permission prompt is configured"))
	controller.handleACPEvent(sessionChunkEvent("session-1", "agent_message_chunk", "Historical tool git failed [permission_denied]: no permission prompt is configured"))
	controller.handleACPEvent(sessionChunkEvent("session-1", "agent_message_chunk", "file README.md"))

	controller.finishSessionHistoryLoad(controller.client, "session-1", nil)

	got := controller.state.Sessions[0].Timeline
	if len(got) != 3 {
		t.Fatalf("replayed timeline items = %d, want 3 separate items: %#v", len(got), got)
	}
	wantTools := []struct {
		name, status, text string
	}{
		{"read", "failed", "[permission_denied]: no permission prompt is configured"},
		{"git", "failed", "[permission_denied]: no permission prompt is configured"},
	}
	for index, want := range wantTools {
		item := got[index]
		if item.Kind != desktopstate.TimelineTool || item.Title != want.name || item.Status != want.status ||
			item.Text != want.text || !item.Historical || item.Streaming {
			t.Fatalf("item %d = %#v, want historical tool %q %s %q", index, item, want.name, want.status, want.text)
		}
	}
	if last := got[2]; last.Kind != desktopstate.TimelineAssistant || last.Text != "file README.md" || last.Historical {
		t.Fatalf("item 2 = %#v, want assistant message", last)
	}
}

func TestHistoryReplayProjectsDiskUsageSessionAsExpandedToolItems(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	controller.histories["session-1"] = HistoryStateLoading

	dfOutput := "Filesystem        Size    Used   Avail Capacity iused ifree %iused  Mounted on\n" +
		"/dev/disk3s1     228Gi   203Gi   413Mi   100%    3.9M  4.2M   48%   /System/Volumes/Data\n"
	homeOutput := "/Users/gg\ngg\nHOME: /Users/gg\n"
	duOutput := "129G\t/Users/gg\n 36G\t/Users/gg/Library\n 16G\t/Users/gg/Documents\n"

	controller.handleACPEvent(sessionChunkEvent("session-1", "user_message_chunk", "smell disk space, list top ten who use too much dispace"))
	controller.handleACPEvent(sessionChunkEvent("session-1", "agent_message_chunk", "Historical tool bash result:\n"+dfOutput))
	controller.handleACPEvent(sessionChunkEvent("session-1", "agent_message_chunk", "Historical tool bash result:\n"+homeOutput))
	controller.handleACPEvent(sessionChunkEvent("session-1", "agent_message_chunk", "Historical tool bash result:\n"+duOutput))

	controller.finishSessionHistoryLoad(controller.client, "session-1", nil)

	got := controller.state.Sessions[0].Timeline
	if len(got) != 4 {
		t.Fatalf("timeline items = %d, want prompt + 3 historical bash tools: %#v", len(got), got)
	}
	if got[0].Kind != desktopstate.TimelineUser || got[0].Text != "smell disk space, list top ten who use too much dispace" {
		t.Fatalf("prompt item = %#v", got[0])
	}
	wantOutputs := []string{dfOutput, homeOutput, duOutput}
	for index, wantText := range wantOutputs {
		item := got[index+1]
		if item.Kind != desktopstate.TimelineTool || item.Title != "bash" || item.Status != "completed" ||
			item.Text != wantText || !item.Historical || item.Streaming {
			t.Fatalf("tool item %d = %#v, want expanded historical bash output", index, item)
		}
		if item.ID == "" {
			t.Fatalf("tool item %d has empty ID", index)
		}
	}
}

func TestFinishSessionHistoryTrimsOverflowedStagingToRecentEvents(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	controller.contextRefresh = &sessionRefreshTracker{inFlight: map[string]bool{"session-1": true}}
	controller.memoryRefresh = &sessionRefreshTracker{inFlight: map[string]bool{"session-1": true}}
	controller.runtimeRefresh = &sessionRefreshTracker{inFlight: map[string]bool{"session-1": true}}
	controller.skillsRefresh = &sessionRefreshTracker{inFlight: map[string]bool{"session-1": true}}
	controller.histories["session-1"] = HistoryStateLoading
	controller.stageHistoryEventLocked("session-1", desktopstate.Event{
		Kind: desktopstate.EventTimelineAppended, SessionID: "session-1",
		Item: desktopstate.TimelineItem{Kind: desktopstate.TimelineAssistant, Text: strings.Repeat("x", maxHistoryStagingBytes)},
	})
	controller.stageHistoryEventLocked("session-1", desktopstate.Event{
		Kind: desktopstate.EventTimelineAppended, SessionID: "session-1",
		Item: desktopstate.TimelineItem{Kind: desktopstate.TimelineAssistant, Text: "kept recent"},
	})

	controller.finishSessionHistoryLoad(controller.client, "session-1", nil)

	if controller.histories["session-1"] != HistoryStateLoaded {
		t.Fatalf("history state = %v, want loaded", controller.histories["session-1"])
	}
	if got := controller.state.Sessions[0].Timeline; len(got) != 1 || got[0].Text != "kept recent" {
		t.Fatalf("recent staged history = %#v", got)
	}
	if !controller.state.Sessions[0].HistoryTruncated {
		t.Fatal("truncated history did not set the presentation notice")
	}
	if controller.historyStagingBytes["session-1"] != 0 || len(controller.historyStaging["session-1"]) != 0 {
		t.Fatal("history staging retained data after completion")
	}
}

func TestTrustedPruneKeepsByteAccountingAccurate(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	text := strings.Repeat("y", 1024)
	for index := 0; index < maxSessionTimelineItems+64; index++ {
		controller.applyTimelineEventLocked(desktopstate.Event{
			Kind:      desktopstate.EventTimelineAppended,
			SessionID: "session-1",
			Item: desktopstate.TimelineItem{
				ID:   fmt.Sprintf("item-%d", index),
				Kind: desktopstate.TimelineAssistant,
				Text: text,
			},
		})
	}

	session := controller.state.Sessions[0]
	if len(session.Timeline) > maxSessionTimelineItems {
		t.Fatalf("retained items = %d, limit %d", len(session.Timeline), maxSessionTimelineItems)
	}
	if got, want := controller.timelineBytes["session-1"], retainedTimelineBytes(session.Timeline); got != want {
		t.Fatalf("trusted byte accounting = %d, actual retained = %d", got, want)
	}
	if !session.HistoryTruncated {
		t.Fatal("trusted prune did not flag truncated history")
	}
}

func TestActiveTimelineRetentionIsBounded(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	items := make([]desktopstate.TimelineItem, maxSessionTimelineItems)
	for index := range items {
		items[index] = desktopstate.TimelineItem{
			ID: fmt.Sprintf("item-%d", index), Kind: desktopstate.TimelineAssistant,
			Text: strings.Repeat("x", 1024),
		}
	}
	controller.state.Sessions[0].Timeline = items
	controller.timelineBytes["session-1"] = timelineSize(items)

	controller.applyTimelineEventLocked(desktopstate.Event{
		Kind: desktopstate.EventTimelineAppended, SessionID: "session-1",
		Item: desktopstate.TimelineItem{ID: "newest", Kind: desktopstate.TimelineAssistant, Text: "latest"},
	})

	retained := controller.state.Sessions[0].Timeline
	if len(retained) > maxSessionTimelineItems || controller.timelineBytes["session-1"] > maxSessionTimelineBytes {
		t.Fatalf("timeline bounds exceeded: items=%d bytes=%d", len(retained), controller.timelineBytes["session-1"])
	}
	if len(retained) == 0 || retained[len(retained)-1].ID != "newest" {
		t.Fatal("newest timeline item was not retained")
	}
	if !controller.state.Sessions[0].HistoryTruncated {
		t.Fatal("timeline trimming did not set the presentation notice")
	}
}

func TestDesktopHistoryRetentionSoak(t *testing.T) {
	var previousRetained uint64
	for cycle := range 3 {
		retained := desktopHistoryRetentionSoakCycle(t)
		if cycle > 0 {
			delta := int64(retained) - int64(previousRetained)
			if delta < 0 {
				delta = -delta
			}
			if delta > 8<<20 {
				t.Fatalf("retained heap changed by %d bytes between soak cycles", delta)
			}
		}
		previousRetained = retained
	}
}

func desktopHistoryRetentionSoakCycle(t *testing.T) uint64 {
	t.Helper()
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	controller := newTestController()
	textTail := strings.Repeat("x", 504)
	for index := 0; index < 120_000; index++ {
		text := fmt.Sprintf("%08d%s", index, textTail)
		controller.mu.Lock()
		event, ok := controller.eventsForSessionUpdateLocked(sessionUpdatePayload{SessionID: "session-1"}, desktopstate.SessionUpdate{
			SessionID: "session-1", Kind: "agent_message_chunk", Text: text,
		})
		if !ok {
			controller.mu.Unlock()
			t.Fatal("assistant stream event was rejected")
		}
		controller.appendMessageChunkLocked("session-1", "agent_message_chunk", event)
		controller.stageHistoryEventLocked("session-1", desktopstate.Event{
			Kind: desktopstate.EventTimelineAppended, SessionID: "session-1",
			Item: desktopstate.TimelineItem{ID: fmt.Sprintf("history-%d", index), Kind: desktopstate.TimelineAssistant, Text: strings.Clone(text)},
		})
		controller.mu.Unlock()
	}
	controller.mu.Lock()
	controller.clearMessageStreamsLocked("session-1")
	controller.mu.Unlock()

	if got := len(controller.state.Sessions[0].Timeline); got > maxSessionTimelineItems {
		t.Fatalf("soak timeline items = %d, limit %d", got, maxSessionTimelineItems)
	}
	if got := controller.timelineBytes["session-1"]; got > maxSessionTimelineBytes {
		t.Fatalf("soak timeline bytes = %d, limit %d", got, maxSessionTimelineBytes)
	}
	if len(controller.state.Sessions[0].Timeline) == 0 || len(controller.state.Sessions[0].Timeline[0].Text) > maxMessageStreamBytes {
		got := 0
		if len(controller.state.Sessions[0].Timeline) > 0 {
			got = len(controller.state.Sessions[0].Timeline[0].Text)
		}
		t.Fatalf("soak active stream bytes = %d, limit %d", got, maxMessageStreamBytes)
	}
	if len(controller.messageStreams) != 0 || len(controller.messageStreamBuffers) != 0 {
		t.Fatal("completed stream retained timer or buffer state")
	}
	if got := len(controller.historyStaging["session-1"]); got > maxHistoryStagingEvents {
		t.Fatalf("soak staged events = %d, limit %d", got, maxHistoryStagingEvents)
	}
	if got := controller.historyStagingBytes["session-1"]; got > maxHistoryStagingBytes {
		t.Fatalf("soak staged bytes = %d, limit %d", got, maxHistoryStagingBytes)
	}

	runtime.GC()
	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(controller)
	growth := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("heap alloc before=%d after=%d delta=%d bytes", before.HeapAlloc, after.HeapAlloc, growth)
	if growth > 24<<20 {
		t.Fatalf("retained heap grew by %d bytes after capped history soak", growth)
	}
	return after.HeapAlloc
}

func TestFinishSessionHistoryDiscardsFailedAndStaleEvents(t *testing.T) {
	for _, test := range []struct {
		name       string
		client     agentTransport
		loadErr    error
		wantStatus string
	}{
		{name: "failed", client: &acpclient.Client{}, loadErr: errors.New("load failed"), wantStatus: "Session history failed"},
		{name: "stale client", client: &acpclient.Client{}, loadErr: nil, wantStatus: "Session history failed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			controller := newTestController()
			current := controller.client
			client := current
			if test.name == "stale client" {
				client = test.client
			}
			controller.histories["session-1"] = HistoryStateLoading
			controller.historyStaging["session-1"] = []desktopstate.Event{{
				Kind:      desktopstate.EventTimelineAppended,
				SessionID: "session-1",
				Item:      desktopstate.TimelineItem{Kind: desktopstate.TimelineAssistant, Text: "discard me"},
			}}
			controller.finishSessionHistoryLoad(client, "session-1", test.loadErr)

			if got := controller.histories["session-1"]; got != HistoryStateUnloaded {
				t.Fatalf("history state = %v, want unloaded", got)
			}
			if len(controller.state.Sessions[0].Timeline) != 0 {
				t.Fatalf("discarded history was applied: %#v", controller.state.Sessions[0].Timeline)
			}
			if !strings.Contains(controller.status, test.wantStatus) {
				t.Fatalf("status = %q, want prefix %q", controller.status, test.wantStatus)
			}
		})
	}
}

func TestSendPromptDoesNotMutateBusySession(t *testing.T) {
	for _, test := range []struct {
		name       string
		status     desktopstate.TaskStatus
		load       HistoryState
		wantReason string
	}{
		{name: "busy", status: desktopstate.TaskRunning, wantReason: "wait for the active turn"},
		{name: "history loading", status: desktopstate.TaskIdle, load: HistoryStateLoading, wantReason: "history"},
	} {
		t.Run(test.name, func(t *testing.T) {
			controller := newTestController()
			controller.state.ActiveSessionID = "session-1"
			controller.state.Sessions[0].Status = test.status
			controller.histories["session-1"] = test.load

			if reason := controller.SendExpandedPrompt(ExpandedPrompt{DisplayText: "do not send", TurnPrompt: "do not send"}); !strings.Contains(reason, test.wantReason) {
				t.Fatalf("blocked reason = %q, want substring %q", reason, test.wantReason)
			}

			if got := controller.state.Sessions[0].Status; got != test.status {
				t.Fatalf("status = %q, want %q", got, test.status)
			}
			if len(controller.state.Sessions[0].Timeline) != 0 {
				t.Fatalf("busy prompt changed timeline: %#v", controller.state.Sessions[0].Timeline)
			}
			if !strings.Contains(controller.status, "Prompt not sent") {
				t.Fatalf("controller status = %q, want the blocked-prompt notice", controller.status)
			}
		})
	}
}

func TestSendPromptRejectsWorkspaceFromAnotherSession(t *testing.T) {
	controller := newTestController()
	workspace := t.TempDir()
	t.Setenv("PROTONMAN_GIO_WORKSPACE", workspace)
	otherKey := sessionWorkspaceKey(t.TempDir())
	sessionID := "workspace-" + otherKey + "-20261217-000000.000000000-0123456789abcdef"
	controller.state.ActiveSessionID = sessionID
	controller.state.Sessions[0].ID = sessionID
	controller.state.Sessions[0].WorkspaceKey = otherKey

	if reason := controller.SendExpandedPrompt(ExpandedPrompt{DisplayText: "do not send", TurnPrompt: "do not send"}); !strings.Contains(reason, "workspace") {
		t.Fatalf("blocked reason = %q, want workspace error", reason)
	}
	if got := controller.state.Sessions[0].Workspace; got != "" {
		t.Fatalf("session workspace = %q, want empty fallback rejected", got)
	}
	if len(controller.state.Sessions[0].Timeline) != 0 {
		t.Fatalf("mismatched workspace prompt changed timeline: %#v", controller.state.Sessions[0].Timeline)
	}
}

func TestWorkspaceMatchesSession(t *testing.T) {
	workspace := t.TempDir()
	resolved := canonicalWorkspacePath(workspace)
	key := sessionWorkspaceKey(resolved)
	session := desktopstate.SessionState{
		ID:           "workspace-" + key + "-20261217-000000.000000000-0123456789abcdef",
		WorkspaceKey: key,
	}
	if !workspaceMatchesSession(session, workspace) {
		t.Fatalf("workspace %q did not match key %q", workspace, key)
	}
	if workspaceMatchesSession(session, t.TempDir()) {
		t.Fatal("unrelated workspace matched session key")
	}
	if !workspaceMatchesSession(desktopstate.SessionState{ID: "session-1"}, workspace) {
		t.Fatal("keyless session should accept an existing workspace")
	}
}

func TestHandlePermissionRequestReturnsSelectedOutcome(t *testing.T) {
	controller := newTestController()
	controller.state.Sessions[0].Title = "Cline ACP"
	controller.state.Sessions[0].Status = desktopstate.TaskRunning
	request := acpclient.Request{
		ID:     json.RawMessage("7"),
		Method: requestPermissionMethod,
		Params: json.RawMessage(`{"sessionId":"session-1","toolCall":{"toolCallId":"tool-1","title":"Run command: go test ./...","kind":"execute","status":"pending","rawInput":{"command":"go test ./..."}},"options":[{"optionId":"allow_once","name":"Allow once","kind":"allow_once"},{"optionId":"allow_always","name":"Allow always","kind":"allow_always"},{"optionId":"reject_once","name":"Reject","kind":"reject_once"}]}`),
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	result := make(chan any, 1)
	errs := make(chan error, 1)
	go func() {
		value, err := controller.handlePermissionRequest(ctx, request)
		result <- value
		errs <- err
	}()

	deadline := time.Now().Add(time.Second)
	for {
		controller.mu.RLock()
		ready := len(controller.state.PermissionInbox) == 1
		controller.mu.RUnlock()
		if ready {
			controller.mu.RLock()
			permission := controller.state.PermissionInbox[0]
			status := controller.status
			controller.mu.RUnlock()
			if permission.Title != "Run command: go test ./..." || permission.Command != "go test ./..." {
				t.Fatalf("Cline permission details = title %q command %q", permission.Title, permission.Command)
			}
			if len(permission.Options) != 3 || permission.Options[0].ID != "allow_once" || permission.Options[1].ID != "allow_always" || permission.Options[2].ID != "reject_once" {
				t.Fatalf("Cline permission options = %#v", permission.Options)
			}
			if status != "Permission required · Cline ACP" {
				t.Fatalf("Cline permission status = %q", status)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("permission request was not projected")
		}
		time.Sleep(time.Millisecond)
	}

	controller.mu.RLock()
	reqID := controller.state.PermissionInbox[0].RequestID
	controller.mu.RUnlock()
	controller.ResolvePermission(reqID, "allow_once")
	select {
	case err := <-errs:
		if err != nil {
			t.Fatalf("permission handler error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("permission handler did not return")
	}
	value := <-result
	outcome, ok := value.(map[string]any)["outcome"].(map[string]any)
	if !ok || outcome["outcome"] != "selected" || outcome["optionId"] != "allow_once" {
		t.Fatalf("permission response = %#v", value)
	}
	if len(controller.state.PermissionInbox) != 0 {
		t.Fatalf("permission inbox was not cleared: %#v", controller.state.PermissionInbox)
	}
	if got := controller.state.Sessions[0].Status; got != desktopstate.TaskRunning {
		t.Fatalf("session status = %q, want running", got)
	}
	if len(controller.state.Sessions[0].Timeline) == 0 {
		t.Fatal("expected audit timeline item after permission resolved, got none")
	}
	if controller.state.Sessions[0].Timeline[0].Kind != desktopstate.TimelinePermission {
		t.Fatalf("expected TimelinePermission, got %v", controller.state.Sessions[0].Timeline[0].Kind)
	}
}

func TestPermissionDetailIsBounded(t *testing.T) {
	detail := permissionDetail(map[string]any{"input": strings.Repeat("x", maxPermissionDetailBytes*2)})
	if len(detail) > maxPermissionDetailBytes {
		t.Fatalf("permission detail length = %d, unexpectedly large", len(detail))
	}
	if !strings.Contains(detail, "truncated") {
		t.Fatalf("permission detail does not indicate truncation: %q", detail[len(detail)-32:])
	}
	detail = permissionDetail(map[string]any{"input": strings.Repeat("ก", maxPermissionDetailBytes)})
	if !utf8.ValidString(detail) {
		t.Fatalf("permission detail is not valid UTF-8: %q", detail)
	}
}

func TestPermissionDetailSummarizesStructuredToolCall(t *testing.T) {
	detail := permissionDetail(map[string]any{
		"name":     "edit",
		"kind":     "edit",
		"effect":   "mutating",
		"rawInput": map[string]any{"action": "replace", "filePath": "internal/server/router.go"},
	})
	if strings.Contains(detail, "{") || strings.Contains(detail, "Tool request:") {
		t.Fatalf("expected concise summary without raw JSON, got %q", detail)
	}
	for _, want := range []string{"Action: replace", "File: internal/server/router.go", "Effect: mutating"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("summary %q missing %q", detail, want)
		}
	}
}

func TestLogSessionLoadTimingReportsServerStages(t *testing.T) {
	t.Setenv(envconfig.Timing, "1")
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)

	meta := json.RawMessage(`{"protonman":{"timings":{"totalUs":12345,"replayUs":4000,"replayMessages":256,"diskLoadUs":900}}}`)
	request := &sessionHistoryLoad{startedAt: time.Now().Add(-20 * time.Millisecond), serverMeta: meta}
	logSessionLoadTiming("session-1", request, nil)

	out := buf.String()
	if !strings.Contains(out, "[TIMING] session/load") {
		t.Fatalf("timing log missing header: %q", out)
	}
	if !strings.Contains(out, "(256 messages)") {
		t.Fatalf("timing log missing replay message count: %q", out)
	}
	if !strings.Contains(out, "diskLoad=900µs") && !strings.Contains(out, "diskLoad=1ms") {
		t.Fatalf("timing log missing disk load stage: %q", out)
	}
}

func TestLogSessionLoadTimingSilentWhenDisabled(t *testing.T) {
	t.Setenv(envconfig.Timing, "")
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)

	logSessionLoadTiming("session-1", &sessionHistoryLoad{startedAt: time.Now()}, nil)
	logSessionLoadTiming("session-1", nil, errors.New("boom"))

	if strings.Contains(buf.String(), "[TIMING]") {
		t.Fatalf("timing log emitted while disabled: %q", buf.String())
	}
}

func TestSessionHistoryLoadParamsDeferModelDiscovery(t *testing.T) {
	controller := newTestController()
	params := controller.sessionHistoryLoadParams("session-1", "/workspace", []string{"/workspace/extra"})
	encoded, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Meta struct {
			Protonman struct {
				DeferModelDiscovery bool `json:"deferModelDiscovery"`
			} `json:"protonman"`
		} `json:"_meta"`
	}
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	if !got.Meta.Protonman.DeferModelDiscovery {
		t.Fatalf("session history load metadata = %s, want deferred model discovery", encoded)
	}
	if params["sessionId"] != "session-1" || params["cwd"] != "/workspace" {
		t.Fatalf("session history load params lost session/workspace: %#v", params)
	}
}

func TestTimelineItemIndexRepairsStaleCache(t *testing.T) {
	session := &desktopstate.SessionState{Timeline: []desktopstate.TimelineItem{
		{ID: "a", Kind: desktopstate.TimelineAssistant},
		{ID: "b", Kind: desktopstate.TimelineTool},
		{ID: "c", Kind: desktopstate.TimelineAssistant},
	}}
	buffer := &messageStreamBuffer{sessionID: "s", itemID: "c", kind: desktopstate.TimelineAssistant, index: -1}

	if got := timelineItemIndex(session, buffer); got != 2 || buffer.index != 2 {
		t.Fatalf("initial lookup = %d (cached %d), want 2", got, buffer.index)
	}

	// Prepend an item: the cached index stays in range but now points at a
	// different item, so the scan must repair it.
	session.Timeline = append([]desktopstate.TimelineItem{{ID: "z", Kind: desktopstate.TimelineUser}}, session.Timeline...)
	if got := timelineItemIndex(session, buffer); got != 3 || buffer.index != 3 {
		t.Fatalf("repaired lookup = %d (cached %d), want 3", got, buffer.index)
	}

	// Drop the front: the cached index falls out of range and is repaired.
	session.Timeline = session.Timeline[2:]
	if got := timelineItemIndex(session, buffer); got != 1 || buffer.index != 1 {
		t.Fatalf("shifted lookup = %d (cached %d), want 1", got, buffer.index)
	}

	// Item removed entirely.
	session.Timeline = nil
	if got := timelineItemIndex(session, buffer); got != -1 || buffer.index != -1 {
		t.Fatalf("missing lookup = %d (cached %d), want -1", got, buffer.index)
	}
}

func TestFlushMessageStreamUsesRepairedIndex(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	controller.state.Sessions[0].Timeline = []desktopstate.TimelineItem{
		{ID: "user-1", Kind: desktopstate.TimelineUser, Text: "hi"},
		{ID: "assistant-1", Kind: desktopstate.TimelineAssistant, Text: "before"},
	}
	key := messageStreamKey{sessionID: "session-1", kind: "agent_message_chunk"}
	buffer := &messageStreamBuffer{sessionID: "session-1", itemID: "assistant-1", kind: desktopstate.TimelineAssistant, index: 1}
	buffer.text.WriteString("before after")
	controller.messageStreamBuffers[key] = buffer

	// Shift the timeline so the buffer's cached index is stale before the flush.
	controller.state.Sessions[0].Timeline = append([]desktopstate.TimelineItem{
		{ID: "note-0", Kind: desktopstate.TimelineStatus, Text: "note"},
	}, controller.state.Sessions[0].Timeline...)

	controller.mu.Lock()
	changed := controller.flushMessageStreamLocked(buffer)
	controller.mu.Unlock()
	if !changed {
		t.Fatal("flush against a shifted timeline reported no change")
	}

	var flushed *desktopstate.TimelineItem
	for index := range controller.state.Sessions[0].Timeline {
		if controller.state.Sessions[0].Timeline[index].ID == "assistant-1" {
			flushed = &controller.state.Sessions[0].Timeline[index]
		}
	}
	if flushed == nil || flushed.Text != "before after" || !flushed.Streaming {
		t.Fatalf("flushed item = %#v", flushed)
	}
	if buffer.index != 2 {
		t.Fatalf("buffer index after flush = %d, want 2", buffer.index)
	}
}

func TestUpsertTimelineItemLockedMergeAndAppend(t *testing.T) {
	session := &desktopstate.SessionState{Timeline: []desktopstate.TimelineItem{
		{ID: "assistant-1", Kind: desktopstate.TimelineAssistant, Text: "hello"},
	}}

	c := &controller{}
	delta := c.upsertTimelineItemLocked(session, desktopstate.TimelineItem{
		ID: "assistant-1", Kind: desktopstate.TimelineAssistant, Text: " world",
	})
	if len(session.Timeline) != 1 || session.Timeline[0].Text != "hello world" {
		t.Fatalf("merged timeline = %#v", session.Timeline)
	}
	if session.Timeline[0].Rev == 0 {
		t.Fatalf("merged timeline item has no revision: %#v", session.Timeline[0])
	}
	mergedRev := session.Timeline[0].Rev
	if want := len(" world"); delta != want {
		t.Fatalf("merge delta = %d, want %d", delta, want)
	}

	appended := desktopstate.TimelineItem{ID: "tool-1", Kind: desktopstate.TimelineTool, Title: "read", Status: "completed"}
	before := len(session.Timeline)
	if delta := c.upsertTimelineItemLocked(session, appended); delta != timelineItemSize(appended) {
		t.Fatalf("append delta = %d, want %d", delta, timelineItemSize(appended))
	}
	if len(session.Timeline) != before+1 || session.Timeline[before].ID != "tool-1" {
		t.Fatalf("appended timeline = %#v", session.Timeline)
	}
	if rev := session.Timeline[before].Rev; rev == 0 || rev == mergedRev {
		t.Fatalf("appended timeline item revision = %d, want fresh non-zero distinct from merged %d", rev, mergedRev)
	}
}

func TestIsSessionActive(t *testing.T) {
	for _, tc := range []struct {
		name      string
		state     desktopstate.State
		sessionID string
		agentID   string
		want      bool
	}{
		{
			name:      "exact match",
			state:     desktopstate.State{ActiveSessionID: "s1", ActiveAgentID: ProtonmanAgentID},
			sessionID: "s1",
			agentID:   ProtonmanAgentID,
			want:      true,
		},
		{
			name:      "empty active agent matches protonman",
			state:     desktopstate.State{ActiveSessionID: "s1", ActiveAgentID: ""},
			sessionID: "s1",
			agentID:   ProtonmanAgentID,
			want:      true,
		},
		{
			name:      "protonman active agent matches empty agent",
			state:     desktopstate.State{ActiveSessionID: "s1", ActiveAgentID: ProtonmanAgentID},
			sessionID: "s1",
			agentID:   "",
			want:      true,
		},
		{
			name:      "custom agent matches",
			state:     desktopstate.State{ActiveSessionID: "s1", ActiveAgentID: "reviewer"},
			sessionID: "s1",
			agentID:   "reviewer",
			want:      true,
		},
		{
			name:      "different session id fails",
			state:     desktopstate.State{ActiveSessionID: "s2", ActiveAgentID: ProtonmanAgentID},
			sessionID: "s1",
			agentID:   ProtonmanAgentID,
			want:      false,
		},
		{
			name:      "different agent id fails",
			state:     desktopstate.State{ActiveSessionID: "s1", ActiveAgentID: "reviewer"},
			sessionID: "s1",
			agentID:   ProtonmanAgentID,
			want:      false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := isSessionActive(tc.state, tc.sessionID, tc.agentID); got != tc.want {
				t.Fatalf("isSessionActive = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFinishSessionHistoryLoadCancelledDoesNotSetStatus(t *testing.T) {
	controller := newTestController()
	current := controller.client
	controller.status = "Connected"
	controller.histories["session-1"] = HistoryStateLoading

	controller.finishSessionHistoryLoad(current, "session-1", context.Canceled)

	if got := controller.histories["session-1"]; got != HistoryStateUnloaded {
		t.Fatalf("history state = %v, want unloaded", got)
	}
	if status := controller.status; status != "Connected" {
		t.Fatalf("status = %q, want Connected (should not report failure on cancellation)", status)
	}
}

func TestFinishSessionHistoryInactiveSessionFailureDoesNotCorruptActiveStatus(t *testing.T) {
	controller := newTestController()
	current := controller.client
	controller.state.ActiveSessionID = "session-2"
	controller.state.Sessions = append(controller.state.Sessions, desktopstate.SessionState{
		ID:      "session-2",
		AgentID: ProtonmanAgentID,
		Status:  desktopstate.TaskIdle,
	})
	controller.status = "Connected"
	controller.histories["session-1"] = HistoryStateLoading

	controller.finishSessionHistoryLoad(current, "session-1", errors.New("network failure"))

	if got := controller.histories["session-1"]; got != HistoryStateUnloaded {
		t.Fatalf("session-1 history state = %v, want unloaded", got)
	}
	if status := controller.status; status != "Connected" {
		t.Fatalf("active session status = %q, want Connected (inactive session error should not corrupt active session status)", status)
	}
}

func TestFindWorkspaceForSession(t *testing.T) {
	dir := t.TempDir()
	wsKey := sessionWorkspaceKey(dir)

	state := desktopstate.State{
		Projects: []desktopstate.ProjectState{
			{
				ID: "project-1",
				Folders: []desktopstate.ProjectFolder{
					{Path: dir, Primary: true},
				},
			},
		},
	}

	// Preserves existing workspace
	sessWithWs := desktopstate.SessionState{ID: "s1", Workspace: "/custom/path"}
	if got := findWorkspaceForSession(state, sessWithWs); got != "/custom/path" {
		t.Fatalf("got %q, want /custom/path", got)
	}

	// Finds matching folder by session WorkspaceKey
	sessWithKey := desktopstate.SessionState{ID: "s2", WorkspaceKey: wsKey}
	if got := findWorkspaceForSession(state, sessWithKey); got != dir {
		t.Fatalf("got %q, want %q", got, dir)
	}

	// Does not force mismatching default workspace
	sessWithOtherKey := desktopstate.SessionState{ID: "s3", WorkspaceKey: "0123456789abcdef"}
	if got := findWorkspaceForSession(state, sessWithOtherKey); got != "" {
		t.Fatalf("got %q, want empty string for mismatching workspace key", got)
	}
}

// Inspector refreshes must not compete with an in-flight session/load in the
// per-session ACP request lane; history completion triggers them afterward.
func TestInspectorRefreshSkipsWhileSessionHistoryLoads(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	controller.histories["session-1"] = HistoryStateLoading

	controller.RefreshActiveSession(true)

	if controller.contextRefresh != nil || controller.memoryRefresh != nil || controller.runtimeRefresh != nil || controller.skillsRefresh != nil {
		t.Fatal("inspector refresh trackers were started while session history was still loading")
	}
}

func TestControllerCloseReleasesRuntimeStateAndClientTerminals(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	controller := newTestController()
	controller.ctx = ctx
	controller.cancel = cancel
	controller.state.Sessions = append(controller.state.Sessions, desktopstate.SessionState{ID: "session-2", AgentID: ProtonmanAgentID})
	controller.state.Sessions[0].Timeline = []desktopstate.TimelineItem{{ID: "live", Text: "payload"}}
	controller.state.Sessions[0].Subagents = []desktopstate.SubagentState{{ID: "sub-1"}}
	controller.histories["session-1"] = HistoryStateLoaded
	controller.historyStaging["session-1"] = []desktopstate.Event{{Kind: desktopstate.EventTimelineAppended}}
	controller.historyStagingBytes["session-1"] = 64
	controller.historyStagingTruncated["session-1"] = true
	controller.timelineBytes["session-1"] = 128
	controller.messageSequence["session-1"] = 7
	streamKey := messageStreamKey{sessionID: "session-1", kind: "agent_message_chunk"}
	controller.messageStreams[streamKey] = "item-1"
	controller.messageStreamBuffers[streamKey] = &messageStreamBuffer{itemID: "item-1", timer: time.NewTimer(time.Hour)}
	controller.permissionWait["perm-1"] = make(chan string, 1)
	controller.questionWait = map[string]chan desktopstate.QuestionResponse{"q-1": make(chan desktopstate.QuestionResponse, 1)}
	controller.compactionSummaries = map[string]compactionSummaryState{"compaction-1": {sessionID: "session-1", text: "summary"}}
	controller.pendingElicitations = map[string]pendingElicitation{"elicit-1": {sessionID: "session-1", itemID: "item-1"}}
	controller.rightBarStates = map[string]preferences.DesktopRightBarState{"session-1": {}}
	controller.terminalActive = map[string]string{"session-1": "term-1"}
	controller.terminals = map[string]*desktopTerminal{"term-1": {sessionID: "session-1"}}
	loadCtx, cancelLoad := context.WithCancel(context.Background())
	controller.historyLoads = map[string]*sessionHistoryLoad{"session-1": {cancel: cancelLoad}}
	controller.contextRefresh = newSessionRefreshTracker(time.Minute)
	controller.contextRefresh.begin("session-1", true, time.Now())
	controller.snapshotCache = SnapshotCache{valid: true, revision: 1}

	controller.Close()

	controller.servicesMu.Lock()
	terminals := controller.terminals
	controller.servicesMu.Unlock()
	if terminals != nil {
		t.Fatalf("Close retained client terminals: %#v", terminals)
	}
	if len(controller.histories) != 0 || len(controller.historyStaging) != 0 || len(controller.historyStagingBytes) != 0 || len(controller.historyStagingTruncated) != 0 || len(controller.timelineBytes) != 0 {
		t.Fatal("Close retained session history state")
	}
	if len(controller.historyLoads) != 0 {
		t.Fatal("Close retained history loads")
	}
	select {
	case <-loadCtx.Done():
	default:
		t.Fatal("Close did not cancel history load context")
	}
	if len(controller.messageStreams) != 0 || len(controller.messageStreamBuffers) != 0 || len(controller.messageSequence) != 0 {
		t.Fatal("Close retained message stream state")
	}
	if len(controller.permissionWait) != 0 || len(controller.questionWait) != 0 || len(controller.compactionSummaries) != 0 || len(controller.pendingElicitations) != 0 {
		t.Fatal("Close retained pending protocol state")
	}
	if len(controller.rightBarStates) != 0 || len(controller.terminalActive) != 0 {
		t.Fatal("Close retained per-session UI state")
	}
	for _, session := range controller.state.Sessions {
		if len(session.Timeline) != 0 || len(session.Subagents) != 0 {
			t.Fatalf("Close retained session content for %q", session.ID)
		}
	}
	if controller.snapshotCache.valid {
		t.Fatal("Close retained snapshot cache")
	}
	controller.contextRefresh.mu.Lock()
	refreshEntries := len(controller.contextRefresh.last) + len(controller.contextRefresh.inFlight)
	controller.contextRefresh.mu.Unlock()
	if refreshEntries != 0 {
		t.Fatal("Close retained refresh tracker state")
	}
	if snap := controller.Snapshot(); snap.Status != "Connected" {
		t.Fatalf("Snapshot after Close status = %q, want Connected", snap.Status)
	}
}

func TestDeleteSessionReleasesTransientRuntimeState(t *testing.T) {
	controller := newTestController()
	controller.state.Sessions = append(controller.state.Sessions, desktopstate.SessionState{ID: "session-2", AgentID: ProtonmanAgentID, Status: desktopstate.TaskIdle})
	controller.state.ActiveSessionID = "session-2"
	controller.histories["session-1"] = HistoryStateLoaded
	controller.histories["session-2"] = HistoryStateLoaded
	controller.historyStaging["session-1"] = []desktopstate.Event{{Kind: desktopstate.EventTimelineAppended}}
	controller.historyStaging["session-2"] = []desktopstate.Event{{Kind: desktopstate.EventTimelineAppended}}
	controller.historyStagingBytes["session-1"] = 64
	controller.historyStagingBytes["session-2"] = 32
	controller.historyStagingTruncated["session-1"] = true
	controller.historyStagingTruncated["session-2"] = false
	controller.timelineBytes["session-1"] = 128
	controller.timelineBytes["session-2"] = 256
	load1Ctx, cancelLoad1 := context.WithCancel(context.Background())
	load2Ctx, cancelLoad2 := context.WithCancel(context.Background())
	defer cancelLoad2()
	controller.historyLoads = map[string]*sessionHistoryLoad{
		"session-1": {cancel: cancelLoad1},
		"session-2": {cancel: cancelLoad2},
	}
	controller.messageSequence["session-1"] = 1
	controller.messageSequence["session-2"] = 2
	stream1Key := messageStreamKey{sessionID: "session-1", kind: "agent_message_chunk"}
	stream2Key := messageStreamKey{sessionID: "session-2", kind: "agent_message_chunk"}
	controller.messageStreams[stream1Key] = "item-1"
	controller.messageStreams[stream2Key] = "item-2"
	controller.messageStreamBuffers[stream1Key] = &messageStreamBuffer{itemID: "item-1", timer: time.NewTimer(time.Hour)}
	controller.messageStreamBuffers[stream2Key] = &messageStreamBuffer{itemID: "item-2"}
	controller.compactionSummaries = map[string]compactionSummaryState{
		"compaction-1": {sessionID: "session-1", text: "gone"},
		"compaction-2": {sessionID: "session-2", text: "kept"},
	}
	controller.pendingElicitations = map[string]pendingElicitation{
		"elicitation-1": {sessionID: "session-1", itemID: "item-1"},
		"elicitation-2": {sessionID: "session-2", itemID: "item-2"},
	}
	controller.rightBarStates = map[string]preferences.DesktopRightBarState{"session-1": {}, "session-2": {}}
	controller.terminalActive = map[string]string{"session-1": "term-1", "session-2": "term-2"}
	controller.servicesMu.Lock()
	controller.terminals = map[string]*desktopTerminal{
		"term-1": {sessionID: "session-1"},
		"term-2": {sessionID: "session-2"},
	}
	controller.servicesMu.Unlock()
	permissionGone := make(chan string, 1)
	permissionKept := make(chan string, 1)
	controller.state.PermissionInbox = []desktopstate.PermissionRequest{
		{RequestID: "perm-1", AgentID: ProtonmanAgentID, SessionID: "session-1"},
		{RequestID: "perm-2", AgentID: ProtonmanAgentID, SessionID: "session-2"},
	}
	controller.permissionWait["perm-1"] = permissionGone
	controller.permissionWait["perm-2"] = permissionKept
	questionGone := make(chan desktopstate.QuestionResponse, 1)
	questionKept := make(chan desktopstate.QuestionResponse, 1)
	controller.questionWait = map[string]chan desktopstate.QuestionResponse{
		"q-1": questionGone,
		"q-2": questionKept,
	}
	controller.state.QuestionInbox = []desktopstate.QuestionRequest{
		{RequestID: "q-1", AgentID: ProtonmanAgentID, SessionID: "session-1"},
		{RequestID: "q-2", AgentID: ProtonmanAgentID, SessionID: "session-2"},
	}

	controller.DeleteSession("session-1")

	if len(controller.state.Sessions) != 1 || controller.state.Sessions[0].ID != "session-2" {
		t.Fatalf("sessions after delete = %#v", controller.state.Sessions)
	}
	if _, ok := controller.histories["session-1"]; ok {
		t.Fatal("deleted session history state was retained")
	}
	if controller.histories["session-2"] != HistoryStateLoaded {
		t.Fatal("live session history state was pruned")
	}
	if _, ok := controller.historyStaging["session-1"]; ok {
		t.Fatal("deleted session staged events were retained")
	}
	if _, ok := controller.historyStaging["session-2"]; !ok {
		t.Fatal("live session staged events were pruned")
	}
	for _, m := range []struct {
		name string
		m    map[string]int
	}{
		{"historyStagingBytes", controller.historyStagingBytes},
		{"timelineBytes", controller.timelineBytes},
	} {
		if _, ok := m.m["session-1"]; ok {
			t.Fatalf("deleted session %s was retained", m.name)
		}
		if _, ok := m.m["session-2"]; !ok {
			t.Fatalf("live session %s was pruned", m.name)
		}
	}
	if _, ok := controller.historyStagingTruncated["session-1"]; ok {
		t.Fatal("deleted session truncation flag was retained")
	}
	if _, ok := controller.historyLoads["session-1"]; ok {
		t.Fatal("deleted session history load was retained")
	}
	if _, ok := controller.historyLoads["session-2"]; !ok {
		t.Fatal("live session history load was pruned")
	}
	select {
	case <-load1Ctx.Done():
	default:
		t.Fatal("deleted session history load was not cancelled")
	}
	select {
	case <-load2Ctx.Done():
		t.Fatal("live session history load was cancelled")
	default:
	}
	if _, ok := controller.messageSequence["session-1"]; ok {
		t.Fatal("deleted session sequence was retained")
	}
	if controller.messageSequence["session-2"] != 2 {
		t.Fatalf("live session sequence = %d, want 2", controller.messageSequence["session-2"])
	}
	if _, ok := controller.messageStreams[stream1Key]; ok {
		t.Fatal("deleted session stream was retained")
	}
	if _, ok := controller.messageStreams[stream2Key]; !ok {
		t.Fatal("live session stream was pruned")
	}
	if _, ok := controller.messageStreamBuffers[stream1Key]; ok {
		t.Fatal("deleted session stream buffer was retained")
	}
	if _, ok := controller.messageStreamBuffers[stream2Key]; !ok {
		t.Fatal("live session stream buffer was pruned")
	}
	if _, ok := controller.compactionSummaries["compaction-1"]; ok {
		t.Fatal("deleted session compaction summary was retained")
	}
	if _, ok := controller.compactionSummaries["compaction-2"]; !ok {
		t.Fatal("live session compaction summary was pruned")
	}
	if _, ok := controller.pendingElicitations["elicitation-1"]; ok {
		t.Fatal("deleted session elicitation was retained")
	}
	if _, ok := controller.pendingElicitations["elicitation-2"]; !ok {
		t.Fatal("live session elicitation was pruned")
	}
	if _, ok := controller.rightBarStates["session-1"]; ok {
		t.Fatal("deleted session right bar state was retained")
	}
	if _, ok := controller.rightBarStates["session-2"]; !ok {
		t.Fatal("live session right bar state was pruned")
	}
	if _, ok := controller.terminalActive["session-1"]; ok {
		t.Fatal("deleted session terminal state was retained")
	}
	if _, ok := controller.terminalActive["session-2"]; !ok {
		t.Fatal("live session terminal state was pruned")
	}
	controller.servicesMu.Lock()
	_, term1Exists := controller.terminals["term-1"]
	_, term2Exists := controller.terminals["term-2"]
	controller.servicesMu.Unlock()
	if term1Exists {
		t.Fatal("deleted session client terminal was retained")
	}
	if !term2Exists {
		t.Fatal("live session client terminal was pruned")
	}
	if len(controller.state.PermissionInbox) != 1 || controller.state.PermissionInbox[0].RequestID != "perm-2" {
		t.Fatalf("permission inbox after delete = %#v", controller.state.PermissionInbox)
	}
	if _, ok := controller.permissionWait["perm-1"]; ok || controller.permissionWait["perm-2"] != permissionKept {
		t.Fatal("permission waiters not scoped to deleted session")
	}
	if outcome := <-permissionGone; outcome != "" {
		t.Fatalf("deleted session permission outcome = %q, want cancellation", outcome)
	}
	if len(controller.state.QuestionInbox) != 1 || controller.state.QuestionInbox[0].RequestID != "q-2" {
		t.Fatalf("question inbox after delete = %#v", controller.state.QuestionInbox)
	}
	if _, ok := controller.questionWait["q-1"]; ok || controller.questionWait["q-2"] != questionKept {
		t.Fatal("question waiters not scoped to deleted session")
	}
	if response := <-questionGone; response.Status != "declined" || response.Answer != "session ended" {
		t.Fatalf("deleted session question response = %+v", response)
	}
}

func TestFinishSessionHistoryLoadRequestScopesClientByAgentID(t *testing.T) {
	ctrl := newTestController()
	defer ctrl.Close()
	localClient := ctrl.client
	remoteClient := &acpclient.Client{}
	ctrl.mu.Lock()
	ctrl.registerAgentClientLocked("ssh:remote-1", acpAgentFeatures{}, remoteClient, "remote-1")
	ctrl.state.ActiveAgentID = "ssh:remote-1"
	ctrl.state.ActiveSessionID = "shared"
	ctrl.state.Sessions = []desktopstate.SessionState{
		{ID: "shared", AgentID: ProtonmanAgentID, Status: desktopstate.TaskIdle},
		{ID: "shared", AgentID: "ssh:remote-1", Status: desktopstate.TaskIdle},
	}
	storageKey := desktopSessionStorageKeyForID(ctrl.state, "shared", "ssh:remote-1")
	_, cancel := context.WithCancel(context.Background())
	req := &sessionHistoryLoad{agentID: "ssh:remote-1", sessionID: "shared", storageKey: storageKey, cancel: cancel}
	ctrl.historyLoads = map[string]*sessionHistoryLoad{storageKey: req}
	ctrl.historyStaging[storageKey] = []desktopstate.Event{{
		Kind:      desktopstate.EventTimelineUpserted,
		AgentID:   "ssh:remote-1",
		SessionID: "shared",
		Item:      desktopstate.TimelineItem{ID: "m1", Kind: desktopstate.TimelineAssistant, Text: "remote history"},
	}}
	ctrl.mu.Unlock()

	// Cancel context before calling so background runtime refresh exits immediately.
	ctrl.ctx, ctrl.cancel = context.WithCancel(context.Background())
	ctrl.cancel()

	ctrl.finishSessionHistoryLoadRequest(remoteClient, "shared", req, nil, nil, nil, nil)
	ctrl.mu.RLock()
	state := ctrl.histories[storageKey]
	remoteTimeline := ctrl.state.Sessions[1].Timeline
	localTimeline := ctrl.state.Sessions[0].Timeline
	ctrl.mu.RUnlock()
	if state != HistoryStateLoaded {
		t.Fatalf("remote history state = %v, want loaded (local/remote client collision)", state)
	}
	if len(remoteTimeline) != 1 || remoteTimeline[0].Text != "remote history" {
		t.Fatalf("remote timeline = %#v", remoteTimeline)
	}
	if len(localTimeline) != 0 {
		t.Fatalf("local timeline polluted: %#v", localTimeline)
	}

	// Ensure passing the wrong client for the same sessionID is rejected.
	_, cancel2 := context.WithCancel(context.Background())
	req2 := &sessionHistoryLoad{agentID: "ssh:remote-1", sessionID: "shared", storageKey: storageKey, cancel: cancel2}
	ctrl.mu.Lock()
	ctrl.historyLoads[storageKey] = req2
	ctrl.mu.Unlock()
	ctrl.finishSessionHistoryLoadRequest(localClient, "shared", req2, nil, nil, nil, nil)
	ctrl.mu.RLock()
	afterWrong := ctrl.histories[storageKey]
	ctrl.mu.RUnlock()
	if afterWrong != HistoryStateUnloaded {
		t.Fatalf("wrong-client history state = %v, want unloaded", afterWrong)
	}
}
