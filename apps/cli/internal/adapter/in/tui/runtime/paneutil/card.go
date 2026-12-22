package paneutil

import (
	"image/color"
	"strings"

	panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
)

const SettingsCardMaxWidth = 84

// blockingCardChromeReserve leaves enough room for the session header and at
// least one transcript row when vertically centering a blocking card.
const blockingCardChromeReserve = 6

// SettingsCardInnerWidth returns the content width inside the centered settings
// card so callers align rows, help text, and status without guessing padding.
func SettingsCardInnerWidth(width, height int) int {
	if panecommon.ModeForSize(width, height) == panecommon.LayoutTiny {
		return max(1, width-4)
	}
	innerRowWidth := max(1, width-6)
	return max(1, min(innerRowWidth, SettingsCardMaxWidth)-4)
}

// WideSettingsCardInnerWidth returns the content width for below-composer
// panes. These cards mirror the composer width so the conversation surface
// reads as one aligned stack instead of a narrow floating box.
func WideSettingsCardInnerWidth(width, height int) int {
	if panecommon.ModeForSize(width, height) == panecommon.LayoutTiny {
		return max(1, width-4)
	}
	return max(1, max(1, width-2)-4)
}

func AlignSettingsLine(left, right string, width int) string {
	if width < 1 {
		return ""
	}
	if right == "" {
		if textview.Width(left) > width {
			return textview.Truncate(left, width)
		}
		return left
	}
	rw := textview.Width(right)
	if rw >= width {
		return textview.Truncate(right, width)
	}
	lw := textview.Width(left)
	if lw+rw+1 > width {
		limit := max(0, width-rw-1)
		if limit == 0 {
			return strings.Repeat(" ", max(0, width-rw)) + right
		}
		left = textview.Truncate(left, limit)
		lw = textview.Width(left)
	}
	gap := max(1, width-lw-rw)
	return left + strings.Repeat(" ", gap) + right
}

// RenderSettingsCard draws provider/model settings as a clean borderless panel
// aligned with the reference layout. Tiny terminals keep compact clamping.
func RenderSettingsCard(width, height int, border color.Color, rows []string) string {
	if panecommon.ModeForSize(width, height) == panecommon.LayoutTiny {
		wrapped := wrapSettingsRows(rows, SettingsCardInnerWidth(width, height))
		return panecommon.RenderModal(width, height, border, wrapped)
	}
	innerRowWidth := max(1, width-6)
	cardWidth := min(innerRowWidth, SettingsCardMaxWidth)
	innerWidth := max(1, cardWidth-2)
	wrapped := wrapSettingsRows(rows, innerWidth)
	out := make([]string, 0, len(wrapped))
	leftPad := ""
	if pad := max(0, (innerRowWidth-cardWidth)/2); pad > 0 {
		leftPad = strings.Repeat(" ", pad)
	}
	for _, row := range wrapped {
		if textview.Width(row) > innerWidth {
			row = textview.Truncate(row, innerWidth)
		}
		out = append(out, leftPad+row)
	}
	return panecommon.RenderModal(width, height, border, out)
}

// RenderWideSettingsCard renders a below-composer settings panel as borderless
// rows aligned cleanly across the terminal width.
func RenderWideSettingsCard(width, height int, border color.Color, rows []string) string {
	if panecommon.ModeForSize(width, height) == panecommon.LayoutTiny {
		wrapped := wrapSettingsRows(rows, WideSettingsCardInnerWidth(width, height))
		return panecommon.RenderModal(width, height, border, wrapped)
	}
	innerWidth := max(1, width-4)
	wrapped := wrapSettingsRows(rows, innerWidth)
	out := make([]string, 0, len(wrapped))
	for _, row := range wrapped {
		if textview.Width(row) > innerWidth {
			row = textview.Truncate(row, innerWidth)
		}
		if pad := innerWidth - textview.Width(row); pad > 0 {
			row += strings.Repeat(" ", pad)
		}
		out = append(out, "  "+row+"  ")
	}
	return strings.Join(out, "\n")
}

// RenderBlockingSettingsCard centers a blocking settings card vertically in
// normal terminals. Previously blocking cards sat flush against the bottom of
// the screen with the remaining space stranded above them.
func RenderBlockingSettingsCard(width, height int, border color.Color, rows []string) string {
	rendered := RenderSettingsCard(width, height, border, rows)
	if panecommon.ModeForSize(width, height) != panecommon.LayoutNormal {
		return rendered
	}
	return CenterBlockingCard(rendered, height)
}

// CenterBlockingCard adds bottom padding so the card sits near the vertical
// center of the terminal while keeping header/transcript rows available above.
func CenterBlockingCard(rendered string, height int) string {
	if rendered == "" || height <= 0 {
		return rendered
	}
	cardHeight := strings.Count(rendered, "\n") + 1
	if cardHeight >= height {
		return rendered
	}
	pad := (height - cardHeight) / 2
	if maxPad := height - cardHeight - blockingCardChromeReserve; pad > maxPad {
		pad = maxPad
	}
	if pad <= 0 {
		return rendered
	}
	return rendered + strings.Repeat("\n", pad)
}

func wrapSettingsRows(rows []string, width int) []string {
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if strings.TrimSpace(row) == "" {
			out = append(out, "")
			continue
		}
		lines := textview.WrapLines(row, width)
		if len(lines) == 0 {
			lines = []string{""}
		}
		out = append(out, lines...)
	}
	return out
}
