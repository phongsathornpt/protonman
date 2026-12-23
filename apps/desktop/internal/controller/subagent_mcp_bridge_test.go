//go:build desktop_wails

package controller

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func TestSubagentMCPBridgeAuthInjectionAndGuards(t *testing.T) {
	c := &controller{
		ctx: context.Background(),
		state: desktopstate.State{
			ActiveProjectID: "p1",
			ActiveSessionID: "agy-parent-1",
			ActiveAgentID:   AntigravityAgentID,
			Sessions: []desktopstate.SessionState{
				{ID: "agy-parent-1", AgentID: AntigravityAgentID, ProjectID: "p1", Workspace: "/work/repo"},
			},
		},
		connection: ConnectionReconnecting,
		profileSettings: ProfileSettingsSnapshot{
			SubagentsEnabled: true,
			Profile:          "universal",
			Runtime:          AntigravityAgentID,
			Subagents: []SubagentProfileSnapshot{
				{Profile: "agility", Runtime: "", Mutating: false, DefaultReasoning: "medium"},
				{Profile: "strength", Runtime: AntigravityAgentID, Mutating: true, DefaultReasoning: "medium"},
				{Profile: "intelligence", Runtime: ClaudeAgentID, Mutating: true, DefaultReasoning: "high"},
			},
		},
		profileSettingsLoaded: true,
		cliAgents: map[string]*cliAgentRuntime{
			AntigravityAgentID: {
				profile:   ACPAgentProfile{ID: AntigravityAgentID, DisplayName: "Antigravity", Command: "agy", Enabled: true},
				installed: true,
				state:     "connected",
			},
			ClaudeAgentID: {
				profile:   ACPAgentProfile{ID: ClaudeAgentID, DisplayName: "Claude Code", Command: "claude-agent-acp", Enabled: false},
				installed: true,
				state:     "idle",
			},
		},
		agentClients:  make(map[string]*acpclient.Client),
		clientAgents:  make(map[*acpclient.Client]string),
		agentFeatures: map[string]acpAgentFeatures{
			AntigravityAgentID: {SupportsMCPHTTP: true},
			ClaudeAgentID:      {SupportsMCPHTTP: false},
		},
	}
	defer c.closeSubagentBridge()

	// Protonman root sessions do not receive the external MCP bridge.
	if servers, tok := c.mcpServersForAgentSession(ProtonmanAgentID, "p-s1"); len(servers) != 0 || tok != "" {
		t.Fatalf("protonman must not receive external MCP bridge: servers=%#v tok=%q", servers, tok)
	}

	// HTTP-capable runtime (agy) receives Streamable HTTP entry with Bearer token.
	httpServers, agyTok := c.mcpServersForAgentSession(AntigravityAgentID, "")
	if len(httpServers) != 1 || agyTok == "" {
		t.Fatalf("expected HTTP bridge entry for agy, got servers=%#v tok=%q", httpServers, agyTok)
	}
	if httpServers[0]["type"] != "http" || httpServers[0]["name"] != subagentMCPServerName {
		t.Fatalf("unexpected agy MCP server entry: %#v", httpServers[0])
	}
	c.bindBridgeSession(agyTok, "agy-parent-1")

	// Stdio-only runtime (claude) receives --subagent-mcp stdio entry.
	stdioServers, claudeTok := c.mcpServersForAgentSession(ClaudeAgentID, "claude-s1")
	if len(stdioServers) != 1 || claudeTok == "" {
		t.Fatalf("expected stdio bridge entry for claude, got servers=%#v tok=%q", stdioServers, claudeTok)
	}
	if stdioServers[0]["type"] != "stdio" {
		t.Fatalf("expected stdio transport for claude, got %#v", stdioServers[0])
	}
	args, _ := stdioServers[0]["args"].([]string)
	if len(args) != 1 || args[0] != "--subagent-mcp" {
		t.Fatalf("expected [--subagent-mcp] args, got %#v", stdioServers[0]["args"])
	}

	// Disabled delegation omits bridge injection completely.
	c.profileSettings.SubagentsEnabled = false
	if servers, tok := c.mcpServersForAgentSession(AntigravityAgentID, "agy-parent-1"); len(servers) != 0 || tok != "" {
		t.Fatalf("bridge must not be injected when subagents disabled: %#v tok=%q", servers, tok)
	}
	c.profileSettings.SubagentsEnabled = true

	bridgeURL := httpServers[0]["url"].(string)

	// Reject missing token (401) and non-loopback Origin (403).
	req, _ := http.NewRequest(http.MethodPost, bridgeURL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("unauth request failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without bearer token, got %d", resp.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodPost, bridgeURL, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Authorization", "Bearer "+agyTok)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("origin request failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback Origin, got %d", resp.StatusCode)
	}

	callBridge := func(payload map[string]any) (int, map[string]any) {
		raw, _ := json.Marshal(payload)
		r, _ := http.NewRequest(http.MethodPost, bridgeURL, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+agyTok)
		res, doErr := http.DefaultClient.Do(r)
		if doErr != nil {
			t.Fatalf("bridge call %v failed: %v", payload["method"], doErr)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}

	// server/discover -> -32601; initialize echoes version; tools/list returns both tools.
	_, disc := callBridge(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "server/discover", "params": map[string]any{}})
	if errObj, _ := disc["error"].(map[string]any); errObj["code"] != float64(-32601) {
		t.Fatalf("expected -32601 for server/discover, got %#v", disc)
	}
	_, initRes := callBridge(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "initialize", "params": map[string]any{"protocolVersion": "2025-11-25"}})
	if resObj, _ := initRes["result"].(map[string]any); resObj["protocolVersion"] != "2025-11-25" {
		t.Fatalf("unexpected initialize result: %#v", initRes)
	}
	status, _ := callBridge(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized", "params": map[string]any{}})
	if status != http.StatusAccepted {
		t.Fatalf("expected 202 for notifications/initialized, got %d", status)
	}
	_, listRes := callBridge(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/list"})
	tools := listRes["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 2 {
		t.Fatalf("expected 2 bridge tools, got %d", len(tools))
	}

	// list_subagent_runtimes returns caller=antigravity and profiles.
	_, rtCall := callBridge(map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "tools/call",
		"params":  map[string]any{"name": "list_subagent_runtimes", "arguments": map[string]any{}},
	})
	rtText := rtCall["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(rtText, `"callerRuntime":"antigravity"`) || !strings.Contains(rtText, `"profile":"agility"`) {
		t.Fatalf("unexpected runtimes payload: %s", rtText)
	}

	// Self-delegation (antigravity -> antigravity) is blocked.
	_, selfCall := callBridge(map[string]any{
		"jsonrpc": "2.0",
		"id":      5,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "delegate_subagent",
			"arguments": map[string]any{"profile": "strength", "task": "edit code"},
		},
	})
	selfRes := selfCall["result"].(map[string]any)
	selfText := selfRes["content"].([]any)[0].(map[string]any)["text"].(string)
	if selfRes["isError"] != true || !strings.Contains(selfText, "self-delegation") {
		t.Fatalf("expected self-delegation error, got %#v", selfCall)
	}

	// Revoking caller agent invalidates token immediately.
	c.revokeBridgeAgent(AntigravityAgentID)
	revReq, _ := http.NewRequest(http.MethodPost, bridgeURL, strings.NewReader(`{"jsonrpc":"2.0","id":6,"method":"ping"}`))
	revReq.Header.Set("Authorization", "Bearer "+agyTok)
	revResp, err := http.DefaultClient.Do(revReq)
	if err != nil {
		t.Fatalf("revoked request error: %v", err)
	}
	_ = revResp.Body.Close()
	if revResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after revokeBridgeAgent, got %d", revResp.StatusCode)
	}
}

func TestExternalBridgeDelegatesToProtonmanEndToEnd(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c := &controller{
		ctx: ctx,
		state: desktopstate.State{
			ActiveProjectID: "p1",
			ActiveSessionID: "agy-parent-e2e",
			ActiveAgentID:   AntigravityAgentID,
			Sessions: []desktopstate.SessionState{
				{ID: "agy-parent-e2e", AgentID: AntigravityAgentID, ProjectID: "p1", Workspace: "/work/repo"},
			},
		},
		profile: ACPAgentProfile{ID: ProtonmanAgentID, DisplayName: "Protonman"},
		features: acpAgentFeatures{
			SupportsSessionClose: true,
		},
		profileSettings: ProfileSettingsSnapshot{
			SubagentsEnabled: true,
			Profile:          "universal",
			Runtime:          AntigravityAgentID,
			Subagents: []SubagentProfileSnapshot{
				{Profile: "agility", Runtime: "", Mutating: false, DefaultReasoning: "medium"},
			},
		},
		profileSettingsLoaded: true,
		cliAgents: map[string]*cliAgentRuntime{
			AntigravityAgentID: {
				profile:   ACPAgentProfile{ID: AntigravityAgentID, DisplayName: "Antigravity", Command: "agy", Enabled: true},
				installed: true,
				state:     "connected",
			},
		},
		agentClients:  make(map[string]*acpclient.Client),
		clientAgents:  make(map[*acpclient.Client]string),
		agentFeatures: map[string]acpAgentFeatures{AntigravityAgentID: {SupportsMCPHTTP: true}},
	}
	defer c.closeSubagentBridge()

	spec := acpclient.CommandSpec{
		Path: os.Args[0],
		Args: []string{"-test.run=TestHelperBridgeProtonmanACP"},
		Env:  []string{"GO_WANT_BRIDGE_PROTONMAN_HELPER=1"},
	}
	var started *acpclient.Client
	client, err := acpclient.StartCommand(ctx, spec, func(ev acpclient.Event) {
		if started != nil {
			c.handleACPEventFrom(started, ev)
		}
	})
	if err != nil {
		t.Fatalf("start fake protonman ACP: %v", err)
	}
	defer client.Close()
	started = client
	c.attachAgentRequestHandlers(client)
	c.client = client
	c.connection = ConnectionConnected
	c.agentClients[ProtonmanAgentID] = client
	c.clientAgents[client] = ProtonmanAgentID

	servers, tok := c.mcpServersForAgentSession(AntigravityAgentID, "agy-parent-e2e")
	if len(servers) != 1 || tok == "" {
		t.Fatalf("expected bridge server for agy: %#v tok=%q", servers, tok)
	}
	bridgeURL := servers[0]["url"].(string)

	callCtx, callCancel := context.WithTimeout(ctx, 10*time.Second)
	defer callCancel()
	raw, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      10,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "delegate_subagent",
			"arguments": map[string]any{
				"profile": "agility",
				"task":    "trace auth flow",
			},
		},
	})
	req, _ := http.NewRequestWithContext(callCtx, http.MethodPost, bridgeURL, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("delegate_subagent HTTP call failed: %v", err)
	}
	defer res.Body.Close()
	var rpcResp map[string]any
	if err := json.NewDecoder(res.Body).Decode(&rpcResp); err != nil {
		t.Fatalf("decode bridge response: %v", err)
	}
	result := rpcResp["result"].(map[string]any)
	if result["isError"] == true {
		t.Fatalf("expected completed delegation, got %#v", rpcResp)
	}
	text := result["content"].([]any)[0].(map[string]any)["text"].(string)
	var delRes delegatedSubagentResponse
	if err := json.Unmarshal([]byte(text), &delRes); err != nil {
		t.Fatalf("decode delegatedSubagentResponse: %v (%s)", err, text)
	}
	if delRes.Status != "completed" || !strings.Contains(delRes.FinalText, "perm_rejected=true") || !strings.Contains(delRes.FinalText, "mcp_len=0") {
		t.Fatalf("unexpected delegated result: %+v", delRes)
	}

	// Child session stayed isolated from sidebar and parent session recorded a completed subagent card.
	c.mu.RLock()
	sessCount := len(c.state.Sessions)
	subagents := append([]desktopstate.SubagentState(nil), c.state.Sessions[0].Subagents...)
	c.mu.RUnlock()
	if sessCount != 1 {
		t.Fatalf("expected ephemeral child session isolated from sidebar, got %d sessions", sessCount)
	}
	if len(subagents) != 1 || subagents[0].Profile != "agility" || subagents[0].Status != "completed" {
		t.Fatalf("expected completed agility subagent card on parent session, got %+v", subagents)
	}
}

func TestHelperBridgeProtonmanACP(t *testing.T) {
	if os.Getenv("GO_WANT_BRIDGE_PROTONMAN_HELPER") != "1" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	writeMsg := func(msg map[string]any) {
		b, _ := json.Marshal(msg)
		_, _ = os.Stdout.Write(append(b, '\n'))
	}
	mcpLen := -1
	permRejected := false
	for scanner.Scan() {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			continue
		}
		switch req.Method {
		case "session/new":
			var p struct {
				MCPServers []any `json:"mcpServers"`
			}
			_ = json.Unmarshal(req.Params, &p)
			mcpLen = len(p.MCPServers)
			writeMsg(map[string]any{
				"jsonrpc": "2.0",
				"id":      json.RawMessage(req.ID),
				"result":  map[string]any{"sessionId": "pm-child-1"},
			})
		case "session/prompt":
			// Request a mutating permission on the read-only agility child and verify auto-reject.
			writeMsg(map[string]any{
				"jsonrpc": "2.0",
				"id":      900,
				"method":  "session/request_permission",
				"params": map[string]any{
					"sessionId": "pm-child-1",
					"toolCall":  map[string]any{"title": "edit file", "name": "edit"},
					"options": []map[string]any{
						{"optionId": "allow", "name": "Allow", "kind": "allow_once"},
						{"optionId": "reject", "name": "Reject", "kind": "reject_once"},
					},
				},
			})
			if scanner.Scan() {
				var permReply struct {
					Result struct {
						Outcome struct {
							OptionID string `json:"optionId"`
						} `json:"outcome"`
					} `json:"result"`
				}
				_ = json.Unmarshal(scanner.Bytes(), &permReply)
				permRejected = permReply.Result.Outcome.OptionID == "reject"
			}
			summary := "perm_rejected=false"
			if permRejected {
				summary = "perm_rejected=true"
			}
			writeMsg(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": map[string]any{
					"sessionId": "pm-child-1",
					"update": map[string]any{
						"sessionUpdate": "agent_message_chunk",
						"content":       map[string]any{"type": "text", "text": summary + " mcp_len=" + string(rune('0'+mcpLen))},
					},
				},
			})
			writeMsg(map[string]any{
				"jsonrpc": "2.0",
				"id":      json.RawMessage(req.ID),
				"result":  map[string]any{"stopReason": "end_turn", "model": "subq-savant-1.4-free"},
			})
		case "session/close":
			writeMsg(map[string]any{
				"jsonrpc": "2.0",
				"id":      json.RawMessage(req.ID),
				"result":  map[string]any{},
			})
		}
	}
	os.Exit(0)
}
