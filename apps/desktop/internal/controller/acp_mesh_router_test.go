//go:build desktop_wails

package controller

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func TestInitializeACPParsesAntigravitySystemPromptAppend(t *testing.T) {
	var resp initializeACPResponse
	raw := `{
		"protocolVersion": 1,
		"agentCapabilities": {
			"_meta": {"antigravity": {"systemPrompt": {"append": true}}}
		}
	}`
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !resp.features().SupportsAntigravitySystemPromptAppend {
		t.Fatal("expected SupportsAntigravitySystemPromptAppend=true")
	}
	var empty initializeACPResponse
	if err := json.Unmarshal([]byte(`{"protocolVersion":1,"agentCapabilities":{}}`), &empty); err != nil {
		t.Fatalf("unmarshal empty: %v", err)
	}
	if empty.features().SupportsAntigravitySystemPromptAppend {
		t.Fatal("expected SupportsAntigravitySystemPromptAppend=false when omitted")
	}
}

func TestMeshSchedulerWriterFairness(t *testing.T) {
	sched := newMeshScheduler()
	ctx := context.Background()

	relR1, err := sched.acquire(ctx, false, 2)
	if err != nil {
		t.Fatalf("acquire r1: %v", err)
	}
	relR2, err := sched.acquire(ctx, false, 2)
	if err != nil {
		t.Fatalf("acquire r2: %v", err)
	}

	writerAcquired := make(chan struct{})
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		relW, wErr := sched.acquire(ctx, true, 2)
		if wErr != nil {
			t.Errorf("acquire writer: %v", wErr)
			return
		}
		close(writerAcquired)
		time.Sleep(30 * time.Millisecond)
		relW()
	}()

	// Give writer goroutine a moment to enqueue.
	time.Sleep(15 * time.Millisecond)

	var order []string
	var mu sync.Mutex
	r3Done := make(chan struct{})
	relR1()
	go func() {
		defer close(r3Done)
		relR3, rErr := sched.acquire(ctx, false, 2)
		if rErr != nil {
			t.Errorf("acquire r3: %v", rErr)
			return
		}
		mu.Lock()
		order = append(order, "r3")
		mu.Unlock()
		relR3()
	}()
	time.Sleep(10 * time.Millisecond)
	select {
	case <-writerAcquired:
		t.Fatal("writer must not acquire while r2 is active")
	default:
	}
	relR2()
	<-writerAcquired
	mu.Lock()
	order = append(order, "writer")
	mu.Unlock()
	<-writerDone
	<-r3Done
	if len(order) < 2 || order[0] != "writer" || order[1] != "r3" {
		t.Fatalf("expected writer before queued reader (fairness), got %v", order)
	}
}

func TestMeshCycleAndDepthGuards(t *testing.T) {
	c := &controller{ctx: context.Background()}
	selfRes := c.executeMeshCall(context.Background(), MeshCall{
		CallerAgentID: AntigravityAgentID,
		TargetAgentID: AntigravityAgentID,
		Profile:       "agility",
		Task:          "loop",
		Depth:         1,
		Visited:       []string{AntigravityAgentID},
	})
	if selfRes.Status != "failed" || !strings.Contains(selfRes.Error, "cycle blocked") {
		t.Fatalf("expected self cycle block, got %+v", selfRes)
	}
	cycleRes := c.executeMeshCall(context.Background(), MeshCall{
		CallerAgentID: ProtonmanAgentID,
		TargetAgentID: AntigravityAgentID,
		Profile:       "agility",
		Task:          "ping pong",
		Depth:         1,
		Visited:       []string{AntigravityAgentID, ProtonmanAgentID},
	})
	if cycleRes.Status != "failed" || !strings.Contains(cycleRes.Error, "cycle blocked") {
		t.Fatalf("expected A->B->A cycle block, got %+v", cycleRes)
	}
	depthRes := c.executeMeshCall(context.Background(), MeshCall{
		CallerAgentID: ProtonmanAgentID,
		TargetAgentID: ClaudeAgentID,
		Profile:       "agility",
		Task:          "too deep",
		Depth:         2,
		Visited:       []string{AntigravityAgentID, ProtonmanAgentID},
	})
	if depthRes.Status != "failed" || !strings.Contains(depthRes.Error, "exceeds max depth") {
		t.Fatalf("expected max depth block, got %+v", depthRes)
	}
}

func TestPureACPMeshManyToManyEndToEnd(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c := &controller{
		ctx: ctx,
		state: desktopstate.State{
			ActiveProjectID: "p1",
			ActiveSessionID: "agy-root-1",
			ActiveAgentID:   AntigravityAgentID,
			Sessions: []desktopstate.SessionState{
				{ID: "agy-root-1", AgentID: AntigravityAgentID, ProjectID: "p1", Workspace: "/work/repo", Title: "Root AGY"},
			},
		},
		profile:               ACPAgentProfile{ID: ProtonmanAgentID, DisplayName: "Protonman"},
		features:              acpAgentFeatures{SupportsSessionClose: true},
		profileSettingsLoaded: true,
		profileSettings: ProfileSettingsSnapshot{
			SubagentsEnabled: true,
			Profile:          "universal",
			Runtime:          AntigravityAgentID,
			Subagents: []SubagentProfileSnapshot{
				{Profile: "agility", Runtime: "", Mutating: false},
				{Profile: "strength", Runtime: ClaudeAgentID, Mutating: true},
			},
		},
		cliAgents: map[string]*cliAgentRuntime{
			AntigravityAgentID: {profile: ACPAgentProfile{ID: AntigravityAgentID, DisplayName: "Antigravity", Enabled: true}, installed: true, state: "connected"},
			ClaudeAgentID:      {profile: ACPAgentProfile{ID: ClaudeAgentID, DisplayName: "Claude Code", Enabled: true}, installed: true, state: "connected"},
		},
		agentClients: make(map[string]*acpclient.Client),
		clientAgents: make(map[*acpclient.Client]string),
		agentFeatures: map[string]acpAgentFeatures{
			AntigravityAgentID: {SupportsAntigravitySystemPromptAppend: true},
			ClaudeAgentID:      {SupportsSessionClose: true},
		},
		histories:            make(map[string]HistoryState),
		messageSequence:      make(map[string]uint64),
		messageStreams:       make(map[messageStreamKey]string),
		messageStreamBuffers: make(map[messageStreamKey]*messageStreamBuffer),
		timelineBytes:        make(map[string]int),
	}

	startFake := func(role string) *acpclient.Client {
		spec := acpclient.CommandSpec{
			Path: os.Args[0],
			Args: []string{"-test.run=TestHelperPureACPMeshPeer"},
			Env:  []string{"GO_WANT_MESH_PEER_ROLE=" + role},
		}
		var started atomic.Pointer[acpclient.Client]
		cl, err := acpclient.StartCommand(ctx, spec, func(ev acpclient.Event) {
			if s := started.Load(); s != nil {
				c.handleACPEventFrom(s, ev)
			}
		})
		if err != nil {
			t.Fatalf("start fake %s: %v", role, err)
		}
		started.Store(cl)
		c.attachAgentRequestHandlers(cl)
		return cl
	}

	agyClient := startFake("agy")
	defer agyClient.Close()
	pmClient := startFake("protonman")
	defer pmClient.Close()
	claudeClient := startFake("claude")
	defer claudeClient.Close()

	c.client = pmClient
	c.connection = ConnectionConnected
	c.agentClients[ProtonmanAgentID] = pmClient
	c.clientAgents[pmClient] = ProtonmanAgentID
	c.agentClients[AntigravityAgentID] = agyClient
	c.clientAgents[agyClient] = AntigravityAgentID
	c.agentClients[ClaudeAgentID] = claudeClient
	c.clientAgents[claudeClient] = ClaudeAgentID

	var notified atomic.Int32
	c.onChange = func() { notified.Add(1) }

	// Verify buildMeshSystemPromptForAgent produces pure ACP handoff guidance for agy.
	sysPrompt := c.buildMeshSystemPromptForAgent(AntigravityAgentID)
	if !strings.Contains(sysPrompt, "<proton-acp-call") || strings.Contains(sysPrompt, "mcp") && !strings.Contains(sysPrompt, "no MCP") {
		t.Fatalf("unexpected mesh system prompt: %s", sysPrompt)
	}

	session := c.state.Sessions[0]
	c.runPrompt(agyClient, session, ExpandedPrompt{
		DisplayText: "investigate auth and patch it",
		TurnPrompt:  "investigate auth and patch it",
	}, nil)

	c.mu.RLock()
	sessCount := len(c.state.Sessions)
	subagents := append([]desktopstate.SubagentState(nil), c.state.Sessions[0].Subagents...)
	var assistantText strings.Builder
	for _, it := range c.state.Sessions[0].Timeline {
		if it.Kind == desktopstate.TimelineAssistant {
			assistantText.WriteString(it.Text)
			assistantText.WriteByte('\n')
		}
	}
	c.mu.RUnlock()

	if sessCount != 1 {
		t.Fatalf("ephemeral child sessions must stay out of sidebar, got %d sessions", sessCount)
	}
	if len(subagents) != 2 {
		t.Fatalf("expected 2 subagent cards (protonman + claude), got %+v", subagents)
	}
	if subagents[0].Status != "completed" || subagents[1].Status != "completed" {
		t.Fatalf("expected both subagent cards completed, got %+v", subagents)
	}
	if !strings.Contains(assistantText.String(), "mesh-done:pm_ok+claude_ok") {
		t.Fatalf("expected final agy response integrating both pure-ACP peers, got %q", assistantText.String())
	}
	if notified.Load() == 0 {
		t.Fatal("expected state change notifications during mesh routing")
	}
}

func TestSelfMentionDelegationEmitsNotice(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c := &controller{
		ctx: ctx,
		state: desktopstate.State{
			ActiveProjectID: "p1",
			ActiveSessionID: "agy-root-1",
			ActiveAgentID:   AntigravityAgentID,
			Sessions: []desktopstate.SessionState{
				{ID: "agy-root-1", AgentID: AntigravityAgentID, ProjectID: "p1", Workspace: "/work/repo", Title: "Root AGY"},
			},
		},
		profileSettingsLoaded: true,
		profileSettings: ProfileSettingsSnapshot{
			SubagentsEnabled: true,
			Profile:          "universal",
			Runtime:          AntigravityAgentID,
			Subagents: []SubagentProfileSnapshot{
				{Profile: "agility", Runtime: AntigravityAgentID, Mutating: false},
			},
		},
		cliAgents: map[string]*cliAgentRuntime{
			AntigravityAgentID: {profile: ACPAgentProfile{ID: AntigravityAgentID, DisplayName: "Antigravity", Enabled: true}, installed: true, state: "connected"},
		},
		agentClients:         make(map[string]*acpclient.Client),
		clientAgents:         make(map[*acpclient.Client]string),
		agentFeatures:        make(map[string]acpAgentFeatures),
		histories:            make(map[string]HistoryState),
		messageSequence:      make(map[string]uint64),
		messageStreams:       make(map[messageStreamKey]string),
		messageStreamBuffers: make(map[messageStreamKey]*messageStreamBuffer),
		timelineBytes:        make(map[string]int),
	}

	var started atomic.Pointer[acpclient.Client]
	agyClient, err := acpclient.StartCommand(ctx, acpclient.CommandSpec{
		Path: os.Args[0],
		Args: []string{"-test.run=TestHelperPureACPMeshPeer"},
		Env:  []string{"GO_WANT_MESH_PEER_ROLE=protonman"},
	}, func(ev acpclient.Event) {
		if s := started.Load(); s != nil {
			c.handleACPEventFrom(s, ev)
		}
	})
	if err != nil {
		t.Fatalf("start fake agy: %v", err)
	}
	started.Store(agyClient)
	defer agyClient.Close()
	c.agentClients[AntigravityAgentID] = agyClient
	c.clientAgents[agyClient] = AntigravityAgentID

	c.runPrompt(agyClient, c.state.Sessions[0], ExpandedPrompt{
		DisplayText: "@agility trace auth",
		TurnPrompt:  "@agility trace auth",
	}, nil)

	c.mu.RLock()
	defer c.mu.RUnlock()
	found := false
	for _, it := range c.state.Sessions[0].Timeline {
		if it.Kind == desktopstate.TimelineStatus && it.Title == "Delegation skipped" && strings.Contains(it.Text, "@agility routes to antigravity") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected Delegation skipped notice in timeline, got %+v", c.state.Sessions[0].Timeline)
	}
}

func TestHelperPureACPMeshPeer(t *testing.T) {
	role := os.Getenv("GO_WANT_MESH_PEER_ROLE")
	if role == "" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	writeMsg := func(msg map[string]any) {
		b, _ := json.Marshal(msg)
		_, _ = os.Stdout.Write(append(b, '\n'))
	}
	step := 0
	for scanner.Scan() {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				SessionID  string `json:"sessionId"`
				MCPServers []any  `json:"mcpServers"`
				Prompt     []struct {
					Text string `json:"text"`
				} `json:"prompt"`
			} `json:"params"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			continue
		}
		switch req.Method {
		case "session/new":
			// Every delegated child session MUST receive zero MCP servers.
			if len(req.Params.MCPServers) != 0 {
				writeMsg(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID), "error": map[string]any{"code": -32000, "message": "mcpServers must be empty"}})
				continue
			}
			writeMsg(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID), "result": map[string]any{"sessionId": role + "-child-1"}})
		case "session/prompt":
			text := ""
			if len(req.Params.Prompt) > 0 {
				text = req.Params.Prompt[0].Text
			}
			reply := ""
			switch role {
			case "agy":
				switch step {
				case 0:
					reply = `<proton-acp-call target="protonman" profile="agility" id="c1">trace auth</proton-acp-call>`
				case 1:
					if !strings.Contains(text, "pm_ok") {
						reply = "missing_pm_result"
					} else {
						reply = `<proton-acp-call target="claude" profile="strength" id="c2">patch auth</proton-acp-call>`
					}
				default:
					if strings.Contains(text, "claude_ok") {
						reply = "mesh-done:pm_ok+claude_ok"
					} else {
						reply = "missing_claude_result"
					}
				}
				step++
			case "protonman":
				reply = "pm_ok"
			case "claude":
				reply = "claude_ok"
			}
			writeMsg(map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": map[string]any{
					"sessionId": req.Params.SessionID,
					"update": map[string]any{
						"sessionUpdate": "agent_message_chunk",
						"content":       map[string]any{"type": "text", "text": reply},
					},
				},
			})
			writeMsg(map[string]any{
				"jsonrpc": "2.0",
				"id":      json.RawMessage(req.ID),
				"result":  map[string]any{"stopReason": "end_turn"},
			})
		case "session/close":
			writeMsg(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID), "result": map[string]any{}})
		}
	}
	os.Exit(0)
}
