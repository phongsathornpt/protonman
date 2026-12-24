package common

import (
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
)

// PaneContentWidth returns the interior content width for a pane whose outer
// width is width: max(1, width-8). The 8-cell inset source is the pane border
// plus horizontal padding, so this is the truncation/set width for content
// rows, list items, and pickers drawn inside the pane.
func PaneContentWidth(width int) int {
	return max(1, width-8)
}

// WideContentWidth returns the interior content width for wide card panes
// whose outer width is width: max(1, width-4).
func WideContentWidth(width int) int {
	return max(1, width-4)
}

// PaneHelpWidth returns the row width for the trailing help/status row of a
// pane whose outer width is width: max(1, width-6). The 6-cell inset source is
// the border-and-padding budget reserved for help and status rows inside a pane.
func PaneHelpWidth(width int) int {
	return max(1, width-6)
}

// JoinLeftRight aligns left and right strings across width with at least two
// spaces between them; when right is empty or does not fit, left is truncated.
func JoinLeftRight(left, right string, width int) string {
	if right == "" {
		return textview.TruncateEllipsis(left, width)
	}
	gap := width - textview.Width(left) - textview.Width(right)
	if gap < 2 {
		return textview.TruncateEllipsis(left, width)
	}
	return left + strings.Repeat(" ", gap) + right
}
