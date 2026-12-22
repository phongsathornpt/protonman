package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	tododomain "github.com/phongsathornpt/protonman/apps/cli/internal/core/todo"
)

const todoPlanID = "todo"

func projectPlanEntries(snapshot tododomain.Snapshot) []PlanEntry {
	entries := make([]PlanEntry, 0, len(snapshot.Items))
	for _, item := range snapshot.Items {
		status := "pending"
		switch item.Status {
		case tododomain.StatusInProgress:
			status = "in_progress"
		case tododomain.StatusCompleted:
			status = "completed"
		}
		entries = append(entries, PlanEntry{
			Content:  item.Text,
			Priority: "medium",
			Status:   status,
		})
	}
	return entries
}

// emitTodoPlan reads the durable session TODO snapshot and emits the
// appropriate ACP plan update when it changed.
func (s *Session) emitTodoPlan(ctx context.Context, notifier func(RPCNotification) error) error {
	if s == nil || notifier == nil || s.sessionService == nil {
		return nil
	}
	goal := ""
	if detail, err := s.sessionService.LoadDetailMetadata(ctx, s.id, ""); err == nil && detail != nil {
		goal = strings.TrimSpace(detail.ActiveGoal)
	}
	store, err := s.sessionService.OpenTodoStore(ctx, s.id, goal)
	if err != nil {
		// TODO persistence may be intentionally unavailable in lightweight
		// embeddings; plan streaming must not fail the prompt turn.
		return nil
	}
	return s.emitPlanSnapshot(notifier, projectPlanEntries(store.Snapshot()))
}

func (s *Session) emitPlanSnapshot(notifier func(RPCNotification) error, entries []PlanEntry) error {
	if s == nil || notifier == nil {
		return nil
	}
	encoded, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	fingerprint := string(encoded)
	s.mu.Lock()
	usePlanUpdates := s.clientSupportsPlan
	previousFingerprint := s.planFingerprint
	wasSent := s.planSent
	s.mu.Unlock()
	if wasSent && fingerprint == previousFingerprint {
		return nil
	}

	var update map[string]any
	switch {
	case len(entries) == 0:
		if !wasSent {
			return nil
		}
		if usePlanUpdates {
			update = map[string]any{"sessionUpdate": "plan_removed", "planId": todoPlanID}
		} else {
			update = map[string]any{"sessionUpdate": "plan", "entries": []PlanEntry{}}
		}
	case usePlanUpdates:
		update = map[string]any{
			"sessionUpdate": "plan_update",
			"plan": map[string]any{
				"type":    "items",
				"planId":  todoPlanID,
				"entries": entries,
			},
		}
	default:
		update = map[string]any{"sessionUpdate": "plan", "entries": entries}
	}

	if err := notifier(RPCNotification{
		JSONRPC: "2.0",
		Method:  "session/update",
		Params:  map[string]any{"sessionId": s.id, "update": update},
	}); err != nil {
		return err
	}
	s.mu.Lock()
	s.planFingerprint = fingerprint
	s.planSent = len(entries) > 0
	s.mu.Unlock()
	return nil
}

func (s *Session) emitNotice(notifier func(RPCNotification) error, severity, title, description string) error {
	if s == nil || notifier == nil || strings.TrimSpace(title) == "" || !s.supportsNotices() {
		return nil
	}
	update := map[string]any{
		"sessionUpdate": "notice",
		"severity":      severity,
		"title":         title,
	}
	if description = strings.TrimSpace(description); description != "" {
		update["description"] = description
	}
	return notifier(RPCNotification{
		JSONRPC: "2.0",
		Method:  "session/update",
		Params:  map[string]any{"sessionId": s.id, "update": update},
	})
}

func (s *Session) notifyCompaction(notifier func(RPCNotification) error, promptSeq uint64, event app.Event) error {
	if s == nil || notifier == nil || !s.supportsCompactionUpdates() || strings.TrimSpace(event.CompactionStage) == "" {
		return nil
	}
	compactionID := fmt.Sprintf("compaction-%d-%d", promptSeq, event.Round)
	emit := func(update map[string]any) error {
		return notifier(RPCNotification{
			JSONRPC: "2.0",
			Method:  "session/update",
			Params:  map[string]any{"sessionId": s.id, "update": update},
		})
	}
	if err := emit(map[string]any{
		"sessionUpdate": "compaction_update",
		"compactionId":  compactionID,
		"status":        "in_progress",
	}); err != nil {
		return err
	}
	if err := emit(map[string]any{
		"sessionUpdate": "compaction_summary_chunk",
		"compactionId":  compactionID,
		"content":       map[string]any{"type": string(BlockTypeText), "text": fmt.Sprintf("Context compacted at %s stage.", event.CompactionStage)},
	}); err != nil {
		return err
	}
	return emit(map[string]any{
		"sessionUpdate": "compaction_update",
		"compactionId":  compactionID,
		"status":        "completed",
	})
}
