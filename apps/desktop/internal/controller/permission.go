//go:build desktop_wails

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/strutil"
)

const (
	requestPermissionMethod  = "session/request_permission"
	maxPermissionDetailBytes = 4096
	permissionDetailPrefix   = "Tool request:\n"
	permissionTruncationMark = "\n… truncated"
)

type permissionParams struct {
	SessionID string         `json:"sessionId"`
	ToolCall  map[string]any `json:"toolCall"`
	Options   []struct {
		OptionID string `json:"optionId"`
		Name     string `json:"name"`
		Kind     string `json:"kind"`
	} `json:"options"`
}

func (c *controller) handlePermissionRequest(ctx context.Context, request acpclient.Request) (any, error) {
	return c.handlePermissionRequestFrom(nil, ctx, request)
}

func (c *controller) handlePermissionRequestFrom(source agentTransport, ctx context.Context, request acpclient.Request) (any, error) {
	agentID := ProtonmanAgentID
	if request.Method != requestPermissionMethod {
		return nil, fmt.Errorf("%w: %s", acpclient.ErrMethodNotHandled, request.Method)
	}
	var params permissionParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, fmt.Errorf("decode permission request: %w", err)
	}
	if strings.TrimSpace(params.SessionID) == "" || len(params.Options) == 0 {
		return nil, errors.New("permission request must include a session ID and options")
	}
	toolName, command, risk, rawJSON := parsePermissionDetails(params.ToolCall)
	item := desktopstate.PermissionRequest{
		RequestID: string(request.ID),
		SessionID: params.SessionID,
		Title:     "Tool permission",
		Detail:    permissionDetail(params.ToolCall),
		ToolName:  toolName,
		Command:   command,
		Risk:      risk,
		RawJSON:   rawJSON,
	}
	if item.RequestID == "" {
		return nil, errors.New("permission request must include an ID")
	}
	if title, ok := params.ToolCall["title"].(string); ok && strings.TrimSpace(title) != "" {
		item.Title = strings.TrimSpace(title)
	}
	for _, option := range params.Options {
		optionID := strings.TrimSpace(option.OptionID)
		if optionID == "" {
			return nil, errors.New("permission option must include an ID")
		}
		name := strings.TrimSpace(option.Name)
		if name == "" {
			name = optionID
		}
		item.Options = append(item.Options, desktopstate.PermissionOption{ID: optionID, Name: name, Kind: strings.TrimSpace(option.Kind)})
	}

	waiter := make(chan string, 1)
	c.mu.Lock()
	if source != nil {
		currentAgentID := c.agentIDForClientLocked(source)
		if currentAgentID == "" {
			c.mu.Unlock()
			return nil, errors.New("ACP client changed before permission request")
		}
		agentID = currentAgentID
	}
	item.AgentID = agentID
	if run := c.delegatedRunForSessionLocked(agentID, params.SessionID); run != nil {
		if !run.mutating && isMutatingPermissionRequest(toolName, command, item.Title) {
			c.mu.Unlock()
			return rejectPermissionOptionResponse(item.Options), nil
		}
		item.OriginAgentID = run.targetAgentID
		item.AgentID = run.parentAgentID
		item.SessionID = run.parentSessionID
		params.SessionID = run.parentSessionID
		item.Title = fmt.Sprintf("[%s · %s] %s", strings.ToUpper(run.profile), run.targetAgentID, item.Title)
	}
	item.RequestID = SessionRefStorageKey(desktopstate.SessionRef{AgentID: agentID, SessionID: item.RequestID})
	session, sessionExists := SessionByID(c.state, params.SessionID, item.AgentID)
	if !sessionExists {
		c.mu.Unlock()
		return nil, errors.New("permission request references an unknown session")
	}
	if session.AgentID != "" && session.AgentID != item.AgentID {
		c.mu.Unlock()
		return nil, errors.New("permission request agent does not own the session")
	}
	if c.permissionWait == nil {
		c.permissionWait = make(map[string]chan string)
	}
	if _, exists := c.permissionWait[item.RequestID]; exists {
		c.mu.Unlock()
		return nil, errors.New("duplicate permission request ID")
	}
	c.permissionWait[item.RequestID] = waiter
	desktopstate.Apply(&c.state, desktopstate.Event{
		Kind:       desktopstate.EventPermissionRequested,
		AgentID:    item.AgentID,
		SessionID:  params.SessionID,
		Permission: item,
	})
	c.status = "Permission required · " + SessionTitle(c.state, params.SessionID)
	c.revision++
	c.mu.Unlock()
	c.notify()

	select {
	case <-ctx.Done():
		c.finishPermission(item.RequestID, params.SessionID, waiter, "cancelled", item)
		return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil
	case optionID := <-waiter:
		c.finishPermission(item.RequestID, params.SessionID, waiter, optionID, item)
		if optionID == "" {
			return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil
		}
		return map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": optionID}}, nil
	}
}

func (c *controller) ResolvePermission(requestID, optionID string) {
	c.mu.Lock()
	waiter := c.permissionWait[requestID]
	if waiter == nil || !permissionOptionAllowed(c.state, requestID, optionID) {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	select {
	case waiter <- optionID:
	default:
	}
}

func (c *controller) finishPermission(requestID, sessionID string, waiter chan string, optionID string, perm desktopstate.PermissionRequest) {
	c.mu.Lock()
	if c.permissionWait[requestID] != waiter {
		c.mu.Unlock()
		return
	}
	delete(c.permissionWait, requestID)
	resolveAgent := perm.AgentID
	if sess, ok := SessionByID(c.state, sessionID, perm.AgentID); ok {
		resolveAgent = sess.AgentID
	}
	desktopstate.Apply(&c.state, desktopstate.Event{
		Kind:      desktopstate.EventPermissionResolved,
		AgentID:   resolveAgent,
		SessionID: sessionID,
		RequestID: requestID,
	})

	outcome := "Allowed once"
	lowerOpt := strings.ToLower(optionID)
	if strings.Contains(lowerOpt, "session") || strings.Contains(lowerOpt, "always") {
		outcome = "Allowed for session"
	} else if strings.Contains(lowerOpt, "reject") || strings.Contains(lowerOpt, "deny") || optionID == "cancelled" || optionID == "" {
		outcome = "Denied"
	}
	targetDesc := perm.Title
	if perm.Command != "" {
		targetDesc = perm.Command
	}
	auditTitle := fmt.Sprintf("%s · %s", outcome, targetDesc)
	auditItem := desktopstate.TimelineItem{
		ID:     fmt.Sprintf("perm-audit-%s", requestID),
		Kind:   desktopstate.TimelinePermission,
		Title:  auditTitle,
		Text:   fmt.Sprintf("Decision: %s", optionID),
		Status: outcome,
	}
	desktopstate.Apply(&c.state, desktopstate.Event{
		Kind:      desktopstate.EventTimelineAppended,
		AgentID:   resolveAgent,
		SessionID: sessionID,
		Item:      auditItem,
	})

	agentID := ""
	if session, ok := SessionByID(c.state, sessionID, perm.AgentID); ok {
		agentID = session.AgentID
	}
	if agentID == "" {
		agentID = ProtonmanAgentID
	}
	c.status = "Connected · running"
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func parsePermissionDetails(toolCall map[string]any) (toolName, command, risk, rawJSON string) {
	if len(toolCall) == 0 {
		return "", "", "", ""
	}
	if name, ok := toolCall["name"].(string); ok && strings.TrimSpace(name) != "" {
		toolName = strings.TrimSpace(name)
	} else if kind, ok := toolCall["kind"].(string); ok && strings.TrimSpace(kind) != "" {
		toolName = strings.TrimSpace(kind)
	}

	if r, ok := toolCall["risk"].(string); ok && strings.TrimSpace(r) != "" {
		risk = strings.TrimSpace(r)
	}

	extractCommand := func(m map[string]any) string {
		if cmd, ok := m["command"].(string); ok && strings.TrimSpace(cmd) != "" {
			return strings.TrimSpace(cmd)
		}
		if fp, ok := m["filePath"].(string); ok && strings.TrimSpace(fp) != "" {
			return strings.TrimSpace(fp)
		}
		if p, ok := m["path"].(string); ok && strings.TrimSpace(p) != "" {
			return strings.TrimSpace(p)
		}
		if u, ok := m["url"].(string); ok && strings.TrimSpace(u) != "" {
			return strings.TrimSpace(u)
		}
		if d, ok := m["detail"].(string); ok && strings.TrimSpace(d) != "" {
			return strings.TrimSpace(d)
		}
		return ""
	}

	if rawInput, ok := toolCall["rawInput"].(map[string]any); ok {
		command = extractCommand(rawInput)
	}
	if command == "" {
		if args, ok := toolCall["arguments"].(map[string]any); ok {
			command = extractCommand(args)
		}
	}

	if risk == "" && isDestructiveCommand(command) {
		risk = "destructive"
	}

	if payload, err := json.MarshalIndent(toolCall, "", "  "); err == nil {
		rawJSON = string(payload)
	}

	return toolName, command, risk, rawJSON
}

func isDestructiveCommand(cmd string) bool {
	lower := strings.ToLower(cmd)
	destructivePatterns := []string{
		"rm -r", "rm -f", "rm -rf", "delete", "drop database", "drop table", "truncate",
		"git push --force", "git push -f", "git reset --hard", "format ", "mkfs",
	}
	for _, p := range destructivePatterns {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return false
}

func permissionDetail(toolCall map[string]any) string {
	if len(toolCall) == 0 {
		return "Tool details were not provided by the runtime."
	}
	var summary []string
	addKV := func(label string, val any) {
		if s, ok := val.(string); ok {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				summary = append(summary, label+": "+trimmed)
			}
		}
	}
	if rawInput, ok := toolCall["rawInput"].(map[string]any); ok && len(rawInput) > 0 {
		addKV("Action", rawInput["action"])
		addKV("File", rawInput["filePath"])
		if _, hasFile := rawInput["filePath"]; !hasFile {
			addKV("Path", rawInput["path"])
		}
		addKV("Scope", toolCall["scope"])
		addKV("Effect", toolCall["effect"])
		if len(summary) > 0 {
			text := strings.Join(summary, " · ")
			if len(text) > maxPermissionDetailBytes {
				text = strings.TrimSpace(truncateUTF8Prefix(text, maxPermissionDetailBytes-len(permissionTruncationMark))) + permissionTruncationMark
			}
			return text
		}
	}
	addKV("Effect", toolCall["effect"])
	addKV("Kind", toolCall["kind"])
	addKV("Scope", toolCall["scope"])
	if _, hasRawInput := toolCall["rawInput"]; hasRawInput && len(summary) > 0 {
		return strings.Join(summary, " · ")
	}
	payload, err := json.MarshalIndent(toolCall, "", "  ")
	if err != nil {
		return "Tool details could not be rendered: " + err.Error()
	}
	text := strings.TrimSpace(string(payload))
	available := maxPermissionDetailBytes - len(permissionDetailPrefix)
	if len(text) > available {
		text = truncateUTF8Prefix(text, available-len(permissionTruncationMark))
		text = strings.TrimSpace(text) + permissionTruncationMark
	}
	return permissionDetailPrefix + text
}

func truncateUTF8Prefix(value string, maxBytes int) string {
	return strutil.TruncateBytes(value, maxBytes, "")
}

func permissionOptionAllowed(state desktopstate.State, requestID, optionID string) bool {
	for _, request := range state.PermissionInbox {
		if request.RequestID != requestID {
			continue
		}
		for _, option := range request.Options {
			if option.ID == optionID {
				return true
			}
		}
	}
	return false
}

// SessionTitle returns a display title for a session, falling back to a stable
// placeholder when the session is unknown or untitled.
func SessionTitle(state desktopstate.State, sessionID string) string {
	session, ok := SessionByID(state, sessionID)
	if !ok || strings.TrimSpace(session.Title) == "" {
		return "session"
	}
	return session.Title
}
