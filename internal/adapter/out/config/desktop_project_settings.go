package config

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/phongsathornpt/protonman/internal/app"
	"github.com/phongsathornpt/protonman/internal/platform/appdirs"
)

// UserDesktopProjectSettingsStore persists desktop project folder settings in
// the user-global configuration without exposing config file handling to the
// desktop adapter.
type UserDesktopProjectSettingsStore struct{ homeDir string }

const desktopProjectSettingsKey = "desktop.projects.v1"

func NewUserDesktopProjectSettingsStore(homeDir string) *UserDesktopProjectSettingsStore {
	return &UserDesktopProjectSettingsStore{homeDir: homeDir}
}

func (s *UserDesktopProjectSettingsStore) Load(ctx context.Context) (map[string]app.ProjectWorkspaceSettings, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dirs, err := appdirs.Resolve(s.homeDir)
	if err != nil {
		return nil, err
	}
	doc, exists, err := readDocument(dirs.Config, "config file", false)
	if err != nil {
		return nil, err
	}
	if !exists || doc.Preferences == nil {
		return map[string]app.ProjectWorkspaceSettings{}, nil
	}
	raw, ok := doc.Preferences[desktopProjectSettingsKey]
	if !ok || len(raw) == 0 {
		return map[string]app.ProjectWorkspaceSettings{}, nil
	}
	var stored map[string]app.ProjectWorkspaceSettings
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, fmt.Errorf("decode desktop project settings preference: %w", err)
	}
	return app.CloneProjectSettings(stored), nil
}

func (s *UserDesktopProjectSettingsStore) Save(ctx context.Context, items map[string]app.ProjectWorkspaceSettings) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dirs, err := appdirs.Resolve(s.homeDir)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(items)
	if err != nil {
		return fmt.Errorf("encode desktop project settings preference: %w", err)
	}
	return modifyUserConfigFile(dirs.Home, false, func(doc *fileDocument) {
		if doc.Preferences == nil {
			doc.Preferences = make(map[string]json.RawMessage)
		}
		doc.Preferences[desktopProjectSettingsKey] = encoded
	})
}
