package history

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/execview"
	tuistyle "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/style"
)

// ReasoningCell presents model thinking/reasoning as a collapsible, duration-aware cell.
type ReasoningCell struct {
	Content     string
	StartedAt   time.Time
	Duration    time.Duration
	TokenCount  int
	Streaming   bool
	Expanded    bool
	Spinner     string
	Icons       tuistyle.IconSet
	Highlighted bool

	streamBuilder strings.Builder
	streamText    string
	streamActive  bool
	renderCache   reasoningRenderCache

	completedBodyValid   bool
	completedBodyWidth   int
	completedBodyContent string
	completedBody        []string
}

// reasoningRenderCache memoizes the streaming render: completed content
// lines are styled once and reused; only the incomplete last line and the
// (duration-dependent) header are re-rendered per frame.
type reasoningRenderCache struct {
	width       int
	processed   int
	processedAt string
	body        []string
	headerKey   string
	headerLines []string
}

// AppendContent appends a reasoning delta without copying the accumulated
// content on every token (builder-backed, like AssistantCell.appendDelta).
func (c *ReasoningCell) AppendContent(delta string) {
	if delta == "" {
		return
	}
	if !c.streamActive || c.Content != c.streamText {
		c.streamBuilder.Reset()
		c.streamBuilder.Grow(len(c.Content) + len(delta))
		c.streamBuilder.WriteString(c.Content)
		c.streamActive = true
	}
	c.streamBuilder.WriteString(delta)
	c.Content = c.streamBuilder.String()
	c.streamText = c.Content
}

// sealStream detaches the builder once streaming ends (see AssistantCell).
func (c *ReasoningCell) sealStream() {
	if !c.streamActive {
		return
	}
	c.streamBuilder = strings.Builder{}
	c.streamText = ""
	c.streamActive = false
}

func (c *ReasoningCell) releaseRenderCache() {
	if c == nil {
		return
	}
	c.renderCache = reasoningRenderCache{}
	c.completedBodyValid = false
	c.completedBodyWidth = 0
	c.completedBodyContent = ""
	c.completedBody = nil
}

func (ReasoningCell) Kind() HistoryCellKind { return HistoryCellReasoning }

func (c *ReasoningCell) IsExpanded() bool          { return c.Expanded }
func (c *ReasoningCell) SetExpanded(expanded bool) { c.Expanded = expanded }
func (c *ReasoningCell) ToggleExpanded()           { c.Expanded = !c.Expanded }
func (c *ReasoningCell) CanExpand() bool           { return len(strings.TrimSpace(c.Content)) > 0 }

func (c *ReasoningCell) elapsedDuration() time.Duration {
	if c.Duration > 0 {
		return c.Duration
	}
	if !c.StartedAt.IsZero() {
		return time.Since(c.StartedAt)
	}
	return 0
}

func (c *ReasoningCell) summaryLabel() string {
	duration := c.elapsedDuration()
	durationStr := ""
	if duration > 0 {
		durationStr = execview.FormatDuration(duration)
	}
	var parts []string
	if durationStr != "" {
		parts = append(parts, "for "+durationStr)
	}
	if c.TokenCount > 0 {
		parts = append(parts, fmt.Sprintf("%d tokens", c.TokenCount))
	}
	if len(parts) == 0 {
		return "Thought"
	}
	return "Thought " + strings.Join(parts, " · ")
}

func (c *ReasoningCell) RenderWidth(width int) []string {
	width = max(1, width)
	icons := tuistyle.OrUnicodeIcons(c.Icons)

	if c.Streaming {
		headerLines, body, tail := c.streamingParts(width, icons)
		out := make([]string, 0, len(headerLines)+len(body)+len(tail))
		out = append(out, headerLines...)
		out = append(out, body...)
		out = append(out, tail...)
		return out
	}

	// Completed state: check if collapsed or expanded
	foldIcon := icons.FoldCollapsed
	if c.Expanded {
		foldIcon = icons.FoldExpanded
	}

	summary := c.summaryLabel()
	headerText := foldIcon + summary
	if c.Highlighted {
		headerText = "» " + headerText
	}

	styledHeader := tuistyle.ThoughtHeaderStyle.Render(headerText)
	if c.Highlighted {
		styledHeader = tuistyle.NavHighlightStyle.Render(headerText)
	}

	out := wrapStyledLines(styledHeader, width)
	if !c.Expanded || strings.TrimSpace(c.Content) == "" {
		return out
	}

	if c.completedBodyValid && c.completedBodyWidth == width && c.completedBodyContent == c.Content {
		return append(out, c.completedBody...)
	}
	// Render expanded content with subtle border
	content := strings.TrimSpace(c.Content)
	body := make([]string, 0, strings.Count(content, "\n")+1)
	border := tuistyle.DiffFrameStyle.Render("  │ ")
	emptyBorder := tuistyle.DiffFrameStyle.Render("  │")
	for _, line := range strings.Split(content, "\n") {
		if strings.TrimSpace(line) == "" {
			body = append(body, emptyBorder)
			continue
		}
		for _, wrapped := range safeWrappedLines(line, max(1, width-4)) {
			body = append(body, border+tuistyle.ThoughtBodyStyle.Render(wrapped))
		}
	}
	c.completedBodyValid = true
	c.completedBodyWidth = width
	c.completedBodyContent = c.Content
	c.completedBody = body
	out = append(out, body...)
	return out
}

// streamingParts renders the streaming header and body incrementally.
// Completed content lines are styled once and cached in renderCache.body;
// only the incomplete final raw line is re-rendered. The returned body
// slice is shared cache — callers must not mutate it.
func (c *ReasoningCell) streamingParts(width int, icons tuistyle.IconSet) (headerLines []string, body []string, tail []string) {
	cache := &c.renderCache
	durationStr := ""
	if duration := c.elapsedDuration(); duration > 0 {
		durationStr = " (" + execview.FormatDuration(duration) + ")"
	}
	headerKey := strconv.Itoa(width) + "|" + icons.Thought + "|" + durationStr + "|" + c.Spinner
	if cache.headerKey != headerKey || cache.width != width {
		indicator := ""
		if c.Spinner != "" {
			indicator = " " + c.Spinner
		}
		header := tuistyle.ActivityStyle.Render(icons.Thought+"Thinking"+durationStr) + indicator
		cache.headerLines = wrapStyledLines(header, width)
		cache.headerKey = headerKey
		if cache.width != width {
			cache.body = nil
			cache.processed = 0
			cache.processedAt = ""
			cache.width = width
		}
	}
	headerLines = cache.headerLines
	if !c.Expanded || strings.TrimSpace(c.Content) == "" {
		return headerLines, nil, nil
	}
	content := strings.TrimSpace(c.Content)
	completeEnd := strings.LastIndexByte(content, '\n') + 1
	if cache.processed > completeEnd || !reasoningCachePrefixMatches(content, cache) {
		cache.body = nil
		cache.processed = 0
		cache.processedAt = ""
	}
	if cache.processed < completeEnd {
		segment := content[cache.processed:completeEnd]
		for offset := 0; offset < len(segment); {
			relativeEnd := strings.IndexByte(segment[offset:], '\n')
			if relativeEnd < 0 {
				break
			}
			end := offset + relativeEnd
			for _, wrapped := range safeWrappedLines(segment[offset:end], max(1, width-4)) {
				cache.body = append(cache.body, tuistyle.ThoughtBodyStyle.Render("  │ "+wrapped))
			}
			offset = end + 1
		}
		cache.processed = completeEnd
		cache.processedAt = assistantCacheTail(content[:completeEnd])
	}
	body = cache.body
	if completeEnd < len(content) {
		for _, wrapped := range safeWrappedLines(content[completeEnd:], max(1, width-4)) {
			tail = append(tail, tuistyle.ThoughtBodyStyle.Render("  │ "+wrapped))
		}
	}
	return headerLines, body, tail
}

func reasoningCachePrefixMatches(content string, cache *reasoningRenderCache) bool {
	if cache.processed == 0 || cache.processedAt == "" {
		return true
	}
	if cache.processed > len(content) || len(cache.processedAt) > cache.processed {
		return false
	}
	start := cache.processed - len(cache.processedAt)
	return content[start:cache.processed] == cache.processedAt
}

// renderTailWidth returns only the newest maxLines lines of the full
// render plus the total line count, without copying the cached body.
func (c *ReasoningCell) renderTailWidth(width int, maxLines int) ([]string, int) {
	if !c.Streaming || maxLines <= 0 {
		lines := c.RenderWidth(width)
		return lines, len(lines)
	}
	width = max(1, width)
	icons := tuistyle.OrUnicodeIcons(c.Icons)
	headerLines, body, tail := c.streamingParts(width, icons)
	if !c.Expanded {
		return headerLines, len(headerLines)
	}
	total := len(headerLines) + len(body) + len(tail)
	if len(tail) >= maxLines {
		return tail[len(tail)-maxLines:], total
	}
	need := maxLines - len(tail)
	var prefix []string
	if need <= len(body) {
		prefix = body[len(body)-need:]
		need = 0
	} else {
		prefix = body
		need -= len(body)
	}
	if need > 0 {
		// Header lines precede the body in the full render.
		hdrNeed := min(need, len(headerLines))
		prefix = append(append([]string{}, headerLines[len(headerLines)-hdrNeed:]...), prefix...)
	}
	out := make([]string, 0, len(prefix)+len(tail))
	out = append(out, prefix...)
	out = append(out, tail...)
	return out, total
}

func (c *ReasoningCell) RawLines() []string {
	if strings.TrimSpace(c.Content) == "" {
		return []string{c.summaryLabel()}
	}
	out := []string{c.summaryLabel()}
	for _, line := range strings.Split(c.Content, "\n") {
		out = append(out, sanitizeBubbleText(line))
	}
	return out
}

func (c *ReasoningCell) LineCount() int {
	return len(c.RawLines())
}

// Ensure interface satisfaction
var _ CollapsibleCell = (*ReasoningCell)(nil)
