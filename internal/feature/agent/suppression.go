package agent

import "strings"

// SuppressAgentResult prevents a child's retained result from being delivered
// as a background-result message (used by wait when returning inline and by
// explicit cancellation).
func (c *Coordinator) SuppressAgentResult(agentID string) {
	if c == nil {
		return
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return
	}
	c.suppressedMu.Lock()
	if c.suppressedAgents == nil {
		c.suppressedAgents = make(map[string]struct{})
	}
	c.suppressedAgents[agentID] = struct{}{}
	c.suppressedMu.Unlock()
}

func (c *Coordinator) isAgentResultSuppressed(agentID string) bool {
	if c == nil {
		return false
	}
	c.suppressedMu.RLock()
	_, ok := c.suppressedAgents[strings.TrimSpace(agentID)]
	c.suppressedMu.RUnlock()
	return ok
}

func (c *Coordinator) clearSuppressedAgent(agentID string) {
	if c == nil {
		return
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return
	}
	c.suppressedMu.Lock()
	delete(c.suppressedAgents, agentID)
	c.suppressedMu.Unlock()
}
