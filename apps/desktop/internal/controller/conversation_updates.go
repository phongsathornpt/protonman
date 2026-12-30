//go:build desktop_mygo

package controller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/historicaltool"
	"strings"
	"time"
	"unicode/utf8"
)

type sessionUpdatePlanEntry struct {
	Content  string `json:"content"`
	Priority string `json:"priority"`
	Status   string `json:"status"`
}

type sessionUpdatePlan struct {
	Type    string                   `json:"type"`
	PlanID  string                   `json:"planId"`
	Entries []sessionUpdatePlanEntry `json:"entries"`
}

type sessionUpdateSubagentState struct {
	State      string `json:"state"`
	StopReason string `json:"stopReason"`
}

type sessionUpdatePayload struct {
	SessionID string                     `json:"sessionId"`
	Update    sessionUpdatePayloadUpdate `json:"update"`
}

type sessionUpdatePayloadUpdate struct {
	Kind         string                   `json:"sessionUpdate"`
	SessionID    string                   `json:"sessionId"`
	MessageID    string                   `json:"messageId"`
	ToolCallID   string                   `json:"toolCallId"`
	ToolKind     string                   `json:"kind"`
	Title        string                   `json:"title"`
	Description  string                   `json:"description"`
	Severity     string                   `json:"severity"`
	CompactionID string                   `json:"compactionId"`
	PlanID       string                   `json:"planId"`
	Plan         sessionUpdatePlan        `json:"plan"`
	Entries      []sessionUpdatePlanEntry `json:"entries"`
	Status       string                   `json:"status"`
	Content      json.RawMessage          `json:"content"`
	Locations    []struct {
		Path string `json:"path"`
	} `json:"locations"`
	RawInput      json.RawMessage             `json:"rawInput"`
	AgentID       string                      `json:"agentId"`
	Profile       string                      `json:"profile"`
	Task          string                      `json:"task"`
	Summary       string                      `json:"summary"`
	ModeID        string                      `json:"modeId"`
	CurrentModeID string                      `json:"currentModeId"`
	State         *sessionUpdateSubagentState `json:"state"`
	Meta          struct {
		Protonman struct {
			Summary string `json:"summary"`
		} `json:"protonman"`
	} `json:"_meta"`
	ConfigOptions []acpConfigOption `json:"configOptions"`
	UsageUsed     uint64            `json:"used"`
	UsageSize     uint64            `json:"size"`
	UsageCost     *struct {
		Amount   float64 `json:"amount"`
		Currency string  `json:"currency"`
	} `json:"cost"`
	AvailableCommands []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Input       *struct {
			Hint string `json:"hint"`
		} `json:"input"`
	} `json:"availableCommands"`
	RawOutput          json.RawMessage `json:"rawOutput"`
	SenderSessionID    string          `json:"senderSessionId"`
	RecipientSessionID string          `json:"recipientSessionId"`
	SenderMessageID    string          `json:"senderMessageId"`
	RecipientMessageID string          `json:"recipientMessageId"`
}

func (c *controller) handleACPEvent(event acpclient.Event) {
	c.handleACPEventFrom(nil, event)
}

func (c *controller) handleACPEventFrom(source agentTransport, event acpclient.Event) {
	agentID := ProtonmanAgentID
	switch event.Method {
	case "auth/status_update":
		c.handleAuthStatusNotificationFrom(source, event.Params)
		return
	case "elicitation/complete":
		c.handleElicitationCompleteNotificationFrom(source, event.Params)
		return
	case methodSubagentCancel:
		c.handleSubagentCancelNotification(event.Params)
		return
	case "session/update":
	default:
		return
	}
	var payload sessionUpdatePayload
	if json.Unmarshal(event.Params, &payload) != nil || strings.TrimSpace(payload.SessionID) == "" {
		return
	}
	text := sessionUpdateText(payload.Update.Content)
	var toolKind string
	var locations []string
	var rawInput string
	var rawOutput string
	if payload.Update.Kind == "tool_call" || payload.Update.Kind == "tool_call_update" {
		toolKind = strings.ToLower(strings.TrimSpace(payload.Update.ToolKind))
		if len(payload.Update.Locations) > 0 {
			const maxLocations = 8
			limit := min(len(payload.Update.Locations), maxLocations)
			locations = make([]string, 0, limit)
			for i := range limit {
				if p := strings.TrimSpace(payload.Update.Locations[i].Path); p != "" {
					locations = append(locations, p)
				}
			}
		}
		rawInput = compactBoundedJSON(payload.Update.RawInput, 2048)
		rawOutput = compactBoundedJSON(payload.Update.RawOutput, 4096)
		if contentText := toolCallContentText(payload.Update.Content); contentText != "" {
			text = contentText
		}
		if text == "" {
			text = rawOutput
		}
	}
	update := desktopstate.SessionUpdate{
		AgentID:    agentID,
		SessionID:  payload.SessionID,
		Kind:       payload.Update.Kind,
		MessageID:  payload.Update.MessageID,
		ToolCallID: payload.Update.ToolCallID,
		ToolKind:   toolKind,
		Locations:  locations,
		RawInput:   rawInput,
		RawOutput:  rawOutput,
		Title:      payload.Update.Title,
		Status:     payload.Update.Status,
		Text:       text,
	}

	c.mu.Lock()
	if source != nil {
		currentAgentID := c.agentIDForClientLocked(source)
		if currentAgentID == "" {
			c.mu.Unlock()
			return
		}
		agentID = currentAgentID
	}
	update.AgentID = agentID
	if run := c.delegatedRunForSessionLocked(agentID, payload.SessionID); run != nil {
		c.mu.Unlock()
		c.handleDelegatedSessionUpdate(run, payload)
		return
	}
	childSubagentID := ""
	if _, exists := SessionByID(c.state, payload.SessionID, agentID); !exists {
		if parentID := parentSessionIDForSubagent(c.state, agentID, payload.SessionID); parentID != "" {
			if update.Kind != "tool_call" && update.Kind != "tool_call_update" {
				// Child thought/message/meta chunks belong to the subagent run,
				// not the parent Protonman transcript.
				c.mu.Unlock()
				return
			}
			childSubagentID = strings.TrimSpace(payload.SessionID)
			payload.SessionID = parentID
			update.SessionID = parentID
		}
	}
	session, sessionExists := SessionByID(c.state, payload.SessionID, agentID)
	if !sessionExists || agentID != "" && session.AgentID != agentID {
		c.mu.Unlock()
		return
	}
	if update.Kind == "current_mode_update" {
		modeID := strings.TrimSpace(payload.Update.CurrentModeID)
		if modeID == "" {
			// Compatibility with older Protonman servers that emitted modeId.
			modeID = strings.TrimSpace(payload.Update.ModeID)
		}
		if modeID != "" {
			if sess := desktopstateSessionPointer(&c.state, payload.SessionID, session.AgentID); sess != nil {
				sess.Runtime.PermissionMode = modeID
				c.revision++
				c.mu.Unlock()
				c.notify()
				return
			}
		}
		c.mu.Unlock()
		return
	}
	if update.Kind == "config_option_update" {
		if sess := desktopstateSessionPointer(&c.state, payload.SessionID, session.AgentID); sess != nil {
			if applyConfigOptionsLocked(c, sess, payload.Update.ConfigOptions) {
				c.revision++
			}
		}
		c.mu.Unlock()
		c.notify()
		return
	}
	if update.Kind == "session_info_update" {
		title, titlePresent, titleNull, updatedAt, updatedPresent := parseSessionInfoUpdate(event.Params)
		if sess := desktopstateSessionPointer(&c.state, payload.SessionID, session.AgentID); sess != nil {
			if titlePresent {
				trimmed := cleanSessionTitle(title)
				if titleNull || trimmed == "" {
					sess.Title = "Session " + sessionShortID(sess.ID)
				} else {
					sess.Title = trimmed
				}
				if c.customTitles != nil {
					delete(c.customTitles, desktopSessionStorageKey(c.state, sess.Ref()))
				}
			}
			if updatedPresent && updatedAt != "" {
				if parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(updatedAt)); err == nil {
					sess.LastActivityAt = parsed
				}
			}
			c.revision++
		}
		c.mu.Unlock()
		c.notify()
		return
	}
	if update.Kind == "usage_update" {
		if sess := desktopstateSessionPointer(&c.state, payload.SessionID, session.AgentID); sess != nil {
			sess.Usage = desktopstate.UsageState{
				Used:    payload.Update.UsageUsed,
				Size:    payload.Update.UsageSize,
				HasCost: payload.Update.UsageCost != nil,
			}
			if payload.Update.UsageCost != nil {
				sess.Usage.CostAmount = payload.Update.UsageCost.Amount
				sess.Usage.Currency = strings.TrimSpace(payload.Update.UsageCost.Currency)
			}
			c.revision++
		}
		c.mu.Unlock()
		c.notify()
		return
	}
	if update.Kind == "available_commands_update" {
		if sess := desktopstateSessionPointer(&c.state, payload.SessionID, session.AgentID); sess != nil {
			commands := make([]desktopstate.AvailableCommandState, 0, len(payload.Update.AvailableCommands))
			for _, command := range payload.Update.AvailableCommands {
				name := strings.TrimSpace(command.Name)
				if name == "" {
					continue
				}
				item := desktopstate.AvailableCommandState{
					Name:        name,
					Description: strings.TrimSpace(command.Description),
				}
				if command.Input != nil {
					item.InputHint = strings.TrimSpace(command.Input.Hint)
				}
				commands = append(commands, item)
			}
			sess.AvailableCommands = commands
			c.revision++
		}
		c.mu.Unlock()
		c.notify()
		return
	}
	if payload.SessionID != c.state.ActiveSessionID || c.state.ActiveAgentID != "" && agentID != "" && c.state.ActiveAgentID != agentID {
		if childSubagentID == "" && update.Kind == "agent_message_chunk" && update.Text != "" {
			sessionKey := desktopSessionStorageKey(c.state, session.Ref())
			if c.histories[sessionKey] != HistoryStateLoading {
				c.recordMeshTurnTextLocked(agentID, payload.SessionID, update.Text)
			}
		}
		c.mu.Unlock()
		return
	}
	if childSubagentID != "" {
		if live := desktopstateSessionPointer(&c.state, session.ID, session.AgentID); live != nil {
			c.upsertSubagentStepLocked(live, childSubagentID, payload.Update, update)
			c.revision++
		}
		c.mu.Unlock()
		c.notify()
		return
	}
	timelineEvent, ok := c.eventsForSessionUpdateLocked(payload, update)
	if !ok {
		c.mu.Unlock()
		return
	}
	sessionKey := desktopSessionStorageKey(c.state, session.Ref())
	if c.histories[sessionKey] == HistoryStateLoading {
		c.stageHistoryEventLocked(payload.SessionID, timelineEvent)
		c.mu.Unlock()
		return
	}
	if update.Kind == "user_message_chunk" || update.Kind == "agent_message_chunk" || update.Kind == "agent_thought_chunk" || update.Kind == "session_message_chunk" {
		if update.Kind == "agent_message_chunk" {
			c.recordMeshTurnTextLocked(agentID, payload.SessionID, timelineEvent.Item.Text)
		}
		c.appendMessageChunkLocked(payload.SessionID, update.Kind, timelineEvent)
		c.mu.Unlock()
		return
	}
	c.applyTimelineEventLocked(timelineEvent)
	c.revision++
	c.timelineRevision++
	c.mu.Unlock()
	c.notify()
	if update.Kind == "tool_call_update" && terminalToolStatus(update.Status) {
		c.refreshSessionContextFrom(source, payload.SessionID, false, agentID)
		c.refreshSessionMemoryFrom(source, payload.SessionID, false, agentID)
	}
}

func parentSessionIDForSubagent(state desktopstate.State, agentID, childSessionID string) string {
	childSessionID = strings.TrimSpace(childSessionID)
	if childSessionID == "" {
		return ""
	}
	for _, session := range state.Sessions {
		if agentID != "" && session.AgentID != agentID {
			continue
		}
		for _, subagent := range session.Subagents {
			if subagent.ID == childSessionID {
				return session.ID
			}
		}
	}
	return ""
}

func subagentStatusFromACPState(state *sessionUpdateSubagentState) string {
	if state == nil {
		return ""
	}
	switch strings.TrimSpace(state.State) {
	case "running":
		return "running"
	case "requires_action":
		return "requires_action"
	case "idle":
		switch strings.TrimSpace(state.StopReason) {
		case "error":
			return "failed"
		case "cancelled":
			return "canceled"
		case "end_turn", "max_tokens", "max_turn_requests", "refusal":
			return "completed"
		default:
			return "idle"
		}
	case "unknown":
		return "unknown"
	default:
		return strings.TrimSpace(state.State)
	}
}

// upsertSubagentStepLocked records a child session's tool_call update as a
// nested step under the owning subagent instead of appending it to the parent
// transcript. Tool calls in child sessions arrive through standard ACP
// session/update notifications scoped to the child session id.
func (c *controller) upsertSubagentStepLocked(session *desktopstate.SessionState, subagentID string, update sessionUpdatePayloadUpdate, event desktopstate.SessionUpdate) {
	if session == nil || strings.TrimSpace(subagentID) == "" {
		return
	}
	index := -1
	for i := range session.Subagents {
		if session.Subagents[i].ID == subagentID {
			index = i
			break
		}
	}
	if index < 0 {
		return
	}
	title := strings.TrimSpace(update.Title)
	if title == "" {
		title = strings.TrimSpace(update.Description)
	}
	stepID := strings.TrimSpace(update.ToolCallID)
	if stepID == "" {
		stepID = title
	}
	if stepID == "" {
		return
	}
	status := strings.TrimSpace(update.Status)
	if status == "" {
		if event.Kind == "tool_call" {
			status = "running"
		} else {
			status = "completed"
		}
	}
	if status == "in_progress" {
		status = "running"
	}
	steps := session.Subagents[index].Steps
	for i := range steps {
		if steps[i].ID != stepID {
			continue
		}
		if title != "" {
			steps[i].Title = title
		}
		steps[i].Status = status
		session.Subagents[index].Steps = steps
		return
	}
	if title == "" {
		title = "Tool call"
	}
	steps = append(steps, desktopstate.SubagentStepState{ID: stepID, Title: title, Status: status})
	if len(steps) > maxSubagentSteps {
		steps = append([]desktopstate.SubagentStepState(nil), steps[len(steps)-maxSubagentSteps:]...)
	}
	session.Subagents[index].Steps = steps
}

func (c *controller) eventsForSessionUpdateLocked(payload sessionUpdatePayload, update desktopstate.SessionUpdate) (desktopstate.Event, bool) {
	if update.SessionID == "" {
		return desktopstate.Event{}, false
	}
	if update.Kind == subagentSessionUpdate || update.Kind == legacySubagentSessionUpdate {
		agentID := strings.TrimSpace(payload.Update.SessionID)
		profile := payload.Update.Title
		task := payload.Update.Description
		status := subagentStatusFromACPState(payload.Update.State)
		summary := strings.TrimSpace(payload.Update.Meta.Protonman.Summary)
		if update.Kind == legacySubagentSessionUpdate {
			agentID = strings.TrimSpace(payload.Update.AgentID)
			profile = payload.Update.Profile
			task = payload.Update.Task
			status = payload.Update.Status
			summary = strings.TrimSpace(payload.Update.Summary)
		}
		if agentID == "" {
			return desktopstate.Event{}, false
		}
		runtimeID := ""
		if run := c.delegatedRuns[agentID]; run != nil {
			runtimeID = run.targetAgentID
		}
		return desktopstate.Event{
			Kind:      desktopstate.EventSubagentUpserted,
			AgentID:   update.AgentID,
			SessionID: update.SessionID,
			Subagent: desktopstate.SubagentState{
				ID:      agentID,
				Profile: strings.ToLower(strings.TrimSpace(profile)),
				Runtime: runtimeID,
				Task:    strings.TrimSpace(task),
				Summary: summary,
				Status:  strings.TrimSpace(status),
			},
		}, true
	}

	switch update.Kind {
	case "plan", "plan_update":
		entries := payload.Update.Entries
		planID := "default"
		if update.Kind == "plan_update" {
			entries = payload.Update.Plan.Entries
			if strings.TrimSpace(payload.Update.Plan.PlanID) != "" {
				planID = strings.TrimSpace(payload.Update.Plan.PlanID)
			}
		}
		var b strings.Builder
		for _, entry := range entries {
			marker := "[ ]"
			switch strings.TrimSpace(entry.Status) {
			case "completed":
				marker = "[x]"
			case "in_progress":
				marker = "[~]"
			}
			fmt.Fprintf(&b, "%s %s\n", marker, strings.TrimSpace(entry.Content))
		}
		return desktopstate.Event{
			Kind:      desktopstate.EventTimelineUpserted,
			AgentID:   update.AgentID,
			SessionID: update.SessionID,
			Item: desktopstate.TimelineItem{
				Kind:   desktopstate.TimelineStatus,
				ID:     "plan-" + planID,
				Title:  "Plan",
				Text:   strings.TrimSpace(b.String()),
				Status: "plan",
			},
		}, true
	case "plan_removed":
		planID := strings.TrimSpace(payload.Update.PlanID)
		if planID == "" {
			planID = "default"
		}
		return desktopstate.Event{
			Kind:      desktopstate.EventTimelineUpserted,
			AgentID:   update.AgentID,
			SessionID: update.SessionID,
			Item: desktopstate.TimelineItem{
				Kind:   desktopstate.TimelineStatus,
				ID:     "plan-" + planID,
				Title:  "Plan",
				Text:   "Plan cleared",
				Status: "removed",
			},
		}, true
	case "notice":
		title := strings.TrimSpace(payload.Update.Title)
		if title == "" {
			title = "Notice"
		}
		text := title
		if description := strings.TrimSpace(payload.Update.Description); description != "" {
			text += "\n" + description
		}
		return desktopstate.Event{
			Kind:      desktopstate.EventTimelineAppended,
			AgentID:   update.AgentID,
			SessionID: update.SessionID,
			Item: desktopstate.TimelineItem{
				Kind:   desktopstate.TimelineStatus,
				ID:     c.nextTimelineIDLocked(update.SessionID, "notice"),
				Title:  title,
				Text:   text,
				Status: strings.TrimSpace(payload.Update.Severity),
			},
		}, true
	case "compaction_update", "compaction_summary_chunk":
		compactionID := strings.TrimSpace(payload.Update.CompactionID)
		if compactionID == "" {
			return desktopstate.Event{}, false
		}
		if c.compactionSummaries == nil {
			c.compactionSummaries = make(map[string]compactionSummaryState)
		}
		entry, exists := c.compactionSummaries[compactionID]
		summary := entry.text
		if update.Kind == "compaction_summary_chunk" {
			if !exists && len(c.compactionSummaries) >= maxCompactionSummaries {
				for staleID := range c.compactionSummaries {
					delete(c.compactionSummaries, staleID)
					break
				}
			}
			chunk := sessionUpdateText(payload.Update.Content)
			if len(summary) < maxCompactionSummaryBytes && chunk != "" {
				remaining := maxCompactionSummaryBytes - len(summary)
				if len(chunk) > remaining {
					cut := remaining
					for cut > 0 && !utf8.RuneStart(chunk[cut]) {
						cut--
					}
					chunk = strings.Clone(chunk[:cut])
				}
				summary += chunk
			}
			entry.sessionID = update.SessionID
			entry.agentID = update.AgentID
			entry.text = summary
			c.compactionSummaries[compactionID] = entry
		}
		status := strings.TrimSpace(payload.Update.Status)
		text := summary
		if text == "" {
			switch status {
			case "completed":
				text = "Context compacted"
			case "failed":
				text = "Context compaction failed"
			case "cancelled":
				text = "Context compaction cancelled"
			default:
				text = "Compacting context…"
			}
		}
		if update.Kind == "compaction_update" && (status == "completed" || status == "failed" || status == "cancelled") {
			delete(c.compactionSummaries, compactionID)
		}
		return desktopstate.Event{
			Kind:      desktopstate.EventTimelineUpserted,
			AgentID:   update.AgentID,
			SessionID: update.SessionID,
			Item: desktopstate.TimelineItem{
				Kind:   desktopstate.TimelineStatus,
				ID:     "compaction-" + compactionID,
				Title:  "Context compaction",
				Text:   text,
				Status: status,
			},
		}, true
	case "session_message":
		if update.Text == "" {
			return desktopstate.Event{}, false
		}
		itemKind := desktopstate.TimelineAssistant
		if strings.TrimSpace(payload.Update.SenderSessionID) == update.SessionID &&
			strings.TrimSpace(payload.Update.RecipientSessionID) != update.SessionID {
			itemKind = desktopstate.TimelineUser
		}
		return desktopstate.Event{
			Kind:      desktopstate.EventTimelineAppended,
			AgentID:   update.AgentID,
			SessionID: update.SessionID,
			Item: desktopstate.TimelineItem{
				Kind: itemKind,
				ID:   c.nextTimelineIDLocked(update.SessionID, "session-message"),
				Text: update.Text,
			},
		}, true
	case "user_message_chunk", "agent_message_chunk", "agent_thought_chunk", "session_message_chunk":
		if update.Kind == "user_message_chunk" {
			if attachments := attachmentsFromImageContent(payload.Update.Content); len(attachments) > 0 {
				for index := range attachments {
					attachments[index].SessionID = update.SessionID
				}
				return desktopstate.Event{
					Kind:      desktopstate.EventTimelineAppended,
					AgentID:   update.AgentID,
					SessionID: update.SessionID,
					Item: desktopstate.TimelineItem{
						Kind:        desktopstate.TimelineUser,
						ID:          c.nextTimelineIDLocked(update.SessionID, "attachment"),
						Attachments: attachments,
					},
				}, true
			}
		}
		if update.Text == "" {
			return desktopstate.Event{}, false
		}
		itemKind := desktopstate.TimelineUser
		title := ""
		status := ""
		if update.Kind == "agent_thought_chunk" {
			itemKind = desktopstate.TimelineStatus
			title = "Thinking"
			status = "thought"
		} else if update.Kind == "agent_message_chunk" || update.Kind == "session_message_chunk" {
			itemKind = desktopstate.TimelineAssistant
		}
		// History replay sends one whole stored message per notification.
		// Each must become its own timeline item: sharing the live stream
		// item would concatenate consecutive messages (e.g. Historical
		// tool notices) into a single item with no separator.
		if sess, ok := SessionByID(c.state, update.SessionID, update.AgentID); ok &&
			c.histories[desktopSessionStorageKey(c.state, sess.Ref())] == HistoryStateLoading {
			if update.Kind == "agent_message_chunk" {
				if historical, ok := historicaltool.ParseHistoricalToolResult(update.Text); ok {
					return desktopstate.Event{
						Kind:      desktopstate.EventTimelineAppended,
						AgentID:   update.AgentID,
						SessionID: update.SessionID,
						Item: desktopstate.TimelineItem{
							Kind:       desktopstate.TimelineTool,
							ID:         c.nextTimelineIDLocked(update.SessionID, "historical-tool"),
							Title:      historical.Name,
							Text:       historical.Text,
							Status:     historical.Status,
							Historical: true,
						},
					}, true
				}
			}
			return desktopstate.Event{
				Kind:      desktopstate.EventTimelineAppended,
				AgentID:   update.AgentID,
				SessionID: update.SessionID,
				Item: desktopstate.TimelineItem{
					Kind:      itemKind,
					ID:        c.nextTimelineIDLocked(update.SessionID, update.Kind),
					Title:     title,
					Text:      update.Text,
					Status:    status,
					Streaming: true,
				},
			}, true
		}
		streamKey := messageStreamKey{agentID: update.AgentID, sessionID: update.SessionID, kind: update.Kind, messageID: update.MessageID}
		itemID := c.messageStreams[streamKey]
		eventKind := desktopstate.EventTimelineUpserted
		var startedAt time.Time
		if itemID == "" {
			eventKind = desktopstate.EventTimelineAppended
			itemID = c.nextTimelineIDLocked(update.SessionID, update.Kind)
			c.messageStreams[streamKey] = itemID
			startedAt = time.Now().UTC()
		}
		return desktopstate.Event{
			Kind:      eventKind,
			AgentID:   update.AgentID,
			SessionID: update.SessionID,
			Item: desktopstate.TimelineItem{
				Kind:      itemKind,
				ID:        itemID,
				Title:     title,
				Text:      update.Text,
				Status:    status,
				Streaming: true,
				StartedAt: startedAt,
			},
		}, true
	case "tool_call", "tool_call_update":
		c.clearMessageStreamsLocked(update.SessionID, update.AgentID)
		event, ok := desktopstate.TimelineEvent(update)
		if !ok {
			return desktopstate.Event{}, false
		}
		now := time.Now().UTC()
		status := strings.ToLower(strings.TrimSpace(event.Item.Status))
		if sess := desktopstateSessionPointer(&c.state, update.SessionID, update.AgentID); sess != nil {
			for i := len(sess.Timeline) - 1; i >= 0; i-- {
				previous := sess.Timeline[i]
				if previous.ID != event.Item.ID || previous.Kind != desktopstate.TimelineTool {
					continue
				}
				event.Item.StartedAt = previous.StartedAt
				event.Item.FinishedAt = previous.FinishedAt
				break
			}
		}
		if event.Item.StartedAt.IsZero() && (update.Kind == "tool_call" && status != "failed" && status != "error" && status != "completed" || status == "running" || status == "in_progress") {
			event.Item.StartedAt = now
		}
		if terminalToolStatus(status) && event.Item.FinishedAt.IsZero() && !event.Item.StartedAt.IsZero() {
			event.Item.FinishedAt = now
		}
		return event, true
	default:
		return desktopstate.Event{}, false
	}
}

func toolCallContentText(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return ""
	}
	var items []map[string]json.RawMessage
	if json.Unmarshal(trimmed, &items) != nil {
		return ""
	}
	parts := make([]string, 0, len(items))
	diffs := make([]string, 0, 2)
	for _, item := range items {
		var kind string
		if json.Unmarshal(item["type"], &kind) != nil {
			continue
		}
		switch kind {
		case "content":
			if text := sessionUpdateText(item["content"]); text != "" {
				parts = append(parts, text)
			}
		case "diff":
			var path, oldText, newText string
			_ = json.Unmarshal(item["path"], &path)
			_ = json.Unmarshal(item["oldText"], &oldText)
			_ = json.Unmarshal(item["newText"], &newText)
			if unified := formatACPUnifiedDiff(path, oldText, newText); unified != "" {
				diffs = append(diffs, unified)
			} else if path != "" || newText != "" {
				parts = append(parts, "diff "+strings.TrimSpace(path)+"\n"+newText)
			}
		case "terminal":
			var terminalID string
			_ = json.Unmarshal(item["terminalId"], &terminalID)
			if terminalID != "" {
				parts = append(parts, "terminal "+terminalID)
			}
		case "session":
			var sessionID string
			_ = json.Unmarshal(item["sessionId"], &sessionID)
			if sessionID == "" {
				_ = json.Unmarshal(item["session"], &sessionID)
			}
			if sessionID != "" {
				parts = append(parts, "session "+sessionID)
			}
		}
	}
	// When ACP emits both summary text and diff content blocks, keep existing
	// unified diffs verbatim or prefer the generated unified diff so the desktop
	// diff viewer always renders +/- lines with accurate stats.
	if len(diffs) > 0 {
		for _, p := range parts {
			if strings.HasPrefix(p, "@@ ") || strings.Contains(p, "\n@@ ") || strings.HasPrefix(p, "diff --git ") {
				return strings.Join(parts, "\n")
			}
		}
		combined := make([]string, 0, len(diffs)+len(parts))
		combined = append(combined, diffs...)
		for _, p := range parts {
			if strings.HasPrefix(p, "terminal ") || strings.HasPrefix(p, "session ") {
				combined = append(combined, p)
			}
		}
		return strings.Join(combined, "\n")
	}
	return strings.Join(parts, "\n")
}

func compactBoundedJSON(raw json.RawMessage, maxBytes int) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var compact bytes.Buffer
	if json.Compact(&compact, trimmed) != nil {
		return ""
	}
	text := compact.String()
	if maxBytes > 0 && len(text) > maxBytes {
		text = text[:maxBytes]
		for len(text) > 0 && !utf8.ValidString(text) {
			text = text[:len(text)-1]
		}
	}
	return text
}

func parseSessionInfoUpdate(params json.RawMessage) (title string, titlePresent, titleNull bool, updatedAt string, updatedPresent bool) {
	var payload struct {
		Update struct {
			Title     json.RawMessage `json:"title"`
			UpdatedAt json.RawMessage `json:"updatedAt"`
		} `json:"update"`
	}
	if json.Unmarshal(params, &payload) != nil {
		return "", false, false, "", false
	}
	title, titlePresent, titleNull = decodeNullableJSONString(payload.Update.Title)
	updatedAt, updatedPresent, _ = decodeNullableJSONString(payload.Update.UpdatedAt)
	return title, titlePresent, titleNull, updatedAt, updatedPresent
}

func decodeNullableJSONString(raw json.RawMessage) (value string, present, null bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", false, false
	}
	if bytes.Equal(trimmed, []byte("null")) {
		return "", true, true
	}
	if json.Unmarshal(trimmed, &value) != nil {
		return "", false, false
	}
	return value, true, false
}

func sessionUpdateText(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return ""
	}
	type contentBlock struct {
		Text    string `json:"text"`
		Content *struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	switch raw[0] {
	case '{':
		var block contentBlock
		if json.Unmarshal(raw, &block) != nil {
			return ""
		}
		if block.Text != "" {
			return block.Text
		}
		if block.Content != nil {
			return block.Content.Text
		}
		return ""
	case '[':
		var blocks []contentBlock
		if json.Unmarshal(raw, &blocks) != nil {
			return ""
		}
		textBytes := 0
		for _, item := range blocks {
			if item.Text != "" {
				textBytes += len(item.Text)
			} else if item.Content != nil {
				textBytes += len(item.Content.Text)
			}
		}
		var out strings.Builder
		out.Grow(textBytes)
		for _, item := range blocks {
			if item.Text != "" {
				out.WriteString(item.Text)
			} else if item.Content != nil {
				out.WriteString(item.Content.Text)
			}
		}
		return out.String()
	default:
		return ""
	}
}
