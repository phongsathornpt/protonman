package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/headless"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/session"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/skill"
)

func mergeExistingSessionMetadata(ctx context.Context, store session.Repository, sessionID string, next *session.State) {
	if store == nil || next == nil {
		return
	}
	existing, found, err := session.LoadMetadata(ctx, store, sessionID)
	if err != nil || !found {
		return
	}
	if !existing.CreatedAt.IsZero() {
		next.CreatedAt = existing.CreatedAt
	}
	if existing.Title != "" {
		next.Title = existing.Title
	}
	if existing.ClientSystemPrompt != "" {
		next.ClientSystemPrompt = existing.ClientSystemPrompt
	}
	if existing.ModelProvider != "" {
		next.ModelProvider = existing.ModelProvider
	}
	if existing.ModelID != "" {
		next.ModelID = existing.ModelID
	}
	if strings.TrimSpace(next.LowConcurrencyMode) == "" {
		next.LowConcurrencyMode = existing.LowConcurrencyMode
	}
}

type headlessInvocation struct {
	service       *toolcall.Service
	registry      tool.Registry
	skillRegistry *skill.Registry
	stateStore    session.Repository
	sessionID     string
	state         session.State
	prompt        string
	outputFormat  string
	turnRunner    app.Conversation
	agents        app.Agents
}

func runHeadless(ctx context.Context, inv headlessInvocation) error {
	format, err := headless.ParseFormat(inv.outputFormat)
	if err != nil {
		return err
	}
	runner, err := headless.New(
		inv.service,
		inv.registry,
		inv.turnRunner,
		headless.WithSkills(inv.skillRegistry),
		headless.WithSessionID(inv.sessionID),
		headless.WithAgents(inv.agents.ForSession(inv.sessionID)),
	)
	if err != nil {
		return fmt.Errorf("create headless runner: %w", err)
	}
	if err := runner.LoadSession(inv.state); err != nil {
		return fmt.Errorf("restore session transcript: %w", err)
	}
	runErr := runner.Run(ctx, inv.prompt, os.Stdout, format)
	activeSkills := []string{}
	if inv.skillRegistry != nil {
		activeSkills = inv.skillRegistry.ActivatedList()
	}
	nextState := session.State{
		SessionID:          inv.sessionID,
		Revision:           inv.state.Revision,
		WorkspaceKey:       inv.state.WorkspaceKey,
		WorkspaceName:      inv.state.WorkspaceName,
		WorkspacePath:      inv.state.WorkspacePath,
		Title:              inv.state.Title,
		ClientSystemPrompt: inv.state.ClientSystemPrompt,
		CreatedAt:          inv.state.CreatedAt,
		PermissionMode:     inv.service.Mode().String(),
		ActiveSkills:       activeSkills,
		ActiveGoal:         inv.state.ActiveGoal,
		AgentProfile:       inv.state.AgentProfile,
		ModelProvider:      inv.state.ModelProvider,
		ModelID:            inv.state.ModelID,
		ReasoningEffort:    inv.state.ReasoningEffort,
		LowConcurrencyMode: inv.state.LowConcurrencyMode,
		Messages:           runner.SessionState(),
	}
	mergeExistingSessionMetadata(ctx, inv.stateStore, inv.sessionID, &nextState)
	saveErr := inv.stateStore.Save(ctx, inv.sessionID, nextState)
	if runErr != nil && saveErr != nil {
		return fmt.Errorf("run headless: %v; save session: %w", runErr, saveErr)
	}
	if runErr != nil {
		return fmt.Errorf("run headless: %w", runErr)
	}
	if saveErr != nil {
		return fmt.Errorf("save session: %w", saveErr)
	}
	return nil
}
