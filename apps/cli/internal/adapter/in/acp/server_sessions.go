package acp

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/question"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/session"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

// maxResidentSessions bounds how many sessions the server keeps in memory.
// Evicted sessions persist state and reload transparently on next use via
// loadSession, so clients cannot observe the eviction except as latency.
const maxResidentSessions = 16

func (s *Server) lookupSession(sessionID string) (*Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[sessionID]
	if ok {
		s.touchSessionLocked(sessionID)
	}
	return sess, ok
}

// touchSessionLocked marks a resident session most-recently-used.
// Caller must hold s.mu.
func (s *Server) touchSessionLocked(sessionID string) {
	for index, id := range s.sessionOrder {
		if id == sessionID {
			s.sessionOrder = append(s.sessionOrder[:index], s.sessionOrder[index+1:]...)
			break
		}
	}
	s.sessionOrder = append(s.sessionOrder, sessionID)
}

// removeSessionOrderLocked drops a session from the residency order.
// Caller must hold s.mu.
func (s *Server) removeSessionOrderLocked(sessionID string) {
	for index, id := range s.sessionOrder {
		if id == sessionID {
			s.sessionOrder = append(s.sessionOrder[:index], s.sessionOrder[index+1:]...)
			return
		}
	}
}

// evictIdleSessions unloads least-recently-used idle sessions beyond the
// residency cap, keeping keepID (the just-loaded session) resident. Victims
// are selected under lock but saved/closed after unlocking: saveState takes
// the session lock and performs I/O, and sessionIsActive would invert the
// s.mu → sess.mu ordering used elsewhere.
func (s *Server) evictIdleSessions(ctx context.Context, keepID string) {
	for {
		s.mu.Lock()
		if len(s.sessions) <= maxResidentSessions {
			s.mu.Unlock()
			return
		}
		candidates := append([]string(nil), s.sessionOrder...)
		s.mu.Unlock()

		var victimID string
		var victim *Session
		for _, id := range candidates {
			if id == keepID {
				continue
			}
			s.mu.Lock()
			sess := s.sessions[id]
			s.mu.Unlock()
			if sess == nil || sessionIsActive(sess) {
				continue
			}
			s.mu.Lock()
			if current := s.sessions[id]; current != sess {
				s.mu.Unlock()
				continue
			}
			delete(s.sessions, id)
			delete(s.sessionDirectories, id)
			delete(s.sessionFolders, id)
			s.removeSessionOrderLocked(id)
			s.mu.Unlock()
			victimID, victim = id, sess
			break
		}
		if victim == nil {
			return
		}
		_ = victim.saveStateDetached(ctx)
		victim.Cancel()
		teardownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		_, _ = s.agents.ForSession(victimID).CancelSessionAndWait(teardownCtx)
		cancel()
		_ = victim.Close()
	}
}

func (s *Server) loadOrCreateSession(ctx context.Context, sessionID string, cwd string, additionalDirectories []string, mcpSets ...[]MCPServerConfig) (*Session, error) {
	sess, _, err := s.loadSession(ctx, sessionID, cwd, additionalDirectories, mcpSets...)
	return sess, err
}

// loadSession resolves an existing resident or persisted session and reports
// per-stage timings. A missing session is a Resource not found error rather
// than a freshly constructed empty session. A session that is already resident
// returns zeroed timings, which is itself the signal that no disk load or
// restore work happened on this request.
func (s *Server) loadSession(ctx context.Context, sessionID string, cwd string, additionalDirectories []string, mcpSets ...[]MCPServerConfig) (*Session, loadTimings, error) {
	return s.loadSessionWithFolders(ctx, sessionID, cwd, additionalDirectories, nil, mcpSets...)
}

func (s *Server) loadSessionWithFolders(ctx context.Context, sessionID string, cwd string, additionalDirectories []string, folders []AuthorizedFolder, mcpSets ...[]MCPServerConfig) (*Session, loadTimings, error) {
	var timings loadTimings
	var mcpServers []MCPServerConfig
	if len(mcpSets) > 0 {
		mcpServers = mcpSets[0]
	}
	s.mu.Lock()
	existing, ok := s.sessions[sessionID]
	currentDirectories := cloneDirectories(s.sessionDirectories[sessionID])
	currentFolders := cloneAuthorizedFolders(s.sessionFolders[sessionID])
	s.mu.Unlock()
	hadResident := ok
	if ok {
		if cwd != "" && existing.cwd != "" && !cwdMatches(existing.cwd, cwd) {
			return nil, timings, fmt.Errorf("session %q belongs to cwd %q, not %q", sessionID, existing.cwd, cwd)
		}
		if err := existing.matchMCPServers(mcpServers); err != nil {
			return nil, timings, err
		}
		foldersMatch := len(folders) == 0 && len(currentFolders) == 0 || sameAuthorizedFolders(currentFolders, folders)
		if sameDirectories(currentDirectories, additionalDirectories) && foldersMatch {
			s.mu.Lock()
			s.touchSessionLocked(sessionID)
			s.mu.Unlock()
			return existing, timings, nil
		}
		if sessionIsActive(existing) {
			return nil, timings, fmt.Errorf("session %q has an active prompt; workspace roots cannot change", sessionID)
		}
		if _, err := s.agents.ForSession(sessionID).CancelSessionAndWait(ctx); err != nil {
			return nil, timings, fmt.Errorf("cancel session subagents before workspace reconfiguration %q: %w", sessionID, err)
		}
		if err := existing.Close(); err != nil {
			return nil, timings, fmt.Errorf("close session %q before workspace reconfiguration: %w", sessionID, err)
		}
		s.mu.Lock()
		delete(s.sessions, sessionID)
		delete(s.sessionDirectories, sessionID)
		delete(s.sessionFolders, sessionID)
		s.removeSessionOrderLocked(sessionID)
		s.mu.Unlock()
	}

	var state session.State
	found := false
	if s.sessionService != nil {
		diskLoadStart := time.Now()
		loaded, exists, err := s.sessionService.Load(ctx, sessionID)
		timings.diskLoad = time.Since(diskLoadStart)
		if err != nil {
			return nil, timings, fmt.Errorf("load session state %q: %w", sessionID, err)
		}
		state, found = loaded, exists
	} else if !hadResident {
		return nil, timings, unknownSessionError(sessionID)
	}
	if !found && !hadResident {
		return nil, timings, unknownSessionError(sessionID)
	}
	if found && cwd != "" && state.WorkspaceKey != "" && !workspaceKeyMatches(cwd, state.WorkspaceKey) {
		return nil, timings, invalidParamsf("session %q belongs to another workspace", sessionID)
	}

	newSessionStart := time.Now()
	sess, err := s.newSessionWithFolders(ctx, sessionID, cwd, additionalDirectories, folders, mcpServers)
	timings.newSession = time.Since(newSessionStart)
	if err != nil {
		return nil, timings, err
	}
	if found {
		restoreStart := time.Now()
		if state.WorkspaceKey != "" {
			sess.workspaceKey = state.WorkspaceKey
		}
		if state.WorkspaceName != "" {
			sess.workspaceName = state.WorkspaceName
		}
		sess.title = strings.TrimSpace(state.Title)
		sess.systemPrompt = strings.TrimSpace(state.ClientSystemPrompt)
		sess.stateRevision = state.Revision
		sess.SetMessages(session.ToModelMessages(state.Messages))
		mode, err := permission.ParseMode(state.PermissionMode)
		if err != nil {
			return nil, timings, fmt.Errorf("session permission mode %q: %w", sessionID, err)
		}
		if err := sess.service.SetMode(mode); err != nil {
			return nil, timings, fmt.Errorf("restore session mode %q: %w", sessionID, err)
		}
		if strings.TrimSpace(state.ReasoningEffort) != "" {
			effort, parseErr := domain.ParseReasoningEffort(state.ReasoningEffort)
			if parseErr != nil {
				return nil, timings, fmt.Errorf("restore session reasoning %q: %w", sessionID, parseErr)
			}
			if err := sess.restoreReasoningEffort(effort); err != nil {
				return nil, timings, fmt.Errorf("restore session reasoning %q: %w", sessionID, err)
			}
		}
		if err := restoreSessionRuntime(ctx, s, sess, state); err != nil {
			return nil, timings, fmt.Errorf("restore session runtime %q: %w", sessionID, err)
		}
		if s.skillRegistry != nil && len(state.ActiveSkills) > 0 {
			for _, name := range state.ActiveSkills {
				_ = s.skillRegistry.Activate(name)
			}
		}
		timings.restore = time.Since(restoreStart)
	}
	s.mu.Lock()
	s.sessions[sessionID] = sess
	s.sessionDirectories[sessionID] = cloneDirectories(additionalDirectories)
	s.sessionFolders[sessionID] = cloneAuthorizedFolders(folders)
	s.touchSessionLocked(sessionID)
	s.mu.Unlock()
	s.evictIdleSessions(ctx, sessionID)
	return sess, timings, nil
}

// newSession retains the historic four-argument call shape used by package
// tests while allowing MCP configuration as an optional fifth argument. The
// fourth argument is the ACP full additional-root list; nil preserves the old
// no-extra-roots behavior.
func (s *Server) newSession(ctx context.Context, sessionID string, cwd string, additionalDirectories []string, mcpSets ...[]MCPServerConfig) (*Session, error) {
	return s.newSessionWithFolders(ctx, sessionID, cwd, additionalDirectories, nil, mcpSets...)
}

func (s *Server) newSessionWithFolders(ctx context.Context, sessionID string, cwd string, additionalDirectories []string, folders []AuthorizedFolder, mcpSets ...[]MCPServerConfig) (*Session, error) {
	var mcpServers []MCPServerConfig
	if len(mcpSets) > 0 {
		mcpServers = mcpSets[0]
	}
	registry := s.registry
	var mcpResource io.Closer
	switch {
	case s.sessionRegistryAccessFactory != nil:
		effectiveFolders := folders
		if len(effectiveFolders) == 0 {
			effectiveFolders, _ = parseAuthorizedFolders(cwd, additionalDirectories, nil)
		}
		created, err := s.sessionRegistryAccessFactory(sessionID, cwd, cloneAuthorizedFolders(effectiveFolders))
		if err != nil {
			return nil, fmt.Errorf("create registry for session %q: %w", sessionID, err)
		}
		registry = created
	case s.sessionRegistryFactory != nil:
		created, err := s.sessionRegistryFactory(sessionID, cwd, cloneDirectories(additionalDirectories))
		if err != nil {
			return nil, fmt.Errorf("create registry for session %q: %w", sessionID, err)
		}
		registry = created
	}
	if len(mcpServers) > 0 {
		if s.mcpRegistryConfigurer == nil {
			return nil, fmt.Errorf("configure MCP servers for session %q: MCP server configuration is not available", sessionID)
		}
		resource, err := s.mcpRegistryConfigurer(ctx, cwd, registry, cloneMCPServerConfigs(mcpServers))
		if err != nil {
			return nil, fmt.Errorf("configure MCP servers for session %q: %w", sessionID, err)
		}
		mcpResource = resource
	}
	if s.supportsClientTerminal() {
		if original, ok := registry.Lookup(tool.NameBash); ok {
			handler := clientTerminalBashHandler{
				server: s, sessionID: sessionID, cwd: cwd, definition: original.Definition(),
			}
			if overlaid, err := tool.NewOverlayRegistry(registry, handler); err == nil {
				registry = overlaid
			}
		}
	}
	if s.questions != nil {
		if registrar, ok := registry.(tool.Registrar); ok {
			_ = registrar.Register(questiontool.NewAskQuestion(s.questions.prompter(sessionID)))
		}
	}
	service, err := s.service.CloneWithRegistry(registry)
	if err != nil {
		if mcpResource != nil {
			_ = mcpResource.Close()
		}
		return nil, fmt.Errorf("%w: clone session tool-call service: %v", ErrInvalidServer, err)
	}
	if len(folders) > 0 {
		primaryWritable, extraWritable := writableRootsFromFolders(cwd, folders)
		service.SetAuthorizedRoots(primaryWritable, extraWritable...)
	} else {
		service.SetAuthorizedRoots(cwd, additionalDirectories...)
	}
	var runner app.Conversation
	if s.runnerFactory != nil {
		created, err := s.runnerFactory(service)
		if err != nil {
			if mcpResource != nil {
				_ = mcpResource.Close()
			}
			return nil, fmt.Errorf("create runner for session %q: %w", sessionID, err)
		}
		runner = created
	}
	sess := NewSession(sessionID, cwd, service, registry, runner, s.sessionService, s.agents.ForSession(sessionID))
	sess.skillRegistry = s.skillRegistry
	bindSessionRuntime(s, sess)
	// Without a prompt, ask/auto mode denies every non-statically-allowed call.
	// Install either the ACP reverse request or an explicit policy denial so
	// disabled interactive review reports why the request was blocked.
	if s.permissions != nil {
		var prompt permission.Prompt = disabledInteractiveReviewPrompt
		if s.interactiveReviewEnabled() {
			prompt = s.permissions.prompt(sessionID)
		}
		service.SetPrompt(prompt)
		sess.agents.SetPrompt(prompt)
	}
	sess.mcpServers = cloneMCPServerConfigs(mcpServers)
	sess.resource = mcpResource
	sess.setServerNotifier(s.notifyClient)
	sess.setClientCapabilities(s.clientCapabilitiesSnapshot())
	return sess, nil
}

func (s *Server) listSessions(ctx context.Context, cwd string) ([]SessionInfo, error) {
	s.mu.Lock()
	seen := make(map[string]bool)
	activeIndexes := make(map[string]int, len(s.sessions))
	list := make([]SessionInfo, 0, len(s.sessions))
	for id, sess := range s.sessions {
		if cwd != "" && sess.cwd != "" && sess.cwd != cwd {
			continue
		}
		seen[id] = true
		preview := session.Preview(session.FromModelMessages(sess.Messages()))
		activeIndexes[id] = len(list)
		title := strings.TrimSpace(sess.Title())
		if title == "" {
			title = sessionListTitle(id, sess.workspaceName, preview)
		}
		list = append(list, SessionInfo{
			SessionID:             id,
			Cwd:                   sess.cwd,
			AdditionalDirectories: cloneDirectories(s.sessionDirectories[id]),
			Title:                 title,
			WorkspaceKey:          sess.workspaceKey,
			WorkspaceName:         sess.workspaceName,
		})
	}
	s.mu.Unlock()
	if s.sessionService != nil {
		options := app.SessionListOptions{}
		if cwd != "" {
			options.WorkspaceKey = session.WorkspaceKey(cwd)
		}
		summaries, err := s.sessionService.ListSummaries(ctx, options)
		if err != nil {
			return nil, fmt.Errorf("list session state: %w", err)
		}
		for _, summary := range summaries {
			if seen[summary.ID] {
				if index, ok := activeIndexes[summary.ID]; ok && !summary.UpdatedAt.IsZero() {
					list[index].UpdatedAt = summary.UpdatedAt.Format(time.RFC3339Nano)
				}
				continue
			}
			title := strings.TrimSpace(summary.Title)
			if title == "" {
				title = sessionListTitle(summary.ID, summary.WorkspaceName, summary.Preview)
			}
			sessionCwd := strings.TrimSpace(summary.WorkspacePath)
			if sessionCwd == "" {
				sessionCwd = cwd
			}
			list = append(list, SessionInfo{
				SessionID:     summary.ID,
				Cwd:           sessionCwd,
				Title:         title,
				WorkspaceKey:  summary.WorkspaceKey,
				WorkspaceName: summary.WorkspaceName,
				UpdatedAt:     summary.UpdatedAt.Format(time.RFC3339Nano),
			})
		}
	}
	return list, nil
}

const sessionListPageSize = 50

// listSessionsPage returns a deterministic cursor-paginated view of sessions.
func (s *Server) listSessionsPage(ctx context.Context, cwd, cursor string) (SessionListResult, error) {
	sessions, err := s.listSessions(ctx, cwd)
	if err != nil {
		return SessionListResult{}, err
	}
	sort.SliceStable(sessions, func(i, j int) bool {
		left, leftErr := time.Parse(time.RFC3339Nano, sessions[i].UpdatedAt)
		right, rightErr := time.Parse(time.RFC3339Nano, sessions[j].UpdatedAt)
		if leftErr == nil && rightErr == nil && !left.Equal(right) {
			return left.After(right)
		}
		return sessions[i].SessionID < sessions[j].SessionID
	})
	start := 0
	if cursor = strings.TrimSpace(cursor); cursor != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || len(decoded) == 0 {
			return SessionListResult{}, invalidParamsf("invalid session/list cursor")
		}
		lastID := string(decoded)
		found := -1
		for i := range sessions {
			if sessions[i].SessionID == lastID {
				found = i
				break
			}
		}
		if found < 0 {
			return SessionListResult{}, invalidParamsf("invalid session/list cursor")
		}
		start = found + 1
	}
	end := start + sessionListPageSize
	nextCursor := ""
	if end < len(sessions) {
		nextCursor = base64.RawURLEncoding.EncodeToString([]byte(sessions[end-1].SessionID))
	} else if end > len(sessions) {
		end = len(sessions)
	}
	if start > len(sessions) {
		start = len(sessions)
	}
	return SessionListResult{Sessions: sessions[start:end], NextCursor: nextCursor}, nil
}

// setSessionTitle stores a client-provided title for a resident or persisted
// session. It does not resume an inactive session.
func (s *Server) setSessionTitle(ctx context.Context, sessionID, title string) (SessionSetTitleResult, *RPCNotification, error) {
	sessionID = strings.TrimSpace(sessionID)
	title = strings.TrimSpace(title)
	if sessionID == "" {
		return SessionSetTitleResult{}, nil, invalidParamsf("sessionId is required")
	}
	if title == "" {
		return SessionSetTitleResult{}, nil, invalidParamsf("title must be non-empty")
	}
	if s.isChildSession(sessionID) {
		return SessionSetTitleResult{}, nil, invalidParamsf("session %q is a subagent child session; session/set_title is restricted", sessionID)
	}
	if sess, ok := s.lookupSession(sessionID); ok {
		sess.SetTitle(title)
		if err := sess.saveStateDetached(ctx); err != nil {
			return SessionSetTitleResult{}, nil, fmt.Errorf("save session %q: %w", sessionID, err)
		}
		notify := &RPCNotification{JSONRPC: "2.0", Method: "session/update", Params: map[string]any{
			"sessionId": sessionID,
			"update": map[string]any{
				"sessionUpdate": "session_info_update",
				"title":         title,
				"updatedAt":     time.Now().UTC().Format(time.RFC3339Nano),
			},
		}}
		return SessionSetTitleResult{Title: title}, notify, nil
	}
	if s.sessionService == nil {
		return SessionSetTitleResult{}, nil, unknownSessionError(sessionID)
	}
	state, found, err := s.sessionService.LoadMetadata(ctx, sessionID)
	if err != nil {
		return SessionSetTitleResult{}, nil, fmt.Errorf("load session state %q: %w", sessionID, err)
	}
	if !found {
		return SessionSetTitleResult{}, nil, unknownSessionError(sessionID)
	}
	state.Title = title
	if err := s.sessionService.Save(ctx, sessionID, state); err != nil {
		return SessionSetTitleResult{}, nil, fmt.Errorf("save session %q: %w", sessionID, err)
	}
	return SessionSetTitleResult{Title: title}, nil, nil
}

func sessionListTitle(id, workspaceName, preview string) string {
	if preview = strings.TrimSpace(preview); preview != "" {
		return preview
	}
	if workspaceName = strings.TrimSpace(workspaceName); workspaceName != "" {
		return workspaceName
	}
	return "Session " + id
}

func (s *Server) rememberClientTerminal(sessionID, terminalID string) {
	if strings.TrimSpace(sessionID) == "" || strings.TrimSpace(terminalID) == "" {
		return
	}
	s.clientTerminalsMu.Lock()
	if s.clientTerminals == nil {
		s.clientTerminals = make(map[string][]string)
	}
	s.clientTerminals[sessionID] = append(s.clientTerminals[sessionID], terminalID)
	s.clientTerminalsMu.Unlock()
}

func (s *Server) releaseClientTerminals(ctx context.Context, sessionID string) {
	s.clientTerminalsMu.Lock()
	ids := s.clientTerminals[sessionID]
	delete(s.clientTerminals, sessionID)
	s.clientTerminalsMu.Unlock()
	for _, id := range ids {
		_ = s.ReleaseTerminal(ctx, sessionID, id)
	}
}

func (s *Server) closeSession(ctx context.Context, sessionID string) error {
	s.mu.Lock()
	sess, ok := s.sessions[sessionID]
	if ok {
		delete(s.sessions, sessionID)
		delete(s.sessionDirectories, sessionID)
		delete(s.sessionFolders, sessionID)
		s.removeSessionOrderLocked(sessionID)
	}
	s.mu.Unlock()
	if !ok || sess == nil {
		// Closing a session that is not active is idempotent per ACP v1.
		return nil
	}

	sess.Cancel()
	if _, err := s.agents.ForSession(sessionID).CancelSessionAndWait(ctx); err != nil {
		return fmt.Errorf("cancel session subagents %q: %w", sessionID, err)
	}
	if err := sess.WaitPrompt(ctx); err != nil {
		return fmt.Errorf("wait for session %q prompt cancellation: %w", sessionID, err)
	}
	s.releaseClientTerminals(ctx, sessionID)
	if err := sess.Close(); err != nil {
		return fmt.Errorf("close session %q: %w", sessionID, err)
	}
	return nil
}

func (s *Server) deleteSession(ctx context.Context, sessionID string) error {
	s.mu.Lock()
	_, active := s.sessions[sessionID]
	s.mu.Unlock()

	if s.sessionService != nil {
		if err := s.sessionService.Delete(ctx, sessionID); err != nil {
			return fmt.Errorf("delete session state %q: %w", sessionID, err)
		}
	}
	if active {
		if err := s.closeSession(ctx, sessionID); err != nil {
			return err
		}
		return nil
	}
	if _, err := s.agents.ForSession(sessionID).CancelSessionAndWait(ctx); err != nil {
		return fmt.Errorf("cancel session subagents %q: %w", sessionID, err)
	}
	return nil
}

func (s *Server) closeSessions() {
	s.mu.Lock()
	sessions := make([]*Session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		sessions = append(sessions, sess)
	}
	s.mu.Unlock()
	for _, sess := range sessions {
		_ = sess.Close()
	}
}

func cwdMatches(a, b string) bool {
	if a == b {
		return true
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	resolvedA, errA := filepath.EvalSymlinks(a)
	resolvedB, errB := filepath.EvalSymlinks(b)
	if errA == nil && errB == nil && (resolvedA == resolvedB || filepath.Clean(resolvedA) == filepath.Clean(resolvedB)) {
		return true
	}
	return false
}

func workspaceKeyMatches(cwd, expectedKey string) bool {
	if expectedKey == "" || cwd == "" {
		return true
	}
	clean := filepath.Clean(cwd)
	if session.WorkspaceKey(clean) == expectedKey {
		return true
	}
	if resolved, err := filepath.EvalSymlinks(clean); err == nil && resolved != clean {
		if session.WorkspaceKey(resolved) == expectedKey {
			return true
		}
	}
	if target, err := os.Readlink(clean); err == nil {
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(clean), target)
		}
		target = filepath.Clean(target)
		if session.WorkspaceKey(target) == expectedKey {
			return true
		}
		if resolvedTarget, err := filepath.EvalSymlinks(target); err == nil && resolvedTarget != target {
			if session.WorkspaceKey(resolvedTarget) == expectedKey {
				return true
			}
		}
	}
	return false
}
