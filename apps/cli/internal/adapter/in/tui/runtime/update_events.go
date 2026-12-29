package runtime

import (
	"context"
	"log/slog"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/state/agentui"
	tuihistory "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/history"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	questiontool "github.com/phongsathornpt/protonman/apps/cli/internal/core/question"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
)

func (m *bubbleModel) updateAgentLifecycle(message agentLifecycleMsg) tea.Cmd {
	if m.agentActivity == nil {
		m.agentActivity = make(map[string]AgentActivity)
	}
	var activity AgentActivity
	var deliveredActivity AgentActivity
	switch message.event.Kind {
	case agent.EventAgentQueued, agent.EventAgentStarted, agent.EventAgentProgress, agent.EventAgentResultAvailable:
		activity = agentActivityFromEvent(message.event)
		if activity.String() != "" {
			m.agentActivity[message.event.AgentID] = activity
		}
	case agent.EventAgentResultConsumed:
		if message.event.Err == nil {
			deliveredActivity = agentActivityFromEvent(message.event)
			m.agentActivity[message.event.AgentID] = deliveredActivity
		}
	case agent.EventAgentCompleted, agent.EventAgentFailed:
		delete(m.agentActivity, message.event.AgentID)
	}
	m.syncAgentSnapshot()
	var status *agent.AgentStatus
	for i := range m.agentSnapshot {
		if m.agentSnapshot[i].ID == message.event.AgentID {
			status = &m.agentSnapshot[i]
			break
		}
	}
	// Apply activity, step, snapshot fields, and delivery activity in a single
	// history scan and cache invalidation instead of up to 3 round trips.
	m.ensureHistoryState().UpdateAgentRun(message.event.AgentID, func(run *tuihistory.AgentRunCell) bool {
		changed := false
		if act := activity.String(); act != "" {
			if run.Activity != act {
				run.Activity = act
				changed = true
			}
			if message.event.Call != nil {
				run.AppendStep(tuihistory.AgentStepRecord{
					ToolName: message.event.Call.Name,
					Summary:  act,
					Duration: message.event.Duration,
					Err:      message.event.Err,
				})
				changed = true
			}
		}
		if status != nil {
			previousState := run.State
			if run.Profile != status.Profile {
				run.Profile = status.Profile
				changed = true
			}
			if strings.TrimSpace(status.Task) != "" && run.Task != status.Task {
				run.Task = status.Task
				changed = true
			}
			if run.State != status.State {
				run.State = status.State
				changed = true
			}
			if run.Reason != status.Reason {
				run.Reason = status.Reason
				changed = true
			}
			startedAt := status.StartedAt
			if startedAt.IsZero() {
				startedAt = status.StartTime
			}
			if !startedAt.IsZero() && !run.StartedAt.Equal(startedAt) {
				run.StartedAt = startedAt
				changed = true
			}
			if !status.FinishedAt.IsZero() && !run.FinishedAt.Equal(status.FinishedAt) {
				run.FinishedAt = status.FinishedAt
				changed = true
			}
			if status.State.Terminal() {
				if run.Activity != "" {
					run.Activity = ""
					changed = true
				}
			} else if previousState != status.State || strings.TrimSpace(run.Activity) == "" {
				nextAct := agentui.ActivityForState(status.Profile, status.State).String()
				if run.Activity != nextAct {
					run.Activity = nextAct
					changed = true
				}
			}
		}
		if act := deliveredActivity.String(); act != "" && run.Activity != act {
			run.Activity = act
			changed = true
		}
		return changed
	})
	m.syncTodoSnapshot()
	m.requestRelayout()
	nextCmd := m.nextAgentEvent()
	if strings.TrimSpace(message.event.TaskID) != "" {
		if reloadCmd := m.reloadTodoSnapshotCmd(); reloadCmd != nil {
			return tea.Batch(nextCmd, reloadCmd)
		}
	}
	return nextCmd
}

func (m *bubbleModel) updatePermissionRequest(message permissionRequestMsg) tea.Cmd {
	if !m.busy {
		message.Request.Respond(permission.Resolution{Action: permission.ActionDeny, Reason: "turn is no longer active"}, context.Canceled)
		return m.bridge.Next()
	}
	m.openPermission(message.Request)
	m.requestRelayout()
	return m.bridge.Next()
}

func (m *bubbleModel) updateQuestionRequest(message questionRequestMsg) tea.Cmd {
	if !m.busy {
		message.Request.Respond(questiontool.Response{Status: questiontool.StatusDeclined, Answer: "turn is no longer active"}, context.Canceled)
		if m.questionBridge != nil {
			return m.questionBridge.Next()
		}
		return nil
	}
	m.openQuestion(message.Request)
	m.requestRelayout()
	if m.questionBridge != nil {
		return m.questionBridge.Next()
	}
	return nil
}

func (m *bubbleModel) updateToolResult(message toolResultMsg) tea.Cmd {
	slog.DebugContext(m.ctx, "tui direct tool completed", "call_id", message.call.ID, "tool_name", message.call.Name, "success", message.err == nil, "error_type", errorType(message.err))
	m.turnModelState.finishTool()
	m.appendToolResult(message.result, message.err)
	m.syncTodoSnapshot()
	if message.call.ID != "" {
		m.appendModelToolResult(message.call, message.result)
	}
	if message.err != nil {
		m.cancelAllPermissions("tool call ended")
		m.cancelAllQuestions("tool call ended")
	}
	m.requestRelayout()
	return m.withSpinner(m.drainQueue())
}
