//go:build desktop_wails

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/envconfig"
	"log"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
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

const (
	HistoryStateUnloaded HistoryState = iota
	HistoryStateLoading
	HistoryStateLoaded
)

var errSessionHistoryClientChanged = errors.New("ACP client changed during history load")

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
	if isCLIAgent(agentID) {
		if servers, _ := c.mcpServersForAgentSession(agentID, sessionID); len(servers) > 0 {
			params["mcpServers"] = servers
		}
	}
	if isProtonmanAgent(agentID) && len(folderMeta) > 0 {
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
		unlock, acquired := c.sessionLocks.lockForContext(callCtx, agentID)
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
	current, resolvedAgentID := c.clientForSession(sessionID, agentID)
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
		rechecked, _ := c.clientForSession(sessionID, agentID)
		if currentClient && rechecked != nil && rechecked == client && loadErr == nil && isSessionActive(c.state, sessionID, agentID) {
			c.applyStagedHistoryEventsLocked(sessionID, coalesced, agentID)
			c.clearMessageStreamsLocked(sessionID)
		} else if currentClient && (rechecked == nil || rechecked != client) {
			loadErr = errSessionHistoryClientChanged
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
