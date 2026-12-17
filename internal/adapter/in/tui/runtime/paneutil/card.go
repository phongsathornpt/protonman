package paneutil

import (
	"image/color"
	"strings"

	"github.com/charmbracelet/x/ansi"
	panecommon "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/pane/common"
	tuistyle "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/textview"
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
		if ansi.StringWidth(left) > width {
			return ansi.Truncate(left, width, "")
		}
		return left
	}
	rw := ansi.StringWidth(right)
	if rw >= width {
		return ansi.Truncate(right, width, "")
	}
	lw := ansi.StringWidth(left)
	if lw+rw+1 > width {
		limit := max(0, width-rw-1)
		if limit == 0 {
			return strings.Repeat(" ", max(0, width-rw)) + right
		}
		left = ansi.Truncate(left, limit, "")
		lw = ansi.StringWidth(left)
	}
	gap := max(1, width-lw-rw)
	return left + strings.Repeat(" ", gap) + right
}

// RenderSettingsCard draws provider/model settings inside a centered rounded
// card matching the question card and desktop settings surface. Tiny
// terminals keep a borderless compact fallback so content stays usable.
func RenderSettingsCard(width, height int, border color.Color, rows []string) string {
	if panecommon.ModeForSize(width, height) == panecommon.LayoutTiny {
		wrapped := wrapSettingsRows(rows, SettingsCardInnerWidth(width, height))
		return panecommon.RenderModal(width, height, border, wrapped)
	}
	innerRowWidth := max(1, width-6)
	cardWidth := min(innerRowWidth, SettingsCardMaxWidth)
	innerWidth := max(1, cardWidth-4)
	wrapped := wrapSettingsRows(rows, innerWidth)
	borderStyle := tuistyle.SettingsBorderStyle
	card := make([]string, 0, len(wrapped)+2)
	card = append(card, borderStyle.Render("╭"+strings.Repeat("─", max(0, cardWidth-2))+"╮"))
	for _, row := range wrapped {
		if ansi.StringWidth(row) > innerWidth {
			row = ansi.Truncate(row, innerWidth, "")
		}
		if pad := innerWidth - ansi.StringWidth(row); pad > 0 {
			row += strings.Repeat(" ", pad)
		}
		card = append(card, borderStyle.Render("│")+" "+row+" "+borderStyle.Render("│"))
	}
	card = append(card, borderStyle.Render("╰"+strings.Repeat("─", max(0, cardWidth-2))+"╯"))
	if leftPad := max(0, (innerRowWidth-cardWidth)/2); leftPad > 0 {
		pad := strings.Repeat(" ", leftPad)
		for i := range card {
			card[i] = pad + card[i]
		}
	}
	return panecommon.RenderModal(width, height, border, card)
}

// RenderWideSettingsCard renders a below-composer settings card spanning the
// same width as the composer card above it.
func RenderWideSettingsCard(width, height int, border color.Color, rows []string) string {
	if panecommon.ModeForSize(width, height) == panecommon.LayoutTiny {
		wrapped := wrapSettingsRows(rows, WideSettingsCardInnerWidth(width, height))
		return panecommon.RenderModal(width, height, border, wrapped)
	}
	// The below-composer card mirrors the composer's full row width. Build it
	// directly instead of through RenderModal, whose max-width inset would
	// shave columns from the right border.
	cardWidth := max(1, width-2)
	innerWidth := max(1, cardWidth-4)
	wrapped := wrapSettingsRows(rows, innerWidth)
	borderStyle := tuistyle.SettingsBorderStyle
	out := make([]string, 0, len(wrapped)+2)
	paintLine := func(line string) {
		out = append(out, " "+line+" ")
	}
	paintLine(borderStyle.Render("╭" + strings.Repeat("─", max(0, cardWidth-2)) + "╮"))
	for _, row := range wrapped {
		if ansi.StringWidth(row) > innerWidth {
			row = ansi.Truncate(row, innerWidth, "")
		}
		if pad := innerWidth - ansi.StringWidth(row); pad > 0 {
			row += strings.Repeat(" ", pad)
		}
		paintLine(borderStyle.Render("│") + " " + row + " " + borderStyle.Render("│"))
	}
	paintLine(borderStyle.Render("╰" + strings.Repeat("─", max(0, cardWidth-2)) + "╯"))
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
