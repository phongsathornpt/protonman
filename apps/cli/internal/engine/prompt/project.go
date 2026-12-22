package prompt

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/workspace"
	"github.com/phongsathornpt/protonman/packages/shared/safeio"
)

const MaxProjectInstructionsBytes = 64 * 1024

// LoadProjectInstructionsWithPolicy is LoadProjectInstructions with an explicit
// workspace policy and cancellation context.
func LoadProjectInstructionsWithPolicy(ctx context.Context, policy *workspace.Workspace, root string) (string, error) {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return "", nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	for _, name := range []string{"AGENTS.override.md", "AGENTS.md"} {
		path := filepath.Join(trimmed, name)
		content, found, err := readBoundedInstructionFile(ctx, policy, path)
		if err != nil {
			return "", err
		}
		if found {
			return "Source: " + name + "\n" + content, nil
		}
	}
	return "", nil
}

func readBoundedInstructionFile(ctx context.Context, policy *workspace.Workspace, path string) (string, bool, error) {
	if policy == nil {
		data, err := safeio.ReadFileBounded(path, MaxProjectInstructionsBytes, safeio.ReadOptions{
			RejectSymlink:  true,
			RequireRegular: true,
		})
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		if err == nil {
			return formatInstructionContent(data), true, nil
		}
		if !errors.Is(err, safeio.ErrTooLarge) {
			return "", false, err
		}
	}
	file, err := openInstructionFile(ctx, policy, path)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxProjectInstructionsBytes+1))
	if err != nil {
		return "", false, fmt.Errorf("read project instructions: %w", err)
	}
	return formatInstructionContent(data), true, nil
}

func formatInstructionContent(data []byte) string {
	truncated := len(data) > MaxProjectInstructionsBytes
	if truncated {
		data = data[:MaxProjectInstructionsBytes]
		for len(data) > 0 && !utf8.Valid(data) {
			data = data[:len(data)-1]
		}
	}
	text := strings.TrimSpace(strings.ToValidUTF8(string(data), "�"))
	if truncated {
		text += "\n\n[project instructions truncated by Protonman]"
	}
	return text
}

// openInstructionFile resolves one candidate through the workspace boundary
// when a policy is available, or pins the parent directory and rejects symlinks
// and non-regular files when no policy is provided.
func openInstructionFile(ctx context.Context, policy *workspace.Workspace, path string) (*os.File, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve project instructions path: %w", err)
	}
	if policy == nil {
		root, err := os.OpenRoot(filepath.Dir(abs))
		if err != nil {
			return nil, fmt.Errorf("open project instructions root: %w", err)
		}
		defer root.Close()
		name := filepath.Base(abs)
		linfo, err := root.Lstat(name)
		if err != nil {
			return nil, err
		}
		if linfo.Mode()&os.ModeSymlink != 0 || !linfo.Mode().IsRegular() {
			return nil, fmt.Errorf("refusing non-regular or symlinked project instructions %q", path)
		}
		file, err := root.Open(name)
		if err != nil {
			return nil, err
		}
		finfo, err := file.Stat()
		if err != nil {
			_ = file.Close()
			return nil, err
		}
		if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
			_ = file.Close()
			return nil, fmt.Errorf("project instructions %q changed during open", path)
		}
		return file, nil
	}
	file, err := policy.OpenReadFile(ctx, abs)
	if err != nil {
		return nil, fmt.Errorf("open project instructions: %w", err)
	}
	return file, nil
}
