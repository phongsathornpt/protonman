package diffpane

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
	"github.com/phongsathornpt/protonman/apps/cli/internal/base/diffutil"
)

type Tab uint8

const (
	TabWorkingTree Tab = iota
	TabPerTurn
	TabCommits
)

type FileSummary struct {
	Status    string
	Path      string
	Additions int
	Deletions int
	Patch     string
}

type Snapshot struct {
	Width        int
	Height       int
	ActiveTab    Tab
	Files        []FileSummary
	Selected     int
	ScrollOffset int
	Commenting   bool
	CommentDraft string
	StatusNote   string
	ErrorNote    string
}

func totals(files []FileSummary) (adds, dels int) {
	for _, f := range files {
		adds += f.Additions
		dels += f.Deletions
	}
	return adds, dels
}

func colorPatchLine(line string, width int) string {
	clipped := textview.TruncateEllipsis(line, width)
	switch diffutil.ClassifyLine(line) {
	case diffutil.LineHunk:
		return tuistyle.InfoStyle.Render(clipped)
	case diffutil.LineAdd:
		return tuistyle.SuccessStyle.Render(clipped)
	case diffutil.LineDelete:
		return tuistyle.ErrorStyle.Render(clipped)
	case diffutil.LineMeta:
		return tuistyle.MutedStyle.Render(clipped)
	default:
		return tuistyle.BodyStyle.Render(clipped)
	}
}

func RenderRows(snap Snapshot) []string {
	contentWidth := panecommon.WideContentWidth(snap.Width)
	tabs := []struct {
		tab   Tab
		label string
	}{
		{TabWorkingTree, "Working tree"},
		{TabPerTurn, "Per turn"},
		{TabCommits, "Commits"},
	}
	tabParts := make([]string, 0, len(tabs))
	for _, t := range tabs {
		if t.tab == snap.ActiveTab {
			tabParts = append(tabParts, tuistyle.FocusStyle.Bold(true).Underline(true).Render(t.label))
		} else {
			tabParts = append(tabParts, tuistyle.MutedStyle.Render(t.label))
		}
	}
	headerRow := tuistyle.PaneTitleStyle.Render("Diff") + "    " + strings.Join(tabParts, "    ") + "   " + tuistyle.MutedStyle.Render("(←/→ switch view)")

	var body []string
	var patchLines []string
	if errNote := strings.TrimSpace(snap.ErrorNote); errNote != "" {
		body = append(body, tuistyle.ErrorStyle.Render(textview.TruncateEllipsis(errNote, contentWidth)))
	} else if len(snap.Files) == 0 {
		msg := "Working tree is clean."
		if snap.ActiveTab == TabPerTurn {
			msg = "No diff hunks recorded in this session yet."
		} else if snap.ActiveTab == TabCommits {
			msg = "No recent commits found."
		}
		body = append(body, "  "+tuistyle.MutedStyle.Render(msg))
	} else {
		totalAdds, totalDels := totals(snap.Files)
		label := fmt.Sprintf("%d modified files", len(snap.Files))
		if len(snap.Files) == 1 {
			label = "1 modified file"
		}
		if snap.ActiveTab == TabCommits {
			label = fmt.Sprintf("%d recent commits", len(snap.Files))
		}
		stats := lipgloss.NewStyle().Foreground(tuistyle.ColorSuccess).Render(fmt.Sprintf("+%d", totalAdds)) + " " +
			lipgloss.NewStyle().Foreground(tuistyle.ColorDanger).Render(fmt.Sprintf("-%d", totalDels))
		body = append(body, panecommon.JoinLeftRight(tuistyle.BodyStyle.Render(label), stats, contentWidth))

		sel := min(max(0, snap.Selected), len(snap.Files)-1)
		maxFiles := min(len(snap.Files), 6)
		for i := 0; i < maxFiles; i++ {
			f := snap.Files[i]
			marker := "  "
			pathStyle := tuistyle.BodyStyle
			if i == sel {
				marker = tuistyle.SelectionStyle.Render("> ")
				pathStyle = tuistyle.SelectionStyle
			}
			st := f.Status
			if st == "" {
				st = "M"
			}
			fStats := ""
			if f.Additions > 0 || f.Deletions > 0 {
				fStats = lipgloss.NewStyle().Foreground(tuistyle.ColorSuccess).Render(fmt.Sprintf("+%d", f.Additions)) + " " +
					lipgloss.NewStyle().Foreground(tuistyle.ColorDanger).Render(fmt.Sprintf("-%d", f.Deletions))
			}
			left := marker + pathStyle.Render(textview.PadRight(st, 2)+" "+textview.TruncateEllipsis(f.Path, max(8, contentWidth-20)))
			body = append(body, panecommon.JoinLeftRight(left, fStats, contentWidth))
		}
		if extra := len(snap.Files) - maxFiles; extra > 0 {
			body = append(body, "  "+tuistyle.MutedStyle.Render(fmt.Sprintf("… +%d more", extra)))
		}
		if patch := strings.TrimSpace(snap.Files[sel].Patch); patch != "" {
			// Slice before styling so scrolling a large patch only truncates
			// and ANSI-styles the visible rows.
			patchLines = strings.Split(patch, "\n")
		}
	}

	maxBodyRows := max(4, snap.Height-16)
	headerRows := len(body)
	patchStart := headerRows
	totalBody := headerRows
	if len(patchLines) > 0 {
		patchStart = headerRows + 1 // blank separator row before patch
		totalBody = patchStart + len(patchLines)
	}
	maxOffset := max(0, totalBody-maxBodyRows)
	offset := min(max(0, snap.ScrollOffset), maxOffset)
	visEnd := min(totalBody, offset+maxBodyRows)

	visible := make([]string, 0, max(0, visEnd-offset))
	if offset < headerRows {
		visible = append(visible, body[offset:min(headerRows, visEnd)]...)
	}
	if len(patchLines) > 0 {
		if offset <= headerRows && visEnd > headerRows {
			visible = append(visible, "")
		}
		pStart := max(0, offset-patchStart)
		pEnd := max(0, min(len(patchLines), visEnd-patchStart))
		patchWidth := max(1, contentWidth-2)
		for i := pStart; i < pEnd; i++ {
			visible = append(visible, "  "+colorPatchLine(patchLines[i], patchWidth))
		}
	}

	rows := []string{textview.TruncateEllipsis(headerRow, contentWidth), ""}
	rows = append(rows, visible...)

	if snap.Commenting {
		rows = append(rows, "",
			tuistyle.FocusStyle.Bold(true).Render("  Comment: ")+tuistyle.BodyStyle.Render(snap.CommentDraft)+tuistyle.FocusStyle.Render("█"),
			"  "+tuistyle.MutedStyle.Render("enter inserts review feedback into composer · esc cancels"),
		)
	} else {
		if note := strings.TrimSpace(snap.StatusNote); note != "" {
			rows = append(rows, "", "  "+tuistyle.SuccessStyle.Render(textview.TruncateEllipsis(note, contentWidth-2)))
		} else {
			rows = append(rows, "", "  "+tuistyle.MutedStyle.Render("Press c on a file to leave a review comment; comments return to the composer as feedback."))
		}
	}

	help := tuistyle.BodyStyle.Bold(true).Render("Keyboard: ") +
		tuistyle.FocusStyle.Render("←/→") + tuistyle.MutedStyle.Render(" switch view  ") +
		tuistyle.FocusStyle.Render("↑/↓") + tuistyle.MutedStyle.Render(" navigate  ") +
		tuistyle.FocusStyle.Render("pgup/pgdn") + tuistyle.MutedStyle.Render(" scroll  ") +
		tuistyle.FocusStyle.Render("c") + tuistyle.MutedStyle.Render(" comment  ") +
		tuistyle.FocusStyle.Render("enter") + tuistyle.MutedStyle.Render(" full diff  ") +
		tuistyle.FocusStyle.Render("esc") + tuistyle.MutedStyle.Render(" dismiss")
	if snap.Width < 78 {
		help = tuistyle.FocusStyle.Render("←/→") + tuistyle.MutedStyle.Render(" tab  ") +
			tuistyle.FocusStyle.Render("↑/↓") + tuistyle.MutedStyle.Render(" nav  ") +
			tuistyle.FocusStyle.Render("c") + tuistyle.MutedStyle.Render(" comment  ") +
			tuistyle.FocusStyle.Render("esc") + tuistyle.MutedStyle.Render(" close")
	}
	rows = append(rows, "", help)
	return strings.Split(textview.FitLines(strings.Join(rows, "\n"), contentWidth), "\n")
}
