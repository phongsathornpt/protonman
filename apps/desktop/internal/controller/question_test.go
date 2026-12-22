//go:build desktop_wails

package controller

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func TestQuestionRequestRoundTrip(t *testing.T) {
	controller := newTestController()
	controller.state.Sessions = []desktopstate.SessionState{{ID: "session-1", Status: desktopstate.TaskRunning}}
	controller.state.ActiveSessionID = "session-1"

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	params := questionParams{
		SessionID: "session-1",
		Question:  "Which framework should we use?",
		Options:   []string{"Wails", "Bubble Tea"},
	}
	encodedParams, _ := json.Marshal(params)
	request := acpclient.Request{
		ID:     json.RawMessage(`"question-1"`),
		Method: requestQuestionMethod,
		Params: encodedParams,
	}

	result := make(chan any, 1)
	errs := make(chan error, 1)
	go func() {
		value, err := controller.handleQuestionRequestFrom(nil, ctx, request)
		result <- value
		errs <- err
	}()

	deadline := time.Now().Add(time.Second)
	for {
		controller.mu.RLock()
		ready := len(controller.state.QuestionInbox) == 1
		controller.mu.RUnlock()
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("question request was not projected into inbox")
		}
		time.Sleep(time.Millisecond)
	}

	controller.mu.RLock()
	if controller.state.Sessions[0].Status != desktopstate.TaskWaitingUser {
		t.Fatalf("session status = %q, want waiting_user", controller.state.Sessions[0].Status)
	}
	if controller.state.QuestionInbox[0].Questions[0].Question != "Which framework should we use?" {
		t.Fatalf("question text = %q", controller.state.QuestionInbox[0].Questions[0].Question)
	}
	reqID := controller.state.QuestionInbox[0].RequestID
	controller.mu.RUnlock()

	controller.ResolveQuestion(reqID, desktopstate.QuestionResponse{
		Status:          "answered",
		Answer:          "Wails",
		SelectedOptions: []string{"Wails"},
	})

	select {
	case err := <-errs:
		if err != nil {
			t.Fatalf("question handler error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("question handler did not return")
	}

	value := <-result
	resp, ok := value.(desktopstate.QuestionResponse)
	if !ok || resp.Status != "answered" || resp.Answer != "Wails" {
		t.Fatalf("unexpected question response: %#v", value)
	}

	if len(controller.state.QuestionInbox) != 0 {
		t.Fatalf("question inbox was not cleared: %#v", controller.state.QuestionInbox)
	}
	if got := controller.state.Sessions[0].Status; got != desktopstate.TaskRunning {
		t.Fatalf("session status = %q, want running", got)
	}
	if len(controller.state.Sessions[0].Timeline) == 0 {
		t.Fatal("expected audit timeline item after question resolved, got none")
	}
	if controller.state.Sessions[0].Timeline[0].Kind != desktopstate.TimelinePermission {
		t.Fatalf("expected TimelinePermission, got %v", controller.state.Sessions[0].Timeline[0].Kind)
	}
}

func TestQuestionRequestCancellation(t *testing.T) {
	controller := newTestController()
	controller.state.Sessions = []desktopstate.SessionState{{ID: "session-2", Status: desktopstate.TaskRunning}}
	controller.state.ActiveSessionID = "session-2"

	ctx, cancel := context.WithCancel(context.Background())

	params := questionParams{
		SessionID: "session-2",
		Question:  "Should we proceed?",
		Options:   []string{"Yes", "No"},
	}
	encodedParams, _ := json.Marshal(params)
	request := acpclient.Request{
		ID:     json.RawMessage(`"question-2"`),
		Method: requestQuestionMethod,
		Params: encodedParams,
	}

	result := make(chan any, 1)
	errs := make(chan error, 1)
	go func() {
		value, err := controller.handleQuestionRequestFrom(nil, ctx, request)
		result <- value
		errs <- err
	}()

	deadline := time.Now().Add(time.Second)
	for {
		controller.mu.RLock()
		ready := len(controller.state.QuestionInbox) == 1
		controller.mu.RUnlock()
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("question request was not projected into inbox")
		}
		time.Sleep(time.Millisecond)
	}

	// Cancel context
	cancel()

	select {
	case err := <-errs:
		if err != nil {
			t.Fatalf("question handler returned error on cancel: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("question handler did not unblock on context cancellation")
	}

	value := <-result
	resp, ok := value.(desktopstate.QuestionResponse)
	if !ok || resp.Status != "declined" {
		t.Fatalf("expected declined status on cancellation, got: %#v", value)
	}
}

func TestElicitationRequestRoundTrip(t *testing.T) {
	controller := newTestController()
	controller.state.Sessions = []desktopstate.SessionState{{ID: "session-el-1", Status: desktopstate.TaskRunning}}
	controller.state.ActiveSessionID = "session-el-1"

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	params := map[string]any{
		"sessionId": "session-el-1",
		"message":   "Database configuration",
		"mode":      "form",
		"requestedSchema": map[string]any{
			"type":  "object",
			"title": "Select database",
			"properties": map[string]any{
				"q1": map[string]any{
					"type":        "string",
					"title":       "Database engine",
					"description": "Choose engine",
					"enum":        []string{"PostgreSQL", "SQLite"},
				},
			},
			"required": []string{"q1"},
		},
	}
	encodedParams, _ := json.Marshal(params)
	request := acpclient.Request{
		ID:     json.RawMessage(`"elicitation-1"`),
		Method: methodElicitationCreate,
		Params: encodedParams,
	}

	result := make(chan any, 1)
	errs := make(chan error, 1)
	go func() {
		value, err := controller.handleElicitationRequestFrom(nil, ctx, request)
		result <- value
		errs <- err
	}()

	deadline := time.Now().Add(time.Second)
	for {
		controller.mu.RLock()
		ready := len(controller.state.QuestionInbox) == 1
		controller.mu.RUnlock()
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("elicitation request was not projected into inbox")
		}
		time.Sleep(time.Millisecond)
	}

	controller.mu.RLock()
	if controller.state.QuestionInbox[0].Questions[0].Question != "Database engine" {
		t.Fatalf("question text = %q, want Database engine", controller.state.QuestionInbox[0].Questions[0].Question)
	}
	reqID := controller.state.QuestionInbox[0].RequestID
	controller.mu.RUnlock()

	controller.ResolveQuestion(reqID, desktopstate.QuestionResponse{
		Status:          "answered",
		Answer:          "SQLite",
		SelectedOptions: []string{"SQLite"},
	})

	select {
	case err := <-errs:
		if err != nil {
			t.Fatalf("elicitation handler error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("elicitation handler did not return")
	}

	value := <-result
	respMap, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("unexpected elicitation response type: %T", value)
	}
	if respMap["action"] != "accept" {
		t.Fatalf("expected action accept, got: %v", respMap["action"])
	}
	content, ok := respMap["content"].(map[string]any)
	if !ok || content["q1"] != "SQLite" {
		t.Fatalf("unexpected content: %v", respMap["content"])
	}
}

func TestQuestionRequestMultiAnswerAuditSummary(t *testing.T) {
	controller := newTestController()
	controller.state.Sessions = []desktopstate.SessionState{{ID: "session-multi", Status: desktopstate.TaskRunning}}
	controller.state.ActiveSessionID = "session-multi"

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	params := questionParams{
		SessionID: "session-multi",
		Questions: []desktopstate.QuestionItemState{
			{Question: "First?", Options: []string{"A", "B"}},
			{Question: "Second?", Options: []string{"X", "Y"}},
		},
	}
	encoded, _ := json.Marshal(params)
	request := acpclient.Request{
		ID:     json.RawMessage(`"question-multi"`),
		Method: requestQuestionMethod,
		Params: encoded,
	}
	result := make(chan any, 1)
	errs := make(chan error, 1)
	go func() {
		value, err := controller.handleQuestionRequestFrom(nil, ctx, request)
		result <- value
		errs <- err
	}()

	deadline := time.Now().Add(time.Second)
	for {
		controller.mu.RLock()
		ready := len(controller.state.QuestionInbox) == 1
		controller.mu.RUnlock()
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("multi question request was not projected into inbox")
		}
		time.Sleep(time.Millisecond)
	}
	controller.mu.RLock()
	reqID := controller.state.QuestionInbox[0].RequestID
	controller.mu.RUnlock()

	controller.ResolveQuestion(reqID, desktopstate.QuestionResponse{
		Status: "answered",
		Answers: []desktopstate.QuestionAnswerItem{
			{Question: "First?", Answer: "A", SelectedOptions: []string{"A"}},
			{Question: "Second?", Answer: "Y", SelectedOptions: []string{"Y"}},
		},
	})
	select {
	case err := <-errs:
		if err != nil {
			t.Fatalf("multi question handler error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("multi question handler did not return")
	}
	value := <-result
	resp, ok := value.(desktopstate.QuestionResponse)
	if !ok || resp.Status != "answered" || len(resp.Answers) != 2 {
		t.Fatalf("unexpected multi response: %#v", value)
	}
	controller.mu.RLock()
	timeline := append([]desktopstate.TimelineItem(nil), controller.state.Sessions[0].Timeline...)
	controller.mu.RUnlock()
	if len(timeline) == 0 || timeline[0].Title != "Answered 2 questions" {
		t.Fatalf("multi question audit timeline = %+v", timeline)
	}
}

func TestCancelPendingQuestionForNewMessage(t *testing.T) {
	controller := newTestController()
	controller.state.Sessions = []desktopstate.SessionState{{
		ID: "session-1", AgentID: ProtonmanAgentID, Status: desktopstate.TaskWaitingUser,
	}}
	controller.state.ActiveSessionID = "session-1"
	controller.state.ActiveAgentID = ProtonmanAgentID
	waiter := make(chan desktopstate.QuestionResponse, 1)
	controller.questionWait = map[string]chan desktopstate.QuestionResponse{"question-key": waiter}
	controller.state.QuestionInbox = []desktopstate.QuestionRequest{{
		RequestID: "question-key", SessionID: "session-1", AgentID: ProtonmanAgentID,
	}}

	controller.mu.Lock()
	cancelled := controller.cancelPendingQuestionsForNewMessageLocked("session-1", ProtonmanAgentID, "User sent a new message")
	controller.mu.Unlock()
	if !cancelled {
		t.Fatal("pending question was not cancelled by the new message")
	}
	select {
	case response := <-waiter:
		if response.Status != "declined" || response.Answer != "User sent a new message" {
			t.Fatalf("cancelled question response = %+v", response)
		}
	default:
		t.Fatal("pending question waiter did not receive the decline")
	}
}

func TestElicitationMultiAnswerMatchesByQuestionOutOfOrder(t *testing.T) {
	ctrl := newTestController()
	ctrl.state.Sessions = []desktopstate.SessionState{{ID: "session-el-multi", Status: desktopstate.TaskRunning}}
	ctrl.state.ActiveSessionID = "session-el-multi"

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	params := map[string]any{
		"sessionId": "session-el-multi",
		"message":   "Configure",
		"mode":      "form",
		"requestedSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"first":  map[string]any{"type": "string", "title": "First question"},
				"second": map[string]any{"type": "string", "title": "Second question"},
				"third":  map[string]any{"type": "string", "title": "Third question"},
			},
			"required": []string{"first", "second", "third"},
		},
	}
	encoded, _ := json.Marshal(params)
	request := acpclient.Request{
		ID:     json.RawMessage(`"elicitation-multi"`),
		Method: methodElicitationCreate,
		Params: encoded,
	}
	result := make(chan any, 1)
	errs := make(chan error, 1)
	go func() {
		value, err := ctrl.handleElicitationRequestFrom(nil, ctx, request)
		result <- value
		errs <- err
	}()

	deadline := time.Now().Add(time.Second)
	for {
		ctrl.mu.RLock()
		ready := len(ctrl.state.QuestionInbox) == 1
		ctrl.mu.RUnlock()
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("multi elicitation request was not projected into inbox")
		}
		time.Sleep(time.Millisecond)
	}
	ctrl.mu.RLock()
	reqID := ctrl.state.QuestionInbox[0].RequestID
	ctrl.mu.RUnlock()

	ctrl.ResolveQuestion(reqID, desktopstate.QuestionResponse{
		Status: "answered",
		Answers: []desktopstate.QuestionAnswerItem{
			{Question: "Second question", Answer: "two"},
			{Question: "First question", Answer: "one"},
		},
	})
	select {
	case err := <-errs:
		if err != nil {
			t.Fatalf("multi elicitation handler error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("multi elicitation handler did not return")
	}
	content := (<-result).(map[string]any)["content"].(map[string]any)
	if content["first"] != "one" || content["second"] != "two" || content["third"] != "" {
		t.Fatalf("out-of-order elicitation content = %#v, want first=one second=two third=\"\"", content)
	}
}
