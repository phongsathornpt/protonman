package toolview

import (
	"strings"

	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/base/diffutil"
)

// StyleDiffLine checks if a line looks like a diff line and applies syntax coloring.
func StyleDiffLine(line string) (string, bool) {
	if line == "" {
		return line, false
	}
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "\\ ") || trimmed == "\\ No newline at end of file" {
		return tuistyle.MutedStyle.Render(line), true
	}
	switch diffutil.ClassifyLine(line) {
	case diffutil.LineMeta:
		return tuistyle.MutedStyle.Bold(true).Render(line), true
	case diffutil.LineAdd:
		return tuistyle.DiffAddStyle.Render(line), true
	case diffutil.LineDelete:
		return tuistyle.DiffDeleteStyle.Render(line), true
	case diffutil.LineHunk:
		return tuistyle.DiffHunkStyle.Render(line), true
	}
	switch diffutil.ClassifyLine(trimmed) {
	case diffutil.LineHunk:
		return tuistyle.DiffHunkStyle.Render(line), true
	case diffutil.LineMeta:
		if !strings.HasPrefix(trimmed, "+++") && !strings.HasPrefix(trimmed, "---") {
			return tuistyle.MutedStyle.Bold(true).Render(line), true
		}
	}
	return line, false
}

// ExtractDiffPreview extracts up to maxLines from a unified diff text starting at the first hunk header,
// returning the preview lines and the count of omitted diff lines.
func ExtractDiffPreview(diffText string, maxLines int) ([]string, int) {
	return diffutil.ExtractPreview(diffText, maxLines)
}
