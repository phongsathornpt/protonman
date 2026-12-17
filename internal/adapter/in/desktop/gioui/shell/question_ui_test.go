//go:build desktop || desktop_gio

package shell

import (
	"image"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func multiQuestionRequest() desktopstate.QuestionRequest {
	return desktopstate.QuestionRequest{
		RequestID: "q-multi",
		SessionID: "s1",
		Questions: []desktopstate.QuestionItemState{
			{
				Question:    "Which rollout path should we take?",
				Options:     []string{"Incremental", "Big bang"},
				Recommended: "Incremental",
			},
			{
				Question: "Which checks are required?",
				Options:  []string{"Unit tests", "Race detector", "Manual QA"},
				Multiple: true,
			},
		},
	}
}

func TestQuestionInteractionStateBuildsPerQuestionAnswers(t *testing.T) {
	request := multiQuestionRequest()
	qs := newQuestionInteractionState(request)
	if !qs.itemAnswered(0, request.Questions[0]) {
		t.Fatal("recommended option was not preselected")
	}
	if qs.itemAnswered(1, request.Questions[1]) || qs.allAnswered(request.Questions) {
		t.Fatal("unanswered question reported as answered")
	}

	qs.selectOption(request.Questions[0], 0, "Big bang")
	if qs.items[0].selectedOptions["Incremental"] {
		t.Fatal("single-choice selection did not replace the previous option")
	}
	qs.selectOption(request.Questions[1], 1, "Unit tests")
	qs.selectOption(request.Questions[1], 1, "Race detector")
	qs.items[1].customAnswer.SetText("Also run the desktop suite")
	if !qs.allAnswered(request.Questions) || qs.answeredCount(request.Questions) != 2 {
		t.Fatalf("answered state wrong: all=%v count=%d", qs.allAnswered(request.Questions), qs.answeredCount(request.Questions))
	}

	response := qs.response(request.Questions)
	if response.Status != "answered" || response.Answer != "" || len(response.Answers) != 2 {
		t.Fatalf("multi response = %+v", response)
	}
	if response.Answers[0].Question != request.Questions[0].Question ||
		response.Answers[0].Answer != "Big bang" ||
		len(response.Answers[0].SelectedOptions) != 1 || response.Answers[0].SelectedOptions[0] != "Big bang" {
		t.Fatalf("first answer = %+v", response.Answers[0])
	}
	if response.Answers[1].Answer != "Unit tests, Race detector\nAlso run the desktop suite" ||
		len(response.Answers[1].SelectedOptions) != 2 {
		t.Fatalf("second answer = %+v", response.Answers[1])
	}
}

func TestQuestionInteractionStateSingleQuestionUsesLegacyFields(t *testing.T) {
	request := desktopstate.QuestionRequest{
		RequestID: "q-single",
		Questions: []desktopstate.QuestionItemState{
			{Question: "Which database?", Options: []string{"SQLite", "Postgres"}},
		},
	}
	qs := newQuestionInteractionState(request)
	if qs.allAnswered(request.Questions) {
		t.Fatal("empty single question reported answered")
	}
	qs.selectOption(request.Questions[0], 0, "SQLite")
	qs.items[0].customAnswer.SetText("Use WAL mode")
	response := qs.response(request.Questions)
	if response.Status != "answered" || response.Answer != "SQLite\nUse WAL mode" ||
		len(response.SelectedOptions) != 1 || response.SelectedOptions[0] != "SQLite" || len(response.Answers) != 0 {
		t.Fatalf("single response = %+v", response)
	}
}

func TestQuestionPanelWizardKeyboardNavigationAndSubmit(t *testing.T) {
	request := desktopstate.QuestionRequest{
		RequestID: "q-wizard",
		SessionID: "s1",
		Questions: []desktopstate.QuestionItemState{
			{Question: "First?", Options: []string{"Alpha", "Beta"}},
			{Question: "Second?", Options: []string{"One", "Two"}},
		},
	}
	resolved := make(chan desktopstate.QuestionResponse, 1)
	view := New(NewTheme("dark"), Bindings{
		ResolveQuestion: func(_ string, response desktopstate.QuestionResponse) { resolved <- response },
	})

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(760, 700)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	render := func() {
		ops.Reset()
		if dims := view.layoutQuestionPanel(gtx, desktopstate.State{}, request); dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("question panel dims = %v", dims.Size)
		}
	}
	queueKey := func(name key.Name) {
		router.Queue(key.Event{Name: name, State: key.Press})
		gtx.Source = router.Source()
	}

	render()
	qs := view.questionStates[request.RequestID]
	if qs == nil {
		t.Fatal("question interaction state was not created")
	}
	queueKey("1")
	render()
	if !qs.items[0].selectedOptions["Alpha"] {
		t.Fatal("digit shortcut did not select first option")
	}

	queueKey(key.NameReturn)
	render()
	if qs.activeQuestion != 1 {
		t.Fatalf("Enter did not advance to question 2: active=%d", qs.activeQuestion)
	}

	queueKey(key.NameLeftArrow)
	render()
	if qs.activeQuestion != 0 {
		t.Fatalf("Left arrow did not go back: active=%d", qs.activeQuestion)
	}
	queueKey(key.NameRightArrow)
	render()
	if qs.activeQuestion != 1 {
		t.Fatalf("Right arrow did not advance: active=%d", qs.activeQuestion)
	}

	queueKey("2")
	render()
	if !qs.items[1].selectedOptions["Two"] {
		t.Fatal("second question digit shortcut selected the wrong option")
	}
	queueKey(key.NameReturn)
	render()

	select {
	case response := <-resolved:
		if response.Status != "answered" || len(response.Answers) != 2 {
			t.Fatalf("resolved response = %+v", response)
		}
		if response.Answers[0].Answer != "Alpha" || response.Answers[1].Answer != "Two" {
			t.Fatalf("resolved answers = %+v", response.Answers)
		}
	case <-time.After(time.Second):
		t.Fatal("Enter on final question did not submit all answers")
	}
	if _, ok := view.questionStates[request.RequestID]; ok {
		t.Fatal("question state was not cleared after submit")
	}
}

func TestOrderedQuestionOptionsPlacesRecommendedFirst(t *testing.T) {
	question := desktopstate.QuestionItemState{
		Question:    "Pick one",
		Options:     []string{"Alpha", "Beta", "Gamma"},
		Recommended: "Gamma",
	}
	ordered := orderedQuestionOptions(question)
	if len(ordered) != 3 || ordered[0] != "Gamma" || ordered[1] != "Alpha" || ordered[2] != "Beta" {
		t.Fatalf("ordered options = %#v, want Gamma, Alpha, Beta", ordered)
	}
	qs := newQuestionInteractionState(desktopstate.QuestionRequest{Questions: []desktopstate.QuestionItemState{question}})
	qs.items[0].selectedOptions = map[string]bool{}
	if !qs.selectOptionByNumber(question, 0, 0) || !qs.items[0].selectedOptions["Gamma"] {
		t.Fatalf("number 1 should select the recommended first option: %#v", qs.items[0].selectedOptions)
	}
}

func TestQuestionPanelCollapseAndSkip(t *testing.T) {
	request := desktopstate.QuestionRequest{
		RequestID: "q-collapse",
		SessionID: "s1",
		Questions: []desktopstate.QuestionItemState{
			{Question: "Should we proceed?", Options: []string{"Yes", "No"}},
		},
	}
	resolved := make(chan desktopstate.QuestionResponse, 1)
	view := New(NewTheme("dark"), Bindings{
		ResolveQuestion: func(_ string, response desktopstate.QuestionResponse) { resolved <- response },
	})
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Constraints{Min: image.Pt(760, 0), Max: image.Pt(760, 700)},
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	render := func() {
		ops.Reset()
		if dims := view.layoutQuestionPanel(gtx, desktopstate.State{}, request); dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("question panel dims = %v", dims.Size)
		}
	}
	render()
	qs := view.questionStates[request.RequestID]
	if qs == nil {
		t.Fatal("question state was not created")
	}
	expandedHeight := view.layoutQuestionPanel(gtx, desktopstate.State{}, request).Size.Y

	qs.collapseButton.Click()
	render()
	if !qs.collapsed {
		t.Fatal("collapse button did not collapse the question card")
	}
	if collapsedHeight := view.layoutQuestionPanel(gtx, desktopstate.State{}, request).Size.Y; collapsedHeight >= expandedHeight {
		t.Fatalf("collapsed height = %d, want less than expanded height %d", collapsedHeight, expandedHeight)
	}

	qs.collapseButton.Click()
	render()
	if qs.collapsed {
		t.Fatal("collapse button did not expand the question card")
	}
	qs.skipButton.Click()
	render()
	select {
	case response := <-resolved:
		if response.Status != "declined" || response.Answer != "User skipped question" {
			t.Fatalf("skip response = %+v", response)
		}
	case <-time.After(time.Second):
		t.Fatal("Skip did not resolve the question")
	}
	if _, ok := view.questionStates[request.RequestID]; ok {
		t.Fatal("question state was not cleared after Skip")
	}
}

func TestQuestionPanelOtherRowDigitFocusesCustomAnswer(t *testing.T) {
	request := desktopstate.QuestionRequest{
		RequestID: "q-other",
		SessionID: "s1",
		Questions: []desktopstate.QuestionItemState{
			{Question: "Pick one", Options: []string{"Alpha", "Beta"}},
		},
	}
	view := New(NewTheme("dark"), Bindings{})
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(760, 700)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	render := func() {
		ops.Reset()
		view.layoutQuestionPanel(gtx, desktopstate.State{}, request)
		router.Frame(gtx.Ops)
		gtx.Source = router.Source()
	}
	render()
	qs := view.questionStates[request.RequestID]
	if qs == nil {
		t.Fatal("question state was not created")
	}
	router.Queue(key.Event{Name: "3", State: key.Press})
	render()
	render()
	if !gtx.Focused(&qs.items[0].customAnswer) {
		t.Fatal("pressing the Other row number did not focus the custom answer field")
	}
}

func TestComposerRemainsAvailableWhileQuestionOpen(t *testing.T) {
	workspace := t.TempDir()
	session := desktopstate.SessionState{
		ID:        "s1",
		AgentID:   controller.ProtonmanAgentID,
		Status:    desktopstate.TaskWaitingUser,
		Workspace: workspace,
	}
	snapshot := controller.Snapshot{
		Connection: controller.ConnectionConnected,
		State: desktopstate.State{
			ActiveSessionID: "s1",
			ActiveAgentID:   controller.ProtonmanAgentID,
			Sessions:        []desktopstate.SessionState{session},
			QuestionInbox: []desktopstate.QuestionRequest{{
				RequestID: "q1",
				SessionID: "s1",
				AgentID:   controller.ProtonmanAgentID,
				Questions: []desktopstate.QuestionItemState{{Question: "Proceed?"}},
			}},
		},
	}
	sh := New(NewTheme("dark"), Bindings{})
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Constraints{Max: image.Pt(760, 600)},
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	sh.layoutComposer(gtx, session, snapshot)
	if sh.conversationUI.Editor().ReadOnly {
		t.Fatal("composer should remain editable while a question is open")
	}

	noQuestion := snapshot
	noQuestion.State.QuestionInbox = nil
	busyShell := New(NewTheme("dark"), Bindings{})
	ops.Reset()
	gtx.Ops = &ops
	busyShell.layoutComposer(gtx, session, noQuestion)
	if !busyShell.conversationUI.Editor().ReadOnly {
		t.Fatal("composer should be read-only while a session is busy without an open question")
	}
}

func TestSubmitComposerClearsSupersededQuestionState(t *testing.T) {
	sh := New(NewTheme("dark"), Bindings{SendPrompt: func(controller.ExpandedPrompt) string { return "" }})
	sh.activeSessionID = "s1"
	sh.activeSessionAgentID = controller.ProtonmanAgentID
	sh.activeQuestionRequestID = "q-open"
	sh.questionStates["q-open"] = newQuestionInteractionState(desktopstate.QuestionRequest{
		RequestID: "q-open",
		Questions: []desktopstate.QuestionItemState{{Question: "Proceed?"}},
	})
	sh.setComposerText("new direction")
	sh.submitComposer("new direction")
	if sh.activeQuestionRequestID != "" {
		t.Fatalf("active question id = %q, want cleared", sh.activeQuestionRequestID)
	}
	if _, ok := sh.questionStates["q-open"]; ok {
		t.Fatal("superseded question interaction state was retained")
	}
}
