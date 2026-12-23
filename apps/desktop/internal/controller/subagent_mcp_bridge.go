//go:build desktop_wails

package controller

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/subagentmcp"
	"github.com/phongsathornpt/protonman/packages/shared/buildinfo"
)

const (
	subagentMCPServerName   = "protonman_subagents"
	subagentMCPPath         = "/mcp"
	maxBridgeBodyBytes      = 1 << 20
	defaultMCPProtocolVer   = "2025-03-26"
	defaultDelegatedTimeout = 5 * time.Minute
	maxDelegatedTimeout     = 15 * time.Minute
)

type bridgeSessionBinding struct {
	callerAgentID string
	sessionID     string
	inFlight      map[string]context.CancelFunc
}

type subagentMCPBridge struct {
	controller *controller
	server     *http.Server
	listener   net.Listener
	endpoint   string

	mu            sync.Mutex
	bindings      map[string]*bridgeSessionBinding
	tokenBySess   map[string]string
	callSeq       atomic.Uint64
	executableFn  func() (string, error)
}

func newSubagentMCPBridge(c *controller) (*subagentMCPBridge, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen subagent MCP bridge: %w", err)
	}
	b := &subagentMCPBridge{
		controller:   c,
		listener:     ln,
		endpoint:     "http://" + ln.Addr().String() + subagentMCPPath,
		bindings:     make(map[string]*bridgeSessionBinding),
		tokenBySess:  make(map[string]string),
		executableFn: os.Executable,
	}
	mux := http.NewServeMux()
	mux.HandleFunc(subagentMCPPath, b.handleHTTP)
	b.server = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = b.server.Serve(ln)
	}()
	return b, nil
}

func (b *subagentMCPBridge) Close() {
	if b == nil {
		return
	}
	b.mu.Lock()
	for _, binding := range b.bindings {
		for _, cancel := range binding.inFlight {
			cancel()
		}
		binding.inFlight = nil
	}
	b.bindings = make(map[string]*bridgeSessionBinding)
	b.tokenBySess = make(map[string]string)
	b.mu.Unlock()
	if b.server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = b.server.Shutdown(ctx)
		cancel()
	}
}

func (b *subagentMCPBridge) mintToken(callerAgentID, sessionID string) (string, error) {
	caller := normalizeAgentID(callerAgentID)
	sessID := strings.TrimSpace(sessionID)
	if caller == "" || !isCLIAgent(caller) {
		return "", errors.New("invalid bridge caller agent")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if sessID != "" {
		key := delegatedSessionKey(caller, sessID)
		if existing := b.tokenBySess[key]; existing != "" && b.bindings[existing] != nil {
			return existing, nil
		}
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := hex.EncodeToString(raw)
	b.bindings[token] = &bridgeSessionBinding{
		callerAgentID: caller,
		sessionID:     sessID,
		inFlight:      make(map[string]context.CancelFunc),
	}
	if sessID != "" {
		b.tokenBySess[delegatedSessionKey(caller, sessID)] = token
	}
	return token, nil
}

func (b *subagentMCPBridge) bindSession(token, sessionID string) {
	token = strings.TrimSpace(token)
	sessID := strings.TrimSpace(sessionID)
	if b == nil || token == "" || sessID == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	binding := b.bindings[token]
	if binding == nil {
		return
	}
	if binding.sessionID != "" && binding.sessionID != sessID {
		delete(b.tokenBySess, delegatedSessionKey(binding.callerAgentID, binding.sessionID))
	}
	binding.sessionID = sessID
	b.tokenBySess[delegatedSessionKey(binding.callerAgentID, sessID)] = token
}

func (b *subagentMCPBridge) revokeToken(token string) {
	token = strings.TrimSpace(token)
	if b == nil || token == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	binding := b.bindings[token]
	if binding == nil {
		return
	}
	for _, cancel := range binding.inFlight {
		cancel()
	}
	if binding.sessionID != "" {
		key := delegatedSessionKey(binding.callerAgentID, binding.sessionID)
		if b.tokenBySess[key] == token {
			delete(b.tokenBySess, key)
		}
	}
	delete(b.bindings, token)
}

func (b *subagentMCPBridge) lookupToken(provided string) (string, *bridgeSessionBinding, bool) {
	provided = strings.TrimSpace(provided)
	if provided == "" {
		return "", nil, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for token, binding := range b.bindings {
		if subtle.ConstantTimeCompare([]byte(token), []byte(provided)) == 1 {
			return token, binding, true
		}
	}
	return "", nil, false
}

func isLoopbackOrigin(origin string) bool {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

type mcpRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func (b *subagentMCPBridge) handleHTTP(w http.ResponseWriter, r *http.Request) {
	if !isLoopbackOrigin(r.Header.Get("Origin")) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	token, binding, ok := b.lookupToken(strings.TrimSpace(auth[len("bearer "):]))
	if !ok || binding == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBridgeBodyBytes))
	if err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	var req mcpRPCRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeBridgeRPCError(w, nil, -32700, "invalid JSON")
		return
	}
	reqIDKey := strings.TrimSpace(string(req.ID))
	switch req.Method {
	case "notifications/initialized":
		w.WriteHeader(http.StatusAccepted)
		return
	case "notifications/cancelled":
		var params struct {
			RequestID json.RawMessage `json:"requestId"`
		}
		if json.Unmarshal(req.Params, &params) == nil {
			cancelKey := strings.TrimSpace(string(params.RequestID))
			b.mu.Lock()
			if cur := b.bindings[token]; cur != nil && cur.inFlight[cancelKey] != nil {
				cur.inFlight[cancelKey]()
			}
			b.mu.Unlock()
		}
		w.WriteHeader(http.StatusAccepted)
		return
	case "server/discover":
		// Returning -32601 prompts clients like agy to proceed directly to initialize.
		writeBridgeRPCError(w, req.ID, -32601, "method not found")
		return
	case "ping":
		writeBridgeRPCResult(w, req.ID, map[string]any{})
		return
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		ver := strings.TrimSpace(params.ProtocolVersion)
		if ver == "" {
			ver = defaultMCPProtocolVer
		}
		writeBridgeRPCResult(w, req.ID, map[string]any{
			"protocolVersion": ver,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{
				"name":    subagentMCPServerName,
				"version": buildinfo.Version(),
			},
		})
		return
	case "tools/list":
		writeBridgeRPCResult(w, req.ID, map[string]any{"tools": subagentBridgeTools()})
		return
	case "tools/call":
		b.handleToolsCall(w, r, token, reqIDKey, req.ID, req.Params)
		return
	default:
		writeBridgeRPCError(w, req.ID, -32601, "method not found")
		return
	}
}

func subagentBridgeTools() []map[string]any {
	return []map[string]any{
		{
			"name":        "list_subagent_runtimes",
			"description": "List Protonman subagent profiles (agility, strength, intelligence), their configured target runtimes, and all ACP runtimes with live availability.",
			"inputSchema": map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
		},
		{
			"name":        "delegate_subagent",
			"description": "Delegate a bounded task to a Protonman subagent profile (agility is read-only; strength and intelligence may edit files) or explicitly route it to another enabled ACP runtime such as protonman, claude, or codex. Blocks until completion, failure, or cancellation.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"profile": map[string]any{
						"type":        "string",
						"enum":        []string{"agility", "strength", "intelligence"},
						"description": "Subagent policy profile. agility enforces read-only permissions; strength and intelligence allow edits via parent permission prompts.",
					},
					"runtime": map[string]any{
						"type":        "string",
						"description": "Optional explicit target ACP runtime ID override (for example: protonman, claude, codex). Omit to use the profile's configured runtime.",
					},
					"task": map[string]any{
						"type":        "string",
						"description": "Clear, self-contained task description for the delegated subagent.",
					},
					"context": map[string]any{
						"type":        "string",
						"description": "Optional relevant file paths, constraints, or prior findings.",
					},
					"timeoutMs": map[string]any{
						"type":        "integer",
						"description": "Optional timeout in milliseconds (defaults to 300000, max 900000).",
					},
				},
				"required":             []string{"profile", "task"},
				"additionalProperties": false,
			},
		},
	}
}

func (b *subagentMCPBridge) handleToolsCall(w http.ResponseWriter, r *http.Request, token, reqIDKey string, reqID json.RawMessage, rawParams json.RawMessage) {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(rawParams, &params); err != nil {
		writeBridgeRPCError(w, reqID, -32602, "invalid tools/call params")
		return
	}
	b.mu.Lock()
	binding := b.bindings[token]
	if binding == nil {
		b.mu.Unlock()
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	callerAgentID := binding.callerAgentID
	sessionID := binding.sessionID
	b.mu.Unlock()

	switch params.Name {
	case "list_subagent_runtimes":
		payload := b.controller.subagentBridgeRuntimesPayload(callerAgentID)
		writeBridgeToolJSON(w, reqID, payload, false)
		return
	case "delegate_subagent":
		if strings.TrimSpace(sessionID) == "" {
			writeBridgeToolJSON(w, reqID, delegatedSubagentResponse{
				Status: "failed",
				Error:  "parent session is not bound yet",
			}, true)
			return
		}
		var args struct {
			Profile   string `json:"profile"`
			Runtime   string `json:"runtime"`
			Task      string `json:"task"`
			Context   string `json:"context"`
			TimeoutMs int64  `json:"timeoutMs"`
		}
		if err := json.Unmarshal(params.Arguments, &args); err != nil {
			writeBridgeRPCError(w, reqID, -32602, "invalid delegate_subagent arguments")
			return
		}
		callCtx, cancel := context.WithCancel(r.Context())
		if reqIDKey != "" {
			b.mu.Lock()
			if cur := b.bindings[token]; cur != nil {
				cur.inFlight[reqIDKey] = cancel
			}
			b.mu.Unlock()
		}
		defer func() {
			cancel()
			if reqIDKey != "" {
				b.mu.Lock()
				if cur := b.bindings[token]; cur != nil {
					delete(cur.inFlight, reqIDKey)
				}
				b.mu.Unlock()
			}
		}()
		res := b.controller.runExternalBridgeDelegation(callCtx, callerAgentID, sessionID, args.Profile, args.Runtime, args.Task, args.Context, args.TimeoutMs)
		writeBridgeToolJSON(w, reqID, res, res.Status != "completed")
		return
	default:
		writeBridgeRPCError(w, reqID, -32602, fmt.Sprintf("unknown tool %q", params.Name))
		return
	}
}

func writeBridgeRPCResult(w http.ResponseWriter, id json.RawMessage, result any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"jsonrpc": "2.0",
		"id":      json.RawMessage(id),
		"result":  result,
	})
}

func writeBridgeRPCError(w http.ResponseWriter, id json.RawMessage, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	resp := map[string]any{
		"jsonrpc": "2.0",
		"error":   map[string]any{"code": code, "message": msg},
	}
	if len(id) > 0 {
		resp["id"] = json.RawMessage(id)
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func writeBridgeToolJSON(w http.ResponseWriter, id json.RawMessage, payload any, isErr bool) {
	raw, _ := json.Marshal(payload)
	writeBridgeRPCResult(w, id, map[string]any{
		"content": []map[string]any{{"type": "text", "text": string(raw)}},
		"isError": isErr,
	})
}

func (c *controller) ensureSubagentBridge() (*subagentMCPBridge, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.subagentBridge != nil {
		return c.subagentBridge, nil
	}
	bridge, err := newSubagentMCPBridge(c)
	if err != nil {
		return nil, err
	}
	c.subagentBridge = bridge
	return bridge, nil
}

func (c *controller) closeSubagentBridge() {
	c.mu.Lock()
	bridge := c.subagentBridge
	c.subagentBridge = nil
	c.mu.Unlock()
	if bridge != nil {
		bridge.Close()
	}
}

func (c *controller) subagentsEnabledForBridgeLocked() bool {
	if !c.profileSettingsLoaded {
		return true
	}
	return c.profileSettings.SubagentsEnabled
}

func (c *controller) mcpServersForAgentSession(targetAgentID, sessionID string) ([]map[string]any, string) {
	servers := c.mcpServersPayload()
	agentID := normalizeAgentID(targetAgentID)
	if !isCLIAgent(agentID) {
		return servers, ""
	}
	c.mu.RLock()
	enabled := c.subagentsEnabledForBridgeLocked()
	supportsHTTP := c.featuresForAgentLocked(agentID).SupportsMCPHTTP
	c.mu.RUnlock()
	if !enabled {
		return servers, ""
	}
	bridge, err := c.ensureSubagentBridge()
	if err != nil {
		return servers, ""
	}
	token, err := bridge.mintToken(agentID, sessionID)
	if err != nil {
		return servers, ""
	}
	var entry map[string]any
	if supportsHTTP {
		entry = map[string]any{
			"type": "http",
			"name": subagentMCPServerName,
			"url":  bridge.endpoint,
			"headers": []map[string]string{
				{"name": "Authorization", "value": "Bearer " + token},
			},
		}
	} else {
		exePath, err := bridge.executableFn()
		if err != nil || strings.TrimSpace(exePath) == "" {
			bridge.revokeToken(token)
			return servers, ""
		}
		entry = map[string]any{
			"type":    "stdio",
			"name":    subagentMCPServerName,
			"command": exePath,
			"args":    []string{"--subagent-mcp"},
			"env": []map[string]string{
				{"name": subagentmcp.EnvBridgeURL, "value": bridge.endpoint},
				{"name": subagentmcp.EnvBridgeToken, "value": token},
			},
		}
	}
	out := make([]map[string]any, 0, len(servers)+1)
	out = append(out, servers...)
	out = append(out, entry)
	return out, token
}

func (c *controller) bindBridgeSession(token, sessionID string) {
	if token == "" || sessionID == "" {
		return
	}
	c.mu.RLock()
	bridge := c.subagentBridge
	c.mu.RUnlock()
	if bridge != nil {
		bridge.bindSession(token, sessionID)
	}
}

func (c *controller) revokeBridgeToken(token string) {
	if token == "" {
		return
	}
	c.mu.RLock()
	bridge := c.subagentBridge
	c.mu.RUnlock()
	if bridge != nil {
		bridge.revokeToken(token)
	}
}

func (c *controller) subagentBridgeRuntimesPayload(callerAgentID string) map[string]any {
	caller := normalizeAgentID(callerAgentID)
	c.mu.RLock()
	defer c.mu.RUnlock()
	settings := EnsureProfileDefaults(c.profileSettings)
	profiles := make([]map[string]any, 0, len(settings.Subagents))
	for _, sp := range settings.Subagents {
		rt := normalizeAgentID(sp.Runtime)
		if rt == "" {
			rt = ProtonmanAgentID
		}
		profiles = append(profiles, map[string]any{
			"profile":          sp.Profile,
			"runtime":          rt,
			"mutating":         sp.Mutating,
			"defaultReasoning": sp.DefaultReasoning,
			"description":      sp.Description,
		})
	}
	runtimes := make([]map[string]any, 0, 1+len(c.cliAgents))
	runtimes = append(runtimes, map[string]any{
		"id":          ProtonmanAgentID,
		"displayName": "Protonman",
		"enabled":     true,
		"installed":   true,
		"state":       string(c.connection),
		"self":        caller == ProtonmanAgentID,
	})
	for _, id := range slices.Sorted(maps.Keys(c.cliAgents)) {
		if id == ProtonmanAgentID {
			continue
		}
		rt := c.cliAgents[id]
		if rt == nil {
			continue
		}
		runtimes = append(runtimes, map[string]any{
			"id":          rt.profile.ID,
			"displayName": rt.profile.DisplayName,
			"enabled":     rt.profile.Enabled,
			"installed":   rt.installed,
			"state":       rt.state,
			"self":        caller == id,
		})
	}
	return map[string]any{
		"subagentsEnabled": c.subagentsEnabledForBridgeLocked(),
		"callerRuntime":    caller,
		"profiles":         profiles,
		"runtimes":         runtimes,
	}
}

func (c *controller) runExternalBridgeDelegation(
	ctx context.Context,
	callerAgentID string,
	parentSessionID string,
	profile string,
	runtimeOverride string,
	task string,
	taskContext string,
	timeoutMs int64,
) delegatedSubagentResponse {
	caller := normalizeAgentID(callerAgentID)
	profile = strings.ToLower(strings.TrimSpace(profile))
	runtimeID := normalizeAgentID(runtimeOverride)
	task = strings.TrimSpace(task)
	if task == "" {
		return delegatedSubagentResponse{Status: "failed", Error: "task is required"}
	}
	mutating := true
	switch profile {
	case "agility":
		mutating = false
	case "strength", "intelligence":
		mutating = true
	default:
		return delegatedSubagentResponse{Status: "failed", Error: fmt.Sprintf("unsupported profile %q (expected agility, strength, or intelligence)", profile)}
	}

	c.mu.RLock()
	enabled := c.subagentsEnabledForBridgeLocked()
	settings := EnsureProfileDefaults(c.profileSettings)
	c.mu.RUnlock()
	if !enabled {
		return delegatedSubagentResponse{Status: "failed", Error: "subagent delegation is disabled in Settings → Agents → Profiles"}
	}
	if runtimeID == "" {
		for _, sp := range settings.Subagents {
			if strings.EqualFold(sp.Profile, profile) {
				runtimeID = normalizeAgentID(sp.Runtime)
				break
			}
		}
		if runtimeID == "" {
			runtimeID = ProtonmanAgentID
		}
	}
	if runtimeID == caller {
		return delegatedSubagentResponse{Status: "failed", Error: fmt.Sprintf("self-delegation (%s -> %s) is blocked by depth-1 cycle guard", caller, runtimeID)}
	}
	if timeoutMs <= 0 {
		timeoutMs = defaultDelegatedTimeout.Milliseconds()
	} else if timeoutMs > maxDelegatedTimeout.Milliseconds() {
		timeoutMs = maxDelegatedTimeout.Milliseconds()
	}
	agentID := fmt.Sprintf("bridge-%s-%d", profile, c.nextBridgeCallSeq())
	return c.executeDelegatedRun(ctx, caller, nil, delegatedSubagentRequest{
		SessionID: parentSessionID,
		AgentID:   agentID,
		Profile:   profile,
		Runtime:   runtimeID,
		Task:      task,
		Context:   strings.TrimSpace(taskContext),
		Mutating:  mutating,
		TimeoutMs: timeoutMs,
	})
}

func (c *controller) revokeBridgeAgent(callerAgentID string) {
	caller := normalizeAgentID(callerAgentID)
	if caller == "" {
		return
	}
	c.mu.RLock()
	bridge := c.subagentBridge
	c.mu.RUnlock()
	if bridge == nil {
		return
	}
	bridge.mu.Lock()
	var tokens []string
	for tok, binding := range bridge.bindings {
		if binding != nil && binding.callerAgentID == caller {
			tokens = append(tokens, tok)
		}
	}
	bridge.mu.Unlock()
	for _, tok := range tokens {
		bridge.revokeToken(tok)
	}
}

func (c *controller) nextBridgeCallSeq() uint64 {
	c.mu.RLock()
	bridge := c.subagentBridge
	c.mu.RUnlock()
	if bridge == nil {
		return 1
	}
	return bridge.callSeq.Add(1)
}
