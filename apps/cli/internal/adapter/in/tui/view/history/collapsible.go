package history

import (
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
)

// CollapsibleCells returns all collapsible cells in chronological order.
func (s *HistoryState) CollapsibleCells() []CollapsibleCell {
	if s == nil {
		return nil
	}
	var out []CollapsibleCell
	for _, cell := range s.committed {
		if c, ok := cell.(CollapsibleCell); ok && c.CanExpand() {
			out = append(out, c)
		}
	}
	if s.active != nil {
		if c, ok := s.active.(CollapsibleCell); ok && c.CanExpand() {
			out = append(out, c)
		}
	}
	return out
}

// CollapsibleCellAtLine returns the collapsible cell at the specified rendered line index.
func (s *HistoryState) CollapsibleCellAtLine(renderedLine int) CollapsibleCell {
	if s == nil {
		return nil
	}
	anchor := s.CaptureScrollAnchor(renderedLine)
	if !anchor.valid || anchor.cell == nil {
		return nil
	}
	if collapsible, ok := anchor.cell.(CollapsibleCell); ok && collapsible.CanExpand() {
		return collapsible
	}
	return nil
}

// SetHighlightedCell updates which collapsible cell is highlighted in navigation mode.
func (s *HistoryState) SetHighlightedCell(target CollapsibleCell) {
	if s == nil {
		return
	}
	setHighlight := func(cell HistoryCell) bool {
		switch c := cell.(type) {
		case *ReasoningCell:
			next := target != nil && c == target
			if c.Highlighted != next {
				c.Highlighted = next
				return true
			}
		case *PatchCell:
			next := target != nil && c == target
			if c.Highlighted != next {
				c.Highlighted = next
				return true
			}
		case *ExecCell:
			next := target != nil && c == target
			if c.Highlighted != next {
				c.Highlighted = next
				return true
			}
		case *AgentRunCell:
			next := target != nil && c == target
			if c.Highlighted != next {
				c.Highlighted = next
				return true
			}
		case *HistoricalToolCell:
			next := target != nil && c == target
			if c.Highlighted != next {
				c.Highlighted = next
				return true
			}
		}
		return false
	}
	firstDirty := -1
	for i, cell := range s.committed {
		if setHighlight(cell) {
			if firstDirty < 0 {
				firstDirty = i
			}
			if i < len(s.committedCounts) {
				s.committedCounts[i] = -1
			}
		}
	}
	if s.active != nil && setHighlight(s.active) {
		s.TouchActive()
	}
	if firstDirty >= 0 {
		s.committedLinesValid = false
		s.committedRevision++
		s.markCacheDirtyFrom(firstDirty)
	}
}

// InvalidateCell invalidates cached rendering starting at target while
// preserving the rendered prefix before it.
func (s *HistoryState) InvalidateCell(target HistoryCell) bool {
	if s == nil || target == nil {
		return false
	}
	if s.active != nil && sameHistoryCell(s.active, target) {
		s.TouchActive()
		return true
	}
	for i := len(s.committed) - 1; i >= 0; i-- {
		if !sameHistoryCell(s.committed[i], target) {
			continue
		}
		s.ensureCounts()
		s.committedCounts[i] = -1
		s.touchCommitted()
		s.markCacheDirtyFrom(i)
		return true
	}
	return false
}

// ActiveReasoning returns the currently active ReasoningCell, if any.
func (s *HistoryState) ActiveReasoning() *ReasoningCell {
	if s == nil {
		return nil
	}
	if r, ok := s.active.(*ReasoningCell); ok {
		return r
	}
	return nil
}

// StartReasoning creates or appends to an active ReasoningCell.
func (s *HistoryState) StartReasoning(spinner string, icons tuistyle.IconSet) *ReasoningCell {
	if s == nil {
		return nil
	}
	if r, ok := s.active.(*ReasoningCell); ok && r.Streaming {
		return r
	}
	// Commit any existing active cell first
	s.CommitActive()
	cell := &ReasoningCell{
		Streaming: true,
		Expanded:  true,
		Spinner:   spinner,
		Icons:     icons,
	}
	s.active = cell
	s.touchActive()
	s.activeCountValid = false
	return cell
}
