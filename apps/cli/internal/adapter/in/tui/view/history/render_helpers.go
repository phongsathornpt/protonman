package history

import (
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
	"github.com/phongsathornpt/protonman/packages/shared/strutil"
)

func formatDuration(d time.Duration) string {
	return strutil.FormatDurationCompact(d)
}

func rawTextLines(text string) []string {
	if strings.IndexByte(text, '\n') < 0 {
		if text == "" {
			return nil
		}
		return []string{sanitizeBubbleText(text)}
	}
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = sanitizeBubbleText(lines[i])
	}
	return lines
}

func safeWrappedLines(text string, width int) []string {
	if strings.IndexByte(text, '\n') < 0 && strings.IndexByte(text, '\r') < 0 {
		if text == "" {
			return nil
		}
		return wrapLines(sanitizeBubbleText(text), width)
	}
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if text == "" {
		return nil
	}
	lines := make([]string, 0, strings.Count(text, "\n")+1)
	for _, line := range strings.Split(text, "\n") {
		lines = append(lines, wrapLines(sanitizeBubbleText(line), width)...)
	}
	return lines
}

func wrapStyledLines(styledText string, width int) []string {
	if strings.IndexByte(styledText, '\n') < 0 && strings.IndexByte(styledText, '\r') < 0 {
		if styledText == "" {
			return nil
		}
		return wrapLines(styledText, width)
	}
	styledText = strings.TrimRight(strings.ReplaceAll(styledText, "\r\n", "\n"), "\n")
	if styledText == "" {
		return nil
	}
	lines := make([]string, 0, strings.Count(styledText, "\n")+1)
	for _, line := range strings.Split(styledText, "\n") {
		lines = append(lines, wrapLines(line, width)...)
	}
	return lines
}

func styledWrappedLines(text string, width int, style lipgloss.Style) []string {
	lines := safeWrappedLines(text, width)
	for index := range lines {
		lines[index] = style.Render(lines[index])
	}
	return lines
}

func sanitizeBubbleText(text string) string     { return textview.Sanitize(text) }
func wrapLines(text string, width int) []string { return textview.WrapLines(text, width) }
