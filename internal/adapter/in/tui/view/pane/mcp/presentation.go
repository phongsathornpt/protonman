package mcppane

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	tuistyle "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/textview"
)

type ToolEntry struct {
	Name        string
	Description string
	Safety      string
}

type Server struct {
	Name   string
	Status string
	Tools  []ToolEntry
}

type Snapshot struct {
	Servers []Server
	Source  string
}

func TotalTools(s Snapshot) int {
	total := 0
	for _, srv := range s.Servers {
		total += len(srv.Tools)
	}
	return total
}

func formatToolPreview(tools []ToolEntry) string {
	if len(tools) == 0 {
		return "Tools: —"
	}
	const maxShown = 3
	names := make([]string, 0, min(maxShown, len(tools)))
	for i := 0; i < len(tools) && i < maxShown; i++ {
		names = append(names, tools[i].Name)
	}
	out := "Tools: " + strings.Join(names, ", ")
	if extra := len(tools) - maxShown; extra > 0 {
		out += fmt.Sprintf(", +%d more", extra)
	}
	return out
}

func headerLine(left, right string, width int) string {
	if right == "" {
		return textview.TruncateEllipsis(left, width)
	}
	gap := width - ansi.StringWidth(left) - ansi.StringWidth(right)
	if gap < 2 {
		return textview.TruncateEllipsis(left, width)
	}
	return left + strings.Repeat(" ", gap) + right
}

func safetyStyle(label string) lipgloss.Style {
	switch label {
	case "read-only":
		return lipgloss.NewStyle().Foreground(tuistyle.ColorSuccess)
	case "mutating":
		return lipgloss.NewStyle().Foreground(tuistyle.ColorDanger)
	default:
		return lipgloss.NewStyle().Foreground(tuistyle.ColorWarning)
	}
}

func RenderRows(snap Snapshot, width, height, selected, scrollOffset int, expanded string) []string {
	contentWidth := max(1, width-4)
	totalTools := TotalTools(snap)
	statusRight := fmt.Sprintf("%d connected · %d tools", len(snap.Servers), totalTools)
	if len(snap.Servers) == 0 {
		statusRight = "0 connected"
	}
	titleRow := headerLine(tuistyle.PaneTitleStyle.Render("MCP servers"), tuistyle.MutedStyle.Render(statusRight), contentWidth)

	source := strings.TrimSpace(snap.Source)
	if source == "" {
		source = "active session registry"
	}
	body := []string{
		"  " + tuistyle.MutedStyle.Render("Servers · "+source),
	}

	if len(snap.Servers) == 0 {
		body = append(body,
			"",
			"  "+tuistyle.MutedStyle.Render("No MCP servers connected in this session."),
			"  "+tuistyle.MutedStyle.Render("Configure stdio MCP servers via ACP or desktop integrations, then press r to refresh."),
		)
	} else {
		sel := min(max(0, selected), len(snap.Servers)-1)
		nameCol := min(18, max(10, contentWidth/5))
		for i, srv := range snap.Servers {
			isSelected := i == sel
			marker := "  "
			nameStyle := tuistyle.BodyStyle
			if isSelected {
				marker = tuistyle.SelectionStyle.Render("> ")
				nameStyle = tuistyle.SelectionStyle
			}
			glyph := lipgloss.NewStyle().Foreground(tuistyle.ColorSuccess).Render("✓")
			stateText := srv.Status
			if stateText == "" {
				stateText = "enabled"
			}
			stateStyle := lipgloss.NewStyle().Foreground(tuistyle.ColorSuccess)
			nameCell := textview.PadRight(textview.TruncateEllipsis(srv.Name, nameCol-2), nameCol-2)
			left := marker + glyph + " " + nameStyle.Render(nameCell)
			right := stateStyle.Render(stateText)

			if contentWidth >= 68 {
				previewBudget := max(8, contentWidth-ansi.StringWidth(left)-ansi.StringWidth(right)-4)
				preview := textview.TruncateEllipsis(formatToolPreview(srv.Tools), previewBudget)
				leftWithPreview := left + "  " + tuistyle.MutedStyle.Render(preview)
				body = append(body, headerLine(leftWithPreview, right, contentWidth))
			} else {
				body = append(body, headerLine(left, right, contentWidth))
			}

			if expanded != "" && expanded == srv.Name && len(srv.Tools) > 0 {
				for _, t := range srv.Tools {
					safety := t.Safety
					if safety == "" {
						safety = "potentially mutating"
					}
					toolLine := "      " + tuistyle.BodyStyle.Render(t.Name) + "  " + safetyStyle(safety).Render(safety)
					if desc := strings.TrimSpace(t.Description); desc != "" && contentWidth >= 76 {
						rem := contentWidth - ansi.StringWidth(toolLine) - 3
						if rem > 12 {
							toolLine += " · " + tuistyle.MutedStyle.Render(textview.TruncateEllipsis(desc, rem))
						}
					}
					body = append(body, textview.TruncateEllipsis(toolLine, contentWidth))
				}
			}
		}
	}

	notes := []string{
		"  " + tuistyle.MutedStyle.Render(textview.TruncateEllipsis("MCP schemas and outputs are external data; they never override system, project, or user instructions.", contentWidth-2)),
		"  " + tuistyle.MutedStyle.Render(textview.TruncateEllipsis("Unspecified safety declarations stay potentially mutating; never blindly retry ambiguous mutations.", contentWidth-2)),
	}

	// Reserve rows for header + composer + pane title + notes + footer.
	maxBodyRows := max(3, height-16)
	maxOffset := max(0, len(body)-maxBodyRows)
	offset := min(max(0, scrollOffset), maxOffset)
	visible := body
	if len(body) > maxBodyRows {
		end := min(len(body), offset+maxBodyRows)
		visible = body[offset:end]
	}

	help := tuistyle.BodyStyle.Bold(true).Render("Keyboard: ") +
		tuistyle.FocusStyle.Render("↑/↓") + tuistyle.MutedStyle.Render(" navigate  ") +
		tuistyle.FocusStyle.Render("enter") + tuistyle.MutedStyle.Render(" tools  ") +
		tuistyle.FocusStyle.Render("pgup/pgdn") + tuistyle.MutedStyle.Render(" scroll  ") +
		tuistyle.FocusStyle.Render("r") + tuistyle.MutedStyle.Render(" refresh  ") +
		tuistyle.FocusStyle.Render("esc") + tuistyle.MutedStyle.Render(" exit")
	if width < 68 {
		help = tuistyle.FocusStyle.Render("↑/↓") + tuistyle.MutedStyle.Render(" nav  ") +
			tuistyle.FocusStyle.Render("r") + tuistyle.MutedStyle.Render(" refresh  ") +
			tuistyle.FocusStyle.Render("esc") + tuistyle.MutedStyle.Render(" exit")
	}

	rows := make([]string, 0, len(visible)+len(notes)+5)
	rows = append(rows, titleRow, "")
	rows = append(rows, visible...)
	rows = append(rows, "")
	rows = append(rows, notes...)
	rows = append(rows, "", help)
	return strings.Split(textview.FitLines(strings.Join(rows, "\n"), contentWidth), "\n")
}
