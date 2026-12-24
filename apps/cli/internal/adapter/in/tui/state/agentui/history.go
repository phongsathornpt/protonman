package agentui

import (
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
)

// RunRecord is the view-neutral state snapshot of a delegated subagent run.
type RunRecord struct {
	AgentID    string
	Profile    agent.Profile
	Task       string
	State      agent.State
	Summary    string
	Reason     string
	Activity   string
	StartedAt  time.Time
	FinishedAt time.Time
}

// RunStore persists delegated run records without coupling state/agentui to view/history.
type RunStore interface {
	AgentRun(agentID string) (RunRecord, bool)
	AppendRun(record RunRecord)
	UpdateRun(record RunRecord)
	DiscardToolCall(callID string, name string)
}

type PendingRun struct {
	Profile agent.Profile
	Task    string
}

type ToolResult struct {
	Action      string
	AgentID     string
	ResumedFrom string
	Profile     agent.Profile
	State       agent.State
	Summary     string
	Reason      string
}

type Tracker struct {
	pendingRuns    map[string]PendingRun
	pendingOps     map[string]string
	pendingActions map[string]string
}

// Reset releases pending call state when the owning conversation or session
// is replaced; those call IDs can no longer be completed in the new context.
func (t *Tracker) Reset() {
	t.pendingRuns = nil
	t.pendingOps = nil
	t.pendingActions = nil
}

func (t *Tracker) RememberRun(call tool.Call) {
	if t.pendingRuns == nil {
		t.pendingRuns = make(map[string]PendingRun)
	}
	if t.pendingActions == nil {
		t.pendingActions = make(map[string]string)
	}
	t.pendingRuns[call.ID] = RunFromCall(call)
	t.pendingActions[call.ID] = tool.ActionSpawn
}

func (t *Tracker) TouchOperation(name string, call tool.Call, store RunStore) {
	if call.Name != "subagent" || store == nil {
		return
	}
	action := extractStringArg(call.Arguments, "action")
	if action == "" {
		action = tool.ActionSpawn
	}
	if t.pendingActions == nil {
		t.pendingActions = make(map[string]string)
	}
	t.pendingActions[call.ID] = action
	if action == tool.ActionWait {
		return
	}
	id := extractStringArg(call.Arguments, "sessionID")
	if id == "" {
		id = extractStringArg(call.Arguments, "agent_id")
	}
	if t.pendingOps == nil {
		t.pendingOps = make(map[string]string)
	}
	if call.ID != "" && id != "" {
		t.pendingOps[call.ID] = id
	}
	rec, ok := store.AgentRun(id)
	if !ok {
		return
	}
	switch action {
	case tool.ActionGet:
		rec.Activity = "checking status"
	case tool.ActionCancel:
		rec.State, rec.Activity = agent.StateCanceling, "canceling"
	case tool.ActionResume:
		rec.Activity = "resuming"
	}
	store.UpdateRun(rec)
}
