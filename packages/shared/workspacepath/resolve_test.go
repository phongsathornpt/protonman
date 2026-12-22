package workspacepath

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveExistingReadConfinesSymlinksAndProtectedPaths(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "ok.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "escape.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "config"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got, err := ResolveExistingRead(root, "ok.txt"); err != nil || filepath.Base(got) != "ok.txt" {
		t.Fatalf("ResolveExistingRead(ok.txt) = %q, %v", got, err)
	}
	if _, err := ResolveExistingRead(root, "missing.txt"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing.txt err = %v, want os.ErrNotExist", err)
	}
	if _, err := ResolveExistingRead(root, "../secret.txt"); !errors.Is(err, ErrOutsideWorkspace) {
		t.Fatalf("../secret.txt err = %v, want ErrOutsideWorkspace", err)
	}
	if _, err := ResolveExistingRead(root, "escape.txt"); !errors.Is(err, ErrOutsideWorkspace) {
		t.Fatalf("escape.txt err = %v, want ErrOutsideWorkspace", err)
	}
	if _, err := ResolveExistingRead(root, ".git/config"); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf(".git/config err = %v, want ErrProtectedPath", err)
	}
}
