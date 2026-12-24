package sshservice

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshconnection"
	"github.com/phongsathornpt/protonman/packages/shared/userprefs"
)

const desktopSSHConnectionsKey = "desktop.ssh.connections.v1"

// UserSSHConnectionsStore persists SSH connection profiles without credential
// material in the user-global configuration preferences map.
type UserSSHConnectionsStore struct{ homeDir string }

func NewUserSSHConnectionsStore(homeDir string) *UserSSHConnectionsStore {
	return &UserSSHConnectionsStore{homeDir: homeDir}
}

func (s *UserSSHConnectionsStore) Load(ctx context.Context) ([]sshconnection.Profile, error) {
	raw, ok, err := userprefs.LoadKey(ctx, s.homeDir, desktopSSHConnectionsKey)
	if err != nil || !ok {
		return []sshconnection.Profile{}, err
	}
	var stored []sshconnection.Profile
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, fmt.Errorf("decode desktop SSH connections preference: %w", err)
	}
	return sshconnection.CloneProfiles(stored), nil
}

func (s *UserSSHConnectionsStore) Save(ctx context.Context, profiles []sshconnection.Profile) error {
	normalized, err := sshconnection.NormalizeProfiles(profiles)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return fmt.Errorf("encode desktop SSH connections preference: %w", err)
	}
	return userprefs.SaveKey(ctx, s.homeDir, desktopSSHConnectionsKey, encoded)
}
