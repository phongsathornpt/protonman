//go:build desktop_mygo

package controller

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func TestBackgroundTurnCollectsHandoffWithoutMutatingInactiveTimeline(t *testing.T) {
	extClient := &recordingTransport{}
	ctrl := newTestController()
	ctrl.state.Sessions = []desktopstate.SessionState{
		{ID: "ext-s1", AgentID: "claude", Status: desktopstate.TaskRunning},
		{ID: "pm-s2", AgentID: ProtonmanAgentID, Status: desktopstate.TaskIdle},
	}
	ctrl.state.ActiveSessionID = "pm-s2"
	ctrl.state.ActiveAgentID = ProtonmanAgentID
	ctrl.agentClients = map[string]agentTransport{"claude": extClient}
	ctrl.clientAgents = map[agentTransport]string{extClient: "claude"}
	ctrl.histories = map[string]HistoryState{
		desktopSessionStorageKey(ctrl.state, desktopstate.SessionRef{AgentID: "claude", SessionID: "ext-s1"}): HistoryStateLoaded,
	}

	col := ctrl.startMeshTurnCollector("claude", "ext-s1")
	defer ctrl.stopMeshTurnCollector("claude", "ext-s1")

	handoff := `<proton-handoff id="h1" profile="agility" mutating="false">check tests</proton-handoff>`
	params, _ := json.Marshal(map[string]any{
		"sessionId": "ext-s1",
		"update": map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": handoff},
		},
	})
	ctrl.handleACPEventFrom(extClient, acpclient.Event{Method: "session/update", Params: params})

	if got := col.takeText(); got != handoff {
		t.Fatalf("expected background handoff captured, got %q", got)
	}
	if len(ctrl.state.Sessions[0].Timeline) != 0 {
		t.Fatalf("inactive session timeline must stay untouched, got %#v", ctrl.state.Sessions[0].Timeline)
	}

	// History replay chunks must never enter the live turn collector.
	ctrl.histories[desktopSessionStorageKey(ctrl.state, desktopstate.SessionRef{AgentID: "claude", SessionID: "ext-s1"})] = HistoryStateLoading
	ctrl.handleACPEventFrom(extClient, acpclient.Event{Method: "session/update", Params: params})
	if got := col.takeText(); got != "" {
		t.Fatalf("history replay chunk must not enter collector, got %q", got)
	}
}

type modelRecordingTransport struct {
	mu          sync.Mutex
	calls       []recordedCall
	notFoundSet bool
	doneCh      chan recordedCall
}

func (m *modelRecordingTransport) Call(_ context.Context, method string, params any, _ any) error {
	pm, _ := params.(map[string]any)
	rec := recordedCall{method: method, params: pm}
	m.mu.Lock()
	m.calls = append(m.calls, rec)
	nf := m.notFoundSet
	m.mu.Unlock()
	if m.doneCh != nil {
		m.doneCh <- rec
	}
	if method == "session/set_config_option" && nf {
		return &acpclient.RPCError{Code: -32601, Message: "method not found"}
	}
	return nil
}

func (m *modelRecordingTransport) Notify(_ context.Context, _ string, _ any) error { return nil }
func (m *modelRecordingTransport) SetRequestHandler(_ acpclient.RequestHandler)      {}
func (m *modelRecordingTransport) Done() <-chan struct{}                             { return make(chan struct{}) }
func (m *modelRecordingTransport) Close() error                                      { return nil }

func TestExternalSetRuntimeModelPreservesFullID(t *testing.T) {
	for _, tc := range []struct {
		name        string
		fallback    bool
		wantMethod  string
		wantKey     string
		wantModelID string
	}{
		{name: "config_option", fallback: false, wantMethod: "session/set_config_option", wantKey: "value", wantModelID: "vendor/chat-v1"},
		{name: "set_model_fallback", fallback: true, wantMethod: "session/set_model", wantKey: "modelId", wantModelID: "vendor/chat-v1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := &modelRecordingTransport{notFoundSet: tc.fallback, doneCh: make(chan recordedCall, 4)}
			ctrl := newTestController()
			ctrl.state.Sessions = []desktopstate.SessionState{
				{ID: "ext-s1", AgentID: "claude", Status: desktopstate.TaskIdle, AvailableModels: []string{"vendor/chat-v1"}},
			}
			ctrl.state.ActiveSessionID = "ext-s1"
			ctrl.state.ActiveAgentID = "claude"
			ctrl.agentClients = map[string]agentTransport{"claude": tr}
			ctrl.cliAgents = map[string]*cliAgentRuntime{
				"claude": {state: "connected"},
			}

			ctrl.SetRuntimeModel("", "vendor/chat-v1")

			deadline := time.After(3 * time.Second)
			var matched *recordedCall
			for matched == nil {
				select {
				case rec := <-tr.doneCh:
					if rec.method == tc.wantMethod {
						c := rec
						matched = &c
					}
				case <-deadline:
					t.Fatalf("timed out waiting for %s", tc.wantMethod)
				}
			}
			ctrl.Close()
			got, _ := matched.params[tc.wantKey].(string)
			if !strings.EqualFold(got, tc.wantModelID) {
				t.Fatalf("expected %s=%q, got %q", tc.wantKey, tc.wantModelID, got)
			}
		})
	}
}
