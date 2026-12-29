package history

import "strings"

func (s *HistoryState) findAgentRun(agentID string) (*AgentRunCell, int, bool) {
	if s == nil || strings.TrimSpace(agentID) == "" {
		return nil, -1, false
	}
	if cell, ok := s.active.(*AgentRunCell); ok && cell.AgentID == agentID {
		return cell, -1, true
	}
	for i := len(s.committed) - 1; i >= 0; i-- {
		if cell, ok := s.committed[i].(*AgentRunCell); ok && cell.AgentID == agentID {
			return cell, i, false
		}
	}
	return nil, -1, false
}

// AgentRun returns a mutable delegated-run cell regardless of whether it is
// still the active tail or has already been committed by later root activity.
func (s *HistoryState) AgentRun(agentID string) *AgentRunCell {
	cell, _, _ := s.findAgentRun(agentID)
	return cell
}

// UpdateAgentRun locates agentID in a single scan, calls mutate, and
// invalidates only the affected cache suffix when mutate reports a change.
func (s *HistoryState) UpdateAgentRun(agentID string, mutate func(*AgentRunCell) bool) bool {
	cell, idx, isActive := s.findAgentRun(agentID)
	if cell == nil {
		return false
	}
	if mutate != nil && !mutate(cell) {
		return true
	}
	s.invalidateAgentRunAt(idx, isActive)
	return true
}

// TouchAgentRun invalidates cached rendering after an in-place lifecycle update.
func (s *HistoryState) TouchAgentRun(agentID string) bool {
	cell, idx, isActive := s.findAgentRun(agentID)
	if cell == nil {
		return false
	}
	s.invalidateAgentRunAt(idx, isActive)
	return true
}

func (s *HistoryState) invalidateAgentRunAt(idx int, isActive bool) {
	if isActive {
		s.TouchActive()
		return
	}
	s.touchCommitted()
	s.ensureCounts()
	s.committedCounts[idx] = -1
	s.markCacheDirtyFrom(idx)
}
