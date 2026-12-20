package config_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/internal/app"
	"github.com/phongsathornpt/protonman/internal/core/sshconnection"
)

func TestUserSSHConnectionsStoreRoundTripWithoutSecrets(t *testing.T) {
	home := t.TempDir()
	prefs := config.NewUserDesktopPreferencesStore(home)
	if err := prefs.Save(context.Background(), app.DesktopPreferencesState{PinnedSessions: []string{"session-1"}}); err != nil {
		t.Fatal(err)
	}
	store := config.NewUserSSHConnectionsStore(home)
	ctx := context.Background()
	empty, err := store.Load(ctx)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty load = %#v err=%v", empty, err)
	}
	want := []sshconnection.Profile{{
		ID: "staging", Name: "staging-frontend", Host: "staging.example.com", Port: 22, User: "ubuntu",
		AuthMethod: sshconnection.AuthKey, PrivateKeyPath: "/home/me/.ssh/id_ed25519",
		RemoteWorkspace: "/srv/app/design-review", KeepAlive: true, ForwardAgent: true,
	}}
	if err := store.Save(ctx, want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := store.Load(ctx)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(loaded) != 1 || loaded[0] != want[0] {
		t.Fatalf("loaded = %#v, want %#v", loaded, want)
	}
	// Ensure the persisted JSON never contains secret fields.
	configPath := filepath.Join(home, ".protonman", "config.json")
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"password", "passphrase", "privateKeyMaterial"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("config file contains forbidden secret field %q", forbidden)
		}
	}
	loadedPrefs, err := prefs.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(loadedPrefs.PinnedSessions) != 1 {
		t.Fatalf("preferences lost: %#v", loadedPrefs)
	}
}
