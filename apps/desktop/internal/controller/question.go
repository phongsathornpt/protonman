//go:build desktop_wails

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

const (
	requestQuestionMethod       = "_protonman/session/request_question"
	legacyRequestQuestionMethod = "session/request_question"
	methodElicitationCreate     = "elicitation/create"
)

type questionParams struct {
	SessionID   string                           `json:"sessionId"`
	Question    string                           `json:"question,omitempty"`
	Options     []string                         `json:"options,omitempty"`
	Multiple    bool                             `json:"multiple,omitempty"`
	Recommended string                           `json:"recommended,omitempty"`
	Questions   []desktopstate.QuestionItemState `json:"questions,omitempty"`
}

type elicitationProperty struct {
	Type        string   `json:"type"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Default     any      `json:"default"`
	Enum        []string `json:"enum"`
	Items       *struct {
		Type string   `json:"type"`
		Enum []string `json:"enum"`
	} `json:"items"`
}

type elicitationParams struct {
	Message         string `json:"message"`
	Mode            string `json:"mode"`
	SessionID       string `json:"sessionId"`
	RequestID       string `json:"requestId"`
	ElicitationID   string `json:"elicitationId"`
	URL             string `json:"url"`
	RequestedSchema struct {
		Title       string                         `json:"title"`
		Description string                         `json:"description"`
		Properties  map[string]elicitationProperty `json:"properties"`
		Required    []string                       `json:"required"`
	} `json:"requestedSchema"`
}

type pendingElicitation struct {
	sessionID string
	agentID   string
	itemID    string
}

func (c *controller) handleQuestionRequestFrom(source *acpclient.Client, ctx context.Context, request acpclient.Request) (any, error) {
	agentID := ProtonmanAgentID
	if request.Method != requestQuestionMethod && request.Method != legacyRequestQuestionMethod {
		return nil, fmt.Errorf("%w: %s", acpclient.ErrMethodNotHandled, request.Method)
	}
	var params questionParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, fmt.Errorf("decode question request: %w", err)
	}
	if strings.TrimSpace(params.SessionID) == "" {
		return nil, errors.New("question request must include a session ID")
	}

	questions := params.Questions
	if len(questions) == 0 && strings.TrimSpace(params.Question) != "" {
		questions = []desktopstate.QuestionItemState{
			{
				Question:    params.Question,
				Options:     params.Options,
				Multiple:    params.Multiple,
				Recommended: params.Recommended,
			},
		}
	}
	if len(questions) == 0 {
		return nil, errors.New("question request must contain at least one question")
	}

	return c.promptQuestionsInternal(agentID, source, ctx, string(request.ID), params.SessionID, questions)
}

func (c *controller) handleElicitationRequestFrom(source *acpclient.Client, ctx context.Context, request acpclient.Request) (any, error) {
	agentID := ProtonmanAgentID
	if request.Method != methodElicitationCreate {
		return nil, fmt.Errorf("%w: %s", acpclient.ErrMethodNotHandled, request.Method)
	}
	var params elicitationParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, fmt.Errorf("decode elicitation request: %w", err)
	}
	if strings.EqualFold(strings.TrimSpace(params.Mode), "url") {
		elicitationID := strings.TrimSpace(params.ElicitationID)
		targetURL := strings.TrimSpace(params.URL)
		if elicitationID == "" || targetURL == "" {
			return nil, errors.New("URL elicitation must include elicitationId and url")
		}
		parsed, err := url.ParseRequestURI(targetURL)
		if err != nil || parsed.Host == "" || (strings.ToLower(parsed.Scheme) != "http" && strings.ToLower(parsed.Scheme) != "https") {
			return nil, errors.New("URL elicitation must include a valid http or https URL")
		}
		sessionID := strings.TrimSpace(params.SessionID)
		if sessionID != "" {
			c.mu.Lock()
			agentID := ProtonmanAgentID
			if source != nil {
				currentAgentID := c.agentIDForClientLocked(source)
				if currentAgentID == "" {
					c.mu.Unlock()
					return nil, errors.New("ACP client changed before elicitation request")
				}
				agentID = currentAgentID
			}
			session, ok := SessionByID(c.state, sessionID, agentID)
			if !ok {
				c.mu.Unlock()
				return nil, errors.New("URL elicitation references an unknown session")
			}
			agentID = session.AgentID
			if agentID == "" {
				agentID = ProtonmanAgentID
			}
			itemID := "elicitation-" + elicitationID
			text := strings.TrimSpace(params.Message)
			if text != "" {
				text += "\n"
			}
			text += targetURL
			desktopstate.Apply(&c.state, desktopstate.Event{
				Kind:      desktopstate.EventTimelineUpserted,
				AgentID:   agentID,
				SessionID: sessionID,
				Item: desktopstate.TimelineItem{
					Kind:   desktopstate.TimelineStatus,
					ID:     itemID,
					Title:  "Action required",
					Text:   text,
					Status: "pending",
				},
			})
			if c.pendingElicitations == nil {
				c.pendingElicitations = make(map[string]pendingElicitation)
			}
			c.pendingElicitations[elicitationID] = pendingElicitation{sessionID: sessionID, agentID: agentID, itemID: itemID}
			c.revision++
			c.mu.Unlock()
			c.notify()
		}
		return map[string]any{"action": "accept"}, nil
	}
	if strings.TrimSpace(params.SessionID) == "" {
		return nil, errors.New("elicitation request must include a session ID")
	}

	keys := make([]string, 0, len(params.RequestedSchema.Properties))
	for _, reqKey := range params.RequestedSchema.Required {
		if _, ok := params.RequestedSchema.Properties[reqKey]; ok {
			keys = append(keys, reqKey)
		}
	}
	var remaining []string
	for k := range params.RequestedSchema.Properties {
		found := false
		for _, reqKey := range keys {
			if reqKey == k {
				found = true
				break
			}
		}
		if !found {
			remaining = append(remaining, k)
		}
	}
	sort.Strings(remaining)
	keys = append(keys, remaining...)

	if len(keys) == 0 {
		return nil, errors.New("elicitation requestedSchema must define at least one property")
	}

	questions := make([]desktopstate.QuestionItemState, 0, len(keys))
	properties := make([]elicitationProperty, 0, len(keys))
	for _, key := range keys {
		prop := params.RequestedSchema.Properties[key]
		properties = append(properties, prop)
		title := strings.TrimSpace(prop.Title)
		if title == "" {
			title = strings.TrimSpace(prop.Description)
		}
		if title == "" {
			title = key
		}
		isMulti := prop.Type == "array"
		opts := prop.Enum
		if isMulti && prop.Items != nil && len(prop.Items.Enum) > 0 {
			opts = prop.Items.Enum
		}
		recommended := ""
		if prop.Default != nil {
			switch d := prop.Default.(type) {
			case string:
				recommended = d
			case []any:
				if len(d) > 0 {
					recommended = fmt.Sprint(d[0])
				}
			}
		}
		questions = append(questions, desktopstate.QuestionItemState{
			Question:    title,
			Options:     opts,
			Multiple:    isMulti,
			Recommended: recommended,
		})
	}

	resp, err := c.promptQuestionsInternal(agentID, source, ctx, string(request.ID), params.SessionID, questions)
	if err != nil {
		return nil, err
	}
	if resp.Status != "answered" {
		return map[string]any{"action": "decline"}, nil
	}

	content := make(map[string]any, len(keys))
	if len(keys) == 1 {
		key := keys[0]
		prop := properties[0]
		if questions[0].Multiple {
			values := resp.SelectedOptions
			if len(values) == 0 && resp.Answer != "" {
				values = []string{resp.Answer}
			}
			if values == nil {
				values = []string{}
			}
			content[key] = coerceElicitationList(values, prop)
		} else {
			content[key] = coerceElicitationValue(resp.Answer, prop)
		}
	} else {
		for i, key := range keys {
			q := questions[i]
			prop := properties[i]
			var ans *desktopstate.QuestionAnswerItem
			for j := range resp.Answers {
				if resp.Answers[j].Question == q.Question {
					ans = &resp.Answers[j]
					break
				}
			}
			if ans == nil && i < len(resp.Answers) && strings.TrimSpace(resp.Answers[i].Question) == "" {
				ans = &resp.Answers[i]
			}
			if q.Multiple {
				values := []string{}
				if ans != nil && len(ans.SelectedOptions) > 0 {
					values = ans.SelectedOptions
				} else if ans != nil && ans.Answer != "" {
					values = []string{ans.Answer}
				}
				content[key] = coerceElicitationList(values, prop)
			} else if ans != nil {
				content[key] = coerceElicitationValue(ans.Answer, prop)
			} else {
				content[key] = coerceElicitationValue("", prop)
			}
		}
	}

	return map[string]any{
		"action":  "accept",
		"content": content,
	}, nil
}

func (c *controller) promptQuestionsInternal(agentID string, source *acpclient.Client, ctx context.Context, requestID, sessionID string, questions []desktopstate.QuestionItemState) (desktopstate.QuestionResponse, error) {
	if strings.TrimSpace(requestID) == "" {
		return desktopstate.QuestionResponse{}, errors.New("question request must include an ID")
	}

	item := desktopstate.QuestionRequest{
		RequestID: requestID,
		SessionID: sessionID,
		Questions: questions,
	}

	waiter := make(chan desktopstate.QuestionResponse, 1)
	c.mu.Lock()
	if source != nil {
		currentAgentID := c.agentIDForClientLocked(source)
		if currentAgentID == "" {
			c.mu.Unlock()
			return desktopstate.QuestionResponse{}, errors.New("ACP client changed before question request")
		}
		agentID = currentAgentID
	}
	item.AgentID = agentID
	item.RequestID = SessionRefStorageKey(desktopstate.SessionRef{AgentID: agentID, SessionID: item.RequestID})
	session, sessionExists := SessionByID(c.state, sessionID, agentID)
	if !sessionExists {
		c.mu.Unlock()
		return desktopstate.QuestionResponse{}, errors.New("question request references an unknown session")
	}
	if session.AgentID != "" && session.AgentID != agentID {
		c.mu.Unlock()
		return desktopstate.QuestionResponse{}, errors.New("question request agent does not own the session")
	}
	if c.questionWait == nil {
		c.questionWait = make(map[string]chan desktopstate.QuestionResponse)
	}
	if _, exists := c.questionWait[item.RequestID]; exists {
		c.mu.Unlock()
		return desktopstate.QuestionResponse{}, errors.New("duplicate question request ID")
	}
	c.questionWait[item.RequestID] = waiter
	desktopstate.Apply(&c.state, desktopstate.Event{
		Kind:      desktopstate.EventQuestionRequested,
		AgentID:   session.AgentID,
		SessionID: sessionID,
		Question:  item,
	})
	c.status = "Question · " + SessionTitle(c.state, sessionID)
	c.revision++
	c.mu.Unlock()
	c.notify()

	select {
	case <-ctx.Done():
		c.finishQuestion(item.RequestID, sessionID, waiter, desktopstate.QuestionResponse{Status: "declined", Answer: "cancelled"}, item)
		return desktopstate.QuestionResponse{Status: "declined", Answer: "cancelled"}, nil
	case resp := <-waiter:
		c.finishQuestion(item.RequestID, sessionID, waiter, resp, item)
		return resp, nil
	}
}

func (c *controller) ResolveQuestion(requestID string, response desktopstate.QuestionResponse) {
	c.mu.Lock()
	waiter := c.questionWait[requestID]
	if waiter == nil {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	select {
	case waiter <- response:
	default:
	}
}

func (c *controller) finishQuestion(requestID, sessionID string, waiter chan desktopstate.QuestionResponse, resp desktopstate.QuestionResponse, question desktopstate.QuestionRequest) {
	c.mu.Lock()
	if c.questionWait[requestID] != waiter {
		c.mu.Unlock()
		return
	}
	delete(c.questionWait, requestID)
	resolveAgent := question.AgentID
	if sess, ok := SessionByID(c.state, sessionID, question.AgentID); ok {
		resolveAgent = sess.AgentID
	}
	desktopstate.Apply(&c.state, desktopstate.Event{
		Kind:      desktopstate.EventQuestionResolved,
		AgentID:   resolveAgent,
		SessionID: sessionID,
		RequestID: requestID,
	})

	var answerSummary string
	switch {
	case resp.Status != "answered":
		answerSummary = "Declined question"
	case strings.TrimSpace(resp.Answer) != "":
		answerSummary = "Answered: " + resp.Answer
	case len(resp.Answers) == 1:
		answerSummary = "Answered: " + resp.Answers[0].Answer
	case len(resp.Answers) > 1:
		answerSummary = fmt.Sprintf("Answered %d questions", len(resp.Answers))
	default:
		answerSummary = "Answered"
	}
	qTitle := "Question"
	if len(question.Questions) > 0 && question.Questions[0].Question != "" {
		qTitle = question.Questions[0].Question
	}
	auditItem := desktopstate.TimelineItem{
		ID:     fmt.Sprintf("question-audit-%s", requestID),
		Kind:   desktopstate.TimelinePermission,
		Title:  answerSummary,
		Text:   qTitle,
		Status: resp.Status,
	}
	desktopstate.Apply(&c.state, desktopstate.Event{
		Kind:      desktopstate.EventTimelineAppended,
		AgentID:   resolveAgent,
		SessionID: sessionID,
		Item:      auditItem,
	})

	agentID := ""
	if session, ok := SessionByID(c.state, sessionID, question.AgentID); ok {
		agentID = session.AgentID
	}
	if agentID == "" {
		agentID = ProtonmanAgentID
	}
	if c.status == "Question · "+SessionTitle(c.state, sessionID) {
		c.status = "Connected"
	}
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func coerceElicitationList(values []string, prop elicitationProperty) []any {
	out := make([]any, 0, len(values))
	itemProp := prop
	if prop.Items != nil {
		itemProp.Type = prop.Items.Type
		itemProp.Enum = prop.Items.Enum
	} else if prop.Type == "array" {
		itemProp.Type = "string"
	}
	for _, value := range values {
		out = append(out, coerceElicitationValue(value, itemProp))
	}
	return out
}

func coerceElicitationValue(value string, prop elicitationProperty) any {
	trimmed := strings.TrimSpace(value)
	switch strings.ToLower(strings.TrimSpace(prop.Type)) {
	case "boolean":
		lower := strings.ToLower(trimmed)
		switch lower {
		case "true", "yes", "1", "on":
			return true
		case "false", "no", "0", "off", "":
			return false
		default:
			parsed, err := strconv.ParseBool(lower)
			if err == nil {
				return parsed
			}
			return false
		}
	case "integer":
		if parsed, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
			return parsed
		}
		if parsed, err := strconv.ParseFloat(trimmed, 64); err == nil {
			return int64(parsed)
		}
		return int64(0)
	case "number":
		if parsed, err := strconv.ParseFloat(trimmed, 64); err == nil {
			return parsed
		}
		return float64(0)
	default:
		return value
	}
}

func (c *controller) handleElicitationCompleteNotificationFrom(source *acpclient.Client, params json.RawMessage) {
	if source != nil && !c.currentClientIs(source) {
		return
	}
	var payload struct {
		ElicitationID string `json:"elicitationId"`
	}
	if json.Unmarshal(params, &payload) != nil {
		return
	}
	elicitationID := strings.TrimSpace(payload.ElicitationID)
	if elicitationID == "" {
		return
	}
	c.mu.Lock()
	record, ok := c.pendingElicitations[elicitationID]
	if ok {
		delete(c.pendingElicitations, elicitationID)
		if session := desktopstateSessionPointer(&c.state, record.sessionID, record.agentID); session != nil {
			for i := range session.Timeline {
				if session.Timeline[i].ID == record.itemID {
					session.Timeline[i].Status = "completed"
					session.Timeline[i].Title = "Action completed"
					session.Timeline[i].Rev = c.nextItemRev()
					break
				}
			}
			c.revision++
		}
	}
	c.mu.Unlock()
	if ok {
		c.notify()
	}
}
