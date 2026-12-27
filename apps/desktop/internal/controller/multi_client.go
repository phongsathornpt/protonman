//go:build desktop_wails

package controller

import (
	"context"
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
)

// agentTransport is the bidirectional RPC transport implemented by both
// agentTransport (native ACP agents, Protonman, SSH, adapters) and
// *codexbridge.Adapter (native OpenAI Codex CLI app-server).
type agentTransport interface {
	Call(ctx context.Context, method string, params any, result any) error
	Notify(ctx context.Context, method string, params any) error
	SetRequestHandler(handler acpclient.RequestHandler)
	Done() <-chan struct{}
	Close() error
}

const sshAgentPrefix = "ssh:"

// sshAgentID returns the desktop agent identity for one SSH connection.
func sshAgentID(connectionID string) string {
	return sshAgentPrefix + strings.TrimSpace(connectionID)
}

// sshConnectionIDForAgent extracts the SSH connection id from an agent id.
func sshConnectionIDForAgent(agentID string) string {
	agentID = strings.TrimSpace(agentID)
	if !strings.HasPrefix(agentID, sshAgentPrefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(agentID, sshAgentPrefix))
}

func isSSHAgent(agentID string) bool {
	return strings.HasPrefix(strings.TrimSpace(agentID), sshAgentPrefix)
}

func (c *controller) ensureClientRegistryLocked() {
	if c.agentClients == nil {
		c.agentClients = make(map[string]agentTransport)
	}
	if c.clientAgents == nil {
		c.clientAgents = make(map[agentTransport]string)
	}
	if c.agentFeatures == nil {
		c.agentFeatures = make(map[string]acpAgentFeatures)
	}
	if c.agentConnections == nil {
		c.agentConnections = make(map[string]string)
	}
}

// agentIDForClientLocked resolves the owning agent for a live ACP client.
// Caller must hold c.mu.
func (c *controller) agentIDForClientLocked(client agentTransport) string {
	if client == nil {
		return ""
	}
	if c.client == client {
		return ProtonmanAgentID
	}
	if c.clientAgents != nil {
		if agentID := c.clientAgents[client]; agentID != "" {
			return agentID
		}
	}
	return ""
}

func (c *controller) clientForAgentLocked(agentID string) agentTransport {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" || agentID == ProtonmanAgentID {
		return c.client
	}
	if c.agentClients == nil {
		return nil
	}
	return c.agentClients[agentID]
}

func (c *controller) featuresForAgentLocked(agentID string) acpAgentFeatures {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" || agentID == ProtonmanAgentID {
		return c.features
	}
	if c.agentFeatures == nil {
		return acpAgentFeatures{}
	}
	return c.agentFeatures[agentID]
}

func (c *controller) agentConnectedLocked(agentID string, client agentTransport) bool {
	if client == nil {
		return false
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" || agentID == ProtonmanAgentID {
		return c.connection == ConnectionConnected && c.client == client
	}
	return c.agentClients != nil && c.agentClients[agentID] == client
}

func (c *controller) connectionIDForAgentLocked(agentID string) string {
	if c.agentConnections == nil {
		return ""
	}
	if id := c.agentConnections[strings.TrimSpace(agentID)]; id != "" {
		return id
	}
	return sshConnectionIDForAgent(agentID)
}

func (c *controller) registerAgentClientLocked(agentID string, features acpAgentFeatures, client agentTransport, connectionID string) {
	c.ensureClientRegistryLocked()
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		agentID = ProtonmanAgentID
	}
	c.agentClients[agentID] = client
	c.clientAgents[client] = agentID
	c.agentFeatures[agentID] = features
	if connectionID != "" {
		c.agentConnections[agentID] = strings.TrimSpace(connectionID)
	}
}

func (c *controller) unregisterAgentClientLocked(client agentTransport) (agentID string, connectionID string, ok bool) {
	if client == nil {
		return "", "", false
	}
	if c.client == client {
		return ProtonmanAgentID, "", true
	}
	if c.clientAgents == nil {
		return "", "", false
	}
	agentID, ok = c.clientAgents[client]
	if !ok {
		return "", "", false
	}
	delete(c.clientAgents, client)
	if c.agentClients != nil && c.agentClients[agentID] == client {
		delete(c.agentClients, agentID)
	}
	delete(c.agentFeatures, agentID)
	if c.agentConnections != nil {
		connectionID = c.agentConnections[agentID]
		delete(c.agentConnections, agentID)
	}
	if connectionID == "" {
		connectionID = sshConnectionIDForAgent(agentID)
	}
	return agentID, connectionID, true
}

func (c *controller) supportsSessionListForAgentLocked(agentID string) bool {
	return c.featuresForAgentLocked(agentID).SupportsSessionList
}

func (c *controller) supportsSessionResumeForAgentLocked(agentID string) bool {
	return c.featuresForAgentLocked(agentID).SupportsSessionResume
}

func (c *controller) supportsLoadSessionForAgentLocked(agentID string) bool {
	return c.featuresForAgentLocked(agentID).SupportsLoadSession
}

func (c *controller) supportsSessionOptionsForAgentLocked(agentID string) bool {
	return c.featuresForAgentLocked(agentID).SupportsSessionOptions
}

func (c *controller) supportsSessionCloseForAgentLocked(agentID string) bool {
	return c.featuresForAgentLocked(agentID).SupportsSessionClose
}

func (c *controller) supportsSessionDeleteForAgentLocked(agentID string) bool {
	return c.featuresForAgentLocked(agentID).SupportsSessionDelete
}

func (c *controller) supportsSessionTitleForAgentLocked(agentID string) bool {
	return c.featuresForAgentLocked(agentID).SupportsSessionTitle
}

func (c *controller) additionalDirectoriesForAgentLocked(agentID string, directories []string) []string {
	if !c.featuresForAgentLocked(agentID).SupportsAdditionalDirectories {
		return nil
	}
	out := make([]string, len(directories))
	copy(out, directories)
	return out
}

func (c *controller) profileForAgentLocked(agentID string) ACPAgentProfile {
	if agentID == "" || agentID == ProtonmanAgentID {
		return CloneACPAgentProfile(c.profile)
	}
	if rt := c.cliAgents[agentID]; rt != nil {
		return CloneACPAgentProfile(rt.profile)
	}
	return ACPAgentProfile{ID: agentID, DisplayName: agentID}
}

// clientForSession resolves the ACP client and owning agent for a session.
// Caller must hold c.mu. Remote agents resolve through the multi-client
// registry; unknown sessions fall back to the active agent, then local.
func (c *controller) clientForSession(sessionID string, agentIDs ...string) (agentTransport, string) {
	sessionID = strings.TrimSpace(sessionID)
	wanted := ""
	if len(agentIDs) > 0 {
		wanted = strings.TrimSpace(agentIDs[0])
	}
	if wanted != "" {
		if session, ok := SessionByID(c.state, sessionID, wanted); ok {
			agentID := strings.TrimSpace(session.AgentID)
			if agentID == "" {
				agentID = ProtonmanAgentID
			}
			return c.clientForAgentLocked(agentID), agentID
		}
		return c.clientForAgentLocked(wanted), wanted
	}
	if session, ok := SessionByID(c.state, sessionID, c.state.ActiveAgentID); ok {
		agentID := strings.TrimSpace(session.AgentID)
		if agentID == "" {
			agentID = ProtonmanAgentID
		}
		return c.clientForAgentLocked(agentID), agentID
	}
	for _, session := range c.state.Sessions {
		if session.ID != sessionID {
			continue
		}
		agentID := strings.TrimSpace(session.AgentID)
		if agentID == "" {
			agentID = ProtonmanAgentID
		}
		return c.clientForAgentLocked(agentID), agentID
	}
	fallback := strings.TrimSpace(c.state.ActiveAgentID)
	if fallback == "" || sessionID != c.state.ActiveSessionID {
		fallback = ProtonmanAgentID
	}
	return c.clientForAgentLocked(fallback), fallback
}
