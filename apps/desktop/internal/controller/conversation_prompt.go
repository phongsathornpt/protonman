//go:build desktop_wails

package controller

import (
	"context"
	"encoding/base64"
	"fmt"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/imageprep"
	"github.com/phongsathornpt/protonman/packages/shared/safeio"
	"log"
	"slices"
	"strings"
	"time"
)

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
	if ok && busy && session.Status == desktopstate.TaskRunning && client != nil && connected && !historyLoading && c.featuresForAgentLocked(agentID).SupportsSessionSteer {
		if current := desktopstateSessionPointer(&c.state, sessionID, agentID); current != nil {
			current.LastActivityAt = time.Now().UTC()
		}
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
				ID:          c.nextTimelineIDLocked(sessionID, "steer"),
				Text:        prompt.DisplayText,
				Attachments: attachments,
			},
		})
		c.status = "Steering · " + session.Title
		c.revision++
		c.mu.Unlock()
		c.notify()
		c.spawn(func() { c.steerPrompt(client, session, prompt) })
		return ""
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

func (c *controller) steerPrompt(client agentTransport, session desktopstate.SessionState, prompt ExpandedPrompt) {
	blocks := []map[string]any{
		{"type": "text", "text": prompt.TurnPrompt},
	}
	for _, imgPath := range prompt.ImagePaths {
		imgBytes, readErr := readBoundedPromptImage(imgPath)
		if readErr != nil {
			continue
		}
		blocks = append(blocks, map[string]any{
			"type":     "image",
			"mimeType": detectImageMIME(imgPath),
			"data":     base64.StdEncoding.EncodeToString(imgBytes),
		})
	}
	callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
	defer cancel()
	if err := client.Call(callCtx, "session/steer", map[string]any{
		"sessionId": session.ID,
		"prompt":    blocks,
	}, nil); err != nil && c.context().Err() == nil {
		c.appendSessionNotice(session.AgentID, session.ID, "Steer not applied", compactError(err), "warning")
		c.setStatus("Running · " + session.Title)
	}
}

func (c *controller) runPrompt(client agentTransport, session desktopstate.SessionState, prompt ExpandedPrompt, mcpServers []map[string]any) {
	defer c.lockSessionForAgent(session.AgentID)()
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
		var meshCol *meshTurnCollector
		meshEnabled := isCLIAgent(session.AgentID) && c.meshDelegationEnabled()
		if meshEnabled {
			c.mu.RLock()
			knownTargets := c.enabledMeshTargetsLocked()
			c.mu.RUnlock()
			if route, ok := ParseLeadingMentionRoute(prompt.DisplayText, knownTargets); ok {
				target := c.resolveMeshTarget(route.Profile, route.Target)
				if target == session.AgentID {
					c.appendSessionNotice(session.AgentID, session.ID, "Delegation skipped",
						fmt.Sprintf("@%s routes to %s, which is already the active runtime. Select a different runtime in Settings → Agents → Profiles to delegate.", route.Profile, target),
						"warning")
				} else {
					c.setStatus(fmt.Sprintf("Delegating %s → %s…", session.AgentID, target))
					mc := MeshCall{
						CallerAgentID:   session.AgentID,
						CallerSessionID: session.ID,
						TargetAgentID:   target,
						Profile:         route.Profile,
						Task:            route.Task,
						Mutating:        route.Mutating,
						Depth:           1,
						Visited:         []string{session.AgentID},
					}
					res := c.executeMeshCall(c.context(), mc)
					formatted := FormatDelegatedResultForParent(mc, res, defaultMaxResultBytes)
					promptBlocks[0]["text"] = formatted + "\n\nUser request:\n" + route.Task
					c.setStatus("Running · " + session.Title)
				}
			}
			meshCol = c.startMeshTurnCollector(session.AgentID, session.ID)
			defer c.stopMeshTurnCollector(session.AgentID, session.ID)
		}
		promptParams := map[string]any{
			"sessionId": session.ID,
			"prompt":    promptBlocks,
		}
		reauthenticated := false
		err = promptACPWithReauthentication(c.context(), client, profile, authMethods, promptParams, &result, func(methodName string) {
			reauthenticated = true
			name := strings.TrimSpace(methodName)
			if name == "" {
				name = "Protonman"
			}
			c.setStatus("Re-authenticating · " + name)
		})
		if err == nil && reauthenticated {
			c.refreshAuthStatusAfterReauth(session.AgentID, client)
		}
		if err == nil && meshEnabled && meshCol != nil {
			for hop := 0; hop < defaultMaxHopsPerTurn && c.context().Err() == nil; hop++ {
				turnText := meshCol.takeText()
				parsed := ParseACPHandoffCalls(turnText)
				if len(parsed) == 0 {
					break
				}
				calls := make([]MeshCall, 0, len(parsed))
				for i, p := range parsed {
					target := c.resolveMeshTarget(p.Profile, p.Target)
					callID := p.ID
					if callID == "" {
						callID = fmt.Sprintf("hop%d-%d", hop+1, i+1)
					}
					calls = append(calls, MeshCall{
						CallID:          callID,
						CallerAgentID:   session.AgentID,
						CallerSessionID: session.ID,
						TargetAgentID:   target,
						Profile:         p.Profile,
						Task:            p.Task,
						Mutating:        p.Mutating,
						Depth:           1,
						Visited:         []string{session.AgentID},
					})
				}
				c.setStatus(fmt.Sprintf("Routing %d ACP handoff(s) (hop %d/%d)…", len(calls), hop+1, defaultMaxHopsPerTurn))
				blocks := c.executeMeshBatch(c.context(), calls)
				if c.context().Err() != nil {
					break
				}
				followUp := strings.Join(blocks, "\n\n") + "\n\nContinue using the delegated result(s) above as runtime evidence. Do not repeat completed delegations."
				err = promptACPWithReauthentication(c.context(), client, profile, authMethods, map[string]any{
					"sessionId": session.ID,
					"prompt":    []map[string]any{{"type": "text", "text": followUp}},
				}, &result, nil)
				if err != nil {
					break
				}
			}
		}
	}

	c.mu.Lock()
	if !c.isCurrentClient(client) {
		c.mu.Unlock()
		return
	}
	c.clearMessageStreamsLocked(session.ID)
	if err != nil {
		if c.markAgentAuthRequiredLocked(session.AgentID, err) {
			c.snapshotCache = SnapshotCache{}
		}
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

func (c *controller) appendSessionNotice(agentID, sessionID, title, text, status string) {
	c.mu.Lock()
	c.applyTimelineEventLocked(desktopstate.Event{
		Kind:      desktopstate.EventTimelineAppended,
		AgentID:   agentID,
		SessionID: sessionID,
		Item: desktopstate.TimelineItem{
			Kind:   desktopstate.TimelineStatus,
			ID:     c.nextTimelineIDLocked(sessionID, "notice"),
			Title:  title,
			Text:   text,
			Status: status,
		},
	})
	c.revision++
	c.timelineRevision++
	c.mu.Unlock()
	c.notify()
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
	c.cancelDelegatedRunsForSession(session.AgentID, sessionID)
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

func readBoundedPromptImage(imgPath string) ([]byte, error) {
	return safeio.ReadFileBounded(imgPath, imageprep.MaxSnapshotBytes, safeio.ReadOptions{
		RejectSymlink:  true,
		RequireRegular: true,
	})
}
