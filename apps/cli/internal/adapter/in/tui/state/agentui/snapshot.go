package agentui

import (
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
)

func (t *Tracker) SyncSnapshot(agentID string, snapshot []agent.AgentStatus, store RunStore) {
	if store == nil || strings.TrimSpace(agentID) == "" {
		return
	}
	var status *agent.AgentStatus
	for i := range snapshot {
		if snapshot[i].ID == agentID {
			status = &snapshot[i]
			break
		}
	}
	if status == nil {
		return
	}
	rec, ok := store.AgentRun(agentID)
	if !ok {
		return
	}
	rec.Profile = status.Profile
	if strings.TrimSpace(status.Task) != "" {
		rec.Task = status.Task
	}
	previousState := rec.State
	rec.State, rec.Reason = status.State, status.Reason
	startedAt := status.StartedAt
	if startedAt.IsZero() {
		startedAt = status.StartTime
	}
	if !startedAt.IsZero() {
		rec.StartedAt = startedAt
	}
	if !status.FinishedAt.IsZero() {
		rec.FinishedAt = status.FinishedAt
	}
	if status.State.Terminal() {
		rec.Activity = ""
	} else if previousState != status.State || strings.TrimSpace(rec.Activity) == "" {
		rec.Activity = ActivityForState(status.Profile, status.State).String()
	}
	store.UpdateRun(rec)
}
