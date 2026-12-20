package todo

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/phongsathornpt/protonman/internal/platform/fsutil"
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
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create todo lock directory: %w", err)
	}
	if err := os.Chmod(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("protect todo lock directory: %w", err)
	}
	unlock, err := lockFileContext(ctx, path+".lock")
	if err != nil {
		return fmt.Errorf("acquire todo lock: %w", err)
	}
	defer unlock()
	return fn()
}
