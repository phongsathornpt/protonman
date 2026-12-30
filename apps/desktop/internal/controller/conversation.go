//go:build desktop_mygo

package controller

import (
	"fmt"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"runtime/debug"
	"strings"
	"time"
	"unicode/utf8"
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

// maxSubagentSteps bounds the per-child progress list projected under a
// subagent. Bounded step history keeps long child runs from growing snapshots
// without limit.
const maxSubagentSteps = 64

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
	permissions := make([]desktopstate.PermissionRequest, 0, len(c.state.PermissionInbox))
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
	questions := make([]desktopstate.QuestionRequest, 0, len(c.state.QuestionInbox))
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
	permissions := make([]desktopstate.PermissionRequest, 0, len(c.state.PermissionInbox))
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
	questions := make([]desktopstate.QuestionRequest, 0, len(c.state.QuestionInbox))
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
