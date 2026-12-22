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
	canonRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", fmt.Errorf("canonicalize workspace root: %w", err)
	}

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
	if !isWithin(canonRoot, canonTarget) {
		return "", fmt.Errorf("%w: %q", ErrOutsideWorkspace, input)
	}
	if hasProtectedSegment(canonRoot, canonTarget) {
		return "", fmt.Errorf("%w: %q", ErrProtectedPath, input)
	}
	if _, err := os.Stat(canonTarget); err != nil {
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
