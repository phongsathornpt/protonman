//go:build desktop_wails

package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func TestInitializeACPParamsAdvertisesTerminalAuthCapability(t *testing.T) {
	params := initializeACPParams()
	if params["protocolVersion"] != 1 {
		t.Fatalf("protocolVersion = %#v, want 1", params["protocolVersion"])
	}
	capabilities, ok := params["clientCapabilities"].(map[string]any)
	if !ok {
		t.Fatalf("clientCapabilities = %#v", params["clientCapabilities"])
	}
	auth, ok := capabilities["auth"].(map[string]any)
	if !ok {
		t.Fatalf("auth capabilities = %#v", capabilities["auth"])
	}
	terminal, ok := auth["terminal"].(bool)
	if !ok || terminal != supportsTerminalAuthentication() {
		t.Fatalf("auth.terminal = %#v, want %t", auth["terminal"], supportsTerminalAuthentication())
	}
	if _, ok := capabilities["subagents"].(map[string]any); !ok {
		t.Fatalf("subagents capability missing: %#v", capabilities)
	}
}

func TestInitializeFeaturesParsesAllCapabilities(t *testing.T) {
	var response initializeACPResponse
	raw := `{
		"protocolVersion": 1,
		"agentCapabilities": {
			"loadSession": true,
			"promptCapabilities": {"image": true, "audio": true, "embeddedContext": true},
			"mcpCapabilities": {"http": true, "sse": true},
			"sessionCapabilities": {
				"additionalDirectories": {}, "list": {}, "delete": {}, "close": {},
				"resume": {}, "title": {}, "options": {}, "systemPrompt": {}
			},
			"auth": {"status": {}, "logout": {}}
		},
		"authMethods": [{"id": "login", "name": "Sign in", "type": "agent"}]
	}`
	if err := json.Unmarshal([]byte(raw), &response); err != nil {
		t.Fatal(err)
	}
	features := response.features()
	if !features.SupportsLoadSession || !features.SupportsPromptImage || !features.SupportsPromptAudio ||
		!features.SupportsPromptEmbeddedContext || !features.SupportsMCPHTTP || !features.SupportsMCPSSE ||
		!features.SupportsAdditionalDirectories || !features.SupportsSessionList || !features.SupportsSessionDelete ||
		!features.SupportsSessionClose || !features.SupportsSessionResume || !features.SupportsSessionTitle ||
		!features.SupportsSessionOptions || !features.SupportsSessionSystemPrompt ||
		!features.SupportsAuthStatus || !features.SupportsLogout {
		t.Fatalf("features = %#v", features)
	}
	if len(features.AuthMethods) != 1 || features.AuthMethods[0].ID != "login" {
		t.Fatalf("auth methods = %#v", features.AuthMethods)
	}

	var empty initializeACPResponse
	if err := json.Unmarshal([]byte(`{"protocolVersion":1,"agentCapabilities":{}}`), &empty); err != nil {
		t.Fatal(err)
	}
	none := empty.features()
	if none.SupportsLoadSession || none.SupportsSessionDelete || none.SupportsSessionClose ||
		none.SupportsSessionTitle || none.SupportsSessionOptions || none.SupportsAuthStatus || none.SupportsLogout {
		t.Fatalf("empty capabilities enabled: %#v", none)
	}
}

type pagedListClient struct {
	calls   []scriptedACPCall
	results []map[string]any
	index   int
}

func (c *pagedListClient) Call(_ context.Context, method string, params any, result any) error {
	c.calls = append(c.calls, scriptedACPCall{method: method, params: params})
	if method != "session/list" || c.index >= len(c.results) {
		return nil
	}
	payload := c.results[c.index]
	c.index++
	if result == nil {
		return nil
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return json.Unmarshal(encoded, result)
}

func TestListAllACPSessionsPaginates(t *testing.T) {
	client := &pagedListClient{results: []map[string]any{
		{"sessions": []map[string]any{{"sessionId": "s1", "cwd": "/workspace"}}, "nextCursor": "page-2"},
		{"sessions": []map[string]any{{"sessionId": "s2", "cwd": "/workspace"}}},
	}}
	sessions, err := listAllACPSessions(context.Background(), client)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 2 || sessions[0].ID != "s1" || sessions[1].ID != "s2" {
		t.Fatalf("sessions = %#v", sessions)
	}
	if len(client.calls) != 2 {
		t.Fatalf("calls = %d, want 2 pages", len(client.calls))
	}
	first, _ := client.calls[0].params.(map[string]any)
	if _, ok := first["cursor"]; ok {
		t.Fatalf("first page unexpectedly sent cursor: %#v", first)
	}
	second, _ := client.calls[1].params.(map[string]any)
	if second["cursor"] != "page-2" {
		t.Fatalf("second page cursor = %#v, want page-2", second["cursor"])
	}

	looping := &pagedListClient{results: []map[string]any{
		{"sessions": []map[string]any{}, "nextCursor": "loop"},
		{"sessions": []map[string]any{}, "nextCursor": "loop"},
	}}
	if _, err := listAllACPSessions(context.Background(), looping); err == nil {
		t.Fatal("repeated session/list cursor was accepted")
	}
}

func TestConfigOptionsBooleanAndSessionSetupProjection(t *testing.T) {
	var result struct {
		Modes         *acpModeState     `json:"modes"`
		ConfigOptions []acpConfigOption `json:"configOptions"`
	}
	raw := `{
		"modes": {"currentModeId": "always-approve", "availableModes": [{"id": "ask", "name": "Ask"}, {"id": "plan", "name": "Plan"}]},
		"configOptions": [
			{"id": "model", "name": "Model", "type": "select", "currentValue": "gpt-a", "options": [{"value": "gpt-a", "name": "GPT A"}, {"value": "gpt-b", "name": "GPT B"}]},
			{"id": "reasoning", "name": "Reasoning", "type": "select", "currentValue": "high", "options": [{"value": "high", "name": "High"}]},
			{"id": "lowConcurrency", "name": "Low concurrency", "type": "select", "currentValue": "on", "options": [{"value": "on", "name": "On"}]},
			{"id": "autoApprove", "name": "Auto approve", "type": "boolean", "currentValue": true}
		]
	}`
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		t.Fatal(err)
	}
	controller := newTestController()
	session := &desktopstate.SessionState{ID: "session-1", AgentID: ProtonmanAgentID}
	controller.mu.Lock()
	changed := applySessionSetupLocked(controller, session, result.ConfigOptions, nil, result.Modes)
	controller.mu.Unlock()
	if !changed {
		t.Fatal("session setup did not report changes")
	}
	if session.Runtime.Model != "gpt-a" || session.Runtime.Reasoning != "high" || session.Runtime.LowConcurrency != "on" {
		t.Fatalf("runtime = %+v", session.Runtime)
	}
	if session.Runtime.PermissionMode != "always-approve" {
		t.Fatalf("permission mode from boolean autoApprove = %q, want always-approve", session.Runtime.PermissionMode)
	}
	if len(session.ConfigOptions) != 4 || session.ConfigOptions[3].Type != "boolean" || !session.ConfigOptions[3].BoolValue || session.ConfigOptions[3].CurrentValue != "true" {
		t.Fatalf("config options = %#v", session.ConfigOptions)
	}
	if len(session.Modes) != 2 || session.Modes[1].ID != "plan" {
		t.Fatalf("modes = %#v", session.Modes)
	}
	if len(session.AvailableModels) != 2 || session.AvailableModels[1] != "gpt-b" {
		t.Fatalf("available models = %#v", session.AvailableModels)
	}
	initial := initialSessionConfigOptions(result.ConfigOptions, "gpt-b")
	if len(initial) != 1 || initial[0]["configId"] != "model" || initial[0]["type"] != "select" || initial[0]["value"] != "gpt-b" {
		t.Fatalf("initial config options = %#v", initial)
	}
	if initial := initialSessionConfigOptions(result.ConfigOptions, "missing"); len(initial) != 0 {
		t.Fatalf("unknown model initial config options = %#v", initial)
	}
}

func TestHandleACPConfigOptionUpdateWithBoolean(t *testing.T) {
	controller := newTestController()
	controller.state.Sessions[0].Runtime.PermissionMode = "ask"
	params := map[string]any{
		"sessionId": "session-1",
		"update": map[string]any{
			"sessionUpdate": "config_option_update",
			"configOptions": []map[string]any{
				{"id": "permissionMode", "name": "Permission mode", "type": "select", "currentValue": "ask", "options": []map[string]any{{"value": "ask", "name": "Ask"}}},
				{"id": "autoApprove", "name": "Auto approve", "type": "boolean", "currentValue": true},
			},
		},
	}
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", params["update"].(map[string]any)))
	controller.mu.RLock()
	session := controller.state.Sessions[0]
	controller.mu.RUnlock()
	if len(session.ConfigOptions) != 2 || session.ConfigOptions[1].Type != "boolean" || !session.ConfigOptions[1].BoolValue {
		t.Fatalf("config options = %#v", session.ConfigOptions)
	}
	if session.Runtime.PermissionMode != "ask" {
		t.Fatalf("permission mode = %q; explicit permissionMode option must win", session.Runtime.PermissionMode)
	}
}

func TestHandleACPAdditionalSessionUpdates(t *testing.T) {
	controller := newTestController()
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "session_info_update",
		"title":         "Renamed by agent",
		"updatedAt":     "2026-12-01T10:00:00Z",
	}))
	if got := controller.state.Sessions[0]; got.Title != "Renamed by agent" || !got.LastActivityAt.Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("session info = %#v", got)
	}
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "usage_update",
		"used":          120,
		"size":          1000,
		"cost":          map[string]any{"amount": 0.25, "currency": "USD"},
	}))
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "available_commands_update",
		"availableCommands": []map[string]any{
			{"name": "compact", "description": "Compact context"},
			{"name": "review", "description": "Review code"},
		},
	}))
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "agent_thought_chunk",
		"content":       map[string]any{"type": "text", "text": "considering options"},
	}))
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate":      "session_message",
		"senderSessionId":    "parent-session",
		"recipientSessionId": "child-1",
		"content":            []map[string]any{{"type": "text", "text": "message content"}},
	}))
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "tool_call_update",
		"toolCallId":    "tool-1",
		"status":        "completed",
		"content": []map[string]any{
			{"type": "diff", "path": "/workspace/a.go", "newText": "+package main"},
			{"type": "terminal", "terminalId": "term-1"},
			{"type": "session", "sessionId": "child-9"},
		},
		"rawOutput": map[string]any{"ok": true},
	}))
	controller.mu.Lock()
	controller.flushMessageStreamsLocked("session-1")
	controller.mu.Unlock()
	session := controller.state.Sessions[0]
	if session.Usage.Used != 120 || session.Usage.Size != 1000 || !session.Usage.HasCost || session.Usage.CostAmount != 0.25 || session.Usage.Currency != "USD" {
		t.Fatalf("usage = %#v", session.Usage)
	}
	if len(session.AvailableCommands) != 2 || session.AvailableCommands[0].Name != "compact" {
		t.Fatalf("available commands = %#v", session.AvailableCommands)
	}
	var sawThought, sawMessage, sawTool bool
	for _, item := range session.Timeline {
		if item.Kind == desktopstate.TimelineStatus && item.Title == "Thinking" && strings.Contains(item.Text, "considering options") {
			sawThought = true
		}
		if strings.Contains(item.Text, "message content") {
			sawMessage = true
		}
		if item.ID == "tool-1" {
			sawTool = strings.Contains(item.Text, "diff --git a/workspace/a.go b/workspace/a.go") &&
				strings.Contains(item.Text, "++package main") &&
				strings.Contains(item.Text, "terminal term-1") &&
				strings.Contains(item.Text, "session child-9") &&
				item.RawOutput == `{"ok":true}`
		}
	}
	if !sawThought || !sawMessage || !sawTool {
		t.Fatalf("timeline missing updates: thought=%v message=%v tool=%v\n%#v", sawThought, sawMessage, sawTool, session.Timeline)
	}
}

func TestURLElicitationCompletionAndFormCoercion(t *testing.T) {
	controller := newTestController()
	controller.state.Sessions = []desktopstate.SessionState{{ID: "session-1", AgentID: ProtonmanAgentID, Status: desktopstate.TaskRunning}}
	controller.state.ActiveSessionID = "session-1"
	controller.state.ActiveAgentID = ProtonmanAgentID
	result, err := controller.handleElicitationRequestFrom(nil, context.Background(), requestWithParams(t, methodElicitationCreate, map[string]any{
		"message":       "Sign in",
		"mode":          "url",
		"sessionId":     "session-1",
		"elicitationId": "el-42",
		"url":           "https://example.com/login",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if result.(map[string]any)["action"] != "accept" {
		t.Fatalf("URL elicitation result = %#v", result)
	}
	controller.handleACPEvent(acpclient.Event{
		Method: "elicitation/complete",
		Params: json.RawMessage(`{"elicitationId":"el-42"}`),
	})
	controller.mu.RLock()
	var item *desktopstate.TimelineItem
	for i := range controller.state.Sessions[0].Timeline {
		if controller.state.Sessions[0].Timeline[i].ID == "elicitation-el-42" {
			item = &controller.state.Sessions[0].Timeline[i]
		}
	}
	controller.mu.RUnlock()
	if item == nil || item.Status != "completed" || !strings.Contains(item.Text, "https://example.com/login") {
		t.Fatalf("elicitation timeline item = %#v", item)
	}

	boolProp := elicitationProperty{Type: "boolean"}
	if got := coerceElicitationValue("yes", boolProp); got != true {
		t.Fatalf("boolean coercion = %#v", got)
	}
	intProp := elicitationProperty{Type: "integer"}
	if got := coerceElicitationValue("42", intProp); got != int64(42) {
		t.Fatalf("integer coercion = %#v", got)
	}
	numberProp := elicitationProperty{Type: "number"}
	if got := coerceElicitationValue("3.5", numberProp); got != 3.5 {
		t.Fatalf("number coercion = %#v", got)
	}
	listProp := elicitationProperty{Type: "array", Items: &struct {
		Type string   `json:"type"`
		Enum []string `json:"enum"`
	}{Type: "integer"}}
	if got := coerceElicitationList([]string{"1", "2"}, listProp); len(got) != 2 || got[0] != int64(1) || got[1] != int64(2) {
		t.Fatalf("array coercion = %#v", got)
	}
}

func TestAuthStatusNotificationAndNormalization(t *testing.T) {
	controller := newTestController()
	active := true
	payload, err := json.Marshal(acpAuthStatus{
		State: "authenticated",
		Accounts: []ACPAuthAccount{{
			Label: "Work", Description: "API key", Active: &active, Email: "dev@example.com",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	controller.handleACPEvent(acpclient.Event{Method: "auth/status_update", Params: payload})
	snapshot := controller.Snapshot()
	if snapshot.AuthState != "authenticated" || len(snapshot.AuthAccounts) != 1 || snapshot.AuthAccounts[0].Label != "Work" {
		t.Fatalf("auth snapshot = %q %#v", snapshot.AuthState, snapshot.AuthAccounts)
	}
	controller.handleACPEvent(acpclient.Event{
		Method: "auth/status_update",
		Params: json.RawMessage(`{"state":"future-state"}`),
	})
	if got := controller.Snapshot().AuthState; got != "unknown" {
		t.Fatalf("unknown auth state normalized to %q, want unknown", got)
	}
}

func TestToolUpdateFallsBackToRawOutput(t *testing.T) {
	controller := newTestController()
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "tool_call_update",
		"toolCallId":    "tool-raw",
		"status":        "completed",
		"rawOutput":     map[string]any{"terminalId": "term-raw", "exitCode": 0},
	}))
	controller.mu.RLock()
	defer controller.mu.RUnlock()
	for _, item := range controller.state.Sessions[0].Timeline {
		if item.ID == "tool-raw" {
			if !strings.Contains(item.Text, `"terminalId":"term-raw"`) {
				t.Fatalf("raw output timeline text = %q", item.Text)
			}
			return
		}
	}
	t.Fatal("raw output tool update missing from timeline")
}

func TestSetSessionConfigBooleanRejectsNonBooleanOption(t *testing.T) {
	controller := newTestController()
	controller.state.Sessions[0].ConfigOptions = []desktopstate.ConfigOptionState{{ID: "model", Type: "select", CurrentValue: "gpt-a"}}
	controller.SetSessionConfigBoolean("model", true)
	snapshot := controller.Snapshot()
	if !strings.Contains(snapshot.Status, "not a boolean config option") {
		t.Fatalf("status = %q", snapshot.Status)
	}
	if snapshot.RuntimeUpdating {
		t.Fatal("non-boolean option started a runtime mutation")
	}
}

func TestFormatACPUnifiedDiffAndToolMetadata(t *testing.T) {
	// Replacement diff keeps context, -old, +new, and strips leading slash.
	rep := formatACPUnifiedDiff("/src/app.go", "a\nb\nc\nd\n", "a\nB\nc\nd\n")
	for _, want := range []string{"diff --git a/src/app.go b/src/app.go", "--- a/src/app.go", "+++ b/src/app.go", "@@ -1,4 +1,4 @@", " a", "-b", "+B", " d"} {
		if !strings.Contains(rep, want) {
			t.Fatalf("replacement diff missing %q:\n%s", want, rep)
		}
	}
	// New file diff uses /dev/null.
	created := formatACPUnifiedDiff("pkg/new.go", "", "package pkg\n")
	if !strings.Contains(created, "--- /dev/null") || !strings.Contains(created, "+package pkg") {
		t.Fatalf("new file diff unexpected:\n%s", created)
	}
	// Identical non-empty content returns empty string.
	if got := formatACPUnifiedDiff("same.go", "x\n", "x\n"); got != "" {
		t.Fatalf("no-op diff = %q, want empty", got)
	}
	// Distant edits emit two separate hunks instead of one span covering the whole file.
	var oldBuf, newBuf strings.Builder
	for i := 1; i <= 30; i++ {
		line := fmt.Sprintf("line-%d\n", i)
		oldBuf.WriteString(line)
		if i == 2 {
			newBuf.WriteString("line-2-edited\n")
		} else if i == 29 {
			newBuf.WriteString("line-29-edited\n")
		} else {
			newBuf.WriteString(line)
		}
	}
	multi := formatACPUnifiedDiff("multi.txt", oldBuf.String(), newBuf.String())
	if got := strings.Count(multi, "@@ "); got != 2 {
		t.Fatalf("distant edits produced %d hunks, want 2:\n%s", got, multi)
	}
	// Truncation caps emitted lines, updates hunk counts to match emitted lines, and appends marker.
	var bigOld, bigNew strings.Builder
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&bigOld, "old-%d\n", i)
		fmt.Fprintf(&bigNew, "new-%d\n", i)
	}
	trunc := formatACPUnifiedDiff("big.txt", bigOld.String(), bigNew.String())
	if !strings.Contains(trunc, fmt.Sprintf("... (diff truncated at %d lines)", maxACPDiffLines)) {
		t.Fatalf("truncated diff missing marker:\n%s", trunc)
	}
	if !strings.Contains(trunc, fmt.Sprintf("@@ -1,%d +1,0 @@", maxACPDiffLines)) {
		t.Fatalf("truncated diff header did not reflect emitted lines:\n%s", trunc)
	}

	// handleACPEvent preserves kind, locations (capped at 8), rawInput, and rawOutput alongside content text.
	locs := make([]map[string]any, 0, 10)
	for i := range 10 {
		locs = append(locs, map[string]any{"path": fmt.Sprintf("f%d.go", i)})
	}
	controller := newTestController()
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "tool_call_update",
		"toolCallId":    "tool-meta",
		"kind":          "execute",
		"title":         "run check",
		"status":        "completed",
		"locations":     locs,
		"rawInput":      map[string]any{"command": "go test ./..."},
		"content":       []map[string]any{{"type": "content", "content": map[string]any{"type": "text", "text": "PASS"}}},
		"rawOutput":     map[string]any{"exitCode": 0},
	}))
	controller.mu.RLock()
	defer controller.mu.RUnlock()
	for _, item := range controller.state.Sessions[0].Timeline {
		if item.ID != "tool-meta" {
			continue
		}
		if item.ToolKind != "execute" {
			t.Fatalf("ToolKind = %q, want execute", item.ToolKind)
		}
		if len(item.Locations) != 8 || item.Locations[0] != "f0.go" || item.Locations[7] != "f7.go" {
			t.Fatalf("Locations = %#v, want 8 capped entries", item.Locations)
		}
		if item.RawInput != `{"command":"go test ./..."}` {
			t.Fatalf("RawInput = %q", item.RawInput)
		}
		if item.RawOutput != `{"exitCode":0}` || item.Text != "PASS" {
			t.Fatalf("RawOutput=%q Text=%q", item.RawOutput, item.Text)
		}
		return
	}
	t.Fatal("tool-meta missing from timeline")
}
