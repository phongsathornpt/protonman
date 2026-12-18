//go:build desktop || desktop_gio

package shell

import (
	"fmt"
	"image/color"
	"io"
	"strings"
	"time"

	"gioui.org/unit"

	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"gioui.org/x/richtext"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

// Markdown and code rendering, including the span caches that keep re-parsing
// a rendered block off the layout goroutine.
func (s *Shell) layoutMarkdown(gtx layout.Context, key conversationCacheKey, source string, fallback color.NRGBA) layout.Dimensions {
	if strings.TrimSpace(source) == "" {
		s.dropMarkdownCache(key)
		return layout.Dimensions{}
	}
	if len(source) > maxMarkdownRenderBytes {
		s.dropMarkdownCache(key)
		return s.layoutLabel(gtx, source, textChatBody, font.Normal, fallback, 0)
	}
	cached, ok := s.conversationCache[key]
	if !ok || cached.source != source {
		spans, err := s.conversationMarkdown.Render([]byte(markdownSoftbreakSpaces(source)))
		if err != nil {
			s.dropMarkdownCache(key)
			cached = conversationMarkdownCache{source: source, plain: true}
			if !s.storeMarkdownCache(key, cached) {
				return s.layoutLabel(gtx, source, textChatBody, font.Normal, fallback, 0)
			}
			cached = s.conversationCache[key]
		} else {
			monoFace := s.theme.MonoFont(font.Normal).Typeface
			codeColor := s.theme.Colors.Primary
			for index := range spans {
				span := &spans[index]
				span.Interactive = false
				if span.Size > textChatBody {
					span.Font.Weight = font.Bold
				}
				if span.Font.Typeface == monoFace {
					span.Color = codeColor
				}
			}
			preserveMarkdownSpanSpaces(spans)
			spans = coalesceMarkdownSpans(spans)
			spans = splitMarkdownLineBreakSpans(spans)
			if len(spans) > maxMarkdownRenderSpans {
				cached = conversationMarkdownCache{source: source, paged: true}
				s.storeMarkdownCache(key, cached)
				return s.layoutLargeMessage(gtx, key, source, fallback)
			}
			cached = conversationMarkdownCache{source: source, spans: spans}
			if !s.storeMarkdownCache(key, cached) {
				return s.layoutLabel(gtx, source, textChatBody, font.Normal, fallback, 0)
			}
			cached = s.conversationCache[key]
		}
	}
	if cached.paged {
		return s.layoutLargeMessage(gtx, key, source, fallback)
	}
	if cached.plain {
		return s.layoutLabel(gtx, source, textChatBody, font.Normal, fallback, 0)
	}
	rich := richtext.Text(nil, s.theme.Material.Shaper, cached.spans...)
	rich.LineHeight = unit.Sp(23)
	rich.LineHeightScale = 1
	return rich.Layout(gtx)
}

// coalesceMarkdownSpans merges adjacent spans that share the same visual
// attributes. Markdown renderers emit style boundaries liberally, and every
// span becomes a separate Gio shaper cache entry per layout pass.
func coalesceMarkdownSpans(spans []richtext.SpanStyle) []richtext.SpanStyle {
	if len(spans) < 2 {
		return spans
	}
	out := make([]richtext.SpanStyle, 0, len(spans))
	for i := 0; i < len(spans); {
		span := spans[i]
		if span.Content == "" {
			i++
			continue
		}
		runEnd := i + 1
		runBytes := len(span.Content)
		for runEnd < len(spans) {
			next := spans[runEnd]
			if next.Content == "" || !sameMarkdownSpanStyle(span, next) {
				break
			}
			runBytes += len(next.Content)
			runEnd++
		}
		if runEnd == i+1 {
			out = append(out, span)
			i = runEnd
			continue
		}
		var b strings.Builder
		b.Grow(runBytes)
		for j := i; j < runEnd; j++ {
			b.WriteString(spans[j].Content)
		}
		span.Content = b.String()
		out = append(out, span)
		i = runEnd
	}
	return out
}

func sameMarkdownSpanStyle(left, right richtext.SpanStyle) bool {
	return !left.Interactive && !right.Interactive &&
		left.Font == right.Font && left.Size == right.Size && left.Color == right.Color
}

// splitMarkdownLineBreakSpans isolates newline runes into their own spans.
// Gio's styledtext lays out each style span independently; a newline inside a
// span containing fallback glyphs (arrows, em dashes, Thai) emits an extra
// line, while a dedicated newline span advances exactly one line. Keeping one
// line per span also makes span count a direct proxy for shaper cache entries.
func splitMarkdownLineBreakSpans(spans []richtext.SpanStyle) []richtext.SpanStyle {
	out := make([]richtext.SpanStyle, 0, len(spans)+4)
	for _, span := range spans {
		content := span.Content
		if !strings.ContainsRune(content, '\n') {
			out = append(out, span)
			continue
		}
		for len(content) > 0 {
			index := strings.IndexByte(content, '\n')
			if index < 0 {
				span.Content = content
				out = append(out, span)
				break
			}
			if index > 0 {
				part := span
				part.Content = content[:index]
				out = append(out, part)
			}
			lineBreak := span
			lineBreak.Content = "\n"
			out = append(out, lineBreak)
			content = content[index+1:]
		}
	}
	return out
}

// preserveMarkdownSpanSpaces keeps spaces that sit on style boundaries (for
// example before and after inline code). The markdown renderer emits each
// style as its own span, and Gio's styledtext shapes spans independently,
// trimming trailing spaces from each span. Move trailing horizontal space to
// the following span so the visual text keeps its original spacing.
func preserveMarkdownSpanSpaces(spans []richtext.SpanStyle) {
	for index := 0; index+1 < len(spans); index++ {
		content := spans[index].Content
		if content == "" {
			continue
		}
		cut := len(content)
		for cut > 0 && (content[cut-1] == ' ' || content[cut-1] == '\t') {
			cut--
		}
		if cut == len(content) {
			continue
		}
		spaces := content[cut:]
		spans[index].Content = content[:cut]
		spans[index+1].Content = spaces + spans[index+1].Content
	}
}

// markdownSoftbreakSpaces joins wrapped prose lines with a space before the
// upstream markdown renderer sees them. The gio markdown renderer emits
// softbreak-separated lines as adjacent spans without inserting a separator,
// which jams words together ("doc.gointernal/..."). Replacing only soft line
// breaks preserves block constructs (headings, lists, quotes, fences, tables,
// indented code) while keeping a single plain-text span for wrapped prose.
func markdownSoftbreakSpaces(src string) string {
	if !strings.Contains(src, "\n") {
		return src
	}
	lines := strings.Split(src, "\n")
	inFence := make([]bool, len(lines))
	var fence byte
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		isFence := strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")
		if fence != 0 {
			inFence[i] = true
			if isFence && trimmed[0] == fence {
				fence = 0
			}
			continue
		}
		if isFence {
			inFence[i] = true
			fence = trimmed[0]
		}
	}
	var b strings.Builder
	b.Grow(len(src) + 16)
	for i, line := range lines {
		if i > 0 {
			prev := lines[i-1]
			if joinMarkdownLines(prev, line, inFence[i-1], inFence[i]) {
				b.WriteByte(' ')
			} else {
				b.WriteByte('\n')
			}
		}
		b.WriteString(line)
	}
	return b.String()
}

func joinMarkdownLines(prev, next string, prevFence, nextFence bool) bool {
	if prevFence || nextFence {
		return false
	}
	prevTrimmed := strings.TrimSpace(prev)
	nextTrimmed := strings.TrimSpace(next)
	if prevTrimmed == "" || nextTrimmed == "" {
		return false
	}
	if markdownLineEndsBlock(prevTrimmed) || markdownLineStartsBlock(prev, next) {
		return false
	}
	return true
}

func markdownLineEndsBlock(trimmed string) bool {
	if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ">") ||
		strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") ||
		strings.HasPrefix(trimmed, "|") || strings.HasPrefix(trimmed, "<") {
		return true
	}
	return isMarkdownThematicBreak(trimmed)
}

func markdownLineStartsBlock(prev, next string) bool {
	nextTrimmed := strings.TrimSpace(next)
	if strings.HasPrefix(nextTrimmed, "#") || strings.HasPrefix(nextTrimmed, ">") ||
		strings.HasPrefix(nextTrimmed, "```") || strings.HasPrefix(nextTrimmed, "~~~") ||
		strings.HasPrefix(nextTrimmed, "|") || strings.HasPrefix(nextTrimmed, "<") {
		return true
	}
	if strings.HasPrefix(next, "\t") || strings.HasPrefix(next, "    ") {
		return true
	}
	if isMarkdownThematicBreak(nextTrimmed) || isSetextUnderline(nextTrimmed) {
		return true
	}
	if strings.HasPrefix(nextTrimmed, "- ") || strings.HasPrefix(nextTrimmed, "* ") || strings.HasPrefix(nextTrimmed, "+ ") {
		return true
	}
	return isOrderedListMarker(nextTrimmed)
}

func isMarkdownThematicBreak(trimmed string) bool {
	if len(trimmed) < 3 {
		return false
	}
	ch := trimmed[0]
	if ch != '-' && ch != '*' && ch != '_' {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] == ' ' || trimmed[i] == '\t' {
			continue
		}
		if trimmed[i] != ch {
			return false
		}
	}
	return true
}

func isSetextUnderline(trimmed string) bool {
	if trimmed == "" {
		return false
	}
	ch := trimmed[0]
	if ch != '=' && ch != '-' {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != ch {
			return false
		}
	}
	return true
}

func isOrderedListMarker(trimmed string) bool {
	i := 0
	for i < len(trimmed) && trimmed[i] >= '0' && trimmed[i] <= '9' {
		i++
	}
	if i == 0 || i >= len(trimmed) {
		return false
	}
	if trimmed[i] != '.' && trimmed[i] != ')' {
		return false
	}
	return i+1 < len(trimmed) && (trimmed[i+1] == ' ' || trimmed[i+1] == '\t')
}

func (s *Shell) responseBlocks(key conversationCacheKey, source string) []markdownBlock {
	if cached, ok := s.conversationResponseCache[key]; ok && cached.source == source {
		return cached.blocks
	}
	blocks := splitMarkdownCodeBlocks(source)
	if source == "" || len(source) > maxResponseSplitSourceBytes {
		return blocks
	}
	if s.conversationResponseCache == nil {
		s.conversationResponseCache = make(map[conversationCacheKey]conversationResponseCache)
	}
	entryBytes := responseSplitRetainedEstimate + len(source) + len(blocks)*16
	if entryBytes > maxResponseSplitCacheBytes {
		return blocks
	}
	if previous, ok := s.conversationResponseCache[key]; ok {
		s.conversationResponseBytes -= responseSplitRetainedEstimate + len(previous.source) + len(previous.blocks)*16
		delete(s.conversationResponseCache, key)
		for index, id := range s.conversationResponseOrder {
			if id == key {
				s.conversationResponseOrder = append(s.conversationResponseOrder[:index], s.conversationResponseOrder[index+1:]...)
				break
			}
		}
	}
	for len(s.conversationResponseCache) >= maxResponseSplitCacheEntries || s.conversationResponseBytes+entryBytes > maxResponseSplitCacheBytes {
		if len(s.conversationResponseOrder) == 0 {
			break
		}
		oldest := s.conversationResponseOrder[0]
		s.conversationResponseOrder = s.conversationResponseOrder[1:]
		if previous, ok := s.conversationResponseCache[oldest]; ok {
			delete(s.conversationResponseCache, oldest)
			s.conversationResponseBytes -= responseSplitRetainedEstimate + len(previous.source) + len(previous.blocks)*16
		}
	}
	s.conversationResponseCache[key] = conversationResponseCache{source: source, blocks: blocks}
	s.conversationResponseOrder = append(s.conversationResponseOrder, key)
	s.conversationResponseBytes += entryBytes
	return blocks
}

func (s *Shell) layoutRichResponse(gtx layout.Context, key conversationCacheKey, blocks []markdownBlock, foreground color.NRGBA) layout.Dimensions {
	if len(blocks) == 0 {
		return layout.Dimensions{}
	}
	if len(blocks) == 1 && blocks[0].Kind == markdownBlockText {
		return s.layoutMarkdown(gtx, key, blocks[0].Text, foreground)
	}

	blockChildren := make([]layout.FlexChild, 0, len(blocks))
	for idx, b := range blocks {
		blockIdx := idx
		block := b
		subKey := conversationCacheKey{
			sessionID: key.sessionID,
			itemID:    fmt.Sprintf("%s-b%d", key.itemID, blockIdx),
		}
		switch block.Kind {
		case markdownBlockCode:
			blockChildren = append(blockChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 6, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutCodeCard(gtx, subKey, block.Lang, block.Code)
				})
			}))
		case markdownBlockCallout:
			if strings.TrimSpace(block.Text) != "" {
				blockChildren = append(blockChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 8, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return s.layoutCalloutCard(gtx, block.Text)
					})
				}))
			}
		default:
			if strings.TrimSpace(block.Text) != "" {
				blockChildren = append(blockChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutMarkdown(gtx, subKey, block.Text, foreground)
				}))
			}
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, blockChildren...)
}

// layoutCalloutCard renders a blockquote callout as the primary-tinted card
// shown in the long-context reference: 1dp primary border at 28% alpha,
// primary-tinted surface, 8dp radius, and compact 12sp body copy.
func (s *Shell) layoutCalloutCard(gtx layout.Context, text string) layout.Dimensions {
	background := uikit.InterpolateColor(s.theme.Colors.Surface, s.theme.Colors.Primary, 0.09)
	border := uikit.InterpolateColor(s.theme.Colors.Surface, s.theme.Colors.Primary, 0.28)
	return s.roundedBorderSurface(gtx, shapeMedium, background, border, 1, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 8, Bottom: 8, Left: 11, Right: 11}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			rich := richtext.Text(nil, s.theme.Material.Shaper, s.calloutSpans(text)...)
			rich.LineHeight = unit.Sp(19)
			rich.LineHeightScale = 1
			return rich.Layout(gtx)
		})
	})
}

// calloutSpans parses `**bold**` and “ `inline code` “ segments into
// rich-text spans so callout lead-ins and code tokens render cleanly instead
// of leaking raw markdown delimiters.
func (s *Shell) calloutSpans(text string) []richtext.SpanStyle {
	parts := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "**")
	spans := make([]richtext.SpanStyle, 0, len(parts))
	for index, part := range parts {
		if part == "" {
			continue
		}
		isBold := index%2 == 1
		baseFont := s.theme.TextFont(font.Normal)
		baseColor := s.theme.Colors.OnSurfaceVariant
		if isBold {
			baseFont = s.theme.TextFont(font.SemiBold)
			baseColor = s.theme.Colors.OnSurface
		}
		codeParts := strings.Split(part, "`")
		if len(codeParts)%2 == 0 {
			// Unbalanced backtick — keep literal text rather than swallowing the rest.
			spans = append(spans, richtext.SpanStyle{
				Font:    baseFont,
				Size:    textBodySmall,
				Color:   baseColor,
				Content: part,
			})
			continue
		}
		for cIdx, seg := range codeParts {
			if seg == "" {
				continue
			}
			style := richtext.SpanStyle{
				Font:    baseFont,
				Size:    textBodySmall,
				Color:   baseColor,
				Content: seg,
			}
			if cIdx%2 == 1 {
				style.Font = s.theme.MonoFont(font.Normal)
				style.Color = s.theme.Colors.Primary
			}
			spans = append(spans, style)
		}
	}
	return spans
}

func (s *Shell) layoutCodeCard(gtx layout.Context, key conversationCacheKey, lang, code string) layout.Dimensions {
	keyStr := key.sessionID + ":" + key.itemID
	copyBtn, ok := s.codeCopyButtons[keyStr]
	if !ok {
		copyBtn = new(widget.Clickable)
		if s.codeCopyButtons == nil {
			s.codeCopyButtons = make(map[string]*widget.Clickable)
		}
		pruneButtonMap(s.codeCopyButtons)
		s.codeCopyButtons[keyStr] = copyBtn
	}

	now := gtx.Now
	if now.IsZero() {
		now = time.Now()
	}
	if copyBtn.Clicked(gtx) {
		gtx.Execute(clipboard.WriteCmd{
			Type: "application/text",
			Data: io.NopCloser(strings.NewReader(code)),
		})
		if s.codeCopiedAt == nil {
			s.codeCopiedAt = make(map[string]time.Time)
		}
		s.codeCopiedAt[keyStr] = now
		gtx.Execute(op.InvalidateCmd{At: now.Add(2 * time.Second)})
	}

	copied := false
	if s.codeCopiedAt != nil {
		if t, ok := s.codeCopiedAt[keyStr]; ok {
			if resetAt := t.Add(2 * time.Second); now.Before(resetAt) {
				copied = true
				gtx.Execute(op.InvalidateCmd{At: resetAt})
			} else {
				delete(s.codeCopiedAt, keyStr)
			}
		}
	}

	return s.roundedBorderSurface(gtx, shapeSmall, s.theme.Colors.SurfaceContainerLowest, s.theme.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
		return layout.Stack{Alignment: layout.NE}.Layout(gtx,
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return uikit.Inset{Top: 10, Bottom: 10, Left: 12, Right: 40}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					spans := s.cachedCodeSpans(key, lang, code)
					return richtext.Text(nil, s.theme.Material.Shaper, spans...).Layout(gtx)
				})
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					icon := uikit.KindCopy
					btColor := s.theme.Colors.OnSurfaceVariant
					description := "Copy code"
					if copied {
						icon = uikit.KindCheck
						btColor = s.theme.Colors.OnSuccessContainer
						description = "Copied"
					}
					return s.layoutGhostIconAction(gtx, copyBtn, icon, description, btColor)
				})
			}),
		)
	})
}

func codeCacheEntryBytes(key conversationCacheKey, cached conversationCodeCache) int {
	bytes := 128 + len(key.sessionID) + len(key.itemID) + len(cached.lang) + len(cached.source)
	for _, span := range cached.spans {
		bytes += markdownSpanRetainedEstimate + len(span.Content)
	}
	return bytes
}

func (s *Shell) cachedCodeSpans(key conversationCacheKey, lang, code string) []richtext.SpanStyle {
	if cached, ok := s.conversationCodeCache[key]; ok && cached.source == code && cached.lang == lang {
		return cached.spans
	}
	spans := highlightCodeSpans(s.theme, lang, code)
	entry := conversationCodeCache{source: code, lang: lang, spans: spans}
	entry.bytes = codeCacheEntryBytes(key, entry)
	if entry.bytes > maxConversationCacheBytes {
		return spans
	}
	if s.conversationCodeCache == nil {
		s.conversationCodeCache = make(map[conversationCacheKey]conversationCodeCache)
	}
	if _, ok := s.conversationCodeCache[key]; ok {
		for index, id := range s.conversationCodeCacheOrder {
			if id == key {
				s.conversationCodeCacheOrder = append(s.conversationCodeCacheOrder[:index], s.conversationCodeCacheOrder[index+1:]...)
				break
			}
		}
		if previous, ok := s.conversationCodeCache[key]; ok {
			s.conversationCodeCacheBytes -= previous.bytes
		}
		delete(s.conversationCodeCache, key)
	}
	for len(s.conversationCodeCache) >= maxConversationCacheEntries || s.conversationCodeCacheBytes+entry.bytes > maxConversationCacheBytes {
		if len(s.conversationCodeCacheOrder) == 0 {
			break
		}
		oldest := s.conversationCodeCacheOrder[0]
		s.conversationCodeCacheOrder = s.conversationCodeCacheOrder[1:]
		if previous, ok := s.conversationCodeCache[oldest]; ok {
			delete(s.conversationCodeCache, oldest)
			s.conversationCodeCacheBytes -= previous.bytes
		}
	}
	s.conversationCodeCache[key] = entry
	s.conversationCodeCacheOrder = append(s.conversationCodeCacheOrder, key)
	s.conversationCodeCacheBytes += entry.bytes
	return spans
}

func markdownCacheEntryBytes(key conversationCacheKey, cached conversationMarkdownCache) int {
	bytes := 128 + len(key.sessionID) + len(key.itemID) + len(cached.source)
	for _, span := range cached.spans {
		bytes += markdownSpanRetainedEstimate + len(span.Content)
	}
	return bytes
}

func (s *Shell) storeMarkdownCache(key conversationCacheKey, cached conversationMarkdownCache) bool {
	cached.bytes = markdownCacheEntryBytes(key, cached)
	if cached.bytes > maxConversationCacheBytes {
		cached.spans = nil
		cached.plain = true
		cached.bytes = markdownCacheEntryBytes(key, cached)
		if cached.bytes > maxConversationCacheBytes {
			s.dropMarkdownCache(key)
			return false
		}
	}
	if previous, ok := s.conversationCache[key]; ok {
		s.conversationCacheBytes -= previous.bytes
		delete(s.conversationCache, key)
		for index, id := range s.conversationCacheOrder {
			if id == key {
				s.conversationCacheOrder = append(s.conversationCacheOrder[:index], s.conversationCacheOrder[index+1:]...)
				break
			}
		}
	}
	for len(s.conversationCache) >= maxConversationCacheEntries || s.conversationCacheBytes+cached.bytes > maxConversationCacheBytes {
		if len(s.conversationCacheOrder) == 0 {
			break
		}
		oldest := s.conversationCacheOrder[0]
		s.conversationCacheOrder = s.conversationCacheOrder[1:]
		if previous, ok := s.conversationCache[oldest]; ok {
			delete(s.conversationCache, oldest)
			s.conversationCacheBytes -= previous.bytes
		}
	}
	s.conversationCache[key] = cached
	s.conversationCacheOrder = append(s.conversationCacheOrder, key)
	s.conversationCacheBytes += cached.bytes
	return true
}

func (s *Shell) dropMarkdownCache(key conversationCacheKey) {
	if cached, ok := s.conversationCache[key]; ok {
		delete(s.conversationCache, key)
		s.conversationCacheBytes -= cached.bytes
	}
	for index, id := range s.conversationCacheOrder {
		if id == key {
			s.conversationCacheOrder = append(s.conversationCacheOrder[:index], s.conversationCacheOrder[index+1:]...)
			break
		}
	}
}
