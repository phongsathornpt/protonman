package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/session"
	"github.com/phongsathornpt/protonman/packages/shared/buildinfo"
)

func (s *Server) advertisedSessionCapabilities() SessionCapabilities {
	capabilities := SessionCapabilities{
		List:   &struct{}{},
		Resume: &struct{}{},
		Delete: &struct{}{},
		Close:  &struct{}{},
	}
	if feature, ok := stableFeature("session/additional_directories"); ok && feature.Advertised && (s.sessionRegistryAccessFactory != nil || s.sessionRegistryFactory != nil) {
		capabilities.AdditionalDirectories = &struct{}{}
	}
	if feature, ok := stableFeature("session/set_title"); ok && feature.Advertised {
		capabilities.Title = &SessionTitleCapabilities{}
	}
	if feature, ok := stableFeature("session/options"); ok && feature.Advertised {
		capabilities.Options = &SessionOptionsCapabilities{}
	}
	if feature, ok := stableFeature("session/system_prompt"); ok && feature.Advertised {
		capabilities.SystemPrompt = &SessionSystemPromptCapabilities{}
	}
	return capabilities
}

func (s *Server) dispatch(ctx context.Context, request RPCRequest, output io.Writer) (any, *RPCNotification, error) {
	request.Method = canonicalMethodName(request.Method)
	switch request.Method {
	case "initialize":
		if err := requireParamsFields(request.Params, "protocolVersion"); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("initialize params: %w", err))
		}
		var params InitializeParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("decode initialize: %w", err))
		}
		if params.ProtocolVersion <= 0 {
			return nil, nil, invalidParams(fmt.Errorf("protocolVersion must be positive"))
		}
		s.mu.Lock()
		s.clientCapabilities = params.ClientCapabilities
		s.initialized = true
		sessions := make([]*Session, 0, len(s.sessions))
		for _, sess := range s.sessions {
			sessions = append(sessions, sess)
		}
		s.mu.Unlock()
		for _, sess := range sessions {
			sess.setClientCapabilities(params.ClientCapabilities)
		}
		return InitializeResult{
			ProtocolVersion: ProtocolVersion,
			AgentCapabilities: AgentCapabilities{
				LoadSession:         true,
				PromptCapabilities:  PromptCapabilities{Image: true, Audio: false, EmbeddedContext: true},
				SessionCapabilities: s.advertisedSessionCapabilities(),
				MCPCapabilities:     MCPCapabilities{HTTP: false, SSE: false},
				Auth: &AgentAuthCapabilities{
					Status: &AuthStatusCapabilities{},
					Logout: &LogoutCapabilities{},
				},
			},
			AgentInfo:   ImplementationInfo{Name: "proton", Title: "Protonman AI Coding Agent", Version: buildinfo.Version()},
			AuthMethods: s.authMethods(),
		}, nil, nil
	case "session/new":
		if err := s.requireAuthenticated(ctx); err != nil {
			return nil, nil, err
		}
		if err := requireParamsFields(request.Params, "cwd", "mcpServers"); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("session/new params: %w", err))
		}
		var params SessionNewParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("decode session/new: %w", err))
		}
		cwd, directories, err := normalizeSessionDirectories(params.Cwd, params.AdditionalDirectories)
		if err != nil {
			return nil, nil, invalidParams(fmt.Errorf("session/new workspace roots: %w", err))
		}
		folders, err := parseAuthorizedFolders(cwd, directories, params.Meta)
		if err != nil {
			return nil, nil, invalidParams(fmt.Errorf("session/new folder permissions: %w", err))
		}
		if err := validateMCPServerConfigs(params.MCPServers); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("session/new MCP servers: %w", err))
		}
		if err := validateInitialConfigOptions(params.ConfigOptions, s.supportsBooleanConfigOptions()); err != nil {
			return nil, nil, err
		}
		systemPrompt, err := normalizeSystemPrompt(params.SystemPrompt)
		if err != nil {
			return nil, nil, err
		}
		sessionID := session.NewID(cwd)
		sess, err := s.newSessionWithFolders(ctx, sessionID, cwd, directories, folders, params.MCPServers)
		if err != nil {
			return nil, nil, err
		}
		s.mu.Lock()
		s.sessions[sessionID] = sess
		s.sessionDirectories[sessionID] = cloneDirectories(directories)
		s.sessionFolders[sessionID] = cloneAuthorizedFolders(folders)
		s.touchSessionLocked(sessionID)
		s.mu.Unlock()
		s.evictIdleSessions(ctx, sessionID)
		if params.SystemPrompt != nil {
			sess.SetSystemPrompt(systemPrompt)
		}
		s.applyInitialConfigOptions(ctx, sess, params.ConfigOptions)
		notify := &RPCNotification{JSONRPC: "2.0", Method: "session/update", Params: map[string]any{"sessionId": sessionID, "update": map[string]any{"sessionUpdate": "available_commands_update", "availableCommands": DefaultAvailableCommands()}}}
		return SessionNewResult{SessionID: sessionID, Modes: DefaultSessionModes(sess.service.Mode().String()), ConfigOptions: s.sessionConfigOptions(ctx, sess)}, notify, nil
	case "session/options":
		if err := requireParamsFields(request.Params, "cwd"); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("session/options params: %w", err))
		}
		var params SessionOptionsParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("decode session/options: %w", err))
		}
		result, err := s.sessionOptions(ctx, params)
		if err != nil {
			return nil, nil, err
		}
		return result, nil, nil
	case "session/load":
		if err := requireParamsFields(request.Params, "sessionId", "cwd", "mcpServers"); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("session/load params: %w", err))
		}
		var params SessionLoadParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("decode session/load: %w", err))
		}
		params.SessionID = strings.TrimSpace(params.SessionID)
		if params.SessionID == "" {
			return nil, nil, invalidParams(errors.New("sessionId is required"))
		}
		if err := s.rejectChildSessionMethod(params.SessionID, "session/load"); err != nil {
			return nil, nil, err
		}
		cwd, directories, err := normalizeSessionDirectories(params.Cwd, params.AdditionalDirectories)
		if err != nil {
			return nil, nil, invalidParams(fmt.Errorf("session/load workspace roots: %w", err))
		}
		folders, err := parseAuthorizedFolders(cwd, directories, params.Meta)
		if err != nil {
			return nil, nil, invalidParams(fmt.Errorf("session/load folder permissions: %w", err))
		}
		if err := validateMCPServerConfigs(params.MCPServers); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("session/load MCP servers: %w", err))
		}
		if err := validateInitialConfigOptions(params.ConfigOptions, s.supportsBooleanConfigOptions()); err != nil {
			return nil, nil, err
		}
		systemPrompt, err := normalizeSystemPrompt(params.SystemPrompt)
		if err != nil {
			return nil, nil, err
		}
		loadStart := time.Now()
		sess, timings, err := s.loadSessionWithFolders(ctx, params.SessionID, cwd, directories, folders, params.MCPServers)
		if err != nil {
			return nil, nil, err
		}
		if params.SystemPrompt != nil {
			sess.SetSystemPrompt(systemPrompt)
			if err := sess.saveStateDetached(ctx); err != nil {
				return nil, nil, fmt.Errorf("save session %q: %w", params.SessionID, err)
			}
		}
		s.applyInitialConfigOptions(ctx, sess, params.ConfigOptions)
		timings.sessionLoad = time.Since(loadStart)
		replayStart := time.Now()
		replayMessages := 0
		if err := sess.ReplayHistory(func(notification RPCNotification) error {
			replayMessages++
			return WriteJSON(output, &s.writeMu, notification)
		}); err != nil {
			return nil, nil, err
		}
		timings.replay = time.Since(replayStart)
		timings.replayMessages = replayMessages
		deferModelDiscovery := sessionLoadDefersModelDiscovery(params.Meta)
		configStart := time.Now()
		configOptions := s.sessionConfigOptionsWithModelDiscovery(ctx, sess, !deferModelDiscovery)
		timings.configOptions = time.Since(configStart)
		timings.total = time.Since(loadStart)
		result := SessionLoadResult{
			Modes:         DefaultSessionModes(sess.service.Mode().String()),
			ConfigOptions: configOptions,
		}
		if timingEnabled() {
			result.Meta = timings.meta()
		}
		return result, nil, nil
	case "session/resume":
		if err := requireParamsFields(request.Params, "sessionId", "cwd"); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("session/resume params: %w", err))
		}
		var params SessionResumeParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("decode session/resume: %w", err))
		}
		params.SessionID = strings.TrimSpace(params.SessionID)
		if params.SessionID == "" {
			return nil, nil, invalidParams(errors.New("sessionId is required"))
		}
		if err := s.rejectChildSessionMethod(params.SessionID, "session/resume"); err != nil {
			return nil, nil, err
		}
		cwd, directories, err := normalizeSessionDirectories(params.Cwd, params.AdditionalDirectories)
		if err != nil {
			return nil, nil, invalidParams(fmt.Errorf("session/resume workspace roots: %w", err))
		}
		folders, err := parseAuthorizedFolders(cwd, directories, params.Meta)
		if err != nil {
			return nil, nil, invalidParams(fmt.Errorf("session/resume folder permissions: %w", err))
		}
		if err := validateMCPServerConfigs(params.MCPServers); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("session/resume MCP servers: %w", err))
		}
		if err := validateInitialConfigOptions(params.ConfigOptions, s.supportsBooleanConfigOptions()); err != nil {
			return nil, nil, err
		}
		systemPrompt, err := normalizeSystemPrompt(params.SystemPrompt)
		if err != nil {
			return nil, nil, err
		}
		sess, _, err := s.loadSessionWithFolders(ctx, params.SessionID, cwd, directories, folders, params.MCPServers)
		if err != nil {
			return nil, nil, err
		}
		if params.SystemPrompt != nil {
			sess.SetSystemPrompt(systemPrompt)
			if err := sess.saveStateDetached(ctx); err != nil {
				return nil, nil, fmt.Errorf("save session %q: %w", params.SessionID, err)
			}
		}
		s.applyInitialConfigOptions(ctx, sess, params.ConfigOptions)
		return SessionResumeResult{Modes: DefaultSessionModes(sess.service.Mode().String()), ConfigOptions: s.sessionConfigOptions(ctx, sess)}, nil, nil
	case "session/set_mode":
		var params SessionSetModeParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("decode session/set_mode: %w", err))
		}
		params.SessionID = strings.TrimSpace(params.SessionID)
		if params.SessionID == "" {
			return nil, nil, invalidParams(errors.New("sessionId is required"))
		}
		if err := s.rejectChildSessionMethod(params.SessionID, "session/set_mode"); err != nil {
			return nil, nil, err
		}
		sess, ok := s.lookupSession(params.SessionID)
		if !ok {
			return nil, nil, unknownSessionError(params.SessionID)
		}
		mode, err := permission.ParseMode(params.ModeID)
		if err != nil {
			return nil, nil, invalidParams(fmt.Errorf("invalid mode %q: %w", params.ModeID, err))
		}
		if err := sess.service.SetMode(mode); err != nil {
			return nil, nil, fmt.Errorf("set session mode: %w", err)
		}
		sess.agents.SetPermissionMode(mode)
		sess.mu.Lock()
		settings := sessionRuntimeForLocked(sess)
		modeID := mode.String()
		if mode == permission.ModeDeny {
			modeID = "plan"
		}
		settings.PermissionMode = modeID
		storeSessionRuntime(sess, settings)
		sess.mu.Unlock()
		if err := sess.saveStateDetached(ctx); err != nil {
			return nil, nil, fmt.Errorf("save session %q: %w", params.SessionID, err)
		}
		notify := &RPCNotification{JSONRPC: "2.0", Method: "session/update", Params: map[string]any{"sessionId": params.SessionID, "update": map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": modeID}}}
		return map[string]any{}, notify, nil
	case "session/cancel":
		var params SessionCancelParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("decode session/cancel: %w", err))
		}
		params.SessionID = strings.TrimSpace(params.SessionID)
		if params.SessionID == "" {
			return nil, nil, invalidParams(errors.New("sessionId is required"))
		}
		sess, ok := s.lookupSession(params.SessionID)
		if !ok {
			if s.isChildSession(params.SessionID) {
				if err := s.agents.CancelAgent(params.SessionID); err != nil {
					return nil, nil, fmt.Errorf("cancel child session %q: %w", params.SessionID, err)
				}
				return map[string]any{}, nil, nil
			}
			return nil, nil, unknownSessionError(params.SessionID)
		}
		sess.Cancel()
		return map[string]any{}, nil, nil
	case "session/close":
		var params SessionCloseParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("decode session/close: %w", err))
		}
		params.SessionID = strings.TrimSpace(params.SessionID)
		if params.SessionID == "" {
			return nil, nil, invalidParams(errors.New("sessionId is required"))
		}
		if err := s.rejectChildSessionMethod(params.SessionID, "session/close"); err != nil {
			return nil, nil, err
		}
		if err := s.closeSession(ctx, params.SessionID); err != nil {
			return nil, nil, err
		}
		return map[string]any{}, nil, nil
	case "session/list":
		var params SessionListParams
		if len(request.Params) > 0 {
			if err := json.Unmarshal(request.Params, &params); err != nil {
				return nil, nil, invalidParams(fmt.Errorf("decode session/list: %w", err))
			}
		}
		result, err := s.listSessionsPage(ctx, params.Cwd, params.Cursor)
		if err != nil {
			return nil, nil, err
		}
		return result, nil, nil
	case "session/set_title":
		if err := requireParamsFields(request.Params, "sessionId", "title"); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("session/set_title params: %w", err))
		}
		var params SessionSetTitleParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("decode session/set_title: %w", err))
		}
		result, notify, err := s.setSessionTitle(ctx, params.SessionID, params.Title)
		return result, notify, err
	case methodSessionContext:
		var params ProtonmanSessionContextParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("decode %s: %w", methodSessionContext, err))
		}
		result, err := s.sessionContext(ctx, params.SessionID)
		return result, nil, err
	case methodSessionMemory:
		var params ProtonmanSessionMemoryParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("decode %s: %w", methodSessionMemory, err))
		}
		result, err := s.sessionMemory(ctx, params.SessionID)
		return result, nil, err
	case methodSessionMemoryForget:
		var params ProtonmanSessionMemoryForgetParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("decode %s: %w", methodSessionMemoryForget, err))
		}
		result, err := s.sessionMemoryForget(ctx, params)
		return result, nil, err
	case methodSessionSkills:
		var params ProtonmanSessionSkillsParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("decode %s: %w", methodSessionSkills, err))
		}
		result, err := s.sessionSkills(ctx, params.SessionID)
		return result, nil, err
	case methodSessionSkillsToggle:
		var params ProtonmanSessionSkillToggleParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("decode %s: %w", methodSessionSkillsToggle, err))
		}
		result, err := s.sessionSkillToggle(ctx, params)
		return result, nil, err
	case "session/delete":
		var params SessionDeleteParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("decode session/delete: %w", err))
		}
		params.SessionID = strings.TrimSpace(params.SessionID)
		if params.SessionID == "" {
			return nil, nil, invalidParams(errors.New("sessionId is required"))
		}
		if err := s.rejectChildSessionMethod(params.SessionID, "session/delete"); err != nil {
			return nil, nil, err
		}
		if err := s.deleteSession(ctx, params.SessionID); err != nil {
			return nil, nil, err
		}
		return map[string]any{}, nil, nil
	case "authenticate":
		if err := requireParamsFields(request.Params, "methodId"); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("authenticate params: %w", err))
		}
		var params AuthenticateParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, nil, invalidParams(fmt.Errorf("decode authenticate: %w", err))
		}
		if err := s.authenticateMethod(ctx, params.MethodID); err != nil {
			return nil, nil, err
		}
		status, err := s.authStatus(ctx)
		if err != nil {
			return nil, nil, err
		}
		return map[string]any{}, authStatusNotification(status), nil
	case "logout":
		if err := s.logout(ctx); err != nil {
			return nil, nil, err
		}
		status, err := s.authStatus(ctx)
		if err != nil {
			return nil, nil, err
		}
		return map[string]any{}, authStatusNotification(status), nil
	case "auth/status":
		status, err := s.authStatus(ctx)
		if err != nil {
			return nil, nil, err
		}
		return status, nil, nil
	default:
		return nil, nil, fmt.Errorf("%w: method %q is not supported", ErrMethodNotSupported, request.Method)
	}
}

func sessionLoadDefersModelDiscovery(meta Meta) bool {
	// The desktop refreshes runtime options asynchronously after transcript load.
	// Let it opt out of network model discovery on this latency-sensitive request.
	var options struct {
		DeferModelDiscovery bool `json:"deferModelDiscovery"`
	}
	return json.Unmarshal(meta["protonman"], &options) == nil && options.DeferModelDiscovery
}

// requireParamsFields validates that required ACP request properties are
// physically present and not JSON null. Go's zero values alone cannot
// distinguish an omitted required field from a legitimate empty value.
func requireParamsFields(params json.RawMessage, fields ...string) error {
	trimmed := bytes.TrimSpace(params)
	if len(trimmed) == 0 {
		return errors.New("params is required")
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &object); err != nil {
		return fmt.Errorf("params must be a JSON object: %w", err)
	}
	for _, field := range fields {
		value, ok := object[field]
		if !ok {
			return fmt.Errorf("%s is required", field)
		}
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fmt.Errorf("%s must not be null", field)
		}
	}
	return nil
}

func normalizeSystemPrompt(systemPrompt *SystemPrompt) (string, error) {
	if systemPrompt == nil {
		return "", nil
	}
	if strings.TrimSpace(systemPrompt.Mode) != "append" {
		return "", invalidParamsf("unsupported systemPrompt mode %q", systemPrompt.Mode)
	}
	if len(systemPrompt.Content) == 0 {
		return "", invalidParamsf("systemPrompt.content must not be empty")
	}
	parts := make([]string, 0, len(systemPrompt.Content))
	for i, block := range systemPrompt.Content {
		if block.Type != BlockTypeText || strings.TrimSpace(block.Text) == "" {
			return "", invalidParamsf("systemPrompt.content[%d] must be a non-empty text block", i)
		}
		parts = append(parts, strings.TrimSpace(block.Text))
	}
	return strings.Join(parts, "\n\n"), nil
}

func (s *Server) isChildSession(sessionID string) bool {
	if s == nil || !s.agents.Available() {
		return false
	}
	return s.agents.HasAgent(strings.TrimSpace(sessionID))
}

func (s *Server) rejectChildSessionMethod(sessionID, method string) error {
	if s.isChildSession(sessionID) {
		return invalidParamsf("session %q is a subagent child session; %s is restricted", sessionID, method)
	}
	return nil
}
