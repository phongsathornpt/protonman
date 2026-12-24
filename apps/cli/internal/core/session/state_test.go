package session

import (
	"strings"
	"testing"
	"time"

	domain "github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func TestFromModelMessagesPreservesCanonicalToolNames(t *testing.T) {
	messages := []domain.Message{
		{Role: domain.RoleAssistant, ToolCalls: []domain.ToolCall{{ID: "call-1", Name: "read"}}},
		{Role: domain.RoleTool, ToolCallID: "call-1", ToolName: "read", Content: "legacy output"},
	}
	persisted := FromModelMessages(messages)
	if len(persisted) != 1 {
		t.Fatalf("persisted messages = %#v", persisted)
	}
	if !strings.Contains(persisted[0].Content, "Historical tool read result") {
		t.Fatalf("canonical tool history missing: %q", persisted[0].Content)
	}
}

func TestMessageIdentitySurvivesSessionConversion(t *testing.T) {
	input := []domain.Message{{ID: "msg_keep", Role: domain.RoleUser, Content: "hello"}}
	stored := FromModelMessages(input)
	if len(stored) != 1 || stored[0].ID != "msg_keep" {
		t.Fatalf("stored messages = %+v", stored)
	}
	restored := ToModelMessages(stored)
	if len(restored) != 1 || restored[0].ID != "msg_keep" {
		t.Fatalf("restored messages = %+v", restored)
	}
}

func TestLegacySessionMessagesReceiveStableIdentity(t *testing.T) {
	stored := FromModelMessages([]domain.Message{{Role: domain.RoleUser, Content: "legacy"}})
	if len(stored) != 1 || stored[0].ID == "" {
		t.Fatalf("legacy stored message id = %q", stored[0].ID)
	}
	first := ToModelMessages(stored)
	second := ToModelMessages(stored)
	if first[0].ID != stored[0].ID || second[0].ID != stored[0].ID {
		t.Fatalf("legacy identity changed: stored=%q first=%q second=%q", stored[0].ID, first[0].ID, second[0].ID)
	}
}

func TestSessionStatePreservesActiveGoal(t *testing.T) {
	now := time.Date(2026, 9, 12, 0, 0, 0, 0, time.UTC)
	prepared, err := PrepareStateForSave("goal-session", State{
		PermissionMode: "ask",
		ActiveGoal:     "  finish retry recovery  ",
	}, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := NormalizeLoadedState("goal-session", prepared)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ActiveGoal != "finish retry recovery" {
		t.Fatalf("active goal = %q", loaded.ActiveGoal)
	}
}

func TestPrepareStateForSavePreservesWorkspacePathWhenOmitted(t *testing.T) {
	now := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	existing := State{
		Revision:       1,
		PermissionMode: "ask",
		WorkspaceKey:   "abc123",
		WorkspaceName:  "proton",
		WorkspacePath:  "/workspace/proton",
	}
	prepared, err := PrepareStateForSave("workspace-abc123-session", State{
		Revision:       1,
		PermissionMode: "ask",
		WorkspaceKey:   "abc123",
		WorkspaceName:  "proton",
	}, &existing, now)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.WorkspacePath != "/workspace/proton" {
		t.Fatalf("workspace path = %q, want /workspace/proton", prepared.WorkspacePath)
	}
}

func TestSessionStatePreservesLowConcurrencyMode(t *testing.T) {
	state := State{PermissionMode: "ask", LowConcurrencyMode: "on"}
	prepared, err := PrepareStateForSave("low-mode", state, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := NormalizeLoadedState("low-mode", prepared)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.LowConcurrencyMode != "on" {
		t.Fatalf("low concurrency mode = %q, want on", loaded.LowConcurrencyMode)
	}
	state.LowConcurrencyMode = "turbo"
	if _, err := PrepareStateForSave("bad-low-mode", state, nil, time.Now()); err == nil {
		t.Fatal("invalid low concurrency mode accepted")
	}
}
