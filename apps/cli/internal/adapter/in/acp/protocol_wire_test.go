package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
)

func decodeFrames(t *testing.T, output string) []map[string]json.RawMessage {
	t.Helper()
	var frames []map[string]json.RawMessage
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var frame map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &frame); err != nil {
			t.Fatalf("decode frame %q: %v", line, err)
		}
		frames = append(frames, frame)
	}
	return frames
}

func frameErrorCode(t *testing.T, frame map[string]json.RawMessage) int {
	t.Helper()
	var rpcErr RPCError
	if err := json.Unmarshal(frame["error"], &rpcErr); err != nil {
		t.Fatalf("decode error frame %#v: %v", frame, err)
	}
	return rpcErr.Code
}

func TestRPCResponseMarshalConformsToJSONRPCShape(t *testing.T) {
	parseErr, err := json.Marshal(RPCResponse{JSONRPC: "2.0", Error: &RPCError{Code: CodeParseError, Message: "parse error"}})
	if err != nil {
		t.Fatal(err)
	}
	frames := decodeFrames(t, string(parseErr))
	if len(frames) != 1 {
		t.Fatalf("parse error frames = %d", len(frames))
	}
	if string(frames[0]["id"]) != "null" {
		t.Fatalf("parse error response id = %s, want null", frames[0]["id"])
	}
	if _, exists := frames[0]["result"]; exists {
		t.Fatalf("error response must not carry result: %s", parseErr)
	}

	nilResult, err := json.Marshal(RPCResponse{JSONRPC: "2.0", ID: json.RawMessage("7")})
	if err != nil {
		t.Fatal(err)
	}
	frames = decodeFrames(t, string(nilResult))
	if _, exists := frames[0]["result"]; !exists {
		t.Fatalf("nil-result response missing result member: %s", nilResult)
	}
	if string(frames[0]["result"]) != "null" {
		t.Fatalf("nil result = %s, want null", frames[0]["result"])
	}
	if _, exists := frames[0]["error"]; exists {
		t.Fatalf("success response carries error: %s", nilResult)
	}
}

func TestWriteResponseOrdersResponseBeforeNotification(t *testing.T) {
	var output bytes.Buffer
	server := &Server{}
	notify := &RPCNotification{JSONRPC: "2.0", Method: "session/update", Params: map[string]any{"sessionId": "s1"}}
	if err := server.writeResponse(&output, json.RawMessage("1"), map[string]any{"sessionId": "s1"}, notify, nil); err != nil {
		t.Fatal(err)
	}
	frames := decodeFrames(t, output.String())
	if len(frames) != 2 {
		t.Fatalf("frames = %d, want response then notification: %s", len(frames), output.String())
	}
	if string(frames[0]["id"]) != "1" || frames[0]["result"] == nil {
		t.Fatalf("first frame = %#v, want the response", frames[0])
	}
	if string(frames[1]["method"]) != `"session/update"` {
		t.Fatalf("second frame = %#v, want session/update notification", frames[1])
	}

	// A response with a nil result still carries the result member.
	output.Reset()
	if err := server.writeResponse(&output, json.RawMessage("2"), nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if frames := decodeFrames(t, output.String()); len(frames) != 1 || string(frames[0]["result"]) != "null" {
		t.Fatalf("nil-result response = %s", output.String())
	}

	// Errors for notifications produce no frame.
	output.Reset()
	if err := server.writeResponse(&output, nil, nil, nil, unknownSessionError("missing")); err != nil {
		t.Fatal(err)
	}
	if output.Len() != 0 {
		t.Fatalf("notification error produced output: %q", output.String())
	}
}

func TestWriteResponseMapsErrorCodes(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"invalid params", invalidParamsf("bad value"), CodeInvalidParams},
		{"invalid request type", invalidRequestError{errors.New("duplicate id")}, CodeInvalidRequest},
		{"invalid request sentinel", fmt.Errorf("%w: missing", ErrInvalidRequest), CodeInvalidRequest},
		{"resource not found", unknownSessionError("missing"), CodeResourceNotFound},
		{"method not found", fmt.Errorf("%w: nope", ErrMethodNotSupported), CodeMethodNotFound},
		{"cancelled", errRequestCancelled, CodeRequestCancelled},
		{"internal", errors.New("save failed"), CodeInternalError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			if err := (&Server{}).writeResponse(&output, json.RawMessage("5"), nil, nil, tc.err); err != nil {
				t.Fatal(err)
			}
			frames := decodeFrames(t, output.String())
			if got := frameErrorCode(t, frames[0]); got != tc.want {
				t.Fatalf("error code = %d, want %d (%s)", got, tc.want, output.String())
			}
		})
	}
}

func TestDecodeRequestValidatesEnvelope(t *testing.T) {
	_, parseErr := decodeRequest([]byte(`{"jsonrpc":"2.0","id":`))
	if parseErr == nil || parseErr.Error.Code != CodeParseError {
		t.Fatalf("invalid JSON error = %#v, want parse error", parseErr)
	}
	encoded, _ := json.Marshal(parseErr)
	if !strings.Contains(string(encoded), `"id":null`) {
		t.Fatalf("parse error wire = %s, want id null", encoded)
	}

	for name, line := range map[string]string{
		"missing jsonrpc": `{"id":1,"method":"session/list"}`,
		"wrong jsonrpc":   `{"jsonrpc":"1.0","id":1,"method":"session/list"}`,
		"missing method":  `{"jsonrpc":"2.0","id":1}`,
	} {
		_, resp := decodeRequest([]byte(line))
		if resp == nil || resp.Error == nil || resp.Error.Code != CodeInvalidRequest {
			t.Fatalf("%s: error = %#v, want invalid request", name, resp)
		}
	}
	request, resp := decodeRequest([]byte(`{"jsonrpc":"2.0","id":"abc","method":"session/list"}`))
	if resp != nil || request.Method != "session/list" || string(request.ID) != `"abc"` {
		t.Fatalf("valid request decode = %#v, err = %#v", request, resp)
	}
}

func TestValidatePromptBlocks(t *testing.T) {
	valid := [][]ContentBlock{
		{{Type: BlockTypeText, Text: "hello"}},
		{{Type: BlockTypeText, Text: "look"}, {Type: BlockTypeImage, Data: "aGVsbG8=", MIMEType: "image/png"}},
		{{Type: BlockTypeResource, Resource: &EmbeddedTextResource{URI: "file:///a.txt", Text: "content"}}},
		{{Type: BlockTypeResource, Resource: &EmbeddedTextResource{URI: "file:///a.bin", Blob: "YmxvYg=="}}},
		{{Type: BlockTypeResourceLink, Name: "a.txt", URI: "file:///a.txt"}},
	}
	for i, blocks := range valid {
		if err := validatePromptBlocks(blocks); err != nil {
			t.Errorf("valid case %d rejected: %v", i, err)
		}
	}
	invalid := [][]ContentBlock{
		nil,
		{},
		{{Type: BlockTypeText}},
		{{Type: BlockTypeImage, Data: "x"}},
		{{Type: BlockTypeImage, MIMEType: "image/png"}},
		{{Type: BlockTypeResource}},
		{{Type: BlockTypeResourceLink, URI: "file:///a"}},
		{{Type: BlockTypeAudio}},
		{{Type: BlockType("video")}},
	}
	for i, blocks := range invalid {
		err := validatePromptBlocks(blocks)
		if err == nil {
			t.Errorf("invalid case %d accepted", i)
			continue
		}
		var params invalidParamsError
		if !errors.As(err, &params) {
			t.Errorf("invalid case %d error %v is not invalid params", i, err)
		}
	}
}

func TestServePromptRejectsInvalidContentWithInvalidParams(t *testing.T) {
	server := newTestServer(t, permission.ModeAsk)
	var output bytes.Buffer
	if _, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "initialize", Params: json.RawMessage(`{"protocolVersion":1}`),
	}, &output); err != nil {
		t.Fatal(err)
	}
	output.Reset()
	result, _, err := server.dispatch(context.Background(), RPCRequest{
		JSONRPC: "2.0", ID: json.RawMessage("1"), Method: "session/new",
		Params: mustJSON(t, SessionNewParams{Cwd: t.TempDir()}),
	}, &output)
	if err != nil {
		t.Fatal(err)
	}
	sessionID := result.(SessionNewResult).SessionID

	prompt := `{"jsonrpc":"2.0","id":2,"method":"session/prompt","params":{"sessionId":"` + sessionID + `","prompt":[]}}` + "\n"
	if err := server.Serve(context.Background(), strings.NewReader(prompt), &output); err != nil {
		t.Fatalf("Serve error = %v", err)
	}
	frames := decodeFrames(t, output.String())
	if len(frames) != 1 || string(frames[0]["id"]) != "2" {
		t.Fatalf("response frames = %#v", frames)
	}
	if got := frameErrorCode(t, frames[0]); got != CodeInvalidParams {
		t.Fatalf("empty prompt error code = %d, want %d", got, CodeInvalidParams)
	}

	output.Reset()
	unknown := `{"jsonrpc":"2.0","id":3,"method":"session/prompt","params":{"sessionId":"missing","prompt":[{"type":"text","text":"hi"}]}}` + "\n"
	if err := server.Serve(context.Background(), strings.NewReader(unknown), &output); err != nil {
		t.Fatalf("Serve error = %v", err)
	}
	frames = decodeFrames(t, output.String())
	if got := frameErrorCode(t, frames[0]); got != CodeResourceNotFound {
		t.Fatalf("unknown session error code = %d, want %d", got, CodeResourceNotFound)
	}
}

func TestMCPServerConfigMatchesPinnedSchema(t *testing.T) {
	config := MCPServerConfig{
		Type: "stdio", Name: "local", Command: "mcp-server",
		Args: []string{"--stdio"}, Env: []string{"TOKEN=value"},
	}
	encoded, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"env":[{"name":"TOKEN","value":"value"}]`) {
		t.Fatalf("encoded MCP config env = %s, want EnvVariable objects", encoded)
	}
	validateACPSchema(t, "McpServer", json.RawMessage(encoded))

	// Desktop payload shape: explicit stdio discriminator and always-present
	// args/env arrays.
	desktopPayload := map[string]any{
		"type": "stdio", "name": "docs", "command": "mcp-docs",
		"args": []string{}, "env": []map[string]string{{"name": "TOKEN", "value": "secret"}},
	}
	validateACPSchema(t, "McpServer", desktopPayload)

	var decoded MCPServerConfig
	if err := json.Unmarshal([]byte(`{"type":"stdio","name":"local","command":"mcp","args":["--stdio"],"env":[{"name":"TOKEN","value":"value"}]}`), &decoded); err != nil {
		t.Fatalf("decode schema-shaped MCP config: %v", err)
	}
	if decoded.Type != "stdio" || len(decoded.Env) != 1 || decoded.Env[0] != "TOKEN=value" {
		t.Fatalf("decoded MCP config = %#v", decoded)
	}
	if err := json.Unmarshal([]byte(`{"name":"x","command":"y","env":[{"value":"v"}]}`), &decoded); err == nil {
		t.Fatal("env object missing name accepted")
	}

	if err := validateMCPServerConfigs([]MCPServerConfig{{Type: "http", Name: "remote", Command: "unused"}}); err == nil || !strings.Contains(err.Error(), "stdio") {
		t.Fatalf("http MCP config error = %v, want unsupported transport error", err)
	}
	if err := validateMCPServerConfigs([]MCPServerConfig{{Name: "local", Command: "mcp", Env: []string{"MISSING_EQUALS"}}}); err == nil {
		t.Fatal("malformed env entry accepted")
	}
}

func TestInitializeDoesNotAdvertiseUnsupportedHTTPMCP(t *testing.T) {
	server := newTestServer(t, permission.ModeAsk)
	result, _, err := server.dispatch(context.Background(), RPCRequest{
		JSONRPC: "2.0", ID: json.RawMessage("1"), Method: "initialize",
		Params: json.RawMessage(`{"protocolVersion":1}`),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		AgentCapabilities struct {
			MCPCapabilities map[string]json.RawMessage `json:"mcpCapabilities"`
		} `json:"agentCapabilities"`
	}
	if err := json.Unmarshal(payload, &wire); err != nil {
		t.Fatal(err)
	}
	if httpCap, claimed := wire.AgentCapabilities.MCPCapabilities["http"]; claimed && string(httpCap) == "true" {
		t.Fatalf("initialize advertises unsupported MCP HTTP transport: %s", payload)
	}
}

func TestServerRequestIDsAreSmallAndMonotonic(t *testing.T) {
	server := &Server{}
	first := server.nextServerRequestID()
	second := server.nextServerRequestID()
	if first != 1 || second != 2 {
		t.Fatalf("server request ids = %d, %d; want 1, 2", first, second)
	}
	const maxSafeInteger = 1<<53 - 1
	if second > maxSafeInteger {
		t.Fatalf("server request id %d exceeds JSON safe integer range", second)
	}
}
