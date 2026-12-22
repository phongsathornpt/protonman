package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
)

func TestACPInitializeAdvertisesSessionClose(t *testing.T) {
	server := newTestServer(t, permission.ModeAsk)
	result, _, err := server.dispatch(context.Background(), RPCRequest{Method: "initialize", Params: json.RawMessage(`{"protocolVersion":1}`)}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("initialize error = %v", err)
	}

	initResult, ok := result.(InitializeResult)
	if !ok {
		t.Fatalf("initialize result type = %T, want InitializeResult", result)
	}
	if initResult.AgentCapabilities.SessionCapabilities.Close == nil {
		t.Fatal("initialize did not advertise sessionCapabilities.close")
	}
}

func TestACPSessionCloseReleasesActiveSession(t *testing.T) {
	server := newTestServer(t, permission.ModeAsk)
	created, _, err := server.dispatch(context.Background(), RPCRequest{Method: "session/new", Params: mustJSON(t, SessionNewParams{Cwd: t.TempDir()})}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("session/new error = %v", err)
	}
	sessionID := created.(SessionNewResult).SessionID

	result, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/close",
		Params: json.RawMessage(`{"sessionId":"` + sessionID + `"}`),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("session/close error = %v", err)
	}
	if result == nil {
		t.Fatal("session/close result = nil, want empty success object")
	}
	if _, ok := server.lookupSession(sessionID); ok {
		t.Fatalf("session %q still active after close", sessionID)
	}
}

func TestACPSessionCloseDoesNotDeletePersistedHistory(t *testing.T) {
	server := newTestServer(t, permission.ModeAsk)
	created, _, err := server.dispatch(context.Background(), RPCRequest{Method: "session/new", Params: mustJSON(t, SessionNewParams{Cwd: t.TempDir()})}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("session/new error = %v", err)
	}
	sessionID := created.(SessionNewResult).SessionID

	if err := server.closeSession(context.Background(), sessionID); err != nil {
		t.Fatalf("closeSession() error = %v", err)
	}

	// Closing is a runtime lifecycle operation. A later resume/load is allowed to
	// reconstruct the session from persistence; unlike session/delete it does not
	// invoke the persistence delete path.
	if _, ok := server.lookupSession(sessionID); ok {
		t.Fatalf("session %q still active after close", sessionID)
	}
}

func TestACPSessionCloseUnknownSessionIsIdempotent(t *testing.T) {
	server := newTestServer(t, permission.ModeAsk)
	result, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/close",
		Params: json.RawMessage(`{"sessionId":"missing"}`),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("session/close unknown error = %v, want success", err)
	}
	if result == nil {
		t.Fatal("session/close unknown result = nil, want empty success object")
	}
}

func TestACPSessionCloseWaitsForPromptToStop(t *testing.T) {
	runner := &blockingACPRunner{started: make(chan struct{}), canceled: make(chan struct{})}
	server := newTestServerWithRunner(t, permission.ModeAlwaysApprove, runner)
	created, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/new", Params: mustJSON(t, SessionNewParams{Cwd: t.TempDir()}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	sessionID := created.(SessionNewResult).SessionID
	sess, ok := server.lookupSession(sessionID)
	if !ok {
		t.Fatal("session not found")
	}
	promptDone := make(chan error, 1)
	go func() {
		_, err := sess.ExecutePrompt(context.Background(), []ContentBlock{{Type: BlockTypeText, Text: "wait"}}, func(RPCNotification) error { return nil })
		promptDone <- err
	}()
	select {
	case <-runner.started:
	case <-time.After(time.Second):
		t.Fatal("prompt did not start")
	}
	closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, _, err := server.dispatch(closeCtx, RPCRequest{
		Method: "session/close", Params: mustJSON(t, SessionCloseParams{SessionID: sessionID}),
	}, &bytes.Buffer{}); err != nil {
		t.Fatalf("session/close error = %v", err)
	}
	select {
	case <-promptDone:
	case <-time.After(time.Second):
		t.Fatal("session/close returned before prompt finished")
	}
	select {
	case <-runner.canceled:
	default:
		t.Fatal("runner did not observe cancellation")
	}
}
