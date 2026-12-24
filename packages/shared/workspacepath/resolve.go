package workspacepath

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var (
	// ErrOutsideWorkspace reports that a resolved path escapes the authorized root.
	ErrOutsideWorkspace = errors.New("path is outside workspace")
	// ErrProtectedPath reports that a resolved path targets a sensitive directory.
	ErrProtectedPath = errors.New("path is protected")
)

var protectedSegments = map[string]struct{}{
	".git": {},
	".ssh": {},
}

// OpenCanonicalRoot resolves workDir to its canonical path and returns an
// os.Root pinned to that directory along with the canonical path.
func OpenCanonicalRoot(workDir string) (*os.Root, string, error) {
	if strings.TrimSpace(workDir) == "" {
		return nil, "", fmt.Errorf("workspace directory is empty")
	}
	absRoot, err := filepath.Abs(workDir)
	if err != nil {
		return nil, "", fmt.Errorf("resolve workspace root: %w", err)
	}
	canonRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return nil, "", fmt.Errorf("canonicalize workspace root: %w", err)
	}
	root, err := os.OpenRoot(canonRoot)
	if err != nil {
		return nil, "", err
	}
	return root, canonRoot, nil
}

// ResolveExistingRead resolves input against workDir, verifies the canonical
// target stays inside workDir (rejecting symlink escapes and protected
// segments), and confirms the target exists.
func ResolveExistingRead(workDir, input string) (string, error) {
	if strings.TrimSpace(workDir) == "" {
		return "", fmt.Errorf("workspace directory is empty")
	}
	absRoot, err := filepath.Abs(workDir)
	if err != nil {
		return "", fmt.Errorf("resolve workspace root: %w", err)
	}
	root, canonRoot, err := OpenCanonicalRoot(absRoot)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()

	raw := strings.TrimSpace(input)
	if raw == "" {
		return "", fmt.Errorf("path is empty")
	}
	var candidate string
	if filepath.IsAbs(raw) {
		candidate = filepath.Clean(raw)
	} else {
		candidate = filepath.Clean(filepath.Join(absRoot, raw))
	}
	if !isWithin(absRoot, candidate) && !isWithin(canonRoot, candidate) {
		return "", fmt.Errorf("%w: %q", ErrOutsideWorkspace, input)
	}

	canonTarget, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("not found %q: %w", input, os.ErrNotExist)
		}
		return "", fmt.Errorf("resolve read path %q: %w", input, err)
	}
	rel, err := filepath.Rel(canonRoot, canonTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %q", ErrOutsideWorkspace, input)
	}
	if hasProtectedSegment(canonRoot, canonTarget) {
		return "", fmt.Errorf("%w: %q", ErrProtectedPath, input)
	}
	if _, err := root.Stat(rel); err != nil {
		return "", err
	}
	return canonTarget, nil
}

func isWithin(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func hasProtectedSegment(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == "." {
		return false
	}
	for _, seg := range strings.Split(rel, string(filepath.Separator)) {
		if _, blocked := protectedSegments[strings.ToLower(seg)]; blocked {
			return true
		}
	}
	return false
}
