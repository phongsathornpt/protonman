package question

import (
	"fmt"
	"strings"

	panecommon "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/pane/common"
	tuistyle "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/textview"
)

const questionCardMaxWidth = 76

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

// QuestionView renders the question card following the Antigravity pattern:
// a rounded card with a flat numbered option list, recommended option first,
// an inline Other row, and right-aligned Skip/Submit actions.
func QuestionView(snapshot QuestionSnapshot) QuestionRender {
	width := snapshot.Width
	height := snapshot.Height
	mode := panecommon.ModeForSize(width, height)
	tiny := mode == panecommon.LayoutTiny

	innerWidth := max(1, width-8)
	cardWidth := innerWidth
	leftPad := 0
	if !tiny {
		outerAvailable := max(1, width-6)
		cardWidth = min(outerAvailable, questionCardMaxWidth)
		innerWidth = max(1, cardWidth-4)
		leftPad = max(0, (outerAvailable-cardWidth)/2)
	}

	rows := renderQuestionRows(snapshot, innerWidth, tiny, mode)
	if tiny {
		return QuestionRender{Rows: rows, Tone: snapshot.Tone}
	}

	borderStyle := tuistyle.QuestionBorderStyle
	top := borderStyle.Render("╭" + strings.Repeat("─", max(0, cardWidth-2)) + "╮")
	bottom := borderStyle.Render("╰" + strings.Repeat("─", max(0, cardWidth-2)) + "╯")
	card := make([]string, 0, len(rows)+2)
	card = append(card, top)
	for _, row := range rows {
		if textview.Width(row) > innerWidth {
			row = textview.Truncate(row, innerWidth)
		}
		if pad := innerWidth - textview.Width(row); pad > 0 {
			row += strings.Repeat(" ", pad)
		}
		card = append(card, borderStyle.Render("│")+" "+row+" "+borderStyle.Render("│"))
	}
	card = append(card, bottom)
	if leftPad > 0 {
		pad := strings.Repeat(" ", leftPad)
		for i := range card {
			card[i] = pad + card[i]
		}
	}
	return QuestionRender{Rows: card, Tone: snapshot.Tone}
}

func renderQuestionRows(snapshot QuestionSnapshot, width int, tiny bool, mode panecommon.LayoutMode) []string {
	rows := make([]string, 0, 14)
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
		rows = append(rows, tuistyle.QuestionSubtitleStyle.Render("Select all that apply"))
	}
	if !tiny {
		rows = append(rows, "")
	}

	inputRow := func(marker bool, shortcut string, label, text string, mutedLabel bool) string {
		cursor := "  "
		if marker {
			cursor = tuistyle.SelectionStyle.Render(tuistyle.GlyphPrompt)
		}
		prefixPlain := plainPromptMarker(marker) + shortcut
		// The cursor shares the prompt-marker width accounted for by
		// prefixPlain; reserve one more cell for the trailing input caret.
		avail := max(1, width-textview.Width(prefixPlain)-textview.Width(label)-1)
		text = textview.TruncateEllipsis(text, avail)
		labelStyle := tuistyle.BodyStyle
		if mutedLabel {
			labelStyle = tuistyle.MutedStyle
		}
		if marker && !mutedLabel {
			labelStyle = tuistyle.SelectionStyle
		} else if marker {
			labelStyle = tuistyle.SelectionStyle
		}
		return textview.Truncate(cursor+tuistyle.MutedStyle.Render(shortcut)+labelStyle.Render(label+text)+tuistyle.SelectionStyle.Render("_"), width)
	}

	if snapshot.WriteInMode || !hasOptions {
		if hasOptions {
			// Keep the numbered choices visible and turn the Other row into an
			// inline input field, matching the Antigravity card.
			for i, opt := range options {
				selected := snapshot.Selected != nil && snapshot.Selected[i]
				recommended := snapshot.Recommended != "" && (opt == snapshot.Recommended || strings.EqualFold(opt, snapshot.Recommended) || strings.Contains(opt, "(Recommended)"))
				rows = append(rows, renderQuestionOption(width, i+1, opt, selected, multiple, recommended, false, !tiny))
			}
			otherNumber := fmt.Sprintf("[%d] ", len(options)+1)
			rows = append(rows, inputRow(true, otherNumber, "Other (write your answer): ", snapshot.WriteInText, false))
		} else {
			rows = append(rows, inputRow(true, "", "Your answer: ", snapshot.WriteInText, false))
		}
		if !tiny {
			rows = append(rows, "")
		}
		rows = append(rows, renderQuestionFooter(snapshot, width, tiny, true))
		return rows
	}

	for i, opt := range options {
		selected := snapshot.Selected != nil && snapshot.Selected[i]
		recommended := snapshot.Recommended != "" && (opt == snapshot.Recommended || strings.EqualFold(opt, snapshot.Recommended) || strings.Contains(opt, "(Recommended)"))
		rows = append(rows, renderQuestionOption(width, i+1, opt, selected, multiple, recommended, i == snapshot.Index, !tiny))
	}
	// Inline Other option as the final numbered row.
	otherNumber := len(options) + 1
	otherSelected := snapshot.Index == len(options)
	rows = append(rows, renderQuestionOption(width, otherNumber, "Other (write your answer)", false, false, false, otherSelected, !tiny))

	if !tiny {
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

func renderQuestionOption(width, number int, label string, selected, multiple, recommended, cursor, showShortcut bool) string {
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
		// Match the reference's muted Other row when not focused.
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
	if selected || cursor {
		labelStyle = tuistyle.SelectionStyle
	} else if otherMuted {
		labelStyle = tuistyle.MutedStyle
	}
	return cursorText + shortcutText + checkText + labelStyle.Render(labelPlain)
}

func renderQuestionFooter(snapshot QuestionSnapshot, width int, tiny, writeInMode bool) string {
	hasOptions := len(snapshot.Options) > 0
	skipLabel := "Skip"
	if snapshot.TotalQuestions > 1 && snapshot.QuestionIndex > 0 && !writeInMode {
		skipLabel = "Back"
	}
	if writeInMode && hasOptions {
		skipLabel = "Cancel"
	}
	primaryLabel := "Submit"
	if snapshot.TotalQuestions > 1 && snapshot.QuestionIndex < snapshot.TotalQuestions-1 {
		primaryLabel = "Next"
	}

	skipKey := "esc"
	if skipLabel == "Back" {
		skipKey = "esc/←"
	}
	skipText := tuistyle.MutedStyle.Render(skipLabel + " " + skipKey)
	primaryText := tuistyle.QuestionActionStyle.Render(primaryLabel) + " " + tuistyle.MutedStyle.Render("enter")
	right := skipText + "   " + primaryText

	hint := "↑/↓ move · 1-N pick"
	if snapshot.Multiple && !writeInMode {
		hint = "↑/↓ move · 1-N pick · space toggle"
	}
	if writeInMode || !hasOptions {
		hint = "type answer"
	}
	if tiny {
		hint = ""
	}
	left := tuistyle.MutedStyle.Render(hint)
	return alignQuestionLine(left, right, width)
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
