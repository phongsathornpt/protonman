package acp

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/internal/adapter/out/tool/question"
	"github.com/phongsathornpt/protonman/internal/app"
	"github.com/phongsathornpt/protonman/internal/core/permission"
	"github.com/phongsathornpt/protonman/internal/core/session"
	"github.com/phongsathornpt/protonman/internal/core/tool"
	"github.com/phongsathornpt/protonman/pkg/proton-sdk/domain"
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

// loadSession resolves or creates a session and reports per-stage timings.
// A session that is already resident returns zeroed timings, which is itself the
// signal that no disk load or restore work happened on this request.
func (s *Server) loadSession(ctx context.Context, sessionID string, cwd string, additionalDirectories []string, mcpSets ...[]MCPServerConfig) (*Session, loadTimings, error) {
	var timings loadTimings
	var mcpServers []MCPServerConfig
	if len(mcpSets) > 0 {
		mcpServers = mcpSets[0]
	}
	s.mu.Lock()
	existing, ok := s.sessions[sessionID]
	currentDirectories := cloneDirectories(s.sessionDirectories[sessionID])
	s.mu.Unlock()
	if ok {
		if cwd != "" && existing.cwd != "" && !cwdMatches(existing.cwd, cwd) {
			return nil, timings, fmt.Errorf("session %q belongs to cwd %q, not %q", sessionID, existing.cwd, cwd)
		}
		if err := existing.matchMCPServers(mcpServers); err != nil {
			return nil, timings, err
		}
		if sameDirectories(currentDirectories, additionalDirectories) {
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
		s.removeSessionOrderLocked(sessionID)
		s.mu.Unlock()
	}

	newSessionStart := time.Now()
	sess, err := s.newSession(ctx, sessionID, cwd, additionalDirectories, mcpServers)
	timings.newSession = time.Since(newSessionStart)
	if err != nil {
		return nil, timings, err
	}
	if s.sessionService != nil {
		diskLoadStart := time.Now()
		state, found, err := s.sessionService.Load(ctx, sessionID)
		timings.diskLoad = time.Since(diskLoadStart)
		if err != nil {
			return nil, timings, fmt.Errorf("load session state %q: %w", sessionID, err)
		}
		if found {
			restoreStart := time.Now()
			if cwd != "" && state.WorkspaceKey != "" && !workspaceKeyMatches(cwd, state.WorkspaceKey) {
				return nil, timings, fmt.Errorf("session %q belongs to another workspace", sessionID)
			}
			if state.WorkspaceKey != "" {
				sess.workspaceKey = state.WorkspaceKey
			}
			if state.WorkspaceName != "" {
				sess.workspaceName = state.WorkspaceName
			}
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
	}
	s.mu.Lock()
	s.sessions[sessionID] = sess
	s.sessionDirectories[sessionID] = cloneDirectories(additionalDirectories)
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
	var mcpServers []MCPServerConfig
	if len(mcpSets) > 0 {
		mcpServers = mcpSets[0]
	}
	registry := s.registry
	var mcpResource io.Closer
	if s.sessionRegistryFactory != nil {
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
	// Without a prompt, ask/auto mode denies every non-statically-allowed call
	// with "no permission prompt is configured". Install the ACP reverse request
	// for this session and its subagents so delegated work asks the same client.
	if s.permissions != nil {
		prompt := s.permissions.prompt(sessionID)
		service.SetPrompt(prompt)
		sess.agents.SetPrompt(prompt)
	}
	sess.mcpServers = cloneMCPServerConfigs(mcpServers)
	sess.resource = mcpResource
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
		list = append(list, SessionInfo{
			SessionID:             id,
			Cwd:                   sess.cwd,
			AdditionalDirectories: cloneDirectories(s.sessionDirectories[id]),
			Title:                 sessionListTitle(id, sess.workspaceName, preview),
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
			list = append(list, SessionInfo{
				SessionID:     summary.ID,
				Cwd:           cwd,
				Title:         sessionListTitle(summary.ID, summary.WorkspaceName, summary.Preview),
				WorkspaceKey:  summary.WorkspaceKey,
				WorkspaceName: summary.WorkspaceName,
				UpdatedAt:     summary.UpdatedAt.Format(time.RFC3339Nano),
			})
		}
	}
	return list, nil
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

func (s *Server) closeSession(ctx context.Context, sessionID string) error {
	s.mu.Lock()
	sess, ok := s.sessions[sessionID]
	if ok {
		delete(s.sessions, sessionID)
		delete(s.sessionDirectories, sessionID)
		s.removeSessionOrderLocked(sessionID)
	}
	s.mu.Unlock()
	if !ok || sess == nil {
		return fmt.Errorf("unknown session %q", sessionID)
	}

	sess.Cancel()
	if _, err := s.agents.ForSession(sessionID).CancelSessionAndWait(ctx); err != nil {
		return fmt.Errorf("cancel session subagents %q: %w", sessionID, err)
	}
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
