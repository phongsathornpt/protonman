package config

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/phongsathornpt/protonman/internal/app"
	"github.com/phongsathornpt/protonman/internal/core/sshconnection"
	"github.com/phongsathornpt/protonman/internal/platform/appdirs"
)

// UserSSHConnectionsStore persists SSH connection profiles without credential
// material in the user-global configuration.
type UserSSHConnectionsStore struct{ homeDir string }

const desktopSSHConnectionsKey = "desktop.ssh.connections.v1"

func NewUserSSHConnectionsStore(homeDir string) *UserSSHConnectionsStore {
	return &UserSSHConnectionsStore{homeDir: homeDir}
}

func (s *UserSSHConnectionsStore) Load(ctx context.Context) ([]sshconnection.Profile, error) {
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
		return []sshconnection.Profile{}, nil
	}
	raw, ok := doc.Preferences[desktopSSHConnectionsKey]
	if !ok || len(raw) == 0 {
		return []sshconnection.Profile{}, nil
	}
	var stored []sshconnection.Profile
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, fmt.Errorf("decode desktop SSH connections preference: %w", err)
	}
	return sshconnection.CloneProfiles(stored), nil
}

func (s *UserSSHConnectionsStore) Save(ctx context.Context, profiles []sshconnection.Profile) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	normalized, err := sshconnection.NormalizeProfiles(profiles)
	if err != nil {
		return err
	}
	dirs, err := appdirs.Resolve(s.homeDir)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return fmt.Errorf("encode desktop SSH connections preference: %w", err)
	}
	return modifyUserConfigFile(dirs.Home, false, func(doc *fileDocument) {
		if doc.Preferences == nil {
			doc.Preferences = make(map[string]json.RawMessage)
		}
		doc.Preferences[desktopSSHConnectionsKey] = encoded
	})
}

var _ app.SSHConnectionsRepository = (*UserSSHConnectionsStore)(nil)
