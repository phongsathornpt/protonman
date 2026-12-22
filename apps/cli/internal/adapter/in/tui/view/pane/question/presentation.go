package question

import (
	"fmt"
	"strings"

	panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
)

// QuestionSnapshot captures the state of the question prompt for rendering.
type QuestionSnapshot struct {
	Width          int
	Height         int
	Question       string
	Options        []string
	Multiple       bool
	Recommended    string
	QuestionIndex  int
	TotalQuestions int
	Index          int
	Selected       map[int]bool
	WriteInMode    bool
	WriteInText    string
	Tone           panecommon.Tone
}

// QuestionRender represents the rendered pane content.
type QuestionRender struct {
	Rows []string
	Tone panecommon.Tone
}

// QuestionView renders the question panel matching the full-width borderless
// reference layout across single-select, multi-select, and write-in modes.
func QuestionView(snapshot QuestionSnapshot) QuestionRender {
	width := snapshot.Width
	height := snapshot.Height
	mode := panecommon.ModeForSize(width, height)
	tiny := mode == panecommon.LayoutTiny

	innerWidth := panecommon.WideContentWidth(width)
	if tiny {
		innerWidth = max(1, width-2)
	}
	rows := renderQuestionRows(snapshot, innerWidth, tiny, mode)
	for i, row := range rows {
		if textview.Width(row) > innerWidth {
			rows[i] = textview.Truncate(row, innerWidth)
		}
	}
	return QuestionRender{Rows: rows, Tone: snapshot.Tone}
}

func renderQuestionRows(snapshot QuestionSnapshot, width int, tiny bool, mode panecommon.LayoutMode) []string {
	rows := make([]string, 0, 18)
	options := snapshot.Options
	hasOptions := len(options) > 0
	multiple := snapshot.Multiple

	eyebrow := "Agent question"
	if snapshot.TotalQuestions > 1 {
		eyebrow = "Agent interview"
	}
	headerLeft := tuistyle.QuestionHeaderStyle.Render("? " + eyebrow)
	headerRight := ""
	if snapshot.TotalQuestions > 1 {
		headerRight = tuistyle.QuestionSubtitleStyle.Render(fmt.Sprintf("Question %d of %d", snapshot.QuestionIndex+1, snapshot.TotalQuestions))
	}
	rows = append(rows, alignQuestionLine(headerLeft, headerRight, width))
	if !tiny {
		rows = append(rows, "")
	}

	maxQLines := 4
	if mode == panecommon.LayoutCompact || tiny {
		maxQLines = 2
	}
	qLines := textview.WrapLines(snapshot.Question, width)
	if len(qLines) > maxQLines {
		qLines = append([]string(nil), qLines[:maxQLines]...)
		last := qLines[len(qLines)-1]
		if maxQLines == 1 {
			last = ""
		}
		qLines[len(qLines)-1] = textview.TruncateEllipsis(last+"…", width)
	}
	for _, line := range qLines {
		rows = append(rows, tuistyle.QuestionPromptStyle.Render(line))
	}
	if multiple && !tiny {
		rows = append(rows, tuistyle.QuestionSubtitleStyle.Render("  Select all that apply"))
	}
	if !tiny {
		rows = append(rows, "")
	}

	inputRow := func(marker bool, shortcut string, label, text string) string {
		cursor := "  "
		if marker {
			cursor = tuistyle.SelectionStyle.Render(tuistyle.GlyphPrompt)
		}
		prefixPlain := plainPromptMarker(marker) + shortcut
		// Reserve one cell for the trailing block cursor.
		avail := max(1, width-textview.Width(prefixPlain)-textview.Width(label)-1)
		text = textview.TruncateEllipsis(text, avail)
		prefixStyle := tuistyle.BodyStyle
		if marker {
			prefixStyle = tuistyle.SelectionStyle
		}
		return textview.Truncate(
			cursor+prefixStyle.Render(shortcut+label)+tuistyle.BodyStyle.Render(text)+tuistyle.SelectionStyle.Render("█"),
			width,
		)
	}

	if snapshot.WriteInMode || !hasOptions {
		if hasOptions {
			for i, opt := range options {
				selected := snapshot.Selected != nil && snapshot.Selected[i]
				recommended := snapshot.Recommended != "" && (opt == snapshot.Recommended || strings.EqualFold(opt, snapshot.Recommended) || strings.Contains(opt, "(Recommended)"))
				rows = append(rows, renderQuestionOption(width, i+1, opt, selected, multiple, recommended, false, true, !tiny))
			}
			otherNumber := fmt.Sprintf("[%d] ", len(options)+1)
			rows = append(rows, inputRow(true, otherNumber, "Other (write your answer): ", snapshot.WriteInText))
		} else {
			rows = append(rows, inputRow(true, "", "Your answer: ", snapshot.WriteInText))
		}
		if !tiny {
			note := "  Typing in Other keeps the numbered choices visible; esc cancels the write-in and returns to options."
			if !hasOptions {
				note = "  Press enter to submit your answer, or esc to skip."
			}
			rows = append(rows, "")
			for _, line := range textview.WrapLines(note, max(1, width)) {
				rows = append(rows, tuistyle.MutedStyle.Render(line))
			}
			rows = append(rows, "")
		}
		rows = append(rows, renderQuestionFooter(snapshot, width, tiny, true))
		return rows
	}

	for i, opt := range options {
		selected := snapshot.Selected != nil && snapshot.Selected[i]
		recommended := snapshot.Recommended != "" && (opt == snapshot.Recommended || strings.EqualFold(opt, snapshot.Recommended) || strings.Contains(opt, "(Recommended)"))
		rows = append(rows, renderQuestionOption(width, i+1, opt, selected, multiple, recommended, i == snapshot.Index, false, !tiny))
	}
	otherNumber := len(options) + 1
	otherSelected := snapshot.Index == len(options)
	rows = append(rows, renderQuestionOption(width, otherNumber, "Other (write your answer)", false, false, false, otherSelected, false, !tiny))

	if !tiny {
		note := "  Skipping or declining lets Universal continue with the most reasonable standard engineering practice"
		if multiple {
			note = "  Multiple answers are recorded for this question; switching questions preserves your selections."
		}
		rows = append(rows, "")
		for _, line := range textview.WrapLines(note, max(1, width)) {
			rows = append(rows, tuistyle.MutedStyle.Render(line))
		}
		rows = append(rows, "")
	}
	rows = append(rows, renderQuestionFooter(snapshot, width, tiny, false))
	return rows
}

func plainPromptMarker(marker bool) string {
	if marker {
		return tuistyle.GlyphPrompt
	}
	return "  "
}

func renderQuestionOption(width, number int, label string, selected, multiple, recommended, cursor, dimmed, showShortcut bool) string {
	shortcut := ""
	if showShortcut && number <= 9 {
		shortcut = fmt.Sprintf("[%d] ", number)
	}
	check := ""
	if multiple {
		if selected {
			check = "[x] "
		} else {
			check = "[ ] "
		}
	}
	prefixPlain := plainPromptMarker(cursor) + shortcut + check
	labelPlain := label
	if recommended && !strings.Contains(labelPlain, "(Recommended)") {
		labelPlain = "(Recommended) " + labelPlain
	}
	labelWidth := max(1, width-textview.Width(prefixPlain))
	labelPlain = textview.TruncateEllipsis(labelPlain, labelWidth)
	if label == "Other (write your answer)" && !cursor {
		labelPlain = textview.TruncateEllipsis(label, labelWidth)
	}

	cursorText := "  "
	if cursor {
		cursorText = tuistyle.SelectionStyle.Render(tuistyle.GlyphPrompt)
	}
	shortcutText := tuistyle.MutedStyle.Render(shortcut)
	checkText := tuistyle.MutedStyle.Render(check)
	labelStyle := tuistyle.BodyStyle
	otherMuted := label == "Other (write your answer)" && !cursor && !selected
	if cursor {
		labelStyle = tuistyle.SelectionStyle
		if !multiple {
			shortcutText = tuistyle.SelectionStyle.Render(shortcut)
		}
	} else if dimmed || otherMuted {
		labelStyle = tuistyle.SettingsLabelStyle
	}
	return cursorText + shortcutText + checkText + labelStyle.Render(labelPlain)
}

func renderQuestionFooter(snapshot QuestionSnapshot, width int, tiny, writeInMode bool) string {
	hasOptions := len(snapshot.Options) > 0
	totalChoices := len(snapshot.Options) + 1
	pickRange := fmt.Sprintf("1–%d", min(9, totalChoices))
	if totalChoices <= 1 {
		pickRange = "1"
	}

	skipLabel := "Skip"
	skipKey := "esc"
	if snapshot.TotalQuestions > 1 && snapshot.QuestionIndex > 0 && !writeInMode {
		skipLabel = "Back"
		skipKey = "esc/←"
	}
	if writeInMode && hasOptions {
		skipLabel = "Cancel"
		skipKey = "esc"
	}
	primaryLabel := "Submit"
	if snapshot.TotalQuestions > 1 && snapshot.QuestionIndex < snapshot.TotalQuestions-1 {
		primaryLabel = "Next"
	}

	if writeInMode || !hasOptions {
		left := tuistyle.FocusStyle.Render("type") + tuistyle.MutedStyle.Render(" answer")
		right := tuistyle.FocusStyle.Render(skipKey) + tuistyle.MutedStyle.Render(" "+skipLabel) +
			"   " +
			tuistyle.FocusStyle.Render("enter") + tuistyle.MutedStyle.Render(" "+primaryLabel)
		if tiny {
			left = ""
		}
		return alignQuestionLine(left, right, width)
	}

	if snapshot.Multiple {
		left := tuistyle.FocusStyle.Render("↑/↓") + tuistyle.MutedStyle.Render(" move · ") +
			tuistyle.FocusStyle.Render(pickRange) + tuistyle.MutedStyle.Render(" pick · ") +
			tuistyle.FocusStyle.Render("space") + tuistyle.MutedStyle.Render(" toggle")
		right := tuistyle.FocusStyle.Render(skipKey) + tuistyle.MutedStyle.Render(" "+skipLabel) +
			"   " +
			tuistyle.FocusStyle.Render("enter") + tuistyle.MutedStyle.Render(" "+primaryLabel)
		if tiny {
			left = ""
		}
		return alignQuestionLine(left, right, width)
	}

	if tiny {
		right := tuistyle.FocusStyle.Render(skipKey) + tuistyle.MutedStyle.Render(" "+skipLabel) +
			"   " +
			tuistyle.FocusStyle.Render("enter") + tuistyle.MutedStyle.Render(" "+primaryLabel)
		return alignQuestionLine("", right, width)
	}

	hint := tuistyle.BodyStyle.Bold(true).Render("Keyboard: ") +
		tuistyle.FocusStyle.Render("↑/↓") + tuistyle.MutedStyle.Render(" move  ") +
		tuistyle.FocusStyle.Render(pickRange) + tuistyle.MutedStyle.Render(" pick  ") +
		tuistyle.FocusStyle.Render("enter") + tuistyle.MutedStyle.Render(" "+primaryLabel+"  ") +
		tuistyle.FocusStyle.Render(skipKey) + tuistyle.MutedStyle.Render(" "+skipLabel)
	return alignQuestionLine(hint, "", width)
}

func alignQuestionLine(left, right string, width int) string {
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
