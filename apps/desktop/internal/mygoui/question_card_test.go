//go:build desktop_mygo

package mygoui

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func TestMultiStepQuestionPreservesLabelsOtherTextAndPerRequestCollapse(t *testing.T) {
	fc := newFakeController(t.TempDir())
	fc.snap.State.QuestionInbox = []desktopstate.QuestionRequest{
		{
			RequestID: "q-multi",
			SessionID: "sess-1",
			AgentID:   controller.ProtonmanAgentID,
			Questions: []desktopstate.QuestionItemState{
				{Question: "Pick language", Options: []string{"Go", "Rust"}},
				{Question: "Pick runtime", Options: []string{"Local", "Docker"}},
			},
		},
	}
	st := newAppStore(fc, "mocha", nil)
	st.activeView.Set("session")
	st.syncNow()

	tt := ui.NewTester(func() { renderRequests(st) }, 900, 360)
	tt.Frame()

	// Persist Other text across ui.Dynamic rebuilds.
	st.mu.Lock()
	otherSig := st.questionDrafts["q-multi"].OtherText
	st.mu.Unlock()
	otherSig.Set("custom draft")
	st.syncNow()
	tt.Frame()
	if got := otherSig.Peek(); got != "custom draft" {
		t.Fatalf("expected Other text preserved across rebuild, got %q", got)
	}

	// Collapse q-multi; next question must stay expanded.
	st.mu.Lock()
	st.questionDrafts["q-multi"].Collapsed = true
	st.mu.Unlock()
	st.syncNow()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "Expand question"); !ok {
		t.Fatal("expected collapsed q-multi to show Expand question")
	}

	// Uncollapse and complete both steps; each answer must carry its own question label.
	st.mu.Lock()
	st.questionDrafts["q-multi"].Collapsed = false
	st.mu.Unlock()
	st.syncNow()
	tt.Frame()
	tt.Click("Go")
	tt.Frame()
	tt.Click("Docker")
	tt.Frame()

	fc.mu.Lock()
	resolved := append([]desktopstate.QuestionResponse(nil), fc.resolvedQuestions...)
	fc.mu.Unlock()
	if len(resolved) != 1 || len(resolved[0].Answers) != 2 {
		t.Fatalf("expected 1 resolved response with 2 answers, got %#v", resolved)
	}
	if resolved[0].Answers[0].Question != "Pick language" || resolved[0].Answers[0].Answer != "Go" {
		t.Fatalf("step 0 mismatch: %#v", resolved[0].Answers[0])
	}
	if resolved[0].Answers[1].Question != "Pick runtime" || resolved[0].Answers[1].Answer != "Docker" {
		t.Fatalf("step 1 mismatch: %#v", resolved[0].Answers[1])
	}

	// A new question starts expanded rather than inheriting prior collapse.
	fc.mu.Lock()
	fc.snap.State.QuestionInbox = []desktopstate.QuestionRequest{
		{
			RequestID: "q-next",
			SessionID: "sess-1",
			AgentID:   controller.ProtonmanAgentID,
			Questions: []desktopstate.QuestionItemState{{Question: "Continue?", Options: []string{"Yes"}}},
		},
	}
	fc.mu.Unlock()
	st.syncNow()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "Collapse question"); !ok {
		t.Fatal("expected next question to start expanded")
	}
}
