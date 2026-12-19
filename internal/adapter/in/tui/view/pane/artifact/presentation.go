package artifactpane

import (
	"fmt"
	"strings"

	tuistyle "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/textview"
)

type Entry struct {
	Name        string
	RelPath     string
	KindLabel   string
	SizeLabel   string
	UpdatedAgo  string
	PreviewLine []string
}

type Snapshot struct {
	Width        int
	Height       int
	Entries      []Entry
	Selected     int
	ShowPreview  bool
	ScrollOffset int
	StatusNote   string
	ErrorNote    string
}

func joinArtifactHeader(left, right string, width int) string {
	if right == "" {
		return textview.TruncateEllipsis(left, width)
	}
	gap := width - textview.Width(left) - textview.Width(right)
	if gap < 2 {
		return textview.TruncateEllipsis(left, width)
	}
	return left + strings.Repeat(" ", gap) + right
}

func RenderRows(snap Snapshot) []string {
	contentWidth := max(1, snap.Width-4)
	right := "0 files"
	if len(snap.Entries) == 1 {
		right = "1 file · review before accepting"
	} else if len(snap.Entries) > 1 {
		right = fmt.Sprintf("%d files · review before accepting", len(snap.Entries))
	}
	titleRow := joinArtifactHeader(tuistyle.PaneTitleStyle.Render("Generated files"), tuistyle.MutedStyle.Render(right), contentWidth)

	var body []string
	if len(snap.Entries) == 0 {
		body = append(body, "  "+tuistyle.MutedStyle.Render("No generated files found under artifacts/."))
	} else {
		sel := min(max(0, snap.Selected), len(snap.Entries)-1)
		nameCol := min(32, max(16, contentWidth/3))
		for i, e := range snap.Entries {
			marker := "  "
			nameStyle := tuistyle.BodyStyle
			if i == sel {
				marker = tuistyle.SelectionStyle.Render("> ")
				nameStyle = tuistyle.SelectionStyle
			}
			meta := strings.Join(nonEmpty(e.KindLabel, e.SizeLabel, e.UpdatedAgo), " · ")
			nameCell := textview.PadRight(textview.TruncateEllipsis(e.Name, nameCol), nameCol)
			body = append(body, textview.TruncateEllipsis(marker+nameStyle.Render(nameCell)+"  "+tuistyle.MutedStyle.Render(meta), contentWidth))
		}
		if snap.ShowPreview {
			chosen := snap.Entries[sel]
			body = append(body, "", "  "+tuistyle.PaneTitleStyle.Render("Preview · "+chosen.Name), "")
			if len(chosen.PreviewLine) == 0 {
				body = append(body, "  "+tuistyle.MutedStyle.Render("(no text preview available)"))
			} else {
				for _, pl := range chosen.PreviewLine {
					body = append(body, "  "+textview.TruncateEllipsis(tuistyle.BodyStyle.Render(pl), max(1, contentWidth-2)))
				}
			}
		}
	}

	maxBodyRows := max(4, snap.Height-16)
	maxOffset := max(0, len(body)-maxBodyRows)
	offset := min(max(0, snap.ScrollOffset), maxOffset)
	visible := body
	if len(body) > maxBodyRows {
		end := min(len(body), offset+maxBodyRows)
		visible = body[offset:end]
	}

	rows := []string{titleRow, ""}
	rows = append(rows, visible...)
	if errNote := strings.TrimSpace(snap.ErrorNote); errNote != "" {
		rows = append(rows, "", "  "+tuistyle.ErrorStyle.Render(textview.TruncateEllipsis(errNote, contentWidth-2)))
	} else if note := strings.TrimSpace(snap.StatusNote); note != "" {
		rows = append(rows, "", "  "+tuistyle.SuccessStyle.Render(textview.TruncateEllipsis(note, contentWidth-2)))
	}
	rows = append(rows, "", "  "+tuistyle.MutedStyle.Render("Generated files are never applied or shared without explicit review."))

	help := tuistyle.BodyStyle.Bold(true).Render("Keyboard: ") +
		tuistyle.FocusStyle.Render("↑/↓") + tuistyle.MutedStyle.Render(" navigate  ") +
		tuistyle.FocusStyle.Render("p") + tuistyle.MutedStyle.Render(" preview  ") +
		tuistyle.FocusStyle.Render("enter") + tuistyle.MutedStyle.Render(" open  ") +
		tuistyle.FocusStyle.Render("esc") + tuistyle.MutedStyle.Render(" dismiss")
	if snap.Width < 66 {
		help = tuistyle.FocusStyle.Render("↑/↓") + tuistyle.MutedStyle.Render(" nav  ") +
			tuistyle.FocusStyle.Render("p") + tuistyle.MutedStyle.Render(" preview  ") +
			tuistyle.FocusStyle.Render("esc") + tuistyle.MutedStyle.Render(" close")
	}
	rows = append(rows, "", help)
	return strings.Split(textview.FitLines(strings.Join(rows, "\n"), contentWidth), "\n")
}

func nonEmpty(items ...string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if t := strings.TrimSpace(item); t != "" {
			out = append(out, t)
		}
	}
	return out
}
