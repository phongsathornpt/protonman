package question

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	panecommon "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/pane/common"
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
	if !strings.Contains(res.Rows[0], "╭") || !strings.Contains(res.Rows[len(res.Rows)-1], "╰") {
		t.Fatalf("expected rounded card border, got:\n%s", joined)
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
	if !strings.Contains(joined, "[3] Other (write your answer): Custom_") {
		t.Fatalf("expected inline Other input row, got:\n%s", joined)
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
	want := ansi.StringWidth(res.Rows[0])
	if want >= 108 {
		t.Fatalf("card row width = %d, expected inset within terminal", want)
	}
	for i, row := range res.Rows {
		if got := ansi.StringWidth(row); got != want {
			t.Fatalf("row %d width = %d, want %d: %q", i, got, want, ansi.Strip(row))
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
		if got := ansi.StringWidth(row); got > 24 {
			t.Fatalf("tiny row %d width = %d > 24: %q", i, got, ansi.Strip(row))
		}
	}
}
