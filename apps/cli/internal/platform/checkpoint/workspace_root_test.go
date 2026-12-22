package checkpoint

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/session"
)

func TestLookupWorkspaceRootSelectsNewestMatchingCheckpoint(t *testing.T) {
	root := t.TempDir()
	workspaceRoot := t.TempDir()
	key := session.WorkspaceKey(workspaceRoot)
	dir := filepath.Join(root, "workspace-"+key)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeCheckpoint := func(name, workspaceRoot string, modTime time.Time) {
		t.Helper()
		body := `{"version":1,"id":` + strconv.Quote(name) + `,"workspace_root":` + strconv.Quote(workspaceRoot) + `,"entries":[]}`
		path := filepath.Join(dir, name+".json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, modTime, modTime); err != nil {
			t.Fatal(err)
		}
	}
	otherRoot := t.TempDir()
	writeCheckpoint("checkpoint-1", otherRoot, time.Now().Add(-2*time.Hour))
	writeCheckpoint("checkpoint-2", workspaceRoot, time.Now().Add(-time.Hour))
	writeCheckpoint("checkpoint-3", otherRoot, time.Now())

	got, found, err := LookupWorkspaceRoot(context.Background(), root, key)
	if err != nil || !found {
		t.Fatalf("LookupWorkspaceRoot() = %q, %v, %v", got, found, err)
	}
	if got != workspaceRoot {
		t.Fatalf("workspace root = %q, want %q", got, workspaceRoot)
	}
}

func TestLookupWorkspaceRootRejectsUnsafeKeyAndCancellation(t *testing.T) {
	for _, key := range []string{"", "..", "../escape", "nested/key"} {
		if _, _, err := LookupWorkspaceRoot(context.Background(), t.TempDir(), key); err == nil {
			t.Fatalf("workspace key %q accepted", key)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := LookupWorkspaceRoot(ctx, t.TempDir(), "abc123"); err == nil {
		t.Fatal("canceled lookup error = nil")
	}
	got, found, err := LookupWorkspaceRoot(context.Background(), t.TempDir(), "abc123")
	if err != nil || found || got != "" {
		t.Fatalf("missing lookup = %q, %v, %v", got, found, err)
	}
}
