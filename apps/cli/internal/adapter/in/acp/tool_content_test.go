package acp

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

func TestToolCallContentVariantsValidateAgainstSchema(t *testing.T) {
	editCall, err := tool.NewCall("edit-1", tool.NameEdit, json.RawMessage(`{"action":"replace","filePath":"main.go","oldString":"old","newString":"new"}`))
	if err != nil {
		t.Fatal(err)
	}
	editResult := tool.Result{
		CallID: editCall.ID, ToolName: editCall.Name, Output: "replaced",
		StructuredOutput: json.RawMessage(`{"path":"main.go","diff":"@@ -1 +1 @@"}`),
	}
	editContent := toolCallContentForResult(&editCall, editResult, "/workspace", false)
	var foundDiff bool
	for _, item := range editContent {
		if item["type"] == "diff" && item["path"] == "/workspace/main.go" && item["oldText"] == "old" && item["newText"] == "new" {
			foundDiff = true
		}
	}
	if !foundDiff {
		t.Fatalf("edit content missing diff variant: %#v", editContent)
	}

	subagentCall, err := tool.NewCall("sub-1", tool.NameSubagent, json.RawMessage(`{"action":"spawn","profile":"agility","task":"inspect"}`))
	if err != nil {
		t.Fatal(err)
	}
	subagentResult := tool.Result{
		CallID: subagentCall.ID, ToolName: subagentCall.Name, Output: "spawned",
		StructuredOutput: json.RawMessage(`{"agentId":"agility-7"}`),
	}
	subContent := toolCallContentForResult(&subagentCall, subagentResult, "/workspace", true)
	var foundSession bool
	for _, item := range subContent {
		if item["type"] == "session" && item["sessionId"] == "agility-7" {
			foundSession = true
		}
	}
	if !foundSession {
		t.Fatalf("subagent content missing session reference: %#v", subContent)
	}
	if got := toolCallContentForResult(&subagentCall, subagentResult, "/workspace", false); len(got) != 1 {
		t.Fatalf("session reference emitted without subagents capability: %#v", got)
	}

	terminalResult := tool.Result{
		CallID: "term-1", ToolName: tool.NameBash, Output: "ok",
		StructuredOutput: json.RawMessage(`{"terminalId":"terminal-42","exitCode":0}`),
	}
	terminalCall, _ := tool.NewCall("term-1", tool.NameBash, json.RawMessage(`{"command":"echo ok"}`))
	terminalContent := toolCallContentForResult(&terminalCall, terminalResult, "/workspace", false)
	var foundTerminal bool
	for _, item := range terminalContent {
		if item["type"] == "terminal" && item["terminalId"] == "terminal-42" {
			foundTerminal = true
		}
	}
	if !foundTerminal {
		t.Fatalf("terminal content variant missing: %#v", terminalContent)
	}

	for _, tc := range []struct {
		call    *tool.Call
		result  tool.Result
		caps    bool
		content []map[string]any
	}{
		{&editCall, editResult, false, editContent},
		{&subagentCall, subagentResult, true, subContent},
		{&terminalCall, terminalResult, false, terminalContent},
	} {
		update := map[string]any{
			"sessionUpdate": "tool_call_update",
			"toolCallId":    tc.call.ID,
			"status":        "completed",
			"content":       tc.content,
			"rawOutput":     rawOutputForResult(tc.result),
		}
		notification := RPCNotification{
			JSONRPC: "2.0", Method: "session/update",
			Params: map[string]any{"sessionId": "s1", "update": update},
		}
		assertACPSchema(t, "SessionNotification", notification.Params)
	}
}

func checkTerminalToolUpdate(t *testing.T, frame map[string]json.RawMessage) bool {
	t.Helper()
	assertACPSchema(t, "SessionNotification", json.RawMessage(frame["params"]))
	var params struct {
		Update map[string]json.RawMessage `json:"update"`
	}
	if err := json.Unmarshal(frame["params"], &params); err != nil {
		t.Fatal(err)
	}
	var kind string
	if err := json.Unmarshal(params.Update["sessionUpdate"], &kind); err != nil || kind != "tool_call_update" {
		return false
	}
	var content []map[string]any
	if err := json.Unmarshal(params.Update["content"], &content); err != nil {
		t.Fatal(err)
	}
	var sawTerminal bool
	for _, item := range content {
		if item["type"] == "terminal" && item["terminalId"] == "term-1" {
			sawTerminal = true
		}
	}
	if !sawTerminal {
		t.Fatalf("tool_call_update missing terminal content: %#v", content)
	}
	var rawOutput map[string]any
	if err := json.Unmarshal(params.Update["rawOutput"], &rawOutput); err != nil {
		t.Fatal(err)
	}
	if rawOutput["terminalId"] != "term-1" {
		t.Fatalf("rawOutput = %#v", rawOutput)
	}
	return true
}

func TestClientTerminalBashProducesTerminalToolCallContent(t *testing.T) {
	server := newTestServer(t, permission.ModeAlwaysApprove)
	server.registry = acpRegistry{handler: acpHandler{definition: tool.Definition{
		Name: tool.NameBash, Description: "shell", Kind: tool.KindBash,
	}}}
	h := startServeHarness(t, server)
	h.request(1, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{"terminal": true},
	})
	if frame := h.response(1, 2*time.Second); len(frame["error"]) != 0 {
		t.Fatalf("initialize failed: %s", frame["error"])
	}
	h.request(2, "session/new", SessionNewParams{Cwd: t.TempDir()})
	newFrame := h.response(2, 2*time.Second)
	var created SessionNewResult
	if err := json.Unmarshal(newFrame["result"], &created); err != nil {
		t.Fatal(err)
	}
	h.request(3, "session/prompt", SessionPromptParams{
		SessionID: created.SessionID,
		Prompt:    []ContentBlock{{Type: BlockTypeText, Text: `/call bash {"command":"echo hi"}`}},
	})
	var sawToolUpdate bool
	deadline := time.After(3 * time.Second)
	for {
		select {
		case frame := <-h.frames:
			method := strings.Trim(string(frame["method"]), `"`)
			switch method {
			case "terminal/create":
				assertACPSchema(t, "CreateTerminalRequest", json.RawMessage(frame["params"]))
				h.respond(frame["id"], map[string]any{"terminalId": "term-1"})
			case "terminal/wait_for_exit":
				assertACPSchema(t, "WaitForTerminalExitRequest", json.RawMessage(frame["params"]))
				h.respond(frame["id"], map[string]any{"exitCode": 0})
			case "terminal/output":
				assertACPSchema(t, "TerminalOutputRequest", json.RawMessage(frame["params"]))
				h.respond(frame["id"], map[string]any{"output": "hi\n", "truncated": false})
			case "terminal/release":
				h.respond(frame["id"], map[string]any{})
			case "session/update":
				if checkTerminalToolUpdate(t, frame) {
					sawToolUpdate = true
				}
			case "":
				if string(frame["id"]) == "3" {
					if len(frame["error"]) != 0 {
						t.Fatalf("prompt failed: %s", frame["error"])
					}
					if !sawToolUpdate {
						t.Fatal("prompt completed without tool_call_update")
					}
					return
				}
			}
		case frame := <-h.notifications:
			if string(frame["method"]) != `"session/update"` {
				continue
			}
			if checkTerminalToolUpdate(t, frame) {
				sawToolUpdate = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for terminal tool flow")
		}
	}
}
