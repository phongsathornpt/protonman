package agentui

import (
	"errors"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

type fakeRunStore struct {
	runs      map[string]RunRecord
	discarded []string
}

func newFakeRunStore() *fakeRunStore {
	return &fakeRunStore{runs: make(map[string]RunRecord)}
}

func (f *fakeRunStore) AgentRun(agentID string) (RunRecord, bool) {
	rec, ok := f.runs[agentID]
	return rec, ok
}

func (f *fakeRunStore) AppendRun(record RunRecord) {
	f.runs[record.AgentID] = record
}

func (f *fakeRunStore) UpdateRun(record RunRecord) {
	f.runs[record.AgentID] = record
}

func (f *fakeRunStore) DiscardToolCall(callID string, _ string) {
	f.discarded = append(f.discarded, callID)
}

func TestTrackerResetReleasesPendingCallState(t *testing.T) {
	tracker := Tracker{
		pendingRuns:    map[string]PendingRun{"call-1": {Task: "inspect"}},
		pendingOps:     map[string]string{"call-1": "agent-1"},
		pendingActions: map[string]string{"call-1": "spawn"},
	}
	tracker.Reset()
	if tracker.pendingRuns != nil || tracker.pendingOps != nil || tracker.pendingActions != nil {
		t.Fatalf("Reset retained pending state: runs=%v ops=%v actions=%v",
			tracker.pendingRuns, tracker.pendingOps, tracker.pendingActions)
	}
}

func TestApplyToolFailureClearsPendingSpawnIntent(t *testing.T) {
	tracker := Tracker{
		pendingRuns:    map[string]PendingRun{"call-1": {Task: "inspect"}},
		pendingActions: map[string]string{"call-1": "spawn"},
	}
	store := newFakeRunStore()
	result := tool.Result{CallID: "call-1", ToolName: "subagent"}
	if !tracker.ApplyToolFailure("subagent", result, errors.New("boom"), store) {
		t.Fatal("expected subagent failure to be handled")
	}
	if _, ok := tracker.pendingRuns["call-1"]; ok {
		t.Fatal("pending spawn intent retained after failed call")
	}
	if _, ok := tracker.pendingActions["call-1"]; ok {
		t.Fatal("pending action retained after failed call")
	}
}

func TestApplyToolResultPreservesActivityForRunningAgent(t *testing.T) {
	tracker := Tracker{
		pendingActions: map[string]string{"call-2": "get"},
	}
	store := newFakeRunStore()
	result := tool.Result{CallID: "call-2", ToolName: "subagent"}
	body := `{"action":"get","agent_id":"agent-1","profile":"strength","status":"running"}`
	if !tracker.ApplyToolResult("subagent", result, body, store) {
		t.Fatal("expected subagent result to be applied")
	}
	rec, ok := store.AgentRun("agent-1")
	if !ok {
		t.Fatal("expected agent-1 run record in store")
	}
	if rec.State != "running" {
		t.Fatalf("expected state running, got %s", rec.State)
	}
	if rec.Activity == "" {
		t.Fatal("expected non-empty activity for running agent")
	}
}

func TestApplyToolResultClearsActivityForTerminalAgent(t *testing.T) {
	tracker := Tracker{
		pendingActions: map[string]string{"call-3": "get"},
	}
	store := newFakeRunStore()
	result := tool.Result{CallID: "call-3", ToolName: "subagent"}
	body := `{"action":"get","agent_id":"agent-2","profile":"strength","status":"completed"}`
	if !tracker.ApplyToolResult("subagent", result, body, store) {
		t.Fatal("expected subagent result to be applied")
	}
	rec, ok := store.AgentRun("agent-2")
	if !ok {
		t.Fatal("expected agent-2 run record in store")
	}
	if rec.State != "completed" {
		t.Fatalf("expected state completed, got %s", rec.State)
	}
	if rec.Activity != "" {
		t.Fatalf("expected empty activity for completed agent, got %q", rec.Activity)
	}
	if rec.FinishedAt.IsZero() {
		t.Fatal("expected FinishedAt to be set for completed agent")
	}
}

func TestApplyToolResultSupportsBackgroundSpawnEnvelope(t *testing.T) {
	tracker := Tracker{}
	store := newFakeRunStore()
	call, err := tool.NewCall("call-new", tool.NameSubagent, []byte(`{"agent":"explore","description":"Find handlers","prompt":"find all handlers"}`))
	if err != nil {
		t.Fatal(err)
	}
	tracker.RememberRun(call)
	result := tool.Result{CallID: call.ID, ToolName: call.Name}
	body := `{"sessionID":"explore-7","status":"running","output":"The subagent is working in the background"}`
	if !tracker.ApplyToolResult(tool.NameSubagent, result, body, store) {
		t.Fatal("expected background spawn result to be applied")
	}
	rec, ok := store.AgentRun("explore-7")
	if !ok {
		t.Fatal("expected explore-7 agent record")
	}
	if rec.State != "running" || rec.Task != "Find handlers" {
		t.Fatalf("record state=%q task=%q", rec.State, rec.Task)
	}
	if rec.Activity == "" {
		t.Fatal("expected running activity")
	}
}

func TestParseToolResultSupportsBackgroundSessionID(t *testing.T) {
	parsed, ok := ParseToolResult(`{"sessionID":"general-3","status":"running","output":"working"}`)
	if !ok {
		t.Fatal("structured output should parse")
	}
	if parsed.AgentID != "general-3" || parsed.State != "running" {
		t.Fatalf("parsed = %+v", parsed)
	}
}
