package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/state/runtimeui"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	corememory "github.com/phongsathornpt/protonman/apps/cli/internal/core/memory"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelcatalog"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

type toolResultMsg struct {
	call   tool.Call
	result tool.Result
	err    error
}

func (m *bubbleModel) startTool(call tool.Call) tea.Cmd {
	slog.DebugContext(m.ctx, "tui direct tool started", "call_id", call.ID, "tool_name", call.Name, "argument_bytes", len(call.Arguments))
	m.conversation.AppendMessages(domain.Message{ID: domain.NewMessageID(), Role: domain.RoleAssistant, ToolCalls: []domain.ToolCall{{ID: call.ID, Name: call.Name, Arguments: append([]byte(nil), call.Arguments...)}}})
	ctx, cancel := context.WithCancel(m.ctx)
	m.turnModelState.beginTool("running "+call.Name, time.Now(), cancel)
	m.appendToolCall(call)
	m.requestRelayout()
	return func() tea.Msg {
		defer cancel()
		startedAt := time.Now()
		result, callErr := m.service.Call(ctx, call)
		attrs := []any{"call_id", call.ID, "tool_name", call.Name, "duration_ms", time.Since(startedAt).Milliseconds(), "success", callErr == nil, "error_type", errorType(callErr)}
		if result.Failure != nil {
			attrs = append(attrs, "error_code", result.Failure.Code)
		}
		slog.DebugContext(ctx, "tui direct tool worker returned", attrs...)
		return toolResultMsg{call: call, result: result, err: callErr}
	}
}

func (m *bubbleModel) appendModelToolResult(call tool.Call, result tool.Result) {
	if result.CallID == "" {
		result.CallID = call.ID
	}
	if result.ToolName == "" {
		result.ToolName = call.Name
	}
	content, err := json.Marshal(result.ModelPayload())
	if err != nil {
		content = []byte(fmt.Sprintf(`{"call_id":%q,"tool_name":%q,"error":{"code":"execution_error","message":%q}}`, call.ID, call.Name, err.Error()))
	}
	m.conversation.AppendMessages(domain.Message{ID: domain.NewMessageID(), Role: domain.RoleTool, Content: string(content), ToolCallID: result.CallID, ToolName: result.ToolName})
}

func (m *bubbleModel) reconfigureRunner() {
	if m.activeModel == "" || m.service == nil {
		m.runner = nil
		m.syncPromptPlaceholder()
		return
	}
	provName := m.activeProvider
	if provName == "" {
		provName = modelconfig.DefaultOpenCodeName
	}
	prov, ok := m.providers[strings.ToLower(provName)]
	hasValidAuth := ok && modelconfig.ProviderHasUsableAuth(provName, prov.BaseURL, prov.APIKey)
	if !hasValidAuth {
		loaded, err := m.application.Providers.LoadConfigured(m.ctx, m.workDir)
		if err == nil {
			if m.providers == nil {
				m.providers = make(map[string]modelconfig.Provider)
			}
			for key, value := range loaded {
				m.providers[key] = value
			}
			prov, ok = m.providers[strings.ToLower(provName)]
			hasValidAuth = ok && modelconfig.ProviderHasUsableAuth(provName, prov.BaseURL, prov.APIKey)
		}
	}
	if !hasValidAuth {
		m.runner = nil
		m.syncPromptPlaceholder()
		return
	}
	sessID := m.sessionID
	if sessID == "" && m.workDir != "" {
		sessID = "workspace-" + m.workDir
	}
	// Keep root durable-memory retrieval/extraction bound to the session that is
	// actually active. A no-op when the app factory does not own root memory.
	app.BindRootMemory(m.application.ModelFactory, m.sessionID, m.workspaceKey)
	app.ObserveRootMemory(m.application.ModelFactory, m.queueMemoryActivity)
	var remote *modelcatalog.RemoteModel
	if resolved, ok := m.activeRemoteModel(); ok {
		remote = &resolved
	}
	conversation, err := app.BuildConversation(m.service, m.skills, m.agents, app.ConversationSpec{ProviderName: provName, ProviderType: prov.Type, BaseURL: prov.BaseURL, APIKey: prov.APIKey, ModelID: m.activeModel, SessionID: sessID, Workspace: m.workDir, ActiveGoal: m.activeGoal, AgentProfile: m.agentProfile, ReasoningEffort: m.reasoningEffort, MaxToolCalls: m.maxToolCalls, RequestTimeout: m.runtimeConfig.ModelRequestTimeout, TurnTimeout: m.runtimeConfig.TurnTimeout, RoundTimeout: m.runtimeConfig.RoundTimeout, ModelFactory: m.application.ModelFactory, RemoteModel: remote, LowConcurrency: m.lowConcurrencyMode})
	if err != nil {
		m.appendError("failed to configure model runner: " + err.Error())
		m.runner = nil
		m.syncPromptPlaceholder()
		return
	}
	if conversation != nil {
		m.runner = conversation
		m.syncPromptPlaceholder()
	}
}

func (m *bubbleModel) queueMemoryActivity(activity corememory.Activity) {
	if m == nil || m.memoryActivities == nil {
		return
	}
	if m.ctx == nil {
		m.memoryActivities <- activity
		return
	}
	select {
	case m.memoryActivities <- activity:
	case <-m.ctx.Done():
	}
}

func (m *bubbleModel) setPermissionMode(mode permission.Mode) error {
	if err := m.service.SetMode(mode); err != nil {
		return err
	}
	m.agents.SetPermissionMode(mode)
	m.syncPromptPlaceholder()
	return nil
}

func (m *bubbleModel) syncPromptPlaceholder() {
	if m == nil || m.panes.bottom == nil {
		return
	}
	if m.panes.bottom.bashMode() {
		m.panes.bottom.setPlaceholder("Run workspace shell command…")
		return
	}
	if m.busy {
		if runtimeui.IsCanceling(m.activity) {
			m.panes.bottom.setPlaceholder("Canceling active turn…")
			return
		}
		m.panes.bottom.setPlaceholder("Type to queue for the next turn…")
		return
	}
	m.panes.bottom.setPlaceholder(promptPlaceholder(m.runner != nil))
}
