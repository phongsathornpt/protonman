package agentui

import (
	"log/slog"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
)

func (t *Tracker) ApplyToolResult(name string, result tool.Result, body string, store RunStore) bool {
	if store == nil {
		return false
	}
	publicName := strings.TrimSpace(name)
	parsed, ok := ParseToolResult(body)
	if !ok {
		slog.Debug("subagent result envelope malformed", "call_id", result.CallID, "bytes", len(body))
	}
	action := strings.ToLower(strings.TrimSpace(parsed.Action))
	if action == "" {
		action = strings.ToLower(strings.TrimSpace(t.pendingActions[result.CallID]))
	}
	delete(t.pendingActions, result.CallID)
	if publicName != "subagent" || action == "" {
		return false
	}
	if parsed.AgentID == "" {
		parsed.AgentID = t.pendingOps[result.CallID]
	}
	if action == tool.ActionList {
		delete(t.pendingOps, result.CallID)
		return true
	}
	if action == tool.ActionResume {
		fromID := parsed.ResumedFrom
		if fromID == "" {
			fromID = t.pendingOps[result.CallID]
		}
		delete(t.pendingOps, result.CallID)
		if parsed.AgentID == "" {
			return true
		}
		resumed := RunRecord{AgentID: parsed.AgentID, Profile: parsed.Profile, State: parsed.State, StartedAt: time.Now()}
		if prior, ok := store.AgentRun(fromID); ok {
			if !resumed.Profile.Valid() {
				resumed.Profile = prior.Profile
			}
			resumed.Task = prior.Task
			prior.Activity = ""
			store.UpdateRun(prior)
		}
		if resumed.State == "" {
			resumed.State = agent.StateQueued
		}
		resumed.Activity = ActivityForState(resumed.Profile, resumed.State).String()
		store.DiscardToolCall(result.CallID, publicName)
		store.AppendRun(resumed)
		return true
	}
	delete(t.pendingOps, result.CallID)
	if action == tool.ActionSpawn {
		intent := t.pendingRuns[result.CallID]
		delete(t.pendingRuns, result.CallID)
		if parsed.AgentID == "" {
			return false
		}
		if existing, ok := store.AgentRun(parsed.AgentID); ok {
			if intent.Profile.Valid() {
				existing.Profile = intent.Profile
			}
			if intent.Task != "" {
				existing.Task = intent.Task
			}
			if parsed.State != "" {
				existing.State = parsed.State
			}
			if parsed.Summary != "" {
				existing.Summary = parsed.Summary
			}
			if parsed.Reason != "" {
				existing.Reason = parsed.Reason
			}
			store.DiscardToolCall(result.CallID, publicName)
			store.UpdateRun(existing)
			return true
		}
		rec := RunRecord{AgentID: parsed.AgentID, Profile: intent.Profile, Task: intent.Task, State: parsed.State, Summary: parsed.Summary, Reason: parsed.Reason, StartedAt: time.Now()}
		if rec.State == "" {
			rec.State = agent.StateQueued
		}
		rec.Activity = ActivityForState(rec.Profile, rec.State).String()
		store.DiscardToolCall(result.CallID, publicName)
		store.AppendRun(rec)
		return true
	}
	if parsed.AgentID == "" {
		return true
	}
	rec, exists := store.AgentRun(parsed.AgentID)
	if !exists {
		rec = RunRecord{AgentID: parsed.AgentID, State: parsed.State, StartedAt: time.Now()}
	}
	if parsed.State != "" {
		rec.State = parsed.State
		rec.Activity = ActivityForState(rec.Profile, rec.State).String()
	}
	if parsed.Summary != "" {
		rec.Summary = parsed.Summary
	}
	if parsed.Reason != "" {
		rec.Reason = parsed.Reason
	}
	if rec.State.Terminal() {
		if rec.FinishedAt.IsZero() {
			rec.FinishedAt = time.Now()
		}
		rec.Activity = ""
	}
	if !exists {
		store.AppendRun(rec)
	} else {
		store.UpdateRun(rec)
	}
	return true
}

func (t *Tracker) ApplyToolFailure(name string, result tool.Result, err error, store RunStore) bool {
	action := strings.ToLower(strings.TrimSpace(t.pendingActions[result.CallID]))
	delete(t.pendingActions, result.CallID)
	delete(t.pendingRuns, result.CallID)
	if strings.TrimSpace(name) != tool.NameSubagent || action == "" {
		return false
	}
	id := t.pendingOps[result.CallID]
	delete(t.pendingOps, result.CallID)
	if id == "" || store == nil {
		return true
	}
	rec, ok := store.AgentRun(id)
	if !ok {
		return true
	}
	message := "status check failed"
	if action == tool.ActionCancel {
		message = "cancel failed"
	} else if action == tool.ActionResume {
		message = "resume failed"
	}
	if result.Failure != nil && strings.TrimSpace(result.Failure.Message) != "" {
		message += ": " + strings.TrimSpace(result.Failure.Message)
	} else if err != nil && strings.TrimSpace(err.Error()) != "" {
		message += ": " + strings.TrimSpace(err.Error())
	}
	rec.Activity = message
	store.UpdateRun(rec)
	return true
}
