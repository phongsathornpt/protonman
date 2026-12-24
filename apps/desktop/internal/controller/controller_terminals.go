//go:build desktop_wails

package controller

import (
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
	"strings"
)

func (c *controller) handleTerminalChange() {
	if c == nil {
		return
	}
	c.lifecycleMu.Lock()
	closed := c.closed
	c.lifecycleMu.Unlock()
	if closed {
		return
	}
	c.mu.Lock()
	c.revision++
	c.mu.Unlock()
	c.notify()
}

// StartTerminal starts a local interactive shell in the active session workspace.
func (c *controller) StartTerminal() {
	if c == nil {
		return
	}
	c.mu.Lock()
	session, ok := SessionByID(c.state, c.state.ActiveSessionID, c.state.ActiveAgentID)
	service := c.userTerminals
	sshService := c.sshConnections
	storageKey := desktopSessionStorageKey(c.state, session.Ref())
	agentID := strings.TrimSpace(session.AgentID)
	connectionID := c.connectionIDForAgentLocked(agentID)
	c.mu.Unlock()
	if service == nil {
		c.setTerminalError("Terminal support is not available in this build")
		return
	}
	if !ok || strings.TrimSpace(session.Workspace) == "" {
		c.setTerminalError("Select a session with an authorized workspace to open a terminal")
		return
	}
	var started terminalservice.TerminalSnapshot
	var err error
	if isSSHAgent(agentID) {
		if sshService == nil || connectionID == "" {
			c.setTerminalError("Remote terminal support is unavailable for this connection")
			return
		}
		started, err = service.StartWithFactory(sshTerminalFactory{ctx: c.context(), service: sshService, connectionID: connectionID}, storageKey, strings.TrimSpace(session.Workspace), "", 0, 0)
	} else {
		started, err = service.Start(storageKey, strings.TrimSpace(session.Workspace), "", 0, 0)
	}
	if err != nil {
		c.setTerminalError(compactError(err))
		return
	}
	c.mu.Lock()
	c.terminalError = ""
	if c.terminalActive == nil {
		c.terminalActive = make(map[string]string)
	}
	c.terminalActive[storageKey] = started.ID
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func (c *controller) setTerminalError(message string) {
	c.mu.Lock()
	c.terminalError = strings.TrimSpace(message)
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func (c *controller) WriteTerminal(id string, data []byte) {
	if c == nil || c.userTerminals == nil || len(data) == 0 {
		return
	}
	_ = c.userTerminals.Write(id, data)
}

func (c *controller) ResizeTerminal(id string, cols, rows int) {
	if c == nil || c.userTerminals == nil {
		return
	}
	_ = c.userTerminals.Resize(id, cols, rows)
}

func (c *controller) KillTerminal(id string) {
	if c == nil || c.userTerminals == nil {
		return
	}
	if err := c.userTerminals.Kill(id); err != nil {
		c.setTerminalError(compactError(err))
	}
}

func (c *controller) ClearTerminal(id string) {
	if c == nil || c.userTerminals == nil {
		return
	}
	if err := c.userTerminals.ClearScrollback(id); err != nil {
		c.setTerminalError(compactError(err))
	}
}

func (c *controller) CloseTerminal(id string) {
	if c == nil || c.userTerminals == nil {
		return
	}
	if err := c.userTerminals.Close(id); err != nil && err != terminalservice.ErrTerminalNotFound {
		c.setTerminalError(compactError(err))
		return
	}
	c.mu.Lock()
	for key, active := range c.terminalActive {
		if active == id {
			delete(c.terminalActive, key)
		}
	}
	c.revision++
	c.mu.Unlock()
	c.notify()
}
