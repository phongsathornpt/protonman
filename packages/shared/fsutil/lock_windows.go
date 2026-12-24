//go:build windows

package fsutil

import (
	"context"
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// WithFileLock acquires an exclusive OS advisory lock on path and runs fn.
//
// On Windows the lock file is intentionally left in place after unlocking
// instead of unlinking it. Removing path after UnlockFileEx/Close (or while
// concurrent waiters hold handles opened with FILE_SHARE_DELETE) can split
// waiters across distinct file objects or fail reopens with ERROR_ACCESS_DENIED,
// breaking mutual exclusion.
func WithFileLock(ctx context.Context, path string, fn func() error) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	overlapped := new(windows.Overlapped)
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK | windows.LOCKFILE_FAIL_IMMEDIATELY)
	for {
		if err := ctx.Err(); err != nil {
			_ = file.Close()
			return err
		}
		err = windows.LockFileEx(windows.Handle(file.Fd()), flags, 0, 1, 0, overlapped)
		if err == nil {
			defer func() {
				_ = windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, overlapped)
				_ = file.Close()
			}()
			return fn()
		}
		if !errors.Is(err, windows.ERROR_LOCK_VIOLATION) && !errors.Is(err, windows.ERROR_IO_PENDING) {
			_ = file.Close()
			return err
		}
		select {
		case <-ctx.Done():
			_ = file.Close()
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}
