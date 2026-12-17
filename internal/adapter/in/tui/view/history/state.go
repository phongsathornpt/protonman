package history

type runningHistoryTool interface {
	HistoryCell
	historyToolID() string
	historyToolName() string
	historyToolRunning() bool
}

// HistoryState separates finalized transcript cells from one mutable in-flight
// cell. Renderers always see committed cells plus the live active tail.
//
// The committed render cache is incremental: appends extend the cached
// prefix instead of re-rendering the whole scrollback, and in-place cell
// mutations invalidate only from the mutated cell onward (cacheDirtyFrom).
// committedCounts mirrors committed line-for-line with the effective
// rendered line count of each cell (blank separators excluded);
// -1 means "unknown, render lazily".
// Their sum is committedLines, so trim/complete/discard never re-render a
// cell just to count it.
type HistoryState struct {
	committed         []HistoryCell
	committedCounts   []int
	countsWidth       int
	active            HistoryCell
	maxLines          int
	renderWidth       int
	cachedRender      []string
	cachedAnchors     []ScrollAnchor
	cachedCells       []renderedCellIndex
	cachedRenderText  string
	renderTextValid   bool
	cachedRawText     string
	rawTextValid      bool
	cacheValid        bool
	cachedWidth       int
	cachePrefixCells  int
	cacheSafeCells    int
	cacheDirtyFrom    int
	altRender         []string
	altRenderValid    bool
	altRenderWidth    int
	committedLines    int
	committedRevision uint64
	activeRevision    uint64
	activeCount       int
	activeCountRev    uint64
	activeCountWidth  int
	activeCountCell   HistoryCell
	activeCountValid  bool
}

func NewHistoryState(maxLines int) *HistoryState {
	if maxLines <= 0 {
		maxLines = defaultHistoryMaxLines
	}
	return &HistoryState{
		committed:      make([]HistoryCell, 0),
		maxLines:       maxLines,
		renderWidth:    defaultHistoryWidth,
		countsWidth:    defaultHistoryWidth,
		cacheDirtyFrom: -1,
	}
}

// Revisions reports visual generations for the committed prefix and mutable
// active tail. Callers use them to avoid rebuilding full scrollback when only
// off-screen streaming content changed.
func (s *HistoryState) Revisions() (committed uint64, active uint64) {
	if s == nil {
		return 0, 0
	}
	return s.committedRevision, s.activeRevision
}

func (s *HistoryState) touchCommitted() { s.committedRevision++ }
func (s *HistoryState) touchActive()    { s.activeRevision++ }

// SetWidth updates the rich transcript width and invalidates visual caches.
// Raw transcript consumers remain independent of terminal dimensions.
func (s *HistoryState) SetWidth(width int) {
	if s == nil {
		return
	}
	if width <= 0 {
		width = defaultHistoryWidth
	}
	if s.renderWidth == width {
		return
	}
	s.renderWidth = width
	s.touchCommitted()
	s.touchActive()
	s.cacheValid = false
	s.invalidateCounts()
	s.activeCountValid = false
	s.buildCommittedCache()
}

// invalidateCounts marks every per-cell line count unknown at the current
// width. Counts are refilled lazily (ensureCount) or by buildCommittedCache.
func (s *HistoryState) invalidateCounts() {
	s.ensureCounts()
	for i := range s.committedCounts {
		s.committedCounts[i] = -1
	}
}

// ensureCounts keeps committedCounts aligned with committed at renderWidth.
func (s *HistoryState) ensureCounts() {
	if s.countsWidth != s.renderWidth {
		s.countsWidth = s.renderWidth
		s.committedCounts = make([]int, len(s.committed))
		for i := range s.committedCounts {
			s.committedCounts[i] = -1
		}
		return
	}
	if len(s.committedCounts) < len(s.committed) {
		for len(s.committedCounts) < len(s.committed) {
			s.committedCounts = append(s.committedCounts, -1)
		}
	} else if len(s.committedCounts) > len(s.committed) {
		s.committedCounts = s.committedCounts[:len(s.committed)]
	}
}

// effectiveCount renders a cell once and returns its effective line count
// (rendered lines only — blank separators between cells are not counted,
// matching the historical committedLines semantics). For an aggregated
// routine-tool group the count is distributed as groupLines on the first
// member and 0 on the rest (see buildCommittedCache).
func (s *HistoryState) effectiveCount(cell HistoryCell) int {
	return len(renderHistoryCell(cell, s.renderWidth))
}

// ensureCount returns the cached effective count for committed[i], rendering
// the cell only when the count is unknown (-1).
func (s *HistoryState) ensureCount(i int) int {
	s.ensureCounts()
	if s.committedCounts[i] < 0 {
		s.committedCounts[i] = s.effectiveCount(s.committed[i])
	}
	return s.committedCounts[i]
}

// markCacheDirtyFrom invalidates the committed cache from cell index idx
// onward while preserving the valid rendered prefix before it.
func (s *HistoryState) markCacheDirtyFrom(idx int) {
	if idx < 0 {
		idx = 0
	}
	if s.cacheDirtyFrom < 0 || idx < s.cacheDirtyFrom {
		s.cacheDirtyFrom = idx
	}
	s.cacheValid = false
	s.renderTextValid = false
	s.rawTextValid = false
	s.invalidateAlternateRenderCache()
}

// resetCommittedCache drops all committed render caches (used when the
// front of the scrollback is trimmed and cell indices shift).
func (s *HistoryState) resetCommittedCache() {
	s.cachedRender = nil
	s.cachedAnchors = nil
	s.cachedCells = nil
	s.cachedRenderText = ""
	s.renderTextValid = false
	s.cachedRawText = ""
	s.rawTextValid = false
	s.cacheValid = false
	s.cachePrefixCells = 0
	s.cacheSafeCells = 0
	s.cacheDirtyFrom = -1
	s.invalidateAlternateRenderCache()
}

// TouchActive records an in-place mutation of the active (in-flight) cell.
// Unlike InvalidateCache it leaves the committed cache intact.
func (s *HistoryState) TouchActive() {
	if s == nil {
		return
	}
	s.touchActive()
	s.activeCountValid = false
}

func (s *HistoryState) Cells() []HistoryCell {
	cells := append([]HistoryCell{}, s.committed...)
	if s.active != nil {
		cells = append(cells, s.active)
	}
	return cells
}

// LastCell returns the active cell if present, or the newest committed cell.
func (s *HistoryState) LastCell() HistoryCell {
	if s == nil {
		return nil
	}
	if s.active != nil {
		return s.active
	}
	if len(s.committed) > 0 {
		return s.committed[len(s.committed)-1]
	}
	return nil
}

func (s *HistoryState) Committed() []HistoryCell {
	return append([]HistoryCell{}, s.committed...)
}

func (s *HistoryState) Active() HistoryCell { return s.active }

func (s *HistoryState) Append(cell HistoryCell) {
	if cell == nil {
		return
	}
	s.CommitActive()
	s.appendCommitted(cell)
	s.trim()
}

// appendCommitted appends a finalized cell, recording its effective line
// count with a single render. The committed cache prefix stays valid; the
// new cell is picked up by the next incremental build.
func (s *HistoryState) appendCommitted(cell HistoryCell) {
	count := s.effectiveCount(cell)
	s.ensureCounts()
	s.committed = append(s.committed, cell)
	s.committedCounts = append(s.committedCounts, count)
	s.committedLines += count
	s.touchCommitted()
	s.cacheValid = false
	s.invalidateAlternateRenderCache()
}

func (s *HistoryState) AppendAssistantDelta(delta string) {
	if delta == "" {
		return
	}
	if assistant, ok := s.active.(*AssistantCell); ok {
		assistant.appendDelta(delta)
		s.touchActive()
		return
	}
	s.CommitActive()
	cell := &AssistantCell{}
	cell.appendDelta(delta)
	s.active = cell
	s.touchActive()
}

func (s *HistoryState) CommitActive() {
	if s.active == nil {
		return
	}
	if assistant, ok := s.active.(*AssistantCell); ok {
		assistant.sealStream()
	}
	if reasoning, ok := s.active.(*ReasoningCell); ok {
		reasoning.sealStream()
	}
	active := s.active
	s.active = nil
	s.appendCommitted(active)
	s.touchActive()
	s.activeCountValid = false
	s.trim()
}

func (s *HistoryState) Reset() {
	s.committed = nil
	s.committedCounts = nil
	s.active = nil
	s.touchCommitted()
	s.touchActive()
	s.resetCommittedCache()
	s.altRender = nil
	s.committedLines = 0
	s.activeCountValid = false
}

func (s *HistoryState) InvalidateCache() {
	s.touchCommitted()
	s.invalidateCounts()
	s.markCacheDirtyFrom(0)
}

// InvalidateTextMetrics drops cached renders that depend on terminal
// cell-width accounting when the renderer switches width method without
// changing the layout width (for example after DEC mode 2027 negotiation).
func (s *HistoryState) InvalidateTextMetrics() {
	if s == nil {
		return
	}
	for _, cell := range s.committed {
		releaseCommittedCellRenderCache(cell)
	}
	releaseCommittedCellRenderCache(s.active)
	s.touchCommitted()
	s.touchActive()
	s.invalidateCounts()
	s.activeCountValid = false
	s.markCacheDirtyFrom(0)
}

// trim evicts oldest committed cells using cached per-cell counts (no
// re-rendering). When over the cap it trims to 90% headroom so steady-state
// appends at the cap do not force a full cache reset on every cell.
func (s *HistoryState) trim() {
	activeCount := s.activeLineCount()
	if s.committedLines+activeCount <= s.maxLines {
		return
	}
	target := s.maxLines
	if s.maxLines >= 20 {
		target = s.maxLines - s.maxLines/10
	}
	popped := 0
	for s.committedLines+activeCount > target && len(s.committed) > 1 {
		s.committedLines -= s.ensureCount(0)
		s.committed[0] = nil
		s.committed = s.committed[1:]
		s.committedCounts[0] = -1
		s.committedCounts = s.committedCounts[1:]
		popped++
	}
	if s.committedLines < 0 {
		s.committedLines = 0
	}
	if popped > 0 {
		if !s.trimCommittedCachePrefix(popped) {
			s.resetCommittedCache()
		}
	}
	s.compactBacking()
}

// trimCommittedCachePrefix removes the rendered prefix for popped front cells
// while keeping the surviving cached prefix usable. Indices/anchors are
// re-based; routine-tool aggregation boundaries and mismatched caches fall
// back to a full reset by the caller.
func (s *HistoryState) trimCommittedCachePrefix(popped int) bool {
	if popped <= 0 || s.cachedWidth != s.renderWidth {
		return false
	}
	if s.cachePrefixCells <= popped || len(s.cachedCells) < s.cachePrefixCells || popped >= len(s.cachedCells) {
		return false
	}
	if len(s.committed) == 0 || !sameHistoryCell(s.cachedCells[popped].cell, s.committed[0]) {
		return false
	}
	// A routine-tool group cannot survive a partial front pop because its
	// aggregate line count changes; rebuild when the boundary splits a group.
	if popped > 0 && s.cachedCells[popped].startLine == s.cachedCells[popped-1].startLine {
		return false
	}
	removedLines := s.cachedCells[popped].startLine
	if removedLines <= 0 || removedLines > len(s.cachedRender) || removedLines > len(s.cachedAnchors) {
		return false
	}

	render := make([]string, len(s.cachedRender)-removedLines)
	copy(render, s.cachedRender[removedLines:])
	anchors := make([]ScrollAnchor, len(s.cachedAnchors)-removedLines)
	copy(anchors, s.cachedAnchors[removedLines:])
	for i := range anchors {
		anchors[i].cellIndex -= popped
	}
	cells := make([]renderedCellIndex, len(s.cachedCells)-popped)
	copy(cells, s.cachedCells[popped:])
	for i := range cells {
		cells[i].startLine -= removedLines
	}

	s.cachedRender = render
	s.cachedAnchors = anchors
	s.cachedCells = cells
	s.cachePrefixCells -= popped
	s.cacheSafeCells -= popped
	if s.cacheSafeCells < 0 {
		s.cacheSafeCells = 0
	}
	if s.cacheDirtyFrom >= 0 {
		s.cacheDirtyFrom -= popped
		if s.cacheDirtyFrom < 0 {
			s.cacheDirtyFrom = 0
		}
	}
	s.cacheValid = false
	s.cachedRenderText = ""
	s.renderTextValid = false
	s.cachedRawText = ""
	s.rawTextValid = false
	s.invalidateAlternateRenderCache()
	return true
}

// compactBacking releases the retained front-pop headroom once it dominates
// the live slice, instead of pinning a large backing array forever.
func (s *HistoryState) compactBacking() {
	if cap(s.committed) <= 512 || len(s.committed)*4 >= cap(s.committed) {
		return
	}
	committed := make([]HistoryCell, len(s.committed))
	copy(committed, s.committed)
	s.committed = committed
	counts := make([]int, len(s.committedCounts))
	copy(counts, s.committedCounts)
	s.committedCounts = counts
}

// activeLineCount returns the active cell's rendered line count, memoized
// per active revision and width so trim/lineCount never re-render it.
func (s *HistoryState) activeLineCount() int {
	if s.active == nil {
		return 0
	}
	if s.activeCountValid && s.activeCountRev == s.activeRevision &&
		s.activeCountWidth == s.renderWidth && s.activeCountCell == s.active {
		return s.activeCount
	}
	n := len(renderHistoryCell(s.active, s.renderWidth))
	s.activeCount = n
	s.activeCountRev = s.activeRevision
	s.activeCountWidth = s.renderWidth
	s.activeCountCell = s.active
	s.activeCountValid = true
	return n
}

// LineCount returns the rendered line count at the state's current width.
func (s *HistoryState) LineCount() int { return s.lineCount() }

func (s *HistoryState) lineCount() int {
	return s.committedLines + s.activeLineCount()
}
