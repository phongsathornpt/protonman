package history

import (
	"strings"
	"unicode/utf8"

	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
)

// UserCell renders submitted user input.
type UserCell struct {
	Text  string
	Icons tuistyle.IconSet
}

func (UserCell) Kind() HistoryCellKind { return HistoryCellUser }
func (c UserCell) RenderWidth(width int) []string {
	text := strings.TrimRight(c.Text, "\n")
	if text == "" {
		return nil
	}
	wrapWidth := max(1, width-2)
	var lines []string
	for _, rawLine := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if !isAttachmentLine(rawLine) {
			rawLine = textview.NormalizeThai(rawLine)
		}
		wrapped := safeWrappedLines(rawLine, wrapWidth)
		if len(wrapped) == 0 {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, wrapped...)
	}
	if len(lines) == 0 {
		return nil
	}
	out := make([]string, 0, len(lines))
	for index, line := range lines {
		prefix := "  "
		if index == 0 {
			prefix = tuistyle.GlyphMark
		}
		if isAttachmentLine(line) {
			out = append(out, tuistyle.UserStyle.Render(prefix)+renderAttachmentPill(line, c.Icons))
		} else {
			out = append(out, tuistyle.UserStyle.Render(prefix)+tuistyle.UserStyle.Bold(true).Render(line))
		}
	}
	return out
}

func isAttachmentLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return (strings.HasPrefix(trimmed, "[Attached Image:") ||
		strings.HasPrefix(trimmed, "[Attached File:") ||
		strings.HasPrefix(trimmed, "[Reference to ")) &&
		strings.HasSuffix(trimmed, "]")
}

func renderAttachmentPill(line string, icons tuistyle.IconSet) string {
	trimmed := strings.TrimSpace(line)
	content := trimmed[1 : len(trimmed)-1]
	icon := icons.Attachment
	if icon == "" {
		icon = tuistyle.ASCIIAttachment
	}
	if strings.HasPrefix(content, "Attached Image:") {
		if icons.Image != "" {
			icon = icons.Image
		} else {
			icon = tuistyle.ASCIIImage
		}
	} else if strings.HasPrefix(content, "Reference to ") {
		if icons.Link != "" {
			icon = icons.Link
		} else {
			icon = tuistyle.ASCIILink
		}
	}
	return tuistyle.InfoStyle.Render("[" + icon + content + "]")
}
func (c UserCell) RawLines() []string { return rawTextLines(c.Text) }
func (c UserCell) LineCount() int     { return len(c.RawLines()) }

// AssistantCell is mutable while assistant output is streaming.
type AssistantCell struct {
	Text          string
	renderCache   assistantRenderCache
	streamBuilder strings.Builder
	streamText    string
	streamActive  bool
}

type assistantRenderCache struct {
	width       int
	processed   int
	processedAt string
	lines       []string
	decorated   []string
	state       textview.MarkdownState
}

func (c *AssistantCell) appendDelta(delta string) {
	if delta == "" {
		return
	}
	if !c.streamActive || c.Text != c.streamText {
		c.streamBuilder.Reset()
		c.streamBuilder.Grow(len(c.Text) + len(delta))
		c.streamBuilder.WriteString(c.Text)
		c.streamActive = true
	}
	c.streamBuilder.WriteString(delta)
	c.Text = c.streamBuilder.String()
	c.streamText = c.Text
}

func (c *AssistantCell) sealStream() {
	if !c.streamActive {
		return
	}
	// Detach (do not Reset) the builder: Text aliases its backing array, and
	// dropping the builder value leaves that array owned solely by Text —
	// no full-text clone is needed. A later appendDelta starts a fresh
	// builder and copies Text into it.
	c.streamBuilder = strings.Builder{}
	c.streamText = ""
	c.streamActive = false
	if c.renderCache.processed > 0 && c.renderCache.processed <= len(c.Text) {
		c.renderCache.processedAt = assistantCacheTail(c.Text[:c.renderCache.processed])
	}
}

func (*AssistantCell) Kind() HistoryCellKind { return HistoryCellAssistant }
func (c *AssistantCell) RenderWidth(width int) []string {
	text := assistantIncrementalText(c.Text)
	if text == "" {
		return nil
	}
	return c.renderAssistantIncremental(text, max(1, width-2))
}

func assistantIncrementalText(text string) string {
	if !strings.HasSuffix(text, "\n") {
		return text
	}
	end := len(text) - 1
	for end > 0 && text[end-1] == '\n' {
		end--
	}
	return text[:end+1]
}

// assistantRenderParts splits a full render into the cached stable prefix,
// the freshly-rendered incomplete tail, and the unterminated-fence marker.
// incremental=true means the cache path was used (stable lines are shared,
// never copied); false is the '\r' fallback where tail holds every line.
func (c *AssistantCell) assistantRenderParts(text string, width int) (stable []string, tail []string, marker string, incremental bool) {
	if strings.ContainsRune(text, '\r') {
		c.renderCache = assistantRenderCache{}
		return nil, decorateAssistantLines(textview.RenderMarkdownLines(text, width), 0), "", false
	}
	cache, completeEnd := c.updateAssistantRenderCache(text, width)
	stableLen := len(cache.decorated)
	state := cache.state
	rest := text[completeEnd:]
	if rest == "" && !state.InFence() {
		for stableLen > 0 && cache.lines[stableLen-1] == "" {
			stableLen--
		}
	}
	stable = cache.decorated[:stableLen]
	if rest != "" {
		tail = decorateAssistantLines(textview.RenderMarkdownLine(rest, width, &state), stableLen)
	}
	if state.InFence() {
		label := state.FenceLang()
		if label == "" {
			label = "code"
		}
		markerText := tuistyle.MarkdownCodeGutterStyle.Render("  ╰─ " + label + " (unterminated)")
		marker = assistantDecoratedLine(markerText, stableLen+len(tail))
	}
	return stable, tail, marker, true
}

func (c *AssistantCell) renderAssistantIncremental(text string, width int) []string {
	stable, tail, marker, incremental := c.assistantRenderParts(text, width)
	if !incremental {
		return tail
	}
	if len(tail) == 0 && marker == "" {
		return stable
	}
	out := append([]string(nil), stable...)
	out = append(out, tail...)
	if marker != "" {
		out = append(out, marker)
	}
	return out
}

// renderTailWidth returns only the newest maxLines lines of the full
// render plus the total line count, without copying the stable prefix.
func (c *AssistantCell) renderTailWidth(width int, maxLines int) ([]string, int) {
	text := assistantIncrementalText(c.Text)
	if text == "" || maxLines <= 0 {
		return nil, 0
	}
	stable, tail, marker, incremental := c.assistantRenderParts(text, max(1, width-2))
	if !incremental {
		total := len(tail)
		if total > maxLines {
			tail = tail[total-maxLines:]
		}
		return tail, total
	}
	total := len(stable) + len(tail)
	if marker != "" {
		total++
	}
	// Suffix assembly: take from the tail/marker first, then the end of
	// the stable prefix (subslice — strings are shared, no line copies).
	suffix := tail
	if marker != "" {
		suffix = append(append([]string{}, tail...), marker)
	}
	if len(suffix) >= maxLines {
		return suffix[len(suffix)-maxLines:], total
	}
	need := maxLines - len(suffix)
	if need > len(stable) {
		need = len(stable)
	}
	out := make([]string, 0, need+len(suffix))
	out = append(out, stable[len(stable)-need:]...)
	out = append(out, suffix...)
	return out, total
}

func (c *AssistantCell) updateAssistantRenderCache(text string, width int) (*assistantRenderCache, int) {
	cache := &c.renderCache
	if cache.width != width || cache.processed > len(text) || !assistantCachePrefixMatches(text, cache) {
		*cache = assistantRenderCache{width: width}
	}
	completeEnd := strings.LastIndexByte(text, '\n') + 1
	if completeEnd < cache.processed {
		*cache = assistantRenderCache{width: width}
	}
	if cache.processed < completeEnd {
		segment := text[cache.processed:completeEnd]
		for offset := 0; offset < len(segment); {
			relativeEnd := strings.IndexByte(segment[offset:], '\n')
			if relativeEnd < 0 {
				break
			}
			end := offset + relativeEnd
			lines := textview.RenderMarkdownLine(segment[offset:end], width, &cache.state)
			start := len(cache.lines)
			cache.lines = append(cache.lines, lines...)
			cache.decorated = appendAssistantDecoratedLines(cache.decorated, lines, start)
			offset = end + 1
		}
		cache.processed = completeEnd
		cache.processedAt = assistantCacheTail(text[:completeEnd])
	}
	return cache, completeEnd
}

func appendAssistantDecoratedLines(dst []string, lines []string, start int) []string {
	for index, line := range lines {
		dst = append(dst, assistantDecoratedLine(line, start+index))
	}
	return dst
}

func decorateAssistantLines(lines []string, start int) []string {
	if len(lines) == 0 {
		return nil
	}
	out := make([]string, len(lines))
	for index, line := range lines {
		out[index] = assistantDecoratedLine(line, start+index)
	}
	return out
}

func assistantDecoratedLine(line string, index int) string {
	if index == 0 {
		return "● " + line
	}
	return "  " + line
}

func assistantCachePrefixMatches(text string, cache *assistantRenderCache) bool {
	if cache.processed == 0 || cache.processedAt == "" {
		return true
	}
	if cache.processed > len(text) || len(cache.processedAt) > cache.processed {
		return false
	}
	start := cache.processed - len(cache.processedAt)
	return text[start:cache.processed] == cache.processedAt
}

func assistantCacheTail(text string) string {
	const tailBytes = 64
	if len(text) <= tailBytes {
		return text
	}
	start := len(text) - tailBytes
	for start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	return text[start:]
}

func (c *AssistantCell) releaseRenderCache() {
	if c == nil {
		return
	}
	c.renderCache = assistantRenderCache{}
}

func (c *AssistantCell) RawLines() []string { return rawTextLines(c.Text) }
func (c *AssistantCell) LineCount() int     { return len(c.RawLines()) }
