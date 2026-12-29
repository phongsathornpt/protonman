package paneutil

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
)

// SyncCompletionPicker initializes or updates a completion dropdown list model.
func SyncCompletionPicker(picker *list.Model, ready *bool, items []list.Item, width, maxRows int) {
	if !*ready {
		*picker = NewMinimalList(items, NoopDelegate{}, width, maxRows)
		picker.SetFilteringEnabled(false)
		picker.InfiniteScrolling = true
		*ready = true
	} else {
		_ = picker.SetItems(items)
	}
	visibleRows := min(maxRows, len(items))
	picker.SetSize(width, max(1, visibleRows))
	if len(items) == 0 {
		return
	}
	picker.Select(max(0, min(picker.Index(), len(items)-1)))
}

// RenderDropdownRows renders windowed name/description rows for inline completion pickers.
func RenderDropdownRows(
	picker list.Model,
	maxRows, available, height int,
	extract func(list.Item) (title, desc string, ok bool),
) []string {
	items := picker.VisibleItems()
	if len(items) == 0 {
		return nil
	}
	start, end := Window(len(items), picker.Index(), maxRows, panecommon.ModeForHeight(height))
	rows := make([]string, 0, end-start)
	nameColumnWidth := 0
	for i := start; i < end; i++ {
		if title, _, ok := extract(items[i]); ok {
			nameColumnWidth = max(nameColumnWidth, textview.Width(title))
		}
	}
	for i := start; i < end; i++ {
		name, desc, ok := extract(items[i])
		if !ok {
			continue
		}
		prefix := "  "
		nameStyle := tuistyle.BodyStyle
		descStyle := tuistyle.MutedStyle
		if i == picker.Index() {
			prefix = tuistyle.SelectionStyle.Render(tuistyle.GlyphPrompt)
			nameStyle = tuistyle.SelectionStyle
			descStyle = tuistyle.SystemStyle
		}
		nameWidth := textview.Width(name)
		if desc == "" || available-nameColumnWidth < 8 {
			rows = append(rows, prefix+nameStyle.Render(textview.TruncateEllipsis(name, available)))
			continue
		}
		desc = textview.TruncateEllipsis(desc, max(1, available-nameColumnWidth-2))
		gap := strings.Repeat(" ", max(2, nameColumnWidth-nameWidth+2))
		rows = append(rows, prefix+nameStyle.Render(name)+gap+descStyle.Render(desc))
	}
	return rows
}

// DropdownStatusText formats the "i/N [↑|↓|↕]" status indicator for inline completion pickers.
func DropdownStatusText(picker list.Model, total, maxRows int) string {
	if total <= 0 {
		return ""
	}
	index := max(0, min(picker.GlobalIndex(), total-1))
	indicator := ""
	if total > maxRows {
		items := picker.VisibleItems()
		start, end := Window(len(items), picker.Index(), maxRows, panecommon.LayoutNormal)
		switch {
		case start > 0 && end < total:
			indicator = " ↕"
		case start > 0:
			indicator = " ↑"
		case end < total:
			indicator = " ↓"
		}
	}
	return fmt.Sprintf("%d/%d%s", index+1, total, indicator)
}

// ApplyStepScrollKey handles pgup/pgdown, up/k, down/j, and home scroll keys.
func ApplyStepScrollKey(offset, height int, msg tea.KeyPressMsg) (int, bool) {
	if next, ok := ApplyScrollKey(offset, height, msg); ok {
		return next, true
	}
	switch msg.String() {
	case "up", "k":
		return max(0, offset-1), true
	case "down", "j":
		return offset + 1, true
	case "home":
		return 0, true
	default:
		return offset, false
	}
}
