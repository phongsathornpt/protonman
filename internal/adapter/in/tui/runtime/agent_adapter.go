package runtime

import (
	"fmt"
	"github.com/phongsathornpt/protonman/internal/adapter/in/tui/runtime/paneutil"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/phongsathornpt/protonman/internal/adapter/in/tui/state/agentui"
	agentpane "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/pane/agent"
	"github.com/phongsathornpt/protonman/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/internal/core/tool"
	"github.com/phongsathornpt/protonman/internal/feature/agent"
	"github.com/phongsathornpt/protonman/pkg/proton-sdk/domain"
)

const agentsViewID = "agents"

type AgentActivity = agentui.Activity

type agentRuntimeState struct {
	state                          agentui.RuntimeState
	reasoningPreference            domain.ReasoningEffort
	reasoningPreferenceSet         bool
	reasoningPreferenceSource      reasoningPreferenceSource
	reasoningCompatibilityFallback bool
}

func newAgentRuntimeState(cfg config.AgentConfig, configured bool) agentRuntimeState {
	state := agentRuntimeState{state: agentui.NewRuntimeState(cfg, configured)}
	if configured {
		state.reasoningPreference = cfg.ReasoningEffort
		state.reasoningPreferenceSet = true
	}
	return state
}

func (s agentRuntimeState) apply(m *bubbleModel) {
	if m == nil {
		return
	}
	m.maxToolCalls = s.state.MaxToolCalls
	m.agentProfile = s.state.Profile
	m.subagentsEnabled = s.state.SubagentsEnabled
	m.reasoningEffort = s.state.ReasoningEffort
	m.reasoningPreference = s.reasoningPreference
	m.reasoningPreferenceSet = s.reasoningPreferenceSet
	m.reasoningPreferenceSource = s.reasoningPreferenceSource
	m.reasoningCompatibilityFallback = s.reasoningCompatibilityFallback
	m.agents.SetEnabled(s.state.SubagentsEnabled)
}

func (s *agentRuntimeState) capture(m *bubbleModel) {
	if s == nil || m == nil {
		return
	}
	s.state.MaxToolCalls = m.maxToolCalls
	s.state.Profile = m.agentProfile
	s.state.SubagentsEnabled = m.subagentsEnabled
	s.state.ReasoningEffort = m.reasoningEffort
	s.reasoningPreference = m.reasoningPreference
	s.reasoningPreferenceSet = m.reasoningPreferenceSet
	s.reasoningPreferenceSource = m.reasoningPreferenceSource
	s.reasoningCompatibilityFallback = m.reasoningCompatibilityFallback
}

func agentActivityFromEvent(ev agent.Event) AgentActivity { return agentui.ActivityFromEvent(ev) }

func (m *bubbleModel) rememberAgentRun(call tool.Call) {
	m.agentHistory.RememberRun(call)
}

func (m *bubbleModel) touchAgentOperation(name string, call tool.Call) {
	m.agentHistory.TouchOperation(name, call, m.ensureHistoryState())
}

func (m *bubbleModel) applyAgentToolResult(name string, result tool.Result, body string) bool {
	return m.agentHistory.ApplyToolResult(name, result, body, m.ensureHistoryState())
}

func (m *bubbleModel) syncAgentRunSnapshot(agentID string) {
	m.agentHistory.SyncSnapshot(agentID, m.agentSnapshot, m.ensureHistoryState())
}

func (m *bubbleModel) applyAgentToolFailure(name string, result tool.Result, err error) bool {
	return m.agentHistory.ApplyToolFailure(name, result, err, m.ensureHistoryState())
}

type agentsPaneView struct{}

func (*agentsPaneView) ID() string                             { return agentsViewID }
func (*agentsPaneView) PresentationMode() panePresentationMode { return paneBelowComposer }
func (*agentsPaneView) HandlePaneKey(_ paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	if key.Matches(message, paneutil.Keys.Close, paneutil.Keys.Confirm) {
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: agentsViewID}}
	}
	return paneKeyResult{}
}
func (*agentsPaneView) Render(ctx paneRenderContext) string {
	rows := agentInspectionRows(ctx)
	if len(rows) > 0 {
		rows = rows[1:]
	}
	help := ""
	if layoutModeForHeight(ctx.height) != layoutTiny {
		help = paneKeyboardHelp(ctx.width-4, "esc/q", "Go Back")
	}
	title := "Agents"
	if count := len(ctx.agentSnapshot); count > 0 {
		title = fmt.Sprintf("Agents · %d retained", count)
	}
	status := "subagents enabled"
	if !ctx.subagentsEnabled {
		status = "subagents disabled"
	}
	return renderModalRows(ctx, accentAssistant, paneSection(title, rows, help, status, ctx.width))
}
func agentInspectionRows(ctx paneRenderContext) []string {
	return agentpane.AgentRows(agentpane.AgentsSnapshot{Width: ctx.width, Height: ctx.height, Retained: ctx.agentSnapshot, SubagentsEnabled: ctx.subagentsEnabled, Activity: ctx.agentActivity})
}
func (m *bubbleModel) openAgentsPane() tea.Cmd {
	if m.panes.bottom.has(agentsViewID) {
		m.panes.bottom.remove(agentsViewID)
	} else {
		if m.agents.Available() {
			m.syncAgentSnapshot()
		}
		m.panes.bottom.push(&agentsPaneView{})
	}
	m.requestRelayout()
	return nil
}
