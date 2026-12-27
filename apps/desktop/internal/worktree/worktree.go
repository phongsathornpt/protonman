// Package worktree manages isolated per-session Git worktrees under the
// Protonman namespace (~/.protonman/worktrees) so parallel coding agent
// sessions (Codex, Claude, Antigravity, Protonman) never collide on files.
package worktree

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/phongsathornpt/protonman/packages/shared/appdirs"
)

// Info describes one provisioned Git worktree owned by a desktop session.
type Info struct {
	RepoRoot string
	Path     string
	Branch   string
}

// DefaultBaseDir returns ~/.protonman/worktrees (respecting PROTONMAN_HOME).
func DefaultBaseDir() string {
	dirs, err := appdirs.Resolve("")
	if err != nil || strings.TrimSpace(dirs.Root) == "" {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return filepath.Join(appdirs.RootDirName, "worktrees")
		}
		return filepath.Join(home, appdirs.RootDirName, "worktrees")
	}
	return filepath.Join(dirs.Root, "worktrees")
}

// DetectRepoRoot returns the top-level Git repository root containing dir.
func DetectRepoRoot(ctx context.Context, dir string) (string, bool) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", false
	}
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--show-toplevel")
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	root := strings.TrimSpace(string(out))
	if root == "" {
		return "", false
	}
	return filepath.Clean(root), true
}

// Create provisions a new branch-backed Git worktree strictly under baseDir.
func Create(ctx context.Context, baseDir, repoDir, label string) (Info, error) {
	repoRoot, ok := DetectRepoRoot(ctx, repoDir)
	if !ok {
		return Info{}, errors.New("project folder is not inside a Git repository")
	}
	baseDir = strings.TrimSpace(baseDir)
	if baseDir == "" {
		baseDir = DefaultBaseDir()
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return Info{}, err
	}
	sum := sha256.Sum256([]byte(repoRoot))
	repoHash := hex.EncodeToString(sum[:6])
	slug := sanitizeSlug(label)
	suffix := randomHex(3)
	dirName := slug + "-" + suffix
	branch := "protonman/" + dirName
	wtPath := filepath.Join(absBase, repoHash, dirName)
	if !isWithinBase(absBase, wtPath) {
		return Info{}, errors.New("refusing worktree path outside base directory")
	}
	if err := os.MkdirAll(filepath.Dir(wtPath), 0o700); err != nil {
		return Info{}, fmt.Errorf("prepare worktree dir: %w", err)
	}
	cmd := exec.CommandContext(ctx, "git", "-C", repoRoot, "worktree", "add", "-b", branch, wtPath, "HEAD")
	if out, err := cmd.CombinedOutput(); err != nil {
		return Info{}, fmt.Errorf("git worktree add failed: %s", strings.TrimSpace(string(out)))
	}
	return Info{
		RepoRoot: repoRoot,
		Path:     wtPath,
		Branch:   branch,
	}, nil
}

// IsClean reports whether the worktree has zero staged, unstaged, or untracked changes.
func IsClean(ctx context.Context, wtPath string) (bool, error) {
	wtPath = strings.TrimSpace(wtPath)
	if wtPath == "" {
		return false, errors.New("worktree path is required")
	}
	cmd := exec.CommandContext(ctx, "git", "-C", wtPath, "status", "--porcelain")
	out, err := cmd.Output()
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(string(out)) == "", nil
}

// Remove safely deletes a clean worktree located strictly inside baseDir.
// Dirty worktrees are preserved so uncommitted user/agent edits are never lost.
func Remove(ctx context.Context, baseDir, repoRoot, wtPath string) error {
	if strings.TrimSpace(baseDir) == "" {
		baseDir = DefaultBaseDir()
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return err
	}
	absWT, err := filepath.Abs(strings.TrimSpace(wtPath))
	if err != nil {
		return err
	}
	if !isWithinBase(absBase, absWT) {
		return errors.New("refusing to remove path outside worktree base directory")
	}
	if clean, err := IsClean(ctx, absWT); err != nil {
		return err
	} else if !clean {
		return errors.New("worktree has uncommitted changes; preserving directory")
	}
	if strings.TrimSpace(repoRoot) == "" {
		resolved, ok := detectMainRepoRoot(ctx, absWT)
		if !ok {
			return errors.New("repo root is required to remove worktree")
		}
		repoRoot = resolved
	}
	cmd := exec.CommandContext(ctx, "git", "-C", repoRoot, "worktree", "remove", absWT)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git worktree remove failed: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func detectMainRepoRoot(ctx context.Context, wtPath string) (string, bool) {
	cmd := exec.CommandContext(ctx, "git", "-C", wtPath, "rev-parse", "--path-format=absolute", "--git-common-dir")
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	commonDir := filepath.Clean(strings.TrimSpace(string(out)))
	if commonDir == "" || commonDir == "." {
		return "", false
	}
	if filepath.Base(commonDir) == ".git" {
		return filepath.Dir(commonDir), true
	}
	return commonDir, true
}

func isWithinBase(absBase, target string) bool {
	rel, err := filepath.Rel(absBase, target)
	if err != nil || rel == "." || rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func sanitizeSlug(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if b.Len() > 0 && b.String()[b.Len()-1] != '-' {
			b.WriteByte('-')
		}
		if b.Len() >= 24 {
			break
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return "session"
	}
	return s
}

func randomHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}
