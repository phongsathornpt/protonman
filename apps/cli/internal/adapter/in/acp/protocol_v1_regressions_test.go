package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/sessionfs"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/session"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

func TestSessionSetupRequestsRequireSchemaFields(t *testing.T) {
	server := newTestServer(t, permission.ModeAsk)
	cases := []struct {
		name   string
		method string
		params string
		want   string
	}{
		{"new missing cwd", "session/new", `{}`, "cwd"},
		{"new missing mcpServers", "session/new", `{"cwd":"/tmp"}`, "mcpServers"},
		{"new null cwd", "session/new", `{"cwd":null,"mcpServers":[]}`, "cwd"},
		{"new relative cwd", "session/new", `{"cwd":"relative","mcpServers":[]}`, "absolute"},
		{"load missing cwd", "session/load", `{"sessionId":"s","mcpServers":[]}`, "cwd"},
		{"load missing mcpServers", "session/load", `{"sessionId":"s","cwd":"/tmp"}`, "mcpServers"},
		{"resume missing cwd", "session/resume", `{"sessionId":"s"}`, "cwd"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := server.dispatch(context.Background(), RPCRequest{
				Method: tc.method, Params: json.RawMessage(tc.params),
			}, &bytes.Buffer{})
			if err == nil {
				t.Fatal("dispatch succeeded, want invalid params")
			}
			var invalid invalidParamsError
			if !errors.As(err, &invalid) {
				t.Fatalf("error = %T %v, want invalidParamsError", err, err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want mention of %q", err, tc.want)
			}
		})
	}
}

func TestSessionSetupDTOsMarshalRequiredFieldsAndValidate(t *testing.T) {
	values := map[string]any{
		"NewSessionRequest": SessionNewParams{Cwd: "/tmp", SystemPrompt: &SystemPrompt{
			Mode: "append", Content: []ContentBlock{{Type: BlockTypeText, Text: "Be concise."}},
		}, ConfigOptions: []InitialSessionConfigOption{
			{ConfigID: "reasoning", Value: json.RawMessage(`"high"`)},
		}},
		"LoadSessionRequest":   SessionLoadParams{SessionID: "s1", Cwd: "/tmp"},
		"ResumeSessionRequest": SessionResumeParams{SessionID: "s1", Cwd: "/tmp"},
	}
	for definition, value := range values {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("marshal %s: %v", definition, err)
		}
		assertACPSchema(t, definition, json.RawMessage(encoded))
	}
}

func TestACPSessionListResponseIncludesRequiredCwd(t *testing.T) {
	server := newTestServer(t, permission.ModeAsk)
	cwd := t.TempDir()
	created, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/new", Params: mustJSON(t, SessionNewParams{Cwd: cwd}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	_ = created
	result, _, err := server.dispatch(context.Background(), RPCRequest{Method: "session/list"}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	assertACPSchema(t, "ListSessionsResponse", result)
}

func TestACPSessionModeUpdateAndEmptyResultsMatchSchema(t *testing.T) {
	server := newTestServer(t, permission.ModeAsk)
	created, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/new", Params: mustJSON(t, SessionNewParams{Cwd: t.TempDir()}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	sessionID := created.(SessionNewResult).SessionID

	setResult, notify, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/set_mode",
		Params: mustJSON(t, SessionSetModeParams{SessionID: sessionID, ModeID: "plan"}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if setResult == nil {
		t.Fatal("session/set_mode result = nil, want empty object")
	}
	if notify == nil || notify.Method != "session/update" {
		t.Fatalf("session/set_mode notification = %#v", notify)
	}
	assertACPSchema(t, "SessionNotification", notify.Params)
	encodedNotify, err := json.Marshal(notify.Params)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encodedNotify), `"currentModeId":"plan"`) {
		t.Fatalf("mode update = %s, want currentModeId", encodedNotify)
	}
	if strings.Contains(string(encodedNotify), `"modeId"`) {
		t.Fatalf("mode update still contains legacy modeId: %s", encodedNotify)
	}

	var output bytes.Buffer
	if err := server.writeResponse(&output, json.RawMessage("2"), setResult, notify, nil); err != nil {
		t.Fatal(err)
	}
	frames := decodeFrames(t, output.String())
	if len(frames) != 2 || string(frames[0]["result"]) != "{}" {
		t.Fatalf("set_mode frames = %#v, want response result {} then notification", frames)
	}

	deleteResult, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/delete", Params: mustJSON(t, SessionDeleteParams{SessionID: sessionID}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if deleteResult == nil {
		t.Fatal("session/delete result = nil, want empty object")
	}
	deleteJSON, err := json.Marshal(deleteResult)
	if err != nil {
		t.Fatal(err)
	}
	if string(deleteJSON) != "{}" {
		t.Fatalf("session/delete result = %s, want {}", deleteJSON)
	}
}

func TestACPSessionLoadResumeUnknownReturnResourceNotFound(t *testing.T) {
	store, err := sessionfs.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := newTestServer(t, permission.ModeAsk)
	server.sessionService = app.NewSessions(store)
	registryCalled := false
	WithSessionRegistryFactory(func(string, string, []string) (tool.Registry, error) {
		registryCalled = true
		return server.registry, nil
	})(server)

	for _, request := range []RPCRequest{
		{Method: "session/load", Params: mustJSON(t, SessionLoadParams{SessionID: "missing", Cwd: t.TempDir()})},
		{Method: "session/resume", Params: mustJSON(t, SessionResumeParams{SessionID: "missing", Cwd: t.TempDir()})},
	} {
		_, _, err := server.dispatch(context.Background(), request, &bytes.Buffer{})
		if err == nil {
			t.Fatalf("%s unknown session error = nil", request.Method)
		}
		rpcErr := rpcErrorFor(err)
		if rpcErr.Code != CodeResourceNotFound {
			t.Fatalf("%s error code = %d, want %d", request.Method, rpcErr.Code, CodeResourceNotFound)
		}
		data, ok := rpcErr.Data.(map[string]string)
		if !ok || data["sessionId"] != "missing" {
			t.Fatalf("%s error data = %#v, want sessionId missing", request.Method, rpcErr.Data)
		}
		var output bytes.Buffer
		if err := server.writeResponse(&output, json.RawMessage("1"), nil, nil, err); err != nil {
			t.Fatal(err)
		}
		frames := decodeFrames(t, output.String())
		if len(frames) != 1 {
			t.Fatalf("%s frames = %d, want 1", request.Method, len(frames))
		}
		var wireErr RPCError
		if err := json.Unmarshal(frames[0]["error"], &wireErr); err != nil {
			t.Fatal(err)
		}
		if wireErr.Code != CodeResourceNotFound {
			t.Fatalf("%s wire error = %#v", request.Method, wireErr)
		}
		assertACPSchema(t, "Error", wireErr)
	}
	if registryCalled {
		t.Fatal("unknown session setup invoked session registry factory")
	}
	if len(server.sessions) != 0 {
		t.Fatalf("unknown load/resume created sessions: %#v", server.sessions)
	}
}

func TestACPInitializeNegotiatesSubagentCapability(t *testing.T) {
	server := newTestServer(t, permission.ModeAsk)
	if server.supportsSubagents() {
		t.Fatal("subagents enabled before initialize")
	}
	_, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "initialize",
		Params: json.RawMessage(`{"protocolVersion":1,"clientCapabilities":{"subagents":{}}}`),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if !server.supportsSubagents() {
		t.Fatal("subagents capability not recorded from initialize")
	}
	created, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/new", Params: mustJSON(t, SessionNewParams{Cwd: t.TempDir()}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	sess, ok := server.lookupSession(created.(SessionNewResult).SessionID)
	if !ok || !sess.supportsSubagentUpdates() {
		t.Fatalf("new session subagent capability = %v (found=%v), want true", ok, ok)
	}

	plain := newTestServer(t, permission.ModeAsk)
	_, _, err = plain.dispatch(context.Background(), RPCRequest{
		Method: "initialize", Params: json.RawMessage(`{"protocolVersion":1}`),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if plain.supportsSubagents() {
		t.Fatal("subagents capability enabled without client advertisement")
	}
}

func TestServeRejectsRequestsBeforeInitialize(t *testing.T) {
	server := newTestServer(t, permission.ModeAsk)
	h := startServeHarness(t, server)
	h.request(1, "session/list", SessionListParams{})
	frame := h.response(1, 2*time.Second)
	if got := errorCode(t, frame); got != CodeInvalidRequest {
		t.Fatalf("pre-initialize request error code = %d, want %d", got, CodeInvalidRequest)
	}

	h.request(2, "initialize", InitializeParams{ProtocolVersion: ProtocolVersion})
	if frame := h.response(2, 2*time.Second); len(frame["error"]) != 0 {
		t.Fatalf("initialize failed: %s", frame["error"])
	}
	h.request(3, "session/list", SessionListParams{})
	if frame := h.response(3, 2*time.Second); len(frame["error"]) != 0 {
		t.Fatalf("post-initialize session/list failed: %s", frame["error"])
	}
}

func TestInitializeRequiresProtocolVersion(t *testing.T) {
	server := newTestServer(t, permission.ModeAsk)
	_, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "initialize", Params: json.RawMessage(`{}`),
	}, &bytes.Buffer{})
	if err == nil {
		t.Fatal("initialize without protocolVersion succeeded")
	}
	var invalid invalidParamsError
	if !errors.As(err, &invalid) {
		t.Fatalf("error = %T %v, want invalid params", err, err)
	}
	if strings.Contains(rpcErrorFor(err).Message, "internal") {
		t.Fatalf("unexpected error mapping: %#v", rpcErrorFor(err))
	}
}

func TestSessionListPaginationCursor(t *testing.T) {
	server := newTestServer(t, permission.ModeAsk)
	server.sessions = make(map[string]*Session, 55)
	for i := range 55 {
		id := fmt.Sprintf("session-%03d", i)
		server.sessions[id] = &Session{id: id, cwd: "/tmp"}
	}
	first, err := server.listSessionsPage(context.Background(), "/tmp", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Sessions) != sessionListPageSize || first.NextCursor == "" {
		t.Fatalf("first page = %d sessions next=%q", len(first.Sessions), first.NextCursor)
	}
	if first.Sessions[0].SessionID != "session-000" {
		t.Fatalf("first session = %q, want deterministic ordering", first.Sessions[0].SessionID)
	}
	assertACPSchema(t, "ListSessionsResponse", first)

	second, err := server.listSessionsPage(context.Background(), "/tmp", first.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Sessions) != 5 || second.NextCursor != "" {
		t.Fatalf("second page = %d sessions next=%q", len(second.Sessions), second.NextCursor)
	}
	if second.Sessions[0].SessionID != "session-050" {
		t.Fatalf("second page first = %q", second.Sessions[0].SessionID)
	}
	if _, err := server.listSessionsPage(context.Background(), "/tmp", "not a cursor!"); err == nil {
		t.Fatal("invalid cursor accepted")
	} else {
		var invalid invalidParamsError
		if !errors.As(err, &invalid) {
			t.Fatalf("invalid cursor error = %T %v, want invalid params", err, err)
		}
	}
}

func TestSessionSetTitlePersistsAndNotifies(t *testing.T) {
	store, err := sessionfs.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := newTestServer(t, permission.ModeAsk)
	server.sessionService = app.NewSessions(store)
	created, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/new", Params: mustJSON(t, SessionNewParams{Cwd: t.TempDir()}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	sessionID := created.(SessionNewResult).SessionID
	result, notify, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/set_title",
		Params: mustJSON(t, SessionSetTitleParams{SessionID: sessionID, Title: "  Release plan  "}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	titleResult, ok := result.(SessionSetTitleResult)
	if !ok || titleResult.Title != "Release plan" {
		t.Fatalf("set_title result = %#v", result)
	}
	assertACPSchema(t, "SetSessionTitleResponse", result)
	if notify == nil {
		t.Fatal("set_title did not emit session_info_update")
	}
	assertACPSchema(t, "SessionNotification", notify.Params)
	encodedNotify, err := json.Marshal(notify.Params)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encodedNotify), `"title":"Release plan"`) {
		t.Fatalf("title notification = %s", encodedNotify)
	}
	listed, _, err := server.dispatch(context.Background(), RPCRequest{Method: "session/list"}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	assertACPSchema(t, "ListSessionsResponse", listed)
	var found bool
	for _, info := range listed.(SessionListResult).Sessions {
		if info.SessionID == sessionID {
			found = true
			if info.Title != "Release plan" {
				t.Fatalf("listed title = %q, want Release plan", info.Title)
			}
		}
	}
	if !found {
		t.Fatal("renamed session missing from session/list")
	}

	if _, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/set_title", Params: mustJSON(t, SessionSetTitleParams{SessionID: "missing", Title: "x"}),
	}, &bytes.Buffer{}); err == nil {
		t.Fatal("set_title unknown session succeeded")
	} else if rpcErr := rpcErrorFor(err); rpcErr.Code != CodeResourceNotFound {
		t.Fatalf("set_title unknown error = %#v", rpcErr)
	}
	if _, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/set_title", Params: mustJSON(t, SessionSetTitleParams{SessionID: sessionID, Title: "   "}),
	}, &bytes.Buffer{}); err == nil {
		t.Fatal("set_title empty title succeeded")
	}
}

func TestSessionSetTitleUpdatesInactivePersistedSession(t *testing.T) {
	store, err := sessionfs.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := newTestServer(t, permission.ModeAsk)
	server.sessionService = app.NewSessions(store)
	const sessionID = "inactive-title"
	if err := store.Save(context.Background(), sessionID, session.State{
		SessionID: sessionID, PermissionMode: "ask",
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/set_title",
		Params: mustJSON(t, SessionSetTitleParams{SessionID: sessionID, Title: "Stored title"}),
	}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	state, found, err := store.Load(context.Background(), sessionID)
	if err != nil || !found {
		t.Fatalf("reload state: found=%v err=%v", found, err)
	}
	if state.Title != "Stored title" {
		t.Fatalf("persisted title = %q", state.Title)
	}
	if _, ok := server.lookupSession(sessionID); ok {
		t.Fatal("set_title on inactive session created a resident session")
	}
}

func TestReplayHistoryStreamsFullConversation(t *testing.T) {
	sess := &Session{id: "replay-session", cwd: "/workspace"}
	sess.SetMessages([]model.Message{
		{ID: "msg-user", Role: model.RoleUser, Content: "hello"},
		{
			ID: "msg-assistant", Role: model.RoleAssistant, Content: "working",
			ReasoningContent: "thinking",
			Parts:            []model.ContentPart{{Type: model.ContentPartText, Text: "working"}},
			ToolCalls: []model.ToolCall{{
				ID: "call-1", Name: "read", Arguments: json.RawMessage(`{"path":"main.go"}`),
			}},
		},
		{
			ID: "msg-tool", Role: model.RoleTool, ToolCallID: "call-1",
			ToolName: "read", Content: "package main",
		},
	})
	var notifications []RPCNotification
	if err := sess.ReplayHistory(func(n RPCNotification) error {
		notifications = append(notifications, n)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	kinds := make(map[string]int)
	for _, notification := range notifications {
		assertACPSchema(t, "SessionNotification", notification.Params)
		update := updateKind(t, notification)
		kind, _ := update["sessionUpdate"].(string)
		kinds[kind]++
	}
	for _, want := range []string{"user_message_chunk", "agent_thought_chunk", "agent_message_chunk", "tool_call", "tool_call_update"} {
		if kinds[want] == 0 {
			t.Fatalf("replay missing %s: %#v", want, kinds)
		}
	}
}

func TestSessionNewSystemPromptValidationAndPersistence(t *testing.T) {
	store, err := sessionfs.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := newTestServer(t, permission.ModeAsk)
	server.sessionService = app.NewSessions(store)
	valid := &SystemPrompt{Mode: "append", Content: []ContentBlock{{Type: BlockTypeText, Text: "Follow project rules."}}}
	created, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/new",
		Params: mustJSON(t, SessionNewParams{Cwd: t.TempDir(), SystemPrompt: valid}),
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	sessionID := created.(SessionNewResult).SessionID
	sess, ok := server.lookupSession(sessionID)
	if !ok || sess.SystemPrompt() != "Follow project rules." {
		t.Fatalf("system prompt = %q (found=%v)", sess.SystemPrompt(), ok)
	}

	for _, invalid := range []*SystemPrompt{
		{Mode: "override", Content: []ContentBlock{{Type: BlockTypeText, Text: "replace"}}},
		{Mode: "append", Content: nil},
		{Mode: "append", Content: []ContentBlock{{Type: BlockTypeImage, Data: "abc", MIMEType: "image/png"}}},
	} {
		before := len(server.sessions)
		_, _, err := server.dispatch(context.Background(), RPCRequest{
			Method: "session/new",
			Params: mustJSON(t, SessionNewParams{Cwd: t.TempDir(), SystemPrompt: invalid}),
		}, &bytes.Buffer{})
		if err == nil {
			t.Fatalf("invalid systemPrompt accepted: %#v", invalid)
		}
		var invalidParams invalidParamsError
		if !errors.As(err, &invalidParams) {
			t.Fatalf("error = %T %v, want invalid params", err, err)
		}
		if len(server.sessions) != before {
			t.Fatal("invalid systemPrompt created a session")
		}
	}
}

func TestACPLegacySessionListRecoversWorkspacePathFromResolver(t *testing.T) {
	store, err := sessionfs.NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	workspace := t.TempDir()
	resolved, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		t.Fatal(err)
	}
	resolved = filepath.Clean(resolved)
	key := session.WorkspaceKey(resolved)
	sessionID := "workspace-" + key + "-20260914-072904.356122000-956d1efa58619287"
	if err := store.Save(context.Background(), sessionID, session.State{
		PermissionMode: permission.ModeAsk.String(),
		WorkspaceKey:   key,
		WorkspaceName:  "legacy",
	}); err != nil {
		t.Fatal(err)
	}
	resolverCalls := 0
	sessions := app.NewSessions(store).WithWorkspacePathResolver(func(_ context.Context, workspaceKey string) (string, error) {
		resolverCalls++
		if workspaceKey != key {
			return "", nil
		}
		return resolved, nil
	})
	server := newTestServer(t, permission.ModeAsk)
	server.sessionService = sessions

	listed, _, err := server.dispatch(context.Background(), RPCRequest{Method: "session/list"}, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	var listedCwd string
	for _, info := range listed.(SessionListResult).Sessions {
		if info.SessionID == sessionID {
			listedCwd = info.Cwd
			break
		}
	}
	if listedCwd != resolved {
		t.Fatalf("session/list cwd = %q, want %q", listedCwd, resolved)
	}
	if resolverCalls != 1 {
		t.Fatalf("resolver calls = %d, want 1", resolverCalls)
	}

	if _, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/resume",
		Params: mustJSON(t, SessionResumeParams{SessionID: sessionID, Cwd: listedCwd}),
	}, &bytes.Buffer{}); err != nil {
		t.Fatalf("session/resume error = %v", err)
	}
	if _, _, err := server.dispatch(context.Background(), RPCRequest{
		Method: "session/set_title",
		Params: mustJSON(t, SessionSetTitleParams{SessionID: sessionID, Title: "Recovered"}),
	}, &bytes.Buffer{}); err != nil {
		t.Fatalf("session/set_title error = %v", err)
	}
	state, found, err := store.Load(context.Background(), sessionID)
	if err != nil || !found {
		t.Fatalf("load session state = found %v err %v", found, err)
	}
	if state.WorkspacePath != resolved {
		t.Fatalf("persisted workspace path = %q, want %q", state.WorkspacePath, resolved)
	}
}
