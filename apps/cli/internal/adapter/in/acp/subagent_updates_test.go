package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	applicationturn "github.com/phongsathornpt/protonman/apps/cli/internal/engine/turn"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
	domain "github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func TestNotifySubagentBuildsStandardSessionUpdate(t *testing.T) {
	var got RPCNotification
	err := notifySubagent(func(notification RPCNotification) error {
		got = notification
		return nil
	}, "s1", "a1", "strength", "Implement ACP", "running", "editing session adapter")
	if err != nil {
		t.Fatal(err)
	}
	if got.Method != "session/update" {
		t.Fatalf("method = %q", got.Method)
	}
	encoded, err := json.Marshal(got.Params)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		SessionID string `json:"sessionId"`
		Update    struct {
			Kind        string `json:"sessionUpdate"`
			SessionID   string `json:"sessionId"`
			Title       string `json:"title"`
			Description string `json:"description"`
			State       struct {
				State      string `json:"state"`
				StopReason string `json:"stopReason"`
			} `json:"state"`
			Meta struct {
				Protonman struct {
					Summary string `json:"summary"`
				} `json:"protonman"`
			} `json:"_meta"`
		} `json:"update"`
	}
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.SessionID != "s1" || payload.Update.Kind != sessionUpdateSubagent {
		t.Fatalf("payload = %#v", payload)
	}
	if payload.Update.SessionID != "a1" || payload.Update.Title != "strength" || payload.Update.Description != "Implement ACP" {
		t.Fatalf("update = %#v", payload.Update)
	}
	if payload.Update.State.State != "running" {
		t.Fatalf("state = %#v, want running", payload.Update.State)
	}
	if payload.Update.Meta.Protonman.Summary != "editing session adapter" {
		t.Fatalf("summary meta = %q", payload.Update.Meta.Protonman.Summary)
	}
}

func TestSubagentStateForEvent(t *testing.T) {
	cases := map[agent.EventKind]string{
		agent.EventAgentQueued:    "queued",
		agent.EventAgentStarted:   "running",
		agent.EventAgentProgress:  "running",
		agent.EventAgentCompleted: "completed",
		agent.EventAgentFailed:    "failed",
	}
	for kind, want := range cases {
		if got := subagentStateForEvent(kind); got != want {
			t.Fatalf("%s => %q, want %q", kind, got, want)
		}
	}
}

func TestSubagentStatePayloadMapsLifecycleOntoACPWorkState(t *testing.T) {
	tests := map[string]map[string]any{
		"running":   {"state": "running"},
		"completed": {"state": "idle", "stopReason": "end_turn"},
		"failed":    {"state": "idle", "stopReason": "error"},
		"canceled":  {"state": "idle", "stopReason": "cancelled"},
		"unknown-x": {"state": "unknown"},
	}
	for status, want := range tests {
		got, ok := subagentStatePayload(status)
		if !ok {
			t.Fatalf("status %q produced no state payload", status)
		}
		if len(got) != len(want) || got["state"] != want["state"] || got["stopReason"] != want["stopReason"] {
			t.Fatalf("status %q payload = %#v, want %#v", status, got, want)
		}
	}
	if _, ok := subagentStatePayload("queued"); ok {
		t.Fatal("queued work must be announced without asserting foreground activity")
	}
}

func TestReplaySubagentsRequiresClientCapability(t *testing.T) {
	started := make(chan struct{})
	coord := agent.NewCoordinator(nil, nil, nil, nil, agent.WithRunnerFactory(func(agent.Profile, *toolcall.Service) (applicationturn.Runner, error) {
		return subagentCancelRunner{started: started}, nil
	}))
	defer coord.Close()
	handle, err := coord.Spawn(context.Background(), agent.Request{
		SessionID: "session-a", ParentID: "turn-1", Profile: agent.ProfileAgility, Task: "background",
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("subagent did not start")
	}
	if err := coord.Cancel(handle.ID); err != nil {
		t.Fatal(err)
	}
	sess := &Session{id: "session-a", agents: app.NewAgentsForSession(coord, "session-a")}
	calls := 0
	notifier := func(RPCNotification) error {
		calls++
		return nil
	}
	if err := sess.replaySubagents(notifier); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("replay sent %d subagent notifications before capability negotiation", calls)
	}
	sess.setClientSupportsSubagents(true)
	if err := sess.replaySubagents(notifier); err != nil {
		t.Fatal(err)
	}
	if calls == 0 {
		t.Fatal("replay sent no subagent notifications after capability negotiation")
	}
}

func TestSubagentEventEmitsParentAssociationAndChildTraffic(t *testing.T) {
	sess := &Session{id: "parent-session", cwd: "/workspace"}
	var notes []RPCNotification
	notify := func(n RPCNotification) error {
		notes = append(notes, n)
		return nil
	}
	if err := sess.notifySubagentEvent(notify, agent.Event{
		Kind: agent.EventAgentStarted, SessionID: "parent-session", AgentID: "child-1",
		Profile: agent.ProfileAgility, Message: "Inspect the repository",
	}); err != nil {
		t.Fatal(err)
	}
	if len(notes) != 3 {
		t.Fatalf("started notifications = %d, want association + message + chunk", len(notes))
	}
	for _, n := range notes {
		assertACPSchema(t, "SessionNotification", n.Params)
	}
	first := updateKind(t, notes[0])
	if first["sessionUpdate"] != "subagent_update" || first["sessionId"] != "child-1" {
		t.Fatalf("first update = %#v, want parent subagent_update", first)
	}
	if caps, ok := first["capabilities"].(map[string]any); !ok || caps["cancel"] == nil {
		t.Fatalf("subagent capabilities = %#v, want cancel", first["capabilities"])
	}
	parentParams := notes[0].Params.(map[string]any)
	if parentParams["sessionId"] != "parent-session" {
		t.Fatalf("announcement outer session = %#v", parentParams["sessionId"])
	}
	msgParams := notes[1].Params.(map[string]any)
	if msgParams["sessionId"] != "child-1" {
		t.Fatalf("message outer session = %#v", msgParams["sessionId"])
	}
	msgUpdate := updateKind(t, notes[1])
	if msgUpdate["sessionUpdate"] != "session_message" || msgUpdate["senderSessionId"] != "parent-session" || msgUpdate["recipientSessionId"] != "child-1" {
		t.Fatalf("initial message update = %#v", msgUpdate)
	}
	chunkUpdate := updateKind(t, notes[2])
	if chunkUpdate["sessionUpdate"] != "session_message_chunk" || chunkUpdate["messageId"] != msgUpdate["messageId"] {
		t.Fatalf("initial message chunk = %#v", chunkUpdate)
	}
	notes = nil
	call := &tool.Call{ID: "call-1", Name: "read", Arguments: json.RawMessage(`{"path":"README.md"}`)}
	for _, ev := range []agent.Event{
		{Kind: agent.EventAgentProgress, SessionID: "parent-session", AgentID: "child-1", Profile: agent.ProfileAgility, ProgressKind: "thought", Text: "thinking"},
		{Kind: agent.EventAgentProgress, SessionID: "parent-session", AgentID: "child-1", Profile: agent.ProfileAgility, ProgressKind: "text", Text: "working"},
		{Kind: agent.EventAgentProgress, SessionID: "parent-session", AgentID: "child-1", Profile: agent.ProfileAgility, ProgressKind: "tool_call", Call: call},
		{Kind: agent.EventAgentProgress, SessionID: "parent-session", AgentID: "child-1", Profile: agent.ProfileAgility, ProgressKind: "tool_result", Call: call, ToolStatus: "completed", ToolOutput: "package main"},
	} {
		if err := sess.notifySubagentEvent(notify, ev); err != nil {
			t.Fatal(err)
		}
	}
	if len(notes) != 4 {
		t.Fatalf("child progress notifications = %d, want 4", len(notes))
	}
	wants := []string{"agent_thought_chunk", "agent_message_chunk", "tool_call", "tool_call_update"}
	for i, n := range notes {
		assertACPSchema(t, "SessionNotification", n.Params)
		params := n.Params.(map[string]any)
		if params["sessionId"] != "child-1" {
			t.Fatalf("child update %d outer session = %#v", i, params["sessionId"])
		}
		if kind := updateKind(t, n)["sessionUpdate"]; kind != wants[i] {
			t.Fatalf("child update %d kind = %v, want %s", i, kind, wants[i])
		}
	}
}

func TestServerRestrictsChildSessionMethodsAndAllowsCancel(t *testing.T) {
	started := make(chan struct{})
	coord := agent.NewCoordinator(nil, nil, nil, nil, agent.WithRunnerFactory(func(agent.Profile, *toolcall.Service) (applicationturn.Runner, error) {
		return subagentCancelRunner{started: started}, nil
	}))
	defer coord.Close()
	handle, err := coord.Spawn(context.Background(), agent.Request{
		SessionID: "root-session", ParentID: "turn-1", Profile: agent.ProfileAgility, Task: "background",
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("subagent did not start")
	}
	server := newTestServer(t, permission.ModeAsk)
	server.agents = app.NewAgents(coord)
	if !server.isChildSession(handle.ID) {
		t.Fatalf("child session %q not recognized", handle.ID)
	}
	_, _, err = server.dispatch(context.Background(), RPCRequest{
		Method: "session/set_mode",
		Params: mustJSON(t, SessionSetModeParams{SessionID: handle.ID, ModeID: "ask"}),
	}, &bytes.Buffer{})
	if err == nil {
		t.Fatal("set_mode on child session succeeded")
	}
	var invalid invalidParamsError
	if !errors.As(err, &invalid) {
		t.Fatalf("set_mode child error = %T %v, want invalid params", err, err)
	}
	if _, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/cancel", Params: mustJSON(t, SessionCancelParams{SessionID: handle.ID}),
	}, &bytes.Buffer{}); err != nil {
		t.Fatalf("session/cancel on child error = %v", err)
	}
	wr, err := coord.Wait(context.Background(), handle.ID, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if wr.State != agent.StateCanceled {
		t.Fatalf("child state = %s, want canceled", wr.State)
	}
}

func TestSubagentReplyEmitsParentBoundSessionMessage(t *testing.T) {
	sess := &Session{id: "parent-session", cwd: "/workspace"}
	var notes []RPCNotification
	notify := func(n RPCNotification) error {
		notes = append(notes, n)
		return nil
	}
	if err := sess.notifySubagentEvent(notify, agent.Event{
		Kind: agent.EventAgentStarted, SessionID: "parent-session", AgentID: "child-1",
		Profile: agent.ProfileAgility, Message: "inspect repository",
	}); err != nil {
		t.Fatal(err)
	}
	notes = nil
	if err := sess.notifySubagentEvent(notify, agent.Event{
		Kind: agent.EventAgentProgress, SessionID: "parent-session", AgentID: "child-1",
		Profile: agent.ProfileAgility, ProgressKind: "reply", Text: "child reply",
	}); err != nil {
		t.Fatal(err)
	}
	if len(notes) != 2 {
		t.Fatalf("reply notifications = %d, want message + chunk", len(notes))
	}
	for _, n := range notes {
		assertACPSchema(t, "SessionNotification", n.Params)
		params := n.Params.(map[string]any)
		if params["sessionId"] != "parent-session" {
			t.Fatalf("reply outer session = %#v, want parent-session", params["sessionId"])
		}
	}
	message := updateKind(t, notes[0])
	if message["sessionUpdate"] != "session_message" || message["senderSessionId"] != "child-1" || message["recipientSessionId"] != "parent-session" {
		t.Fatalf("reply message update = %#v", message)
	}
	chunk := updateKind(t, notes[1])
	if chunk["sessionUpdate"] != "session_message_chunk" || chunk["messageId"] != message["messageId"] {
		t.Fatalf("reply chunk update = %#v", chunk)
	}
	content, _ := chunk["content"].(map[string]any)
	if content["text"] != "child reply" {
		t.Fatalf("reply content = %#v", chunk["content"])
	}
}

func TestSubagentActionMessageEmitsChildBoundSessionMessage(t *testing.T) {
	started := make(chan struct{})
	coord := agent.NewCoordinator(nil, nil, nil, nil, agent.WithRunnerFactory(func(agent.Profile, *toolcall.Service) (applicationturn.Runner, error) {
		return subagentCancelRunner{started: started}, nil
	}))
	defer coord.Close()
	child, err := coord.Spawn(context.Background(), agent.Request{
		SessionID: "parent-session", ParentID: "turn-1", Profile: agent.ProfileAgility, Task: "inspect repository",
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("subagent did not start")
	}
	sess := &Session{id: "parent-session", cwd: "/workspace", agents: app.NewAgentsForSession(coord, "parent-session"), clientSupportsSubagents: true}
	var notes []RPCNotification
	notify := func(n RPCNotification) error {
		notes = append(notes, n)
		return nil
	}
	if err := sess.notifySubagentEvent(notify, agent.Event{
		Kind: agent.EventAgentStarted, SessionID: "parent-session", AgentID: child.ID,
		Profile: agent.ProfileAgility, Message: "inspect repository",
	}); err != nil {
		t.Fatal(err)
	}
	notes = nil
	args, err := json.Marshal(map[string]any{"action": "message", "agentId": child.ID, "message": "focus on tests"})
	if err != nil {
		t.Fatal(err)
	}
	structured, err := json.Marshal(map[string]any{"agent": map[string]any{"id": child.ID}, "result": nil})
	if err != nil {
		t.Fatal(err)
	}
	call := &tool.Call{ID: "call-message", Name: tool.NameSubagent, Arguments: args}
	result := tool.Result{CallID: call.ID, ToolName: call.Name, Output: "message sent", StructuredOutput: structured}
	if err := sess.notifyToolCallUpdateForSession(notify, call, result, nil); err != nil {
		t.Fatal(err)
	}
	var messageFrames []RPCNotification
	for _, n := range notes {
		assertACPSchema(t, "SessionNotification", n.Params)
		switch updateKind(t, n)["sessionUpdate"] {
		case "session_message", "session_message_chunk":
			messageFrames = append(messageFrames, n)
		}
	}
	if len(messageFrames) != 2 {
		t.Fatalf("message frames = %d, want message + chunk", len(messageFrames))
	}
	for _, n := range messageFrames {
		params := n.Params.(map[string]any)
		if params["sessionId"] != child.ID {
			t.Fatalf("message outer session = %#v, want child %q", params["sessionId"], child.ID)
		}
	}
	message := updateKind(t, messageFrames[0])
	if message["senderSessionId"] != "parent-session" || message["recipientSessionId"] != child.ID {
		t.Fatalf("message update = %#v", message)
	}
	content, _ := updateKind(t, messageFrames[1])["content"].(map[string]any)
	if content["text"] != "focus on tests" {
		t.Fatalf("message chunk content = %#v", content)
	}
}

func TestSubagentContinuationMessageIsNotDuplicated(t *testing.T) {
	coord := agent.NewCoordinator(nil, nil, nil, nil, agent.WithRunnerFactory(func(agent.Profile, *toolcall.Service) (applicationturn.Runner, error) {
		return subagentResultRunner{}, nil
	}))
	defer coord.Close()
	ctx := context.Background()
	original, err := coord.Spawn(ctx, agent.Request{SessionID: "parent-session", ParentID: "turn-1", Profile: agent.ProfileAgility, Task: "initial task"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := coord.Wait(ctx, original.ID, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	continuation, err := coord.SendMessage(ctx, agent.AgentRef{SessionID: "parent-session", AgentID: original.ID}, "follow up task")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := coord.Wait(ctx, continuation.ID, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	sess := &Session{id: "parent-session", cwd: "/workspace", agents: app.NewAgentsForSession(coord, "parent-session"), clientSupportsSubagents: true}
	var notes []RPCNotification
	notify := func(n RPCNotification) error {
		notes = append(notes, n)
		return nil
	}
	args, _ := json.Marshal(map[string]any{"agent": "general", "description": "Continue task", "prompt": "follow up task", "sessionID": original.ID})
	structured, _ := json.Marshal(map[string]any{"sessionID": continuation.ID, "status": "running", "output": "working"})
	call := &tool.Call{ID: "call-continuation", Name: tool.NameSubagent, Arguments: args}
	result := tool.Result{CallID: call.ID, ToolName: call.Name, Output: "working", StructuredOutput: structured}
	if err := sess.notifyToolCallUpdateForSession(notify, call, result, nil); err != nil {
		t.Fatal(err)
	}
	var messageFrames []RPCNotification
	for _, n := range notes {
		assertACPSchema(t, "SessionNotification", n.Params)
		switch updateKind(t, n)["sessionUpdate"] {
		case "session_message", "session_message_chunk":
			messageFrames = append(messageFrames, n)
		}
	}
	if len(messageFrames) != 2 {
		t.Fatalf("continuation message frames = %d, want message + chunk without duplicate", len(messageFrames))
	}
	params := messageFrames[0].Params.(map[string]any)
	if params["sessionId"] != continuation.ID {
		t.Fatalf("continuation message outer session = %#v, want %q", params["sessionId"], continuation.ID)
	}
	content, _ := updateKind(t, messageFrames[1])["content"].(map[string]any)
	if content["text"] != "follow up task" {
		t.Fatalf("continuation message content = %#v", content)
	}
}

type subagentResultRunner struct{}

func (subagentResultRunner) Run(context.Context, []domain.Message, applicationturn.Sink) (applicationturn.Result, error) {
	return applicationturn.Result{Message: domain.Message{Role: domain.RoleAssistant, Content: "done"}}, nil
}

type subagentDelayedRunner struct {
	release <-chan struct{}
	err     error
	text    string
}

func (r subagentDelayedRunner) Run(ctx context.Context, _ []domain.Message, _ applicationturn.Sink) (applicationturn.Result, error) {
	select {
	case <-r.release:
	case <-ctx.Done():
		return applicationturn.Result{}, ctx.Err()
	}
	if r.err != nil {
		return applicationturn.Result{}, r.err
	}
	return applicationturn.Result{Message: domain.Message{Role: domain.RoleAssistant, Content: r.text}}, nil
}

func TestSubagentNotificationsOutliveParentPrompt(t *testing.T) {
	release := make(chan struct{})
	coord := agent.NewCoordinator(nil, nil, nil, nil, agent.WithRunnerFactory(func(agent.Profile, *toolcall.Service) (applicationturn.Runner, error) {
		return subagentDelayedRunner{release: release, text: "delayed reply"}, nil
	}))
	defer coord.Close()

	server := newTestServerWithRunner(t, permission.ModeAlwaysApprove, &streamingACPRunner{})
	server.agents = app.NewAgents(coord)
	sess := NewSession("parent-session", t.TempDir(), server.service, server.registry, &streamingACPRunner{}, nil, server.agents.ForSession("parent-session"))
	sess.setClientSupportsSubagents(true)

	var mu sync.Mutex
	var notes []RPCNotification
	gotReply := make(chan struct{}, 1)
	foundReply := false
	foundCompleted := false
	notify := func(n RPCNotification) error {
		mu.Lock()
		notes = append(notes, n)
		u := updateKind(t, n)
		if u["sessionUpdate"] == "session_message_chunk" {
			if content, ok := u["content"].(map[string]any); ok && strings.Contains(content["text"].(string), "delayed reply") {
				foundReply = true
			}
		}
		if u["sessionUpdate"] == "subagent_update" {
			if st, ok := u["state"].(map[string]any); ok && st["state"] == "idle" && st["stopReason"] == "end_turn" {
				foundCompleted = true
			}
		}
		ready := foundReply && foundCompleted
		mu.Unlock()
		if ready {
			select {
			case gotReply <- struct{}{}:
			default:
			}
		}
		return nil
	}
	sess.setServerNotifier(notify)
	defer sess.Close()

	if _, err := sess.ExecutePrompt(context.Background(), []ContentBlock{{Type: BlockTypeText, Text: "go"}}, notify); err != nil {
		t.Fatalf("ExecutePrompt: %v", err)
	}
	if _, err := coord.Spawn(context.Background(), agent.Request{
		SessionID: "parent-session", ParentID: "turn-1", Profile: agent.ProfileAgility, Task: "late task",
	}); err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	// Release subagent AFTER parent prompt has already returned.
	close(release)

	select {
	case <-gotReply:
	case <-time.After(2 * time.Second):
		mu.Lock()
		t.Fatalf("timed out waiting for subagent reply after parent prompt finished (foundCompleted=%v foundReply=%v notes=%d)", foundCompleted, foundReply, len(notes))
		mu.Unlock()
	}
}

func TestSubagentFailureEmitsParentBoundSessionMessage(t *testing.T) {
	release := make(chan struct{})
	close(release)
	failErr := errors.New(`grounding unavailable: model "subq-savant-1.4-free" did not gather required workspace evidence`)
	coord := agent.NewCoordinator(nil, nil, nil, nil, agent.WithRunnerFactory(func(agent.Profile, *toolcall.Service) (applicationturn.Runner, error) {
		return subagentDelayedRunner{release: release, err: failErr}, nil
	}))
	defer coord.Close()

	handle, err := coord.Spawn(context.Background(), agent.Request{
		SessionID: "parent-session", ParentID: "turn-1", Profile: agent.ProfileAgility, Task: "say hi",
	})
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if _, err := coord.Wait(context.Background(), handle.ID, 2*time.Second); err != nil {
		t.Fatalf("Wait: %v", err)
	}

	sess := &Session{id: "parent-session", cwd: "/workspace", agents: app.NewAgentsForSession(coord, "parent-session")}
	var notes []RPCNotification
	notify := func(n RPCNotification) error {
		notes = append(notes, n)
		return nil
	}
	ev := agent.Event{Kind: agent.EventAgentFailed, SessionID: "parent-session", AgentID: handle.ID, Profile: agent.ProfileAgility}
	if err := sess.notifySubagentEvent(notify, ev); err != nil {
		t.Fatalf("first notifySubagentEvent: %v", err)
	}
	if err := sess.notifySubagentEvent(notify, ev); err != nil {
		t.Fatalf("second notifySubagentEvent: %v", err)
	}
	var chunks []string
	foundErrorState := false
	for _, n := range notes {
		assertACPSchema(t, "SessionNotification", n.Params)
		u := updateKind(t, n)
		if u["sessionUpdate"] == "subagent_update" {
			if st, ok := u["state"].(map[string]any); ok && st["stopReason"] == "error" {
				foundErrorState = true
			}
		}
		if u["sessionUpdate"] == "session_message_chunk" {
			if content, ok := u["content"].(map[string]any); ok {
				chunks = append(chunks, content["text"].(string))
			}
		}
	}
	if !foundErrorState {
		t.Fatal("expected subagent_update with stopReason=error")
	}
	if len(chunks) != 1 || !strings.Contains(chunks[0], "grounding unavailable") || !strings.Contains(chunks[0], "workspace evidence") {
		t.Fatalf("expected single failure message with full reason, got %#v", chunks)
	}
}
