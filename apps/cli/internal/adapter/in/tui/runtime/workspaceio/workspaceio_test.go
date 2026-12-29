package workspaceio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseGitNumstat(t *testing.T) {
	raw := "12\t3\tinternal/app/session.go\n0\t5\tREADME.md\ninvalid line\n"
	stats := ParseGitNumstat(raw)
	if len(stats) != 2 {
		t.Fatalf("len(stats) = %d, want 2", len(stats))
	}
	if stats[0].Path != "internal/app/session.go" || stats[0].Additions != 12 || stats[0].Deletions != 3 {
		t.Fatalf("stats[0] = %+v", stats[0])
	}
}

func TestDiscoverArtifactsAndRejectSymlinkEscape(t *testing.T) {
	dir := t.TempDir()
	artDir := filepath.Join(dir, "artifacts")
	if err := os.MkdirAll(artDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artDir, "notes.md"), []byte("# Audit Notes\nAll checks passed.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(secret, []byte("top-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(artDir, "escape.txt")); err != nil {
		t.Fatal(err)
	}

	entries := DiscoverArtifacts(dir, time.Now())
	if len(entries) != 2 {
		t.Fatalf("len(entries) = %d, want 2", len(entries))
	}
	for _, entry := range entries {
		if entry.Name == "escape.txt" && len(entry.PreviewLine) != 0 {
			t.Fatalf("symlink escape leaked preview lines: %+v", entry.PreviewLine)
		}
		if entry.Name == "notes.md" && (entry.KindLabel != "Markdown document" || len(entry.PreviewLine) == 0) {
			t.Fatalf("notes.md entry = %+v", entry)
		}
	}
	if err := OpenArtifactFile(dir, "../secret.txt"); err == nil {
		t.Fatal("expected traversal outside artifacts/ to fail")
	}
	if err := OpenArtifactFile(dir, "artifacts/escape.txt"); err == nil {
		t.Fatal("expected symlink escape outside artifacts/ to fail")
	}
}

func TestDiscoverSystemContextItems(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("# rules"), 0o644); err != nil {
		t.Fatal(err)
	}
	items := DiscoverSystemContextItems(ContextProbe{
		WorkDir:      dir,
		ActiveSkills: 2,
		ActiveGoal:   "ship cleanup",
	})
	joined := strings.Join(items, "\n")
	for _, want := range []string{"AGENTS.md", "(2 active)", "Active goal: ship cleanup"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %q", want, joined)
		}
	}
	if strings.Contains(joined, "skills//") {
		t.Fatalf("unexpected double slash in system context items: %q", joined)
	}
}
