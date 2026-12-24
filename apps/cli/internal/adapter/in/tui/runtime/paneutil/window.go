package paneutil

import panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"

// Window computes the visible start and end slice indices for a paginated list.
func Window(count, selected, maximum int, mode panecommon.LayoutMode) (int, int) {
	visible := maximum
	switch mode {
	case panecommon.LayoutTiny:
		visible = min(2, maximum)
	case panecommon.LayoutCompact:
		visible = min(4, maximum)
	}
	if visible < 1 {
		visible = 1
	}
	if count <= visible {
		return 0, count
	}
	start := selected - visible + 1
	if start < 0 {
		start = 0
	}
	if start+visible > count {
		start = count - visible
	}
	return start, start + visible
}
