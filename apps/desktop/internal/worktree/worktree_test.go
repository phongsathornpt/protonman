package worktree

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, out)
		}
	}
	run("init")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "README.md")
	run("commit", "-m", "initial")
	return dir
}

func TestWorktreeCreateDetectPreserveDirtyAndRemoveClean(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	base := t.TempDir()

	root, ok := DetectRepoRoot(ctx, repo)
	if !ok || root == "" {
		t.Fatalf("DetectRepoRoot failed for %s", repo)
	}
	if _, ok := DetectRepoRoot(ctx, t.TempDir()); ok {
		t.Fatal("non-repo temp dir must not detect as git repo")
	}

	info, err := Create(ctx, base, repo, "Codex Task!")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !strings.HasPrefix(info.Branch, "protonman/codex-task-") {
		t.Fatalf("unexpected branch: %q", info.Branch)
	}
	if !isWithinBase(base, info.Path) {
		t.Fatalf("worktree path %q escaped base %q", info.Path, base)
	}

	// Refuse path outside base directory.
	if err := Remove(ctx, base, info.RepoRoot, repo); err == nil {
		t.Fatal("expected Remove to refuse path outside baseDir")
	}

	// Dirty worktree must be preserved.
	dirtyFile := filepath.Join(info.Path, "draft.txt")
	if err := os.WriteFile(dirtyFile, []byte("wip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Remove(ctx, base, info.RepoRoot, info.Path); err == nil {
		t.Fatal("expected dirty worktree removal to fail and preserve edits")
	}
	if _, err := os.Stat(dirtyFile); err != nil {
		t.Fatalf("dirty file lost: %v", err)
	}

	// Clean worktree removes cleanly even when repoRoot is omitted (auto-detected).
	if err := os.Remove(dirtyFile); err != nil {
		t.Fatal(err)
	}
	if err := Remove(ctx, base, "", info.Path); err != nil {
		t.Fatalf("Remove clean worktree with auto-detected repoRoot: %v", err)
	}
	if _, err := os.Stat(info.Path); !os.IsNotExist(err) {
		t.Fatalf("expected clean worktree dir removed, err=%v", err)
	}
}
