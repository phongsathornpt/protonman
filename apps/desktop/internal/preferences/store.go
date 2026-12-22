package preferences

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/phongsathornpt/protonman/packages/shared/userprefs"
)

const desktopPreferencesKey = "desktop.preferences.v1"

// UserDesktopPreferencesStore persists desktop UI preferences in user-global
// Protonman configuration without exposing config persistence directly to the
// desktop UI layer.
type UserDesktopPreferencesStore struct{ homeDir string }

func NewUserDesktopPreferencesStore(homeDir string) *UserDesktopPreferencesStore {
	return &UserDesktopPreferencesStore{homeDir: homeDir}
}

func (s *UserDesktopPreferencesStore) Load(ctx context.Context) (DesktopPreferencesState, error) {
	raw, ok, err := userprefs.LoadKey(ctx, s.homeDir, desktopPreferencesKey)
	if err != nil || !ok {
		return DesktopPreferencesState{}, err
	}
	var state DesktopPreferencesState
	if err := json.Unmarshal(raw, &state); err != nil {
		return DesktopPreferencesState{}, fmt.Errorf("decode desktop preferences: %w", err)
	}
	return state, nil
}

func (s *UserDesktopPreferencesStore) Save(ctx context.Context, state DesktopPreferencesState) error {
	encoded, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode desktop preferences: %w", err)
	}
	return userprefs.SaveKey(ctx, s.homeDir, desktopPreferencesKey, encoded)
}
