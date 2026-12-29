package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
)

const (
	methodSubagentDelegate     = "_protonman/subagent/delegate"
	methodSubagentProgress     = "_protonman/subagent/progress"
	methodSubagentCancel       = "_protonman/subagent/cancel"
	clientMetaSubagentDelegate = "protonmanSubagentDelegate"
)

type delegateSubagentParams struct {
	SessionID       string `json:"sessionId"`
	AgentID         string `json:"agentId"`
	ParentID        string `json:"parentId,omitempty"`
	Profile         string `json:"profile"`
	Agent           string `json:"agent,omitempty"`
	Runtime         string `json:"runtime"`
	Task            string `json:"task"`
	Context         string `json:"context,omitempty"`
	Cwd             string `json:"cwd,omitempty"`
	Mutating        bool   `json:"mutating"`
	ReasoningEffort string `json:"reasoningEffort,omitempty"`
	TimeoutMs       int64  `json:"timeoutMs,omitempty"`
}

type delegateSubagentEvidence struct {
	Tool   string `json:"tool"`
	Target string `json:"target,omitempty"`
}

type delegateSubagentResult struct {
	Status         string                     `json:"status"`
	FinalText      string                     `json:"finalText"`
	Model          string                     `json:"model,omitempty"`
	Evidence       []delegateSubagentEvidence `json:"evidence,omitempty"`
	ChangedTargets []string                   `json:"changedTargets,omitempty"`
	Error          string                     `json:"error,omitempty"`
}

type delegateProgressParams struct {
	AgentID    string `json:"agentId"`
	Kind       string `json:"kind"`
	Text       string `json:"text,omitempty"`
	ToolCallID string `json:"toolCallId,omitempty"`
	ToolName   string `json:"toolName,omitempty"`
	ToolTitle  string `json:"toolTitle,omitempty"`
	ToolStatus string `json:"toolStatus,omitempty"`
	ToolOutput string `json:"toolOutput,omitempty"`
}

func (s *Server) supportsSubagentDelegation() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	raw, ok := s.clientCapabilities.Meta[clientMetaSubagentDelegate]
	hasReverse := s.reverse != nil
	s.mu.Unlock()
	if !ok || !hasReverse {
		return false
	}
	var enabled bool
	return json.Unmarshal(raw, &enabled) == nil && enabled
}

func (s *Server) registerDelegateProgress(agentID string, fn func(agent.ExternalProgress)) func() {
	if s == nil || agentID == "" || fn == nil {
		return func() {}
	}
	s.delegateProgressMu.Lock()
	if s.delegateProgress == nil {
		s.delegateProgress = make(map[string]func(agent.ExternalProgress))
	}
	s.delegateProgress[agentID] = fn
	s.delegateProgressMu.Unlock()
	return func() {
		s.delegateProgressMu.Lock()
		delete(s.delegateProgress, agentID)
		s.delegateProgressMu.Unlock()
	}
}

func (s *Server) dispatchSubagentProgress(_ context.Context, request RPCRequest) (any, bool, error) {
	if request.Method != methodSubagentProgress {
		return nil, false, nil
	}
	var params delegateProgressParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, true, invalidParams(fmt.Errorf("decode %s: %w", methodSubagentProgress, err))
	}
	agentID := strings.TrimSpace(params.AgentID)
	if agentID == "" {
		return nil, true, nil
	}
	s.delegateProgressMu.Lock()
	cb := s.delegateProgress[agentID]
	s.delegateProgressMu.Unlock()
	if cb != nil {
		cb(agent.ExternalProgress{
			Kind:       strings.TrimSpace(params.Kind),
			Text:       params.Text,
			ToolCallID: strings.TrimSpace(params.ToolCallID),
			ToolName:   params.ToolName,
			ToolTitle:  params.ToolTitle,
			ToolStatus: params.ToolStatus,
			ToolOutput: params.ToolOutput,
		})
	}
	return nil, true, nil
}

func (s *Server) notifySubagentCancel(agentID string) {
	if s == nil || strings.TrimSpace(agentID) == "" {
		return
	}
	s.mu.Lock()
	output := s.output
	s.mu.Unlock()
	if output == nil {
		return
	}
	_ = WriteJSON(output, &s.writeMu, RPCNotification{
		JSONRPC: "2.0",
		Method:  methodSubagentCancel,
		Params:  map[string]any{"agentId": agentID},
	})
}

type serverSubagentExecutor struct {
	server *Server
}

// SubagentExternalExecutor returns an ExternalExecutor that delegates subagent
// runs back to the connected ACP client via _protonman/subagent/delegate.
func (s *Server) SubagentExternalExecutor() agent.ExternalExecutor {
	return serverSubagentExecutor{server: s}
}

func (e serverSubagentExecutor) Execute(ctx context.Context, req agent.ExternalRequest, onProgress func(agent.ExternalProgress)) (agent.ExternalResult, error) {
	s := e.server
	if s == nil {
		return agent.ExternalResult{}, errors.New("ACP server is unavailable for external subagent delegation")
	}
	if !s.supportsSubagentDelegation() {
		return agent.ExternalResult{}, fmt.Errorf(
			"profile %s is configured to run on external ACP runtime %q, but the connected client does not advertise %s",
			req.Profile, req.Runtime, clientMetaSubagentDelegate,
		)
	}
	s.mu.Lock()
	reverse := s.reverse
	s.mu.Unlock()
	if reverse == nil {
		return agent.ExternalResult{}, errors.New("no ACP reverse channel is attached for subagent delegation")
	}
	unregister := s.registerDelegateProgress(req.AgentID, onProgress)
	defer unregister()

	callDone := make(chan struct{})
	defer close(callDone)
	go func() {
		select {
		case <-ctx.Done():
			s.notifySubagentCancel(req.AgentID)
		case <-callDone:
		}
	}()

	params := delegateSubagentParams{
		SessionID:       req.SessionID,
		AgentID:         req.AgentID,
		ParentID:        req.ParentID,
		Profile:         string(req.Profile),
		Agent:           req.Agent,
		Runtime:         req.Runtime,
		Task:            req.Task,
		Context:         req.Context,
		Cwd:             req.Cwd,
		Mutating:        req.Mutating,
		ReasoningEffort: string(req.ReasoningEffort),
		TimeoutMs:       req.Timeout.Milliseconds(),
	}
	var resp delegateSubagentResult
	if err := reverse.Call(ctx, methodSubagentDelegate, params, &resp); err != nil {
		return agent.ExternalResult{}, fmt.Errorf("delegate %s to runtime %q: %w", req.Profile, req.Runtime, err)
	}
	out := agent.ExternalResult{
		FinalText:      resp.FinalText,
		Model:          strings.TrimSpace(resp.Model),
		ChangedTargets: append([]string(nil), resp.ChangedTargets...),
	}
	if len(resp.Evidence) > 0 {
		out.Evidence = make([]agent.EvidenceRef, 0, len(resp.Evidence))
		for _, ev := range resp.Evidence {
			if strings.TrimSpace(ev.Tool) == "" {
				continue
			}
			out.Evidence = append(out.Evidence, agent.EvidenceRef{
				Tool:   strings.TrimSpace(ev.Tool),
				Target: strings.TrimSpace(ev.Target),
			})
		}
	}
	if strings.EqualFold(strings.TrimSpace(resp.Status), "failed") || strings.EqualFold(strings.TrimSpace(resp.Status), "error") {
		msg := strings.TrimSpace(resp.Error)
		if msg == "" {
			msg = fmt.Sprintf("external runtime %q failed", req.Runtime)
		}
		return out, errors.New(msg)
	}
	if strings.EqualFold(strings.TrimSpace(resp.Status), "canceled") || strings.EqualFold(strings.TrimSpace(resp.Status), "cancelled") {
		return out, context.Canceled
	}
	return out, nil
}
