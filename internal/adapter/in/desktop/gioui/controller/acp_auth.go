//go:build desktop || desktop_gio

package controller

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/internal/adapter/out/acpclient"
)

type acpAuthAccount struct {
	Label        string `json:"label"`
	Description  string `json:"description,omitempty"`
	Active       *bool  `json:"active,omitempty"`
	Name         string `json:"name,omitempty"`
	Email        string `json:"email,omitempty"`
	Organization string `json:"organization,omitempty"`
}

type acpAuthStatus struct {
	State    string           `json:"state"`
	Accounts []acpAuthAccount `json:"accounts,omitempty"`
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
	c.authState = status.State
	c.authAccounts = append([]acpAuthAccount(nil), status.Accounts...)
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func (c *controller) currentClientIs(client *acpclient.Client) bool {
	if client == nil {
		return false
	}
	c.mu.RLock()
	current := c.client == client
	c.mu.RUnlock()
	return current
}

func (c *controller) handleAuthStatusNotificationFrom(source *acpclient.Client, params json.RawMessage) {
	if source != nil && !c.currentClientIs(source) {
		return
	}
	var status acpAuthStatus
	if decodeACPNotificationParams(params, &status) != nil {
		return
	}
	if strings.TrimSpace(status.State) == "" {
		return
	}
	c.applyAuthStatus(status)
}

func (c *controller) queryAuthStatus(client *acpclient.Client) {
	if client == nil || !c.supportsAuthStatus() {
		return
	}
	callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
	defer cancel()
	var status acpAuthStatus
	if err := client.Call(callCtx, "auth/status", map[string]any{}, &status); err != nil {
		return
	}
	if !c.currentClientIs(client) {
		return
	}
	c.applyAuthStatus(status)
}

// RefreshAuthStatus queries the agent's authentication status when supported.
func (c *controller) RefreshAuthStatus() {
	c.mu.RLock()
	client := c.client
	connected := c.connection == ConnectionConnected
	supported := c.features.SupportsAuthStatus
	c.mu.RUnlock()
	if client == nil || !connected || !supported {
		return
	}
	c.spawn(func() { c.queryAuthStatus(client) })
}

// Authenticate invokes an advertised agent authentication method.
func (c *controller) Authenticate(methodID string) {
	methodID = strings.TrimSpace(methodID)
	if methodID == "" {
		return
	}
	c.mu.RLock()
	client := c.client
	connected := c.connection == ConnectionConnected
	methods := append([]acpAuthMethod(nil), c.features.AuthMethods...)
	c.mu.RUnlock()
	if client == nil || !connected {
		return
	}
	var method acpAuthMethod
	var found bool
	for _, candidate := range methods {
		if candidate.ID == methodID {
			method = candidate
			found = true
			break
		}
	}
	if !found {
		c.setStatus("Sign in unavailable · unknown authentication method")
		return
	}
	if strings.EqualFold(strings.TrimSpace(method.Type), "terminal") {
		c.setStatus("Sign in unavailable · terminal authentication is not supported")
		return
	}
	c.spawn(func() {
		authCtx, cancel := context.WithTimeout(c.context(), 5*time.Minute)
		defer cancel()
		if err := client.Call(authCtx, "authenticate", map[string]any{"methodId": method.ID}, &struct{}{}); err != nil {
			if c.context().Err() == nil {
				c.setStatus("Sign in failed · " + compactError(err))
			}
			return
		}
		c.queryAuthStatus(client)
		c.setStatus("Signed in")
	})
}

// Logout terminates the current authenticated session when the agent supports
// the logout capability.
func (c *controller) Logout() {
	c.mu.RLock()
	client := c.client
	connected := c.connection == ConnectionConnected
	supported := c.features.SupportsLogout
	c.mu.RUnlock()
	if client == nil || !connected || !supported {
		return
	}
	c.spawn(func() {
		callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
		defer cancel()
		if err := client.Call(callCtx, "logout", map[string]any{}, &struct{}{}); err != nil {
			if c.context().Err() == nil {
				c.setStatus("Logout failed · " + compactError(err))
			}
			return
		}
		c.queryAuthStatus(client)
		c.setStatus("Logged out")
	})
}
