package codexbridge

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
)

func (a *Adapter) onCodexRequest(ctx context.Context, req acpclient.Request) (any, error) {
	a.mu.Lock()
	handler := a.handler
	a.mu.Unlock()
	if handler == nil {
		return failClosedResponse(req.Method, true), nil
	}
	switch req.Method {
	case "item/commandExecution/requestApproval", "execCommandApproval":
		return a.forwardApproval(ctx, handler, req, "Run command", "bash", "high")
	case "item/fileChange/requestApproval", "applyPatchApproval":
		return a.forwardApproval(ctx, handler, req, "Edit files", "edit", "medium")
	case "item/tool/requestUserInput":
		return a.forwardUserInput(ctx, handler, req)
	case "mcpServer/elicitation/request":
		return a.forwardElicitation(ctx, handler, req)
	default:
		return nil, acpclient.ErrMethodNotHandled
	}
}

func (a *Adapter) forwardApproval(
	ctx context.Context,
	handler acpclient.RequestHandler,
	req acpclient.Request,
	defaultTitle string,
	toolName string,
	risk string,
) (any, error) {
	var p struct {
		ThreadID string `json:"threadId"`
		ItemID   string `json:"itemId"`
		Command  string `json:"command"`
		Reason   string `json:"reason"`
		Cwd      string `json:"cwd"`
	}
	if err := json.Unmarshal(req.Params, &p); err != nil || strings.TrimSpace(p.ThreadID) == "" {
		return map[string]any{"decision": "decline"}, nil
	}
	title := defaultTitle
	if strings.TrimSpace(p.Reason) != "" {
		title = strings.TrimSpace(p.Reason)
	}
	toolCall := map[string]any{
		"toolCallId": p.ItemID,
		"title":      title,
		"name":       toolName,
		"risk":       risk,
		"rawInput": map[string]any{
			"command": p.Command,
			"cwd":     p.Cwd,
			"reason":  p.Reason,
		},
	}
	if p.Command != "" {
		toolCall["command"] = p.Command
	}
	acpParams, err := json.Marshal(map[string]any{
		"sessionId": p.ThreadID,
		"toolCall":  toolCall,
		"options": []map[string]any{
			{"optionId": "allow_once", "name": "Allow once", "kind": "allow_once"},
			{"optionId": "allow_always", "name": "Allow for session", "kind": "allow_always"},
			{"optionId": "reject_once", "name": "Decline", "kind": "reject_once"},
		},
	})
	if err != nil {
		return map[string]any{"decision": "decline"}, nil
	}
	res, err := handler(ctx, acpclient.Request{
		ID:     req.ID,
		Method: "session/request_permission",
		Params: acpParams,
	})
	if err != nil {
		if ctx.Err() != nil {
			return map[string]any{"decision": "cancel"}, nil
		}
		return map[string]any{"decision": "decline"}, nil
	}
	return map[string]any{"decision": mapApprovalDecision(res)}, nil
}

func mapApprovalDecision(res any) string {
	var parsed struct {
		Outcome struct {
			Outcome  string `json:"outcome"`
			OptionID string `json:"optionId"`
		} `json:"outcome"`
	}
	if err := remarshal(res, &parsed); err != nil {
		return "decline"
	}
	if strings.EqualFold(parsed.Outcome.Outcome, "cancelled") {
		return "cancel"
	}
	switch strings.ToLower(strings.TrimSpace(parsed.Outcome.OptionID)) {
	case "allow_once":
		return "accept"
	case "allow_always":
		return "acceptForSession"
	case "reject_once":
		return "decline"
	default:
		return "decline"
	}
}

func (a *Adapter) forwardUserInput(ctx context.Context, handler acpclient.RequestHandler, req acpclient.Request) (any, error) {
	var p struct {
		ThreadID  string `json:"threadId"`
		Questions []struct {
			ID       string `json:"id"`
			Question string `json:"question"`
			Options  []struct {
				Label string `json:"label"`
			} `json:"options"`
		} `json:"questions"`
	}
	if err := json.Unmarshal(req.Params, &p); err != nil || strings.TrimSpace(p.ThreadID) == "" || len(p.Questions) == 0 {
		return map[string]any{"answers": map[string]any{}}, nil
	}
	acpQuestions := make([]map[string]any, 0, len(p.Questions))
	for _, q := range p.Questions {
		opts := make([]string, 0, len(q.Options))
		for _, o := range q.Options {
			if lbl := strings.TrimSpace(o.Label); lbl != "" {
				opts = append(opts, lbl)
			}
		}
		acpQuestions = append(acpQuestions, map[string]any{
			"question": q.Question,
			"options":  opts,
		})
	}
	acpParams, err := json.Marshal(map[string]any{
		"sessionId": p.ThreadID,
		"questions": acpQuestions,
	})
	if err != nil {
		return map[string]any{"answers": map[string]any{}}, nil
	}
	res, err := handler(ctx, acpclient.Request{
		ID:     req.ID,
		Method: "_protonman/session/request_question",
		Params: acpParams,
	})
	if err != nil {
		return map[string]any{"answers": map[string]any{}}, nil
	}
	var parsed struct {
		Status  string `json:"status"`
		Answer  string `json:"answer"`
		Answers []struct {
			Question string `json:"question"`
			Answer   string `json:"answer"`
		} `json:"answers"`
	}
	if err := remarshal(res, &parsed); err != nil || strings.ToLower(parsed.Status) != "answered" {
		return map[string]any{"answers": map[string]any{}}, nil
	}
	answers := make(map[string]any, len(p.Questions))
	for i, q := range p.Questions {
		val := ""
		if i < len(parsed.Answers) {
			val = strings.TrimSpace(parsed.Answers[i].Answer)
		} else if i == 0 {
			val = strings.TrimSpace(parsed.Answer)
		}
		if val != "" {
			answers[q.ID] = map[string]any{"answers": []string{val}}
		}
	}
	return map[string]any{"answers": answers}, nil
}

func (a *Adapter) forwardElicitation(ctx context.Context, handler acpclient.RequestHandler, req acpclient.Request) (any, error) {
	res, err := handler(ctx, acpclient.Request{
		ID:     req.ID,
		Method: "elicitation/create",
		Params: req.Params,
	})
	if err != nil {
		if ctx.Err() != nil {
			return map[string]any{"action": "cancel"}, nil
		}
		return map[string]any{"action": "decline"}, nil
	}
	var parsed struct {
		Action  string `json:"action"`
		Content any    `json:"content"`
	}
	if err := remarshal(res, &parsed); err != nil || parsed.Action == "" {
		return map[string]any{"action": "decline"}, nil
	}
	out := map[string]any{"action": parsed.Action}
	if parsed.Content != nil {
		out["content"] = parsed.Content
	}
	return out, nil
}

func failClosedResponse(method string, cancelled bool) map[string]any {
	switch method {
	case "item/commandExecution/requestApproval", "item/fileChange/requestApproval", "execCommandApproval", "applyPatchApproval":
		if cancelled {
			return map[string]any{"decision": "decline"}
		}
		return map[string]any{"decision": "cancel"}
	case "item/tool/requestUserInput":
		return map[string]any{"answers": map[string]any{}}
	case "mcpServer/elicitation/request":
		return map[string]any{"action": "decline"}
	default:
		return map[string]any{}
	}
}
