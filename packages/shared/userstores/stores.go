package userstores

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/phongsathornpt/protonman/packages/shared/userprefs"
)

const (
	mcpIntegrationsPreferencesKey = "mcp.integrations.v1"
	projectSettingsPreferencesKey = "desktop.projects.v1"
)

type fileMCPIntegration struct {
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	Env     []string `json:"env,omitempty"`
}

// UserMCPIntegrationsStore persists client-managed MCP server definitions in
// the user-global configuration preferences map.
type UserMCPIntegrationsStore struct{ homeDir string }

func NewUserMCPIntegrationsStore(homeDir string) *UserMCPIntegrationsStore {
	return &UserMCPIntegrationsStore{homeDir: homeDir}
}

func (s *UserMCPIntegrationsStore) Load(ctx context.Context) ([]MCPIntegration, error) {
	raw, ok, err := userprefs.LoadKey(ctx, s.homeDir, mcpIntegrationsPreferencesKey)
	if err != nil || !ok {
		return nil, err
	}
	var stored []fileMCPIntegration
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, fmt.Errorf("decode MCP integrations preference: %w", err)
	}
	items := make([]MCPIntegration, 0, len(stored))
	for _, item := range stored {
		items = append(items, MCPIntegration{
			Name:    item.Name,
			Command: item.Command,
			Args:    append([]string(nil), item.Args...),
			Env:     append([]string(nil), item.Env...),
		})
	}
	return items, nil
}

func (s *UserMCPIntegrationsStore) Save(ctx context.Context, items []MCPIntegration) error {
	stored := make([]fileMCPIntegration, 0, len(items))
	for _, item := range items {
		for _, value := range item.Env {
			if containsMCPAssignment(value) {
				return errors.New("MCP environment values are not persisted")
			}
		}
		stored = append(stored, fileMCPIntegration{
			Name:    item.Name,
			Command: item.Command,
			Args:    append([]string(nil), item.Args...),
			Env:     append([]string(nil), item.Env...),
		})
	}
	encoded, err := json.Marshal(stored)
	if err != nil {
		return fmt.Errorf("encode MCP integrations preference: %w", err)
	}
	return userprefs.SaveKey(ctx, s.homeDir, mcpIntegrationsPreferencesKey, encoded)
}

func containsMCPAssignment(value string) bool {
	for _, character := range value {
		if character == '=' {
			return true
		}
	}
	return false
}

// UserProjectSettingsStore persists multi-folder project workspace settings in
// the user-global configuration preferences map.
type UserProjectSettingsStore struct{ homeDir string }

func NewUserProjectSettingsStore(homeDir string) *UserProjectSettingsStore {
	return &UserProjectSettingsStore{homeDir: homeDir}
}

func (s *UserProjectSettingsStore) Load(ctx context.Context) (map[string]ProjectWorkspaceSettings, error) {
	raw, ok, err := userprefs.LoadKey(ctx, s.homeDir, projectSettingsPreferencesKey)
	if err != nil || !ok {
		return map[string]ProjectWorkspaceSettings{}, err
	}
	var stored map[string]ProjectWorkspaceSettings
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, fmt.Errorf("decode desktop project settings preference: %w", err)
	}
	return CloneProjectSettings(stored), nil
}

func (s *UserProjectSettingsStore) Save(ctx context.Context, items map[string]ProjectWorkspaceSettings) error {
	encoded, err := json.Marshal(items)
	if err != nil {
		return fmt.Errorf("encode desktop project settings preference: %w", err)
	}
	return userprefs.SaveKey(ctx, s.homeDir, projectSettingsPreferencesKey, encoded)
}
