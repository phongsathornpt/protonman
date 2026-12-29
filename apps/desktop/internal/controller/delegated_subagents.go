//go:build desktop_wails

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/workspacepath"
)

const (
	methodSubagentDelegate = "_protonman/subagent/delegate"
	methodSubagentProgress = "_protonman/subagent/progress"
	methodSubagentCancel   = "_protonman/subagent/cancel"
	delegateConnectTimeout = 20 * time.Second
	delegateCloseTimeout   = 5 * time.Second
	maxDelegatedTextBytes  = 256 * 1024
)

type delegatedSubagentRequest struct {
	SessionID       string   `json:"sessionId"`
	AgentID         string   `json:"agentId"`
	ParentID        string   `json:"parentId,omitempty"`
	RootTurnID      string   `json:"rootTurnId,omitempty"`
	Profile         string   `json:"profile"`
	Agent           string   `json:"agent,omitempty"`
	Runtime         string   `json:"runtime"`
	Task            string   `json:"task"`
	Context         string   `json:"context,omitempty"`
	Cwd             string   `json:"cwd,omitempty"`
	Mutating        bool     `json:"mutating"`
	ReasoningEffort string   `json:"reasoningEffort,omitempty"`
	TimeoutMs       int64    `json:"timeoutMs,omitempty"`
	Depth           int      `json:"depth,omitempty"`
	Visited         []string `json:"visited,omitempty"`
}

type delegatedSubagentEvidence struct {
	Tool   string `json:"tool"`
	Target string `json:"target,omitempty"`
}

type delegatedSubagentResponse struct {
	Status         string                      `json:"status"`
	FinalText      string                      `json:"finalText"`
	Model          string                      `json:"model,omitempty"`
	Evidence       []delegatedSubagentEvidence `json:"evidence,omitempty"`
	ChangedTargets []string                    `json:"changedTargets,omitempty"`
	Error          string                      `json:"error,omitempty"`
}

type delegatedSubagentRun struct {
	mu                sync.Mutex
	agentID           string
	rootTurnID        string
	parentAgentID     string
	parentDisplayName string
	parentSessionID   string
	parentClient      agentTransport
	targetAgentID     string
	targetDisplayName string
	childClient       agentTransport
	childSessionID    string
	profile           string
	mutating          bool
	cancel            context.CancelFunc
	finalText         strings.Builder
	evidence          []delegatedSubagentEvidence
	seenEvidence      map[string]struct{}
	changedTargets    []string
	seenChanges       map[string]struct{}
}

func delegatedSessionKey(targetAgentID, childSessionID string) string {
	return strings.ToLower(strings.TrimSpace(targetAgentID)) + "\x00" + strings.TrimSpace(childSessionID)
}

func (c *controller) ensureDelegatedMapsLocked() {
	if c.delegatedRuns == nil {
		c.delegatedRuns = make(map[string]*delegatedSubagentRun)
	}
	if c.delegatedBySession == nil {
		c.delegatedBySession = make(map[string]string)
	}
}

func (c *controller) delegatedRunForSessionLocked(targetAgentID, sessionID string) *delegatedSubagentRun {
	if c.delegatedBySession == nil || c.delegatedRuns == nil {
		return nil
	}
	agentID := c.delegatedBySession[delegatedSessionKey(targetAgentID, sessionID)]
	if agentID == "" {
		return nil
	}
	return c.delegatedRuns[agentID]
}

func (c *controller) handleSubagentCancelNotification(params json.RawMessage) {
	var payload struct {
		AgentID string `json:"agentId"`
	}
	if json.Unmarshal(params, &payload) != nil || strings.TrimSpace(payload.AgentID) == "" {
		return
	}
	c.mu.RLock()
	run := c.delegatedRuns[strings.TrimSpace(payload.AgentID)]
	c.mu.RUnlock()
	if run == nil {
		return
	}
	if run.cancel != nil {
		run.cancel()
	}
	if run.childClient != nil && run.childSessionID != "" {
		cancelCtx, cancel := context.WithTimeout(c.context(), delegateCloseTimeout)
		defer cancel()
		_ = run.childClient.Notify(cancelCtx, "session/cancel", map[string]any{"sessionId": run.childSessionID})
	}
}

func (c *controller) handleSubagentDelegateRequest(source agentTransport, ctx context.Context, request acpclient.Request) (any, error) {
	var params delegatedSubagentRequest
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, fmt.Errorf("decode %s: %w", methodSubagentDelegate, err)
	}
	params.AgentID = strings.TrimSpace(params.AgentID)
	params.SessionID = strings.TrimSpace(params.SessionID)
	params.Profile = strings.ToLower(strings.TrimSpace(params.Profile))
	params.Runtime = normalizeAgentID(params.Runtime)
	params.Task = strings.TrimSpace(params.Task)
	if params.AgentID == "" || params.Runtime == "" || params.Task == "" {
		return nil, errors.New("delegate request requires agentId, runtime, and task")
	}
	if params.Runtime == ProtonmanAgentID {
		return nil, errors.New("cannot delegate a subagent back to the built-in protonman runtime")
	}

	c.mu.RLock()
	if source != nil && c.agentIDForClientLocked(source) != ProtonmanAgentID {
		c.mu.RUnlock()
		return nil, errors.New("nested subagent delegation from external runtimes is not permitted")
	}
	parentClient := source
	if parentClient == nil {
		parentClient = c.client
	}
	c.mu.RUnlock()

	return c.executeDelegatedRun(ctx, ProtonmanAgentID, parentClient, params), nil
}

func (c *controller) executeDelegatedRun(ctx context.Context, callerAgentID string, parentClient agentTransport, params delegatedSubagentRequest) delegatedSubagentResponse {
	caller := normalizeAgentID(callerAgentID)
	if caller == "" {
		caller = ProtonmanAgentID
	}
	params.AgentID = strings.TrimSpace(params.AgentID)
	params.SessionID = strings.TrimSpace(params.SessionID)
	params.Profile = strings.ToLower(strings.TrimSpace(params.Profile))
	params.Runtime = normalizeAgentID(params.Runtime)
	params.Task = strings.TrimSpace(params.Task)
	if params.AgentID == "" || params.Runtime == "" || params.Task == "" {
		return delegatedSubagentResponse{Status: "failed", Error: "delegate request requires agentId, runtime, and task"}
	}
	if params.Runtime == caller {
		return delegatedSubagentResponse{Status: "failed", Error: fmt.Sprintf("self-delegation (%s -> %s) is not permitted", caller, params.Runtime)}
	}
	c.mu.RLock()
	nested := c.delegatedRunForSessionLocked(caller, params.SessionID) != nil
	c.mu.RUnlock()
	if nested {
		return delegatedSubagentResponse{Status: "failed", Error: "nested subagent delegation is not permitted"}
	}

	execCtx := ctx
	var execCancel context.CancelFunc
	if params.TimeoutMs > 0 {
		execCtx, execCancel = context.WithTimeout(ctx, time.Duration(params.TimeoutMs)*time.Millisecond)
	} else {
		execCtx, execCancel = context.WithCancel(ctx)
	}
	defer execCancel()

	childClient, targetProfile, targetFeatures, err := c.ensureDelegatedRuntimeClient(execCtx, params.Runtime)
	if err != nil {
		return delegatedSubagentResponse{Status: "failed", Error: err.Error()}
	}

	// Resolve file references only against the owning Desktop session.
	// A caller-supplied cwd alone does not authorize local filesystem probes.
	sessionRoot, protected := c.delegatedWorkspace(caller, params.SessionID)
	cwd := strings.TrimSpace(params.Cwd)
	if cwd == "" || (params.Runtime == AntigravityAgentID && filepath.IsAbs(sessionRoot)) {
		cwd = sessionRoot
	}

	// Delegated child sessions intentionally receive zero MCP servers for
	// credential and side-effect isolation (enforced by acp_mesh_router_test.go).
	sessionParams := map[string]any{
		"cwd":        cwd,
		"mcpServers": []any{},
	}
	var newSess struct {
		SessionID string `json:"sessionId"`
	}
	if err := createACPSession(execCtx, childClient, targetProfile, targetFeatures.AuthMethods, sessionParams, &newSess, nil); err != nil {
		return delegatedSubagentResponse{Status: "failed", Error: fmt.Sprintf("create session on %s: %v", targetProfile.DisplayName, err)}
	}
	childSessionID := strings.TrimSpace(newSess.SessionID)
	if childSessionID == "" {
		return delegatedSubagentResponse{Status: "failed", Error: fmt.Sprintf("%s returned an empty session ID", targetProfile.DisplayName)}
	}
	c.applyDelegatedSessionOptions(execCtx, childClient, childSessionID, params.Profile, params.Runtime, params.ReasoningEffort)

	targetName := strings.TrimSpace(targetProfile.DisplayName)
	if targetName == "" {
		targetName = params.Runtime
	}
	parentName := caller
	c.mu.RLock()
	if rt := c.cliAgents[caller]; rt != nil && strings.TrimSpace(rt.profile.DisplayName) != "" {
		parentName = strings.TrimSpace(rt.profile.DisplayName)
	}
	c.mu.RUnlock()
	run := &delegatedSubagentRun{
		agentID:           params.AgentID,
		rootTurnID:        params.RootTurnID,
		parentAgentID:     caller,
		parentDisplayName: parentName,
		parentSessionID:   params.SessionID,
		parentClient:      parentClient,
		targetAgentID:     params.Runtime,
		targetDisplayName: targetName,
		childClient:       childClient,
		childSessionID:    childSessionID,
		profile:           params.Profile,
		mutating:          params.Mutating,
		cancel:            execCancel,
		seenEvidence:      make(map[string]struct{}),
		seenChanges:       make(map[string]struct{}),
	}
	sessKey := delegatedSessionKey(params.Runtime, childSessionID)
	c.mu.Lock()
	c.ensureDelegatedMapsLocked()
	c.delegatedRuns[params.AgentID] = run
	c.delegatedBySession[sessKey] = params.AgentID
	if caller != ProtonmanAgentID {
		desktopstate.Apply(&c.state, desktopstate.Event{
			Kind:      desktopstate.EventSubagentUpserted,
			AgentID:   caller,
			SessionID: params.SessionID,
			Subagent: desktopstate.SubagentState{
				ID:      params.AgentID,
				Profile: params.Profile,
				Runtime: params.Runtime,
				Task:    params.Task,
				Summary: fmt.Sprintf("%s → %s · Running…", parentName, targetName),
				Status:  "running",
			},
		})
		c.revision++
		c.timelineRevision++
	}
	c.mu.Unlock()
	if caller != ProtonmanAgentID {
		c.notify()
	}

	defer func() {
		c.mu.Lock()
		delete(c.delegatedRuns, params.AgentID)
		delete(c.delegatedBySession, sessKey)
		c.mu.Unlock()
		if targetFeatures.SupportsSessionClose {
			closeCtx, cancel := context.WithTimeout(c.context(), delegateCloseTimeout)
			_ = childClient.Call(closeCtx, "session/close", map[string]any{"sessionId": childSessionID}, nil)
			cancel()
		}
	}()

	promptText := buildDelegatedPromptText(params, sessionRoot, protected)
	promptParams := map[string]any{
		"sessionId": childSessionID,
		"prompt":    []map[string]any{{"type": "text", "text": promptText}},
	}
	var promptResult struct {
		StopReason string `json:"stopReason"`
		Model      string `json:"model"`
	}
	promptErr := promptACPWithReauthentication(execCtx, childClient, targetProfile, targetFeatures.AuthMethods, promptParams, &promptResult, nil)
	if promptErr != nil && execCtx.Err() != nil {
		cancelCtx, cancel := context.WithTimeout(c.context(), delegateCloseTimeout)
		_ = childClient.Notify(cancelCtx, "session/cancel", map[string]any{"sessionId": childSessionID})
		cancel()
	}

	run.mu.Lock()
	finalText := run.finalText.String()
	evidence := append([]delegatedSubagentEvidence(nil), run.evidence...)
	changed := append([]string(nil), run.changedTargets...)
	run.mu.Unlock()

	var resp delegatedSubagentResponse
	if promptErr != nil {
		if errors.Is(promptErr, context.Canceled) || errors.Is(execCtx.Err(), context.Canceled) {
			resp = delegatedSubagentResponse{
				Status:         "canceled",
				FinalText:      finalText,
				Model:          promptResult.Model,
				Evidence:       evidence,
				ChangedTargets: changed,
				Error:          "delegated run canceled",
			}
		} else {
			resp = delegatedSubagentResponse{
				Status:         "failed",
				FinalText:      finalText,
				Model:          promptResult.Model,
				Evidence:       evidence,
				ChangedTargets: changed,
				Error:          promptErr.Error(),
			}
		}
	} else {
		resp = delegatedSubagentResponse{
			Status:         "completed",
			FinalText:      finalText,
			Model:          promptResult.Model,
			Evidence:       evidence,
			ChangedTargets: changed,
		}
	}
	if caller != ProtonmanAgentID {
		summary := firstSummaryLine(resp.FinalText, resp.Error, targetProfile.DisplayName, resp.Status)
		c.mu.Lock()
		desktopstate.Apply(&c.state, desktopstate.Event{
			Kind:      desktopstate.EventSubagentUpserted,
			AgentID:   caller,
			SessionID: params.SessionID,
			Subagent: desktopstate.SubagentState{
				ID:      params.AgentID,
				Profile: params.Profile,
				Runtime: params.Runtime,
				Task:    params.Task,
				Summary: summary,
				Status:  resp.Status,
			},
		})
		c.revision++
		c.timelineRevision++
		c.mu.Unlock()
		c.notify()
	}
	return resp
}

// applyDelegatedSessionOptions sends best-effort ACP configOptions for model
// and reasoning effort to a newly created delegated child session. Unsupported
// options or runtimes without session/set_config_option continue normally.
func (c *controller) applyDelegatedSessionOptions(ctx context.Context, client agentTransport, sessionID, profile, runtimeID, requestedEffort string) {
	if c == nil || client == nil || sessionID == "" {
		return
	}
	profile = strings.ToLower(strings.TrimSpace(profile))
	runtimeID = strings.ToLower(strings.TrimSpace(runtimeID))
	c.mu.RLock()
	desiredModel := strings.TrimSpace(c.agentProfileModels[profile])
	if desiredModel == "" {
		desiredModel = strings.TrimSpace(c.agentDefaultModels[runtimeID])
	}
	desiredEffort := strings.ToLower(strings.TrimSpace(requestedEffort))
	if desiredEffort == "" || desiredEffort == "auto" {
		for _, sp := range c.profileSettings.Subagents {
			if strings.EqualFold(sp.Profile, profile) && sp.ReasoningEffort != "" && sp.ReasoningEffort != "auto" {
				desiredEffort = strings.ToLower(strings.TrimSpace(sp.ReasoningEffort))
				break
			}
		}
	}
	if desiredEffort == "" || desiredEffort == "auto" {
		if eff := strings.ToLower(strings.TrimSpace(c.profileSettings.ReasoningEffort)); eff != "" && eff != "auto" {
			desiredEffort = eff
		}
	}
	c.mu.RUnlock()

	if desiredModel != "" {
		optCtx, cancel := context.WithTimeout(ctx, delegateCloseTimeout)
		_ = client.Call(optCtx, "session/set_config_option", map[string]any{
			"sessionId": sessionID,
			"configId":  "model",
			"value":     desiredModel,
		}, nil)
		cancel()
	}
	if desiredEffort != "" && desiredEffort != "auto" {
		optCtx, cancel := context.WithTimeout(ctx, delegateCloseTimeout)
		_ = client.Call(optCtx, "session/set_config_option", map[string]any{
			"sessionId": sessionID,
			"configId":  "reasoningEffort",
			"value":     desiredEffort,
		}, nil)
		cancel()
	}
}

func firstSummaryLine(finalText, errText, targetName, status string) string {
	src := strings.TrimSpace(finalText)
	if status != "completed" && strings.TrimSpace(errText) != "" {
		src = strings.TrimSpace(errText)
	}
	if src == "" {
		return fmt.Sprintf("%s · %s", targetName, status)
	}
	if idx := strings.IndexByte(src, '\n'); idx >= 0 {
		src = src[:idx]
	}
	src = strings.TrimSpace(src)
	if len(src) > 120 {
		src = src[:117] + "…"
	}
	return fmt.Sprintf("%s · %s", targetName, src)
}

func (c *controller) ensureDelegatedRuntimeClient(ctx context.Context, runtimeID string) (agentTransport, ACPAgentProfile, acpAgentFeatures, error) {
	if runtimeID == ProtonmanAgentID {
		c.mu.RLock()
		client := c.client
		connected := c.connection == ConnectionConnected
		profile := CloneACPAgentProfile(c.profile)
		features := c.features
		c.mu.RUnlock()
		if !connected || client == nil {
			return nil, ACPAgentProfile{}, acpAgentFeatures{}, errors.New("Protonman runtime is not connected")
		}
		if strings.TrimSpace(profile.DisplayName) == "" {
			profile.DisplayName = "Protonman"
		}
		return client, profile, features, nil
	}
	c.mu.RLock()
	rt := c.cliAgents[runtimeID]
	if rt == nil {
		c.mu.RUnlock()
		return nil, ACPAgentProfile{}, acpAgentFeatures{}, fmt.Errorf("unknown ACP runtime %q", runtimeID)
	}
	profile := CloneACPAgentProfile(rt.profile)
	installed := rt.installed
	state := rt.state
	errText := rt.errText
	client := c.clientForAgentLocked(runtimeID)
	features := c.featuresForAgentLocked(runtimeID)
	c.mu.RUnlock()

	if !profile.Enabled {
		return nil, ACPAgentProfile{}, acpAgentFeatures{}, fmt.Errorf("enable %s in Settings → Agents before delegating to it", profile.DisplayName)
	}
	if !installed {
		return nil, ACPAgentProfile{}, acpAgentFeatures{}, fmt.Errorf("%s is not installed (%s not found in PATH)", profile.DisplayName, profile.Command)
	}
	if client != nil && state == "connected" {
		return client, profile, features, nil
	}
	if state == "auth_required" {
		return nil, ACPAgentProfile{}, acpAgentFeatures{}, fmt.Errorf("%s requires sign-in in Settings → Agents", profile.DisplayName)
	}
	if state == "failed" && client == nil {
		// Allow one fresh connect attempt when idle; report explicit error if already failed.
		if errText == "" {
			errText = "previous launch failed"
		}
		return nil, ACPAgentProfile{}, acpAgentFeatures{}, fmt.Errorf("%s failed to start: %s", profile.DisplayName, errText)
	}
	if client == nil {
		if err := c.ConnectAgent(runtimeID); err != nil {
			return nil, ACPAgentProfile{}, acpAgentFeatures{}, err
		}
	}
	waitCtx, cancel := context.WithTimeout(ctx, delegateConnectTimeout)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-waitCtx.Done():
			return nil, ACPAgentProfile{}, acpAgentFeatures{}, fmt.Errorf("timed out waiting for %s to connect", profile.DisplayName)
		case <-ticker.C:
			c.mu.RLock()
			cur := c.cliAgents[runtimeID]
			curClient := c.clientForAgentLocked(runtimeID)
			curFeatures := c.featuresForAgentLocked(runtimeID)
			curState := ""
			curErr := ""
			if cur != nil {
				curState = cur.state
				curErr = cur.errText
			}
			c.mu.RUnlock()
			switch curState {
			case "connected":
				if curClient != nil {
					return curClient, profile, curFeatures, nil
				}
			case "auth_required":
				return nil, ACPAgentProfile{}, acpAgentFeatures{}, fmt.Errorf("%s requires sign-in in Settings → Agents", profile.DisplayName)
			case "missing":
				return nil, ACPAgentProfile{}, acpAgentFeatures{}, fmt.Errorf("%s is not installed", profile.DisplayName)
			case "failed":
				if curErr == "" {
					curErr = "connection failed"
				}
				return nil, ACPAgentProfile{}, acpAgentFeatures{}, fmt.Errorf("%s failed to connect: %s", profile.DisplayName, curErr)
			}
		}
	}
}

func (c *controller) handleDelegatedSessionUpdate(run *delegatedSubagentRun, payload sessionUpdatePayload) {
	u := payload.Update
	text := sessionUpdateText(u.Content)
	progress := map[string]any{"agentId": run.agentID}
	switch u.Kind {
	case "agent_thought_chunk":
		if text == "" {
			return
		}
		progress["kind"] = "thought"
		progress["text"] = text
	case "agent_message_chunk":
		if text == "" {
			return
		}
		run.mu.Lock()
		if run.finalText.Len() < maxDelegatedTextBytes {
			remaining := maxDelegatedTextBytes - run.finalText.Len()
			if len(text) > remaining {
				run.finalText.WriteString(text[:remaining])
			} else {
				run.finalText.WriteString(text)
			}
		}
		run.mu.Unlock()
		progress["kind"] = "text"
		progress["text"] = text
	case "tool_call":
		progress["kind"] = "tool_call"
		if tid := strings.TrimSpace(u.ToolCallID); tid != "" {
			progress["toolCallId"] = tid
		}
		progress["toolName"] = delegatedToolName(u.Title, run.targetAgentID)
		progress["toolTitle"] = strings.TrimSpace(u.Title)
		progress["toolStatus"] = "in_progress"
	case "tool_call_update":
		outText := toolCallContentText(u.Content)
		if outText == "" {
			outText = compactBoundedJSON(u.RawOutput, 4096)
		}
		status := strings.ToLower(strings.TrimSpace(u.Status))
		if status == "" {
			status = "completed"
		}
		toolName := delegatedToolName(u.Title, run.targetAgentID)
		if status == "completed" {
			run.mu.Lock()
			target := strings.TrimSpace(u.Title)
			evKey := toolName + "\x00" + target
			if _, ok := run.seenEvidence[evKey]; !ok {
				run.seenEvidence[evKey] = struct{}{}
				run.evidence = append(run.evidence, delegatedSubagentEvidence{Tool: toolName, Target: target})
			}
			if run.mutating && isMutatingToolTitle(u.Title) {
				if _, ok := run.seenChanges[target]; !ok && target != "" {
					run.seenChanges[target] = struct{}{}
					run.changedTargets = append(run.changedTargets, target)
				}
			}
			run.mu.Unlock()
		}
		progress["kind"] = "tool_result"
		if tid := strings.TrimSpace(u.ToolCallID); tid != "" {
			progress["toolCallId"] = tid
		}
		progress["toolName"] = toolName
		progress["toolTitle"] = strings.TrimSpace(u.Title)
		progress["toolStatus"] = status
		progress["toolOutput"] = outText
	default:
		return
	}
	if run.parentClient != nil && run.parentAgentID == ProtonmanAgentID {
		notifyCtx, cancel := context.WithTimeout(c.context(), delegateCloseTimeout)
		_ = run.parentClient.Notify(notifyCtx, methodSubagentProgress, progress)
		cancel()
	} else if run.parentAgentID != ProtonmanAgentID && (u.Kind == "tool_call" || u.Kind == "tool_call_update") {
		label := strings.TrimSpace(u.Title)
		if label == "" {
			label = delegatedToolName(u.Title, run.targetAgentID)
		}
		statusLabel := "running"
		if u.Kind == "tool_call_update" && strings.TrimSpace(u.Status) != "" {
			statusLabel = strings.TrimSpace(u.Status)
		}
		parentName := run.parentDisplayName
		if parentName == "" {
			parentName = run.parentAgentID
		}
		targetName := run.targetDisplayName
		if targetName == "" {
			targetName = run.targetAgentID
		}
		c.mu.Lock()
		desktopstate.Apply(&c.state, desktopstate.Event{
			Kind:      desktopstate.EventSubagentUpserted,
			AgentID:   run.parentAgentID,
			SessionID: run.parentSessionID,
			Subagent: desktopstate.SubagentState{
				ID:      run.agentID,
				Profile: run.profile,
				Runtime: run.targetAgentID,
				Summary: fmt.Sprintf("%s → %s · %s (%s)", parentName, targetName, label, statusLabel),
				Status:  "running",
			},
		})
		if live := desktopstateSessionPointer(&c.state, run.parentSessionID, run.parentAgentID); live != nil {
			stepUpdate := u
			if strings.TrimSpace(stepUpdate.Title) == "" {
				stepUpdate.Title = label
			}
			c.upsertSubagentStepLocked(live, run.agentID, stepUpdate, desktopstate.SessionUpdate{
				Kind:   u.Kind,
				Status: u.Status,
			})
		}
		c.revision++
		c.timelineRevision++
		c.mu.Unlock()
		c.notify()
	}
}

func (c *controller) delegatedWorkspace(caller, sessionID string) (string, []string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	session, found := SessionByID(c.state, sessionID, caller)
	if !found {
		return "", nil
	}
	return strings.TrimSpace(session.Workspace), slices.Clone(c.permissionSettings.ProtectedPaths)
}

func buildDelegatedPromptText(params delegatedSubagentRequest, sessionRoot string, protected []string) string {
	var b strings.Builder
	if !params.Mutating {
		b.WriteString(fmt.Sprintf("[Delegated Profile: %s — Read-Only Investigation]\n", strings.ToUpper(params.Profile)))
		b.WriteString("Perform read-only exploration and analysis. Do NOT edit files, create files, or run mutating shell commands.\n\n")
	} else {
		b.WriteString(fmt.Sprintf("[Delegated Profile: %s]\n\n", strings.ToUpper(params.Profile)))
	}
	if params.Runtime == AntigravityAgentID && filepath.IsAbs(sessionRoot) {
		appendAntigravityReadPaths(&b, params, sessionRoot, protected)
	}
	b.WriteString("Task: ")
	b.WriteString(params.Task)
	if strings.TrimSpace(params.Context) != "" {
		b.WriteString("\n\nContext:\n")
		b.WriteString(params.Context)
	}
	return b.String()
}

func delegatedToolName(title, runtimeID string) string {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return runtimeID + "_tool"
	}
	if idx := strings.IndexAny(trimmed, " :/\t"); idx > 0 {
		trimmed = trimmed[:idx]
	}
	trimmed = strings.ToLower(strings.TrimSpace(trimmed))
	if trimmed == "" {
		return runtimeID + "_tool"
	}
	return trimmed
}

func isMutatingToolTitle(title string) bool {
	lower := strings.ToLower(strings.TrimSpace(title))
	for _, verb := range []string{"edit", "write", "patch", "create", "delete", "remove", "rename", "move", "bash", "shell", "exec", "run"} {
		if strings.HasPrefix(lower, verb) || strings.Contains(lower, " "+verb+" ") {
			return true
		}
	}
	return false
}

func isMutatingPermissionRequest(toolName, command, title string) bool {
	if strings.TrimSpace(command) != "" {
		return true
	}
	lowerName := strings.ToLower(strings.TrimSpace(toolName))
	switch lowerName {
	case "edit", "write", "replace", "patch", "delete", "remove", "bash", "shell", "terminal", "exec", "run_command", "write_file", "edit_file":
		return true
	case "read", "read_file", "ls", "find", "grep", "search", "web", "math":
		return false
	}
	if isMutatingToolTitle(toolName) || isMutatingToolTitle(title) {
		return true
	}
	// Fail closed for unrecognized tool calls on read-only delegated profiles (e.g. AGI).
	return true
}

func rejectPermissionOptionResponse(options []desktopstate.PermissionOption) map[string]any {
	for _, opt := range options {
		kind := strings.ToLower(strings.TrimSpace(opt.Kind))
		if strings.Contains(kind, "reject") || strings.Contains(kind, "deny") {
			return map[string]any{
				"outcome": map[string]any{
					"outcome":  "selected",
					"optionId": opt.ID,
				},
			}
		}
	}
	return map[string]any{
		"outcome": map[string]any{
			"outcome": "cancelled",
		},
	}
}

// ACP sends a text task, not the arguments of Antigravity's internal tools.
// Supply explicit read_file arguments without rewriting examples or commands.
var delegatedPathToken = regexp.MustCompile("\x60[^\x60\n]+\x60|\"[^\"\n]+\"|'[^'\n]+'|[^[:space:]\x60\"']+")

func appendAntigravityReadPaths(b *strings.Builder, params delegatedSubagentRequest, sessionRoot string, protected []string) {
	root, canonical, err := workspacepath.OpenCanonicalRoot(sessionRoot)
	if err != nil {
		return
	}
	defer root.Close()
	const maxCandidates = 128
	seen := make(map[string]bool)
	for _, text := range []string{params.Task, params.Context} {
		for _, token := range delegatedPathToken.FindAllString(text, 512) {
			name := strings.Trim(token, "[](){}<>,:;!?\"'`")
			name = strings.TrimSuffix(name, ".")
			if !strings.ContainsAny(name, "./") && name == token && name == strings.ToLower(name) {
				continue
			}
			if name == "" || seen[name] || !filepath.IsLocal(name) || strings.Contains(name, "://") {
				continue
			}
			if len(seen) >= maxCandidates {
				return
			}
			seen[name] = true
			if slices.Contains(strings.Split(filepath.ToSlash(name), "/"), "..") || isClientProtectedRel(filepath.Clean(name), protected) {
				continue
			}
			info, err := root.Stat(name)
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			abs, err := workspacepath.ResolveExistingRead(canonical, name)
			if err != nil {
				continue
			}
			rel, err := filepath.Rel(canonical, abs)
			if err != nil || isClientProtectedRel(rel, protected) {
				continue
			}
			fmt.Fprintf(b, "For read_file of %q use the absolute path %q.\n", name, abs)
		}
	}
}
