//go:build desktop_wails

package controller

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

const modelProbeTimeout = 10 * time.Second

// RefreshAllProfileModelsAsync refreshes Protonman provider model lists via
// _protonman/providers/models and probes already-connected ACP runtimes via
// standard ACP session/options (with session/new+session/close fallback).
// It never launches disconnected external CLI processes unprompted.
func (c *controller) RefreshAllProfileModelsAsync() {
	if c == nil {
		return
	}
	c.spawn(func() {
		c.RefreshProviders()
		c.mu.RLock()
		providers := slices.Clone(c.state.Providers)
		loadingProvs := cloneBoolMap(c.providerModelsLoading)
		connectedAgents := make([]string, 0, len(c.agentClients)+1)
		if c.connection == ConnectionConnected && c.client != nil {
			connectedAgents = append(connectedAgents, ProtonmanAgentID)
		}
		for id, cl := range c.agentClients {
			if id == "" || id == ProtonmanAgentID || cl == nil {
				continue
			}
			if c.agentConnectedLocked(id, cl) {
				connectedAgents = append(connectedAgents, id)
			}
		}
		c.mu.RUnlock()

		for _, p := range providers {
			id := strings.TrimSpace(p.ID)
			if id == "" {
				continue
			}
			if loadingProvs != nil && loadingProvs[strings.ToLower(id)] {
				continue
			}
			if p.RequiresKey && !p.HasKey && !p.IsConfigured {
				continue
			}
			c.FetchProviderModels(id, p.BaseURL, "", p.Protocol, nil)
		}
		for _, agentID := range connectedAgents {
			id := agentID
			c.spawn(func() { c.RefreshAgentModels(id) })
		}
	})
}

// RefreshAgentModelsAsync loads the advertised model list for one connected ACP
// runtime without blocking the UI thread.
func (c *controller) RefreshAgentModelsAsync(agentID string) {
	if c == nil {
		return
	}
	id := normalizeAgentID(agentID)
	if id == "" {
		id = ProtonmanAgentID
	}
	c.spawn(func() { c.RefreshAgentModels(id) })
}

// RefreshAgentModels queries one connected ACP runtime for available models
// using standard ACP session/options first, then a non-prompting
// session/new + immediate session/close probe when session/options is
// unavailable or returns no models.
func (c *controller) RefreshAgentModels(agentID string) {
	if c == nil {
		return
	}
	id := normalizeAgentID(agentID)
	if id == "" {
		id = ProtonmanAgentID
	}
	c.mu.Lock()
	if c.agentModelsLoading == nil {
		c.agentModelsLoading = make(map[string]bool)
	}
	if c.agentModelsLoading[id] {
		c.mu.Unlock()
		return
	}
	client := c.clientForAgentLocked(id)
	connected := c.agentConnectedLocked(id, client)
	features := c.featuresForAgentLocked(id)
	cwd := c.workspaceCwdForModelProbeLocked()
	if !connected || client == nil {
		if c.agentModelsError == nil {
			c.agentModelsError = make(map[string]string)
		}
		c.agentModelsError[id] = "Runtime is not connected"
		c.revision++
		c.mu.Unlock()
		c.notify()
		return
	}
	c.agentModelsLoading[id] = true
	if c.agentModelsError != nil {
		delete(c.agentModelsError, id)
	}
	c.revision++
	c.mu.Unlock()
	c.notify()

	models, err := c.probeAgentModelsWithClient(client, features, cwd)

	c.mu.Lock()
	delete(c.agentModelsLoading, id)
	if err != nil {
		if c.agentModelsError == nil {
			c.agentModelsError = make(map[string]string)
		}
		c.agentModelsError[id] = compactError(err)
	} else {
		if c.agentModelsError != nil {
			delete(c.agentModelsError, id)
		}
		if len(models) > 0 {
			c.setAgentAvailableModelsLocked(id, models)
		}
	}
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func (c *controller) probeAgentModelsWithClient(client *acpclient.Client, features acpAgentFeatures, cwd string) ([]string, error) {
	if client == nil {
		return nil, errors.New("ACP client is unavailable")
	}
	var lastErr error
	if features.SupportsSessionOptions {
		optCtx, cancel := context.WithTimeout(c.context(), modelProbeTimeout)
		var options struct {
			ConfigOptions []acpConfigOption `json:"configOptions,omitempty"`
			Models        *acpModelsResult  `json:"models,omitempty"`
		}
		params := map[string]any{}
		if cwd != "" {
			params["cwd"] = cwd
		}
		err := client.Call(optCtx, "session/options", params, &options)
		cancel()
		if err == nil {
			if models, _ := extractModelsFromACP(options.ConfigOptions, options.Models); len(models) > 0 {
				return dedupeModels(models), nil
			}
		} else if !isACPMethodNotFound(err) {
			lastErr = err
		}
	}

	// Fallback: probe session/new without sending a prompt and immediately close it.
	if cwd == "" {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, nil
	}
	if info, statErr := os.Stat(cwd); statErr != nil || !info.IsDir() {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, nil
	}
	probeCtx, cancel := context.WithTimeout(c.context(), modelProbeTimeout)
	defer cancel()
	var result struct {
		SessionID     string            `json:"sessionId"`
		ConfigOptions []acpConfigOption `json:"configOptions,omitempty"`
		Models        *acpModelsResult  `json:"models,omitempty"`
	}
	err := client.Call(probeCtx, "session/new", map[string]any{
		"cwd":        cwd,
		"mcpServers": []any{},
	}, &result)
	if err != nil {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, err
	}
	sessionID := strings.TrimSpace(result.SessionID)
	if sessionID != "" && features.SupportsSessionClose {
		closeCtx, closeCancel := context.WithTimeout(c.context(), delegateCloseTimeout)
		_ = client.Call(closeCtx, "session/close", map[string]any{"sessionId": sessionID}, nil)
		closeCancel()
	}
	models, _ := extractModelsFromACP(result.ConfigOptions, result.Models)
	return dedupeModels(models), nil
}

func (c *controller) workspaceCwdForModelProbeLocked() string {
	if sess, ok := SessionByID(c.state, c.state.ActiveSessionID, c.state.ActiveAgentID); ok {
		if ws := strings.TrimSpace(sess.Workspace); ws != "" {
			return ws
		}
	}
	if proj, ok := projectByID(c.state, c.state.ActiveProjectID); ok {
		if ws := projectPrimaryFolderPath(proj); ws != "" {
			return ws
		}
	}
	for _, proj := range c.state.Projects {
		if ws := projectPrimaryFolderPath(proj); ws != "" {
			return ws
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		return home
	}
	return ""
}

func projectPrimaryFolderPath(proj desktopstate.ProjectState) string {
	for _, f := range proj.Folders {
		if f.Primary && strings.TrimSpace(f.Path) != "" {
			return strings.TrimSpace(f.Path)
		}
	}
	for _, f := range proj.Folders {
		if strings.TrimSpace(f.Path) != "" {
			return strings.TrimSpace(f.Path)
		}
	}
	return ""
}

func cloneStringMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]string, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func dedupeModels(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, raw := range items {
		m := strings.TrimSpace(raw)
		if m == "" {
			continue
		}
		if _, dup := seen[m]; dup {
			continue
		}
		seen[m] = struct{}{}
		out = append(out, m)
	}
	return out
}
