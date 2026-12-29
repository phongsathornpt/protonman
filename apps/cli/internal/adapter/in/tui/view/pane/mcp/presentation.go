package mcppane

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
)

type ToolEntry struct {
	Name        string
	Description string
	Safety      string
}

type Server struct {
	Name    string
	Status  string
	Command string
	Saved   bool
	Tools   []ToolEntry
}

type Snapshot struct {
	Servers    []Server
	Source     string
	Adding     bool
	AddDraft   string
	StatusNote string
	ErrorNote  string
}

func TotalTools(s Snapshot) int {
	total := 0
	for _, srv := range s.Servers {
		total += len(srv.Tools)
	}
	return total
}

// ClampSelection keeps selected within bounds and clears expanded if that server no longer exists.
func ClampSelection(servers []Server, selected int, expanded string) (nextSelected int, nextExpanded string, resetScroll bool) {
	if len(servers) == 0 {
		return 0, "", true
	}
	nextSelected = min(max(0, selected), len(servers)-1)
	if expanded == "" {
		return nextSelected, "", false
	}
	for _, srv := range servers {
		if srv.Name == expanded {
			return nextSelected, expanded, false
		}
	}
	return nextSelected, "", true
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
	contentWidth := panecommon.WideContentWidth(width)
	totalTools := TotalTools(snap)
	connected := 0
	for _, srv := range snap.Servers {
		if srv.Status == "" || srv.Status == "enabled" {
			connected++
		}
	}
	statusRight := fmt.Sprintf("%d connected · %d tools", connected, totalTools)
	if len(snap.Servers) > connected {
		statusRight = fmt.Sprintf("%d connected · %d saved · %d tools", connected, len(snap.Servers)-connected, totalTools)
	}
	if len(snap.Servers) == 0 {
		statusRight = "0 connected"
	}
	titleRow := panecommon.JoinLeftRight(tuistyle.PaneTitleStyle.Render("MCP servers"), tuistyle.MutedStyle.Render(statusRight), contentWidth)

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
			if stateText == "saved" {
				glyph = lipgloss.NewStyle().Foreground(tuistyle.ColorWarning).Render("○")
				stateStyle = lipgloss.NewStyle().Foreground(tuistyle.ColorWarning)
			}
			nameCell := textview.PadRight(textview.TruncateEllipsis(srv.Name, nameCol-2), nameCol-2)
			left := marker + glyph + " " + nameStyle.Render(nameCell)
			right := stateStyle.Render(stateText)

			if contentWidth >= 68 {
				previewText := formatToolPreview(srv.Tools)
				if len(srv.Tools) == 0 && strings.TrimSpace(srv.Command) != "" {
					previewText = "cmd: " + strings.TrimSpace(srv.Command)
				}
				previewBudget := max(8, contentWidth-textview.Width(left)-textview.Width(right)-4)
				preview := textview.TruncateEllipsis(previewText, previewBudget)
				leftWithPreview := left + "  " + tuistyle.MutedStyle.Render(preview)
				body = append(body, panecommon.JoinLeftRight(leftWithPreview, right, contentWidth))
			} else {
				body = append(body, panecommon.JoinLeftRight(left, right, contentWidth))
			}

			if expanded != "" && expanded == srv.Name && len(srv.Tools) > 0 {
				for _, t := range srv.Tools {
					safety := t.Safety
					if safety == "" {
						safety = "potentially mutating"
					}
					toolLine := "      " + tuistyle.BodyStyle.Render(t.Name) + "  " + safetyStyle(safety).Render(safety)
					if desc := strings.TrimSpace(t.Description); desc != "" && contentWidth >= 76 {
						rem := contentWidth - textview.Width(toolLine) - 3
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
		tuistyle.FocusStyle.Render("a") + tuistyle.MutedStyle.Render(" add  ") +
		tuistyle.FocusStyle.Render("d") + tuistyle.MutedStyle.Render(" delete  ") +
		tuistyle.FocusStyle.Render("r") + tuistyle.MutedStyle.Render(" refresh  ") +
		tuistyle.FocusStyle.Render("esc") + tuistyle.MutedStyle.Render(" exit")
	if width < 68 {
		help = tuistyle.FocusStyle.Render("↑/↓") + tuistyle.MutedStyle.Render(" nav  ") +
			tuistyle.FocusStyle.Render("r") + tuistyle.MutedStyle.Render(" refresh  ") +
			tuistyle.FocusStyle.Render("esc") + tuistyle.MutedStyle.Render(" exit")
	}

	rows := make([]string, 0, len(visible)+len(notes)+7)
	rows = append(rows, titleRow, "")
	rows = append(rows, visible...)
	if snap.Adding {
		rows = append(rows, "",
			tuistyle.FocusStyle.Bold(true).Render("  Add MCP server: ")+tuistyle.BodyStyle.Render(snap.AddDraft)+tuistyle.FocusStyle.Render("█"),
			"  "+tuistyle.MutedStyle.Render("Format: <name> <command> [args...]  (e.g. github npx -y @modelcontextprotocol/server-github)  ·  enter save · esc cancel"),
		)
	}
	if errNote := strings.TrimSpace(snap.ErrorNote); errNote != "" {
		rows = append(rows, "", "  "+tuistyle.ErrorStyle.Render(textview.TruncateEllipsis(errNote, contentWidth-2)))
	} else if note := strings.TrimSpace(snap.StatusNote); note != "" {
		rows = append(rows, "", "  "+tuistyle.SuccessStyle.Render(textview.TruncateEllipsis(note, contentWidth-2)))
	}
	rows = append(rows, "")
	rows = append(rows, notes...)
	rows = append(rows, "", help)
	return strings.Split(textview.FitLines(strings.Join(rows, "\n"), contentWidth), "\n")
}
