//go:build desktop_wails

package controller

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/phongsathornpt/protonman/internal/adapter/out/acpclient"
	"github.com/phongsathornpt/protonman/internal/base/envconfig"
	coreconv "github.com/phongsathornpt/protonman/internal/core/conversation"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
	"github.com/phongsathornpt/protonman/internal/feature/imageprep"
)

const (
	subagentSessionUpdate       = "subagent_update"
	legacySubagentSessionUpdate = "protonman_subagent_update"
	historyLoadTimeout          = 30 * time.Second
	maxHistoryStagingBytes      = 8 << 20
	maxHistoryStagingEvents     = 8192
	historyStagingEventOverhead = 128
	maxSessionTimelineBytes     = 8 << 20
	maxSessionTimelineItems     = 8192
	maxSessionSubagents         = 512
	timelineItemOverhead        = 64
	maxSubagentSummaryBytes     = 16 << 10
	maxCompactionSummaryBytes   = 64 << 10
	maxCompactionSummaries      = 32
	messageStreamFlushInterval  = 16 * time.Millisecond
	maxMessageStreamBytes       = 4 << 20
	messageStreamTrimTarget     = 3 << 20
	messageStreamRetainCapBytes = 64 << 10
	stagingTrimTargetBytes      = maxHistoryStagingBytes * 3 / 4
	stagingTrimTargetEvents     = maxHistoryStagingEvents * 3 / 4
	timelineTrimTargetBytes     = maxSessionTimelineBytes * 3 / 4
	timelineTrimTargetItems     = maxSessionTimelineItems * 3 / 4
)

type HistoryState uint8

type sessionHistoryLoad struct {
	agentID    string
	sessionID  string
	storageKey string
	cancel     context.CancelFunc
	startedAt  time.Time
	// serverMeta carries the `_meta` returned by session/load so diagnostic
	// timings emitted by the agent can be reported alongside the client timing.
	serverMeta json.RawMessage
}

type messageStreamBuffer struct {
	agentID   string
	sessionID string
	itemID    string
	kind      desktopstate.TimelineKind
	// index caches the buffer item's position in the session timeline so a
	// stream flush can update it without rescanning the whole timeline. It is
	// repaired whenever retention pruning shifts the timeline.
	index     int
	text      strings.Builder
	truncated bool
	timer     *time.Timer
}

type compactionSummaryState struct {
	sessionID string
	agentID   string
	text      string
}

type messageStreamKey struct {
	agentID   string
	sessionID string
	kind      string
	// messageID separates back-to-back messages of the same kind (history
	// replay sends whole messages; without it they merge into one item).
	// Empty for live streams, which have no per-message ID from the sender.
	messageID string
}

const (
	HistoryStateUnloaded HistoryState = iota
	HistoryStateLoading
	HistoryStateLoaded
)

var errSessionHistoryClientChanged = errors.New("ACP client changed during history load")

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
	Kind          string                      `json:"sessionUpdate"`
	SessionID     string                      `json:"sessionId"`
	MessageID     string                      `json:"messageId"`
	ToolCallID    string                      `json:"toolCallId"`
	Title         string                      `json:"title"`
	Description   string                      `json:"description"`
	Severity      string                      `json:"severity"`
	CompactionID  string                      `json:"compactionId"`
	PlanID        string                      `json:"planId"`
	Plan          sessionUpdatePlan           `json:"plan"`
	Entries       []sessionUpdatePlanEntry    `json:"entries"`
	Status        string                      `json:"status"`
	Content       json.RawMessage             `json:"content"`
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

func (c *controller) handleACPEventFrom(source *acpclient.Client, event acpclient.Event) {
	agentID := ProtonmanAgentID
	switch event.Method {
	case "auth/status_update":
		c.handleAuthStatusNotificationFrom(source, event.Params)
		return
	case "elicitation/complete":
		c.handleElicitationCompleteNotificationFrom(source, event.Params)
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
	if payload.Update.Kind == "tool_call" || payload.Update.Kind == "tool_call_update" {
		if contentText := toolCallContentText(payload.Update.Content); contentText != "" {
			text = contentText
		}
		if text == "" {
			text = rawOutputText(payload.Update.RawOutput)
		}
	}
	update := desktopstate.SessionUpdate{
		AgentID:    agentID,
		SessionID:  payload.SessionID,
		Kind:       payload.Update.Kind,
		MessageID:  payload.Update.MessageID,
		ToolCallID: payload.Update.ToolCallID,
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
	childSubagentID := ""
	if _, exists := SessionByID(c.state, payload.SessionID, agentID); !exists {
		if parentID := parentSessionIDForSubagent(c.state, agentID, payload.SessionID); parentID != "" {
			if update.Kind == "tool_call" || update.Kind == "tool_call_update" {
				childSubagentID = strings.TrimSpace(payload.SessionID)
			}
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
				trimmed := strings.TrimSpace(title)
				if titleNull || trimmed == "" {
					sess.Title = "Session " + shortID(sess.ID)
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

func (c *controller) stageHistoryEventLocked(sessionID string, event desktopstate.Event) {
	sessionKey := desktopSessionStorageKeyForID(c.state, sessionID, event.AgentID)
	if c.historyStaging == nil {
		c.historyStaging = make(map[string][]desktopstate.Event)
	}
	if c.historyStagingBytes == nil {
		c.historyStagingBytes = make(map[string]int)
	}
	staged := c.historyStaging[sessionKey]
	event, eventTruncated, keep := boundSessionEvent(event, maxHistoryStagingBytes)
	if eventTruncated {
		if c.historyStagingTruncated == nil {
			c.historyStagingTruncated = make(map[string]bool)
		}
		c.historyStagingTruncated[sessionKey] = true
	}
	if !keep {
		return
	}
	size := historyEventSize(event)
	c.historyStaging[sessionKey] = append(staged, event)
	c.historyStagingBytes[sessionKey] += size
	if c.historyStagingBytes[sessionKey] <= maxHistoryStagingBytes && len(c.historyStaging[sessionKey]) <= maxHistoryStagingEvents {
		return
	}
	staged = c.historyStaging[sessionKey]
	drop := 0
	bytes := c.historyStagingBytes[sessionKey]
	for bytes > stagingTrimTargetBytes || len(staged)-drop > stagingTrimTargetEvents {
		bytes -= historyEventSize(staged[drop])
		staged[drop] = desktopstate.Event{}
		drop++
	}
	if drop > 0 {
		copy(staged, staged[drop:])
		for i := len(staged) - drop; i < len(staged); i++ {
			staged[i] = desktopstate.Event{}
		}
		c.historyStaging[sessionKey] = staged[:len(staged)-drop]
	}
	c.historyStagingBytes[sessionKey] = bytes
	c.historyStagingTruncated[sessionKey] = true
}

func historyEventSize(event desktopstate.Event) int {
	return historyStagingEventOverhead + len(event.SessionID) + len(event.Item.ID) + len(event.Item.Title) +
		len(event.Item.Status) + len(event.Item.Text) + len(event.Subagent.ID) + len(event.Subagent.Profile) +
		len(event.Subagent.Task) + len(event.Subagent.Summary) + len(event.Subagent.Status)
}

func boundSessionEvent(event desktopstate.Event, maxBytes int) (desktopstate.Event, bool, bool) {
	limit := maxBytes - timelineItemOverhead
	if event.Kind == desktopstate.EventSubagentUpserted {
		if len(event.Subagent.ID) > 256 {
			return desktopstate.Event{}, true, false
		}
		truncated := false
		for _, field := range []*string{&event.Subagent.ID, &event.Subagent.Profile, &event.Subagent.Task, &event.Subagent.Status, &event.Subagent.Summary} {
			maxFieldBytes := maxSubagentSummaryBytes
			switch field {
			case &event.Subagent.Profile, &event.Subagent.Status:
				maxFieldBytes = 128
			case &event.Subagent.Task:
				maxFieldBytes = 2048
			}
			if len(*field) > maxFieldBytes {
				*field = strings.Clone((*field)[:maxFieldBytes])
				truncated = true
			}
		}
		return event, truncated, event.Subagent.ID != ""
	}
	metadata := len(event.SessionID) + len(event.Item.ID) + len(event.Item.Title) + len(event.Item.Status) + timelineItemOverhead
	if metadata >= limit {
		return desktopstate.Event{}, true, false
	}
	maxText := limit - metadata
	if len(event.Item.Text) <= maxText {
		return event, false, true
	}
	text := event.Item.Text
	start := len(text) - maxText
	for start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	event.Item.Text = strings.Clone(text[start:])
	return event, true, true
}

func timelineItemSize(item desktopstate.TimelineItem) int {
	return timelineItemOverhead + len(item.ID) + len(item.Title) + len(item.Status) + len(item.Text)
}

func (c *controller) appendMessageChunkLocked(sessionID, kind string, event desktopstate.Event) {
	streamKey := messageStreamKey{agentID: event.AgentID, sessionID: sessionID, kind: kind}
	chunkText := event.Item.Text
	if c.messageStreamBuffers == nil {
		c.messageStreamBuffers = make(map[messageStreamKey]*messageStreamBuffer)
	}
	buffer := c.messageStreamBuffers[streamKey]
	ensureItem := func() {
		found := false
		if session := desktopstateSessionPointer(&c.state, sessionID, event.AgentID); session != nil {
			for _, item := range session.Timeline {
				if item.ID == event.Item.ID && item.Kind == event.Item.Kind {
					found = true
					break
				}
			}
		}
		if !found {
			event.Item.Text = ""
			c.applyTimelineEventLocked(event)
		}
	}
	if buffer == nil {
		buffer = &messageStreamBuffer{agentID: event.AgentID, sessionID: sessionID, itemID: event.Item.ID, kind: event.Item.Kind, index: -1}
		c.messageStreamBuffers[streamKey] = buffer
		ensureItem()
	} else if buffer.itemID != event.Item.ID {
		// A new message on the same kind stream: finalize the previous
		// item's buffered text before buffering this message's chunks, so
		// back-to-back messages never merge into one item.
		c.flushMessageStreamLocked(buffer)
		buffer.itemID = event.Item.ID
		buffer.kind = event.Item.Kind
		buffer.index = -1
		if buffer.text.Cap() > messageStreamRetainCapBytes {
			buffer.text = strings.Builder{}
		} else {
			buffer.text.Reset()
		}
		buffer.truncated = false
		ensureItem()
	}
	buffer.append(chunkText)
	if buffer.timer == nil {
		buffer.timer = time.AfterFunc(messageStreamFlushInterval, func() {
			c.flushMessageStream(streamKey, buffer)
		})
	}
}

func (buffer *messageStreamBuffer) append(text string) {
	if text == "" {
		return
	}
	if buffer.text.Len()+len(text) <= maxMessageStreamBytes {
		buffer.text.WriteString(text)
		return
	}
	if len(text) >= messageStreamTrimTarget {
		retained := suffixBytes(text, messageStreamTrimTarget)
		buffer.text = strings.Builder{}
		buffer.text.Grow(len(retained))
		buffer.text.WriteString(retained)
	} else {
		keepFromCurrent := messageStreamTrimTarget - len(text)
		tail := strings.Clone(suffixBytes(buffer.text.String(), keepFromCurrent))
		buffer.text = strings.Builder{}
		buffer.text.Grow(len(tail) + len(text))
		buffer.text.WriteString(tail)
		buffer.text.WriteString(text)
	}
	buffer.truncated = true
}

func (c *controller) flushMessageStream(streamKey messageStreamKey, expected *messageStreamBuffer) {
	if c.ctx != nil && c.ctx.Err() != nil {
		return
	}
	c.mu.Lock()
	if c.messageStreamBuffers[streamKey] != expected {
		c.mu.Unlock()
		return
	}
	expected.timer = nil
	if c.flushMessageStreamLocked(expected) {
		c.revision++
		c.timelineRevision++
		// Snapshot lazily advances the cache when the UI next paints. Doing
		// no eager copy here batches multiple flushes between frames into one
		// timeline snapshot update (and does no work while hidden).
		c.mu.Unlock()
		c.notify()
		return
	}
	c.mu.Unlock()
}

func (c *controller) flushMessageStreamLocked(buffer *messageStreamBuffer) bool {
	session := desktopstateSessionPointer(&c.state, buffer.sessionID, buffer.agentID)
	if session == nil {
		return false
	}
	sessionKey := desktopSessionStorageKey(c.state, session.Ref())
	index := timelineItemIndex(session, buffer)
	if index < 0 {
		return false
	}
	item := &session.Timeline[index]
	next := buffer.text.String()
	changed := item.Text != next
	grown := 0
	if changed {
		if c.timelineBytes == nil {
			c.timelineBytes = make(map[string]int)
		}
		if _, ok := c.timelineBytes[sessionKey]; !ok {
			c.timelineBytes[sessionKey] = timelineSize(session.Timeline)
		}
		grown = len(next) - len(item.Text)
		c.timelineBytes[sessionKey] += grown
		item.Text = next
	}
	if buffer.truncated && !session.HistoryTruncated {
		session.HistoryTruncated = true
		changed = true
	}
	if !item.Streaming {
		item.Streaming = true
		changed = true
	}
	if changed {
		item.Rev = c.nextItemRev()
		if grown > 4096 || c.timelineBytes[sessionKey] > maxSessionTimelineBytes || len(session.Timeline) > maxSessionTimelineItems {
			c.pruneSessionTimelineTrustedLocked(session)
		}
	}
	return changed
}

// timelineItemIndex returns the current position of a stream buffer's item in
// the session timeline. It trusts the buffer's cached index and repairs it when
// the timeline shifted (for example after retention pruning), so a per-frame
// stream flush never has to rescan the full timeline.
func timelineItemIndex(session *desktopstate.SessionState, buffer *messageStreamBuffer) int {
	if buffer.index >= 0 && buffer.index < len(session.Timeline) {
		if item := session.Timeline[buffer.index]; item.ID == buffer.itemID && item.Kind == buffer.kind {
			return buffer.index
		}
	}
	for index := range session.Timeline {
		if item := session.Timeline[index]; item.ID == buffer.itemID && item.Kind == buffer.kind {
			buffer.index = index
			return index
		}
	}
	buffer.index = -1
	return -1
}

func (c *controller) flushMessageStreamsLocked(sessionID string, agentIDs ...string) {
	for streamKey, buffer := range c.messageStreamBuffers {
		if streamKey.sessionID != sessionID || len(agentIDs) > 0 && agentIDs[0] != "" && streamKey.agentID != agentIDs[0] {
			continue
		}
		if buffer.timer != nil {
			buffer.timer.Stop()
			buffer.timer = nil
		}
		c.flushMessageStreamLocked(buffer)
	}
}

func coalesceStagedMessageChunks(events []desktopstate.Event) []desktopstate.Event {
	type messageAccumulator struct {
		index int
		text  strings.Builder
	}
	accumulators := make(map[string]*messageAccumulator)
	coalesced := make([]desktopstate.Event, 0, len(events))
	for _, event := range events {
		item := event.Item
		if (event.Kind == desktopstate.EventTimelineAppended || event.Kind == desktopstate.EventTimelineUpserted) &&
			(item.Kind == desktopstate.TimelineUser || item.Kind == desktopstate.TimelineAssistant) && item.ID != "" {
			key := string(item.Kind) + "\x00" + item.ID
			accumulator := accumulators[key]
			if accumulator == nil {
				event.Item.Text = ""
				event.Item.Streaming = false
				accumulator = &messageAccumulator{index: len(coalesced)}
				accumulators[key] = accumulator
				coalesced = append(coalesced, event)
			}
			accumulator.text.WriteString(item.Text)
			continue
		}
		coalesced = append(coalesced, event)
	}
	for _, accumulator := range accumulators {
		coalesced[accumulator.index].Item.Text = accumulator.text.String()
	}
	return coalesced
}

func (c *controller) applyTimelineEventLocked(event desktopstate.Event) {
	session := desktopstateSessionPointer(&c.state, event.SessionID, event.AgentID)
	if session == nil {
		return
	}
	sessionKey := desktopSessionStorageKey(c.state, session.Ref())
	bounded, truncated, keep := boundSessionEvent(event, maxSessionTimelineBytes)
	if truncated {
		session.HistoryTruncated = true
	}
	if !keep {
		return
	}
	event = bounded
	if event.Kind == desktopstate.EventSubagentUpserted {
		desktopstate.Apply(&c.state, event)
		if session := desktopstateSessionPointer(&c.state, event.SessionID, event.AgentID); session != nil && len(session.Subagents) > maxSessionSubagents {
			drop := len(session.Subagents) - maxSessionSubagents*3/4
			for index := 0; index < drop; index++ {
				session.Subagents[index] = desktopstate.SubagentState{}
			}
			session.Subagents = append([]desktopstate.SubagentState(nil), session.Subagents[drop:]...)
			session.HistoryTruncated = true
		}
		return
	}
	if c.timelineBytes == nil {
		c.timelineBytes = make(map[string]int)
	}
	if _, ok := c.timelineBytes[sessionKey]; !ok {
		c.timelineBytes[sessionKey] = timelineSize(session.Timeline)
	}
	var delta int
	switch event.Kind {
	case desktopstate.EventTimelineAppended:
		event.Item.Rev = c.nextItemRev()
		session.Timeline = append(session.Timeline, event.Item)
		delta = timelineItemSize(event.Item)
	case desktopstate.EventTimelineUpserted:
		delta = c.upsertTimelineItemLocked(session, event.Item)
	default:
		return
	}
	c.timelineBytes[sessionKey] += delta
	c.pruneSessionTimelineTrustedLocked(session)
}

// upsertTimelineItemLocked merges a timeline item into its existing slot or
// appends it, returning the change in retained size. Unlike a reducer round trip
// it locates, merges, and measures the item in a single pass, and it searches
// the retained tail where streamed and tool items live so a tool-call update is
// usually O(1) instead of rescanning the whole timeline twice.
func (c *controller) upsertTimelineItemLocked(session *desktopstate.SessionState, item desktopstate.TimelineItem) int {
	if item.ID != "" {
		for index := len(session.Timeline) - 1; index >= 0; index-- {
			previous := session.Timeline[index]
			if previous.ID != item.ID || previous.Kind != item.Kind {
				continue
			}
			merged := desktopstate.MergeTimelineItem(previous, item)
			merged.Rev = c.nextItemRev()
			session.Timeline[index] = merged
			return timelineItemSize(merged) - timelineItemSize(previous)
		}
	}
	item.Rev = c.nextItemRev()
	session.Timeline = append(session.Timeline, item)
	return timelineItemSize(item)
}

// nextItemRev mints a fresh TimelineItem revision. Caller must hold c.mu.
func (c *controller) nextItemRev() uint64 {
	c.timelineRevCounter++
	return c.timelineRevCounter
}

func (c *controller) applyStagedHistoryEventsLocked(sessionID string, events []desktopstate.Event, agentIDs ...string) {
	agentID := c.state.ActiveAgentID
	if len(agentIDs) > 0 {
		agentID = agentIDs[0]
	}
	session := desktopstateSessionPointer(&c.state, sessionID, agentID)
	if session == nil {
		return
	}
	sessionKey := desktopSessionStorageKey(c.state, session.Ref())
	if c.timelineBytes == nil {
		c.timelineBytes = make(map[string]int)
	}
	if _, ok := c.timelineBytes[sessionKey]; !ok {
		c.timelineBytes[sessionKey] = timelineSize(session.Timeline)
	}

	appendCount := 0
	for _, event := range events {
		if event.SessionID == sessionID && (event.AgentID == "" || event.AgentID == session.AgentID) && event.Kind == desktopstate.EventTimelineAppended {
			appendCount++
		}
	}
	session.Timeline = slices.Grow(session.Timeline, appendCount)

	for _, event := range events {
		if event.SessionID != sessionID || event.AgentID != "" && event.AgentID != session.AgentID {
			continue
		}
		if event.AgentID == "" {
			event.AgentID = session.AgentID
		}
		if event.Kind != desktopstate.EventTimelineAppended {
			c.applyTimelineEventLocked(event)
			continue
		}
		bounded, truncated, keep := boundSessionEvent(event, maxSessionTimelineBytes)
		if truncated {
			session.HistoryTruncated = true
		}
		if !keep {
			continue
		}
		bounded.Item.Rev = c.nextItemRev()
		session.Timeline = append(session.Timeline, bounded.Item)
		c.timelineBytes[sessionKey] += timelineItemSize(bounded.Item)
	}
	// Trim once after the batch rather than rescanning the retained timeline for
	// every appended event, which kept bulk history application quadratic.
	c.pruneSessionTimelineTrustedLocked(session)
}

func timelineSize(items []desktopstate.TimelineItem) int {
	bytes := 0
	for _, item := range items {
		bytes += timelineItemSize(item)
	}
	return bytes
}

// pruneSessionTimelineTrustedLocked trims the session timeline using the
// incrementally maintained byte counter instead of rescanning every retained
// item. Callers guarantee c.timelineBytes[sessionID] reflects the current
// timeline size, which keeps bulk history application linear rather than
// quadratic in the retained item count.
func (c *controller) pruneSessionTimelineTrustedLocked(session *desktopstate.SessionState) {
	sessionKey := desktopSessionStorageKey(c.state, session.Ref())
	if c.timelineBytes[sessionKey] <= maxSessionTimelineBytes && len(session.Timeline) <= maxSessionTimelineItems {
		return
	}
	bytes := c.timelineBytes[sessionKey]
	drop := 0
	for drop < len(session.Timeline) && (bytes > timelineTrimTargetBytes || len(session.Timeline)-drop > timelineTrimTargetItems) {
		if len(session.Timeline)-drop == 1 && bytes > timelineTrimTargetBytes {
			item := &session.Timeline[drop]
			metadata := timelineItemSize(*item) - len(item.Text)
			maxText := timelineTrimTargetBytes - metadata
			if maxText > 0 && len(item.Text) > maxText {
				tail := suffixBytes(item.Text, maxText)
				bytes -= len(item.Text) - len(tail)
				item.Text = tail
				item.Rev = c.nextItemRev()
				break
			}
		}
		bytes -= timelineItemSize(session.Timeline[drop])
		session.Timeline[drop] = desktopstate.TimelineItem{}
		drop++
	}
	if drop > 0 {
		remaining := append([]desktopstate.TimelineItem(nil), session.Timeline[drop:]...)
		session.Timeline = remaining
	} else if bytes <= maxSessionTimelineBytes && len(session.Timeline) <= maxSessionTimelineItems {
		c.timelineBytes[sessionKey] = bytes
		return
	}
	session.HistoryTruncated = true
	c.timelineBytes[sessionKey] = bytes
}

func retainedTimelineBytes(items []desktopstate.TimelineItem) int {
	return timelineSize(items)
}

func desktopstateSessionPointer(state *desktopstate.State, sessionID string, agentIDs ...string) *desktopstate.SessionState {
	for index := range state.Sessions {
		if state.Sessions[index].ID == sessionID && (len(agentIDs) == 0 || agentIDs[0] == "" || state.Sessions[index].AgentID == agentIDs[0]) {
			return &state.Sessions[index]
		}
	}
	return nil
}

func desktopSessionStorageKey(state desktopstate.State, ref desktopstate.SessionRef) string {
	count := 0
	for _, session := range state.Sessions {
		if session.ID == ref.SessionID {
			count++
		}
	}
	if count < 2 || ref.AgentID == "" {
		return ref.SessionID
	}
	return SessionRefStorageKey(ref)
}

func desktopSessionStorageKeyForID(state desktopstate.State, sessionID, agentID string) string {
	if session, ok := SessionByID(state, sessionID, agentID); ok {
		return desktopSessionStorageKey(state, session.Ref())
	}
	return sessionID
}

func hasLiveSessionRef(state desktopstate.State, agentID, sessionID string) bool {
	_, ok := SessionByID(state, sessionID, agentID)
	return ok
}

func suffixBytes(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}
	start := len(text) - maxBytes
	for start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	return strings.Clone(text[start:])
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

// maxSubagentSteps bounds the per-child progress list projected under a
// subagent. Bounded step history keeps long child runs from growing snapshots
// without limit.
const maxSubagentSteps = 64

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
		return desktopstate.Event{
			Kind:      desktopstate.EventSubagentUpserted,
			AgentID:   update.AgentID,
			SessionID: update.SessionID,
			Subagent: desktopstate.SubagentState{
				ID:      agentID,
				Profile: strings.ToLower(strings.TrimSpace(profile)),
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
				if historical, ok := coreconv.ParseHistoricalToolResult(update.Text); ok {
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
			var path, newText string
			_ = json.Unmarshal(item["path"], &path)
			_ = json.Unmarshal(item["newText"], &newText)
			if path != "" || newText != "" {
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
	return strings.Join(parts, "\n")
}

func rawOutputText(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var compact bytes.Buffer
	if json.Compact(&compact, trimmed) != nil {
		return ""
	}
	text := compact.String()
	const maxRawOutputText = 4096
	if len(text) > maxRawOutputText {
		text = text[:maxRawOutputText]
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

func (c *controller) loadSessionHistory(sessionID string) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	c.mu.Lock()
	agentID := c.state.ActiveAgentID
	session, ok := SessionByID(c.state, sessionID, agentID)
	if !ok {
		c.mu.Unlock()
		return
	}
	agentID = session.AgentID
	storageKey := desktopSessionStorageKey(c.state, session.Ref())
	if state := c.histories[storageKey]; state == HistoryStateLoading || state == HistoryStateLoaded {
		c.mu.Unlock()
		return
	}
	stateSnapshot := desktopstate.State{
		ActiveProjectID: c.state.ActiveProjectID,
		Projects:        cloneProjectStates(c.state.Projects),
	}
	c.mu.Unlock()

	workspace := findWorkspaceForSession(stateSnapshot, session)

	c.mu.Lock()
	// Resolving the workspace performs filesystem I/O; another selection or
	// refresh may have changed the session while the lock was released.
	session, ok = SessionByID(c.state, sessionID, agentID)
	if !ok {
		c.mu.Unlock()
		return
	}
	agentID = session.AgentID
	storageKey = desktopSessionStorageKey(c.state, session.Ref())
	if state := c.histories[storageKey]; state == HistoryStateLoading || state == HistoryStateLoaded {
		c.mu.Unlock()
		return
	}
	if workspace != "" {
		if sess := desktopstateSessionPointer(&c.state, sessionID, agentID); sess != nil && sess.Workspace == "" {
			sess.Workspace = workspace
		}
	}
	client, agentID := c.clientForSession(sessionID, agentID)
	if client == nil || !c.agentConnectedLocked(agentID, client) {
		c.mu.Unlock()
		return
	}
	callCtx, cancel := context.WithTimeout(c.context(), historyLoadTimeout)
	request := &sessionHistoryLoad{agentID: agentID, sessionID: sessionID, storageKey: storageKey, cancel: cancel}
	if c.historyLoads == nil {
		c.historyLoads = make(map[string]*sessionHistoryLoad)
	}
	c.historyLoads[storageKey] = request
	c.histories[storageKey] = HistoryStateLoading
	c.historyStaging[storageKey] = nil
	session.HistoryTruncated = false
	if c.timelineBytes == nil {
		c.timelineBytes = make(map[string]int)
	}
	c.timelineBytes[storageKey] = timelineSize(session.Timeline)
	if c.historyStagingBytes == nil {
		c.historyStagingBytes = make(map[string]int)
	}
	c.historyStagingBytes[storageKey] = 0
	delete(c.historyStagingTruncated, storageKey)
	c.clearMessageStreamsLocked(sessionID)
	additionalDirectories := c.additionalDirectoriesForAgentLocked(agentID, session.AdditionalDirectories)
	c.revision++
	c.mu.Unlock()
	c.notify()
	if workspace == "" {
		additionalDirectories = nil
	}
	var folderMeta []map[string]any
	if workspace != "" {
		c.mu.RLock()
		if proj, ok := projectByID(c.state, session.ProjectID); ok {
			folderMeta = folderAccessMeta(proj, workspace, additionalDirectories)
		}
		c.mu.RUnlock()
	}
	params := c.sessionHistoryLoadParams(sessionID, workspace, additionalDirectories)
	if len(folderMeta) > 0 {
		meta, _ := params["_meta"].(map[string]any)
		protonMeta, _ := meta["protonman"].(map[string]any)
		if protonMeta == nil {
			protonMeta = map[string]any{}
		}
		protonMeta["folders"] = folderMeta
		if meta == nil {
			meta = map[string]any{}
		}
		meta["protonman"] = protonMeta
		params["_meta"] = meta
	}

	c.spawn(func() {
		unlock, acquired := c.lockAgentSessionContext(callCtx)
		if !acquired {
			c.finishSessionHistoryLoadRequest(client, sessionID, request, callCtx.Err(), nil, nil, nil)
			return
		}
		defer unlock()
		c.mu.Lock()
		currentRequest := c.historyLoads[request.storageKey] == request
		activeSession := isSessionActive(c.state, sessionID, agentID)
		c.mu.Unlock()
		if !currentRequest {
			return
		}
		if !activeSession {
			c.finishSessionHistoryLoadRequest(client, sessionID, request, context.Canceled, nil, nil, nil)
			return
		}
		var loadResult struct {
			Modes         *acpModeState     `json:"modes,omitempty"`
			ConfigOptions []acpConfigOption `json:"configOptions,omitempty"`
			Models        *acpModelsResult  `json:"models,omitempty"`
			Meta          json.RawMessage   `json:"_meta,omitempty"`
		}
		request.startedAt = time.Now()
		c.mu.RLock()
		supportsLoad := c.supportsLoadSessionForAgentLocked(agentID)
		c.mu.RUnlock()
		if !supportsLoad {
			c.finishSessionHistoryLoadRequest(client, sessionID, request, nil, loadResult.ConfigOptions, loadResult.Models, nil)
			return
		}
		err := client.Call(callCtx, "session/load", params, &loadResult)
		request.serverMeta = loadResult.Meta
		if isACPMethodNotFound(err) {
			err = nil
		}
		c.finishSessionHistoryLoadRequest(client, sessionID, request, err, loadResult.ConfigOptions, loadResult.Models, loadResult.Modes)
	})
}

func (c *controller) sessionHistoryLoadParams(sessionID, workspace string, additionalDirectories []string) map[string]any {
	params := c.mcpSessionParams(sessionID, workspace, additionalDirectories)
	// refreshSessionRuntime fetches the catalog in the background after history loads.
	params["_meta"] = map[string]any{
		"protonman": map[string]any{"deferModelDiscovery": true},
	}
	return params
}

func (c *controller) finishSessionHistoryLoad(client *acpclient.Client, sessionID string, loadErr error) {
	c.finishSessionHistoryLoadRequest(client, sessionID, nil, loadErr, nil, nil, nil)
}

func (c *controller) finishSessionHistoryLoadRequest(client *acpclient.Client, sessionID string, request *sessionHistoryLoad, loadErr error, configOptions []acpConfigOption, modelsResult *acpModelsResult, modes *acpModeState) {
	c.mu.Lock()
	agentID := c.state.ActiveAgentID
	storageKey := desktopSessionStorageKeyForID(c.state, sessionID, agentID)
	if request != nil {
		agentID = request.agentID
		storageKey = request.storageKey
		if c.historyLoads[storageKey] != request {
			c.mu.Unlock()
			return
		}
		delete(c.historyLoads, storageKey)
		request.cancel()
	}
	current, resolvedAgentID := c.clientForSession(sessionID)
	if resolvedAgentID != "" {
		agentID = resolvedAgentID
	}
	currentClient := current != nil && current == client
	if !currentClient {
		loadErr = errSessionHistoryClientChanged
	}
	staged := c.historyStaging[storageKey]
	truncated := c.historyStagingTruncated[storageKey]
	delete(c.historyStaging, storageKey)
	delete(c.historyStagingBytes, storageKey)
	delete(c.historyStagingTruncated, storageKey)
	c.clearMessageStreamsLocked(sessionID)
	active := isSessionActive(c.state, sessionID, agentID)
	applyStaged := loadErr == nil && active
	if applyStaged {
		if session := desktopstateSessionPointer(&c.state, sessionID, agentID); session != nil {
			session.HistoryTruncated = session.HistoryTruncated || truncated
			applySessionSetupLocked(c, session, configOptions, modelsResult, modes)
		}
	}
	c.mu.Unlock()
	if applyStaged {
		coalesced := coalesceStagedMessageChunks(staged)
		c.mu.Lock()
		if currentClient && loadErr == nil && isSessionActive(c.state, sessionID, agentID) {
			c.applyStagedHistoryEventsLocked(sessionID, coalesced, agentID)
			c.clearMessageStreamsLocked(sessionID)
		}
		c.mu.Unlock()
	}
	c.mu.Lock()
	active = isSessionActive(c.state, sessionID, agentID)
	if loadErr == nil && active {
		if session := desktopstateSessionPointer(&c.state, sessionID, agentID); session != nil {
			session.HistoryTruncated = session.HistoryTruncated || truncated
			if !applyStaged {
				applySessionSetupLocked(c, session, configOptions, modelsResult, modes)
			}
		}
		c.histories[storageKey] = HistoryStateLoaded
		if truncated {
			c.status = "Connected · recent session history loaded"
		} else {
			c.status = "Connected · session history loaded"
		}
	} else if loadErr == nil || errors.Is(loadErr, context.Canceled) {
		c.histories[storageKey] = HistoryStateUnloaded
	} else {
		c.histories[storageKey] = HistoryStateUnloaded
		if active {
			c.status = "Session history failed · " + compactError(loadErr)
		}
	}
	c.revision++
	c.mu.Unlock()
	c.notify()
	logSessionLoadTiming(sessionID, request, loadErr)
	c.mu.RLock()
	stillActive := isSessionActive(c.state, sessionID, agentID)
	c.mu.RUnlock()
	if currentClient && loadErr == nil && stillActive {
		c.refreshSessionContextFrom(client, sessionID, false, agentID)
		c.refreshSessionMemoryFrom(client, sessionID, false, agentID)
		c.refreshSessionRuntime(sessionID, false, agentID)
		c.refreshSessionSkillsFrom(client, sessionID, false, agentID)
	}
}

func (c *controller) resumeKnownSessions(client *acpclient.Client) {
	if !c.supportsSessionResume() {
		return
	}
	c.mu.RLock()
	sessions := append([]desktopstate.SessionState(nil), c.state.Sessions...)
	activeSessionID := c.state.ActiveSessionID
	stateSnapshot := desktopstate.State{
		ActiveProjectID: c.state.ActiveProjectID,
		Projects:        cloneProjectStates(c.state.Projects),
	}
	c.mu.RUnlock()
	defaultWorkspace, _ := resolveSessionWorkspace(workspaceCandidates(stateSnapshot, stateSnapshot.ActiveProjectID))
	for _, session := range sessions {
		if c.ctx.Err() != nil {
			return
		}
		// Only the active session needs its runtime restored up front:
		// resume makes the session resident (full history in server memory)
		// and every other session's runtime is re-read on selection via
		// session/load. Resuming all sessions at startup made the server
		// retain every session in the workspace indefinitely.
		if session.ID != activeSessionID {
			continue
		}
		// An in-flight session/load already makes the session resident and
		// replays its history; sending session/resume here would wait on the
		// same session lane and duplicate the load work.
		c.mu.RLock()
		historyLoading := c.historyLoads[desktopSessionStorageKey(c.state, session.Ref())] != nil
		c.mu.RUnlock()
		if historyLoading {
			continue
		}
		workspace := strings.TrimSpace(session.Workspace)
		if workspace == "" && defaultWorkspace != "" {
			wsKey := sessionWorkspaceKey(defaultWorkspace)
			sessKey := sessionWorkspaceKeyFromSession(session)
			if sessKey == "" || sessKey == wsKey || sessKey == "workspace:"+defaultWorkspace {
				workspace = defaultWorkspace
				c.mu.Lock()
				if sess := desktopstateSessionPointer(&c.state, session.ID); sess != nil && sess.Workspace == "" {
					sess.Workspace = defaultWorkspace
				}
				c.mu.Unlock()
			}
		}
		if session.ID == "" || workspace == "" || (session.AgentID != "" && session.AgentID != ProtonmanAgentID) {
			continue
		}
		if sessKey := sessionWorkspaceKeyFromSession(session); sessKey != "" {
			if sessionWorkspaceKey(workspace) != sessKey {
				continue
			}
		}
		additionalDirectories := c.additionalDirectories(session.AdditionalDirectories)
		params := c.mcpSessionParams(session.ID, workspace, additionalDirectories)
		unlock, acquired := c.lockAgentSessionContext(c.context())
		if !acquired {
			return
		}
		callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
		var resumeResult struct {
			Modes         *acpModeState     `json:"modes,omitempty"`
			ConfigOptions []acpConfigOption `json:"configOptions"`
			Models        *acpModelsResult  `json:"models,omitempty"`
		}
		var err error
		if c.supportsSessionResume() {
			err = client.Call(callCtx, "session/resume", params, &resumeResult)
		} else {
			err = &acpclient.RPCError{Code: -32601, Message: "session/resume is not supported"}
		}
		cancel()
		unlock()
		if err != nil && !isACPMethodNotFound(err) && c.context().Err() == nil {
			if session.ID == activeSessionID {
				c.setStatus("Session resume failed · " + compactError(err))
			}
		} else if err == nil {
			c.mu.Lock()
			if sess := desktopstateSessionPointer(&c.state, session.ID); sess != nil {
				if applySessionSetupLocked(c, sess, resumeResult.ConfigOptions, resumeResult.Models, resumeResult.Modes) {
					c.revision++
				}
			}
			c.mu.Unlock()
			c.notify()
		}
	}
}

// expandedPromptBlocked reports why a prompt cannot be sent right now. An empty
// reason means the prompt is sendable.
func expandedPromptBlocked(ok bool, connected bool, busy bool, historyLoading bool, workspace string) string {
	switch {
	case !ok:
		return "no session is selected"
	case !connected:
		return "reconnect to the ACP runtime before sending"
	case busy:
		return "wait for the active turn to finish or stop it first"
	case historyLoading:
		return "wait for session history to finish loading"
	case workspace == "":
		return "choose an existing workspace directory first"
	default:
		return ""
	}
}

// cancelPendingQuestionsForNewMessageLocked declines every open question for
// the session so a newly sent prompt can supersede the questionnaire. The
// question goroutines finish their own cleanup after receiving the response.
func (c *controller) cancelPendingQuestionsForNewMessageLocked(sessionID, agentID, reason string) bool {
	cancelled := false
	for _, question := range c.state.QuestionInbox {
		if question.SessionID != sessionID {
			continue
		}
		if agentID != "" && question.AgentID != "" && question.AgentID != agentID {
			continue
		}
		waiter := c.questionWait[question.RequestID]
		if waiter == nil {
			continue
		}
		select {
		case waiter <- desktopstate.QuestionResponse{Status: "declined", Answer: reason}:
			cancelled = true
		default:
		}
	}
	return cancelled
}

func (c *controller) SendExpandedPrompt(prompt ExpandedPrompt) string {
	text := strings.TrimSpace(prompt.DisplayText)
	if text == "" {
		return ""
	}
	mcpServers := c.mcpServersPayload()
	c.mu.Lock()
	sessionID := c.state.ActiveSessionID
	agentID := c.state.ActiveAgentID
	session, ok := SessionByID(c.state, sessionID, agentID)
	workspace := strings.TrimSpace(session.Workspace)
	if ok && workspace == "" {
		candidates := workspaceCandidates(c.state, c.state.ActiveProjectID)
		c.mu.Unlock()
		resolved, err := resolveSessionWorkspace(candidates)
		c.mu.Lock()
		// Resolving the workspace performs filesystem I/O; the selection may
		// have moved while the lock was released.
		if c.state.ActiveSessionID != sessionID || c.state.ActiveAgentID != agentID {
			c.mu.Unlock()
			return "the active session changed while resolving the workspace"
		}
		session, ok = SessionByID(c.state, sessionID, agentID)
		if ok && err == nil && workspaceMatchesSession(session, resolved) {
			workspace = resolved
			session.Workspace = resolved
			if current := desktopstateSessionPointer(&c.state, sessionID, agentID); current != nil && strings.TrimSpace(current.Workspace) == "" {
				current.Workspace = resolved
			}
		}
	}
	// Keep the spawned prompt bound to the resolved workspace; session/resume
	// takes its cwd from this snapshot.
	session.Workspace = workspace
	client, agentID := c.clientForSession(sessionID, c.state.ActiveAgentID)
	storageKey := desktopSessionStorageKey(c.state, session.Ref())
	connected := c.agentConnectedLocked(agentID, client)
	busy := ok && SessionBusy(session.Status)
	historyLoading := c.histories[storageKey] == HistoryStateLoading
	if ok && busy && session.Status == desktopstate.TaskWaitingUser && client != nil && connected && !historyLoading && workspace != "" {
		if c.cancelPendingQuestionsForNewMessageLocked(sessionID, agentID, "User sent a new message") {
			busy = false
		}
	}
	if !ok || client == nil || !connected || busy || historyLoading || workspace == "" {
		reason := "the ACP runtime is unavailable"
		if client == nil {
			reason = "the ACP runtime is unavailable"
		} else if blocked := expandedPromptBlocked(ok, connected, busy, historyLoading, workspace); blocked != "" {
			reason = blocked
		}
		c.status = "Prompt not sent · " + reason
		c.revision++
		c.mu.Unlock()
		c.notify()
		return reason
	}
	c.clearMessageStreamsLocked(sessionID)
	if current := desktopstateSessionPointer(&c.state, sessionID, agentID); current != nil {
		current.LastActivityAt = time.Now().UTC()
	}
	desktopstate.Apply(&c.state, desktopstate.Event{Kind: desktopstate.EventPromptStarted, AgentID: agentID, SessionID: sessionID})
	attachments := append([]desktopstate.AttachmentState(nil), prompt.Attachments...)
	if len(attachments) == 0 && len(prompt.ImagePaths) > 0 {
		attachments = PromptAttachmentsFromPaths(prompt.ImagePaths)
	}
	for index := range attachments {
		if attachments[index].SessionID == "" {
			attachments[index].SessionID = sessionID
		}
	}
	c.applyTimelineEventLocked(desktopstate.Event{
		Kind:      desktopstate.EventTimelineAppended,
		AgentID:   agentID,
		SessionID: sessionID,
		Item: desktopstate.TimelineItem{
			Kind:        desktopstate.TimelineUser,
			ID:          c.nextTimelineIDLocked(sessionID, "prompt"),
			Text:        prompt.DisplayText,
			Attachments: attachments,
		},
	})
	c.status = "Running · " + session.Title
	c.revision++
	c.mu.Unlock()
	c.notify()

	c.spawn(func() { c.runPrompt(client, session, prompt, mcpServers) })
	return ""
}

func (c *controller) runPrompt(client *acpclient.Client, session desktopstate.SessionState, prompt ExpandedPrompt, mcpServers []map[string]any) {
	defer c.lockAgentSession()()
	params := map[string]any{"sessionId": session.ID, "cwd": session.Workspace}
	c.mu.RLock()
	supportsResume := c.supportsSessionResumeForAgentLocked(session.AgentID)
	additionalDirectories := c.additionalDirectoriesForAgentLocked(session.AgentID, session.AdditionalDirectories)
	c.mu.RUnlock()
	if len(additionalDirectories) > 0 {
		params["additionalDirectories"] = additionalDirectories
	}
	if len(mcpServers) > 0 {
		params["mcpServers"] = mcpServers
	}
	var err error
	if supportsResume {
		var resumeResult struct {
			Modes         *acpModeState     `json:"modes,omitempty"`
			ConfigOptions []acpConfigOption `json:"configOptions,omitempty"`
			Models        *acpModelsResult  `json:"models,omitempty"`
		}
		err = client.Call(c.context(), "session/resume", params, &resumeResult)
		if err == nil {
			c.mu.Lock()
			if sess := desktopstateSessionPointer(&c.state, session.ID, session.AgentID); sess != nil {
				if applySessionSetupLocked(c, sess, resumeResult.ConfigOptions, resumeResult.Models, resumeResult.Modes) {
					c.revision++
				}
			}
			c.mu.Unlock()
			c.notify()
		}
	}
	var result struct {
		StopReason string `json:"stopReason"`
	}
	if err == nil {
		c.mu.RLock()
		profile := c.profileForAgentLocked(session.AgentID)
		features := c.featuresForAgentLocked(session.AgentID)
		authMethods := slices.Clone(features.AuthMethods)
		supportsImages := features.SupportsPromptImage
		c.mu.RUnlock()
		promptBlocks := []map[string]any{
			{"type": "text", "text": prompt.TurnPrompt},
		}
		unreadableImages := 0
		unsupportedImages := 0
		if len(prompt.ImagePaths) > 0 && !supportsImages {
			unsupportedImages = len(prompt.ImagePaths)
		} else {
			for _, imgPath := range prompt.ImagePaths {
				imgBytes, readErr := readBoundedPromptImage(imgPath)
				if readErr != nil {
					unreadableImages++
					log.Printf("desktop prompt image unreadable: %s: %v", imgPath, readErr)
					continue
				}
				promptBlocks = append(promptBlocks, map[string]any{
					"type":     "image",
					"mimeType": detectImageMIME(imgPath),
					"data":     base64.StdEncoding.EncodeToString(imgBytes),
				})
			}
		}
		if unsupportedImages > 0 {
			promptBlocks = append(promptBlocks, map[string]any{
				"type": "text",
				"text": fmt.Sprintf("[System note: %d attached image(s) were omitted because this agent does not advertise image prompt support.]", unsupportedImages),
			})
		}
		if unreadableImages > 0 {
			promptBlocks = append(promptBlocks, map[string]any{
				"type": "text",
				"text": fmt.Sprintf("[System note: %d attached image(s) could not be read and were omitted.]", unreadableImages),
			})
		}
		promptParams := map[string]any{
			"sessionId": session.ID,
			"prompt":    promptBlocks,
		}
		err = promptACPWithReauthentication(c.context(), client, profile, authMethods, promptParams, &result, func(methodName string) {
			name := strings.TrimSpace(methodName)
			if name == "" {
				name = "Protonman"
			}
			c.setStatus("Re-authenticating · " + name)
		})
	}

	c.mu.Lock()
	if !c.isCurrentClient(client) {
		c.mu.Unlock()
		return
	}
	c.clearMessageStreamsLocked(session.ID)
	if err != nil {
		promptFailure := describePromptFailure(err)
		desktopstate.Apply(&c.state, desktopstate.Event{Kind: desktopstate.EventPromptFailed, AgentID: session.AgentID, SessionID: session.ID})
		c.applyTimelineEventLocked(desktopstate.Event{
			Kind:      desktopstate.EventTimelineAppended,
			AgentID:   session.AgentID,
			SessionID: session.ID,
			Item: desktopstate.TimelineItem{
				Kind:   desktopstate.TimelineStatus,
				ID:     c.nextTimelineIDLocked(session.ID, "error"),
				Title:  promptFailure.Title,
				Text:   promptFailure.Text,
				Status: promptFailure.Status,
			},
		})
		c.status = promptFailure.StatusLine
	} else {
		desktopstate.Apply(&c.state, desktopstate.Event{Kind: desktopstate.EventPromptCompleted, AgentID: session.AgentID, SessionID: session.ID})
		stopReason := strings.TrimSpace(result.StopReason)
		if stopReason == "" {
			stopReason = "completed"
		}
		c.status = "Connected · " + stopReason
	}
	c.revision++
	c.mu.Unlock()
	c.notify()
	c.refreshSessionContextFrom(client, session.ID, false, session.AgentID)
	c.refreshSessionMemoryFrom(client, session.ID, false, session.AgentID)
	c.refreshSessionRuntime(session.ID, false, session.AgentID)
}

func (c *controller) CancelPrompt() {
	c.mu.RLock()
	sessionID := c.state.ActiveSessionID
	session, ok := SessionByID(c.state, sessionID, c.state.ActiveAgentID)
	client, _ := c.clientForSession(sessionID, c.state.ActiveAgentID)
	c.mu.RUnlock()
	if !ok || client == nil || !SessionBusy(session.Status) {
		return
	}
	c.setStatus("Cancelling…")
	c.spawn(func() {
		callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
		defer cancel()
		if err := client.Notify(callCtx, "session/cancel", map[string]any{"sessionId": sessionID}); err != nil && c.context().Err() == nil {
			c.mu.Lock()
			if c.isCurrentClient(client) {
				c.status = "Cancel failed · " + compactError(err)
				c.revision++
			}
			c.mu.Unlock()
			c.notify()
		}
	})
}

func (c *controller) pruneSessionRuntimeLocked() {
	live := make(map[string]struct{}, len(c.state.Sessions))
	for _, session := range c.state.Sessions {
		live[session.ID] = struct{}{}
		live[SessionRefStorageKey(session.Ref())] = struct{}{}
		live[desktopSessionStorageKey(c.state, session.Ref())] = struct{}{}
	}
	for sessionID := range c.histories {
		if _, ok := live[sessionID]; !ok {
			delete(c.histories, sessionID)
		}
	}
	for sessionID := range c.timelineBytes {
		if _, ok := live[sessionID]; !ok {
			delete(c.timelineBytes, sessionID)
		}
	}
	for sessionID, load := range c.historyLoads {
		if _, ok := live[sessionID]; !ok {
			load.cancel()
			delete(c.historyLoads, sessionID)
		}
	}
	for sessionID := range c.historyStaging {
		if _, ok := live[sessionID]; !ok {
			delete(c.historyStaging, sessionID)
			delete(c.historyStagingBytes, sessionID)
			delete(c.historyStagingTruncated, sessionID)
		}
	}
	for sessionID := range c.historyStagingTruncated {
		if _, ok := live[sessionID]; !ok {
			delete(c.historyStagingTruncated, sessionID)
		}
	}
	for sessionID := range c.historyStagingBytes {
		if _, ok := live[sessionID]; !ok {
			delete(c.historyStagingBytes, sessionID)
		}
	}
	for sessionID := range c.messageSequence {
		if _, ok := live[sessionID]; !ok {
			delete(c.messageSequence, sessionID)
		}
	}
	streamIsLive := func(key messageStreamKey) bool {
		if key.agentID == "" {
			_, ok := live[key.sessionID]
			return ok
		}
		return hasLiveSessionRef(c.state, key.agentID, key.sessionID)
	}
	for streamKey, buffer := range c.messageStreamBuffers {
		if !streamIsLive(streamKey) {
			if buffer != nil && buffer.timer != nil {
				buffer.timer.Stop()
			}
			delete(c.messageStreamBuffers, streamKey)
			delete(c.messageStreams, streamKey)
		}
	}
	for streamKey := range c.messageStreams {
		if !streamIsLive(streamKey) {
			delete(c.messageStreams, streamKey)
		}
	}
	permissions := c.state.PermissionInbox[:0]
	livePermissionRequests := make(map[string]struct{}, len(c.state.PermissionInbox))
	for _, permission := range c.state.PermissionInbox {
		if _, ok := live[permission.SessionID]; ok && (permission.AgentID == "" || hasLiveSessionRef(c.state, permission.AgentID, permission.SessionID)) {
			permissions = append(permissions, permission)
			livePermissionRequests[permission.RequestID] = struct{}{}
		}
	}
	c.state.PermissionInbox = permissions
	for requestID := range c.permissionWait {
		if _, ok := livePermissionRequests[requestID]; !ok {
			select {
			case c.permissionWait[requestID] <- "":
			default:
			}
			delete(c.permissionWait, requestID)
		}
	}
	questions := c.state.QuestionInbox[:0]
	liveQuestionRequests := make(map[string]struct{}, len(c.state.QuestionInbox))
	for _, question := range c.state.QuestionInbox {
		if _, ok := live[question.SessionID]; ok && (question.AgentID == "" || hasLiveSessionRef(c.state, question.AgentID, question.SessionID)) {
			questions = append(questions, question)
			liveQuestionRequests[question.RequestID] = struct{}{}
		}
	}
	c.state.QuestionInbox = questions
	for requestID, waiter := range c.questionWait {
		if _, ok := liveQuestionRequests[requestID]; !ok {
			select {
			case waiter <- desktopstate.QuestionResponse{Status: "declined", Answer: "session ended"}:
			default:
			}
			delete(c.questionWait, requestID)
		}
	}
	for key := range c.rightBarStates {
		if _, ok := live[key]; !ok {
			delete(c.rightBarStates, key)
		}
	}
	for key := range c.terminalActive {
		if _, ok := live[key]; !ok {
			delete(c.terminalActive, key)
		}
	}
	for compactionID, entry := range c.compactionSummaries {
		if _, ok := live[entry.sessionID]; !ok || entry.agentID != "" && !hasLiveSessionRef(c.state, entry.agentID, entry.sessionID) {
			delete(c.compactionSummaries, compactionID)
		}
	}
	for elicitationID, record := range c.pendingElicitations {
		if _, ok := live[record.sessionID]; !ok || record.agentID != "" && !hasLiveSessionRef(c.state, record.agentID, record.sessionID) {
			delete(c.pendingElicitations, elicitationID)
		}
	}
	if _, ok := live[c.runtimeMutation]; !ok {
		c.runtimeMutation = ""
	}
}

// cleanupDeletedSessionRuntimeLocked drops every per-session map entry and
// waiter owned by a deleted session. Caller must hold c.mu.
func (c *controller) cleanupDeletedSessionRuntimeLocked(sessionID, agentID, storageKey string) {
	if load, ok := c.historyLoads[storageKey]; ok {
		load.cancel()
		delete(c.historyLoads, storageKey)
	}
	delete(c.histories, storageKey)
	delete(c.historyStaging, storageKey)
	delete(c.historyStagingBytes, storageKey)
	delete(c.historyStagingTruncated, storageKey)
	delete(c.timelineBytes, storageKey)
	delete(c.rightBarStates, storageKey)
	delete(c.terminalActive, storageKey)
	delete(c.messageSequence, sessionID)
	if storageKey != "" && storageKey != sessionID {
		delete(c.messageSequence, storageKey)
	}
	streamMatches := func(key messageStreamKey) bool {
		if key.sessionID != sessionID {
			return false
		}
		return agentID == "" || key.agentID == "" || key.agentID == agentID
	}
	for streamKey, buffer := range c.messageStreamBuffers {
		if !streamMatches(streamKey) {
			continue
		}
		if buffer != nil && buffer.timer != nil {
			buffer.timer.Stop()
		}
		delete(c.messageStreamBuffers, streamKey)
	}
	for streamKey := range c.messageStreams {
		if streamMatches(streamKey) {
			delete(c.messageStreams, streamKey)
		}
	}
	for compactionID, entry := range c.compactionSummaries {
		if entry.sessionID == sessionID && (agentID == "" || entry.agentID == "" || entry.agentID == agentID) {
			delete(c.compactionSummaries, compactionID)
		}
	}
	for elicitationID, record := range c.pendingElicitations {
		if record.sessionID == sessionID && (agentID == "" || record.agentID == "" || record.agentID == agentID) {
			delete(c.pendingElicitations, elicitationID)
		}
	}
	permissions := c.state.PermissionInbox[:0]
	livePermissionRequests := make(map[string]struct{}, len(c.state.PermissionInbox))
	for _, permission := range c.state.PermissionInbox {
		if permission.SessionID == sessionID && (agentID == "" || permission.AgentID == "" || permission.AgentID == agentID) {
			continue
		}
		permissions = append(permissions, permission)
		livePermissionRequests[permission.RequestID] = struct{}{}
	}
	c.state.PermissionInbox = permissions
	for requestID, waiter := range c.permissionWait {
		if _, live := livePermissionRequests[requestID]; live {
			continue
		}
		select {
		case waiter <- "":
		default:
		}
		delete(c.permissionWait, requestID)
	}
	questions := c.state.QuestionInbox[:0]
	liveQuestionRequests := make(map[string]struct{}, len(c.state.QuestionInbox))
	for _, question := range c.state.QuestionInbox {
		if question.SessionID == sessionID && (agentID == "" || question.AgentID == "" || question.AgentID == agentID) {
			continue
		}
		questions = append(questions, question)
		liveQuestionRequests[question.RequestID] = struct{}{}
	}
	c.state.QuestionInbox = questions
	for requestID, waiter := range c.questionWait {
		if _, live := liveQuestionRequests[requestID]; live {
			continue
		}
		select {
		case waiter <- desktopstate.QuestionResponse{Status: "declined", Answer: "session ended"}:
		default:
		}
		delete(c.questionWait, requestID)
	}
}

// pruneInactiveSessionHistoryLocked keeps the active and immediately previous
// loaded idle transcripts resident. Inactive running sessions must reload because
// their updates are not applied while another session is selected.
func (c *controller) pruneInactiveSessionHistoryLocked(activeSessionID, previousSessionID string, refs ...desktopstate.SessionRef) {
	evictedTimeline := false
	defer func() {
		if evictedTimeline && c.claimFreeOSMemory() {
			// Async: this runs under c.mu during session switches; forcing
			// GC synchronously would stall the switch on the layout path.
			go debug.FreeOSMemory()
		}
	}()
	activeAgentID, previousAgentID := "", ""
	if len(refs) > 0 {
		activeAgentID = refs[0].AgentID
	}
	if len(refs) > 1 {
		previousAgentID = refs[1].AgentID
	}
	for index := range c.state.Sessions {
		session := &c.state.Sessions[index]
		if session.ID == activeSessionID && (activeAgentID == "" || session.AgentID == activeAgentID) {
			continue
		}
		sessionKey := desktopSessionStorageKey(c.state, session.Ref())
		if load := c.historyLoads[sessionKey]; load != nil {
			load.cancel()
			delete(c.historyLoads, sessionKey)
			c.histories[sessionKey] = HistoryStateUnloaded
		}
		delete(c.historyStaging, sessionKey)
		delete(c.historyStagingBytes, sessionKey)
		delete(c.historyStagingTruncated, sessionKey)
		for streamKey := range c.messageStreams {
			if streamKey.sessionID == session.ID && (streamKey.agentID == "" || streamKey.agentID == session.AgentID) {
				if buffer, bufferKey := c.streamBufferForItemLocked(c.messageStreams[streamKey]); buffer != nil {
					if buffer.timer != nil {
						buffer.timer.Stop()
					}
					delete(c.messageStreamBuffers, bufferKey)
				}
				delete(c.messageStreams, streamKey)
			}
		}
		if session.ID == previousSessionID && (previousAgentID == "" || session.AgentID == previousAgentID) && c.histories[sessionKey] == HistoryStateLoaded && !SessionBusy(session.Status) {
			continue
		}
		if session.Timeline != nil {
			evictedTimeline = true
		}
		session.Timeline = nil
		session.HistoryTruncated = false
		session.Subagents = nil
		session.Context = desktopstate.SessionContextState{}
		session.Runtime = desktopstate.RuntimeSettingsState{}
		delete(c.timelineBytes, sessionKey)
		c.histories[sessionKey] = HistoryStateUnloaded
	}
}

func (c *controller) resetTransientSessionStateLocked() {
	for _, session := range c.state.Sessions {
		if session.AgentID != "" && session.AgentID != ProtonmanAgentID {
			continue
		}
		sessionKey := desktopSessionStorageKey(c.state, session.Ref())
		if load := c.historyLoads[sessionKey]; load != nil {
			load.cancel()
			delete(c.historyLoads, sessionKey)
			c.histories[sessionKey] = HistoryStateUnloaded
		}
		if c.histories[sessionKey] == HistoryStateLoading {
			c.histories[sessionKey] = HistoryStateUnloaded
		}
		delete(c.historyStaging, sessionKey)
		delete(c.historyStagingBytes, sessionKey)
		delete(c.historyStagingTruncated, sessionKey)
		c.clearMessageStreamsLocked(session.ID)
		for _, permission := range c.state.PermissionInbox {
			if permission.SessionID != session.ID || permission.AgentID != "" && permission.AgentID != ProtonmanAgentID {
				continue
			}
			if waiter := c.permissionWait[permission.RequestID]; waiter != nil {
				select {
				case waiter <- "":
				default:
				}
			}
			delete(c.permissionWait, permission.RequestID)
		}
		for _, question := range c.state.QuestionInbox {
			if question.SessionID != session.ID || question.AgentID != "" && question.AgentID != ProtonmanAgentID {
				continue
			}
			if waiter := c.questionWait[question.RequestID]; waiter != nil {
				select {
				case waiter <- desktopstate.QuestionResponse{Status: "declined", Answer: "disconnected"}:
				default:
				}
			}
			delete(c.questionWait, question.RequestID)
		}
		if c.runtimeMutation == session.ID || c.runtimeMutation == SessionRefStorageKey(session.Ref()) {
			c.runtimeMutation = ""
		}
	}
}

func (c *controller) nextTimelineIDLocked(sessionID, prefix string) string {
	c.messageSequence[sessionID]++
	return fmt.Sprintf("%s-%d", prefix, c.messageSequence[sessionID])
}

// streamBufferForItemLocked finds the live buffer for a timeline item.
// Buffers are keyed by (agent, session, kind) while messageStreams may carry
// a per-message ID, so key equality is not guaranteed — match on the item the
// buffer is accumulating. Caller must hold c.mu.
func (c *controller) streamBufferForItemLocked(itemID string) (*messageStreamBuffer, messageStreamKey) {
	for key, buffer := range c.messageStreamBuffers {
		if buffer.itemID == itemID {
			return buffer, key
		}
	}
	return nil, messageStreamKey{}
}

func (c *controller) clearMessageStreamsLocked(sessionID string, agentIDs ...string) {
	agentID := ""
	if len(agentIDs) > 0 {
		agentID = agentIDs[0]
	}
	session := desktopstateSessionPointer(&c.state, sessionID, agentID)
	for streamKey := range c.messageStreams {
		if streamKey.sessionID != sessionID || agentID != "" && streamKey.agentID != "" && streamKey.agentID != agentID {
			continue
		}
		itemID := c.messageStreams[streamKey]
		buffer, bufferKey := c.streamBufferForItemLocked(itemID)
		if buffer != nil {
			if buffer.timer != nil {
				buffer.timer.Stop()
				buffer.timer = nil
			}
			c.flushMessageStreamLocked(buffer)
			delete(c.messageStreamBuffers, bufferKey)
		}
		if session != nil {
			index := -1
			if buffer != nil {
				index = timelineItemIndex(session, buffer)
			}
			if index < 0 {
				for candidate := range session.Timeline {
					if session.Timeline[candidate].ID == itemID {
						index = candidate
						break
					}
				}
			}
			if index >= 0 && session.Timeline[index].Streaming {
				session.Timeline[index].Streaming = false
				if !session.Timeline[index].StartedAt.IsZero() && session.Timeline[index].FinishedAt.IsZero() {
					session.Timeline[index].FinishedAt = time.Now().UTC()
				}
				session.Timeline[index].Rev = c.nextItemRev()
			}
		}
		delete(c.messageStreams, streamKey)
	}
}

func sessionIndex(sessions []desktopstate.SessionState, sessionID string, agentIDs ...string) (int, bool) {
	for index := range sessions {
		if sessions[index].ID == sessionID && (len(agentIDs) == 0 || agentIDs[0] == "" || sessions[index].AgentID == agentIDs[0]) {
			return index, true
		}
	}
	return 0, false
}

// SessionByID resolves a session by ID, optionally narrowed to one owning agent.
func SessionByID(state desktopstate.State, sessionID string, agentIDs ...string) (desktopstate.SessionState, bool) {
	wantAgent := ""
	if len(agentIDs) > 0 {
		wantAgent = strings.TrimSpace(agentIDs[0])
	}
	for _, session := range state.Sessions {
		if session.ID != sessionID {
			continue
		}
		if wantAgent == "" || session.AgentID == wantAgent {
			return session, true
		}
		// Legacy/test sessions omit AgentID and belong to the local runtime.
		if session.AgentID == "" && wantAgent == ProtonmanAgentID {
			return session, true
		}
	}
	return desktopstate.SessionState{}, false
}

func isSessionActive(state desktopstate.State, sessionID, agentID string) bool {
	if state.ActiveSessionID != sessionID || sessionID == "" {
		return false
	}
	if state.ActiveAgentID == "" || state.ActiveAgentID == agentID {
		return true
	}
	if (state.ActiveAgentID == ProtonmanAgentID && (agentID == "" || agentID == ProtonmanAgentID)) ||
		(state.ActiveAgentID == "" && (agentID == "" || agentID == ProtonmanAgentID)) {
		return true
	}
	return false
}

// workspaceMatchesSession reports whether a resolved workspace path belongs to
// the session's workspace key. Legacy sessions with an unknown key accept any
// existing directory; keyed sessions must never resume in an unrelated cwd.
func workspaceMatchesSession(session desktopstate.SessionState, workspace string) bool {
	workspace = strings.TrimSpace(workspace)
	if workspace == "" {
		return false
	}
	key := sessionWorkspaceKeyFromSession(session)
	if key == "" {
		return true
	}
	if sessionWorkspaceKey(workspace) == key {
		return true
	}
	canonical := canonicalWorkspacePath(workspace)
	return canonical != "" && sessionWorkspaceKey(canonical) == key
}

func findWorkspaceForSession(state desktopstate.State, session desktopstate.SessionState) string {
	if ws := strings.TrimSpace(session.Workspace); ws != "" {
		return ws
	}
	sessKey := sessionWorkspaceKeyFromSession(session)
	for _, project := range state.Projects {
		for _, folder := range project.Folders {
			folderPath := strings.TrimSpace(folder.Path)
			if folderPath == "" {
				continue
			}
			if sessKey != "" && (sessionWorkspaceKey(folderPath) == sessKey || sessionWorkspaceKey(canonicalWorkspacePath(folderPath)) == sessKey) {
				return folderPath
			}
		}
	}
	if defaultWS, err := newSessionWorkspace(state); err == nil && defaultWS != "" {
		wsKey := sessionWorkspaceKey(defaultWS)
		if sessKey == "" || sessKey == wsKey || sessKey == "workspace:"+canonicalWorkspacePath(defaultWS) || (sessKey != "" && sessionWorkspaceKey(canonicalWorkspacePath(defaultWS)) == sessKey) {
			return defaultWS
		}
	}
	return ""
}

// SessionBusy reports whether a session still has work in flight, so runtime
// mutation and prompt submission must stay disabled until it settles.
func SessionBusy(status desktopstate.TaskStatus) bool {
	switch status {
	case desktopstate.TaskQueued, desktopstate.TaskRunning, desktopstate.TaskWaitingPermission, desktopstate.TaskWaitingUser:
		return true
	default:
		return false
	}
}

// desktopTimingEnabled reports whether diagnostic stage timings are requested.
// The switch is shared with the ACP agent through PROTONMAN_TIMING so a single
// environment variable enables timings on both ends of the pipe.
func desktopTimingEnabled() bool {
	return envconfig.Bool(envconfig.Timing)
}

// acpLoadTimings mirrors the `_meta.protonman.timings` payload the agent attaches
// to session/load when timing is enabled. Values are microseconds.
type acpLoadTimings struct {
	Protonman struct {
		Timings struct {
			NewSessionUs    int64 `json:"newSessionUs"`
			DiskLoadUs      int64 `json:"diskLoadUs"`
			RestoreUs       int64 `json:"restoreUs"`
			ReplayUs        int64 `json:"replayUs"`
			ReplayMessages  int   `json:"replayMessages"`
			ConfigOptionsUs int64 `json:"configOptionsUs"`
			SessionLoadUs   int64 `json:"sessionLoadUs"`
			TotalUs         int64 `json:"totalUs"`
		} `json:"timings"`
	} `json:"protonman"`
}

// logSessionLoadTiming reports one diagnostic line for a completed history load.
// It is a no-op unless PROTONMAN_TIMING is set, so normal runs stay quiet.
func logSessionLoadTiming(sessionID string, request *sessionHistoryLoad, loadErr error) {
	if !desktopTimingEnabled() {
		return
	}
	var clientElapsed time.Duration
	var meta json.RawMessage
	if request != nil {
		meta = request.serverMeta
		if !request.startedAt.IsZero() {
			clientElapsed = time.Since(request.startedAt)
		}
	}
	var parsed acpLoadTimings
	if len(meta) > 0 {
		_ = json.Unmarshal(meta, &parsed)
	}
	t := parsed.Protonman.Timings
	micro := func(value int64) time.Duration { return time.Duration(value) * time.Microsecond }
	log.Printf(
		"[TIMING] session/load session=%s err=%v client=%s server.total=%s server.sessionLoad=%s newSession=%s diskLoad=%s restore=%s replay=%s(%d messages) configOptions=%s",
		sessionID,
		loadErr,
		clientElapsed.Round(time.Millisecond),
		micro(t.TotalUs).Round(time.Millisecond),
		micro(t.SessionLoadUs).Round(time.Millisecond),
		micro(t.NewSessionUs).Round(time.Millisecond),
		micro(t.DiskLoadUs).Round(time.Millisecond),
		micro(t.RestoreUs).Round(time.Millisecond),
		micro(t.ReplayUs).Round(time.Millisecond),
		t.ReplayMessages,
		micro(t.ConfigOptionsUs).Round(time.Millisecond),
	)
}

func readBoundedPromptImage(imgPath string) ([]byte, error) {
	info, err := os.Lstat(imgPath)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing image symlink")
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("image path is not a regular file")
	}
	if info.Size() > imageprep.MaxSnapshotBytes {
		return nil, fmt.Errorf("image exceeds %d bytes", imageprep.MaxSnapshotBytes)
	}
	f, err := os.Open(imgPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, fmt.Errorf("image changed during open")
	}
	data, err := io.ReadAll(io.LimitReader(f, imageprep.MaxSnapshotBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > imageprep.MaxSnapshotBytes {
		return nil, fmt.Errorf("image exceeds %d bytes", imageprep.MaxSnapshotBytes)
	}
	return data, nil
}
