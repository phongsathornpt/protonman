package history

import "strings"

func (s *HistoryState) ReleaseAlternateRenderCache() {
	if s == nil {
		return
	}
	s.invalidateAlternateRenderCache()
}

// ReleaseRawTextCache drops the full raw transcript materialization. Raw text is
// only needed while the transcript overlay is in raw mode and should not retain
// a duplicate transcript after the overlay is closed or switched back to rich.
func (s *HistoryState) ReleaseRawTextCache() {
	if s == nil {
		return
	}
	s.cachedRawText = ""
	s.rawTextValid = false
}

func (s *HistoryState) invalidateAlternateRenderCache() {
	s.altRender = nil
	s.altRenderValid = false
	s.altRenderWidth = 0
}

func releaseCommittedCellRenderCache(cell HistoryCell) {
	if assistant, ok := cell.(*AssistantCell); ok {
		assistant.releaseRenderCache()
	}
	if reasoning, ok := cell.(*ReasoningCell); ok {
		reasoning.releaseRenderCache()
	}
}

func (s *HistoryState) buildCommittedCache() {
	if s.cacheValid && s.cachedWidth == s.renderWidth {
		return
	}
	s.ensureCounts()
	start := s.incrementalStart()
	var render []string
	var anchors []ScrollAnchor
	var cells []renderedCellIndex
	committedLines := 0
	if start > 0 {
		// Reuse the rendered prefix; truncate at the rebuild unit's blank
		// separator so the loop below re-emits it exactly once.
		truncLine := len(s.cachedRender)
		if start < len(s.cachedCells) {
			if start > 0 && needsCellSeparator(s.committed[start-1], s.committed[start]) {
				truncLine = s.cachedCells[start].startLine - 1
			} else {
				truncLine = s.cachedCells[start].startLine
			}
		}
		if truncLine < 0 || truncLine > len(s.cachedRender) {
			start = 0
		} else {
			render = s.cachedRender[:truncLine]
			anchors = s.cachedAnchors[:truncLine]
			cells = s.cachedCells[:start]
			// committedLines excludes blank separators (historical
			// semantics): the prefix total is the sum of its per-cell
			// effective counts, all of which the previous build filled.
			for i := 0; i < start; i++ {
				committedLines += s.committedCounts[i]
			}
		}
	}
	if start == 0 {
		render = make([]string, 0, len(s.committed)*4)
		anchors = make([]ScrollAnchor, 0, len(s.committed)*4)
		cells = make([]renderedCellIndex, 0, len(s.committed))
	}
	lastUnitStart, lastUnitKey := start, ""
	for index := start; index < len(s.committed); {
		cell := s.committed[index]
		key := routineToolAggregationKey(cell)
		groupEnd := index + 1
		if key != "" {
			for groupEnd < len(s.committed) && routineToolAggregationKey(s.committed[groupEnd]) == key {
				groupEnd++
			}
		}
		if index > 0 && needsCellSeparator(s.committed[index-1], cell) {
			render = append(render, "")
			anchors = append(anchors, ScrollAnchor{cell: cell, cellIndex: index, line: 0, valid: true})
		}
		startLine := len(render)
		lastUnitStart, lastUnitKey = index, key
		if groupEnd-index >= 2 {
			groupLines := renderRoutineToolAggregate(key, groupEnd-index, s.renderWidth)
			committedLines += len(groupLines)
			for line := range groupLines {
				anchors = append(anchors, ScrollAnchor{cell: cell, cellIndex: index, line: line, valid: true})
			}
			render = append(render, groupLines...)
			for member := index; member < groupEnd; member++ {
				memberCell := s.committed[member]
				releaseCommittedCellRenderCache(memberCell)
				cells = append(cells, renderedCellIndex{cell: memberCell, startLine: startLine, lineCount: len(groupLines)})
				s.committedCounts[member] = 0
			}
			s.committedCounts[index] = len(groupLines)
			index = groupEnd
			continue
		}
		cellLines := renderHistoryCell(cell, s.renderWidth)
		committedLines += len(cellLines)
		for line := range cellLines {
			anchors = append(anchors, ScrollAnchor{cell: cell, cellIndex: index, line: line, valid: true})
		}
		render = append(render, cellLines...)
		releaseCommittedCellRenderCache(cell)
		cells = append(cells, renderedCellIndex{cell: cell, startLine: startLine, lineCount: len(cellLines)})
		s.committedCounts[index] = len(cellLines)
		index++
	}
	s.committedLines = committedLines
	s.committedLinesValid = true
	s.cachedRender = render
	s.cachedAnchors = anchors
	s.cachedCells = cells
	s.cachedRenderText = ""
	s.renderTextValid = false
	s.cachedRawText = ""
	s.rawTextValid = false
	s.cachedWidth = s.renderWidth
	s.cachePrefixCells = len(s.committed)
	if lastUnitKey != "" {
		// A trailing routine-tool unit may absorb following cells of the
		// same key, so the next incremental build must restart there.
		s.cacheSafeCells = lastUnitStart
	} else {
		s.cacheSafeCells = len(s.committed)
	}
	s.cacheDirtyFrom = -1
	s.cacheValid = true
}

// incrementalStart returns the first cell index that must be re-rendered,
// or 0 for a full rebuild. A non-zero start reuses the cached prefix.
func (s *HistoryState) incrementalStart() int {
	if s.cachedWidth != s.renderWidth || s.cachePrefixCells == 0 {
		return 0
	}
	if s.cachePrefixCells > len(s.committed) || len(s.cachedCells) < s.cachePrefixCells {
		return 0
	}
	start := s.cacheSafeCells
	if s.cacheDirtyFrom >= 0 && s.cacheDirtyFrom < start {
		start = s.cacheDirtyFrom
	}
	if start < 0 || start > s.cachePrefixCells {
		return 0
	}
	if start == s.cachePrefixCells {
		return start
	}
	if start >= len(s.cachedCells) || !sameHistoryCell(s.cachedCells[start].cell, s.committed[start]) {
		return 0
	}
	for i := 0; i < start; i++ {
		if s.committedCounts[i] < 0 {
			return 0
		}
	}
	return start
}

func (s *HistoryState) RenderLines() []string {
	s.buildCommittedCache()
	if s.active == nil {
		return append([]string(nil), s.cachedRender...)
	}
	activeLines := renderHistoryCell(s.active, s.renderWidth)
	out := make([]string, len(s.cachedRender), len(s.cachedRender)+len(activeLines)+1)
	copy(out, s.cachedRender)
	if len(out) > 0 {
		out = append(out, "")
	}
	return append(out, activeLines...)
}

// RenderContent renders the main transcript directly as viewport content.
// The finalized prefix is cached so streaming updates only rebuild the active tail.
func (s *HistoryState) RenderContent() string {
	if s == nil {
		return ""
	}
	s.buildCommittedCache()
	committed := s.committedRenderText()
	if s.active == nil {
		return committed
	}
	activeLines := renderHistoryCell(s.active, s.renderWidth)
	if len(activeLines) == 0 {
		return committed
	}
	activeBytes := len(activeLines) - 1
	for _, line := range activeLines {
		activeBytes += len(line)
	}
	separatorBytes := 0
	if committed != "" {
		separatorBytes = 2
	}
	var out strings.Builder
	out.Grow(len(committed) + separatorBytes + activeBytes)
	if committed != "" {
		out.WriteString(committed)
		out.WriteString("\n\n")
	}
	for index, line := range activeLines {
		if index > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(line)
	}
	return out.String()
}

// RenderContentLines returns the committed render lines plus any active
// tail lines without joining them into a single string (callers such as the
// bubbles viewport avoid a join/split round trip; the rendered line strings
// themselves are shared). The returned slice is owned by the caller: the
// internal cache backing may be extended in place by incremental rebuilds.
func (s *HistoryState) RenderContentLines() []string {
	if s == nil {
		return nil
	}
	s.buildCommittedCache()
	var activeLines []string
	if s.active != nil {
		activeLines = renderHistoryCell(s.active, s.renderWidth)
	}
	if len(activeLines) == 0 {
		out := make([]string, len(s.cachedRender))
		copy(out, s.cachedRender)
		return out
	}
	out := make([]string, len(s.cachedRender), len(s.cachedRender)+len(activeLines)+1)
	copy(out, s.cachedRender)
	if len(out) > 0 {
		out = append(out, "")
	}
	return append(out, activeLines...)
}

func (s *HistoryState) committedRenderText() string {
	if s.renderTextValid {
		return s.cachedRenderText
	}
	s.cachedRenderText = strings.Join(s.cachedRender, "\n")
	if len(s.cachedRender) > 0 {
		// Re-slice the joined render so the line cache and full-text cache share
		// one backing allocation instead of retaining both representations.
		s.cachedRender = strings.Split(s.cachedRenderText, "\n")
	}
	s.renderTextValid = true
	return s.cachedRenderText
}

// RenderTailContent renders only the newest rich transcript lines. It reports
// whether older lines were omitted so callers can hydrate full scrollback on demand.
func (s *HistoryState) RenderTailContent(maxLines int) (string, bool) {
	if s == nil {
		return "", false
	}
	return s.RenderTailContentAt(s.renderWidth, maxLines)
}

// RenderTailContentLines renders only the newest rich transcript lines without
// joining them into a single string (avoiding a join/split round trip in
// callers that feed bubbles/viewport directly). The returned slice is owned by
// the caller.
func (s *HistoryState) RenderTailContentLines(maxLines int) ([]string, bool) {
	if s == nil {
		return nil, false
	}
	return s.RenderTailContentLinesAt(s.renderWidth, maxLines)
}

// RenderTailContentLinesAt renders only the newest lines at width without
// joining them into a single string.
func (s *HistoryState) RenderTailContentLinesAt(width, maxLines int) ([]string, bool) {
	if s == nil {
		return nil, false
	}
	if width <= 0 {
		width = s.renderWidth
	}
	if maxLines <= 0 {
		if width == s.renderWidth {
			return s.RenderContentLines(), false
		}
		return s.RenderLinesAt(width), false
	}
	committed, separator, active, omitted := s.renderTailSlices(width, maxLines)
	size := len(committed) + len(active)
	if separator {
		size++
	}
	if size == 0 {
		return nil, omitted
	}
	out := make([]string, 0, size)
	out = append(out, committed...)
	if separator {
		out = append(out, "")
	}
	return append(out, active...), omitted
}

// RenderTailContentAt renders only the newest lines at width. It keeps the
// committed prefix cached independently for alternate-width transcript views.
func (s *HistoryState) RenderTailContentAt(width, maxLines int) (string, bool) {
	if s == nil {
		return "", false
	}
	if width <= 0 {
		width = s.renderWidth
	}
	if maxLines <= 0 {
		if width == s.renderWidth {
			return s.RenderContent(), false
		}
		return strings.Join(s.RenderLinesAt(width), "\n"), false
	}
	committed, separator, active, omitted := s.renderTailSlices(width, maxLines)
	return joinRenderedTail(committed, separator, active), omitted
}

func (s *HistoryState) renderTailSlices(width, maxLines int) ([]string, bool, []string, bool) {
	committed, committedOmitted := s.committedTailLines(width, maxLines)
	var activeLines []string
	activeTotal := 0
	if s.active != nil {
		if maxLines > 0 {
			if tail, ok := s.active.(tailRenderableCell); ok {
				activeLines, activeTotal = tail.renderTailWidth(width, maxLines)
			}
		}
		if activeLines == nil {
			activeLines = renderHistoryCell(s.active, width)
			activeTotal = len(activeLines)
		}
	}
	separator := len(committed) > 0 && activeTotal > 0
	totalLines := len(committed) + activeTotal
	if separator {
		totalLines++
	}
	if !committedOmitted && totalLines <= maxLines {
		return committed, separator, activeLines, false
	}

	remaining := maxLines
	activeStart := len(activeLines)
	if remaining > 0 && len(activeLines) > 0 {
		take := min(remaining, len(activeLines))
		activeStart -= take
		remaining -= take
	}
	includeSeparator := false
	if remaining > 0 && separator && activeStart == 0 {
		includeSeparator = true
		remaining--
	}
	committedStart := len(committed)
	if remaining > 0 {
		take := min(remaining, len(committed))
		committedStart -= take
	}
	return committed[committedStart:], includeSeparator, activeLines[activeStart:], true
}

// committedTailLines returns the newest up to maxLines rendered committed
// lines and reports whether older committed lines were omitted. It renders
// cells from the tail and memoizes the bounded suffix at any width, so
// tail-only streaming views (including the narrower transcript overlay) avoid
// building a full scrollback cache.
func (s *HistoryState) committedTailLines(width, maxLines int) ([]string, bool) {
	if maxLines <= 0 {
		return nil, len(s.committed) > 0
	}
	if width == s.renderWidth && s.cacheValid && s.cachedWidth == width && s.cachePrefixCells == len(s.committed) &&
		len(s.cachedRender) == len(s.cachedAnchors) {
		lines := s.cachedRender
		if len(lines) > maxLines {
			return lines[len(lines)-maxLines:], true
		}
		return lines, false
	}
	if width != s.renderWidth && s.altRenderValid && s.altRenderWidth == width {
		lines := s.altRender
		if len(lines) > maxLines {
			return lines[len(lines)-maxLines:], true
		}
		return lines, false
	}
	cache := &s.tailRender
	if cache.valid && cache.width == width && cache.revision == s.committedRenderRevision &&
		(cache.capacity >= maxLines || !cache.omitted) {
		lines := cache.lines
		if len(lines) > maxLines {
			return lines[len(lines)-maxLines:], true
		}
		return lines, cache.omitted
	}
	lines, omitted := s.buildCommittedTail(width, maxLines)
	s.tailRender = committedTailCache{
		valid:    true,
		width:    width,
		revision: s.committedRenderRevision,
		capacity: maxLines,
		lines:    lines,
		omitted:  omitted,
	}
	return lines, omitted
}

type committedTailBlock struct {
	lines []string
}

func (s *HistoryState) buildCommittedTail(width, maxLines int) ([]string, bool) {
	// Walk aggregation units from the tail until enough rendered lines are
	// collected. Blocks are stored newest-first; each block carries the blank
	// separator preceding its unit when the unit is not the first cell.
	blocks := make([]committedTailBlock, 0, 8)
	total := 0
	end := len(s.committed)
	for end > 0 && total < maxLines {
		index := end - 1
		key := routineToolAggregationKey(s.committed[index])
		start := index
		if key != "" {
			for start > 0 && routineToolAggregationKey(s.committed[start-1]) == key {
				start--
			}
		}
		count := end - start
		var unitLines []string
		if key != "" && count >= 2 {
			unitLines = renderRoutineToolAggregate(key, count, width)
			for member := start; member < end; member++ {
				releaseCommittedCellRenderCache(s.committed[member])
			}
		} else {
			unitLines = renderHistoryCell(s.committed[index], width)
			releaseCommittedCellRenderCache(s.committed[index])
		}
		block := make([]string, 0, len(unitLines)+1)
		if start > 0 {
			block = append(block, "")
		}
		block = append(block, unitLines...)
		blocks = append(blocks, committedTailBlock{lines: block})
		total += len(block)
		end = start
	}
	omitted := total > maxLines
	if !omitted && total == maxLines && end > 0 {
		// The only way earlier cells add no lines is a single empty first
		// unit, because every later unit emits a blank separator line.
		if end == 1 {
			firstLines := renderHistoryCell(s.committed[0], width)
			releaseCommittedCellRenderCache(s.committed[0])
			omitted = len(firstLines) > 0
		} else {
			omitted = true
		}
	}
	if total <= maxLines {
		if len(blocks) == 0 {
			return nil, false
		}
		lines := make([]string, 0, total)
		for i := len(blocks) - 1; i >= 0; i-- {
			lines = append(lines, blocks[i].lines...)
		}
		return lines, omitted
	}
	// Fill from the end so only the newest maxLines lines are copied.
	lines := make([]string, maxLines)
	pos := maxLines
	for i := 0; i < len(blocks) && pos > 0; i++ {
		block := blocks[i].lines
		take := min(len(block), pos)
		pos -= take
		copy(lines[pos:], block[len(block)-take:])
	}
	return lines, true
}

func joinRenderedTail(committed []string, blankSeparator bool, active []string) string {
	bytes := 0
	for _, line := range committed {
		bytes += len(line)
	}
	for _, line := range active {
		bytes += len(line)
	}
	if len(committed) > 1 {
		bytes += len(committed) - 1
	}
	if len(active) > 1 {
		bytes += len(active) - 1
	}
	if blankSeparator {
		if len(committed) == 0 {
			bytes++
		} else {
			bytes += 2
		}
	}
	var out strings.Builder
	out.Grow(bytes)
	for index, line := range committed {
		if index > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(line)
	}
	if blankSeparator {
		if len(committed) == 0 {
			out.WriteByte('\n')
		} else {
			out.WriteString("\n\n")
		}
	}
	for index, line := range active {
		if index > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(line)
	}
	return out.String()
}

// RenderLinesAt renders rich content at a temporary width, useful for the
// narrower transcript overlay without changing the main viewport's cache.
func (s *HistoryState) RenderLinesAt(width int) []string {
	if s == nil {
		return nil
	}
	if width <= 0 {
		width = s.renderWidth
	}
	if width == s.renderWidth {
		return s.RenderLines()
	}
	s.buildAlternateRenderCache(width)
	if s.active == nil {
		return append([]string(nil), s.altRender...)
	}
	activeLines := renderHistoryCell(s.active, width)
	out := make([]string, len(s.altRender), len(s.altRender)+len(activeLines)+1)
	copy(out, s.altRender)
	if len(out) > 0 {
		out = append(out, "")
	}
	return append(out, activeLines...)
}

func (s *HistoryState) buildAlternateRenderCache(width int) {
	if s.altRenderValid && s.altRenderWidth == width {
		return
	}
	render := make([]string, 0, len(s.committed)*4)
	for index := 0; index < len(s.committed); {
		cell := s.committed[index]
		key := routineToolAggregationKey(cell)
		groupEnd := index + 1
		if key != "" {
			for groupEnd < len(s.committed) && routineToolAggregationKey(s.committed[groupEnd]) == key {
				groupEnd++
			}
		}
		if index > 0 {
			render = append(render, "")
		}
		if groupEnd-index >= 2 {
			render = append(render, renderRoutineToolAggregate(key, groupEnd-index, width)...)
			for member := index; member < groupEnd; member++ {
				releaseCommittedCellRenderCache(s.committed[member])
			}
			index = groupEnd
			continue
		}
		render = append(render, renderHistoryCell(cell, width)...)
		releaseCommittedCellRenderCache(cell)
		index++
	}
	s.altRender = render
	s.altRenderWidth = width
	s.altRenderValid = true
	// Raw and alternate-width renders are mutually exclusive retained
	// copies of the same transcript; keep at most one alive.
	s.ReleaseRawTextCache()
}

func (s *HistoryState) Raw() string {
	s.buildCommittedCache()
	committedRaw := s.committedRawText()
	if s.active == nil {
		return committedRaw
	}
	activeRaw := strings.Join(s.active.RawLines(), "\n")
	if committedRaw == "" {
		return activeRaw
	}
	if activeRaw == "" {
		return committedRaw
	}
	var out strings.Builder
	out.Grow(len(committedRaw) + 1 + len(activeRaw))
	out.WriteString(committedRaw)
	out.WriteByte('\n')
	out.WriteString(activeRaw)
	return out.String()
}

// RawTailContent returns the newest raw transcript lines by scanning cells
// backwards from the tail instead of materializing the full joined committed
// transcript. The boolean reports omitted older lines.
func (s *HistoryState) RawTailContent(maxLines int) (string, bool) {
	if s == nil {
		return "", false
	}
	if maxLines <= 0 {
		return s.Raw(), false
	}
	var activeLines []string
	if s.active != nil {
		activeLines = s.active.RawLines()
	}
	if len(activeLines) >= maxLines {
		tail := activeLines
		truncated := len(activeLines) > maxLines
		if len(tail) > maxLines {
			tail = tail[len(tail)-maxLines:]
		}
		if !truncated {
			truncated = s.committedHasRawLines()
		}
		return strings.Join(tail, "\n"), truncated
	}
	remaining := maxLines - len(activeLines)
	committedTail, truncated := s.committedRawTail(remaining)
	if committedTail == "" {
		return strings.Join(activeLines, "\n"), truncated
	}
	if len(activeLines) == 0 {
		return committedTail, truncated
	}
	return committedTail + "\n" + strings.Join(activeLines, "\n"), truncated
}

func (s *HistoryState) committedHasRawLines() bool {
	for i := len(s.committed) - 1; i >= 0; i-- {
		if len(s.committed[i].RawLines()) > 0 {
			return true
		}
	}
	return false
}

// committedRawTail returns the newest maxLines committed raw lines. It walks
// cells from the tail, matching rawTextTail's trailing-newline trim and line
// count semantics without joining the whole committed transcript.
func (s *HistoryState) committedRawTail(maxLines int) (string, bool) {
	if maxLines <= 0 {
		return "", s.committedHasRawLines()
	}
	collectedRev := make([]string, 0, maxLines)
	need := maxLines
	extra := 0 // trailing empty lines trimmed by rawTextTail
	trimmingTail := true
	truncated := false

scan:
	for i := len(s.committed) - 1; i >= 0; i-- {
		lines := s.committed[i].RawLines()
		for j := len(lines) - 1; j >= 0; j-- {
			line := lines[j]
			if trimmingTail && line == "" {
				extra++
				continue
			}
			trimmingTail = false
			if need == 0 {
				truncated = true
				break scan
			}
			collectedRev = append(collectedRev, line)
			need--
		}
	}
	if !truncated && len(collectedRev)+extra > maxLines {
		truncated = true
	}
	if len(collectedRev) == 0 {
		return "", truncated
	}
	lines := make([]string, len(collectedRev))
	for i := range collectedRev {
		lines[i] = collectedRev[len(collectedRev)-1-i]
	}
	return strings.Join(lines, "\n"), truncated
}

func (s *HistoryState) committedRawText() string {
	if s.rawTextValid {
		return s.cachedRawText
	}
	var out strings.Builder
	first := true
	for _, cell := range s.committed {
		for _, line := range cell.RawLines() {
			if !first {
				out.WriteByte('\n')
			}
			out.WriteString(line)
			first = false
		}
	}
	s.cachedRawText = out.String()
	s.rawTextValid = true
	s.invalidateAlternateRenderCache()
	return s.cachedRawText
}

// cellVisualGroup classifies transcript cells into visual rhythm groups.
// Adjacent cells in the same activity or agent group render without a blank
// separator so tool telemetry stays dense; other boundaries keep breathing room.
func cellVisualGroup(cell HistoryCell) string {
	switch c := cell.(type) {
	case *ReasoningCell:
		return "activity"
	case *ExecCell, *PatchCell:
		return "activity"
	case *AgentRunCell:
		return "agent"
	case *ToolCell:
		if c != nil && strings.EqualFold(strings.TrimSpace(c.Name), "todo") {
			return ""
		}
		return "activity"
	default:
		return ""
	}
}

func needsCellSeparator(previous, current HistoryCell) bool {
	pg, cg := cellVisualGroup(previous), cellVisualGroup(current)
	return pg == "" || pg != cg
}
