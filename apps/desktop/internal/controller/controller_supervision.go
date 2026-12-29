//go:build desktop_wails

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/buildinfo"
	"github.com/phongsathornpt/protonman/packages/shared/failure"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

func (c *controller) run() {
	c.spawn(func() { c.superviseProtonman() })
	c.spawn(func() { c.startAutoStartCLIAgents() })
	<-c.context().Done()
}

func (c *controller) superviseProtonman() {
	profile := c.profile
	delay := reconnectInitialDelay
	for {
		if c.context().Err() != nil {
			return
		}
		c.setConnection(ConnectionConnecting, "Starting "+profile.DisplayName+"\u2026")
		var startedClient atomic.Pointer[acpclient.Client]
		client, err := acpclient.StartCommand(c.context(), CommandSpecForACPAgent(profile), func(event acpclient.Event) {
			if current := startedClient.Load(); current != nil {
				c.handleACPEventFrom(current, event)
			}
		})
		if err != nil {
			c.setConnection(ConnectionReconnecting, "Start failed \u00b7 "+compactError(err))
			if !waitForReconnect(c.context(), delay) {
				return
			}
			delay = nextReconnectDelay(delay)
			continue
		}
		startedClient.Store(client)

		features, version, protocolVersion, err := initializeACPWithInfo(c.context(), client, initializeACPParams())
		if err != nil {
			log.Printf("desktop controller: ACP initialize failed for %s: %v", profile.ID, err)
			_ = client.Close()
			if c.context().Err() != nil {
				return
			}
			c.setConnection(ConnectionReconnecting, "Connection failed \u00b7 "+compactError(err))
			if !waitForReconnect(c.ctx, delay) {
				return
			}
			delay = nextReconnectDelay(delay)
			continue
		}
		c.setFeatures(features)
		c.mu.Lock()
		c.ensureCLIAgentsLocked()
		if rt := c.cliAgents[ProtonmanAgentID]; rt != nil {
			rt.version = version
			rt.protocolVersion = protocolVersion
		}
		c.mu.Unlock()
		c.attachAgentRequestHandlers(client)

		c.setClient(client)
		connectedAt := time.Now()
		if err := c.refreshSessions(client); err != nil {
			if isACPMethodNotFound(err) {
				c.setStatus("Connected \u00b7 session list unavailable")
			} else {
				log.Printf("desktop controller: session refresh failed for %s: %v", profile.ID, err)
				c.setStatus("Connected \u00b7 session refresh failed")
			}
		}
		c.resumeKnownSessions(client)

		select {
		case <-c.context().Done():
			_ = client.Close()
			return
		case <-client.Done():
		}

		log.Printf("desktop controller: ACP client disconnected for %s", profile.ID)
		c.markDisconnected(client)
		if c.context().Err() != nil {
			return
		}
		if time.Since(connectedAt) >= 5*time.Second {
			delay = reconnectInitialDelay
		}
		if !waitForReconnect(c.context(), delay) {
			return
		}
		delay = nextReconnectDelay(delay)
	}
}

func (c *controller) refreshSessions(client agentTransport) error {
	return c.refreshSessionsForAgent(client, ProtonmanAgentID)
}

func (c *controller) refreshSessionsForAgent(client agentTransport, agentID string) error {
	c.mu.RLock()
	supported := c.supportsSessionListForAgentLocked(agentID)
	c.mu.RUnlock()
	if !supported {
		if agentID == ProtonmanAgentID {
			c.setStatus("Connected · session list unavailable")
		}
		c.mu.Lock()
		c.sessionsLoaded = true
		c.sessionsLoading = false
		c.sessionsError = ""
		c.revision++
		c.mu.Unlock()
		c.notify()
		return nil
	}
	isPrimary := !isCLIAgent(agentID)
	if isPrimary {
		c.mu.Lock()
		c.sessionsLoading = true
		c.sessionsError = ""
		c.revision++
		c.mu.Unlock()
		c.notify()
	}
	defer c.lockSessionForAgent(agentID)()
	callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
	defer cancel()
	remoteSessions, err := listAllACPSessions(callCtx, client)
	if err != nil {
		c.mu.Lock()
		if isPrimary {
			c.sessionsLoading = false
			c.sessionsLoaded = true
			c.sessionsError = compactError(err)
		} else {
			c.markAgentAuthRequiredLocked(agentID, err)
			c.snapshotCache = SnapshotCache{}
		}
		c.revision++
		c.mu.Unlock()
		c.notify()
		return err
	}
	c.mu.RLock()
	candidates := workspaceCandidates(c.state, c.state.ActiveProjectID)
	c.mu.RUnlock()
	defaultWorkspace, _ := resolveSessionWorkspace(candidates)

	c.mu.Lock()
	if c.clientForAgentLocked(agentID) != client {
		c.sessionsLoading = false
		c.mu.Unlock()
		return errSessionHistoryClientChanged
	}
	next := projectSessions(c.state, agentID, remoteSessions, defaultWorkspace)
	c.state = next
	c.applyProjectSettingsLocked()
	if isPrimary {
		c.sessionsLoaded = true
		c.sessionsLoading = false
		c.sessionsError = ""
	}
	c.pruneSessionRuntimeLocked()
	c.pruneSessionRefreshersLocked()
	c.revision++
	activeSessionID := c.state.ActiveSessionID
	c.mu.Unlock()
	c.notify()
	c.refreshProjectAvailability()
	c.loadSessionHistory(activeSessionID)
	c.RefreshActiveSession(true)
	return nil
}

// RefreshSessionsAsync retries the session listing without blocking the UI
// event loop. The previous session rows remain visible while retrying, and a
// failure is surfaced as sidebar retry state rather than dropping the list.
func (c *controller) RefreshSessionsAsync() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.sessionsLoading {
		c.mu.Unlock()
		return
	}
	targetAgentID := strings.TrimSpace(c.state.ActiveAgentID)
	if targetAgentID == "" {
		targetAgentID = ProtonmanAgentID
	}
	client := c.clientForAgentLocked(targetAgentID)
	connected := c.agentConnectedLocked(targetAgentID, client)
	if client == nil || !connected {
		c.sessionsLoading = false
		if isSSHAgent(targetAgentID) {
			c.sessionsError = "Remote host is not connected"
		} else {
			c.sessionsError = "Not connected to Protonman"
		}
		c.revision++
		c.mu.Unlock()
		c.notify()
		return
	}
	c.sessionsLoading = true
	c.sessionsError = ""
	c.revision++
	c.mu.Unlock()
	c.notify()
	c.spawn(func() {
		if isSSHAgent(targetAgentID) {
			c.refreshProjectsForAgent(targetAgentID)
		}
		if err := c.refreshSessionsForAgent(client, targetAgentID); err != nil && !errors.Is(err, errSessionHistoryClientChanged) && c.context().Err() == nil {
			log.Printf("desktop controller: session refresh failed: %v", err)
		}
	})
}

func listAllACPSessions(ctx context.Context, client acpRPCClient) ([]acpSession, error) {
	if client == nil {
		return nil, errors.New("ACP client is unavailable")
	}
	const maxPages = 1024
	var all []acpSession
	seenCursors := make(map[string]bool)
	cursor := ""
	for page := 0; page < maxPages; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		var result struct {
			Sessions   []acpSession `json:"sessions"`
			NextCursor string       `json:"nextCursor"`
		}
		if err := client.Call(ctx, "session/list", params, &result); err != nil {
			return nil, err
		}
		all = append(all, result.Sessions...)
		next := strings.TrimSpace(result.NextCursor)
		if next == "" {
			return all, nil
		}
		if seenCursors[next] {
			return nil, fmt.Errorf("session/list repeated cursor %q", next)
		}
		seenCursors[next] = true
		cursor = next
	}
	return nil, fmt.Errorf("session/list exceeded %d pages", maxPages)
}

func (c *controller) setConnection(phase ConnectionPhase, status string) {
	c.mu.Lock()
	c.connection = phase
	c.status = status
	if phase != ConnectionConnected {
		c.mcpReconnect = false
		if !c.sessionsLoaded {
			c.sessionsLoading = false
		}
	}
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func (c *controller) setStatus(status string) {
	c.mu.Lock()
	c.status = status
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func (c *controller) setFeatures(features acpAgentFeatures) {
	features.AuthMethods = cloneACPAuthMethods(features.AuthMethods)
	c.mu.Lock()
	c.features = features
	c.mu.Unlock()
}

func (c *controller) setClient(client agentTransport) {
	c.mu.Lock()
	c.client = client
	c.registerAgentClientLocked(ProtonmanAgentID, c.features, client, "")
	c.connection = ConnectionConnected
	c.sessionsLoading = true
	c.sessionsError = ""
	status := "Connected"
	if c.mcpError != "" {
		status = "Connected \u00b7 MCP settings unavailable"
	}
	c.status = status
	c.mcpReconnect = false
	c.revision++
	refreshAuth := c.features.SupportsAuthStatus
	authClient := client
	c.mu.Unlock()
	c.notify()
	c.spawn(c.RefreshProviders)
	c.spawn(c.RefreshPermissionSettings)
	c.spawn(c.RefreshProfileSettings)
	c.spawn(func() { c.RefreshAgentModels(ProtonmanAgentID) })
	if refreshAuth {
		c.spawn(func() { c.queryAuthStatus(authClient) })
	}
}

func (c *controller) markDisconnected(client agentTransport) {
	c.mu.Lock()
	if c.client != client {
		// CLI and SSH remote agents share the same disconnect path without
		// touching the local Protonman connection or its sessions.
		agentID, connectionID, ok := c.unregisterAgentClientLocked(client)
		if !ok {
			c.mu.Unlock()
			return
		}
		c.state = desktopstate.MarkAgentDisconnected(c.state, agentID)
		if isCLIAgent(agentID) {
			if rt := c.cliAgents[agentID]; rt != nil {
				rt.cancel = nil
				resetCLIAgentAuthLocked(rt)
				if rt.installed {
					rt.state = "idle"
					rt.status = "Disconnected"
				} else {
					rt.state = "missing"
					rt.status = "Not installed"
				}
			}
			c.revision++
			c.snapshotCache = SnapshotCache{}
			sessionIDs := c.sessionIDsForAgentLocked(agentID)
			c.mu.Unlock()
			c.closeAgentTerminals(sessionIDs)
			c.notify()
			return
		}
		c.status = "Remote disconnected · " + strings.TrimPrefix(agentID, sshAgentPrefix)
		c.revision++
		sessionIDs := c.sessionIDsForAgentLocked(agentID)
		c.mu.Unlock()
		c.closeAgentTerminals(sessionIDs)
		if connectionID != "" && c.sshConnections != nil {
			_ = c.sshConnections.Disconnect(connectionID)
		}
		c.notify()
		return
	}
	c.client = nil
	c.unregisterAgentClientLocked(client)
	c.features = acpAgentFeatures{}
	c.authSeq++
	c.authState = ""
	c.authAccounts = nil
	c.authBusy = false
	c.authProgress = ""
	c.authError = ""
	c.pendingElicitations = nil
	c.connection = ConnectionReconnecting
	c.status = "Disconnected \u00b7 retrying"
	c.resetTransientSessionStateLocked()
	c.state = desktopstate.MarkAgentDisconnected(c.state, ProtonmanAgentID)
	c.revision++
	c.mu.Unlock()
	c.closeClientTerminals()
	c.notify()
}

func (c *controller) notify() {
	if c.onChange != nil {
		c.onChange()
	}
}

func initializeACPParams() map[string]any {
	return map[string]any{
		"protocolVersion": 1,
		"clientInfo": map[string]any{
			"name":    "protonman-desktop",
			"title":   "Protonman Desktop",
			"version": buildinfo.Version(),
		},
		"clientCapabilities": map[string]any{
			"fs": map[string]any{
				"readTextFile":  true,
				"writeTextFile": true,
			},
			"terminal": true,
			"session": map[string]any{
				"compaction":    map[string]any{},
				"notices":       map[string]any{},
				"configOptions": map[string]any{"boolean": map[string]any{}},
			},
			"plan": map[string]any{},
			"auth": map[string]any{
				"terminal": supportsTerminalAuthentication(),
			},
			"elicitation": map[string]any{
				"form": map[string]any{},
				"url":  map[string]any{},
			},
			// The desktop renders standard subagent_update notifications as
			// delegated-agent status cards.
			"subagents": map[string]any{},
			"_meta": map[string]any{
				"protonmanSubagentDelegate": true,
			},
		},
	}
}

// initializeExternalACPParams omits Protonman-only reverse delegation so
// external runtimes (agy, claude, codex) never attempt recursive callbacks.
func initializeExternalACPParams() map[string]any {
	params := initializeACPParams()
	if caps, ok := params["clientCapabilities"].(map[string]any); ok {
		delete(caps, "_meta")
	}
	return params
}

func initializeACP(ctx context.Context, client agentTransport) (acpAgentFeatures, error) {
	return initializeACPWithParams(ctx, client, initializeACPParams())
}

// initializeRemoteACPParams omits local filesystem and terminal client
// capabilities so the remote CLI executes workspace tools and shells on the
// remote host instead of falling back to the desktop machine.
func initializeRemoteACPParams() map[string]any {
	params := initializeACPParams()
	caps, _ := params["clientCapabilities"].(map[string]any)
	delete(caps, "fs")
	delete(caps, "terminal")
	delete(caps, "_meta")
	if auth, ok := caps["auth"].(map[string]any); ok {
		auth["terminal"] = false
	}
	return params
}

func initializeRemoteACP(ctx context.Context, client agentTransport) (acpAgentFeatures, error) {
	return initializeACPWithParams(ctx, client, initializeRemoteACPParams())
}

func initializeACPWithParams(ctx context.Context, client agentTransport, params map[string]any) (acpAgentFeatures, error) {
	features, _, _, err := initializeACPWithInfo(ctx, client, params)
	return features, err
}

func initializeACPWithInfo(ctx context.Context, client agentTransport, params map[string]any) (acpAgentFeatures, string, int, error) {
	callCtx, cancel := context.WithTimeout(ctx, reconnectRequestTimeout)
	defer cancel()
	var result initializeACPResponse
	err := client.Call(callCtx, "initialize", params, &result)
	if err != nil {
		if errors.Is(err, io.EOF) {
			return acpAgentFeatures{}, "", 0, errors.New("connection closed unexpectedly (EOF)")
		}
		return acpAgentFeatures{}, "", 0, err
	}
	if result.ProtocolVersion != 1 {
		return acpAgentFeatures{}, "", result.ProtocolVersion, fmt.Errorf("unsupported ACP v%d", result.ProtocolVersion)
	}
	return result.features(), strings.TrimSpace(result.AgentInfo.Version), result.ProtocolVersion, nil
}

func resolveACPBinary() string {
	executable, _ := os.Executable()
	return resolveACPBinaryFor(os.Getenv("PROTONMAN_BINARY"), executable, func(path string) bool {
		info, err := os.Stat(path)
		return err == nil && !info.IsDir()
	})
}

func resolveACPBinaryFor(override, executable string, isFile func(string) bool) string {
	if override = strings.TrimSpace(override); override != "" {
		return override
	}
	if executable = strings.TrimSpace(executable); executable != "" && isFile != nil {
		candidate := filepath.Join(filepath.Dir(executable), "libexec", "protonman")
		if isFile(candidate) {
			return candidate
		}
		sibling := filepath.Join(filepath.Dir(executable), "protonman")
		if isFile(sibling) {
			return sibling
		}
	}
	return "protonman"
}

func isACPMethodNotFound(err error) bool {
	if err == nil {
		return false
	}
	var rpcError *acpclient.RPCError
	if errors.As(err, &rpcError) && rpcError.Code == -32601 {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "-32601") || strings.Contains(msg, "method not found")
}

func waitForReconnect(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func nextReconnectDelay(delay time.Duration) time.Duration {
	delay *= 2
	if delay > reconnectMaxDelay {
		return reconnectMaxDelay
	}
	return delay
}

func compactError(err error) string {
	message := strings.TrimSpace(err.Error())
	runes := []rune(message)
	if len(runes) <= 120 {
		return message
	}
	return string(runes[:117]) + "…"
}

// promptFailurePresentation is the user-facing copy for a failed prompt. When
// empty, Title preserves the compact legacy status-card layout.
type promptFailurePresentation struct {
	Title      string
	Text       string
	Status     string
	StatusLine string
}

type acpProviderErrorData struct {
	Code         string `json:"code,omitempty"`
	Kind         string `json:"kind,omitempty"`
	Provider     string `json:"provider,omitempty"`
	Model        string `json:"model,omitempty"`
	StatusCode   int    `json:"statusCode,omitempty"`
	Retryable    bool   `json:"retryable,omitempty"`
	RetryAfterMs int64  `json:"retryAfterMs,omitempty"`
	ResetAt      string `json:"resetAt,omitempty"`
	RequestID    string `json:"requestId,omitempty"`
	Message      string `json:"message,omitempty"`
}

func parseACPProviderErrorData(err error) (acpProviderErrorData, bool) {
	var rpcErr *acpclient.RPCError
	if !errors.As(err, &rpcErr) || rpcErr == nil || len(rpcErr.Data) == 0 {
		return acpProviderErrorData{}, false
	}
	var data acpProviderErrorData
	if err := json.Unmarshal(rpcErr.Data, &data); err != nil {
		return acpProviderErrorData{}, false
	}
	if strings.TrimSpace(data.Kind) == "" && strings.TrimSpace(data.Code) == "" {
		return acpProviderErrorData{}, false
	}
	return data, true
}

// describePromptFailure maps provider/ACP failures onto clean timeline copy.
// Structured provider error payloads in ACP RPCError.Data are preferred over
// raw transport text so Desktop shows consistent titles, retry hints, and
// request IDs without payload noise.
func describePromptFailure(err error) promptFailurePresentation {
	if err == nil {
		return promptFailurePresentation{Text: "Prompt failed: unknown error", StatusLine: "Prompt failed · unknown error"}
	}
	if data, ok := parseACPProviderErrorData(err); ok {
		return describeStructuredProviderFailure(err, data)
	}
	if notice, ok := failure.ClassifyRateLimit(err.Error()); ok {
		return promptFailurePresentation{
			Title:      notice.Title,
			Text:       notice.Message,
			Status:     "failed",
			StatusLine: "Prompt failed · " + notice.Title,
		}
	}
	lower := strings.ToLower(err.Error())
	if isACPReauthenticationRequired(err) ||
		strings.Contains(lower, "invalid_api_key") ||
		strings.Contains(lower, "incorrect api key") ||
		strings.Contains(lower, "authentication") ||
		strings.Contains(lower, "status 401") ||
		strings.Contains(lower, "http 401") {
		return promptFailurePresentation{
			Title:      "Authentication failed",
			Text:       promptFailureDetail(err) + "\nCheck your API key or sign in again in Settings → Model Providers or Authentication.",
			Status:     "failed",
			StatusLine: "Prompt failed · Authentication failed",
		}
	}
	return promptFailurePresentation{
		Text:       "Prompt failed: " + promptFailureDetail(err),
		StatusLine: "Prompt failed · " + compactError(err) + promptFailureHint(err),
	}
}

func describeStructuredProviderFailure(err error, data acpProviderErrorData) promptFailurePresentation {
	detail := strings.TrimSpace(data.Message)
	if detail == "" {
		detail = promptFailureDetail(err)
	}
	if data.RequestID != "" {
		detail += fmt.Sprintf(" (request %s)", data.RequestID)
	}

	switch data.Kind {
	case "rate_limit":
		if notice, ok := failure.ClassifyRateLimit(err.Error()); ok && notice.Class != failure.RateLimitTransient {
			return promptFailurePresentation{
				Title:      notice.Title,
				Text:       notice.Message,
				Status:     "failed",
				StatusLine: "Prompt failed · " + notice.Title,
			}
		}
		waitHint := ""
		if data.RetryAfterMs > 0 {
			secs := (data.RetryAfterMs + 999) / 1000
			waitHint = fmt.Sprintf(" Try again in ~%ds.", secs)
		}
		return promptFailurePresentation{
			Title:      "Rate limit exceeded",
			Text:       detail + waitHint + "\nWait a moment and retry, or switch models in Settings → Model Providers.",
			Status:     "failed",
			StatusLine: "Prompt failed · Rate limit exceeded" + waitHint,
		}
	case "quota":
		return promptFailurePresentation{
			Title:      "Quota exceeded",
			Text:       detail + "\nCheck your provider billing/quota, or switch to another model in Settings → Model Providers.",
			Status:     "failed",
			StatusLine: "Prompt failed · Quota exceeded",
		}
	case "authentication":
		return promptFailurePresentation{
			Title:      "Authentication failed",
			Text:       detail + "\nCheck your API key or sign in again in Settings → Model Providers or Authentication.",
			Status:     "failed",
			StatusLine: "Prompt failed · Authentication failed",
		}
	case "permission":
		return promptFailurePresentation{
			Title:      "Access forbidden",
			Text:       detail + "\nVerify your account permissions or switch models in Settings → Model Providers.",
			Status:     "failed",
			StatusLine: "Prompt failed · Access forbidden",
		}
	case "model_not_found":
		return promptFailurePresentation{
			Title:      "Model unavailable",
			Text:       detail + "\nRefresh models or select a supported model in Settings → Model Providers.",
			Status:     "failed",
			StatusLine: "Prompt failed · Model unavailable",
		}
	case "context_length":
		return promptFailurePresentation{
			Title:      "Context window exceeded",
			Text:       detail + "\nStart a new session or switch to a model with a larger context window.",
			Status:     "failed",
			StatusLine: "Prompt failed · Context window exceeded",
		}
	case "overloaded":
		return promptFailurePresentation{
			Title:      "Provider overloaded",
			Text:       detail + "\nThe upstream provider is temporarily busy. Retry shortly or switch models.",
			Status:     "failed",
			StatusLine: "Prompt failed · Provider overloaded",
		}
	case "transport":
		hint := "Check your network connection or provider endpoint URL and retry."
		if !data.Retryable {
			hint = "Check your provider Base URL and TLS/certificate configuration in Settings → Model Providers."
		}
		return promptFailurePresentation{
			Title:      "Provider connection failed",
			Text:       detail + "\n" + hint,
			Status:     "failed",
			StatusLine: "Prompt failed · Provider connection failed",
		}
	default:
		return promptFailurePresentation{
			Text:       "Prompt failed: " + detail,
			StatusLine: "Prompt failed · " + compactError(err) + promptFailureHint(err),
		}
	}
}

// promptFailureDetail keeps the full ACP error (including code and server
// detail) in the transcript timeline, where space is less constrained than the
// top-bar status pill.
func promptFailureDetail(err error) string {
	var rpcErr *acpclient.RPCError
	if !errors.As(err, &rpcErr) {
		return strings.TrimSpace(err.Error())
	}
	detail := strings.TrimSpace(rpcErr.Error())
	if len([]rune(detail)) > 500 {
		detail = string([]rune(detail)[:497]) + "…"
	}
	return detail
}

// promptFailureHint appends a short actionable hint for failures the user can
// resolve (re-auth, missing runtime, busy session).
func promptFailureHint(err error) string {
	if isACPReauthenticationRequired(err) {
		return " · sign in again, then resend"
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "session is busy") || strings.Contains(message, "already running"):
		return " · wait for the active turn or stop it first"
	case strings.Contains(message, "no such session"), strings.Contains(message, "session not found"):
		return " · reload the session list, then resend"
	default:
		return ""
	}
}

func shortID(id string) string {
	runes := []rune(id)
	if len(runes) <= 8 {
		return id
	}
	return string(runes[:8])
}

// sessionShortID derives a compact readable suffix for default session titles,
// stripping the "workspace-" prefix so generated IDs do not truncate to "workspac".
func sessionShortID(id string) string {
	trimmed := strings.TrimSpace(id)
	if strings.HasPrefix(trimmed, "workspace-") {
		trimmed = strings.TrimPrefix(trimmed, "workspace-")
	}
	return shortID(trimmed)
}

// cleanSessionTitle strips ACP inline image placeholders from display titles
// while leaving normal text untouched.
func cleanSessionTitle(raw string) string {
	title := strings.TrimSpace(raw)
	if title == "" {
		return ""
	}
	for _, prefix := range []string{"[Attached Image:", "[Attached Resource Image:"} {
		for {
			start := strings.Index(title, prefix)
			if start < 0 {
				break
			}
			end := strings.IndexByte(title[start:], ']')
			if end < 0 {
				break
			}
			title = strings.TrimSpace(title[:start] + " " + title[start+end+1:])
		}
	}
	if strings.Contains(title, "  ") {
		title = strings.Join(strings.Fields(title), " ")
	}
	return title
}

func (c *controller) isCurrentClient(client agentTransport) bool {
	return c.agentIDForClientLocked(client) != ""
}

func (c *controller) clientCurrentCompat(agentID string, client agentTransport) bool {
	if client == nil {
		return false
	}
	if strings.TrimSpace(agentID) == "" {
		return c.isCurrentClient(client)
	}
	return c.clientForAgentLocked(agentID) == client
}
