package todo

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/phongsathornpt/protonman/packages/shared/fsutil"
)

func writeAtomic(ctx context.Context, path string, content []byte) error {
	return fsutil.WriteAtomic(ctx, path, content, fsutil.WriteOptions{
		DirMode:      0o700,
		FileMode:     0o600,
		PreserveMode: true,
		SyncDir:      true,
		TempPattern:  ".todo-*.tmp",
	})
}

func withFileLock(ctx context.Context, path string, fn func() error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create todo lock directory: %w", err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("inspect todo lock directory: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("refusing todo lock directory symlink or non-directory: %s", dir)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("protect todo lock directory: %w", err)
	}
	unlock, err := lockFileContext(ctx, path+".lock")
	if err != nil {
		return fmt.Errorf("acquire todo lock: %w", err)
	}
	defer unlock()
	return fn()
}
