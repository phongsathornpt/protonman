package prompt

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/workspace"
)

func TestLoadProjectInstructionsUsesOverride(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("base rules"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.override.md"), []byte("override rules"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadProjectInstructionsWithPolicy(context.Background(), nil, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "Source: AGENTS.override.md") || !strings.Contains(got, "override rules") || strings.Contains(got, "base rules") {
		t.Fatalf("instructions = %q", got)
	}
}

func TestLoadProjectInstructionsBoundsLargeFiles(t *testing.T) {
	dir := t.TempDir()
	content := strings.Repeat("x", MaxProjectInstructionsBytes+100)
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadProjectInstructionsWithPolicy(context.Background(), nil, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "truncated by Protonman") || len(got) > MaxProjectInstructionsBytes+128 {
		t.Fatalf("bounded instructions bytes=%d", len(got))
	}
}

func TestLoadProjectInstructionsMissingIsEmpty(t *testing.T) {
	got, err := LoadProjectInstructionsWithPolicy(context.Background(), nil, t.TempDir())
	if err != nil || got != "" {
		t.Fatalf("LoadProjectInstructionsWithPolicy() = %q, %v", got, err)
	}
}

func TestLoadProjectInstructionsWithPolicyRejectsSymlinkEscape(t *testing.T) {
	if os.Getenv("PROTONMAN_TEST_SYMLINK") == "" {
		if err := os.Symlink(t.TempDir(), filepath.Join(t.TempDir(), "probe")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	root := t.TempDir()
	outside := t.TempDir()
	secretPath := filepath.Join(outside, "AGENTS.md")
	if err := os.WriteFile(secretPath, []byte("outside instructions"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "AGENTS.md")
	if err := os.Symlink(secretPath, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	policy, err := workspace.New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := LoadProjectInstructionsWithPolicy(context.Background(), policy, root)
	if err == nil || got != "" {
		t.Fatalf("LoadProjectInstructionsWithPolicy() = %q, %v; want symlink-escape rejection", got, err)
	}
}

func TestLoadProjectInstructionsWithPolicyReadsThrough(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("policy rules"), 0o600); err != nil {
		t.Fatal(err)
	}
	policy, err := workspace.New(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := LoadProjectInstructionsWithPolicy(context.Background(), policy, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "policy rules") {
		t.Fatalf("instructions = %q", got)
	}
}

func TestLoadProjectInstructionsTruncationPreservesUTF8Boundary(t *testing.T) {
	dir := t.TempDir()
	// Place a 3-byte UTF-8 rune (snowman: \u2603) so it spans across MaxProjectInstructionsBytes boundary
	padding := strings.Repeat("a", MaxProjectInstructionsBytes-1)
	content := padding + "\u2603 extra text"
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadProjectInstructionsWithPolicy(context.Background(), nil, dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "\uFFFD") {
		t.Fatalf("truncated instructions contains replacement character: %q", got)
	}
	if !strings.Contains(got, "truncated by Protonman") {
		t.Fatalf("truncated instructions missing truncation notice: %q", got)
	}
}

func TestLoadProjectInstructionsWithoutPolicyRejectsSymlinkAndNonRegular(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "AGENTS.md")
	if err := os.WriteFile(secret, []byte("outside secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "AGENTS.md")
	if err := os.Symlink(secret, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	got, err := LoadProjectInstructionsWithPolicy(context.Background(), nil, dir)
	if err == nil || got != "" {
		t.Fatalf("nil-policy symlink = %q, %v; want rejection", got, err)
	}

	// Regular-file directory check (non-regular path must be rejected).
	dirCase := t.TempDir()
	if err := os.Mkdir(filepath.Join(dirCase, "AGENTS.md"), 0o700); err != nil {
		t.Fatal(err)
	}
	got, err = LoadProjectInstructionsWithPolicy(context.Background(), nil, dirCase)
	if err == nil || got != "" {
		t.Fatalf("nil-policy directory AGENTS.md = %q, %v; want rejection", got, err)
	}
}
