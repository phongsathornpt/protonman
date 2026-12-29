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

// WindowIndex maps a 1-based digit shortcut ('1'..'9') onto the absolute index
// rendered in that visual slot of Window(...).
func WindowIndex(count, selected, maximum int, mode panecommon.LayoutMode, digit string) (int, bool) {
	if len(digit) != 1 || digit[0] < '1' || digit[0] > '9' || count <= 0 {
		return 0, false
	}
	start, end := Window(count, selected, maximum, mode)
	target := start + int(digit[0]-'1')
	if target < start || target >= end || target >= count {
		return 0, false
	}
	return target, true
}
