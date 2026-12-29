package textview

import (
	"strings"
	"sync"
	"unicode"

	"charm.land/lipgloss/v2"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
)

var (
	markdownH1Style          = tuistyle.MarkdownHeadingStyle
	markdownH2Style          = tuistyle.MarkdownH2Style
	markdownH3Style          = tuistyle.MarkdownH3Style
	markdownItalicStyle      = tuistyle.MarkdownItalicStyle
	markdownCodeStyle        = tuistyle.MarkdownCodeStyle
	markdownCodeGutterStyle  = tuistyle.MarkdownCodeGutterStyle
	markdownCodeHeaderStyle  = tuistyle.MarkdownCodeHeaderStyle
	markdownQuoteStyle       = tuistyle.MarkdownQuoteStyle
	markdownBulletStyle      = tuistyle.MarkdownBulletStyle
	markdownBoldStyle        = tuistyle.MarkdownBoldStyle
	markdownCodeInline       SimpleANSIStyle
	markdownBoldInline       SimpleANSIStyle
	markdownLinkInline       SimpleANSIStyle
	markdownEmInline         SimpleANSIStyle
	markdownCodeGutterInline SimpleANSIStyle
	markdownQuoteInline      SimpleANSIStyle
	markdownCodeGutterOnce   sync.Once
	markdownCodeGutterText   string
)

func cachedCodeGutter() string {
	markdownCodeGutterOnce.Do(func() {
		markdownCodeGutterText = markdownCodeGutterStyle.Render("  │ ")
	})
	return markdownCodeGutterText
}

// proseWidth caps prose measure so long model output stays readable on wide
// terminals. Fenced code deliberately keeps the full available width because
// its alignment carries meaning.
func proseWidth(width int) int {
	if width > tuistyle.MeasureProse {
		return tuistyle.MeasureProse
	}
	return width
}

func markdownHeadingStyleForLevel(level int) lipgloss.Style {
	switch {
	case level <= 1:
		return markdownH1Style
	case level == 2:
		return markdownH2Style
	default:
		return markdownH3Style
	}
}

type SimpleANSIStyle struct {
	once     sync.Once
	prefix   string
	suffix   string
	fallback bool
}

func (s *SimpleANSIStyle) WriteTo(out *strings.Builder, style lipgloss.Style, text string) {
	s.once.Do(func() {
		const marker = "__proton_style_probe__"
		rendered := style.Render(marker)
		index := strings.Index(rendered, marker)
		if index < 0 {
			s.fallback = true
			return
		}
		s.prefix = rendered[:index]
		s.suffix = rendered[index+len(marker):]
	})
	if s.fallback {
		out.WriteString(style.Render(text))
		return
	}
	out.WriteString(s.prefix)
	out.WriteString(text)
	out.WriteString(s.suffix)
}

// renderMarkdownLines provides a deliberately small, terminal-safe Markdown
// renderer for transcript cells. It covers the constructs that make model
// output scannable (headings, lists, quotes, inline code, links, and fences)
// while keeping all untrusted text sanitized before styling.
func RenderMarkdownLines(markdown string, width int) []string {
	if width < 8 {
		width = 8
	}
	markdown = strings.ReplaceAll(markdown, "\r\n", "\n")
	lines := make([]string, 0, strings.Count(markdown, "\n")+1)
	state := MarkdownState{}
	for _, raw := range strings.Split(markdown, "\n") {
		lines = append(lines, RenderMarkdownLine(raw, width, &state)...)
	}
	if state.inFence {
		label := state.fenceLang
		if label == "" {
			label = "code"
		}
		lines = append(lines, markdownCodeGutterStyle.Render("  ╰─ "+label+" (unterminated)"))
	}
	return TrimTrailingBlankLines(lines)
}

type MarkdownState struct {
	inFence        bool
	fenceLang      string
	inBlockComment bool
	inMultilineStr rune
}

// InFence reports whether incremental markdown parsing is inside a fenced code block.
func (s MarkdownState) InFence() bool { return s.inFence }

// FenceLang reports the language of the current fenced code block.
func (s MarkdownState) FenceLang() string { return s.fenceLang }

func RenderMarkdownLine(raw string, width int, state *MarkdownState) []string {
	line := Sanitize(raw)
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
		if state.inFence {
			state.inFence = false
			state.fenceLang = ""
			state.inBlockComment = false
			state.inMultilineStr = 0
			return []string{markdownCodeGutterStyle.Render("  ╰─")}
		}
		state.inFence = true
		fenceLabel := strings.TrimSpace(strings.TrimLeft(trimmed[3:], "`~"))
		state.fenceLang = fenceLabel
		state.inBlockComment = false
		state.inMultilineStr = 0
		label := fenceLabel
		if label == "" {
			label = "code"
		}
		return []string{markdownCodeHeaderStyle.Render("  ╭─ " + label)}
	}
	if state.inFence {
		highlighted := HighlightCodeLine(line, state.fenceLang, state)
		wrapped := WrapLines(highlighted, max(1, width-4))
		out := make([]string, 0, len(wrapped))
		gutter := cachedCodeGutter()
		for _, part := range wrapped {
			out = append(out, gutter+part)
		}
		return out
	}
	if trimmed == "" {
		return []string{""}
	}
	if heading, level, ok := markdownHeading(trimmed); ok {
		return RenderMarkdownWrapped(NormalizeThai(heading), width, markdownHeadingStyleForLevel(level))
	}
	if quote, ok := markdownQuote(trimmed); ok {
		wrapped := WrapLines(NormalizeThai(quote), max(1, proseWidth(width)-4))
		out := make([]string, 0, len(wrapped))
		var b strings.Builder
		for _, part := range wrapped {
			b.Reset()
			b.Grow(len(part) + 16)
			markdownQuoteInline.WriteTo(&b, markdownQuoteStyle, "  │ "+part)
			out = append(out, b.String())
		}
		return out
	}
	if marker, item, ok := markdownListItem(trimmed); ok {
		itemWidth := max(1, proseWidth(width)-Width(marker)-2)
		wrapped := wrapStyledMarkdown(NormalizeThai(item), itemWidth, tuistyle.BodyStyle)
		out := make([]string, 0, len(wrapped))
		for index, part := range wrapped {
			prefix := "  "
			displayMarker := marker
			switch marker {
			case "-", "*", "+":
				displayMarker = "•"
			}
			if index == 0 {
				prefix = markdownBulletStyle.Render(displayMarker) + " "
			}
			out = append(out, prefix+part)
		}
		return out
	}
	return RenderMarkdownBodyWrapped(NormalizeThai(line), width)
}

func RenderMarkdownBodyWrapped(text string, width int) []string {
	return wrapStyledMarkdown(NormalizeThai(text), proseWidth(width), tuistyle.BodyStyle)
}

func RenderMarkdownWrapped(text string, width int, style lipgloss.Style) []string {
	return wrapStyledMarkdown(NormalizeThai(text), proseWidth(width), style)
}

func markdownHeading(line string) (string, int, bool) {
	count := 0
	for count < len(line) && line[count] == '#' {
		count++
	}
	if count == 0 || count > 6 || count >= len(line) || line[count] != ' ' {
		return "", 0, false
	}
	return strings.TrimSpace(line[count:]), count, true
}

func markdownQuote(line string) (string, bool) {
	if !strings.HasPrefix(line, ">") {
		return "", false
	}
	return strings.TrimSpace(strings.TrimPrefix(line, ">")), true
}

func markdownListItem(line string) (marker, item string, ok bool) {
	if len(line) >= 2 && (line[0] == '-' || line[0] == '*' || line[0] == '+') && unicode.IsSpace(rune(line[1])) {
		return string(line[0]), strings.TrimSpace(line[2:]), true
	}
	for index := 0; index < len(line); index++ {
		if line[index] < '0' || line[index] > '9' {
			break
		}
		if index+1 < len(line) && line[index+1] == '.' && index+2 < len(line) && unicode.IsSpace(rune(line[index+2])) {
			return line[:index+2], strings.TrimSpace(line[index+2:]), true
		}
	}
	return "", "", false
}

type inlineSpanKind uint8

const (
	spanPlain inlineSpanKind = iota
	spanCode
	spanBold
	spanItalic
	spanLink
)

type inlineSpan struct {
	kind inlineSpanKind
	text string
}

func parseInlineSpans(text string) []inlineSpan {
	var spans []inlineSpan
	noBacktick := false
	noDoubleStar := false
	noSingleStar := false
	noLinkClose := false
	nextCloseBracket := -1
	for index := 0; index < len(text); {
		plainStart := index
		for index < len(text) && text[index] != '`' && text[index] != '*' && text[index] != '[' {
			index++
		}
		if index > plainStart {
			spans = append(spans, inlineSpan{kind: spanPlain, text: text[plainStart:index]})
			if index == len(text) {
				break
			}
		}

		switch {
		case text[index] == '`':
			if !noBacktick {
				if end := strings.IndexByte(text[index+1:], '`'); end >= 0 {
					end += index + 1
					spans = append(spans, inlineSpan{kind: spanCode, text: text[index+1 : end]})
					index = end + 1
					continue
				}
				noBacktick = true
			}
		case strings.HasPrefix(text[index:], "**"):
			if !noDoubleStar {
				if end := strings.Index(text[index+2:], "**"); end >= 0 {
					end += index + 2
					spans = append(spans, inlineSpan{kind: spanBold, text: text[index+2 : end]})
					index = end + 2
					continue
				}
				noDoubleStar = true
			}
		case text[index] == '*':
			if !noSingleStar {
				end, missingClose := emphasisEndStatus(text, index)
				if end > index+1 {
					spans = append(spans, inlineSpan{kind: spanItalic, text: text[index+1 : end]})
					index = end + 1
					continue
				}
				if missingClose {
					noSingleStar = true
				}
			}
		case text[index] == '[':
			if !noLinkClose {
				// Cache the next ']' position so repeated '[' before a distant
				// ']' without '(' stay linear instead of rescanning every time.
				if nextCloseBracket <= index {
					if rel := strings.IndexByte(text[index+1:], ']'); rel >= 0 {
						nextCloseBracket = index + 1 + rel
					} else {
						noLinkClose = true
					}
				}
				if !noLinkClose && nextCloseBracket > index {
					close := nextCloseBracket
					if close+1 < len(text) && text[close+1] == '(' {
						if end := strings.IndexByte(text[close+2:], ')'); end >= 0 {
							spans = append(spans, inlineSpan{kind: spanLink, text: text[index+1 : close]})
							index = close + 2 + end + 1
							continue
						}
						noLinkClose = true
					}
				}
			}
		}

		spans = append(spans, inlineSpan{kind: spanPlain, text: text[index : index+1]})
		index++
	}
	return spans
}

func writeInlineSpan(out *strings.Builder, span inlineSpan) {
	switch span.kind {
	case spanCode:
		markdownCodeInline.WriteTo(out, markdownCodeStyle, span.text)
	case spanBold:
		markdownBoldInline.WriteTo(out, markdownBoldStyle, span.text)
	case spanItalic:
		markdownEmInline.WriteTo(out, markdownItalicStyle, span.text)
	case spanLink:
		markdownLinkInline.WriteTo(out, tuistyle.CommandStyle, span.text)
	default:
		out.WriteString(span.text)
	}
}

func styleInlineMarkdown(text string) string {
	spans := parseInlineSpans(text)
	var out strings.Builder
	out.Grow(len(text))
	for _, span := range spans {
		writeInlineSpan(&out, span)
	}
	return out.String()
}

// wrapStyledMarkdown parses inline spans first, wraps the visible plain text
// (so Thai break rules run without ANSI bytes and markdown delimiters do not
// inflate line width), and reapplies span styling across wrapped lines.
func wrapStyledMarkdown(text string, width int, baseStyle lipgloss.Style) []string {
	spans := parseInlineSpans(text)
	if len(spans) == 0 {
		return []string{baseStyle.Render("")}
	}
	type spanRange struct {
		start int
		end   int
		kind  inlineSpanKind
	}
	var plainBuilder strings.Builder
	ranges := make([]spanRange, 0, len(spans))
	for _, sp := range spans {
		start := plainBuilder.Len()
		plainBuilder.WriteString(sp.text)
		end := plainBuilder.Len()
		if end > start {
			ranges = append(ranges, spanRange{start: start, end: end, kind: sp.kind})
		}
	}
	plain := plainBuilder.String()
	wrapped := WrapLines(plain, width)
	out := make([]string, 0, len(wrapped))
	cursor := 0
	rangeIdx := 0
	for _, line := range wrapped {
		lineStart := cursor
		if line != "" {
			// Skip whitespace/ZWSP dropped by wrapping before checking a
			// prefix match, keeping normal lines O(len(line)) and avoiding an
			// unbounded scan across the remainder of plain on misses.
			for lineStart < len(plain) && isWrapSkippedPrefix(plain, lineStart) {
				if strings.HasPrefix(plain[lineStart:], "\u200b") {
					lineStart += len("\u200b")
				} else {
					lineStart++
				}
			}
			if !strings.HasPrefix(plain[lineStart:], line) {
				searchEnd := min(len(plain), lineStart+len(line)+64)
				if idx := strings.Index(plain[lineStart:searchEnd], line); idx >= 0 {
					lineStart += idx
				} else {
					lineStart = cursor
				}
			}
		}
		lineEnd := lineStart + len(line)
		cursor = lineEnd

		for rangeIdx < len(ranges) && ranges[rangeIdx].end <= lineStart {
			rangeIdx++
		}
		var styled strings.Builder
		styled.Grow(len(line))
		for i := rangeIdx; i < len(ranges); i++ {
			r := ranges[i]
			if r.start >= lineEnd {
				break
			}
			s := max(lineStart, r.start)
			e := min(lineEnd, r.end)
			if e > s {
				writeInlineSpan(&styled, inlineSpan{kind: r.kind, text: plain[s:e]})
			}
		}
		out = append(out, baseStyle.Render(styled.String()))
	}
	return out
}

// emphasisEnd returns the closing delimiter index for a single-asterisk
// emphasis span, or -1 when the asterisk is not a valid opener. Code spans win
// over emphasis, and space-padded asterisks stay literal.
func emphasisEnd(text string, open int) int {
	end, _ := emphasisEndStatus(text, open)
	return end
}

func emphasisEndStatus(text string, open int) (int, bool) {
	if open+1 >= len(text) || text[open+1] == ' ' || text[open+1] == '*' {
		return -1, false
	}
	for index := open + 1; index < len(text); index++ {
		switch text[index] {
		case '`':
			return -1, false
		case '*':
			if text[index-1] == ' ' {
				return -1, false
			}
			return index, false
		}
	}
	return -1, true
}

func isWrapSkippedPrefix(s string, i int) bool {
	switch s[i] {
	case ' ', '\t', '\r', '\n':
		return true
	case 0xe2:
		return strings.HasPrefix(s[i:], "\u200b")
	default:
		return false
	}
}

func TrimTrailingBlankLines(lines []string) []string {
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
