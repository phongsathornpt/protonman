package app

import (
	"context"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/session"
)

func TestSaveCurrentPreservesExistingMetadata(t *testing.T) {
	createdAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	sessions := NewMemorySessions()
	ctx := context.Background()
	initial := session.State{
		SessionID:          "sess-meta",
		WorkspaceKey:       "ws-key",
		Title:              "Original Title",
		ClientSystemPrompt: "client instructions",
		CreatedAt:          createdAt,
		PermissionMode:     "ask",
		ModelProvider:      "anthropic",
		ModelID:            "claude-test",
		LowConcurrencyMode: "off",
	}
	if err := sessions.Save(ctx, initial.SessionID, initial); err != nil {
		t.Fatal(err)
	}

	if err := sessions.SaveCurrent(ctx, SessionDetail{
		ID:             initial.SessionID,
		WorkspaceKey:   initial.WorkspaceKey,
		PermissionMode: "auto",
		ActiveGoal:     "updated goal",
	}); err != nil {
		t.Fatal(err)
	}
	saved, found, err := sessions.Load(ctx, initial.SessionID)
	if err != nil || !found {
		t.Fatalf("Load() found=%v err=%v", found, err)
	}
	if !saved.CreatedAt.Equal(createdAt) ||
		saved.Title != "Original Title" ||
		saved.ClientSystemPrompt != "client instructions" ||
		saved.ModelProvider != "anthropic" ||
		saved.ModelID != "claude-test" ||
		saved.LowConcurrencyMode != "off" {
		t.Fatalf("SaveCurrent lost metadata: %+v", saved)
	}

	if err := sessions.SaveCurrent(ctx, SessionDetail{
		ID:                 initial.SessionID,
		WorkspaceKey:       initial.WorkspaceKey,
		PermissionMode:     "auto",
		LowConcurrencyMode: "on",
	}); err != nil {
		t.Fatal(err)
	}
	updated, found, err := sessions.Load(ctx, initial.SessionID)
	if err != nil || !found {
		t.Fatalf("Load() found=%v err=%v", found, err)
	}
	if updated.LowConcurrencyMode != "on" || updated.Title != "Original Title" || !updated.CreatedAt.Equal(createdAt) {
		t.Fatalf("SaveCurrent did not apply explicit LowConcurrencyMode while preserving metadata: %+v", updated)
	}
}
