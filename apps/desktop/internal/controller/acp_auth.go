//go:build desktop_wails

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

const (
	agentAuthenticationTimeout  = 5 * time.Minute
	terminalAuthenticationLimit = 5 * time.Minute
)

type ACPAuthAccount struct {
	Label        string `json:"label"`
	Description  string `json:"description,omitempty"`
	Active       *bool  `json:"active,omitempty"`
	Name         string `json:"name,omitempty"`
	Email        string `json:"email,omitempty"`
	Organization string `json:"organization,omitempty"`
}

type acpAuthStatus struct {
	State    string           `json:"state"`
	Accounts []ACPAuthAccount `json:"accounts,omitempty"`
	Progress string           `json:"progress,omitempty"`
}

func (m ACPAuthMethod) normalizedType() string {
	methodType := strings.ToLower(strings.TrimSpace(m.Type))
	if methodType == "" {
		return "agent"
	}
	return methodType
}

func (m ACPAuthMethod) isTerminal() bool {
	return m.normalizedType() == "terminal"
}

func cloneACPAuthMethods(methods []ACPAuthMethod) []ACPAuthMethod {
	if len(methods) == 0 {
		return nil
	}
	out := make([]ACPAuthMethod, len(methods))
	for i, method := range methods {
		out[i] = method
		out[i].Args = slices.Clone(method.Args)
		out[i].Env = maps.Clone(method.Env)
	}
	return out
}

func authMethodDisplayName(method ACPAuthMethod) string {
	if name := strings.TrimSpace(method.Name); name != "" {
		return name
	}
	return strings.TrimSpace(method.ID)
}

func normalizeAuthState(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "authenticated", "unauthenticated", "not_required", "unknown":
		return strings.ToLower(strings.TrimSpace(state))
	default:
		return "unknown"
	}
}

func decodeACPNotificationParams(params json.RawMessage, result any) error {
	if len(params) == 0 {
		return nil
	}
	return json.Unmarshal(params, result)
}

func (c *controller) applyAuthStatus(status acpAuthStatus) {
	status.State = normalizeAuthState(status.State)
	c.mu.Lock()
	c.authSeq++
	c.authState = status.State
	c.authAccounts = append([]ACPAuthAccount(nil), status.Accounts...)
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func (c *controller) applyCLIAgentAuthStatusLocked(agentID string, status acpAuthStatus) bool {
	rt := c.cliAgents[agentID]
	if rt == nil {
		return false
	}
	status.State = normalizeAuthState(status.State)
	rt.authSeq++
	rt.authState = status.State
	rt.authAccounts = append([]ACPAuthAccount(nil), status.Accounts...)
	if status.State == "authenticated" || status.State == "not_required" {
		rt.pendingAuth = false
		if rt.state == "auth_required" {
			rt.state = "connected"
			rt.status = "Connected"
		}
	}
	c.revision++
	c.snapshotCache = SnapshotCache{}
	return true
}

func (c *controller) currentClientIs(client agentTransport) bool {
	if client == nil {
		return false
	}
	c.mu.RLock()
	current := c.client == client
	c.mu.RUnlock()
	return current
}

func (c *controller) handleAuthStatusNotificationFrom(source agentTransport, params json.RawMessage) {
	var status acpAuthStatus
	if decodeACPNotificationParams(params, &status) != nil {
		return
	}
	progress := strings.TrimSpace(status.Progress)
	hasState := strings.TrimSpace(status.State) != ""
	if !hasState && progress == "" {
		return
	}
	if source == nil {
		if hasState {
			c.applyAuthStatus(status)
		}
		return
	}
	c.mu.Lock()
	agentID := c.agentIDForClientLocked(source)
	if agentID == "" {
		c.mu.Unlock()
		return
	}
	if agentID == ProtonmanAgentID {
		if progress != "" && c.authBusy {
			c.authProgress = progress
		}
		if hasState {
			status.State = normalizeAuthState(status.State)
			c.authSeq++
			c.authState = status.State
			c.authAccounts = append([]ACPAuthAccount(nil), status.Accounts...)
		}
		c.revision++
		c.mu.Unlock()
		c.notify()
		return
	}
	if !isCLIAgent(agentID) {
		c.mu.Unlock()
		return
	}
	updated := false
	if progress != "" {
		if rt := c.cliAgents[agentID]; rt != nil && rt.authBusy {
			rt.authProgress = progress
			c.revision++
			c.snapshotCache = SnapshotCache{}
			updated = true
		}
	}
	if hasState && c.applyCLIAgentAuthStatusLocked(agentID, status) {
		updated = true
	}
	c.mu.Unlock()
	if updated {
		c.notify()
	}
}

func (c *controller) fetchAuthStatus(client agentTransport) (acpAuthStatus, error) {
	callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
	defer cancel()
	var status acpAuthStatus
	if err := client.Call(callCtx, "auth/status", map[string]any{}, &status); err != nil {
		return acpAuthStatus{}, err
	}
	return status, nil
}

func (c *controller) queryAuthStatus(client agentTransport) error {
	if client == nil || !c.supportsAuthStatus() {
		return nil
	}
	c.mu.Lock()
	if c.client != client {
		c.mu.Unlock()
		return nil
	}
	c.authSeq++
	seq := c.authSeq
	c.mu.Unlock()

	status, err := c.fetchAuthStatus(client)
	if err != nil {
		return err
	}
	status.State = normalizeAuthState(status.State)
	c.mu.Lock()
	if c.client != client || c.authSeq != seq {
		c.mu.Unlock()
		return nil
	}
	c.authState = status.State
	c.authAccounts = append([]ACPAuthAccount(nil), status.Accounts...)
	c.revision++
	c.mu.Unlock()
	c.notify()
	return nil
}

func (c *controller) refreshAuthStatusAfterReauth(agentID string, client agentTransport) {
	if client == nil {
		return
	}
	id := normalizeAgentID(agentID)
	if id == "" || id == ProtonmanAgentID {
		c.spawn(func() {
			if err := c.queryAuthStatus(client); err != nil && c.context().Err() == nil && c.currentClientIs(client) {
				c.mu.Lock()
				if c.client == client {
					c.authError = "Signed in, but could not refresh authentication status · " + compactError(err)
					c.revision++
				}
				c.mu.Unlock()
				c.notify()
			}
		})
		return
	}
	if !isCLIAgent(id) {
		return
	}
	c.spawn(func() {
		if err := c.queryAgentAuthStatus(id, client); err != nil && c.context().Err() == nil {
			c.mu.Lock()
			if cur := c.cliAgents[id]; cur != nil && c.clientForAgentLocked(id) == client {
				cur.authError = "Signed in, but could not refresh authentication status · " + compactError(err)
				c.revision++
				c.snapshotCache = SnapshotCache{}
			}
			c.mu.Unlock()
			c.notify()
		}
	})
}

// RefreshAuthStatus queries the agent's authentication status when supported.
func (c *controller) RefreshAuthStatus() {
	c.mu.Lock()
	client := c.client
	enabled := client != nil && c.connection == ConnectionConnected && c.features.SupportsAuthStatus
	if !enabled || c.authBusy {
		c.mu.Unlock()
		return
	}
	c.authBusy = true
	c.authProgress = "Refreshing authentication status…"
	c.authError = ""
	c.revision++
	c.mu.Unlock()
	c.notify()

	c.spawn(func() {
		err := c.queryAuthStatus(client)
		c.mu.Lock()
		if c.client != client {
			c.mu.Unlock()
			return
		}
		c.authBusy = false
		c.authProgress = ""
		if err != nil && c.context().Err() == nil {
			c.authError = "Could not refresh authentication status · " + compactError(err)
		}
		c.revision++
		c.mu.Unlock()
		c.notify()
	})
}

// Authenticate invokes an advertised agent authentication method. Terminal
// methods launch the configured agent invocation in an interactive terminal
// instead of calling authenticate, as required by ACP.
func (c *controller) Authenticate(methodID string) {
	methodID = strings.TrimSpace(methodID)
	if methodID == "" {
		return
	}
	c.mu.Lock()
	client := c.client
	if client == nil || c.connection != ConnectionConnected || c.authBusy {
		c.mu.Unlock()
		return
	}
	var method ACPAuthMethod
	found := false
	for _, candidate := range c.features.AuthMethods {
		if strings.TrimSpace(candidate.ID) == methodID {
			method = candidate
			found = true
			break
		}
	}
	if !found {
		c.authError = "Sign in unavailable · unknown authentication method"
		c.revision++
		c.mu.Unlock()
		c.notify()
		return
	}
	name := authMethodDisplayName(method)
	progress := "Signing in with " + name + "…"
	if method.isTerminal() {
		progress = "Waiting for terminal sign-in with " + name + "…"
	}
	c.authBusy = true
	c.authProgress = progress
	c.authError = ""
	c.status = progress
	c.revision++
	c.mu.Unlock()
	c.notify()

	c.spawn(func() {
		if method.isTerminal() {
			if err := c.runTerminalAuthentication(client, method); err != nil {
				if c.context().Err() == nil {
					c.finishAuthFailure(client, "Sign in failed · "+compactError(err))
				}
				return
			}
			c.finishAuthSuccess(client, "Signed in")
			return
		}
		authCtx, cancel := context.WithTimeout(c.context(), agentAuthenticationTimeout)
		defer cancel()
		if err := client.Call(authCtx, "authenticate", map[string]any{"methodId": method.ID}, &struct{}{}); err != nil {
			if c.context().Err() == nil {
				c.finishAuthFailure(client, "Sign in failed · "+compactError(err))
			}
			return
		}
		c.finishAuthSuccess(client, "Signed in")
	})
}

func (c *controller) runTerminalAuthentication(client agentTransport, method ACPAuthMethod) error {
	if !supportsTerminalAuthentication() {
		return errors.New("terminal authentication is not available on this platform")
	}
	c.mu.RLock()
	profile := CloneACPAgentProfile(c.profile)
	launcher := c.terminalAuthLauncher
	c.mu.RUnlock()
	if launcher == nil {
		launcher = launchTerminalAuthentication
	}
	authCtx, cancel := context.WithTimeout(c.context(), terminalAuthenticationLimit)
	defer cancel()
	exitCode, err := launcher(authCtx, profile, method)
	if err != nil {
		return err
	}
	if exitCode != 0 {
		return fmt.Errorf("terminal authentication exited with status %d", exitCode)
	}
	if !c.currentClientIs(client) {
		return errors.New("ACP connection changed during terminal authentication")
	}
	return nil
}

func (c *controller) finishAuthSuccess(client agentTransport, status string) {
	c.mu.Lock()
	if c.client != client {
		c.mu.Unlock()
		return
	}
	c.authSeq++
	c.authBusy = false
	c.authProgress = ""
	c.status = status
	refreshAuth := c.features.SupportsAuthStatus
	c.revision++
	c.mu.Unlock()
	c.notify()

	if !refreshAuth {
		return
	}
	c.spawn(func() {
		if queryErr := c.queryAuthStatus(client); queryErr != nil && c.context().Err() == nil {
			c.mu.Lock()
			if c.client == client {
				c.authError = status + ", but could not refresh authentication status · " + compactError(queryErr)
				c.revision++
			}
			c.mu.Unlock()
			c.notify()
		}
	})
}

func (c *controller) finishAuthFailure(client agentTransport, message string) {
	c.mu.Lock()
	if c.client != client {
		c.mu.Unlock()
		return
	}
	c.authBusy = false
	c.authProgress = ""
	c.authError = message
	c.status = message
	c.revision++
	c.mu.Unlock()
	c.notify()
}

// Logout terminates the current authenticated session when the agent supports
// the logout capability.
func (c *controller) Logout() {
	c.mu.Lock()
	client := c.client
	enabled := client != nil && c.connection == ConnectionConnected && c.features.SupportsLogout
	if !enabled || c.authBusy {
		c.mu.Unlock()
		return
	}
	c.authBusy = true
	c.authProgress = "Signing out…"
	c.authError = ""
	c.status = "Signing out…"
	c.revision++
	c.mu.Unlock()
	c.notify()

	c.spawn(func() {
		callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
		defer cancel()
		if err := client.Call(callCtx, "logout", map[string]any{}, &struct{}{}); err != nil {
			if c.context().Err() == nil {
				c.finishAuthFailure(client, "Logout failed · "+compactError(err))
			}
			return
		}
		c.finishAuthSuccess(client, "Logged out")
	})
}
