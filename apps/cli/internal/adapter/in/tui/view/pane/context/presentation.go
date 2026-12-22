package contextpane

import (
	"fmt"
	"math"
	"strings"

	"charm.land/lipgloss/v2"
	panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
)

const (
	GridCols   = 24
	GridRows   = 8
	GridCells  = GridCols * GridRows
	CompactPct = 90
)

type Snapshot struct {
	ModelLabel       string
	ReasoningLabel   string
	WindowTokens     int
	CompactThreshold int
	UserTokens       int
	AssistantTokens  int
	ToolTokens       int
	UsedTokens       int
	FreeTokens       int
	SystemItems      []string
}

func EstimateTokens(text string) int {
	n := len(strings.TrimSpace(text))
	if n == 0 {
		return 0
	}
	return (n + 3) / 4
}

func GridAllocations(snap Snapshot) (userCells, assistantCells, toolCells int) {
	total := snap.WindowTokens
	if total <= 0 {
		return 0, 0, 0
	}
	alloc := func(tokens int) int {
		if tokens <= 0 {
			return 0
		}
		cells := int(math.Round(float64(tokens) * float64(GridCells) / float64(total)))
		if cells == 0 {
			return 1
		}
		return cells
	}
	userCells = alloc(snap.UserTokens)
	assistantCells = alloc(snap.AssistantTokens)
	toolCells = alloc(snap.ToolTokens)
	if sum := userCells + assistantCells + toolCells; sum > GridCells {
		scale := float64(GridCells) / float64(sum)
		userCells = int(math.Floor(float64(userCells) * scale))
		assistantCells = int(math.Floor(float64(assistantCells) * scale))
		toolCells = GridCells - userCells - assistantCells
	}
	return userCells, assistantCells, toolCells
}

func FormatPct(tokens, window int) string {
	if window <= 0 {
		return "—"
	}
	pct := float64(tokens) * 100 / float64(window)
	if pct > 999.9 {
		pct = 999.9
	}
	return fmt.Sprintf("%.1f%%", pct)
}

func FormatTokenCount(tokens int) string {
	if tokens >= 1000 {
		if tokens%1000 == 0 {
			return fmt.Sprintf("%dk", tokens/1000)
		}
		return fmt.Sprintf("%.1fk", float64(tokens)/1000)
	}
	return fmt.Sprintf("%d", tokens)
}

func RenderRows(snap Snapshot, width, height, scrollOffset int) []string {
	contentWidth := panecommon.WideContentWidth(width)
	allLines := contentLines(snap, contentWidth)
	maxBodyRows := max(4, height-12)
	maxOffset := max(0, len(allLines)-maxBodyRows)
	offset := min(max(0, scrollOffset), maxOffset)
	visible := allLines
	if len(allLines) > maxBodyRows {
		end := min(len(allLines), offset+maxBodyRows)
		visible = allLines[offset:end]
	}

	help := tuistyle.FocusStyle.Render("↑/↓") + tuistyle.MutedStyle.Render(" scroll   ") +
		tuistyle.FocusStyle.Render("pgup/pgdn") + tuistyle.MutedStyle.Render(" page   ") +
		tuistyle.FocusStyle.Render("esc") + tuistyle.MutedStyle.Render(" close")
	if width < 48 {
		help = tuistyle.FocusStyle.Render("esc") + tuistyle.MutedStyle.Render(" close")
	}

	title := tuistyle.MutedStyle.Render("└ ") + tuistyle.PaneTitleStyle.Render("Context Usage")
	rows := make([]string, 0, len(visible)+3)
	rows = append(rows, title)
	rows = append(rows, visible...)
	rows = append(rows, "", help)
	return strings.Split(textview.FitLines(strings.Join(rows, "\n"), contentWidth), "\n")
}

func renderGridRows(snap Snapshot) []string {
	userCells, assistantCells, toolCells := GridAllocations(snap)
	userStyle := lipgloss.NewStyle().Foreground(tuistyle.ColorInfo)
	asstStyle := lipgloss.NewStyle().Foreground(tuistyle.ColorSuccess)
	toolStyle := lipgloss.NewStyle().Foreground(tuistyle.ColorWarning)
	freeStyle := lipgloss.NewStyle().Foreground(tuistyle.ColorBorder)

	rows := make([]string, GridRows)
	idx := 0
	for r := 0; r < GridRows; r++ {
		var b strings.Builder
		for c := 0; c < GridCols; c++ {
			if c > 0 {
				b.WriteByte(' ')
			}
			switch {
			case idx < userCells:
				b.WriteString(userStyle.Render("■"))
			case idx < userCells+assistantCells:
				b.WriteString(asstStyle.Render("■"))
			case idx < userCells+assistantCells+toolCells:
				b.WriteString(toolStyle.Render("■"))
			default:
				b.WriteString(freeStyle.Render("□"))
			}
			idx++
		}
		rows[r] = b.String()
	}
	return rows
}

func summaryRows(s Snapshot) []string {
	userDot := lipgloss.NewStyle().Foreground(tuistyle.ColorInfo).Render("◉")
	asstDot := lipgloss.NewStyle().Foreground(tuistyle.ColorSuccess).Render("◉")
	toolDot := lipgloss.NewStyle().Foreground(tuistyle.ColorWarning).Render("◉")
	freeDot := lipgloss.NewStyle().Foreground(tuistyle.ColorBorder).Render("□")

	header := s.ModelLabel
	if s.ReasoningLabel != "" {
		header += " (" + s.ReasoningLabel + ")"
	}
	if s.WindowTokens > 0 {
		header += fmt.Sprintf(" · %s/%s tokens (%s)",
			FormatTokenCount(s.UsedTokens),
			FormatTokenCount(s.WindowTokens),
			FormatPct(s.UsedTokens, s.WindowTokens),
		)
	} else {
		header += fmt.Sprintf(" · %s estimated tokens", FormatTokenCount(s.UsedTokens))
	}

	compactLine := "Context window unknown for active model"
	if s.WindowTokens > 0 {
		compactLine = fmt.Sprintf("Auto-compact at %s tokens (%d%% of context window)",
			FormatTokenCount(s.CompactThreshold), CompactPct)
	}

	freeLine := freeDot + " " + tuistyle.MutedStyle.Render("Free space: unknown")
	if s.WindowTokens > 0 {
		freeLine = freeDot + " " + tuistyle.MutedStyle.Render(fmt.Sprintf("Free space: %s tokens (%s)",
			FormatTokenCount(s.FreeTokens), FormatPct(s.FreeTokens, s.WindowTokens)))
	}

	return []string{
		tuistyle.BodyStyle.Render(header),
		tuistyle.BodyStyle.Render(compactLine),
		tuistyle.MutedStyle.Render("Override: configure the model context window in provider settings"),
		tuistyle.BodyStyle.Bold(true).Render("Estimated usage") + tuistyle.MutedStyle.Render(" · current session"),
		userDot + " " + tuistyle.BodyStyle.Render(fmt.Sprintf("User messages: %s tokens (%s)", FormatTokenCount(s.UserTokens), FormatPct(s.UserTokens, s.WindowTokens))),
		asstDot + " " + tuistyle.BodyStyle.Render(fmt.Sprintf("Agent responses: %s tokens (%s)", FormatTokenCount(s.AssistantTokens), FormatPct(s.AssistantTokens, s.WindowTokens))),
		toolDot + " " + tuistyle.BodyStyle.Render(fmt.Sprintf("Tool calls: %s tokens (%s)", FormatTokenCount(s.ToolTokens), FormatPct(s.ToolTokens, s.WindowTokens))),
		freeLine,
	}
}

func contentLines(snap Snapshot, width int) []string {
	grid := renderGridRows(snap)
	summary := summaryRows(snap)
	lines := make([]string, 0, 18+len(snap.SystemItems))
	if width >= 96 {
		for i := 0; i < GridRows; i++ {
			lines = append(lines, textview.TruncateEllipsis(grid[i]+"   "+summary[i], width))
		}
	} else {
		for _, g := range grid {
			lines = append(lines, textview.TruncateEllipsis(g, width))
		}
		lines = append(lines, "")
		for _, s := range summary {
			lines = append(lines, textview.TruncateEllipsis(s, width))
		}
	}

	lines = append(lines, "", tuistyle.PaneTitleStyle.Render("System context · auto-loaded"))
	for _, item := range snap.SystemItems {
		lines = append(lines, textview.TruncateEllipsis(" "+tuistyle.MutedStyle.Render("└ "+item), width))
	}
	lines = append(lines, "", tuistyle.MutedStyle.Render("Related: /model · /skills · /todo · /clear"))
	return lines
}
