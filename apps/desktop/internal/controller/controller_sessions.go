//go:build desktop_mygo

package controller

import (
	"context"
	"errors"
	"slices"
	"strings"

	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/worktree"
)

func (c *controller) selectSession(sessionID string) {
	c.SelectSessionForAgent(ProtonmanAgentID, sessionID)
}

func (c *controller) SelectSession(agentID, sessionID string) {
	if strings.TrimSpace(agentID) == "" {
		agentID = ProtonmanAgentID
	}
	c.SelectSessionForAgent(agentID, sessionID)
}

func (c *controller) SelectSessionForAgent(agentID, sessionID string) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		agentID = ProtonmanAgentID
	}
	c.mu.Lock()
	previousSessionID := c.state.ActiveSessionID
	previousAgentID := c.state.ActiveAgentID
	desktopstate.Apply(&c.state, desktopstate.Event{
		Kind:      desktopstate.EventSessionSelected,
		AgentID:   agentID,
		SessionID: sessionID,
	})
	if session, ok := SessionByID(c.state, c.state.ActiveSessionID, c.state.ActiveAgentID); ok {
		c.state.ActiveProjectID = session.ProjectID
	}
	c.pruneInactiveSessionHistoryLocked(c.state.ActiveSessionID, previousSessionID,
		desktopstate.SessionRef{AgentID: c.state.ActiveAgentID, SessionID: c.state.ActiveSessionID},
		desktopstate.SessionRef{AgentID: previousAgentID, SessionID: previousSessionID},
	)
	if previousSessionID != c.state.ActiveSessionID {
		c.terminalError = ""
	}
	if previousSessionID != c.state.ActiveSessionID || previousAgentID != c.state.ActiveAgentID {
		c.invalidatePresentationTimelineLocked()
	}
	c.revision++
	c.snapshotCache = SnapshotCache{}
	activeSessionID := c.state.ActiveSessionID
	c.mu.Unlock()
	c.notify()
	c.loadSessionHistory(activeSessionID)
	c.RefreshActiveSession(true)
}

// SelectProject selects the project that owns Protonman sessions in the sidebar,
// scopes the list to it, and auto-selects that project's most recently active
// session. A project with no sessions clears the active selection.
func (c *controller) SelectProject(projectID string) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return
	}
	c.mu.Lock()
	previousSessionID := c.state.ActiveSessionID
	previousAgentID := c.state.ActiveAgentID
	c.state.ActiveProjectID = projectID
	latest, ok := latestSessionForProject(c.state.Sessions, projectID)
	if ok {
		desktopstate.Apply(&c.state, desktopstate.Event{
			Kind:      desktopstate.EventSessionSelected,
			AgentID:   latest.AgentID,
			SessionID: latest.ID,
		})
	} else {
		c.state.ActiveSessionID = ""
		c.state.ActiveAgentID = ""
	}
	activeSessionID := c.state.ActiveSessionID
	activeAgentID := c.state.ActiveAgentID
	c.pruneInactiveSessionHistoryLocked(activeSessionID, previousSessionID,
		desktopstate.SessionRef{AgentID: activeAgentID, SessionID: activeSessionID},
		desktopstate.SessionRef{AgentID: previousAgentID, SessionID: previousSessionID},
	)
	if previousSessionID != activeSessionID || previousAgentID != activeAgentID {
		c.invalidatePresentationTimelineLocked()
	}
	c.revision++
	c.snapshotCache = SnapshotCache{}
	c.mu.Unlock()
	c.notify()
	c.loadSessionHistory(activeSessionID)
	c.RefreshActiveSession(true)
}

func latestSessionForProject(sessions []desktopstate.SessionState, projectID string) (desktopstate.SessionState, bool) {
	var latest desktopstate.SessionState
	found := false
	for _, session := range sessions {
		if session.ProjectID != projectID {
			continue
		}
		if !found {
			latest, found = session, true
			continue
		}
		switch {
		case session.LastActivityAt.After(latest.LastActivityAt):
			latest = session
		case session.LastActivityAt.Equal(latest.LastActivityAt) && (session.ID < latest.ID || (session.ID == latest.ID && session.AgentID < latest.AgentID)):
			latest = session
		}
	}
	return latest, found
}

// DeleteSessionAsync removes a session without blocking the UI goroutine.
func (c *controller) DeleteSessionAsync(sessionID string, agentIDs ...string) {
	c.spawn(func() { c.DeleteSession(sessionID, agentIDs...) })
}

func (c *controller) DeleteSession(sessionID string, agentIDs ...string) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	targetAgentID := ""
	if len(agentIDs) > 0 {
		targetAgentID = strings.TrimSpace(agentIDs[0])
	}
	c.mu.Lock()
	if targetAgentID == "" {
		if session, ok := SessionByID(c.state, sessionID, c.state.ActiveAgentID); ok {
			targetAgentID = session.AgentID
		} else {
			targetAgentID = ProtonmanAgentID
		}
	}
	var (
		targetProjectID string
		storageKey      string
		wtPath          string
		wtRepoRoot      string
		wtBaseDir       string
	)
	if session, ok := SessionByID(c.state, sessionID, targetAgentID); ok {
		targetAgentID = session.AgentID
		if strings.TrimSpace(targetAgentID) == "" {
			targetAgentID = ProtonmanAgentID
		}
		targetProjectID = session.ProjectID
		storageKey = desktopSessionStorageKey(c.state, session.Ref())
		wtPath = strings.TrimSpace(session.WorktreePath)
		wtBaseDir = c.worktreeBaseDir
		if proj, hasProj := projectByID(c.state, targetProjectID); hasProj && len(proj.Folders) > 0 {
			wtRepoRoot = strings.TrimSpace(proj.Folders[0].Path)
		}
	}
	if storageKey == "" {
		c.mu.Unlock()
		return
	}
	client := c.clientForAgentLocked(targetAgentID)
	connected := c.agentConnectedLocked(targetAgentID, client)
	supportsClose := c.featuresForAgentLocked(targetAgentID).SupportsSessionClose
	supportsDelete := c.featuresForAgentLocked(targetAgentID).SupportsSessionDelete
	activeSessionDeleted := c.state.ActiveSessionID == sessionID
	c.mu.Unlock()

	if client != nil && connected {
		type sessionRefParams struct {
			SessionID string `json:"sessionId"`
		}
		callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
		if supportsClose {
			_ = client.Call(callCtx, "session/close", sessionRefParams{SessionID: sessionID}, nil)
		}
		if supportsDelete {
			_ = client.Call(callCtx, "session/delete", sessionRefParams{SessionID: sessionID}, nil)
		}
		cancel()
	}
	c.closeSessionTerminals(sessionID)
	if c.userTerminals != nil {
		c.userTerminals.CloseSession(storageKey)
	}

	if c.preferences != nil {
		_ = c.preferences.RemoveSession(c.ctx, storageKey)
	}
	if wtPath != "" {
		rmCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
		_ = worktree.Remove(rmCtx, wtBaseDir, wtRepoRoot, wtPath)
		cancel()
	}

	c.mu.Lock()
	newSessions := make([]desktopstate.SessionState, 0, len(c.state.Sessions))
	var fallbackSessionID, fallbackAgentID string
	for _, sess := range c.state.Sessions {
		if sess.ID == sessionID && (sess.AgentID == targetAgentID || (sess.AgentID == "" && targetAgentID == ProtonmanAgentID)) {
			continue
		}
		newSessions = append(newSessions, sess)
		if activeSessionDeleted && sess.ProjectID == targetProjectID && fallbackSessionID == "" {
			fallbackSessionID = sess.ID
			fallbackAgentID = sess.AgentID
		}
	}
	c.state.Sessions = newSessions

	if activeSessionDeleted {
		c.state.ActiveSessionID = fallbackSessionID
		c.state.ActiveAgentID = fallbackAgentID
		if strings.TrimSpace(fallbackAgentID) == "" {
			c.state.ActiveAgentID = ProtonmanAgentID
		}
	}

	c.cleanupDeletedSessionRuntimeLocked(sessionID, "", storageKey)
	if activeSessionDeleted {
		c.invalidatePresentationTimelineLocked()
	} else {
		c.invalidatePresentationTimelineForSessionLocked(sessionID)
	}

	if c.preferences != nil {
		snap := c.preferences.Snapshot()
		c.pinnedSessions = slices.Clone(snap.PinnedSessions)
		c.customTitles = cloneCustomTitles(snap.CustomTitles)
		c.filterMode = snap.FilterMode
	}

	c.revision++
	c.mu.Unlock()

	if activeSessionDeleted && fallbackSessionID != "" {
		c.SelectSessionForAgent(fallbackAgentID, fallbackSessionID)
	} else {
		c.notify()
	}
}

func (c *controller) RenameSession(sessionID, newTitle string, agentIDs ...string) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	c.mu.Lock()
	resolveAgentID := ""
	if len(agentIDs) > 0 {
		resolveAgentID = strings.TrimSpace(agentIDs[0])
	}
	if resolveAgentID == "" {
		session, ok := SessionByID(c.state, sessionID, c.state.ActiveAgentID)
		if !ok {
			for _, candidate := range c.state.Sessions {
				if candidate.ID == sessionID {
					session, ok = candidate, true
					break
				}
			}
		}
		if ok {
			resolveAgentID = session.AgentID
		}
	}
	if resolveAgentID == "" {
		resolveAgentID = ProtonmanAgentID
	}
	session, ok := SessionByID(c.state, sessionID, resolveAgentID)
	storageKey := ""
	if ok {
		storageKey = desktopSessionStorageKey(c.state, session.Ref())
	}
	c.mu.Unlock()
	if storageKey == "" {
		return
	}
	newTitle = strings.TrimSpace(newTitle)
	if c.preferences != nil {
		_ = c.preferences.SetCustomTitle(c.ctx, storageKey, newTitle)
	}
	c.mu.Lock()
	if c.preferences != nil {
		c.customTitles = cloneCustomTitles(c.preferences.Snapshot().CustomTitles)
	} else {
		if c.customTitles == nil {
			c.customTitles = make(map[string]string)
		}
		if newTitle == "" {
			delete(c.customTitles, storageKey)
		} else {
			c.customTitles[storageKey] = newTitle
		}
	}
	c.revision++
	client := c.clientForAgentLocked(resolveAgentID)
	connected := c.agentConnectedLocked(resolveAgentID, client)
	supportsTitle := c.featuresForAgentLocked(resolveAgentID).SupportsSessionTitle
	c.mu.Unlock()
	c.notify()
	if client != nil && connected && supportsTitle && newTitle != "" {
		c.spawn(func() {
			callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
			defer cancel()
			var result struct {
				Title string `json:"title"`
			}
			if err := client.Call(callCtx, "session/set_title", map[string]any{
				"sessionId": sessionID,
				"title":     newTitle,
			}, &result); err != nil {
				if !isACPMethodNotFound(err) && c.context().Err() == nil {
					c.setStatus("Rename failed · " + compactError(err))
				}
				return
			}
			stored := strings.TrimSpace(result.Title)
			if stored == "" {
				stored = newTitle
			}
			c.mu.Lock()
			if c.clientForAgentLocked(resolveAgentID) == client {
				if sess := desktopstateSessionPointer(&c.state, sessionID, resolveAgentID); sess != nil {
					sess.Title = stored
					c.revision++
				}
				if c.customTitles != nil {
					if _, ok := c.customTitles[storageKey]; ok {
						c.customTitles[storageKey] = stored
						if c.preferences != nil {
							c.persistPreference(func(ctx context.Context) error {
								return c.preferences.SetCustomTitle(ctx, storageKey, stored)
							})
						}
					}
				}
			}
			c.mu.Unlock()
			c.notify()
		})
	}
}

func (c *controller) ToggleSkill(sessionID string, skillName string) {
	sessionID = strings.TrimSpace(sessionID)
	skillName = strings.TrimSpace(skillName)
	if sessionID == "" || skillName == "" {
		return
	}
	c.mu.Lock()
	session, hasSession := SessionByID(c.state, sessionID, c.state.ActiveAgentID)
	resolveAgentID := ProtonmanAgentID
	if hasSession && strings.TrimSpace(session.AgentID) != "" {
		resolveAgentID = session.AgentID
	}
	if !hasSession {
		for _, candidate := range c.state.Sessions {
			if candidate.ID == sessionID {
				session, hasSession = candidate, true
				if strings.TrimSpace(candidate.AgentID) != "" {
					resolveAgentID = candidate.AgentID
				}
				break
			}
		}
	}
	client := c.clientForAgentLocked(resolveAgentID)
	connected := c.agentConnectedLocked(resolveAgentID, client)
	c.mu.Unlock()
	if client == nil || !connected {
		return
	}

	c.spawn(func() {
		var result struct {
			SessionID string `json:"sessionId"`
			Name      string `json:"name"`
			Active    bool   `json:"active"`
		}
		if err := c.callInspector(client, "_protonman/session/skills/toggle", map[string]any{
			"sessionId": sessionID,
			"name":      skillName,
		}, &result); err != nil {
			return
		}
		c.refreshSessionSkills(sessionID, true, resolveAgentID)
	})
}

func (c *controller) TogglePinSession(sessionID string, agentIDs ...string) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	c.mu.Lock()
	resolveAgentID := ""
	if len(agentIDs) > 0 {
		resolveAgentID = strings.TrimSpace(agentIDs[0])
	}
	if resolveAgentID == "" {
		resolveAgentID = c.state.ActiveAgentID
	}
	session, ok := SessionByID(c.state, sessionID, resolveAgentID)
	if !ok && resolveAgentID != "" {
		for _, candidate := range c.state.Sessions {
			if candidate.ID == sessionID {
				session, ok = candidate, true
				break
			}
		}
	}
	storageKey := ""
	if ok {
		storageKey = desktopSessionStorageKey(c.state, session.Ref())
	}
	c.mu.Unlock()
	if storageKey == "" {
		return
	}
	if c.preferences != nil {
		_, _ = c.preferences.TogglePin(c.ctx, storageKey)
	}
	c.mu.Lock()
	if c.preferences != nil {
		c.pinnedSessions = slices.Clone(c.preferences.Snapshot().PinnedSessions)
	} else {
		idx := slices.Index(c.pinnedSessions, storageKey)
		if idx >= 0 {
			c.pinnedSessions = slices.Delete(c.pinnedSessions, idx, idx+1)
		} else {
			c.pinnedSessions = append(c.pinnedSessions, storageKey)
		}
	}
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func (c *controller) SetFilterMode(mode string) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "running" && mode != "pinned" {
		mode = "all"
	}
	if c.preferences != nil {
		_ = c.preferences.SetFilterMode(c.ctx, mode)
	}
	c.mu.Lock()
	c.filterMode = mode
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func (c *controller) SetExpandedProjects(ids []string) {
	if c.preferences != nil {
		_ = c.preferences.SetExpandedProjects(c.ctx, ids)
	}
	cloned := slices.Clone(ids)
	c.mu.Lock()
	c.expandedProjects = cloned
	c.expandedProjectsSet = true
	c.revision++
	c.mu.Unlock()
	c.notify()
}

type acpConfigOption struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	Category     string `json:"category,omitempty"`
	Type         string `json:"type,omitempty"`
	CurrentValue any    `json:"currentValue"`
	Options      []struct {
		Value string `json:"value"`
		Name  string `json:"name"`
	} `json:"options"`
}

func extractModelsFromConfigOptions(options []acpConfigOption) (models []string, currentModel string) {
	for _, opt := range options {
		if strings.TrimSpace(opt.ID) == "model" {
			currentModel = acpConfigStringValue(opt.CurrentValue)
			for _, o := range opt.Options {
				val := strings.TrimSpace(o.Value)
				if val != "" {
					models = append(models, val)
				}
			}
			return models, currentModel
		}
	}
	return nil, ""
}

type acpModelsResult struct {
	CurrentModelID  string `json:"currentModelId"`
	AvailableModels []struct {
		ModelID string `json:"modelId"`
		Name    string `json:"name"`
	} `json:"availableModels"`
}

func extractModelsFromACP(options []acpConfigOption, modelsResult *acpModelsResult) ([]string, string) {
	if modelsResult != nil && len(modelsResult.AvailableModels) > 0 {
		var models []string
		for _, m := range modelsResult.AvailableModels {
			id := strings.TrimSpace(m.ModelID)
			if id != "" {
				models = append(models, id)
			}
		}
		return models, strings.TrimSpace(modelsResult.CurrentModelID)
	}
	return extractModelsFromConfigOptions(options)
}

func (c *controller) NewSession() {
	c.NewSessionInProject("", "")
}

// NewSessionInProject creates a new session targeting an optional project ID
// and agent ID. When omitted, it falls back to the active project and selected
// agent (preserving remote SSH host ownership when the project is remote).
func (c *controller) NewSessionInProject(requestedProjectID, requestedAgentID string) {
	c.newSessionInProject(requestedProjectID, requestedAgentID, false)
}

// NewSessionInWorktree creates a new session backed by an isolated branch-based
// Git worktree under ~/.protonman/worktrees so parallel agents do not collide.
func (c *controller) NewSessionInWorktree(requestedProjectID, requestedAgentID string) {
	c.newSessionInProject(requestedProjectID, requestedAgentID, true)
}

func (c *controller) newSessionInProject(requestedProjectID, requestedAgentID string, useWorktree bool) {
	c.mu.Lock()
	projectID := strings.TrimSpace(requestedProjectID)
	if projectID == "" {
		projectID = c.state.ActiveProjectID
	}
	project, hasProject := projectByID(c.state, projectID)
	if projectID == UnscopedProjectID {
		hasProject = false
	}
	project.Folders = slices.Clone(project.Folders)
	explicitAgentID := normalizeAgentID(requestedAgentID)
	targetAgentID := ProtonmanAgentID
	if hasProject {
		if remoteID, remote := projectIsRemote(project); remote {
			targetAgentID = remoteID
		} else if explicitAgentID != "" {
			targetAgentID = explicitAgentID
		} else if c.selectedAgentID != "" {
			targetAgentID = c.selectedAgentID
		}
	} else if isSSHAgent(c.state.ActiveAgentID) {
		targetAgentID = strings.TrimSpace(c.state.ActiveAgentID)
	} else if explicitAgentID != "" {
		targetAgentID = explicitAgentID
	} else if c.selectedAgentID != "" {
		targetAgentID = c.selectedAgentID
	}
	if targetAgentID == ProtonmanAgentID && explicitAgentID == "" && c.profileSettings.Runtime != "" && c.profileSettings.Runtime != ProtonmanAgentID {
		rtID := normalizeAgentID(c.profileSettings.Runtime)
		if rt := c.cliAgents[rtID]; rt != nil && rt.profile.Enabled && rt.state == "connected" && c.clientForAgentLocked(rtID) != nil {
			targetAgentID = rtID
		}
	}
	client := c.clientForAgentLocked(targetAgentID)
	connected := c.agentConnectedLocked(targetAgentID, client)
	if !connected || client == nil {
		c.status = "New session unavailable \u00b7 agent is not connected"
		c.revision++
		c.mu.Unlock()
		c.notify()
		return
	}
	if c.creatingSession {
		c.mu.Unlock()
		return
	}
	if useWorktree && isSSHAgent(targetAgentID) {
		c.status = "Worktree unavailable \u00b7 remote SSH sessions are not supported"
		c.revision++
		c.mu.Unlock()
		c.notify()
		return
	}
	candidates := workspaceCandidates(c.state, projectID)
	startActiveProjectID := c.state.ActiveProjectID
	wtBaseDir := c.worktreeBaseDir
	c.creatingSession = true
	if useWorktree {
		c.status = "Creating worktree\u2026"
	} else {
		c.status = "Creating session\u2026"
	}
	c.revision++
	features := c.featuresForAgentLocked(targetAgentID)
	profile := c.profileForAgentLocked(targetAgentID)
	defaultModel := c.agentDefaultModels[targetAgentID]
	c.mu.Unlock()
	c.notify()

	c.spawn(func() {
		defer func() {
			c.mu.Lock()
			c.creatingSession = false
			c.revision++
			c.mu.Unlock()
			c.notify()
		}()

		workspace, err := newSessionWorkspaceForAgent(targetAgentID, project, hasProject)
		if err != nil {
			c.setStatus("New session unavailable \u00b7 " + compactError(err))
			return
		}
		groupWorkspace := workspace
		var wtInfo *worktree.Info
		if useWorktree {
			wtCtx, wtCancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
			info, wtErr := worktree.Create(wtCtx, wtBaseDir, workspace, targetAgentID)
			wtCancel()
			if wtErr != nil {
				c.setStatus("Worktree unavailable \u00b7 " + compactError(wtErr))
				return
			}
			wtInfo = &info
			workspace = info.Path
			groupWorkspace = info.RepoRoot
		}
		requestedAdditionalDirectories := additionalDirectories(candidates, workspace)
		if wtInfo != nil {
			requestedAdditionalDirectories = nil
		}
		sessionDirectories := requestedAdditionalDirectories
		if !features.SupportsAdditionalDirectories {
			sessionDirectories = nil
		}
		folderMeta := folderAccessMeta(project, workspace, sessionDirectories)

		c.mu.Lock()
		stale := c.clientForAgentLocked(targetAgentID) != client || !c.agentConnectedLocked(targetAgentID, client) || c.state.ActiveProjectID != startActiveProjectID
		c.mu.Unlock()
		if stale {
			if wtInfo != nil {
				rmCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
				_ = worktree.Remove(rmCtx, wtBaseDir, wtInfo.RepoRoot, wtInfo.Path)
				cancel()
			}
			return
		}

		params := c.mcpNewSessionParams(workspace, sessionDirectories)
		if isProtonmanAgent(targetAgentID) && len(folderMeta) > 0 {
			params["_meta"] = map[string]any{
				"protonman": map[string]any{"folders": folderMeta},
			}
		}
		if meshPrompt := c.buildMeshSystemPromptForAgent(targetAgentID); meshPrompt != "" {
			meta, _ := params["_meta"].(map[string]any)
			if meta == nil {
				meta = map[string]any{}
			}
			meta["antigravity"] = map[string]any{
				"systemPrompt": map[string]any{
					"append": meshPrompt,
				},
			}
			params["_meta"] = meta
		}

		defer c.lockSessionForAgent(targetAgentID)()
		if features.SupportsSessionOptions && strings.TrimSpace(defaultModel) != "" {
			optionsCtx, optionsCancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
			var options struct {
				ConfigOptions []acpConfigOption `json:"configOptions,omitempty"`
			}
			optionsParams := map[string]any{"cwd": workspace}
			if len(sessionDirectories) > 0 {
				optionsParams["additionalDirectories"] = sessionDirectories
			}
			if err := client.Call(optionsCtx, "session/options", optionsParams, &options); err == nil {
				if initial := initialSessionConfigOptions(options.ConfigOptions, defaultModel); len(initial) > 0 {
					params["configOptions"] = initial
				}
			}
			optionsCancel()
		}
		var result struct {
			SessionID     string            `json:"sessionId"`
			Modes         *acpModeState     `json:"modes,omitempty"`
			ConfigOptions []acpConfigOption `json:"configOptions,omitempty"`
			Models        *acpModelsResult  `json:"models,omitempty"`
		}
		reauthenticated := false
		err = createACPSession(
			c.context(),
			client,
			profile,
			features.AuthMethods,
			params,
			&result,
			func(methodName string) {
				reauthenticated = true
				methodName = strings.TrimSpace(methodName)
				if methodName == "" {
					methodName = "agent"
				}
				if strings.HasPrefix(strings.ToLower(methodName), "sign in with ") {
					c.setStatus(methodName + "\u2026")
					return
				}
				c.setStatus("Signing in with " + methodName + "\u2026")
			},
		)
		if err == nil && reauthenticated {
			c.refreshAuthStatusAfterReauth(targetAgentID, client)
		}
		if err == nil && strings.TrimSpace(result.SessionID) == "" {
			err = errors.New("ACP returned an empty session ID")
		}

		c.mu.Lock()
		if c.clientForAgentLocked(targetAgentID) != client {
			c.mu.Unlock()
			return
		}
		if err != nil {
			if wtInfo != nil {
				rmCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
				_ = worktree.Remove(rmCtx, wtBaseDir, wtInfo.RepoRoot, wtInfo.Path)
				cancel()
			}
			if c.markAgentAuthRequiredLocked(targetAgentID, err) {
				c.status = "Sign in required for " + profile.DisplayName
				c.snapshotCache = SnapshotCache{}
				c.mu.Unlock()
				return
			}
			c.status = "New session failed \u00b7 " + compactError(err)
			c.mu.Unlock()
			return
		}
		agentID := targetAgentID
		c.state = addLocalSession(c.state, result.SessionID, groupWorkspace, agentID)
		if sess := desktopstateSessionPointer(&c.state, result.SessionID, agentID); sess != nil {
			if wtInfo != nil {
				sess.Workspace = wtInfo.Path
				sess.WorktreePath = wtInfo.Path
				sess.WorktreeBranch = wtInfo.Branch
			}
			applySessionSetupLocked(c, sess, result.ConfigOptions, result.Models, result.Modes)
			if sess.Runtime.Model == "" && c.agentDefaultModels[agentID] != "" {
				sess.Runtime.Model = c.agentDefaultModels[agentID]
			}
			if len(sess.AvailableModels) == 0 && c.agentAvailableModels != nil && len(c.agentAvailableModels[agentID]) > 0 {
				sess.AvailableModels = slices.Clone(c.agentAvailableModels[agentID])
			}
		}
		c.state.ActiveSessionID = result.SessionID
		c.state.ActiveAgentID = agentID
		c.state.ActiveProjectID = projectIDForAgent(agentID, groupWorkspace, result.SessionID)
		storageKey := desktopSessionStorageKey(c.state, desktopstate.SessionRef{AgentID: agentID, SessionID: result.SessionID})
		c.histories[storageKey] = HistoryStateLoaded
		c.clearMessageStreamsLocked(result.SessionID, agentID)
		if wtInfo != nil {
			c.status = "Session created in worktree " + wtInfo.Branch
		} else {
			c.status = "Session created"
		}
		if len(requestedAdditionalDirectories) > 0 && !features.SupportsAdditionalDirectories {
			c.status = "Session created \u00b7 agent uses the primary folder only"
		}
		c.revision++
		c.mu.Unlock()
		c.refreshProjectAvailability()
		c.RefreshActiveSession(true)
	})
}
