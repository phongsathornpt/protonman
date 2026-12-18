package runtime

import (
	"github.com/phongsathornpt/protonman/internal/adapter/in/tui/runtime/paneutil"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/phongsathornpt/protonman/internal/adapter/in/tui/state/agentui"
	agentpane "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/pane/agent"
	tuistyle "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/style"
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

type agentsPaneView struct {
	selected     int
	expandedID   string
	scrollOffset int
	statusNote   string
	cancelAgent  func(id string) error
	refresh      func()
}

func (*agentsPaneView) ID() string                             { return agentsViewID }
func (*agentsPaneView) PresentationMode() panePresentationMode { return paneBelowComposer }

func orderedAgentsList(snapshot []agent.AgentStatus) []agent.AgentStatus {
	live, done := agentpane.OrderedAgents(snapshot)
	all := make([]agent.AgentStatus, 0, len(live)+len(done))
	all = append(all, live...)
	all = append(all, done...)
	return all
}

func (v *agentsPaneView) HandlePaneKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	if key.Matches(message, paneutil.Keys.Close) || message.String() == "q" {
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: agentsViewID}}
	}
	all := orderedAgentsList(ctx.agentSnapshot)
	switch message.String() {
	case "up":
		if v.selected > 0 {
			v.selected--
		}
		v.statusNote = ""
		return paneKeyResult{handled: true}
	case "down":
		if v.selected < len(all)-1 {
			v.selected++
		}
		v.statusNote = ""
		return paneKeyResult{handled: true}
	case "pgup":
		v.scrollOffset = max(0, v.scrollOffset-max(1, ctx.height/3))
		return paneKeyResult{handled: true}
	case "pgdown":
		v.scrollOffset += max(1, ctx.height/3)
		return paneKeyResult{handled: true}
	case "enter":
		if len(all) == 0 {
			return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: agentsViewID}}
		}
		sel := min(max(0, v.selected), len(all)-1)
		id := all[sel].ID
		if v.expandedID == id {
			v.expandedID = ""
		} else {
			v.expandedID = id
		}
		return paneKeyResult{handled: true}
	case "k":
		if len(all) == 0 {
			return paneKeyResult{handled: true}
		}
		sel := min(max(0, v.selected), len(all)-1)
		target := all[sel]
		if target.State.Terminal() {
			v.statusNote = target.ID + " is already finished"
			return paneKeyResult{handled: true}
		}
		if v.cancelAgent != nil {
			if err := v.cancelAgent(target.ID); err != nil {
				v.statusNote = "cancel failed: " + err.Error()
			} else {
				v.statusNote = "cancel requested for " + target.ID
				if v.refresh != nil {
					v.refresh()
				}
			}
		}
		return paneKeyResult{handled: true}
	}
	return paneKeyResult{handled: true}
}

func (v *agentsPaneView) Render(ctx paneRenderContext) string {
	rows := agentpane.AgentRows(agentpane.AgentsSnapshot{
		Width:            ctx.width,
		Height:           ctx.height,
		Retained:         ctx.agentSnapshot,
		SubagentsEnabled: ctx.subagentsEnabled,
		Activity:         ctx.agentActivity,
		Selected:         v.selected,
		ExpandedID:       v.expandedID,
		ScrollOffset:     v.scrollOffset,
		StatusNote:       v.statusNote,
	})
	if layoutModeForHeight(ctx.height) != layoutTiny {
		help := ""
		if len(ctx.agentSnapshot) > 0 {
			help = tuistyle.BodyStyle.Bold(true).Render("Keyboard: ") +
				tuistyle.FocusStyle.Render("↑/↓") + mutedStyle.Render(" navigate  ") +
				tuistyle.FocusStyle.Render("enter") + mutedStyle.Render(" inspect  ") +
				tuistyle.FocusStyle.Render("k") + mutedStyle.Render(" cancel  ") +
				tuistyle.FocusStyle.Render("esc/q") + mutedStyle.Render(" back")
		} else {
			help = paneKeyboardHelp(ctx.width-4, "esc/q", "Go Back")
		}
		rows = append(rows, "", help)
	}
	return renderWideSettingsCard(ctx, accentAssistant, rows)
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
		m.panes.bottom.push(&agentsPaneView{
			cancelAgent: func(id string) error {
				return m.agents.CancelAgent(id)
			},
			refresh: func() {
				if m.agents.Available() {
					m.syncAgentSnapshot()
				}
			},
		})
	}
	m.requestRelayout()
	return nil
}
