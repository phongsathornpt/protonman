package codexbridge

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	"github.com/phongsathornpt/protonman/packages/shared/codexapp"
)

func (a *Adapter) onCodexEvent(ev acpclient.Event) {
	switch ev.Method {
	case "turn/started":
		a.handleTurnStarted(ev.Params)
	case "turn/completed":
		a.handleTurnCompleted(ev.Params)
	case "item/started":
		a.handleItemLifecycle(ev.Params, false)
	case "item/completed":
		a.handleItemLifecycle(ev.Params, true)
	case "item/agentMessage/delta":
		a.handleTextDelta(ev.Params, "agent_message_chunk")
	case "item/reasoning/summaryTextDelta", "item/reasoning/textDelta":
		a.handleTextDelta(ev.Params, "agent_thought_chunk")
	case "item/commandExecution/outputDelta":
		a.handleOutputDelta(ev.Params, "execute")
	case "item/fileChange/outputDelta":
		a.handleOutputDelta(ev.Params, "edit")
	case "item/fileChange/patchUpdated":
		a.handleFileChangePatchUpdated(ev.Params)
	case "turn/diff/updated":
		a.handleTurnDiffUpdated(ev.Params)
	case "turn/plan/updated":
		a.handleTurnPlanUpdated(ev.Params)
	case "thread/name/updated":
		a.handleThreadNameUpdated(ev.Params)
	case "thread/tokenUsage/updated":
		a.handleTokenUsageUpdated(ev.Params)
	case "thread/compacted":
		a.handleThreadCompacted(ev.Params)
	case "model/rerouted":
		a.handleModelRerouted(ev.Params)
	case "account/login/completed":
		a.handleLoginCompleted(ev.Params)
	case "account/updated":
		a.emit("auth/status_update", map[string]any{"state": "unknown"})
	case "error":
		a.handleServerError(ev.Params)
	}
}

func (a *Adapter) handleTurnStarted(raw json.RawMessage) {
	var p struct {
		ThreadID string `json:"threadId"`
		Turn     struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	if json.Unmarshal(raw, &p) != nil || strings.TrimSpace(p.ThreadID) == "" {
		return
	}
	a.mu.Lock()
	ts := a.threadLocked(p.ThreadID)
	if id := strings.TrimSpace(p.Turn.ID); id != "" {
		ts.activeTurnID = id
	}
	a.mu.Unlock()
}

func (a *Adapter) handleTurnCompleted(raw json.RawMessage) {
	var p struct {
		ThreadID string `json:"threadId"`
		Turn     struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		} `json:"turn"`
	}
	if json.Unmarshal(raw, &p) != nil || strings.TrimSpace(p.ThreadID) == "" {
		return
	}
	errMsg := ""
	if p.Turn.Error != nil {
		errMsg = strings.TrimSpace(p.Turn.Error.Message)
	}
	res := turnResult{
		turnID: strings.TrimSpace(p.Turn.ID),
		status: strings.TrimSpace(p.Turn.Status),
		errMsg: errMsg,
	}
	a.mu.Lock()
	var waiter chan turnResult
	if ts := a.threads[strings.TrimSpace(p.ThreadID)]; ts != nil {
		waiter = ts.turnWaiter
		ts.activeTurnID = ""
	}
	a.mu.Unlock()
	if waiter != nil {
		select {
		case waiter <- res:
		default:
		}
	}
}

func (a *Adapter) handleTextDelta(raw json.RawMessage, updateKind string) {
	var p struct {
		ThreadID string `json:"threadId"`
		TurnID   string `json:"turnId"`
		ItemID   string `json:"itemId"`
		Delta    string `json:"delta"`
	}
	if json.Unmarshal(raw, &p) != nil || p.ThreadID == "" || p.Delta == "" {
		return
	}
	a.mu.Lock()
	ts := a.threadLocked(p.ThreadID)
	if id := strings.TrimSpace(p.TurnID); id != "" && ts.turnWaiter != nil && ts.activeTurnID == "" {
		ts.activeTurnID = id
	}
	ts.setStreamed(p.ItemID)
	a.mu.Unlock()
	a.emit("session/update", map[string]any{
		"sessionId": p.ThreadID,
		"update": map[string]any{
			"sessionUpdate": updateKind,
			"messageId":     p.ItemID,
			"content": map[string]any{
				"type": "text",
				"text": p.Delta,
			},
		},
	})
}

func (a *Adapter) handleOutputDelta(raw json.RawMessage, kind string) {
	var p struct {
		ThreadID string `json:"threadId"`
		ItemID   string `json:"itemId"`
		Delta    string `json:"delta"`
	}
	if json.Unmarshal(raw, &p) != nil || p.ThreadID == "" || p.ItemID == "" || p.Delta == "" {
		return
	}
	delta := codexapp.TruncateUTF8(p.Delta, maxOutputDeltaBytes)
	a.emit("session/update", map[string]any{
		"sessionId": p.ThreadID,
		"update": map[string]any{
			"sessionUpdate": "tool_call_update",
			"toolCallId":    p.ItemID,
			"kind":          kind,
			"status":        "in_progress",
			"content": []map[string]any{{
				"type":    "content",
				"content": map[string]any{"type": "text", "text": delta},
			}},
		},
	})
}

type codexFileChange = codexapp.FileChange

type codexCollabAgentState struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

type codexItem struct {
	ID                string                           `json:"id"`
	Type              string                           `json:"type"`
	Text              string                           `json:"text"`
	Command           string                           `json:"command"`
	Cwd               string                           `json:"cwd"`
	Status            string                           `json:"status"`
	ExitCode          *int                             `json:"exitCode"`
	AggregatedOutput  string                           `json:"aggregatedOutput"`
	Server            string                           `json:"server"`
	Tool              string                           `json:"tool"`
	Query             string                           `json:"query"`
	Path              string                           `json:"path"`
	Prompt            string                           `json:"prompt"`
	Kind              string                           `json:"kind"`
	AgentPath         string                           `json:"agentPath"`
	AgentThreadID     string                           `json:"agentThreadId"`
	Model             string                           `json:"model"`
	ReceiverThreadIDs []string                         `json:"receiverThreadIds"`
	AgentsStates      map[string]codexCollabAgentState `json:"agentsStates"`
	Summary           []any                            `json:"summary"`
	Content           []any                            `json:"content"`
	Arguments         any                              `json:"arguments"`
	Result            any                              `json:"result"`
	Error             any                              `json:"error"`
	Changes           []codexFileChange                `json:"changes"`
}

func (a *Adapter) handleItemLifecycle(raw json.RawMessage, completed bool) {
	var p struct {
		ThreadID string    `json:"threadId"`
		Item     codexItem `json:"item"`
	}
	if json.Unmarshal(raw, &p) != nil || strings.TrimSpace(p.ThreadID) == "" {
		return
	}
	a.translateItem(p.ThreadID, p.Item, completed, false)
}

func (a *Adapter) emitHistoryItem(threadID string, raw json.RawMessage) {
	var item codexItem
	if json.Unmarshal(raw, &item) != nil || strings.TrimSpace(item.Type) == "" {
		return
	}
	if item.Type == "userMessage" {
		if text := extractUserMessageText(item.Content); text != "" {
			a.emit("session/update", map[string]any{
				"sessionId": threadID,
				"update": map[string]any{
					"sessionUpdate": "user_message_chunk",
					"messageId":     item.ID,
					"content":       map[string]any{"type": "text", "text": text},
				},
			})
		}
		return
	}
	a.translateItem(threadID, item, true, true)
}

func (a *Adapter) translateItem(threadID string, item codexItem, completed bool, isHistory bool) {
	switch item.Type {
	case "agentMessage":
		if !completed || item.Text == "" {
			return
		}
		a.mu.Lock()
		alreadyStreamed := a.threads[threadID] != nil && a.threads[threadID].streamedItems[item.ID]
		a.mu.Unlock()
		if alreadyStreamed && !isHistory {
			return
		}
		a.emit("session/update", map[string]any{
			"sessionId": threadID,
			"update": map[string]any{
				"sessionUpdate": "agent_message_chunk",
				"messageId":     item.ID,
				"content":       map[string]any{"type": "text", "text": item.Text},
			},
		})
	case "reasoning":
		if !completed {
			return
		}
		a.mu.Lock()
		alreadyStreamed := a.threads[threadID] != nil && a.threads[threadID].streamedItems[item.ID]
		a.mu.Unlock()
		if alreadyStreamed && !isHistory {
			return
		}
		text := codexapp.ExtractTextArray(item.Summary)
		if text == "" {
			text = codexapp.ExtractTextArray(item.Content)
		}
		if text == "" {
			return
		}
		a.emit("session/update", map[string]any{
			"sessionId": threadID,
			"update": map[string]any{
				"sessionUpdate": "agent_thought_chunk",
				"messageId":     item.ID,
				"content":       map[string]any{"type": "text", "text": text},
			},
		})
	case "commandExecution":
		title := "Run command"
		if cmd := strings.TrimSpace(item.Command); cmd != "" {
			title = "bash " + codexapp.CompactTitle(cmd)
		}
		status := mapToolStatus(item.Status, completed)
		if completed && item.ExitCode != nil && *item.ExitCode != 0 {
			status = "failed"
		}
		update := map[string]any{
			"sessionUpdate": toolUpdateKind(completed),
			"toolCallId":    item.ID,
			"kind":          "execute",
			"title":         title,
			"status":        status,
			"rawInput":      map[string]any{"command": item.Command, "cwd": item.Cwd},
		}
		if completed {
			rawOut := map[string]any{"output": codexapp.TruncateUTF8(item.AggregatedOutput, maxOutputDeltaBytes)}
			if item.ExitCode != nil {
				rawOut["exitCode"] = *item.ExitCode
			}
			update["rawOutput"] = rawOut
			if item.AggregatedOutput != "" {
				update["content"] = []map[string]any{{
					"type":    "content",
					"content": map[string]any{"type": "text", "text": codexapp.TruncateUTF8(item.AggregatedOutput, maxOutputDeltaBytes)},
				}}
			}
		}
		a.recordItemMeta(threadID, item.ID, "execute", title)
		a.emit("session/update", map[string]any{"sessionId": threadID, "update": update})
	case "fileChange":
		title, locations, diffText := formatCodexChanges(item.Changes)
		a.mu.Lock()
		ts := a.threadLocked(threadID)
		ts.lastDiffItemID = item.ID
		ts.setItemMeta(item.ID, "edit", title)
		a.mu.Unlock()
		update := map[string]any{
			"sessionUpdate": toolUpdateKind(completed),
			"toolCallId":    item.ID,
			"kind":          "edit",
			"title":         title,
			"status":        mapToolStatus(item.Status, completed),
		}
		if len(locations) > 0 {
			update["locations"] = locations
		}
		if diffText != "" {
			update["content"] = []map[string]any{{
				"type":    "content",
				"content": map[string]any{"type": "text", "text": codexapp.TruncateUTF8(diffText, maxOutputDeltaBytes)},
			}}
		}
		a.emit("session/update", map[string]any{"sessionId": threadID, "update": update})
	case "mcpToolCall":
		title := "mcp"
		if item.Server != "" && item.Tool != "" {
			title = "mcp__" + item.Server + "__" + item.Tool
		} else if item.Tool != "" {
			title = item.Tool
		}
		a.recordItemMeta(threadID, item.ID, "other", title)
		update := map[string]any{
			"sessionUpdate": toolUpdateKind(completed),
			"toolCallId":    item.ID,
			"kind":          "other",
			"title":         title,
			"status":        mapToolStatus(item.Status, completed),
			"rawInput":      item.Arguments,
		}
		if completed {
			if item.Error != nil {
				update["rawOutput"] = item.Error
				update["status"] = "failed"
			} else if item.Result != nil {
				update["rawOutput"] = item.Result
			}
		}
		a.emit("session/update", map[string]any{"sessionId": threadID, "update": update})
	case "dynamicToolCall":
		title := strings.TrimSpace(item.Tool)
		if title == "" {
			title = "tool"
		}
		a.recordItemMeta(threadID, item.ID, "other", title)
		a.emit("session/update", map[string]any{
			"sessionId": threadID,
			"update": map[string]any{
				"sessionUpdate": toolUpdateKind(completed),
				"toolCallId":    item.ID,
				"kind":          "other",
				"title":         title,
				"status":        mapToolStatus(item.Status, completed),
				"rawInput":      item.Arguments,
			},
		})
	case "webSearch":
		title := "web search"
		if q := strings.TrimSpace(item.Query); q != "" {
			title = "search web " + codexapp.CompactTitle(q)
		}
		a.recordItemMeta(threadID, item.ID, "fetch", title)
		a.emit("session/update", map[string]any{
			"sessionId": threadID,
			"update": map[string]any{
				"sessionUpdate": toolUpdateKind(completed),
				"toolCallId":    item.ID,
				"kind":          "fetch",
				"title":         title,
				"status":        mapToolStatus(item.Status, completed),
			},
		})
	case "imageView":
		title := "read " + strings.TrimSpace(item.Path)
		a.recordItemMeta(threadID, item.ID, "read", title)
		a.emit("session/update", map[string]any{
			"sessionId": threadID,
			"update": map[string]any{
				"sessionUpdate": toolUpdateKind(completed),
				"toolCallId":    item.ID,
				"kind":          "read",
				"title":         title,
				"status":        mapToolStatus(item.Status, completed),
				"locations":     []map[string]string{{"path": item.Path}},
			},
		})
	case "collabAgentToolCall":
		a.emitCollabSubagent(threadID, item, completed)
	case "subAgentActivity":
		a.emitSubagentActivity(threadID, item)
	}
}

func (a *Adapter) emitCollabSubagent(threadID string, item codexItem, completed bool) {
	targets := item.ReceiverThreadIDs
	if len(targets) == 0 {
		targets = []string{item.ID}
	}
	task := codexapp.CompactTitle(item.Prompt)
	if task == "" {
		task = strings.TrimSpace(item.Tool)
	}
	profile := "codex"
	for _, targetID := range targets {
		if strings.TrimSpace(targetID) == "" {
			continue
		}
		rawStatus := item.Status
		summary := ""
		if st, ok := item.AgentsStates[targetID]; ok {
			if strings.TrimSpace(st.Status) != "" {
				rawStatus = st.Status
			}
			summary = strings.TrimSpace(st.Message)
		}
		statePayload := mapSubagentState(rawStatus, completed)
		update := map[string]any{
			"sessionUpdate": "subagent_update",
			"sessionId":     targetID,
			"title":         profile,
			"description":   task,
			"state":         statePayload,
		}
		if summary != "" {
			update["_meta"] = map[string]any{
				"protonman": map[string]any{"summary": summary},
			}
		}
		a.emit("session/update", map[string]any{
			"sessionId": threadID,
			"update":    update,
		})
	}
}

func (a *Adapter) emitSubagentActivity(threadID string, item codexItem) {
	subID := strings.TrimSpace(item.AgentThreadID)
	if subID == "" {
		subID = item.ID
	}
	if subID == "" {
		return
	}
	task := codexapp.CompactTitle(item.AgentPath)
	if task == "" {
		task = strings.TrimSpace(item.Model)
	}
	var statePayload map[string]any
	switch strings.ToLower(strings.TrimSpace(item.Kind)) {
	case "completed":
		statePayload = map[string]any{"state": "idle", "stopReason": "end_turn"}
	case "interrupted":
		statePayload = map[string]any{"state": "idle", "stopReason": "cancelled"}
	default:
		statePayload = map[string]any{"state": "running"}
	}
	a.emit("session/update", map[string]any{
		"sessionId": threadID,
		"update": map[string]any{
			"sessionUpdate": "subagent_update",
			"sessionId":     subID,
			"title":         "codex",
			"description":   task,
			"state":         statePayload,
		},
	})
}

func mapSubagentState(raw string, completed bool) map[string]any {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "completed", "done":
		return map[string]any{"state": "idle", "stopReason": "end_turn"}
	case "failed", "error", "errored":
		return map[string]any{"state": "idle", "stopReason": "error"}
	case "interrupted", "cancelled", "shutdown", "notfound":
		return map[string]any{"state": "idle", "stopReason": "cancelled"}
	case "pendinginit", "pending":
		return map[string]any{"state": "running"}
	default:
		if completed {
			return map[string]any{"state": "idle", "stopReason": "end_turn"}
		}
		return map[string]any{"state": "running"}
	}
}

func (a *Adapter) handleFileChangePatchUpdated(raw json.RawMessage) {
	var p struct {
		ThreadID string            `json:"threadId"`
		ItemID   string            `json:"itemId"`
		Changes  []codexFileChange `json:"changes"`
	}
	if json.Unmarshal(raw, &p) != nil || strings.TrimSpace(p.ThreadID) == "" || len(p.Changes) == 0 {
		return
	}
	title, locations, diffText := formatCodexChanges(p.Changes)
	a.mu.Lock()
	ts := a.threadLocked(p.ThreadID)
	if p.ItemID != "" {
		ts.lastDiffItemID = p.ItemID
		ts.setItemMeta(p.ItemID, "edit", title)
	}
	a.mu.Unlock()
	update := map[string]any{
		"sessionUpdate": "tool_call_update",
		"toolCallId":    p.ItemID,
		"kind":          "edit",
		"title":         title,
		"status":        "in_progress",
	}
	if len(locations) > 0 {
		update["locations"] = locations
	}
	if diffText != "" {
		update["content"] = []map[string]any{{
			"type":    "content",
			"content": map[string]any{"type": "text", "text": codexapp.TruncateUTF8(diffText, maxOutputDeltaBytes)},
		}}
	}
	a.emit("session/update", map[string]any{"sessionId": p.ThreadID, "update": update})
}

func formatCodexChanges(changes []codexFileChange) (title string, locations []map[string]string, diffText string) {
	return codexapp.FormatChanges(changes)
}

func (a *Adapter) handleThreadNameUpdated(raw json.RawMessage) {
	var p struct {
		ThreadID   string `json:"threadId"`
		ThreadName string `json:"threadName"`
	}
	if json.Unmarshal(raw, &p) != nil || strings.TrimSpace(p.ThreadID) == "" {
		return
	}
	a.emit("session/update", map[string]any{
		"sessionId": p.ThreadID,
		"update": map[string]any{
			"sessionUpdate": "session_info_update",
			"title":         strings.TrimSpace(p.ThreadName),
		},
	})
}

func (a *Adapter) handleModelRerouted(raw json.RawMessage) {
	var p struct {
		ThreadID  string `json:"threadId"`
		FromModel string `json:"fromModel"`
		ToModel   string `json:"toModel"`
		Reason    string `json:"reason"`
	}
	if json.Unmarshal(raw, &p) != nil || strings.TrimSpace(p.ThreadID) == "" {
		return
	}
	desc := strings.TrimSpace(p.Reason)
	if p.ToModel != "" {
		prefix := "Switched model"
		if p.FromModel != "" {
			prefix = fmt.Sprintf("Switched model %s → %s", p.FromModel, p.ToModel)
		} else {
			prefix = "Switched model to " + p.ToModel
		}
		if desc != "" {
			desc = prefix + " · " + desc
		} else {
			desc = prefix
		}
	}
	if desc == "" {
		return
	}
	a.emit("session/update", map[string]any{
		"sessionId": p.ThreadID,
		"update": map[string]any{
			"sessionUpdate": "notice",
			"severity":      "warning",
			"title":         "Model rerouted",
			"description":   desc,
		},
	})
}

func (a *Adapter) handleTurnDiffUpdated(raw json.RawMessage) {
	var p struct {
		ThreadID string `json:"threadId"`
		TurnID   string `json:"turnId"`
		Diff     string `json:"diff"`
	}
	if json.Unmarshal(raw, &p) != nil || p.ThreadID == "" || p.Diff == "" {
		return
	}
	a.mu.Lock()
	toolID := ""
	if ts := a.threads[p.ThreadID]; ts != nil && ts.lastDiffItemID != "" {
		toolID = ts.lastDiffItemID
	}
	a.mu.Unlock()
	if toolID == "" {
		toolID = "turn-diff-" + p.TurnID
	}
	a.emit("session/update", map[string]any{
		"sessionId": p.ThreadID,
		"update": map[string]any{
			"sessionUpdate": "tool_call_update",
			"toolCallId":    toolID,
			"kind":          "edit",
			"title":         "Workspace diff",
			"status":        "completed",
			"content": []map[string]any{{
				"type":    "content",
				"content": map[string]any{"type": "text", "text": codexapp.TruncateUTF8(p.Diff, maxOutputDeltaBytes)},
			}},
		},
	})
}

func (a *Adapter) handleTurnPlanUpdated(raw json.RawMessage) {
	var p struct {
		ThreadID string `json:"threadId"`
		TurnID   string `json:"turnId"`
		Plan     []struct {
			Step   string `json:"step"`
			Status string `json:"status"`
		} `json:"plan"`
	}
	if json.Unmarshal(raw, &p) != nil || p.ThreadID == "" {
		return
	}
	entries := make([]map[string]any, 0, len(p.Plan))
	for _, s := range p.Plan {
		st := strings.ToLower(strings.TrimSpace(s.Status))
		switch st {
		case "completed", "done":
			st = "completed"
		case "inprogress", "in_progress":
			st = "in_progress"
		default:
			st = "pending"
		}
		entries = append(entries, map[string]any{
			"content": s.Step,
			"status":  st,
		})
	}
	a.emit("session/update", map[string]any{
		"sessionId": p.ThreadID,
		"update": map[string]any{
			"sessionUpdate": "plan",
			"planId":        p.TurnID,
			"entries":       entries,
		},
	})
}

func (a *Adapter) handleTokenUsageUpdated(raw json.RawMessage) {
	var p struct {
		ThreadID   string `json:"threadId"`
		TokenUsage struct {
			Last struct {
				TotalTokens int64 `json:"totalTokens"`
			} `json:"last"`
			Total struct {
				TotalTokens int64 `json:"totalTokens"`
			} `json:"total"`
			ModelContextWindow int64 `json:"modelContextWindow"`
		} `json:"tokenUsage"`
	}
	if json.Unmarshal(raw, &p) != nil || p.ThreadID == "" {
		return
	}
	used := p.TokenUsage.Last.TotalTokens
	if used <= 0 {
		used = p.TokenUsage.Total.TotalTokens
	}
	if used < 0 {
		used = 0
	}
	size := p.TokenUsage.ModelContextWindow
	if size < 0 {
		size = 0
	}
	a.emit("session/update", map[string]any{
		"sessionId": p.ThreadID,
		"update": map[string]any{
			"sessionUpdate": "usage_update",
			"used":          used,
			"size":          size,
		},
	})
}

func (a *Adapter) handleThreadCompacted(raw json.RawMessage) {
	var p struct {
		ThreadID string `json:"threadId"`
	}
	if json.Unmarshal(raw, &p) != nil || p.ThreadID == "" {
		return
	}
	a.emit("session/update", map[string]any{
		"sessionId": p.ThreadID,
		"update": map[string]any{
			"sessionUpdate": "compaction_update",
			"status":        "completed",
			"title":         "Context compacted",
		},
	})
}

func (a *Adapter) handleLoginCompleted(raw json.RawMessage) {
	var p struct {
		LoginID string `json:"loginId"`
		Success bool   `json:"success"`
		Error   string `json:"error"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	a.mu.Lock()
	waiter := a.loginWaiter
	if a.loginID != "" && strings.TrimSpace(p.LoginID) != "" && strings.TrimSpace(p.LoginID) != a.loginID {
		waiter = nil
	}
	a.mu.Unlock()
	if waiter != nil {
		select {
		case waiter <- loginResult{success: p.Success, errMsg: p.Error}:
		default:
		}
	}
	state := "unauthenticated"
	if p.Success {
		state = "authenticated"
	}
	a.emit("auth/status_update", map[string]any{"state": state})
}

func (a *Adapter) handleServerError(raw json.RawMessage) {
	var p struct {
		ThreadID string `json:"threadId"`
		Error    struct {
			Message string `json:"message"`
		} `json:"error"`
		WillRetry bool `json:"willRetry"`
	}
	if json.Unmarshal(raw, &p) != nil || p.ThreadID == "" || strings.TrimSpace(p.Error.Message) == "" {
		return
	}
	severity := "error"
	if p.WillRetry {
		severity = "warning"
	}
	a.emit("session/update", map[string]any{
		"sessionId": p.ThreadID,
		"update": map[string]any{
			"sessionUpdate": "notice",
			"severity":      severity,
			"title":         "Codex notice",
			"description":   strings.TrimSpace(p.Error.Message),
		},
	})
}

func (a *Adapter) recordItemMeta(threadID, itemID, kind, title string) {
	a.mu.Lock()
	a.threadLocked(threadID).setItemMeta(itemID, kind, title)
	a.mu.Unlock()
}

func toolUpdateKind(completed bool) string {
	if completed {
		return "tool_call_update"
	}
	return "tool_call"
}

func mapToolStatus(raw string, completed bool) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "completed":
		return "completed"
	case "failed", "error", "declined":
		return "failed"
	default:
		if completed {
			return "completed"
		}
		return "in_progress"
	}
}

func extractUserMessageText(items []any) string {
	return codexapp.ExtractTextArray(items)
}
