package toolview

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
)

// FormatGrepView formats grep lines with syntax styling, keyword highlighting,
// and horizontal width clamping to prevent wrapping explosion in the viewport.
// It folds to 4 visible lines before truncating, highlighting, or styling.
func FormatGrepView(lines []string, target string, width int) []string {
	if len(lines) == 0 {
		return nil
	}

	nonEmpty := make([]string, 0, len(lines))
	for _, line := range lines {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			nonEmpty = append(nonEmpty, trimmed)
		}
	}
	if len(nonEmpty) == 0 {
		return nil
	}

	terms := extractGrepQueryTerms(target)
	contentWidth := max(1, width-6)
	formatLine := func(trimmed string) string {
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			return tuistyle.ToolFoldStyle.Render(trimmed)
		}
		parts := strings.SplitN(trimmed, ":", 3)
		if len(parts) == 3 {
			file := parts[0]
			lineNum := parts[1]
			cleanContent := strings.TrimSpace(parts[2])
			avail := contentWidth - textview.Width(file) - len(lineNum) - 4
			if avail > 0 && textview.Width(cleanContent) > avail {
				cleanContent = textview.TruncateEllipsis(cleanContent, avail)
			}
			highlightedContent := highlightGrepTerms(cleanContent, terms)
			return tuistyle.ToolTargetStyle.Render(file) + tuistyle.MutedStyle.Render(":"+lineNum+": ") + highlightedContent
		}
		if textview.Width(trimmed) > contentWidth {
			trimmed = textview.TruncateEllipsis(trimmed, contentWidth)
		}
		return tuistyle.BodyStyle.Render(trimmed)
	}

	const maxVisible = 4
	if len(nonEmpty) <= maxVisible {
		formatted := make([]string, len(nonEmpty))
		for i, line := range nonEmpty {
			formatted[i] = formatLine(line)
		}
		return formatted
	}
	headCount := maxVisible - 1
	hidden := len(nonEmpty) - maxVisible
	out := make([]string, 0, maxVisible+1)
	for _, line := range nonEmpty[:headCount] {
		out = append(out, formatLine(line))
	}
	out = append(out, tuistyle.ToolFoldStyle.Render(fmt.Sprintf("… %d more · ctrl+t", hidden)))
	out = append(out, formatLine(nonEmpty[len(nonEmpty)-1]))
	return out
}

func extractGrepQueryTerms(target string) []string {
	clean := strings.TrimSpace(target)
	if strings.Contains(clean, " in ") {
		clean = strings.SplitN(clean, " in ", 2)[0]
	}
	clean = strings.Trim(clean, `"`)
	if clean == "" {
		return nil
	}
	rawTerms := strings.Split(clean, "|")
	terms := make([]string, 0, len(rawTerms))
	for _, t := range rawTerms {
		t = strings.TrimSpace(t)
		if len(t) >= 2 {
			terms = append(terms, t)
		}
	}
	return terms
}

// findFoldedRange locates term in content case-insensitively by rune folding
// while returning exact UTF-8 byte offsets in the original content string.
func findFoldedRange(content, term string) (int, int, bool) {
	needle := []rune(term)
	if len(needle) == 0 {
		return 0, 0, false
	}
	for i := range needle {
		needle[i] = unicode.ToLower(needle[i])
	}
	type runePos struct {
		r     rune
		start int
		end   int
	}
	hay := make([]runePos, 0, utf8.RuneCountInString(content))
	for i, r := range content {
		hay = append(hay, runePos{r: unicode.ToLower(r), start: i, end: i + utf8.RuneLen(r)})
	}
	limit := len(hay) - len(needle)
	for i := 0; i <= limit; i++ {
		matched := true
		for j := range needle {
			if hay[i+j].r != needle[j] {
				matched = false
				break
			}
		}
		if matched {
			return hay[i].start, hay[i+len(needle)-1].end, true
		}
	}
	return 0, 0, false
}

func highlightGrepTerms(content string, terms []string) string {
	if len(terms) == 0 || content == "" {
		return tuistyle.BodyStyle.Render(content)
	}
	for _, term := range terms {
		if start, end, ok := findFoldedRange(content, term); ok {
			return tuistyle.BodyStyle.Render(content[:start]) + tuistyle.FocusStyle.Render(content[start:end]) + tuistyle.BodyStyle.Render(content[end:])
		}
	}
	return tuistyle.BodyStyle.Render(content)
}
