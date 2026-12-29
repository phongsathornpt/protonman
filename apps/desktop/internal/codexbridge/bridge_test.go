package codexbridge

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
)

func TestCodexBridgeHelperProcess(t *testing.T) {
	if os.Getenv("PROTONMAN_CODEX_HELPER") != "1" {
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var writeMu sync.Mutex
	send := func(v any) {
		b, _ := json.Marshal(v)
		writeMu.Lock()
		_, _ = os.Stdout.Write(append(b, '\n'))
		writeMu.Unlock()
	}
	// Note: omit "jsonrpc": "2.0" on the wire just like real codex app-server.
	var initialized bool
	var lastTurnID string
	var nextApprovalID int
	var pendingMu sync.Mutex
	pending := map[int]chan json.RawMessage{}

	for sc.Scan() {
		line := sc.Bytes()
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
		}
		if json.Unmarshal(line, &msg) != nil {
			continue
		}
		// Response to server-initiated request
		if msg.Method == "" && len(msg.ID) > 0 {
			var id int
			if json.Unmarshal(msg.ID, &id) == nil {
				pendingMu.Lock()
				ch := pending[id]
				delete(pending, id)
				pendingMu.Unlock()
				if ch != nil {
					ch <- msg.Result
				}
			}
			continue
		}
		if msg.Method == "initialized" {
			initialized = true
			continue
		}
		reply := func(res any) {
			send(map[string]any{"id": msg.ID, "result": res})
		}
		replyErr := func(code int, text string) {
			send(map[string]any{"id": msg.ID, "error": map[string]any{"code": code, "message": text}})
		}
		switch msg.Method {
		case "initialize":
			reply(map[string]any{
				"userAgent":      "codex-cli/0.180.0 (darwin arm64)",
				"platformFamily": "unix",
				"platformOs":     "macos",
			})
		case "model/list":
			reply(map[string]any{
				"data": []map[string]any{
					{
						"id":                     "gpt-5.4-codex",
						"model":                  "gpt-5.4-codex",
						"displayName":            "GPT-5.4 Codex",
						"isDefault":              true,
						"defaultReasoningEffort": "medium",
						"supportedReasoningEfforts": []map[string]any{
							{"reasoningEffort": "low", "description": "Fast"},
							{"reasoningEffort": "medium", "description": "Balanced"},
							{"reasoningEffort": "high", "description": "Deep"},
						},
					},
					{"id": "hidden-model", "hidden": true},
				},
			})
		case "thread/list":
			var p struct {
				Cursor string `json:"cursor"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			if p.Cursor == "" {
				reply(map[string]any{
					"data":       []map[string]any{{"id": "t-1", "preview": "First thread", "cwd": "/work/a", "updatedAt": 1760000000}},
					"nextCursor": "page-2",
				})
			} else {
				reply(map[string]any{
					"data": []map[string]any{{"id": "t-2", "name": "Named thread", "cwd": "/work/b", "updatedAt": 1760000100}},
				})
			}
		case "thread/start":
			if !initialized {
				replyErr(-32000, "not initialized")
				continue
			}
			reply(map[string]any{
				"thread":          map[string]any{"id": "t-new"},
				"model":           "gpt-5.4-codex",
				"reasoningEffort": "medium",
				"cwd":             "/work/a",
			})
		case "thread/resume":
			reply(map[string]any{
				"thread":          map[string]any{"id": "t-1"},
				"model":           "gpt-5.4-codex",
				"reasoningEffort": "medium",
				"cwd":             "/work/a",
			})
		case "thread/turns/list":
			var p struct {
				Cursor    string `json:"cursor"`
				ItemsView string `json:"itemsView"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			if p.Cursor == "" {
				reply(map[string]any{
					"data": []map[string]any{
						{
							"id": "turn-hist-1",
							"items": []map[string]any{
								{"type": "userMessage", "id": "u-1", "content": []map[string]any{{"type": "text", "text": "hi"}}},
								{"type": "agentMessage", "id": "a-1", "text": "hello back"},
							},
						},
					},
					"nextCursor": "turns-p2",
				})
			} else {
				reply(map[string]any{
					"data": []map[string]any{
						{"id": "turn-hist-2"},
					},
				})
			}
		case "thread/items/list":
			var p struct {
				Cursor string `json:"cursor"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			if p.Cursor == "" {
				reply(map[string]any{
					"data":       []map[string]any{{"type": "agentMessage", "id": "a-2", "text": "page1"}},
					"nextCursor": "items-p2",
				})
			} else {
				reply(map[string]any{
					"data": []map[string]any{{"type": "agentMessage", "id": "a-3", "text": "page2"}},
				})
			}
		case "thread/name/set":
			reply(map[string]any{})
		case "thread/unsubscribe":
			reply(map[string]any{})
		case "thread/delete":
			// Exercise -32601 fallback to thread/archive.
			replyErr(-32601, "method not found")
		case "thread/archive":
			reply(map[string]any{})
		case "account/read":
			reply(map[string]any{
				"account":            map[string]any{"type": "chatgpt", "email": "dev@example.com", "planType": "pro"},
				"requiresOpenaiAuth": true,
			})
		case "account/login/start":
			var p struct {
				Type string `json:"type"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			loginID := "login-1"
			if p.Type == "chatgptDeviceCode" {
				loginID = "login-dc"
				reply(map[string]any{"type": p.Type, "loginId": loginID, "verificationUrl": "https://auth.openai.com/device", "userCode": "ABCD-1234"})
			} else {
				reply(map[string]any{"type": p.Type, "loginId": loginID, "authUrl": "https://auth.openai.com/start"})
			}
			go func(id string) {
				time.Sleep(15 * time.Millisecond)
				send(map[string]any{
					"method": "account/login/completed",
					"params": map[string]any{"loginId": id, "success": true},
				})
			}(loginID)
		case "account/logout":
			reply(map[string]any{})
		case "turn/start":
			var p struct {
				ThreadID       string `json:"threadId"`
				ApprovalPolicy string `json:"approvalPolicy"`
				SandboxPolicy  struct {
					Type string `json:"type"`
				} `json:"sandboxPolicy"`
				Input []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"input"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			lastTurnID = "turn-1"
			reply(map[string]any{"turn": map[string]any{"id": lastTurnID, "status": "inProgress"}})
			text := ""
			if len(p.Input) > 0 {
				text = p.Input[0].Text
			}
			go func() {
				if strings.Contains(text, "hang") {
					send(map[string]any{
						"method": "turn/started",
						"params": map[string]any{"threadId": p.ThreadID, "turn": map[string]any{"id": lastTurnID, "status": "inProgress"}},
					})
					send(map[string]any{
						"method": "item/agentMessage/delta",
						"params": map[string]any{"threadId": p.ThreadID, "turnId": lastTurnID, "itemId": "m-hang", "delta": "hang-started"},
					})
					return
				}
				if strings.Contains(text, "approval") {
					nextApprovalID++
					id := nextApprovalID
					ch := make(chan json.RawMessage, 1)
					pendingMu.Lock()
					pending[id] = ch
					pendingMu.Unlock()
					send(map[string]any{
						"id":     id,
						"method": "item/commandExecution/requestApproval",
						"params": map[string]any{
							"threadId":    p.ThreadID,
							"turnId":      lastTurnID,
							"itemId":      "cmd-1",
							"command":     "rm -rf build",
							"cwd":         "/work/a",
							"reason":      "Clean build dir",
							"startedAtMs": 1000,
						},
					})
					decRaw := <-ch
					var dec struct {
						Decision string `json:"decision"`
					}
					_ = json.Unmarshal(decRaw, &dec)
					send(map[string]any{
						"method": "item/agentMessage/delta",
						"params": map[string]any{"threadId": p.ThreadID, "turnId": lastTurnID, "itemId": "m-1", "delta": "decision=" + dec.Decision},
					})
					send(map[string]any{
						"method": "item/completed",
						"params": map[string]any{"threadId": p.ThreadID, "turnId": lastTurnID, "item": map[string]any{"type": "agentMessage", "id": "m-1", "text": "decision=" + dec.Decision}},
					})
					send(map[string]any{
						"method": "turn/completed",
						"params": map[string]any{"threadId": p.ThreadID, "turn": map[string]any{"id": lastTurnID, "status": "completed"}},
					})
					return
				}
				if strings.Contains(text, "question") {
					nextApprovalID++
					id := nextApprovalID
					ch := make(chan json.RawMessage, 1)
					pendingMu.Lock()
					pending[id] = ch
					pendingMu.Unlock()
					send(map[string]any{
						"id":     id,
						"method": "item/tool/requestUserInput",
						"params": map[string]any{
							"threadId":   p.ThreadID,
							"turnId":     lastTurnID,
							"itemId":     "q-1",
							"isBlocking": true,
							"questions": []map[string]any{
								{"id": "color", "header": "Color", "question": "Pick color", "options": []map[string]any{{"label": "Blue"}, {"label": "Green"}}},
							},
						},
					})
					ansRaw := <-ch
					send(map[string]any{
						"method": "item/agentMessage/delta",
						"params": map[string]any{"threadId": p.ThreadID, "turnId": lastTurnID, "itemId": "m-q", "delta": string(ansRaw)},
					})
					send(map[string]any{
						"method": "turn/completed",
						"params": map[string]any{"threadId": p.ThreadID, "turn": map[string]any{"id": lastTurnID, "status": "completed"}},
					})
					return
				}
				send(map[string]any{
					"method": "item/started",
					"params": map[string]any{"threadId": p.ThreadID, "turnId": lastTurnID, "item": map[string]any{"type": "commandExecution", "id": "c-1", "command": "ls", "cwd": "/work/a", "status": "inProgress"}},
				})
				send(map[string]any{
					"method": "item/completed",
					"params": map[string]any{"threadId": p.ThreadID, "turnId": lastTurnID, "item": map[string]any{"type": "commandExecution", "id": "c-1", "command": "ls", "exitCode": 0, "aggregatedOutput": "README.md", "status": "completed"}},
				})
				send(map[string]any{
					"method": "turn/plan/updated",
					"params": map[string]any{"threadId": p.ThreadID, "turnId": lastTurnID, "plan": []map[string]any{{"step": "Inspect repo", "status": "completed"}}},
				})
				send(map[string]any{
					"method": "thread/tokenUsage/updated",
					"params": map[string]any{"threadId": p.ThreadID, "turnId": lastTurnID, "tokenUsage": map[string]any{"last": map[string]any{"totalTokens": 420}, "total": map[string]any{"totalTokens": 420}, "modelContextWindow": 200000}},
				})
				send(map[string]any{
					"method": "item/fileChange/patchUpdated",
					"params": map[string]any{
						"threadId": p.ThreadID,
						"turnId":   lastTurnID,
						"itemId":   "fc-1",
						"changes":  []map[string]any{{"path": "main.go", "kind": map[string]any{"type": "update"}, "diff": "@@ -1 +1 @@\n-old\n+new"}},
					},
				})
				send(map[string]any{
					"method": "thread/name/updated",
					"params": map[string]any{"threadId": p.ThreadID, "threadName": "Auto Title"},
				})
				send(map[string]any{
					"method": "thread/compacted",
					"params": map[string]any{"threadId": p.ThreadID, "turnId": lastTurnID},
				})
				send(map[string]any{
					"method": "model/rerouted",
					"params": map[string]any{"threadId": p.ThreadID, "fromModel": "gpt-5.4-codex", "toModel": "gpt-5.3-codex", "reason": "capacity"},
				})
				send(map[string]any{
					"method": "item/started",
					"params": map[string]any{
						"threadId": p.ThreadID,
						"turnId":   lastTurnID,
						"item": map[string]any{
							"type":              "collabAgentToolCall",
							"id":                "collab-1",
							"tool":              "spawnAgent",
							"prompt":            "Audit auth middleware",
							"receiverThreadIds": []string{"sub-1"},
							"agentsStates":      map[string]any{"sub-1": map[string]any{"status": "running", "message": "Scanning files"}},
						},
					},
				})
				send(map[string]any{
					"method": "item/completed",
					"params": map[string]any{
						"threadId": p.ThreadID,
						"turnId":   lastTurnID,
						"item": map[string]any{
							"type":          "subAgentActivity",
							"id":            "act-1",
							"agentPath":     "/root/reviewer",
							"agentThreadId": "sub-1",
							"kind":          "completed",
							"model":         "gpt-5.4-codex",
						},
					},
				})
				send(map[string]any{
					"method": "item/agentMessage/delta",
					"params": map[string]any{"threadId": p.ThreadID, "turnId": lastTurnID, "itemId": "msg-1", "delta": fmt.Sprintf("mode=%s/%s", p.ApprovalPolicy, p.SandboxPolicy.Type)},
				})
				// Completed agentMessage with same itemId must NOT emit a duplicate chunk.
				send(map[string]any{
					"method": "item/completed",
					"params": map[string]any{"threadId": p.ThreadID, "turnId": lastTurnID, "item": map[string]any{"type": "agentMessage", "id": "msg-1", "text": "DUPLICATE"}},
				})
				send(map[string]any{
					"method": "turn/completed",
					"params": map[string]any{"threadId": p.ThreadID, "turn": map[string]any{"id": lastTurnID, "status": "completed"}},
				})
			}()
		case "turn/steer":
			var p struct {
				ThreadID       string `json:"threadId"`
				ExpectedTurnID string `json:"expectedTurnId"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			if p.ExpectedTurnID != lastTurnID {
				replyErr(-32000, "turn mismatch")
				continue
			}
			reply(map[string]any{"turnId": p.ExpectedTurnID})
			send(map[string]any{
				"method": "item/agentMessage/delta",
				"params": map[string]any{"threadId": p.ThreadID, "turnId": p.ExpectedTurnID, "itemId": "m-steer", "delta": "steered:" + p.ExpectedTurnID},
			})
		case "turn/interrupt":
			reply(map[string]any{})
			send(map[string]any{
				"method": "turn/completed",
				"params": map[string]any{"threadId": "t-new", "turn": map[string]any{"id": lastTurnID, "status": "interrupted"}},
			})
		default:
			replyErr(-32601, "unknown method: "+msg.Method)
		}
	}
	os.Exit(0)
}

func startHelperAdapter(t *testing.T, onEvent func(acpclient.Event)) *Adapter {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	spec := acpclient.CommandSpec{
		Path: os.Args[0],
		Args: []string{"-test.run=TestCodexBridgeHelperProcess"},
		Env:  []string{"PROTONMAN_CODEX_HELPER=1"},
	}
	adapter, err := Start(ctx, spec, onEvent)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = adapter.Close() })
	adapter.openBrowser = func(string) error { return nil }
	return adapter
}

func TestCodexBridgeLifecycleStreamingApprovalsAuthAndCancel(t *testing.T) {
	var mu sync.Mutex
	var events []acpclient.Event
	hangStartedCh := make(chan struct{}, 1)
	steerSeenCh := make(chan struct{}, 1)
	adapter := startHelperAdapter(t, func(ev acpclient.Event) {
		raw := string(ev.Params)
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
		if strings.Contains(raw, "hang-started") {
			select {
			case hangStartedCh <- struct{}{}:
			default:
			}
		}
		if strings.Contains(raw, "steered:turn-1") {
			select {
			case steerSeenCh <- struct{}{}:
			default:
			}
		}
	})
	ctx := context.Background()

	// Initialize + handshake.
	var initRes struct {
		ProtocolVersion int `json:"protocolVersion"`
		AgentInfo       struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"agentInfo"`
		AuthMethods []struct {
			ID string `json:"id"`
		} `json:"authMethods"`
	}
	if err := adapter.Call(ctx, "initialize", map[string]any{"protocolVersion": 1, "clientInfo": map[string]any{"name": "test"}}, &initRes); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	if initRes.ProtocolVersion != 1 || initRes.AgentInfo.Version != "0.180.0" || len(initRes.AuthMethods) != 2 {
		t.Fatalf("unexpected initRes: %+v", initRes)
	}

	// List pagination.
	var page1, page2 struct {
		Sessions   []map[string]any `json:"sessions"`
		NextCursor string           `json:"nextCursor"`
	}
	if err := adapter.Call(ctx, "session/list", map[string]any{}, &page1); err != nil || page1.NextCursor != "page-2" || page1.Sessions[0]["sessionId"] != "t-1" {
		t.Fatalf("page1 = %+v err=%v", page1, err)
	}
	if err := adapter.Call(ctx, "session/list", map[string]any{"cursor": page1.NextCursor}, &page2); err != nil || page2.Sessions[0]["title"] != "Named thread" {
		t.Fatalf("page2 = %+v err=%v", page2, err)
	}

	// New session + model list (hidden model filtered out).
	var newSess struct {
		SessionID string `json:"sessionId"`
		Models    struct {
			AvailableModels []struct {
				ModelID string `json:"modelId"`
			} `json:"availableModels"`
		} `json:"models"`
	}
	if err := adapter.Call(ctx, "session/new", map[string]any{"cwd": "/work/a"}, &newSess); err != nil || newSess.SessionID != "t-new" {
		t.Fatalf("session/new = %+v err=%v", newSess, err)
	}
	if len(newSess.Models.AvailableModels) != 1 || newSess.Models.AvailableModels[0].ModelID != "gpt-5.4-codex" {
		t.Fatalf("unexpected models: %+v", newSess.Models)
	}

	// Switch to plan mode -> readOnly sandbox + on-request approval policy, returns configOptions.
	var modeRes struct {
		ConfigOptions []map[string]any `json:"configOptions"`
		Modes         map[string]any   `json:"modes"`
	}
	if err := adapter.Call(ctx, "session/set_mode", map[string]any{"sessionId": "t-new", "modeId": "plan"}, &modeRes); err != nil {
		t.Fatalf("session/set_mode: %v", err)
	}
	if len(modeRes.ConfigOptions) == 0 || modeRes.Modes["currentModeId"] != "plan" {
		t.Fatalf("session/set_mode did not return confirmed options/modes: %+v", modeRes)
	}
	var optRes struct {
		ConfigOptions []map[string]any `json:"configOptions"`
	}
	if err := adapter.Call(ctx, "session/set_config_option", map[string]any{"sessionId": "t-new", "configId": "reasoning", "value": "high"}, &optRes); err != nil || len(optRes.ConfigOptions) == 0 {
		t.Fatalf("session/set_config_option = %+v err=%v", optRes, err)
	}
	var promptRes struct {
		StopReason string `json:"stopReason"`
	}
	if err := adapter.Call(ctx, "session/prompt", map[string]any{
		"sessionId": "t-new",
		"prompt":    []map[string]any{{"type": "text", "text": "hello"}},
	}, &promptRes); err != nil || promptRes.StopReason != "end_turn" {
		t.Fatalf("session/prompt = %+v err=%v", promptRes, err)
	}

	mu.Lock()
	joined := ""
	for _, ev := range events {
		joined += ev.Method + ":" + string(ev.Params) + "\n"
	}
	mu.Unlock()
	for _, want := range []string{
		"mode=on-request/readOnly",
		`"sessionUpdate":"current_mode_update"`,
		`"sessionUpdate":"plan"`,
		`"sessionUpdate":"usage_update"`,
		`"sessionUpdate":"compaction_update"`,
		`"sessionUpdate":"session_info_update"`,
		`Auto Title`,
		`Model rerouted`,
		`--- a/main.go\n+++ b/main.go\n@@ -1 +1 @@`,
		`"sessionUpdate":"subagent_update"`,
		`Audit auth middleware`,
		`Scanning files`,
		`"title":"bash ls"`,
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("events missing %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "DUPLICATE") {
		t.Fatalf("expected item/completed duplicate text suppressed:\n%s", joined)
	}

	// Approval reverse request round-trip (allow_once -> accept) and fail-closed on handler error.
	var failHandler bool
	adapter.SetRequestHandler(func(_ context.Context, req acpclient.Request) (any, error) {
		if req.Method == "session/request_permission" {
			if failHandler {
				return nil, errors.New("boom")
			}
			return map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": "allow_once"}}, nil
		}
		if req.Method == "_protonman/session/request_question" {
			return map[string]any{"status": "answered", "answer": "Blue"}, nil
		}
		return nil, acpclient.ErrMethodNotHandled
	})
	if err := adapter.Call(ctx, "session/prompt", map[string]any{
		"sessionId": "t-new",
		"prompt":    []map[string]any{{"type": "text", "text": "approval"}},
	}, &promptRes); err != nil {
		t.Fatalf("approval prompt: %v", err)
	}
	failHandler = true
	if err := adapter.Call(ctx, "session/prompt", map[string]any{
		"sessionId": "t-new",
		"prompt":    []map[string]any{{"type": "text", "text": "approval"}},
	}, &promptRes); err != nil {
		t.Fatalf("fail-closed approval prompt: %v", err)
	}
	if err := adapter.Call(ctx, "session/prompt", map[string]any{
		"sessionId": "t-new",
		"prompt":    []map[string]any{{"type": "text", "text": "question"}},
	}, &promptRes); err != nil {
		t.Fatalf("question prompt: %v", err)
	}
	mu.Lock()
	joined = ""
	for _, ev := range events {
		joined += string(ev.Params) + "\n"
	}
	mu.Unlock()
	for _, want := range []string{"decision=accept", "decision=decline", `\"Blue\"`} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in events:\n%s", want, joined)
		}
	}

	// Load/history replay (paginated turns + items) + rename + delete (-32601 fallback to thread/archive).
	if err := adapter.Call(ctx, "session/load", map[string]any{"sessionId": "t-1"}, nil); err != nil {
		t.Fatalf("session/load: %v", err)
	}
	mu.Lock()
	histJoined := ""
	for _, ev := range events {
		histJoined += string(ev.Params) + "\n"
	}
	mu.Unlock()
	for _, want := range []string{"hello back", "page1", "page2"} {
		if !strings.Contains(histJoined, want) {
			t.Fatalf("paginated history replay missing %q:\n%s", want, histJoined)
		}
	}
	if err := adapter.Call(ctx, "session/set_title", map[string]any{"sessionId": "t-1", "title": "Renamed"}, nil); err != nil {
		t.Fatalf("session/set_title: %v", err)
	}
	if err := adapter.Call(ctx, "session/delete", map[string]any{"sessionId": "t-1"}, nil); err != nil {
		t.Fatalf("session/delete fallback to archive: %v", err)
	}

	// Auth status, ChatGPT browser & device-code login completion/progress, and logout.
	var authSt struct {
		State    string `json:"state"`
		Accounts []struct {
			Email string `json:"email"`
		} `json:"accounts"`
	}
	if err := adapter.Call(ctx, "auth/status", map[string]any{}, &authSt); err != nil || authSt.State != "authenticated" || len(authSt.Accounts) != 1 || authSt.Accounts[0].Email != "dev@example.com" {
		t.Fatalf("auth/status = %+v err=%v", authSt, err)
	}
	var openedURL string
	adapter.openBrowser = func(u string) error { openedURL = u; return nil }
	if err := adapter.Call(ctx, "authenticate", map[string]any{"methodId": "chatgpt"}, nil); err != nil || openedURL != "https://auth.openai.com/start" {
		t.Fatalf("authenticate err=%v openedURL=%q", err, openedURL)
	}
	if err := adapter.Call(ctx, "authenticate", map[string]any{"methodId": "chatgptDeviceCode"}, nil); err != nil {
		t.Fatalf("device-code authenticate: %v", err)
	}
	mu.Lock()
	authJoined := ""
	for _, ev := range events {
		if ev.Method == "auth/status_update" {
			authJoined += string(ev.Params) + "\n"
		}
	}
	mu.Unlock()
	for _, want := range []string{"Complete sign-in in your browser: https://auth.openai.com/start", "Enter code ABCD-1234 at https://auth.openai.com/device"} {
		if !strings.Contains(authJoined, want) {
			t.Fatalf("auth progress missing %q:\n%s", want, authJoined)
		}
	}
	if err := adapter.Call(ctx, "logout", map[string]any{}, nil); err != nil {
		t.Fatalf("logout: %v", err)
	}

	// Cancel running turn via session/cancel -> turn/interrupt.
	doneCh := make(chan struct{})
	go func() {
		defer close(doneCh)
		var cancelRes struct {
			StopReason string `json:"stopReason"`
		}
		if err := adapter.Call(ctx, "session/prompt", map[string]any{
			"sessionId": "t-new",
			"prompt":    []map[string]any{{"type": "text", "text": "hang"}},
		}, &cancelRes); err != nil || cancelRes.StopReason != "cancelled" {
			t.Errorf("cancel prompt = %+v err=%v", cancelRes, err)
		}
	}()
	select {
	case <-hangStartedCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for hang turn to start")
	}
	var steerRes struct {
		TurnID string `json:"turnId"`
	}
	if err := adapter.Call(ctx, "session/steer", map[string]any{
		"sessionId": "t-new",
		"prompt":    []map[string]any{{"type": "text", "text": "focus on tests"}},
	}, &steerRes); err != nil || steerRes.TurnID != "turn-1" {
		t.Fatalf("session/steer = %+v err=%v", steerRes, err)
	}
	select {
	case <-steerSeenCh:
	case <-time.After(3 * time.Second):
		t.Fatal("expected steered:turn-1 delta from turn/steer")
	}
	if err := adapter.Notify(ctx, "session/cancel", map[string]any{"sessionId": "t-new"}); err != nil {
		t.Fatalf("session/cancel: %v", err)
	}
	select {
	case <-doneCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for turn/interrupt cancellation")
	}
}

func TestLiveCodexSmoke(t *testing.T) {
	if os.Getenv("PROTONMAN_LIVE_CODEX") != "1" {
		t.Skip("set PROTONMAN_LIVE_CODEX=1 to run live codex app-server smoke test")
	}
	codexPath := os.Getenv("PROTONMAN_CODEX_BIN")
	if codexPath == "" {
		codexPath = "codex"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	adapter, err := Start(ctx, acpclient.CommandSpec{
		Path: codexPath,
		Args: []string{"app-server", "--listen", "stdio://"},
	}, nil)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer adapter.Close()

	var initRes struct {
		AgentInfo struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"agentInfo"`
	}
	if err := adapter.Call(ctx, "initialize", map[string]any{
		"protocolVersion": 1,
		"clientInfo":      map[string]any{"name": "protonman-smoke", "version": "0.0.1"},
	}, &initRes); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	t.Logf("initialize ok: %+v", initRes.AgentInfo)

	var authRes struct {
		State string `json:"state"`
	}
	if err := adapter.Call(ctx, "auth/status", map[string]any{}, &authRes); err != nil {
		t.Fatalf("auth/status: %v", err)
	}
	t.Logf("auth/status ok: state=%q", authRes.State)

	var optRes struct {
		Models struct {
			AvailableModels []struct {
				ModelID string `json:"modelId"`
			} `json:"availableModels"`
		} `json:"models"`
	}
	if err := adapter.Call(ctx, "session/options", map[string]any{}, &optRes); err != nil {
		t.Fatalf("session/options: %v", err)
	}
	t.Logf("session/options ok: %d models", len(optRes.Models.AvailableModels))

	var listRes struct {
		Sessions []map[string]any `json:"sessions"`
	}
	if err := adapter.Call(ctx, "session/list", map[string]any{}, &listRes); err != nil {
		t.Fatalf("session/list: %v", err)
	}
	t.Logf("session/list ok: %d threads", len(listRes.Sessions))
}

func TestCodexBridgeLegacyApprovalsElicitationAndOutputDelta(t *testing.T) {
	var mu sync.Mutex
	var events []acpclient.Event
	a := &Adapter{
		onEvent: func(ev acpclient.Event) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		},
		threads: make(map[string]*threadState),
	}

	// Unset handler fails closed on every approval/elicitation/input method.
	for _, method := range []string{"item/fileChange/requestApproval", "execCommandApproval", "applyPatchApproval"} {
		res, err := a.onCodexRequest(context.Background(), acpclient.Request{
			ID:     json.RawMessage("1"),
			Method: method,
			Params: json.RawMessage(`{"threadId":"t1"}`),
		})
		if err != nil {
			t.Fatalf("%s unexpected err: %v", method, err)
		}
		if m, ok := res.(map[string]any); !ok || m["decision"] != "decline" {
			t.Fatalf("%s fail-closed res = %#v, want decline", method, res)
		}
	}
	if res, _ := a.onCodexRequest(context.Background(), acpclient.Request{
		ID:     json.RawMessage("2"),
		Method: "mcpServer/elicitation/request",
		Params: json.RawMessage(`{"mode":"form"}`),
	}); res.(map[string]any)["action"] != "decline" {
		t.Fatalf("elicitation fail-closed = %#v", res)
	}

	// Configured handler maps allow_always -> acceptForSession and forwards elicitation.
	a.SetRequestHandler(func(_ context.Context, req acpclient.Request) (any, error) {
		switch req.Method {
		case "session/request_permission":
			return map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": "allow_always"}}, nil
		case "elicitation/create":
			return map[string]any{"action": "accept", "content": map[string]any{"ok": true}}, nil
		default:
			return nil, acpclient.ErrMethodNotHandled
		}
	})
	if res, _ := a.onCodexRequest(context.Background(), acpclient.Request{
		ID:     json.RawMessage("3"),
		Method: "applyPatchApproval",
		Params: json.RawMessage(`{"threadId":"t1","itemId":"p1","reason":"Apply patch"}`),
	}); res.(map[string]any)["decision"] != "acceptForSession" {
		t.Fatalf("applyPatchApproval = %#v, want acceptForSession", res)
	}
	if res, _ := a.onCodexRequest(context.Background(), acpclient.Request{
		ID:     json.RawMessage("4"),
		Method: "mcpServer/elicitation/request",
		Params: json.RawMessage(`{"mode":"form"}`),
	}); res.(map[string]any)["action"] != "accept" {
		t.Fatalf("elicitation accept = %#v", res)
	}

	// commandExecution/outputDelta streams tool_call_update with rawOutput.
	a.onCodexEvent(acpclient.Event{
		Method: "item/commandExecution/outputDelta",
		Params: json.RawMessage(`{"threadId":"t1","itemId":"c1","delta":"chunk-output"}`),
	})
	mu.Lock()
	var got string
	if len(events) > 0 {
		got = string(events[0].Params)
	}
	mu.Unlock()
	if !strings.Contains(got, `"sessionUpdate":"tool_call_update"`) || !strings.Contains(got, "chunk-output") {
		t.Fatalf("outputDelta event = %s", got)
	}
}
