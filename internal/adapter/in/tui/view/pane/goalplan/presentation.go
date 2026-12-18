package goalplanpane

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	tuistyle "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/textview"
)

type TaskLine struct {
	Done   bool
	Text   string
	Status string
}

type ChangeLine struct {
	Verb      string
	Target    string
	Additions int
	Deletions int
}

type Snapshot struct {
	Width        int
	Height       int
	Goal         string
	PlanMode     bool
	TodoRevision uint64
	Tasks        []TaskLine
	Changes      []ChangeLine
	ActionIndex  int
	ScrollOffset int
}

var Actions = []string{
	"Approve and execute",
	"Approve plan only (stay in plan mode)",
	"Revise with feedback",
	"Cancel",
}

func joinPlanLine(left, right string, width int) string {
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
	modeBadge := tuistyle.MutedStyle.Render("active")
	if snap.PlanMode {
		modeBadge = tuistyle.WarningStyle.Render("plan mode")
	}
	titleRow := joinPlanLine(
		tuistyle.PaneTitleStyle.Render("Review plan"),
		modeBadge+tuistyle.MutedStyle.Render(" · read-only · waiting for approval"),
		contentWidth,
	)

	goalText := strings.TrimSpace(snap.Goal)
	if goalText == "" {
		goalText = "No active goal set (use /goal <detail> to bind a goal)"
	}
	body := []string{
		textview.TruncateEllipsis("  "+tuistyle.MutedStyle.Render("Goal  ")+tuistyle.BodyStyle.Bold(true).Render(goalText), contentWidth),
		textview.TruncateEllipsis("  "+tuistyle.MutedStyle.Render("⎿  Stored in session state · restored on resume · bound to the active TODO plan"), contentWidth),
		"",
		tuistyle.PaneTitleStyle.Render(fmt.Sprintf("  TODO plan · revision %d", snap.TodoRevision)),
	}
	if len(snap.Tasks) == 0 {
		body = append(body, "    "+tuistyle.MutedStyle.Render("No tasks in the current plan yet."))
	} else {
		for i, t := range snap.Tasks {
			box := "[ ]"
			if t.Done {
				box = "[x]"
			}
			line := fmt.Sprintf("    %d  %s %s", i+1, box, t.Text)
			body = append(body, joinPlanLine(textview.TruncateEllipsis(tuistyle.BodyStyle.Render(line), max(8, contentWidth-22)), tuistyle.MutedStyle.Render(t.Status), contentWidth))
		}
	}

	body = append(body, "", tuistyle.PaneTitleStyle.Render("  Proposed changes"))
	if len(snap.Changes) == 0 {
		body = append(body, "    "+tuistyle.MutedStyle.Render("No workspace edits pending."))
	} else {
		for _, ch := range snap.Changes {
			verb := ch.Verb
			if verb == "" {
				verb = "edit"
			}
			stats := ""
			if ch.Additions > 0 || ch.Deletions > 0 {
				stats = lipgloss.NewStyle().Foreground(tuistyle.ColorSuccess).Render(fmt.Sprintf("+%d", ch.Additions)) + " " +
					lipgloss.NewStyle().Foreground(tuistyle.ColorDanger).Render(fmt.Sprintf("-%d", ch.Deletions))
			}
			left := "  " + tuistyle.WarningStyle.Render(textview.PadRight(verb, 5)) + " " + tuistyle.FocusStyle.Render(textview.TruncateEllipsis(ch.Target, max(8, contentWidth-24)))
			body = append(body, joinPlanLine(left, stats, contentWidth))
		}
	}

	body = append(body, "")
	sel := min(max(0, snap.ActionIndex), len(Actions)-1)
	for i, label := range Actions {
		marker := "  "
		style := tuistyle.BodyStyle
		if i == sel {
			marker = tuistyle.SelectionStyle.Render("> ")
			style = tuistyle.SelectionStyle
		}
		body = append(body, marker+style.Render(fmt.Sprintf("%d  %s", i+1, label)))
	}

	maxBodyRows := max(6, snap.Height-14)
	maxOffset := max(0, len(body)-maxBodyRows)
	offset := min(max(0, snap.ScrollOffset), maxOffset)
	visible := body
	if len(body) > maxBodyRows {
		end := min(len(body), offset+maxBodyRows)
		visible = body[offset:end]
	}

	help := tuistyle.BodyStyle.Bold(true).Render("Keyboard: ") +
		tuistyle.FocusStyle.Render("↑/↓") + tuistyle.MutedStyle.Render(" navigate  ") +
		tuistyle.FocusStyle.Render("enter") + tuistyle.MutedStyle.Render(" confirm  ") +
		tuistyle.FocusStyle.Render("esc") + tuistyle.MutedStyle.Render(" cancel")
	rows := []string{titleRow, ""}
	rows = append(rows, visible...)
	rows = append(rows, "", help)
	return strings.Split(textview.FitLines(strings.Join(rows, "\n"), contentWidth), "\n")
}
