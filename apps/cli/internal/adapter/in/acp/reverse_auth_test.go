package acp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
)

func TestAuthControlMethodsAndStatusUpdates(t *testing.T) {
	state := "unauthenticated"
	server := newTestServer(t, permission.ModeAsk)
	server.authControl = &AuthControl{
		Methods: []AuthMethod{{ID: "local", Name: "Local login"}},
		Status: func(context.Context) (AuthStatusResult, error) {
			return AuthStatusResult{State: state}, nil
		},
		Authenticate: func(_ context.Context, methodID string) error {
			if methodID != "local" {
				return errors.New("bad method")
			}
			state = "authenticated"
			return nil
		},
		Logout: func(context.Context) error {
			state = "unauthenticated"
			return nil
		},
	}

	initResult, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "initialize", Params: json.RawMessage(`{"protocolVersion":1}`),
	}, &writeDiscard{})
	if err != nil {
		t.Fatal(err)
	}
	init, ok := initResult.(InitializeResult)
	if !ok || len(init.AuthMethods) != 1 || init.AuthMethods[0].ID != "local" {
		t.Fatalf("initialize auth methods = %#v", initResult)
	}
	assertACPSchema(t, "InitializeResponse", init)
	if init.AgentCapabilities.Auth == nil || init.AgentCapabilities.Auth.Status == nil || init.AgentCapabilities.Auth.Logout == nil {
		t.Fatalf("agent auth capabilities = %#v", init.AgentCapabilities.Auth)
	}

	status, _, err := server.dispatch(context.Background(), RPCRequest{Method: "auth/status"}, &writeDiscard{})
	if err != nil {
		t.Fatal(err)
	}
	if got := status.(AuthStatusResult).State; got != "unauthenticated" {
		t.Fatalf("auth status = %q", got)
	}
	assertACPSchema(t, "AuthStatusResponse", status)

	if _, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/new", Params: mustJSON(t, SessionNewParams{Cwd: t.TempDir()}),
	}, &writeDiscard{}); err == nil {
		t.Fatal("session/new accepted before authentication")
	} else if rpcErr := rpcErrorFor(err); rpcErr.Code != CodeAuthRequired {
		t.Fatalf("session/new unauth error = %#v", rpcErr)
	}

	authResult, notify, err := server.dispatch(context.Background(), RPCRequest{
		Method: "authenticate", Params: mustJSON(t, AuthenticateParams{MethodID: "local"}),
	}, &writeDiscard{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := authResult.(map[string]any); !ok {
		t.Fatalf("authenticate result = %#v", authResult)
	}
	if notify == nil || notify.Method != "auth/status_update" {
		t.Fatalf("authenticate notification = %#v", notify)
	}
	assertACPSchema(t, "AuthStatusUpdateNotification", notify.Params)

	if _, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/new", Params: mustJSON(t, SessionNewParams{Cwd: t.TempDir()}),
	}, &writeDiscard{}); err != nil {
		t.Fatalf("session/new after authentication failed: %v", err)
	}

	logoutResult, notify, err := server.dispatch(context.Background(), RPCRequest{Method: "logout"}, &writeDiscard{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := logoutResult.(map[string]any); !ok {
		t.Fatalf("logout result = %#v", logoutResult)
	}
	if notify == nil {
		t.Fatal("logout did not send auth status update")
	}
	if state != "unauthenticated" {
		t.Fatalf("state after logout = %q", state)
	}
	if _, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "authenticate", Params: mustJSON(t, AuthenticateParams{MethodID: "unknown"}),
	}, &writeDiscard{}); err == nil {
		t.Fatal("unknown auth method accepted")
	}
}

type writeDiscard struct{}

func (writeDiscard) Write(p []byte) (int, error) { return len(p), nil }

func TestReverseClientServicesWireProtocol(t *testing.T) {
	server := newTestServer(t, permission.ModeAsk)
	h := startServeHarness(t, server)
	h.request(1, "initialize", map[string]any{
		"protocolVersion": 1,
		"clientCapabilities": map[string]any{
			"fs":       map[string]any{"readTextFile": true, "writeTextFile": true},
			"terminal": true,
			"elicitation": map[string]any{
				"url": map[string]any{},
			},
		},
	})
	if frame := h.response(1, 2*time.Second); len(frame["error"]) != 0 {
		t.Fatalf("initialize failed: %s", frame["error"])
	}

	// fs/read_text_file
	readResult := make(chan struct {
		content string
		err     error
	}, 1)
	go func() {
		content, err := server.ReadClientTextFile(context.Background(), ReadTextFileParams{
			SessionID: "session-1", Path: "/workspace/README.md",
		})
		readResult <- struct {
			content string
			err     error
		}{content, err}
	}()
	frame := h.nextFrame(2 * time.Second)
	if string(frame["method"]) != `"fs/read_text_file"` {
		t.Fatalf("reverse method = %s", frame["method"])
	}
	assertACPSchema(t, "ReadTextFileRequest", json.RawMessage(frame["params"]))
	h.respond(frame["id"], map[string]any{"content": "hello"})
	res := <-readResult
	if res.err != nil || res.content != "hello" {
		t.Fatalf("ReadClientTextFile() = %q, %v", res.content, res.err)
	}

	// fs/write_text_file
	writeDone := make(chan error, 1)
	go func() {
		writeDone <- server.WriteClientTextFile(context.Background(), WriteTextFileParams{
			SessionID: "session-1", Path: "/workspace/a.txt", Content: "data",
		})
	}()
	frame = h.nextFrame(2 * time.Second)
	if string(frame["method"]) != `"fs/write_text_file"` {
		t.Fatalf("reverse method = %s", frame["method"])
	}
	assertACPSchema(t, "WriteTextFileRequest", json.RawMessage(frame["params"]))
	h.respond(frame["id"], map[string]any{})
	if err := <-writeDone; err != nil {
		t.Fatalf("WriteClientTextFile error = %v", err)
	}

	// terminal/create + output + wait_for_exit + release
	termResult := make(chan struct {
		id  string
		err error
	}, 1)
	go func() {
		id, err := server.CreateClientTerminal(context.Background(), CreateTerminalParams{
			SessionID: "session-1", Command: "echo", Args: []string{"hi"}, Cwd: "/workspace",
		})
		termResult <- struct {
			id  string
			err error
		}{id, err}
	}()
	frame = h.nextFrame(2 * time.Second)
	if string(frame["method"]) != `"terminal/create"` {
		t.Fatalf("reverse method = %s", frame["method"])
	}
	assertACPSchema(t, "CreateTerminalRequest", json.RawMessage(frame["params"]))
	h.respond(frame["id"], map[string]any{"terminalId": "term-1"})
	term := <-termResult
	if term.err != nil || term.id != "term-1" {
		t.Fatalf("CreateClientTerminal() = %q, %v", term.id, term.err)
	}

	outputDone := make(chan struct {
		result TerminalOutputResult
		err    error
	}, 1)
	go func() {
		result, err := server.TerminalOutput(context.Background(), "session-1", term.id)
		outputDone <- struct {
			result TerminalOutputResult
			err    error
		}{result, err}
	}()
	frame = h.nextFrame(2 * time.Second)
	assertACPSchema(t, "TerminalOutputRequest", json.RawMessage(frame["params"]))
	h.respond(frame["id"], map[string]any{"output": "hi\n", "truncated": false})
	output := <-outputDone
	if output.err != nil || output.result.Output != "hi\n" {
		t.Fatalf("TerminalOutput() = %#v, %v", output.result, output.err)
	}

	waitDone := make(chan error, 1)
	go func() {
		_, err := server.WaitForTerminalExit(context.Background(), "session-1", term.id)
		waitDone <- err
	}()
	frame = h.nextFrame(2 * time.Second)
	assertACPSchema(t, "WaitForTerminalExitRequest", json.RawMessage(frame["params"]))
	h.respond(frame["id"], map[string]any{"exitCode": 0})
	if err := <-waitDone; err != nil {
		t.Fatalf("WaitForTerminalExit error = %v", err)
	}

	releaseDone := make(chan error, 1)
	go func() { releaseDone <- server.ReleaseTerminal(context.Background(), "session-1", term.id) }()
	frame = h.nextFrame(2 * time.Second)
	assertACPSchema(t, "ReleaseTerminalRequest", json.RawMessage(frame["params"]))
	h.respond(frame["id"], map[string]any{})
	if err := <-releaseDone; err != nil {
		t.Fatalf("ReleaseTerminal error = %v", err)
	}

	// URL elicitation sends elicitation/complete after the response.
	elicitDone := make(chan struct {
		resp CreateElicitationResponse
		err  error
	}, 1)
	go func() {
		resp, err := server.RequestURLElicitation(context.Background(), "session-1", "Sign in", "el-1", "https://example.com/auth")
		elicitDone <- struct {
			resp CreateElicitationResponse
			err  error
		}{resp, err}
	}()
	frame = h.nextFrame(2 * time.Second)
	if string(frame["method"]) != `"elicitation/create"` {
		t.Fatalf("reverse method = %s", frame["method"])
	}
	assertACPSchema(t, "CreateElicitationRequest", json.RawMessage(frame["params"]))
	h.respond(frame["id"], map[string]any{"action": "accept"})
	elicit := <-elicitDone
	if elicit.err != nil || elicit.resp.Action != "accept" {
		t.Fatalf("RequestURLElicitation() = %#v, %v", elicit.resp, elicit.err)
	}
	completeFrame := h.nextFrame(2 * time.Second)
	if string(completeFrame["method"]) != `"elicitation/complete"` {
		t.Fatalf("completion notification = %#v", completeFrame)
	}
	assertACPSchema(t, "CompleteElicitationNotification", json.RawMessage(completeFrame["params"]))

	// Reverse errors propagate with their JSON-RPC code.
	errorDone := make(chan error, 1)
	go func() {
		errorDone <- server.WriteClientTextFile(context.Background(), WriteTextFileParams{
			SessionID: "session-1", Path: "/workspace/b.txt", Content: "x",
		})
	}()
	frame = h.nextFrame(2 * time.Second)
	errPayload, _ := json.Marshal(map[string]any{"code": -32002, "message": "missing"})
	h.send(`{"jsonrpc":"2.0","id":` + string(frame["id"]) + `,"error":` + string(errPayload) + `}`)
	if err := <-errorDone; err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("reverse error = %v", err)
	}
}

func TestReverseClientServicesRequireCapability(t *testing.T) {
	server := newTestServer(t, permission.ModeAsk)
	if _, err := server.ReadClientTextFile(context.Background(), ReadTextFileParams{SessionID: "s", Path: "/tmp/x"}); err == nil || !strings.Contains(err.Error(), "capability") {
		t.Fatalf("ReadClientTextFile capability error = %v", err)
	}
	if _, err := server.CreateClientTerminal(context.Background(), CreateTerminalParams{SessionID: "s", Command: "echo"}); err == nil || !strings.Contains(err.Error(), "capability") {
		t.Fatalf("CreateClientTerminal capability error = %v", err)
	}
}
