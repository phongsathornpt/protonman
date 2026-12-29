package runtime

import (
	"context"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/paneutil"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/state/agentui"
	tuihistory "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/history"
	agentpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/agent"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/toolview"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/appconfig"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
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

func newAgentRuntimeState(cfg appconfig.AgentConfig, configured bool) agentRuntimeState {
	defaults := agentui.RuntimeDefaults{
		MaxToolCalls:     cfg.MaxToolCalls,
		Profile:          cfg.Profile,
		SubagentsEnabled: cfg.SubagentsEnabled,
		ReasoningEffort:  cfg.ReasoningEffort,
	}
	state := agentRuntimeState{state: agentui.NewRuntimeState(defaults, configured)}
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

type historyRunStore struct {
	state *tuihistory.HistoryState
}

func (s historyRunStore) AgentRun(agentID string) (agentui.RunRecord, bool) {
	cell := s.state.AgentRun(agentID)
	if cell == nil {
		return agentui.RunRecord{}, false
	}
	return agentui.RunRecord{
		AgentID:    cell.AgentID,
		Profile:    cell.Profile,
		Task:       cell.Task,
		State:      cell.State,
		Summary:    cell.Summary,
		Reason:     cell.Reason,
		Activity:   cell.Activity,
		StartedAt:  cell.StartedAt,
		FinishedAt: cell.FinishedAt,
	}, true
}

func (s historyRunStore) AppendRun(rec agentui.RunRecord) {
	cell := &tuihistory.AgentRunCell{
		AgentID:    rec.AgentID,
		Profile:    rec.Profile,
		Task:       rec.Task,
		State:      rec.State,
		Summary:    rec.Summary,
		Reason:     rec.Reason,
		Activity:   rec.Activity,
		StartedAt:  rec.StartedAt,
		FinishedAt: rec.FinishedAt,
	}
	s.state.Append(cell)
}

func (s historyRunStore) UpdateRun(rec agentui.RunRecord) {
	updated := s.state.UpdateAgentRun(rec.AgentID, func(cell *tuihistory.AgentRunCell) bool {
		changed := cell.Profile != rec.Profile ||
			cell.Task != rec.Task ||
			cell.State != rec.State ||
			cell.Summary != rec.Summary ||
			cell.Reason != rec.Reason ||
			cell.Activity != rec.Activity ||
			!cell.StartedAt.Equal(rec.StartedAt) ||
			!cell.FinishedAt.Equal(rec.FinishedAt)
		cell.Profile = rec.Profile
		cell.Task = rec.Task
		cell.State = rec.State
		cell.Summary = rec.Summary
		cell.Reason = rec.Reason
		cell.Activity = rec.Activity
		cell.StartedAt = rec.StartedAt
		cell.FinishedAt = rec.FinishedAt
		return changed
	})
	if !updated {
		s.AppendRun(rec)
	}
}

func (s historyRunStore) DiscardToolCall(callID string, name string) {
	s.state.DiscardToolCall(callID, name)
}

func agentActivityFromEvent(ev agent.Event) AgentActivity {
	return agentui.ActivityFromEvent(ev, toolview.ExtractTarget)
}

func (m *bubbleModel) rememberAgentRun(call tool.Call) {
	m.agentHistory.RememberRun(call)
}

func (m *bubbleModel) touchAgentOperation(name string, call tool.Call) {
	m.agentHistory.TouchOperation(name, call, historyRunStore{state: m.ensureHistoryState()})
}

func (m *bubbleModel) applyAgentToolResult(name string, result tool.Result, body string) bool {
	return m.agentHistory.ApplyToolResult(name, result, body, historyRunStore{state: m.ensureHistoryState()})
}

func (m *bubbleModel) applyAgentToolFailure(name string, result tool.Result, err error) bool {
	return m.agentHistory.ApplyToolFailure(name, result, err, historyRunStore{state: m.ensureHistoryState()})
}

func populateAgentSnapshotMeta(snap agentpane.AgentsSnapshot) agentpane.AgentsSnapshot {
	snap.StatusLegend = agentui.LegendCompact()
	snap.IntegratedLabel = agentui.ActivityIntegrated.Label()
	if len(snap.Retained) > 0 {
		defaults := make(map[string]string, len(snap.Retained))
		for _, st := range snap.Retained {
			defaults[st.ID] = agentui.ActivityForState(st.Profile, st.State).String()
		}
		snap.DefaultActivity = defaults
	}
	return snap
}

type agentsPaneView struct {
	selected     int
	expandedID   string
	scrollOffset int
	messaging    bool
	messageDraft string
	statusNote   string
	cancelAgent  func(id string) error
	sendMessage  func(id, text string) tea.Cmd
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

type agentMessageSentMsg struct {
	id  string
	err error
}

func (v *agentsPaneView) HandlePaneKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	all := orderedAgentsList(ctx.agentSnapshot)
	if v.messaging {
		next, act := paneutil.ApplyDraftKey(v.messageDraft, message)
		switch act {
		case paneutil.DraftCancel:
			v.messaging, v.messageDraft = false, ""
		case paneutil.DraftSubmit:
			text := strings.TrimSpace(v.messageDraft)
			var cmd tea.Cmd
			if text != "" && len(all) > 0 && v.sendMessage != nil {
				sel := min(max(0, v.selected), len(all)-1)
				cmd = v.sendMessage(all[sel].ID, text)
				v.statusNote = "sending message to " + all[sel].ID
			}
			v.messaging, v.messageDraft = false, ""
			return paneKeyResult{handled: true, cmd: cmd}
		default:
			v.messageDraft = next
		}
		return paneKeyResult{handled: true}
	}
	if key.Matches(message, paneutil.Keys.Close) || message.String() == "q" {
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: agentsViewID}}
	}
	switch message.String() {
	case "up", "k":
		if v.selected > 0 {
			v.selected--
		}
		v.statusNote = ""
		return paneKeyResult{handled: true}
	case "down", "j":
		if v.selected < len(all)-1 {
			v.selected++
		}
		v.statusNote = ""
		return paneKeyResult{handled: true}
	case "pgup":
		v.scrollOffset = max(0, v.scrollOffset-paneutil.PageStep(ctx.height))
		return paneKeyResult{handled: true}
	case "pgdown":
		v.scrollOffset += paneutil.PageStep(ctx.height)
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
	case "x":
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
	case "m":
		if len(all) > 0 && v.sendMessage != nil {
			v.messaging = true
			v.messageDraft = ""
			v.statusNote = ""
		}
		return paneKeyResult{handled: true}
	}
	return paneKeyResult{handled: true}
}

func (v *agentsPaneView) HandlePanePaste(_ paneRenderContext, message tea.PasteMsg) paneKeyResult {
	if !v.messaging {
		return paneKeyResult{}
	}
	paneutil.AppendSingleLinePaste(&v.messageDraft, message)
	return paneKeyResult{handled: true}
}

func (v *agentsPaneView) Render(ctx paneRenderContext) string {
	statusNote := v.statusNote
	if v.messaging {
		target := "agent"
		if all := orderedAgentsList(ctx.agentSnapshot); len(all) > 0 {
			target = all[min(max(0, v.selected), len(all)-1)].ID
		}
		statusNote = "Message " + target + ": " + v.messageDraft + "█  (enter send · esc cancel)"
	}
	rows := agentpane.AgentRows(populateAgentSnapshotMeta(agentpane.AgentsSnapshot{
		Width:            ctx.width,
		Height:           ctx.height,
		Retained:         ctx.agentSnapshot,
		SubagentsEnabled: ctx.subagentsEnabled,
		Activity:         ctx.agentActivity,
		Selected:         v.selected,
		ExpandedID:       v.expandedID,
		ScrollOffset:     v.scrollOffset,
		StatusNote:       statusNote,
	}))
	if layoutModeForHeight(ctx.height) != layoutTiny {
		help := ""
		if len(ctx.agentSnapshot) > 0 {
			help = tuistyle.BodyStyle.Bold(true).Render("Keyboard: ") +
				tuistyle.FocusStyle.Render("↑/↓/j/k") + mutedStyle.Render(" navigate  ") +
				tuistyle.FocusStyle.Render("enter") + mutedStyle.Render(" inspect  ") +
				tuistyle.FocusStyle.Render("x") + mutedStyle.Render(" cancel  ") +
				tuistyle.FocusStyle.Render("m") + mutedStyle.Render(" message  ") +
				tuistyle.FocusStyle.Render("esc/q") + mutedStyle.Render(" back")
		} else {
			help = paneKeyboardHelp(ctx.width-4, "esc/q", "Go Back")
		}
		rows = append(rows, "", help)
	}
	return renderWideSettingsCard(ctx, accentAssistant, rows)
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
			sendMessage: func(id, text string) tea.Cmd {
				agents := m.agents
				sendCtx := m.ctx
				if sendCtx == nil {
					sendCtx = context.Background()
				}
				return func() tea.Msg {
					_, err := agents.SendMessage(sendCtx, id, text)
					return agentMessageSentMsg{id: id, err: err}
				}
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
