package userprefs

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestLoadAndSaveKeyPreserveUnknownFields(t *testing.T) {
	home := t.TempDir()
	cfgDir := filepath.Join(home, ".protonman")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	initial := []byte("{\n  \"custom\": \"keep-me\",\n  \"preferences\": {\"other\": 1}\n}\n")
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), initial, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveKey(context.Background(), home, "test.key.v1", json.RawMessage(`{"ok":true}`)); err != nil {
		t.Fatal(err)
	}
	got, ok, err := LoadKey(context.Background(), home, "test.key.v1")
	if err != nil || !ok {
		t.Fatalf("LoadKey = %s, %v, %v", got, ok, err)
	}
	var payload map[string]bool
	if err := json.Unmarshal(got, &payload); err != nil || !payload["ok"] {
		t.Fatalf("decoded LoadKey = %v, %v", payload, err)
	}
	raw, err := os.ReadFile(filepath.Join(cfgDir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if string(doc["custom"]) != `"keep-me"` {
		t.Fatalf("unknown top-level field lost: %s", raw)
	}
	other, ok, err := LoadKey(context.Background(), home, "other")
	if err != nil || !ok || string(other) != "1" {
		t.Fatalf("other pref lost: %s, %v, %v", other, ok, err)
	}
}

func TestLoadAndSaveKeyRejectSymlink(t *testing.T) {
	home := t.TempDir()
	cfgDir := filepath.Join(home, ".protonman")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(target, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(cfgDir, "config.json")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadKey(context.Background(), home, "k"); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("LoadKey symlink err = %v, want symlink rejection", err)
	}
	if err := SaveKey(context.Background(), home, "k", json.RawMessage(`1`)); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("SaveKey symlink err = %v, want symlink rejection", err)
	}
}

func TestSaveKeyConcurrentUpdatesPreserveAllKeys(t *testing.T) {
	home := t.TempDir()
	const n = 10
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := range n {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			key := "k" + string(rune('a'+idx))
			errs <- SaveKey(context.Background(), home, key, json.RawMessage(`true`))
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	for i := range n {
		key := "k" + string(rune('a'+i))
		if _, ok, err := LoadKey(context.Background(), home, key); err != nil || !ok {
			t.Fatalf("missing key %s after concurrent writes: ok=%v err=%v", key, ok, err)
		}
	}
}

func TestSaveKeyHandlesNullPreferencesAndValidatesInput(t *testing.T) {
	home := t.TempDir()
	cfgDir := filepath.Join(home, ".protonman")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte(`{"custom":"keep","preferences":null}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := LoadKey(context.Background(), home, "missing"); err != nil || ok || got != nil {
		t.Fatalf("LoadKey on null preferences = %s, %v, %v", got, ok, err)
	}
	if err := SaveKey(context.Background(), home, "   ", json.RawMessage(`1`)); err == nil {
		t.Fatal("expected empty key to be rejected")
	}
	if err := SaveKey(context.Background(), home, "bad", json.RawMessage(`{invalid`)); err == nil {
		t.Fatal("expected invalid JSON value to be rejected")
	}
	if err := SaveKey(context.Background(), home, "theme", json.RawMessage(`"dark"`)); err != nil {
		t.Fatalf("SaveKey on null preferences failed: %v", err)
	}
	got, ok, err := LoadKey(context.Background(), home, "theme")
	if err != nil || !ok || string(got) != `"dark"` {
		t.Fatalf("LoadKey(theme) = %s, %v, %v", got, ok, err)
	}
	raw, err := os.ReadFile(filepath.Join(cfgDir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"custom": "keep"`) {
		t.Fatalf("custom field lost: %s", raw)
	}
}
