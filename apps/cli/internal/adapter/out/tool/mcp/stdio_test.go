package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

func TestStdioServerListsAndCallsTools(t *testing.T) {
	server, err := NewStdioServer(
		"fixture", os.Args[0], []string{"-test.run=TestMCPStdioHelperProcess"},
		[]string{"GO_WANT_MCP_HELPER=1"}, "",
	)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	tools, err := server.ListTools(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 1 || tools[0].Name != "echo" || tools[0].InputSchema["type"] != "object" || tools[0].Mutability != tool.MutabilityReadOnly {
		t.Fatalf("tools = %#v", tools)
	}
	result, err := server.CallTool(context.Background(), "echo", json.RawMessage(`{"text":"hi"}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.Output != "hi" || string(result.StructuredOutput) != `{"echo":"hi"}` || result.IsError {
		t.Fatalf("result = %#v", result)
	}
}

func TestStdioServerRejectsMissingCommand(t *testing.T) {
	if _, err := NewStdioServer("fixture", " ", nil, nil, ""); err == nil {
		t.Fatal("NewStdioServer error = nil")
	}
}

func TestMCPStdioHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_MCP_HELPER") != "1" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)
	for scanner.Scan() {
		var request rpcEnvelope
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			os.Exit(2)
		}
		if len(request.ID) == 0 {
			continue
		}
		var result any
		switch request.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": stdioProtocolVersion, "capabilities": map[string]any{}, "serverInfo": map[string]any{"name": "fixture", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "echo", "description": "echo text", "inputSchema": map[string]any{"type": "object"}, "outputSchema": map[string]any{"type": "object"}, "annotations": map[string]any{"readOnlyHint": true, "idempotentHint": true}}}}
		case "tools/call":
			var params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			if err := json.Unmarshal(request.Params, &params); err != nil {
				os.Exit(3)
			}
			text := fmt.Sprint(params.Arguments["text"])
			if params.Name == "env_value" {
				text = os.Getenv(fmt.Sprint(params.Arguments["key"]))
			}
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "structuredContent": map[string]any{"echo": text}}
		default:
			_ = encoder.Encode(rpcEnvelope{JSONRPC: "2.0", ID: request.ID, Error: &rpcError{Code: -32601, Message: "method not found: " + strings.TrimSpace(request.Method)}})
			continue
		}
		data, _ := json.Marshal(result)
		if err := encoder.Encode(rpcEnvelope{JSONRPC: "2.0", ID: request.ID, Result: data}); err != nil {
			os.Exit(4)
		}
	}
	if err := scanner.Err(); err != nil {
		os.Exit(5)
	}
	os.Exit(0)
}

func TestStdioServerEnforcesArgumentAndOutputLimits(t *testing.T) {
	limits := DefaultLimits()
	limits.MaxArgumentsBytes = 8
	server, err := NewStdioServerWithLimits("fixture", os.Args[0], []string{"-test.run=TestMCPStdioHelperProcess"}, []string{"GO_WANT_MCP_HELPER=1"}, "", limits)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	if _, err := server.CallTool(context.Background(), "echo", json.RawMessage(`{"text":"too-large"}`)); err == nil || !strings.Contains(err.Error(), "arguments") {
		t.Fatalf("argument limit error = %v", err)
	}

	limits = DefaultLimits()
	limits.MaxTextOutputBytes = 2
	server2, err := NewStdioServerWithLimits("fixture2", os.Args[0], []string{"-test.run=TestMCPStdioHelperProcess"}, []string{"GO_WANT_MCP_HELPER=1"}, "", limits)
	if err != nil {
		t.Fatal(err)
	}
	defer server2.Close()
	if _, err := server2.CallTool(context.Background(), "echo", json.RawMessage(`{"text":"hello"}`)); err == nil || !strings.Contains(err.Error(), "text output") {
		t.Fatalf("text limit error = %v", err)
	}
}

func TestFilteredMCPEnvAllowlistAndOverrides(t *testing.T) {
	inherited := []string{
		"PATH=/usr/bin",
		"HOME=/Users/tester",
		"OPENAI_API_KEY=sk-secret",
		"ANTHROPIC_API_KEY=sk-ant-secret",
		"AWS_SECRET_ACCESS_KEY=aws-secret",
		"GITHUB_TOKEN=ghp_secret",
		"MALFORMED_NO_EQUALS",
	}
	overrides := []string{
		"PATH=/custom/bin",
		"CUSTOM_MCP_TOKEN=explicit-ok",
	}
	got := filteredMCPEnv(inherited, overrides)
	envMap := make(map[string]string, len(got))
	for _, entry := range got {
		k, v, ok := strings.Cut(entry, "=")
		if !ok {
			t.Fatalf("unexpected malformed env entry: %q", entry)
		}
		envMap[k] = v
	}
	if envMap["PATH"] != "/custom/bin" || envMap["HOME"] != "/Users/tester" || envMap["CUSTOM_MCP_TOKEN"] != "explicit-ok" {
		t.Fatalf("filtered env missing expected entries: %#v", envMap)
	}
	for _, secret := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "AWS_SECRET_ACCESS_KEY", "GITHUB_TOKEN"} {
		if _, leaked := envMap[secret]; leaked {
			t.Fatalf("secret %s leaked into MCP env: %#v", secret, envMap)
		}
	}
}

func TestStdioServerDoesNotInheritHostSecrets(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-host-secret-must-not-leak")
	server, err := NewStdioServer(
		"fixture", os.Args[0], []string{"-test.run=TestMCPStdioHelperProcess"},
		[]string{"GO_WANT_MCP_HELPER=1", "EXPLICIT_MCP_VAR=allowed-val"}, "",
	)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	secretRes, err := server.CallTool(context.Background(), "env_value", json.RawMessage(`{"key":"OPENAI_API_KEY"}`))
	if err != nil {
		t.Fatal(err)
	}
	if secretRes.Output != "" {
		t.Fatalf("child saw leaked OPENAI_API_KEY: %q", secretRes.Output)
	}
	explicitRes, err := server.CallTool(context.Background(), "env_value", json.RawMessage(`{"key":"EXPLICIT_MCP_VAR"}`))
	if err != nil {
		t.Fatal(err)
	}
	if explicitRes.Output != "allowed-val" {
		t.Fatalf("child EXPLICIT_MCP_VAR = %q, want allowed-val", explicitRes.Output)
	}
}

func TestStdioServerReadLoopIsolatesMalformedLinesAndFailsPendingOnEOF(t *testing.T) {
	server, err := NewStdioServer("fixture", "unused", nil, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	ch1 := make(chan rpcReply, 1)
	ch2 := make(chan rpcReply, 1)
	ch3 := make(chan rpcReply, 1)
	server.pending[1] = ch1
	server.pending[2] = ch2
	server.pending[3] = ch3

	pr, pw := io.Pipe()
	done := make(chan struct{})
	go func() {
		server.readLoop(pr)
		close(done)
	}()

	// Non-JSON banner noise must not fail any pending RPC.
	_, _ = io.WriteString(pw, "DEBUG: booting server\n")
	// Malformed envelope with parseable id=1 must fail only id=1.
	_, _ = io.WriteString(pw, `{"jsonrpc":"2.0","id":1,"error":"wrong-type"}`+"\n")
	// Valid reply for id=2 must still succeed.
	_, _ = io.WriteString(pw, `{"jsonrpc":"2.0","id":2,"result":{"ok":true}}`+"\n")
	// EOF must fail remaining pending id=3 so callers never hang.
	_ = pw.Close()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("readLoop did not exit on EOF")
	}

	r1 := <-ch1
	var fail1 *FailureError
	if !errors.As(r1.err, &fail1) || fail1.Kind != FailureProtocol {
		t.Fatalf("pending 1 reply = %#v, want FailureProtocol", r1)
	}
	r2 := <-ch2
	if r2.err != nil || string(r2.result) != `{"ok":true}` {
		t.Fatalf("pending 2 reply = %#v, want ok result", r2)
	}
	r3 := <-ch3
	var fail3 *FailureError
	if !errors.As(r3.err, &fail3) || fail3.Kind != FailureDisconnected {
		t.Fatalf("pending 3 reply = %#v, want FailureDisconnected on EOF", r3)
	}
	if !strings.Contains(server.stderr.String(), "skipped non-JSON line") {
		t.Fatalf("expected non-JSON noise diagnostic in stderr buffer, got %q", server.stderr.String())
	}
}
