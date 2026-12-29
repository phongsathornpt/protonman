package history

import (
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

func (s *HistoryState) StartTool(name string) {
	s.StartToolCell(&ToolCell{Name: name, Running: true})
}

func (s *HistoryState) StartToolCall(callID string, name string) {
	s.StartToolCell(&ToolCell{CallID: callID, Name: name, Running: true})
}

func (s *HistoryState) StartToolCell(cell HistoryCell) {
	if cell == nil {
		return
	}
	s.CommitActive()
	s.active = cell
	s.touchActive()
}

// UpdateActiveSpinner updates the spinner indicator on any in-flight running cell.
// The active cell is not part of the committed cache, so this only touches
// the active revision — it must not invalidate committed rendering.
func (s *HistoryState) UpdateActiveSpinner(spinner string) {
	if s == nil || s.active == nil {
		return
	}
	switch cell := s.active.(type) {
	case *ExecCell:
		if cell.Running && cell.Spinner != spinner {
			cell.Spinner = spinner
			s.TouchActive()
		}
	case *PatchCell:
		if cell.Running && cell.Spinner != spinner {
			cell.Spinner = spinner
			s.TouchActive()
		}
	case *ToolCell:
		if cell.Running && cell.Spinner != spinner {
			cell.Spinner = spinner
			s.TouchActive()
		}
	case *AgentToolCell:
		if cell.Running && cell.Spinner != spinner {
			cell.Spinner = spinner
			s.TouchActive()
		}
	case *ReasoningCell:
		if cell.Streaming && cell.Spinner != spinner {
			cell.Spinner = spinner
			s.TouchActive()
		}
	}
}

// deleteCommittedAt removes committed[i] and its cached count, adjusting
// the line total from the cached count (no re-render).
func (s *HistoryState) deleteCommittedAt(i int) {
	oldCount := s.ensureCount(i)
	s.committedLines -= oldCount
	copy(s.committed[i:], s.committed[i+1:])
	last := len(s.committed) - 1
	s.committed[last] = nil
	s.committed = s.committed[:last]
	copy(s.committedCounts[i:], s.committedCounts[i+1:])
	s.committedCounts[last] = -1
	s.committedCounts = s.committedCounts[:last]
	if s.committedLines < 0 {
		s.committedLines = 0
	}
}

func (s *HistoryState) CompleteTool(completed ToolCell) {
	completed.Running = false
	s.CompleteToolCall(completed.CallID, completed.Name, &completed)
}

func (s *HistoryState) DiscardToolCall(callID string, name string) bool {
	if s == nil {
		return false
	}
	if runningToolMatches(s.active, callID, name) {
		s.active = nil
		s.TouchActive()
		return true
	}
	for i := len(s.committed) - 1; i >= 0; i-- {
		if !runningToolMatches(s.committed[i], callID, name) {
			continue
		}
		s.deleteCommittedAt(i)
		s.touchCommitted()
		s.markCacheDirtyFrom(i)
		return true
	}
	return false
}

func (s *HistoryState) CompleteToolCall(callID string, name string, completed HistoryCell) {
	if completed == nil {
		return
	}
	if runningToolMatches(s.active, callID, name) {
		s.active = completed
		s.CommitActive()
		return
	}
	for i := len(s.committed) - 1; i >= 0; i-- {
		if !runningToolMatches(s.committed[i], callID, name) {
			continue
		}
		s.ensureCounts()
		oldCount := s.ensureCount(i)
		oldKey := routineToolAggregationKey(s.committed[i])
		newKey := routineToolAggregationKey(completed)
		s.committed[i] = completed
		newCount := s.effectiveCount(completed)
		s.committedCounts[i] = newCount
		s.committedLines += newCount - oldCount
		if s.committedLines < 0 {
			s.committedLines = 0
		}
		s.touchCommitted()
		if oldKey != "" || newKey != "" {
			s.markCacheDirtyFrom(s.routineGroupStart(i, oldKey, newKey))
		} else {
			s.markCacheDirtyFrom(i)
			// Neither cell participates in routine-tool aggregation, so
			// committedLines remains exact and trim() does not need to trigger
			// an immediate buildCommittedCache().
			s.committedLinesValid = true
		}
		s.trim()
		return
	}
	s.Append(completed)
}

func (s *HistoryState) routineGroupStart(index int, oldKey, newKey string) int {
	start := index
	for start > 0 {
		prevKey := routineToolAggregationKey(s.committed[start-1])
		if prevKey == "" || (prevKey != oldKey && prevKey != newKey) {
			break
		}
		start--
	}
	return start
}

// RunningTool identifies one currently running tool call without exposing cell internals.
type RunningTool struct {
	CallID string
	Name   string
	Target string
}

// RunningTools returns all currently running tool calls in transcript order.
func (s *HistoryState) RunningTools() []RunningTool {
	if s == nil {
		return nil
	}
	out := make([]RunningTool, 0)
	inspect := func(cell HistoryCell) {
		if cell == nil {
			return
		}
		running, ok := cell.(runningHistoryTool)
		if !ok || !running.historyToolRunning() {
			return
		}
		out = append(out, RunningTool{CallID: running.historyToolID(), Name: running.historyToolName(), Target: runningToolTarget(cell)})
	}
	for _, cell := range s.committed {
		inspect(cell)
	}
	inspect(s.active)
	return out
}

// FindRunningTool returns the newest running cell matching call ID or tool name.
func (s *HistoryState) FindRunningTool(callID, name string) HistoryCell {
	if s == nil {
		return nil
	}
	if runningToolMatches(s.active, callID, name) {
		return s.active
	}
	for i := len(s.committed) - 1; i >= 0; i-- {
		if runningToolMatches(s.committed[i], callID, name) {
			return s.committed[i]
		}
	}
	return nil
}

// LastRunningTool returns the newest running tool with presentation metadata.
func (s *HistoryState) LastRunningTool() (RunningTool, bool) {
	if s == nil {
		return RunningTool{}, false
	}
	if running, ok := s.active.(runningHistoryTool); ok && running.historyToolRunning() {
		return RunningTool{CallID: running.historyToolID(), Name: running.historyToolName(), Target: runningToolTarget(s.active)}, true
	}
	for i := len(s.committed) - 1; i >= 0; i-- {
		if running, ok := s.committed[i].(runningHistoryTool); ok && running.historyToolRunning() {
			return RunningTool{CallID: running.historyToolID(), Name: running.historyToolName(), Target: runningToolTarget(s.committed[i])}, true
		}
	}
	return RunningTool{}, false
}

// LastRunningToolName returns the newest running tool name, if any.
func (s *HistoryState) LastRunningToolName() string {
	running, ok := s.LastRunningTool()
	if !ok {
		return ""
	}
	return running.Name
}

func runningToolTarget(cell HistoryCell) string {
	switch typed := cell.(type) {
	case *ToolCell:
		return typed.Target
	case *AgentToolCell:
		return typed.Target
	case *ExecCell:
		return typed.Command
	case *PatchCell:
		if len(typed.Paths) > 0 {
			return typed.Paths[0]
		}
	}
	return ""
}

func runningToolMatches(cell HistoryCell, callID string, name string) bool {
	running, ok := cell.(runningHistoryTool)
	if !ok || !running.historyToolRunning() {
		return false
	}
	if callID != "" {
		return running.historyToolID() == callID
	}
	return name != "" && running.historyToolName() == name
}

// RetryPatchCell attempts to find an existing retrying PatchCell matching the given paths.
// If found, it updates the cell for the new retry attempt in place and returns true.
func (s *HistoryState) RetryPatchCell(callID string, name string, paths []string) (*PatchCell, bool) {
	if s == nil || len(paths) == 0 {
		return nil, false
	}
	matchPaths := func(a, b []string) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}

	// 1. Check if active cell is a retrying PatchCell matching paths
	if patch, ok := s.active.(*PatchCell); ok && patch.Retrying && matchPaths(patch.Paths, paths) {
		if patch.Attempts < 1 {
			patch.Attempts = 1
		}
		patch.Attempts++
		patch.CallID = callID
		patch.Running = true
		patch.FailureCode = ""
		patch.LastError = ""
		patch.Body = ""
		s.TouchActive()
		return patch, true
	}

	// 2. Search backwards in committed cells
	for i := len(s.committed) - 1; i >= 0; i-- {
		patch, ok := s.committed[i].(*PatchCell)
		if !ok || !patch.Retrying || !matchPaths(patch.Paths, paths) {
			continue
		}
		// If intermediate trailing cells are recovery reads of the same file,
		// compact them out in a single pass instead of shifting repeatedly.
		if len(paths) == 1 && i+1 < len(s.committed) {
			targetPath := paths[0]
			s.ensureCounts()
			writeIdx := i + 1
			for readIdx := i + 1; readIdx < len(s.committed); readIdx++ {
				if tc, ok := s.committed[readIdx].(*ToolCell); ok && tc.Target == targetPath && (tc.ToolKind == tool.KindRead || tc.Name == "read") {
					s.committedLines -= s.ensureCount(readIdx)
					continue
				}
				if writeIdx != readIdx {
					s.committed[writeIdx] = s.committed[readIdx]
					s.committedCounts[writeIdx] = s.committedCounts[readIdx]
				}
				writeIdx++
			}
			if writeIdx < len(s.committed) {
				clear(s.committed[writeIdx:])
				for k := writeIdx; k < len(s.committedCounts); k++ {
					s.committedCounts[k] = -1
				}
				s.committed = s.committed[:writeIdx]
				s.committedCounts = s.committedCounts[:writeIdx]
			}
			if s.committedLines < 0 {
				s.committedLines = 0
			}
		}

		s.ensureCounts()
		oldLines := s.ensureCount(i)
		if patch.Attempts < 1 {
			patch.Attempts = 1
		}
		patch.Attempts++
		patch.CallID = callID
		patch.Running = true
		patch.FailureCode = ""
		patch.LastError = ""
		patch.Body = ""
		newLines := s.effectiveCount(patch)
		s.committedCounts[i] = newLines
		s.committedLines += (newLines - oldLines)
		if s.committedLines < 0 {
			s.committedLines = 0
		}
		s.touchCommitted()
		s.markCacheDirtyFrom(i)
		return patch, true
	}

	return nil, false
}

// FinalizeRetryingTools transitions any lingering retrying PatchCells to final failure.
func (s *HistoryState) FinalizeRetryingTools() {
	if s == nil {
		return
	}
	changed := false
	firstChanged := -1
	if patch, ok := s.active.(*PatchCell); ok && patch.Retrying {
		patch.Retrying = false
		patch.Running = false
		s.TouchActive()
		changed = true
	}
	s.ensureCounts()
	for i, cell := range s.committed {
		patch, ok := cell.(*PatchCell)
		if !ok || !patch.Retrying {
			continue
		}
		oldLines := s.ensureCount(i)
		patch.Retrying = false
		patch.Running = false
		changed = true
		if firstChanged < 0 {
			firstChanged = i
		}
		newLines := s.effectiveCount(patch)
		s.committedCounts[i] = newLines
		s.committedLines += (newLines - oldLines)
	}
	if s.committedLines < 0 {
		s.committedLines = 0
	}
	if changed && firstChanged >= 0 {
		s.touchCommitted()
		s.markCacheDirtyFrom(firstChanged)
	}
}
