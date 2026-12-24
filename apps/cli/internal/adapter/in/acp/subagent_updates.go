package acp

import (
	"context"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
)

// sessionUpdateSubagent is the stable ACP v1 subagent_update variant. It is
// emitted on the parent session only when the client advertised
// clientCapabilities.subagents during initialize.
const sessionUpdateSubagent = "subagent_update"

func (s *Session) setClientSupportsSubagents(supported bool) {
	s.mu.Lock()
	s.clientSupportsSubagents = supported
	s.mu.Unlock()
}

func (s *Session) setClientCapabilities(caps ClientCapabilities) {
	s.mu.Lock()
	s.clientSupportsSubagents = caps.Subagents != nil
	s.clientSupportsPlan = caps.Plan != nil
	s.clientSupportsCompaction = caps.Session != nil && caps.Session.Compaction != nil
	s.clientSupportsNotices = caps.Session != nil && caps.Session.Notices != nil
	s.mu.Unlock()
}

func (s *Session) supportsSubagentUpdates() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clientSupportsSubagents
}

func (s *Session) supportsPlanUpdates() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clientSupportsPlan
}

func (s *Session) supportsNotices() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clientSupportsNotices
}

func (s *Session) supportsCompactionUpdates() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clientSupportsCompaction
}

func (s *Session) setServerNotifier(notifier func(RPCNotification) error) {
	s.subagentNotifyMu.Lock()
	s.serverNotifier = notifier
	s.subagentNotifyMu.Unlock()
}

func (s *Session) getServerNotifier() func(RPCNotification) error {
	s.subagentNotifyMu.Lock()
	defer s.subagentNotifyMu.Unlock()
	return s.serverNotifier
}

// ensureSubagentNotifications keeps background subagent updates streaming for
// the lifetime of the Session (stopped on Session.Close or server shutdown)
// instead of canceling them when the launching session/prompt turn returns.
func (s *Session) ensureSubagentNotifications(notifier func(RPCNotification) error) {
	if notifier == nil || !s.agents.Available() || !s.supportsSubagentUpdates() {
		return
	}
	s.subagentNotifyMu.Lock()
	if s.subagentNotifyStop != nil {
		s.subagentNotifyMu.Unlock()
		return
	}
	subCtx, cancel := context.WithCancel(context.Background())
	stopSub := s.startSubagentNotifications(subCtx, notifier)
	s.subagentNotifyStop = func() {
		cancel()
		stopSub()
	}
	s.subagentNotifyMu.Unlock()
}

func (s *Session) stopSubagentNotifications() {
	s.subagentNotifyMu.Lock()
	stop := s.subagentNotifyStop
	s.subagentNotifyStop = nil
	s.subagentNotifyMu.Unlock()
	if stop != nil {
		stop()
	}
}

func (s *Session) startSubagentNotifications(ctx context.Context, notifier func(RPCNotification) error) func() {
	if notifier == nil || !s.agents.Available() || !s.supportsSubagentUpdates() {
		return func() {}
	}
	events, unsubscribe := s.agents.Subscribe(32)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-events:
				if !ok {
					return
				}
				if ev.SessionID != "" && ev.SessionID != s.id {
					continue
				}
				_ = s.notifySubagentEvent(notifier, ev)
			}
		}
	}()
	return func() {
		unsubscribe()
		<-done
	}
}

func (s *Session) notifySubagentEvent(notifier func(RPCNotification) error, ev agent.Event) error {
	status, found := s.subagentStatus(ev.AgentID)
	profile := string(ev.Profile)
	task := ""
	state := subagentStateForEvent(ev.Kind)
	summary := strings.TrimSpace(ev.Message)
	if found {
		profile = string(status.Profile)
		task = status.Task
		state = string(status.State)
		if summary == "" {
			summary = status.Reason
		}
	} else if ev.Kind == agent.EventAgentQueued || ev.Kind == agent.EventAgentStarted {
		task = strings.TrimSpace(ev.Message)
	}
	if ev.Kind == agent.EventAgentProgress {
		if strings.TrimSpace(ev.ProgressKind) == "" {
			return notifySubagent(notifier, s.id, ev.AgentID, profile, task, state, summary)
		}
		if err := s.ensureSubagentAnnounced(notifier, ev.AgentID, profile, task, state, summary); err != nil {
			return err
		}
		if err := s.ensureSubagentInitialMessage(notifier, ev.AgentID, task); err != nil {
			return err
		}
		return s.notifyChildProgress(notifier, ev)
	}
	if ev.Kind == agent.EventAgentFailed {
		if result, ok := s.agents.LookupResult(ev.AgentID); ok && result != nil && result.Err != nil {
			if full := strings.TrimSpace(result.Err.Error()); full != "" {
				summary = full
			}
		}
	}
	if err := notifySubagent(notifier, s.id, ev.AgentID, profile, task, state, summary); err != nil {
		return err
	}
	s.mu.Lock()
	if s.announcedSubagents == nil {
		s.announcedSubagents = make(map[string]bool)
	}
	s.announcedSubagents[ev.AgentID] = true
	s.mu.Unlock()
	if ev.Kind == agent.EventAgentStarted {
		return s.ensureSubagentInitialMessage(notifier, ev.AgentID, task)
	}
	if ev.Kind == agent.EventAgentResultAvailable || ev.Kind == agent.EventAgentCompleted {
		return s.ensureSubagentResultMessage(notifier, ev.AgentID)
	}
	if ev.Kind == agent.EventAgentFailed {
		return s.ensureSubagentFailureMessage(notifier, ev.AgentID, summary)
	}
	return nil
}

func (s *Session) ensureSubagentFailureMessage(notifier func(RPCNotification) error, agentID, summary string) error {
	reason := strings.TrimSpace(summary)
	if reason == "" {
		if result, ok := s.agents.LookupResult(agentID); ok && result != nil && result.Err != nil {
			reason = strings.TrimSpace(result.Err.Error())
		}
	}
	if reason == "" {
		reason = "subagent failed without returning details"
	}
	s.mu.Lock()
	sent := s.subagentResultMessages[agentID]
	s.mu.Unlock()
	if sent {
		return nil
	}
	if err := s.emitInterSessionMessage(notifier, agentID, s.id, "Subagent failed: "+reason); err != nil {
		return err
	}
	s.mu.Lock()
	if s.subagentResultMessages == nil {
		s.subagentResultMessages = make(map[string]bool)
	}
	s.subagentResultMessages[agentID] = true
	s.mu.Unlock()
	return nil
}

func (s *Session) ensureSubagentResultMessage(notifier func(RPCNotification) error, agentID string) error {
	result, ok := s.agents.LookupResult(agentID)
	if !ok || result == nil {
		return nil
	}
	conclusion := strings.TrimSpace(result.Conclusion)
	if conclusion == "" {
		conclusion = strings.TrimSpace(result.Summary)
	}
	if conclusion == "" {
		return nil
	}
	s.mu.Lock()
	sent := s.subagentResultMessages[agentID]
	s.mu.Unlock()
	if sent {
		return nil
	}
	if err := s.emitInterSessionMessage(notifier, agentID, s.id, conclusion); err != nil {
		return err
	}
	s.mu.Lock()
	if s.subagentResultMessages == nil {
		s.subagentResultMessages = make(map[string]bool)
	}
	s.subagentResultMessages[agentID] = true
	s.mu.Unlock()
	return nil
}

func (s *Session) ensureSubagentAnnounced(notifier func(RPCNotification) error, agentID, profile, task, state, summary string) error {
	s.mu.Lock()
	announced := s.announcedSubagents[agentID]
	s.mu.Unlock()
	if announced {
		return nil
	}
	if err := notifySubagent(notifier, s.id, agentID, profile, task, state, summary); err != nil {
		return err
	}
	s.mu.Lock()
	if s.announcedSubagents == nil {
		s.announcedSubagents = make(map[string]bool)
	}
	s.announcedSubagents[agentID] = true
	s.mu.Unlock()
	return nil
}

func (s *Session) ensureSubagentInitialMessage(notifier func(RPCNotification) error, agentID, task string) error {
	s.mu.Lock()
	sent := s.subagentInitialMessages[agentID]
	s.mu.Unlock()
	if sent || strings.TrimSpace(task) == "" {
		return nil
	}
	if err := s.emitInterSessionMessage(notifier, s.id, agentID, task); err != nil {
		return err
	}
	s.mu.Lock()
	if s.subagentInitialMessages == nil {
		s.subagentInitialMessages = make(map[string]bool)
	}
	s.subagentInitialMessages[agentID] = true
	s.mu.Unlock()
	return nil
}

func (s *Session) notifyChildProgress(notifier func(RPCNotification) error, ev agent.Event) error {
	emit := func(update map[string]any) error {
		return notifier(RPCNotification{
			JSONRPC: "2.0",
			Method:  "session/update",
			Params:  map[string]any{"sessionId": ev.AgentID, "update": update},
		})
	}
	switch ev.ProgressKind {
	case "thought":
		if ev.Text == "" {
			return nil
		}
		return emit(map[string]any{
			"sessionUpdate": "agent_thought_chunk",
			"content":       map[string]any{"type": string(BlockTypeText), "text": ev.Text},
		})
	case "text":
		if ev.Text == "" {
			return nil
		}
		return emit(map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": string(BlockTypeText), "text": ev.Text},
		})
	case "reply":
		return s.emitInterSessionMessage(notifier, ev.AgentID, s.id, ev.Text)
	case "tool_call":
		if ev.Call == nil || strings.TrimSpace(ev.Call.ID) == "" {
			return nil
		}
		update := map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    ev.Call.ID,
			"name":          ev.Call.Name,
			"title":         TitleForToolCall(*ev.Call),
			"kind":          string(ToolKindForCall(*ev.Call)),
			"status":        string(ToolCallStatusInProgress),
		}
		if rawInput := rawInputForCall(*ev.Call); rawInput != nil {
			update["rawInput"] = rawInput
		}
		if locations := LocationsForToolCallInDir(*ev.Call, s.cwd); len(locations) > 0 {
			update["locations"] = locations
		}
		return emit(update)
	case "tool_result":
		if ev.Call == nil || strings.TrimSpace(ev.Call.ID) == "" {
			return nil
		}
		status := strings.TrimSpace(ev.ToolStatus)
		if status == "" {
			status = string(ToolCallStatusCompleted)
		}
		result := tool.Result{CallID: ev.Call.ID, ToolName: ev.Call.Name, Output: ev.ToolOutput}
		if status == string(ToolCallStatusFailed) {
			result.Failure = &tool.Failure{Message: ev.ToolOutput}
		}
		update := map[string]any{
			"sessionUpdate": "tool_call_update",
			"toolCallId":    ev.Call.ID,
			"status":        status,
			"content":       toolCallContentForResult(ev.Call, result, s.cwd, true),
		}
		if rawOutput := rawOutputForResult(result); rawOutput != nil {
			update["rawOutput"] = rawOutput
		}
		return emit(update)
	default:
		return nil
	}
}

func (s *Session) subagentStatus(agentID string) (agent.AgentStatus, bool) {
	for _, status := range s.agents.List() {
		if status.ID == agentID {
			return status, true
		}
	}
	return agent.AgentStatus{}, false
}

func (s *Session) replaySubagents(notifier func(RPCNotification) error) error {
	if notifier == nil || !s.agents.Available() || !s.supportsSubagentUpdates() {
		return nil
	}
	for _, status := range s.agents.List() {
		if err := s.ensureSubagentAnnounced(notifier, status.ID, string(status.Profile), status.Task, string(status.State), status.Reason); err != nil {
			return err
		}
		if err := s.ensureSubagentInitialMessage(notifier, status.ID, status.Task); err != nil {
			return err
		}
		if err := s.ensureSubagentResultMessage(notifier, status.ID); err != nil {
			return err
		}
	}
	return nil
}

func notifySubagent(notifier func(RPCNotification) error, sessionID, agentID, profile, task, status, summary string) error {
	update := map[string]any{
		"sessionUpdate": sessionUpdateSubagent,
		"sessionId":     agentID,
		"capabilities":  map[string]any{"cancel": map[string]any{}},
	}
	if title := strings.TrimSpace(profile); title != "" {
		update["title"] = title
	}
	if description := strings.TrimSpace(task); description != "" {
		update["description"] = description
	}
	if state, ok := subagentStatePayload(status); ok {
		update["state"] = state
	}
	if summary = strings.TrimSpace(summary); summary != "" {
		update["_meta"] = map[string]any{"protonman": map[string]any{"summary": summary}}
	}
	return notifier(RPCNotification{JSONRPC: "2.0", Method: "session/update", Params: map[string]any{
		"sessionId": sessionID,
		"update":    update,
	}})
}

// subagentStatePayload maps Protonman lifecycle states onto ACP's foreground
// work-state snapshots. Queued work is announced without asserting activity.
func subagentStatePayload(status string) (map[string]any, bool) {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "queued":
		return nil, false
	case "completed":
		return map[string]any{"state": "idle", "stopReason": "end_turn"}, true
	case "failed":
		return map[string]any{"state": "idle", "stopReason": "error"}, true
	case "canceled", "interrupted":
		return map[string]any{"state": "idle", "stopReason": "cancelled"}, true
	case "running", "canceling", "resuming", "resumed":
		return map[string]any{"state": "running"}, true
	default:
		return map[string]any{"state": "unknown"}, true
	}
}

func subagentStateForEvent(kind agent.EventKind) string {
	switch kind {
	case agent.EventAgentQueued:
		return string(agent.StateQueued)
	case agent.EventAgentStarted, agent.EventAgentProgress:
		return string(agent.StateRunning)
	case agent.EventAgentCompleted:
		return string(agent.StateCompleted)
	case agent.EventAgentFailed:
		return string(agent.StateFailed)
	default:
		return string(kind)
	}
}
