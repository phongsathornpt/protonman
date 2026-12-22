package question

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
)

func TestQuestionViewRendering(t *testing.T) {
	snap := QuestionSnapshot{
		Width:       80,
		Height:      24,
		Question:    "Which database should we use for user settings?",
		Options:     []string{"SQLite", "PostgreSQL"},
		Multiple:    false,
		Index:       0,
		Tone:        panecommon.ToneUser,
		WriteInMode: false,
	}
	res := QuestionView(snap)
	if len(res.Rows) == 0 {
		t.Fatal("expected non-empty rows")
	}
	joined := ansi.Strip(strings.Join(res.Rows, "\n"))
	if !strings.Contains(joined, "Agent question") {
		t.Fatalf("expected agent question header, got:\n%s", joined)
	}
	if !strings.Contains(joined, "SQLite") || !strings.Contains(joined, "PostgreSQL") {
		t.Fatalf("expected option rows, got:\n%s", joined)
	}
	if !strings.Contains(joined, "[3] Other (write your answer)") {
		t.Fatalf("expected numbered Other row, got:\n%s", joined)
	}
	if strings.Contains(res.Rows[0], "╭") || strings.Contains(res.Rows[len(res.Rows)-1], "╰") {
		t.Fatalf("expected borderless question panel, got:\n%s", joined)
	}
}

func TestQuestionViewWriteInMode(t *testing.T) {
	snap := QuestionSnapshot{
		Width:       80,
		Height:      24,
		Question:    "Any additional requirements?",
		Options:     nil,
		WriteInMode: true,
		WriteInText: "Add auth tokens",
	}
	res := QuestionView(snap)
	joined := ansi.Strip(strings.Join(res.Rows, "\n"))
	if !strings.Contains(joined, "Your answer: Add auth tokens") {
		t.Fatalf("expected typed text in write-in mode, got:\n%s", joined)
	}
	if !strings.Contains(joined, "Submit") {
		t.Fatalf("expected submit action, got:\n%s", joined)
	}
}

func TestQuestionViewInlineOtherInputWithOptions(t *testing.T) {
	snap := QuestionSnapshot{
		Width:       80,
		Height:      24,
		Question:    "Pick one",
		Options:     []string{"Alpha", "Beta"},
		WriteInMode: true,
		WriteInText: "Custom",
		Index:       2,
	}
	res := QuestionView(snap)
	joined := ansi.Strip(strings.Join(res.Rows, "\n"))
	if !strings.Contains(joined, "[1] Alpha") || !strings.Contains(joined, "[2] Beta") {
		t.Fatalf("options should stay visible while editing Other, got:\n%s", joined)
	}
	if !strings.Contains(joined, "[3] Other (write your answer): Custom█") {
		t.Fatalf("expected inline Other input row, got:\n%s", joined)
	}
	if !strings.Contains(joined, "Typing in Other keeps the numbered choices visible") {
		t.Fatalf("expected write-in note, got:\n%s", joined)
	}
	wantDimmed := tuistyle.SettingsLabelStyle.Render("Alpha")
	foundDimmed := false
	for _, row := range res.Rows {
		if strings.Contains(row, wantDimmed) {
			foundDimmed = true
			break
		}
	}
	if !foundDimmed {
		t.Fatalf("expected numbered option to use secondary style in write-in mode, got rows:\n%q", res.Rows)
	}
}

func TestQuestionViewMultiSelectColorParity(t *testing.T) {
	snap := QuestionSnapshot{
		Width:          100,
		Height:         30,
		Question:       "Which verifiers should run?",
		Options:        []string{"First (Recommended)", "Second", "Third"},
		Multiple:       true,
		Index:          0,
		Selected:       map[int]bool{0: true, 1: true},
		QuestionIndex:  1,
		TotalQuestions: 3,
	}
	res := QuestionView(snap)
	wantMutedShortcut := tuistyle.MutedStyle.Render("[1] ")
	wantCursorLabel := tuistyle.SelectionStyle.Render("First (Recommended)")
	wantCheckedNonCursor := tuistyle.BodyStyle.Render("Second")
	var hasCursorRow, hasCheckedRow bool
	for _, row := range res.Rows {
		if strings.Contains(row, wantMutedShortcut) && strings.Contains(row, wantCursorLabel) {
			hasCursorRow = true
		}
		if strings.Contains(ansi.Strip(row), "[2] [x] Second") && strings.Contains(row, wantCheckedNonCursor) {
			hasCheckedRow = true
		}
	}
	if !hasCursorRow {
		t.Fatalf("expected multi-select cursor row to keep [1] muted and label highlighted, rows:\n%q", res.Rows)
	}
	if !hasCheckedRow {
		t.Fatalf("expected checked non-cursor row to use primary body style, rows:\n%q", res.Rows)
	}
}

func TestQuestionViewMultiQuestionProgress(t *testing.T) {
	snap := QuestionSnapshot{
		Width:          80,
		Height:         24,
		Question:       "Which cache layer?",
		Options:        []string{"Redis", "In-memory"},
		QuestionIndex:  1,
		TotalQuestions: 3,
		Recommended:    "Redis",
	}
	res := QuestionView(snap)
	joined := ansi.Strip(strings.Join(res.Rows, "\n"))
	if !strings.Contains(joined, "Question 2 of 3") {
		t.Fatalf("expected progress header, got:\n%s", joined)
	}
	if !strings.Contains(joined, "(Recommended) Redis") {
		t.Fatalf("expected recommended prefix, got:\n%s", joined)
	}
	if !strings.Contains(joined, "Back") || !strings.Contains(joined, "esc/←") {
		t.Fatalf("expected back action in footer, got:\n%s", joined)
	}
	if !strings.Contains(joined, "1–3 pick") {
		t.Fatalf("expected actual option range in footer, got:\n%s", joined)
	}
	if !strings.Contains(joined, "Skipping or declining lets Universal continue") {
		t.Fatalf("expected single-select note, got:\n%s", joined)
	}
	if !strings.Contains(joined, "Next") {
		t.Fatalf("expected next action in footer, got:\n%s", joined)
	}
}

func TestQuestionViewCardRowsShareWidth(t *testing.T) {
	snap := QuestionSnapshot{
		Width:          108,
		Height:         34,
		Question:       "Which approach should we take?",
		Options:        []string{"Incremental", "Big bang"},
		QuestionIndex:  0,
		TotalQuestions: 3,
	}
	res := QuestionView(snap)
	if len(res.Rows) < 4 {
		t.Fatalf("rows = %d, want card rows", len(res.Rows))
	}
	for i, row := range res.Rows {
		if got := textview.Width(row); got >= 108 {
			t.Fatalf("row %d width = %d, expected < 108: %q", i, got, ansi.Strip(row))
		}
	}
}

func TestQuestionViewTinyHasNoBorderOverflow(t *testing.T) {
	snap := QuestionSnapshot{
		Width:       24,
		Height:      12,
		Question:    "Which one?",
		Options:     []string{"Alpha", "Beta"},
		WriteInMode: false,
	}
	res := QuestionView(snap)
	for i, row := range res.Rows {
		if got := textview.Width(row); got > 24 {
			t.Fatalf("tiny row %d width = %d > 24: %q", i, got, ansi.Strip(row))
		}
	}
}
