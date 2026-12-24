package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/phongsathornpt/protonman/apps/cli/internal/base/runtimepolicy"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/base/contextutil"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/conversation"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/session"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/skill"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/shared/appdirs"
)

const sessionPersistenceTimeout = runtimepolicy.SessionPersistenceTimeout

// Session represents an active ACP conversation thread.
type Session struct {
	id              string
	cwd             string
	workspaceKey    string
	workspaceName   string
	title           string
	systemPrompt    string
	stateRevision   uint64
	service         *toolcall.Service
	registry        tool.Registry
	runner          app.Conversation
	sessionService  *app.Sessions
	agents          app.Agents
	reasoningEffort domain.ReasoningEffort
	retention       conversation.RetentionPolicy
	mcpServers      []MCPServerConfig
	resource        io.Closer
	skillRegistry   *skill.Registry
	// Client capability flags are negotiated during initialize. Optional
	// updates MUST NOT be sent unless the corresponding capability was
	// advertised on the connection.
	clientSupportsSubagents  bool
	clientSupportsPlan       bool
	clientSupportsNotices    bool
	clientSupportsCompaction bool
	planFingerprint          string
	planSent                 bool
	announcedSubagents       map[string]bool
	subagentInitialMessages  map[string]bool
	subagentResultMessages   map[string]bool

	subagentNotifyMu   sync.Mutex
	subagentNotifyStop func()
	serverNotifier     func(RPCNotification) error

	mu                sync.Mutex
	messages          []domain.Message
	active            bool
	cancelled         bool
	cancel            context.CancelFunc
	nextID            uint64
	promptSeq         uint64
	sessionMessageSeq uint64
	activeTurnID      string
	promptDone        chan struct{}
}

// NewSession creates an ACP session with its own conversation history and tools.
func NewSession(
	id string,
	cwd string,
	service *toolcall.Service,
	registry tool.Registry,
	runner app.Conversation,
	sessionService *app.Sessions,
	agents app.Agents,
) *Session {
	reasoningEffort := domain.ReasoningDefault
	if effort, explicit := app.ReasoningPolicy(runner); explicit {
		reasoningEffort = effort
	}
	workspaceName := filepath.Base(filepath.Clean(cwd))
	if cwd == "" {
		workspaceName = ""
	}
	return &Session{
		id: id, cwd: cwd, workspaceKey: session.WorkspaceKey(cwd), workspaceName: workspaceName,
		service: service, registry: registry, runner: runner, sessionService: sessionService, agents: agents,
		reasoningEffort: reasoningEffort, retention: conversation.DefaultRetentionPolicy(), messages: make([]domain.Message, 0),
	}
}

func (s *Session) matchMCPServers(configs []MCPServerConfig) error {
	if len(configs) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !sameMCPServerConfigs(s.mcpServers, configs) {
		return fmt.Errorf("session %q MCP server configuration differs from the active session", s.id)
	}
	return nil
}

// Close releases session-owned transports and other external resources.
func (s *Session) Close() error {
	s.stopSubagentNotifications()
	s.mu.Lock()
	resource := s.resource
	s.resource = nil
	s.mu.Unlock()
	if resource == nil {
		return nil
	}
	return resource.Close()
}

// ReasoningEffort returns the explicit session-local reasoning override.
func (s *Session) ReasoningEffort() domain.ReasoningEffort {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reasoningEffort
}

// SetReasoningEffort replaces the session-local Protonman loop with an independently configured clone.
func (s *Session) SetReasoningEffort(effort domain.ReasoningEffort) error {
	if !effort.Valid() {
		return fmt.Errorf("invalid reasoning effort %q", effort)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	clone, err := app.CloneConversationWithReasoning(s.runner, effort, effort != domain.ReasoningDefault)
	if err != nil {
		return err
	}
	s.runner = clone
	s.reasoningEffort = effort
	return nil
}

// restoreReasoningEffort records persisted reasoning without failing session
// load when no cloneable runner exists yet (for example, startup without a
// configured model leaves a nil runner). When a runner is present it behaves
// like SetReasoningEffort; otherwise the effort is retained and applied on
// the next runtime rebuild.
func (s *Session) restoreReasoningEffort(effort domain.ReasoningEffort) error {
	if !effort.Valid() {
		return fmt.Errorf("invalid reasoning effort %q", effort)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runner == nil {
		s.reasoningEffort = effort
		return nil
	}
	clone, err := app.CloneConversationWithReasoning(s.runner, effort, effort != domain.ReasoningDefault)
	if err != nil {
		return err
	}
	s.runner = clone
	s.reasoningEffort = effort
	return nil
}

// ID returns the unique session ID.
func (s *Session) ID() string {
	return s.id
}

// Cwd returns the working directory for this session.
func (s *Session) Cwd() string {
	return s.cwd
}

// Title returns the client-visible session title.
func (s *Session) Title() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.title
}

// SetTitle stores a normalized client-provided title.
func (s *Session) SetTitle(title string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.title = title
}

// SystemPrompt returns the session-scoped client append instructions.
func (s *Session) SystemPrompt() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.systemPrompt
}

// SetSystemPrompt stores the normalized client append instructions.
func (s *Session) SetSystemPrompt(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.systemPrompt = text
}

// Messages returns a copy of the current message history.
func (s *Session) Messages() []domain.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return domain.CloneMessages(s.messages)
}

// SetMessages replaces the current message history.
func (s *Session) SetMessages(messages []domain.Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = conversation.Retain(domain.CloneMessages(messages), s.retention)
}

// ExecutePrompt runs a prompt turn, streaming events in real time to notifier.
func (s *Session) ExecutePrompt(
	ctx context.Context,
	promptBlocks []ContentBlock,
	notifier func(RPCNotification) error,
) (SessionPromptResult, error) {
	s.mu.Lock()
	if s.active {
		s.mu.Unlock()
		return SessionPromptResult{}, fmt.Errorf("session %q already has an active prompt", s.id)
	}
	promptCtx, cancel := context.WithCancel(ctx)
	s.promptSeq++
	promptSeq := s.promptSeq
	turnID := fmt.Sprintf("acp-%s-turn-%d", s.id, promptSeq)
	promptCtx = agent.WithTurnRef(promptCtx, agent.TurnRef{SessionID: s.id, TurnID: turnID})
	s.active = true
	s.activeTurnID = turnID
	s.cancelled = false
	s.cancel = cancel
	promptDone := make(chan struct{})
	s.promptDone = promptDone
	s.mu.Unlock()

	if sn := s.getServerNotifier(); sn != nil {
		s.ensureSubagentNotifications(sn)
	} else {
		stopSubagentNotifications := s.startSubagentNotifications(promptCtx, notifier)
		defer stopSubagentNotifications()
	}
	defer func() {
		s.mu.Lock()
		s.active = false
		s.activeTurnID = ""
		s.cancel = nil
		s.promptDone = nil
		close(promptDone)
		s.mu.Unlock()
		cancel()
	}()

	userMsg := ContentBlocksToModelMessage(promptBlocks)
	trimmedPrompt := strings.TrimSpace(userMsg.TextContent())

	// Handle slash commands
	if strings.HasPrefix(trimmedPrompt, "/") {
		handled, result, err := s.handleSlashCommand(promptCtx, userMsg, trimmedPrompt, notifier)
		if handled {
			return result, err
		}
	}

	if s.runner == nil {
		return SessionPromptResult{}, fmt.Errorf("no model runner configured; please configure an LLM provider in %s", appdirs.UserConfigDisplay())
	}

	s.mu.Lock()
	s.messages = append(s.messages, userMsg)
	s.messages = conversation.Retain(s.messages, s.retention)
	history := domain.SnapshotMessages(s.messages)
	systemPrompt := s.systemPrompt
	s.mu.Unlock()
	if strings.TrimSpace(systemPrompt) != "" {
		history = append([]domain.Message{{
			ID:      domain.NewMessageID(),
			Role:    domain.RoleSystem,
			Content: "# Client Instructions\n" + strings.TrimSpace(systemPrompt),
		}}, history...)
	}

	var assistantText strings.Builder
	var assistantCalls []tool.Call
	var turnMessages []domain.Message
	pendingToolCalls := make(map[string]tool.Call)

	sink := func(sinkCtx context.Context, event app.Event) error {
		if event.Kind != app.EventToolResult && event.Kind != app.EventFailed {
			select {
			case <-sinkCtx.Done():
				return sinkCtx.Err()
			case <-promptCtx.Done():
				return promptCtx.Err()
			default:
			}
		}

		switch event.Kind {
		case app.EventReasoningDelta:
			if event.Text == "" {
				return nil
			}
			return notifier(RPCNotification{
				JSONRPC: "2.0",
				Method:  "session/update",
				Params: map[string]any{
					"sessionId": s.id,
					"update": map[string]any{
						"sessionUpdate": "agent_thought_chunk",
						"content": map[string]any{
							"type": string(BlockTypeText),
							"text": event.Text,
						},
					},
				},
			})

		case app.EventTextDelta:
			assistantText.WriteString(event.Text)
			return notifier(RPCNotification{
				JSONRPC: "2.0",
				Method:  "session/update",
				Params: map[string]any{
					"sessionId": s.id,
					"update": map[string]any{
						"sessionUpdate": "agent_message_chunk",
						"content": map[string]any{
							"type": string(BlockTypeText),
							"text": event.Text,
						},
					},
				},
			})

		case app.EventToolCall:
			assistantCalls = append(assistantCalls, event.Call)
			pendingToolCalls[event.Call.ID] = event.Call
			locations := LocationsForToolCallInDir(event.Call, s.cwd)
			payload := map[string]any{
				"sessionUpdate": "tool_call",
				"toolCallId":    event.Call.ID,
				"name":          event.Call.Name,
				"title":         TitleForToolCall(event.Call),
				"kind":          string(ToolKindForCall(event.Call)),
				"status":        string(ToolCallStatusInProgress),
			}
			if len(locations) > 0 {
				payload["locations"] = locations
			}
			if rawInput := rawInputForCall(event.Call); rawInput != nil {
				payload["rawInput"] = rawInput
			}
			return notifier(RPCNotification{
				JSONRPC: "2.0",
				Method:  "session/update",
				Params: map[string]any{
					"sessionId": s.id,
					"update":    payload,
				},
			})

		case app.EventToolResult:
			callID := event.Result.CallID
			if callID == "" {
				callID = event.Call.ID
			}
			call := pendingToolCalls[callID]
			if call.Name == "" {
				call = event.Call
			}
			delete(pendingToolCalls, callID)
			callRef := &call
			if err := s.notifyToolCallUpdateForSession(notifier, callRef, event.Result, event.Err); err != nil {
				return err
			}
			if call.Name == tool.NameTodo {
				return s.emitTodoPlan(sinkCtx, notifier)
			}
			return nil

		case app.EventRetryScheduled:
			description := strings.TrimSpace(event.Retry.Reason)
			if event.Retry.MaxRetries > 0 {
				description = fmt.Sprintf("Attempt %d/%d", event.Retry.Attempt, event.Retry.MaxRetries)
				if strings.TrimSpace(event.Retry.Reason) != "" {
					description += " · " + strings.TrimSpace(event.Retry.Reason)
				}
			}
			return s.emitNotice(notifier, "warning", "Retrying model request", description)

		case app.EventCompaction:
			return s.notifyCompaction(notifier, promptSeq, event)

		case app.EventFailed:
			ids := make([]string, 0, len(pendingToolCalls))
			for callID := range pendingToolCalls {
				ids = append(ids, callID)
			}
			sort.Strings(ids)
			for _, callID := range ids {
				call := pendingToolCalls[callID]
				result := tool.Result{
					CallID:   callID,
					ToolName: call.Name,
					Failure:  tool.FailureFromError(event.Err),
				}
				callRef := &call
				if err := s.notifyToolCallUpdateForSession(notifier, callRef, result, event.Err); err != nil {
					return err
				}
				delete(pendingToolCalls, callID)
			}

		case app.EventUsage:
			used := event.Usage.TotalTokens
			if used <= 0 {
				used = event.Usage.InputTokens + event.Usage.OutputTokens
			}
			size := 0
			s.mu.Lock()
			runner := s.runner
			s.mu.Unlock()
			if runner != nil {
				size = app.ModelContextWindow(runner)
			}
			if size <= 0 {
				size = 128000
			}
			return notifier(RPCNotification{
				JSONRPC: "2.0",
				Method:  "session/update",
				Params: map[string]any{
					"sessionId": s.id,
					"update": map[string]any{
						"sessionUpdate": "usage_update",
						"used":          used,
						"size":          size,
					},
				},
			})

		case app.EventCompleted:
			if event.Message.ToolCalls != nil || event.Text != "" {
				turnMessages = append(turnMessages, event.Message)
			}
		}
		return nil
	}

	result, err := s.runner.Run(promptCtx, history, sink)

	s.mu.Lock()
	wasCancelled := s.cancelled || promptCtx.Err() != nil
	if err != nil || wasCancelled {
		if result.ReplaySafe && len(result.Messages) > 0 {
			s.messages = append(s.messages, result.Messages...)
		} else if len(s.messages) > 0 && s.messages[len(s.messages)-1].Role == domain.RoleUser {
			last := len(s.messages) - 1
			s.messages[last] = domain.Message{}
			s.messages = s.messages[:last]
		}
	} else if len(result.Messages) > 0 {
		s.messages = append(s.messages, result.Messages...)
	} else if len(turnMessages) > 0 {
		s.messages = append(s.messages, turnMessages...)
	} else if assistantText.Len() > 0 || len(assistantCalls) > 0 {
		s.messages = append(s.messages, domain.Message{
			ID:        domain.NewMessageID(),
			Role:      domain.RoleAssistant,
			Content:   assistantText.String(),
			ToolCalls: toModelToolCalls(assistantCalls),
		})
	}
	s.messages = conversation.Retain(s.messages, s.retention)
	s.mu.Unlock()

	saveErr := s.saveStateDetached(promptCtx)
	if wasCancelled {
		if saveErr != nil {
			return SessionPromptResult{}, fmt.Errorf("save canceled session %q: %w", s.id, saveErr)
		}
		return SessionPromptResult{StopReason: StopReasonCancelled}, nil
	}
	if err != nil {
		if saveErr != nil {
			return SessionPromptResult{}, errors.Join(err, fmt.Errorf("save session %q: %w", s.id, saveErr))
		}
		return SessionPromptResult{}, err
	}
	if saveErr != nil {
		return SessionPromptResult{}, fmt.Errorf("save session %q: %w", s.id, saveErr)
	}

	messages := s.Messages()
	preview := session.Preview(session.FromModelMessages(messages))
	title := sessionListTitle(s.id, s.workspaceName, preview)
	updatedAt := time.Now().UTC().Format(time.RFC3339Nano)
	_ = notifier(RPCNotification{
		JSONRPC: "2.0",
		Method:  "session/update",
		Params: map[string]any{
			"sessionId": s.id,
			"update": map[string]any{
				"sessionUpdate": "session_info_update",
				"title":         title,
				"updatedAt":     updatedAt,
			},
		},
	})

	return SessionPromptResult{StopReason: StopReasonEndTurn}, nil
}

// Cancel interrupts an active prompt turn and its owned delegated children.
func (s *Session) Cancel() {
	s.mu.Lock()
	if !s.active {
		s.mu.Unlock()
		return
	}
	s.cancelled = true
	cancel := s.cancel
	turnID := s.activeTurnID
	agents := s.agents
	s.mu.Unlock()
	if turnID != "" {
		agents.CancelTurn(turnID, agent.CancelTurnAndChildren)
	}
	if cancel != nil {
		cancel()
	}
}

// WaitPrompt waits for an active prompt goroutine to finish or ctx to end.
func (s *Session) WaitPrompt(ctx context.Context) error {
	s.mu.Lock()
	done := s.promptDone
	s.mu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ReplayHistory streams previous conversation messages via session/update.
func (s *Session) ReplayHistory(notifier func(RPCNotification) error) error {
	if err := s.replayConversation(notifier); err != nil {
		return err
	}
	if err := s.emitTodoPlan(context.Background(), notifier); err != nil {
		return err
	}
	return s.replaySubagents(notifier)
}

func (s *Session) handleSlashCommand(
	ctx context.Context,
	userMsg domain.Message,
	cmd string,
	notifier func(RPCNotification) error,
) (bool, SessionPromptResult, error) {
	parts := strings.Fields(cmd)
	if len(parts) == 0 {
		return false, SessionPromptResult{}, nil
	}

	emitModeSwitch := func(modeID, message string) {
		_ = notifier(RPCNotification{
			JSONRPC: "2.0",
			Method:  "session/update",
			Params: map[string]any{
				"sessionId": s.id,
				"update": map[string]any{
					"sessionUpdate": "current_mode_update",
					"currentModeId": modeID,
				},
			},
		})
		_ = notifier(agentMessageNotification(s.id, message))
	}

	switch parts[0] {
	case "/new":
		s.mu.Lock()
		s.messages = nil
		s.mu.Unlock()
		if err := s.saveStateDetached(ctx); err != nil {
			return true, SessionPromptResult{}, fmt.Errorf("save session %q: %w", s.id, err)
		}
		_ = notifier(agentMessageNotification(s.id, "Started fresh conversation thread."))
		return true, SessionPromptResult{StopReason: StopReasonEndTurn}, nil

	case "/mode":
		if len(parts) > 1 {
			mode, err := permission.ParseMode(parts[1])
			if err == nil {
				s.service.SetMode(mode)
				emitModeSwitch(mode.String(), fmt.Sprintf("Switched permission mode to **%s**.", mode.String()))
				return true, SessionPromptResult{StopReason: StopReasonEndTurn}, nil
			}
		}
	case "/ask":
		s.service.SetMode(permission.ModeAsk)
		emitModeSwitch("ask", "Switched to **ask** mode.")
		return true, SessionPromptResult{StopReason: StopReasonEndTurn}, nil

	case "/plan":
		s.service.SetMode(permission.ModeDeny)
		emitModeSwitch("plan", "Switched to read-only **plan** mode.")
		return true, SessionPromptResult{StopReason: StopReasonEndTurn}, nil

	case "/always-approve":
		s.service.SetMode(permission.ModeAlwaysApprove)
		emitModeSwitch("always-approve", "Switched to **always-approve** mode.")
		return true, SessionPromptResult{StopReason: StopReasonEndTurn}, nil

	case "/skills":
		if len(parts) == 1 {
			if s.skillRegistry == nil {
				_ = notifier(agentMessageNotification(s.id, "No skill registry configured."))
				return true, SessionPromptResult{StopReason: StopReasonEndTurn}, nil
			}
			skills := s.skillRegistry.List()
			if len(skills) == 0 {
				_ = notifier(agentMessageNotification(s.id, "No agent skills discovered."))
				return true, SessionPromptResult{StopReason: StopReasonEndTurn}, nil
			}
			var b strings.Builder
			b.WriteString("Available skills:\n")
			for _, sk := range skills {
				marker := "[ ]"
				if s.skillRegistry.IsActivated(sk.Name) {
					marker = "[active]"
				}
				fmt.Fprintf(&b, "- %s **%s**", marker, sk.Name)
				if sk.Scope != "" {
					fmt.Fprintf(&b, " (%s)", sk.Scope)
				}
				if desc := strings.TrimSpace(sk.Description); desc != "" {
					fmt.Fprintf(&b, " — %s", desc)
				}
				b.WriteByte('\n')
			}
			_ = notifier(agentMessageNotification(s.id, strings.TrimRight(b.String(), "\n")))
			return true, SessionPromptResult{StopReason: StopReasonEndTurn}, nil
		}
		if s.skillRegistry == nil {
			return true, SessionPromptResult{}, fmt.Errorf("skill registry is unavailable")
		}
		action := strings.ToLower(parts[1])
		target := parts[1]
		toggleMode := false
		if action == "toggle" && len(parts) > 2 {
			target = parts[2]
			toggleMode = true
		}
		if toggleMode {
			active, err := s.skillRegistry.Toggle(target)
			if err != nil {
				return true, SessionPromptResult{}, err
			}
			_ = s.saveStateDetached(ctx)
			state := "deactivated"
			if active {
				state = "activated"
			}
			_ = notifier(agentMessageNotification(s.id, fmt.Sprintf("Skill **%s** %s.", target, state)))
			return true, SessionPromptResult{StopReason: StopReasonEndTurn}, nil
		}
		if _, ok := s.skillRegistry.Lookup(target); !ok {
			return true, SessionPromptResult{}, fmt.Errorf("skill %q not found", target)
		}
		if err := s.skillRegistry.Activate(target); err != nil {
			return true, SessionPromptResult{}, err
		}
		_ = s.saveStateDetached(ctx)
		_ = notifier(agentMessageNotification(s.id, fmt.Sprintf("Activated skill **%s**.", target)))
		return true, SessionPromptResult{StopReason: StopReasonEndTurn}, nil

	case "/skill":
		if len(parts) < 2 || strings.TrimSpace(parts[1]) == "" {
			return true, SessionPromptResult{}, fmt.Errorf("usage: /skill <name>")
		}
		if s.skillRegistry == nil {
			return true, SessionPromptResult{}, fmt.Errorf("skill registry is unavailable")
		}
		target := strings.TrimSpace(parts[1])
		if _, ok := s.skillRegistry.Lookup(target); !ok {
			return true, SessionPromptResult{}, fmt.Errorf("skill %q not found", target)
		}
		if err := s.skillRegistry.Activate(target); err != nil {
			return true, SessionPromptResult{}, err
		}
		_ = s.saveStateDetached(ctx)
		_ = notifier(agentMessageNotification(s.id, fmt.Sprintf("Activated skill **%s**.", target)))
		return true, SessionPromptResult{StopReason: StopReasonEndTurn}, nil

	case "/reasoning", "/thinking":
		if len(parts) == 1 {
			label := "auto"
			if effort := s.ReasoningEffort(); effort != domain.ReasoningDefault {
				label = string(effort)
			}
			_ = notifier(agentMessageNotification(s.id, "Reasoning override: **"+label+"**."))
			return true, SessionPromptResult{StopReason: StopReasonEndTurn}, nil
		}
		effort, err := domain.ParseReasoningEffort(parts[1])
		if err != nil {
			return true, SessionPromptResult{}, fmt.Errorf("invalid reasoning effort: use auto, none, minimal, low, medium, high, xhigh, or max")
		}
		if err := s.SetReasoningEffort(effort); err != nil {
			return true, SessionPromptResult{}, err
		}
		if err := s.saveStateDetached(ctx); err != nil {
			return true, SessionPromptResult{}, fmt.Errorf("save session %q: %w", s.id, err)
		}
		label := "auto"
		if effort != domain.ReasoningDefault {
			label = string(effort)
		}
		_ = notifier(agentMessageNotification(s.id, "Reasoning override set to **"+label+"**."))
		return true, SessionPromptResult{StopReason: StopReasonEndTurn}, nil

	case "/call":
		body := strings.TrimSpace(strings.TrimPrefix(cmd, "/"))
		cmdParts := strings.SplitN(body, " ", 3)
		if len(cmdParts) < 2 || strings.TrimSpace(cmdParts[1]) == "" {
			return true, SessionPromptResult{}, fmt.Errorf("usage: /call <tool> <json>")
		}
		toolName := strings.TrimSpace(cmdParts[1])
		arguments := "{}"
		if len(cmdParts) == 3 && strings.TrimSpace(cmdParts[2]) != "" {
			arguments = strings.TrimSpace(cmdParts[2])
		}

		s.mu.Lock()
		s.nextID++
		callID := fmt.Sprintf("acp-%d", s.nextID)
		s.mu.Unlock()

		call, err := tool.NewCall(callID, toolName, json.RawMessage(arguments))
		if err != nil {
			return true, SessionPromptResult{}, err
		}

		locations := LocationsForToolCallInDir(call, s.cwd)
		payload := map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    call.ID,
			"name":          call.Name,
			"title":         TitleForToolCall(call),
			"kind":          string(ToolKindForCall(call)),
			"status":        string(ToolCallStatusInProgress),
			"rawInput":      call.Arguments,
		}
		if len(locations) > 0 {
			payload["locations"] = locations
		}
		if err := notifier(RPCNotification{
			JSONRPC: "2.0",
			Method:  "session/update",
			Params: map[string]any{
				"sessionId": s.id,
				"update":    payload,
			},
		}); err != nil {
			return true, SessionPromptResult{}, fmt.Errorf("notify tool call %q: %w", call.ID, err)
		}

		result, callErr := s.service.Call(ctx, call)
		if err := s.notifyToolCallUpdateForSession(notifier, &call, result, callErr); err != nil {
			return true, SessionPromptResult{}, err
		}
		if call.Name == tool.NameTodo {
			if err := s.emitTodoPlan(ctx, notifier); err != nil {
				return true, SessionPromptResult{}, err
			}
		}

		s.mu.Lock()
		wasCancelled := s.cancelled || ctx.Err() != nil
		s.mu.Unlock()
		if wasCancelled {
			return true, SessionPromptResult{StopReason: StopReasonCancelled}, nil
		}

		output := result.Output
		if output == "" && callErr != nil {
			output = callErr.Error()
		}
		if output != "" {
			_ = notifier(RPCNotification{
				JSONRPC: "2.0",
				Method:  "session/update",
				Params: map[string]any{
					"sessionId": s.id,
					"update": map[string]any{
						"sessionUpdate": "agent_message_chunk",
						"content": map[string]any{
							"type": string(BlockTypeText),
							"text": output,
						},
					},
				},
			})
		}

		s.mu.Lock()
		s.messages = append(s.messages,
			userMsg,
			domain.Message{
				ID:   domain.NewMessageID(),
				Role: domain.RoleAssistant,
				ToolCalls: []domain.ToolCall{
					{
						ID:        call.ID,
						Name:      call.Name,
						Arguments: call.Arguments,
					},
				},
			},
			domain.Message{
				ID:         domain.NewMessageID(),
				Role:       domain.RoleTool,
				ToolCallID: call.ID,
				ToolName:   call.Name,
				Content:    result.Output,
			},
		)
		s.messages = conversation.Retain(s.messages, s.retention)
		s.mu.Unlock()
		if err := s.saveStateDetached(ctx); err != nil {
			return true, SessionPromptResult{}, fmt.Errorf("save session %q: %w", s.id, err)
		}

		if callErr != nil {
			return true, SessionPromptResult{}, callErr
		}
		return true, SessionPromptResult{StopReason: StopReasonEndTurn}, nil
	}

	return false, SessionPromptResult{}, nil
}

func agentMessageNotification(sessionID, text string) RPCNotification {
	return RPCNotification{
		JSONRPC: "2.0", Method: "session/update",
		Params: map[string]any{
			"sessionId": sessionID,
			"update": map[string]any{
				"sessionUpdate": "agent_message_chunk",
				"content":       map[string]any{"type": string(BlockTypeText), "text": text},
			},
		},
	}
}

func notifyToolCallUpdate(
	notifier func(RPCNotification) error,
	sessionID string,
	callID string,
	result tool.Result,
	callErr error,
) error {
	return notifyToolCallUpdatePayload(notifier, sessionID, callID, nil, result, callErr, "", false)
}

func (s *Session) notifyToolCallUpdateForSession(
	notifier func(RPCNotification) error,
	call *tool.Call,
	result tool.Result,
	callErr error,
) error {
	if call == nil {
		return invalidParamsf("tool call update requires call identity")
	}
	supportsSubagents := s.supportsSubagentUpdates()
	if supportsSubagents && call.Name == tool.NameSubagent {
		agentID := structuredString(result.StructuredOutput, "sessionID", "sessionId", "agentId", "agent_id")
		var args map[string]json.RawMessage
		if json.Unmarshal(call.Arguments, &args) == nil && agentID == "" {
			agentID = stringArgument(args, "sessionID", "sessionId", "agentId", "agent_id")
		}
		if agentID != "" {
			status, found := s.subagentStatus(agentID)
			label, task, state := "", "", "running"
			if found {
				label = string(status.Profile)
				if strings.TrimSpace(status.Agent) != "" {
					label = status.Agent
				}
				task = status.Task
				if strings.TrimSpace(status.Description) != "" {
					task = status.Description
				}
				state = string(status.State)
			}
			if err := s.ensureSubagentAnnounced(notifier, agentID, label, task, state, ""); err != nil {
				return err
			}
			if err := s.ensureSubagentInitialMessage(notifier, agentID, task); err != nil {
				return err
			}
			followUp := strings.TrimSpace(stringArgument(args, "sessionID", "sessionId")) != ""
			if strings.EqualFold(strings.TrimSpace(stringArgument(args, "action")), "message") {
				followUp = true
			}
			if followUp && result.Failure == nil && callErr == nil {
				message := strings.TrimSpace(singleLineArgument(args, "prompt"))
				if message == "" {
					message = strings.TrimSpace(singleLineArgument(args, "message"))
				}
				// A completed child receives a continuation worker whose task is
				// the follow-up message; its initial message already carries it.
				// Existing active children need the follow-up emitted explicitly.
				if message != "" && strings.TrimSpace(task) != message {
					if err := s.emitInterSessionMessage(notifier, s.id, agentID, message); err != nil {
						return err
					}
				}
			}
		}
	}
	return notifyToolCallUpdatePayload(notifier, s.id, call.ID, call, result, callErr, s.cwd, supportsSubagents)
}

func notifyToolCallUpdatePayload(
	notifier func(RPCNotification) error,
	sessionID string,
	callID string,
	call *tool.Call,
	result tool.Result,
	callErr error,
	cwd string,
	supportsSubagents bool,
) error {
	status := ToolCallStatusCompleted
	if result.Failure != nil || result.Denied || callErr != nil {
		status = ToolCallStatusFailed
	}
	text := result.Output
	if text == "" && result.Failure != nil {
		text = result.Failure.Message
	}
	if text == "" && callErr != nil {
		text = callErr.Error()
	}
	resultForContent := result
	resultForContent.Output = text
	update := map[string]any{
		"sessionUpdate": "tool_call_update",
		"toolCallId":    callID,
		"status":        string(status),
		"content":       toolCallContentForResult(call, resultForContent, cwd, supportsSubagents),
	}
	if rawOutput := rawOutputForResult(result); rawOutput != nil {
		update["rawOutput"] = rawOutput
	}
	return notifier(RPCNotification{
		JSONRPC: "2.0",
		Method:  "session/update",
		Params:  map[string]any{"sessionId": sessionID, "update": update},
	})
}

func (s *Session) saveStateDetached(parent context.Context) error {
	ctx, cancel := contextutil.DetachedTimeout(parent, sessionPersistenceTimeout)
	defer cancel()
	return s.saveState(ctx)
}

func (s *Session) saveState(ctx context.Context) error {
	if s.sessionService == nil {
		return nil
	}
	s.mu.Lock()
	messages := domain.SnapshotMessages(s.messages)
	reasoningEffort := s.reasoningEffort
	stateRevision := s.stateRevision
	title := s.title
	systemPrompt := s.systemPrompt
	s.mu.Unlock()
	reasoningSetting := "auto"
	if reasoningEffort != domain.ReasoningDefault {
		reasoningSetting = string(reasoningEffort)
	}
	runtimeSettings := sessionRuntimeFor(s)
	var activeSkills []string
	if s.skillRegistry != nil {
		activeSkills = s.skillRegistry.ActivatedList()
	}

	err := s.sessionService.Save(ctx, s.id, session.State{
		SessionID:          s.id,
		Revision:           stateRevision,
		WorkspaceKey:       s.workspaceKey,
		WorkspaceName:      s.workspaceName,
		WorkspacePath:      s.cwd,
		Title:              title,
		ClientSystemPrompt: systemPrompt,
		PermissionMode:     s.service.Mode().String(),
		ActiveSkills:       activeSkills,
		ModelProvider:      runtimeSettings.Provider,
		ModelID:            runtimeSettings.Model,
		ReasoningEffort:    reasoningSetting,
		LowConcurrencyMode: runtimeSettings.LowConcurrency,
		Messages:           session.FromModelMessages(messages),
		UpdatedAt:          time.Now().UTC(),
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.stateRevision == stateRevision {
		s.stateRevision = stateRevision + 1
	}
	s.mu.Unlock()
	return nil
}

func toModelToolCalls(calls []tool.Call) []domain.ToolCall {
	if len(calls) == 0 {
		return nil
	}
	out := make([]domain.ToolCall, 0, len(calls))
	for _, call := range calls {
		out = append(out, domain.ToolCall{
			ID:        call.ID,
			Name:      call.Name,
			Arguments: call.Arguments,
		})
	}
	return out
}

// WriteJSON sends a line-delimited JSON payload safely to writer.
func WriteJSON(output io.Writer, mu *sync.Mutex, value any) error {
	payload, err := jsonMarshal(value)
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	mu.Lock()
	defer mu.Unlock()
	_, err = output.Write(payload)
	return err
}

func jsonMarshal(v any) ([]byte, error) {
	return json.Marshal(v)
}
