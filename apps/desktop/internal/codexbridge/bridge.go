// Package codexbridge adapts OpenAI's native `codex app-server --listen stdio://`
// JSON-RPC protocol into the ACP v1 contract expected by Protonman Desktop's
// shared controller. It follows the same adapter boundary pattern as T3 Code's
// CodexAdapter, reusing the user's existing local ~/.codex login with no wrapper.
package codexbridge

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	"github.com/phongsathornpt/protonman/packages/shared/codexapp"
)

const (
	maxTrackedItemsPerThread = 512
	maxHistoryReplayTurns    = 50
	maxHistoryReplayItems    = 100
	maxHistoryTurnPages      = 4
	maxHistoryItemPages      = 8
	maxOutputDeltaBytes      = 16 << 10
	defaultThreadListLimit   = 50
	interruptTimeout         = 5 * time.Second
)

type turnResult struct {
	turnID string
	status string
	errMsg string
}

type itemMeta struct {
	kind  string
	title string
}

type threadState struct {
	cwd            string
	model          string
	effort         string
	permissionMode string
	activeTurnID   string
	turnWaiter     chan turnResult
	streamedItems  map[string]bool
	itemMeta       map[string]itemMeta
	lastDiffItemID string
}

func (ts *threadState) resetTurnMaps() {
	ts.streamedItems = make(map[string]bool)
	ts.itemMeta = make(map[string]itemMeta)
	ts.lastDiffItemID = ""
}

func (ts *threadState) setStreamed(itemID string) {
	if itemID == "" {
		return
	}
	if ts.streamedItems == nil {
		ts.streamedItems = make(map[string]bool)
	}
	if len(ts.streamedItems) >= maxTrackedItemsPerThread {
		return
	}
	ts.streamedItems[itemID] = true
}

func (ts *threadState) setItemMeta(itemID, kind, title string) {
	if itemID == "" {
		return
	}
	if ts.itemMeta == nil {
		ts.itemMeta = make(map[string]itemMeta)
	}
	if len(ts.itemMeta) >= maxTrackedItemsPerThread {
		return
	}
	ts.itemMeta[itemID] = itemMeta{kind: kind, title: title}
}

type loginResult struct {
	success bool
	errMsg  string
}

// Adapter wraps a native `codex app-server --listen stdio://` child process and
// exposes an ACP v1 compatible bidirectional transport surface.
type Adapter struct {
	client *acpclient.Client

	mu            sync.Mutex
	onEvent       func(acpclient.Event)
	handler       acpclient.RequestHandler
	threads       map[string]*threadState
	cachedModels  []codexModel
	defaultModel  string
	defaultEffort string
	codexVersion  string
	loginID       string
	loginWaiter   chan loginResult
	openBrowser   func(string) error
}

// Start launches `codex app-server` using spec and returns a ready Adapter.
// onEvent receives synthesized ACP notifications such as `session/update` and
// `auth/status_update`.
func Start(ctx context.Context, spec acpclient.CommandSpec, onEvent func(acpclient.Event)) (*Adapter, error) {
	a := &Adapter{
		onEvent:     onEvent,
		threads:     make(map[string]*threadState),
		openBrowser: openExternalURL,
	}
	client, err := acpclient.StartCommand(ctx, spec, a.onCodexEvent)
	if err != nil {
		return nil, err
	}
	a.client = client
	client.SetRequestHandler(a.onCodexRequest)
	return a, nil
}

// SetRequestHandler installs the ACP reverse-request handler used for
// permission approvals, user questions, and MCP elicitations.
func (a *Adapter) SetRequestHandler(handler acpclient.RequestHandler) {
	a.mu.Lock()
	a.handler = handler
	a.mu.Unlock()
}

// Done returns a channel closed when the underlying Codex process exits.
func (a *Adapter) Done() <-chan struct{} {
	return a.client.Done()
}

// Close terminates the underlying Codex app-server process.
func (a *Adapter) Close() error {
	return a.client.Close()
}

func (a *Adapter) emit(method string, params any) {
	a.mu.Lock()
	fn := a.onEvent
	a.mu.Unlock()
	if fn == nil {
		return
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return
	}
	fn(acpclient.Event{Method: method, Params: raw})
}

func (a *Adapter) threadLocked(threadID string) *threadState {
	id := strings.TrimSpace(threadID)
	ts, ok := a.threads[id]
	if !ok {
		ts = &threadState{
			permissionMode: modeAsk,
			streamedItems:  make(map[string]bool),
			itemMeta:       make(map[string]itemMeta),
		}
		a.threads[id] = ts
	}
	return ts
}

// Notify translates ACP notifications into native Codex notifications/RPCs.
func (a *Adapter) Notify(ctx context.Context, method string, params any) error {
	switch method {
	case "session/cancel":
		var p struct {
			SessionID string `json:"sessionId"`
		}
		if err := remarshal(params, &p); err != nil {
			return err
		}
		return a.interruptThread(ctx, p.SessionID)
	case "$/cancel_request":
		return a.client.Notify(ctx, method, params)
	default:
		return nil
	}
}

// Call translates ACP v1 RPC calls into native Codex app-server v2 calls.
func (a *Adapter) Call(ctx context.Context, method string, params any, result any) error {
	var out any
	var err error
	switch method {
	case "initialize":
		out, err = a.handleInitialize(ctx, params)
	case "session/list":
		out, err = a.handleSessionList(ctx, params)
	case "session/new":
		out, err = a.handleSessionNew(ctx, params)
	case "session/resume":
		out, err = a.handleSessionResume(ctx, params, false)
	case "session/load":
		out, err = a.handleSessionResume(ctx, params, true)
	case "session/options":
		out, err = a.handleSessionOptions(ctx, params)
	case "session/set_title":
		out, err = a.handleSessionSetTitle(ctx, params)
	case "session/close":
		out, err = a.handleSessionClose(ctx, params)
	case "session/delete":
		out, err = a.handleSessionDelete(ctx, params)
	case "session/set_model":
		out, err = a.handleSessionSetModel(params)
	case "session/set_mode":
		out, err = a.handleSessionSetMode(params)
	case "session/set_config_option":
		out, err = a.handleSessionSetConfigOption(params)
	case "session/prompt":
		out, err = a.handleSessionPrompt(ctx, params)
	case "session/steer":
		out, err = a.handleSessionSteer(ctx, params)
	case "auth/status":
		out, err = a.handleAuthStatus(ctx)
	case "authenticate":
		err = a.handleAuthenticate(ctx, params)
	case "logout":
		err = a.handleLogout(ctx)
	default:
		return &acpclient.RPCError{Code: -32601, Message: "method not found: " + method}
	}
	if err != nil || result == nil || out == nil {
		return err
	}
	return remarshal(out, result)
}

func (a *Adapter) handleInitialize(ctx context.Context, params any) (any, error) {
	var in struct {
		ClientInfo struct {
			Name    string `json:"name"`
			Title   string `json:"title"`
			Version string `json:"version"`
		} `json:"clientInfo"`
	}
	_ = remarshal(params, &in)
	if in.ClientInfo.Name == "" {
		in.ClientInfo.Name = "protonman-desktop"
	}
	if in.ClientInfo.Title == "" {
		in.ClientInfo.Title = "Protonman Desktop"
	}
	initParams := map[string]any{
		"clientInfo": map[string]any{
			"name":    in.ClientInfo.Name,
			"title":   in.ClientInfo.Title,
			"version": in.ClientInfo.Version,
		},
		"capabilities": map[string]any{
			"experimentalApi":       true,
			"requiredHumanApproval": true,
		},
	}
	var resp struct {
		UserAgent      string `json:"userAgent"`
		PlatformFamily string `json:"platformFamily"`
		PlatformOs     string `json:"platformOs"`
	}
	if err := a.client.Call(ctx, "initialize", initParams, &resp); err != nil {
		return nil, err
	}
	if err := a.client.Notify(ctx, "initialized", map[string]any{}); err != nil {
		return nil, err
	}
	version := codexapp.ParseVersion(resp.UserAgent)
	a.mu.Lock()
	a.codexVersion = version
	a.mu.Unlock()
	return buildACPInitializeResponse(version), nil
}

func buildACPInitializeResponse(version string) map[string]any {
	return map[string]any{
		"protocolVersion": 1,
		"agentInfo": map[string]any{
			"name":    "codex",
			"title":   "Codex",
			"version": version,
		},
		"agentCapabilities": map[string]any{
			"loadSession": true,
			"promptCapabilities": map[string]any{
				"image":           true,
				"audio":           false,
				"embeddedContext": false,
			},
			"sessionCapabilities": map[string]any{
				"list":    map[string]any{},
				"delete":  map[string]any{},
				"close":   map[string]any{},
				"resume":  map[string]any{},
				"title":   map[string]any{},
				"options": map[string]any{},
				"steer":   map[string]any{},
			},
			"auth": map[string]any{
				"status": map[string]any{},
				"logout": map[string]any{},
			},
		},
		"authMethods": codexAuthMethods(),
	}
}

type codexThreadSummary struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Preview   string `json:"preview"`
	Cwd       string `json:"cwd"`
	UpdatedAt int64  `json:"updatedAt"`
	CreatedAt int64  `json:"createdAt"`
	Model     string `json:"model"`
}

func (a *Adapter) handleSessionList(ctx context.Context, params any) (any, error) {
	var in struct {
		Cursor string `json:"cursor"`
	}
	_ = remarshal(params, &in)
	req := map[string]any{
		"archived": false,
		"limit":    defaultThreadListLimit,
	}
	if strings.TrimSpace(in.Cursor) != "" {
		req["cursor"] = strings.TrimSpace(in.Cursor)
	}
	var resp struct {
		Data       []codexThreadSummary `json:"data"`
		NextCursor string               `json:"nextCursor"`
	}
	if err := a.client.Call(ctx, "thread/list", req, &resp); err != nil {
		return nil, err
	}
	sessions := make([]map[string]any, 0, len(resp.Data))
	for _, t := range resp.Data {
		title := strings.TrimSpace(t.Name)
		if title == "" {
			title = codexapp.CompactTitle(t.Preview)
		}
		if title == "" {
			title = "Codex conversation"
		}
		ts := t.UpdatedAt
		if ts == 0 {
			ts = t.CreatedAt
		}
		sessions = append(sessions, map[string]any{
			"sessionId": t.ID,
			"title":     title,
			"cwd":       strings.TrimSpace(t.Cwd),
			"updatedAt": formatUnixTimestamp(ts),
		})
	}
	out := map[string]any{"sessions": sessions}
	if strings.TrimSpace(resp.NextCursor) != "" {
		out["nextCursor"] = strings.TrimSpace(resp.NextCursor)
	}
	return out, nil
}

func (a *Adapter) handleSessionNew(ctx context.Context, params any) (any, error) {
	var in struct {
		Cwd           string           `json:"cwd"`
		ConfigOptions []map[string]any `json:"configOptions"`
	}
	_ = remarshal(params, &in)
	requestedModel := extractSelectedModel(in.ConfigOptions)
	approvalPolicy, sandboxMode, _ := policyForMode(modeAsk)
	req := map[string]any{
		"approvalPolicy": approvalPolicy,
		"sandbox":        sandboxMode,
	}
	if cwd := strings.TrimSpace(in.Cwd); cwd != "" {
		req["cwd"] = cwd
	}
	if requestedModel != "" {
		req["model"] = requestedModel
	}
	var resp struct {
		Thread          codexThreadSummary `json:"thread"`
		Model           string             `json:"model"`
		ReasoningEffort string             `json:"reasoningEffort"`
		Cwd             string             `json:"cwd"`
	}
	if err := a.client.Call(ctx, "thread/start", req, &resp); err != nil {
		return nil, err
	}
	threadID := strings.TrimSpace(resp.Thread.ID)
	if threadID == "" {
		return nil, errors.New("codex thread/start returned empty thread id")
	}
	models := a.loadModelsBestEffort(ctx)
	curModel := strings.TrimSpace(resp.Model)
	if curModel == "" {
		curModel = requestedModel
	}
	if curModel == "" {
		curModel = defaultModelID(models)
	}
	effort := strings.TrimSpace(resp.ReasoningEffort)
	cwd := strings.TrimSpace(resp.Cwd)
	if cwd == "" {
		cwd = strings.TrimSpace(in.Cwd)
	}
	a.mu.Lock()
	ts := a.threadLocked(threadID)
	ts.cwd = cwd
	ts.model = curModel
	ts.effort = effort
	ts.permissionMode = modeAsk
	a.mu.Unlock()
	return buildSessionSetupResponse(threadID, models, curModel, effort, modeAsk), nil
}

func (a *Adapter) handleSessionResume(ctx context.Context, params any, replayHistory bool) (any, error) {
	var in struct {
		SessionID     string           `json:"sessionId"`
		Cwd           string           `json:"cwd"`
		ConfigOptions []map[string]any `json:"configOptions"`
	}
	if err := remarshal(params, &in); err != nil {
		return nil, err
	}
	threadID := strings.TrimSpace(in.SessionID)
	if threadID == "" {
		return nil, errors.New("sessionId is required")
	}
	req := map[string]any{
		"threadId":     threadID,
		"excludeTurns": true,
	}
	if cwd := strings.TrimSpace(in.Cwd); cwd != "" {
		req["cwd"] = cwd
	}
	var resp struct {
		Thread          codexThreadSummary `json:"thread"`
		Model           string             `json:"model"`
		ReasoningEffort string             `json:"reasoningEffort"`
		Cwd             string             `json:"cwd"`
	}
	if err := a.client.Call(ctx, "thread/resume", req, &resp); err != nil {
		return nil, err
	}
	models := a.loadModelsBestEffort(ctx)
	curModel := extractSelectedModel(in.ConfigOptions)
	if curModel == "" {
		curModel = strings.TrimSpace(resp.Model)
	}
	if curModel == "" {
		curModel = defaultModelID(models)
	}
	effort := strings.TrimSpace(resp.ReasoningEffort)
	cwd := strings.TrimSpace(resp.Cwd)
	if cwd == "" {
		cwd = strings.TrimSpace(in.Cwd)
	}
	a.mu.Lock()
	ts := a.threadLocked(threadID)
	ts.cwd = cwd
	ts.model = curModel
	ts.effort = effort
	mode := ts.permissionMode
	if mode == "" {
		mode = modeAsk
		ts.permissionMode = mode
	}
	a.mu.Unlock()
	if replayHistory {
		a.replayThreadHistory(ctx, threadID)
	}
	return buildSessionSetupResponse(threadID, models, curModel, effort, mode), nil
}

func (a *Adapter) handleSessionOptions(ctx context.Context, params any) (any, error) {
	var in struct {
		SessionID string `json:"sessionId"`
	}
	_ = remarshal(params, &in)
	models, err := a.fetchModels(ctx)
	if err != nil {
		return nil, err
	}
	curModel := defaultModelID(models)
	effort := defaultEffortForModel(models, curModel)
	mode := modeAsk
	if id := strings.TrimSpace(in.SessionID); id != "" {
		a.mu.Lock()
		if ts, ok := a.threads[id]; ok {
			if ts.model != "" {
				curModel = ts.model
			}
			if ts.effort != "" {
				effort = ts.effort
			}
			if ts.permissionMode != "" {
				mode = ts.permissionMode
			}
		}
		a.mu.Unlock()
	}
	return buildSessionOptionsPayload(models, curModel, effort, mode), nil
}

func (a *Adapter) handleSessionSetTitle(ctx context.Context, params any) (any, error) {
	var in struct {
		SessionID string `json:"sessionId"`
		Title     string `json:"title"`
	}
	if err := remarshal(params, &in); err != nil {
		return nil, err
	}
	threadID := strings.TrimSpace(in.SessionID)
	title := strings.TrimSpace(in.Title)
	if threadID == "" || title == "" {
		return nil, errors.New("sessionId and title are required")
	}
	if err := a.client.Call(ctx, "thread/name/set", map[string]any{
		"threadId": threadID,
		"name":     title,
	}, nil); err != nil {
		return nil, err
	}
	return map[string]any{"title": title}, nil
}

func (a *Adapter) handleSessionClose(ctx context.Context, params any) (any, error) {
	var in struct {
		SessionID string `json:"sessionId"`
	}
	if err := remarshal(params, &in); err != nil {
		return nil, err
	}
	threadID := strings.TrimSpace(in.SessionID)
	if threadID == "" {
		return map[string]any{}, nil
	}
	_ = a.client.Call(ctx, "thread/unsubscribe", map[string]any{"threadId": threadID}, nil)
	return map[string]any{}, nil
}

func (a *Adapter) handleSessionDelete(ctx context.Context, params any) (any, error) {
	var in struct {
		SessionID string `json:"sessionId"`
	}
	if err := remarshal(params, &in); err != nil {
		return nil, err
	}
	threadID := strings.TrimSpace(in.SessionID)
	if threadID == "" {
		return map[string]any{}, nil
	}
	err := a.client.Call(ctx, "thread/delete", map[string]any{"threadId": threadID}, nil)
	if err != nil && isMethodNotFound(err) {
		err = a.client.Call(ctx, "thread/archive", map[string]any{"threadId": threadID}, nil)
	}
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	delete(a.threads, threadID)
	a.mu.Unlock()
	return map[string]any{}, nil
}

func (a *Adapter) handleSessionSetModel(params any) (any, error) {
	var in struct {
		SessionID string `json:"sessionId"`
		ModelID   string `json:"modelId"`
	}
	if err := remarshal(params, &in); err != nil {
		return nil, err
	}
	threadID := strings.TrimSpace(in.SessionID)
	modelID := strings.TrimSpace(in.ModelID)
	if threadID == "" || modelID == "" {
		return map[string]any{}, nil
	}
	a.mu.Lock()
	ts := a.threadLocked(threadID)
	ts.model = modelID
	models := append([]codexModel(nil), a.cachedModels...)
	effort, mode := ts.effort, ts.permissionMode
	a.mu.Unlock()
	a.emitConfigUpdate(threadID, models, modelID, effort, mode)
	return buildSessionOptionsPayload(models, modelID, effort, mode), nil
}

func (a *Adapter) handleSessionSetMode(params any) (any, error) {
	var in struct {
		SessionID string `json:"sessionId"`
		ModeID    string `json:"modeId"`
	}
	if err := remarshal(params, &in); err != nil {
		return nil, err
	}
	threadID := strings.TrimSpace(in.SessionID)
	mode := normalizeMode(in.ModeID)
	if threadID == "" {
		return map[string]any{}, nil
	}
	a.mu.Lock()
	ts := a.threadLocked(threadID)
	ts.permissionMode = mode
	models := append([]codexModel(nil), a.cachedModels...)
	modelID, effort := ts.model, ts.effort
	a.mu.Unlock()
	a.emitConfigUpdate(threadID, models, modelID, effort, mode)
	a.emit("session/update", map[string]any{
		"sessionId": threadID,
		"update": map[string]any{
			"sessionUpdate": "current_mode_update",
			"currentModeId": mode,
		},
	})
	return buildSessionOptionsPayload(models, modelID, effort, mode), nil
}

func (a *Adapter) handleSessionSetConfigOption(params any) (any, error) {
	var in struct {
		SessionID string `json:"sessionId"`
		ConfigID  string `json:"configId"`
		Value     any    `json:"value"`
	}
	if err := remarshal(params, &in); err != nil {
		return nil, err
	}
	threadID := strings.TrimSpace(in.SessionID)
	if threadID == "" {
		return map[string]any{}, nil
	}
	a.mu.Lock()
	ts := a.threadLocked(threadID)
	switch strings.TrimSpace(in.ConfigID) {
	case "model":
		if s, ok := in.Value.(string); ok && strings.TrimSpace(s) != "" {
			ts.model = strings.TrimSpace(s)
		}
	case "reasoning", "reasoningEffort":
		if s, ok := in.Value.(string); ok {
			ts.effort = strings.TrimSpace(s)
		}
	case "permissionMode":
		if s, ok := in.Value.(string); ok {
			ts.permissionMode = normalizeMode(s)
		}
	case "autoApprove":
		if b, ok := in.Value.(bool); ok {
			if b {
				ts.permissionMode = modeAlwaysApprove
			} else if ts.permissionMode == modeAlwaysApprove {
				ts.permissionMode = modeAsk
			}
		}
	}
	models := append([]codexModel(nil), a.cachedModels...)
	modelID, effort, mode := ts.model, ts.effort, ts.permissionMode
	a.mu.Unlock()
	a.emitConfigUpdate(threadID, models, modelID, effort, mode)
	return buildSessionOptionsPayload(models, modelID, effort, mode), nil
}

func (a *Adapter) handleSessionSteer(ctx context.Context, params any) (any, error) {
	var in struct {
		SessionID string                 `json:"sessionId"`
		Prompt    []codexapp.PromptBlock `json:"prompt"`
	}
	if err := remarshal(params, &in); err != nil {
		return nil, err
	}
	threadID := strings.TrimSpace(in.SessionID)
	if threadID == "" {
		return nil, errors.New("sessionId is required")
	}
	input := codexapp.BuildUserInput(in.Prompt)
	if len(input) == 0 {
		return nil, errors.New("steer prompt is empty")
	}
	a.mu.Lock()
	ts := a.threads[threadID]
	turnID := ""
	if ts != nil {
		turnID = ts.activeTurnID
	}
	a.mu.Unlock()
	if turnID == "" {
		return nil, errors.New("no active Codex turn to steer")
	}
	var resp struct {
		TurnID string `json:"turnId"`
	}
	if err := a.client.Call(ctx, "turn/steer", map[string]any{
		"threadId":       threadID,
		"expectedTurnId": turnID,
		"input":          input,
	}, &resp); err != nil {
		return nil, err
	}
	return map[string]any{"turnId": resp.TurnID}, nil
}

func (a *Adapter) handleSessionPrompt(ctx context.Context, params any) (any, error) {
	var in struct {
		SessionID string                 `json:"sessionId"`
		Prompt    []codexapp.PromptBlock `json:"prompt"`
	}
	if err := remarshal(params, &in); err != nil {
		return nil, err
	}
	threadID := strings.TrimSpace(in.SessionID)
	if threadID == "" {
		return nil, errors.New("sessionId is required")
	}
	input := codexapp.BuildUserInput(in.Prompt)
	if len(input) == 0 {
		return map[string]any{"stopReason": "end_turn"}, nil
	}

	waiter := make(chan turnResult, 1)
	a.mu.Lock()
	ts := a.threadLocked(threadID)
	if ts.turnWaiter != nil {
		a.mu.Unlock()
		return nil, errors.New("session is busy")
	}
	ts.turnWaiter = waiter
	ts.activeTurnID = ""
	ts.resetTurnMaps()
	modelID := ts.model
	effort := ts.effort
	mode := normalizeMode(ts.permissionMode)
	cwd := ts.cwd
	a.mu.Unlock()

	cleanup := func() {
		a.mu.Lock()
		if cur := a.threads[threadID]; cur != nil && cur.turnWaiter == waiter {
			cur.turnWaiter = nil
			cur.activeTurnID = ""
			cur.resetTurnMaps()
		}
		a.mu.Unlock()
	}

	approvalPolicy, _, sandboxPolicy := policyForMode(mode)
	req := map[string]any{
		"threadId":       threadID,
		"input":          input,
		"approvalPolicy": approvalPolicy,
		"sandboxPolicy":  sandboxPolicy,
	}
	if cwd != "" {
		req["cwd"] = cwd
	}
	if modelID != "" {
		req["model"] = modelID
	}
	if effort != "" && !strings.EqualFold(effort, "auto") && !strings.EqualFold(effort, "default") {
		req["effort"] = effort
	}
	var startResp struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	if err := a.client.Call(ctx, "turn/start", req, &startResp); err != nil {
		cleanup()
		return nil, err
	}
	if turnID := strings.TrimSpace(startResp.Turn.ID); turnID != "" {
		a.mu.Lock()
		if cur := a.threads[threadID]; cur != nil && cur.turnWaiter == waiter && cur.activeTurnID == "" {
			cur.activeTurnID = turnID
		}
		a.mu.Unlock()
	}

	select {
	case <-ctx.Done():
		_ = a.interruptThread(context.Background(), threadID)
		cleanup()
		return map[string]any{"stopReason": "cancelled"}, nil
	case <-a.client.Done():
		cleanup()
		return nil, acpclient.ErrClosed
	case res := <-waiter:
		cleanup()
		switch strings.ToLower(strings.TrimSpace(res.status)) {
		case "interrupted", "cancelled":
			return map[string]any{"stopReason": "cancelled"}, nil
		case "failed":
			msg := strings.TrimSpace(res.errMsg)
			if msg == "" {
				msg = "codex turn failed"
			}
			return nil, errors.New(msg)
		default:
			return map[string]any{"stopReason": "end_turn"}, nil
		}
	}
}

func (a *Adapter) interruptThread(ctx context.Context, threadID string) error {
	id := strings.TrimSpace(threadID)
	if id == "" {
		return nil
	}
	a.mu.Lock()
	ts := a.threads[id]
	turnID := ""
	if ts != nil {
		turnID = ts.activeTurnID
	}
	a.mu.Unlock()
	if turnID == "" {
		return nil
	}
	callCtx, cancel := context.WithTimeout(ctx, interruptTimeout)
	defer cancel()
	return a.client.Call(callCtx, "turn/interrupt", map[string]any{
		"threadId": id,
		"turnId":   turnID,
	}, nil)
}

func (a *Adapter) replayThreadHistory(ctx context.Context, threadID string) {
	seenTurnCursors := make(map[string]bool)
	turnCursor := ""
	replayedTurns := 0
	for range maxHistoryTurnPages {
		if replayedTurns >= maxHistoryReplayTurns {
			break
		}
		req := map[string]any{
			"threadId":      threadID,
			"limit":         maxHistoryReplayTurns - replayedTurns,
			"sortDirection": "asc",
			"itemsView":     "full",
		}
		if turnCursor != "" {
			req["cursor"] = turnCursor
		}
		var turnsResp struct {
			Data []struct {
				ID    string          `json:"id"`
				Items json.RawMessage `json:"items"`
			} `json:"data"`
			NextCursor string `json:"nextCursor"`
		}
		if err := a.client.Call(ctx, "thread/turns/list", req, &turnsResp); err != nil {
			return
		}
		for _, turn := range turnsResp.Data {
			replayedTurns++
			var items []json.RawMessage
			if len(turn.Items) > 0 && string(turn.Items) != "null" {
				_ = json.Unmarshal(turn.Items, &items)
			}
			if len(items) == 0 && strings.TrimSpace(turn.ID) != "" {
				items = a.listAllTurnItems(ctx, threadID, turn.ID)
			}
			for _, rawItem := range items {
				a.emitHistoryItem(threadID, rawItem)
			}
			if replayedTurns >= maxHistoryReplayTurns {
				break
			}
		}
		next := strings.TrimSpace(turnsResp.NextCursor)
		if next == "" || seenTurnCursors[next] {
			break
		}
		seenTurnCursors[next] = true
		turnCursor = next
	}
}

func (a *Adapter) listAllTurnItems(ctx context.Context, threadID, turnID string) []json.RawMessage {
	var all []json.RawMessage
	seenItemCursors := make(map[string]bool)
	itemCursor := ""
	for range maxHistoryItemPages {
		if len(all) >= maxHistoryReplayItems {
			break
		}
		req := map[string]any{
			"threadId":      threadID,
			"turnId":        turnID,
			"limit":         maxHistoryReplayItems - len(all),
			"sortDirection": "asc",
		}
		if itemCursor != "" {
			req["cursor"] = itemCursor
		}
		var itemsResp struct {
			Data       []json.RawMessage `json:"data"`
			NextCursor string            `json:"nextCursor"`
		}
		if err := a.client.Call(ctx, "thread/items/list", req, &itemsResp); err != nil {
			break
		}
		all = append(all, itemsResp.Data...)
		next := strings.TrimSpace(itemsResp.NextCursor)
		if next == "" || seenItemCursors[next] {
			break
		}
		seenItemCursors[next] = true
		itemCursor = next
	}
	return all
}

func remarshal(src any, dst any) error {
	if src == nil || dst == nil {
		return nil
	}
	if raw, ok := src.(json.RawMessage); ok {
		if len(raw) == 0 || string(raw) == "null" {
			return nil
		}
		return json.Unmarshal(raw, dst)
	}
	data, err := json.Marshal(src)
	if err != nil {
		return err
	}
	if len(data) == 0 || string(data) == "null" {
		return nil
	}
	return json.Unmarshal(data, dst)
}

func isMethodNotFound(err error) bool {
	if err == nil {
		return false
	}
	var rpcErr *acpclient.RPCError
	if errors.As(err, &rpcErr) && rpcErr.Code == -32601 {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "-32601") || strings.Contains(msg, "method not found")
}

func formatUnixTimestamp(ts int64) string {
	if ts <= 0 {
		return ""
	}
	// Codex timestamps are Unix seconds; guard against millisecond values.
	if ts > 1_000_000_000_000 {
		return time.UnixMilli(ts).UTC().Format(time.RFC3339)
	}
	return time.Unix(ts, 0).UTC().Format(time.RFC3339)
}
