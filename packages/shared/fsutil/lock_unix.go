//go:build unix

package fsutil

import (
	"context"
	"errors"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// WithFileLock acquires an exclusive OS advisory lock on path, runs fn, and
// removes the lock file while still holding the lock (with inode verification
// so concurrent waiters never proceed on an unlinked inode).
func WithFileLock(ctx context.Context, path string, fn func() error) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW, 0o600)
		if err != nil {
			return err
		}
		locked := false
		for {
			if err := ctx.Err(); err != nil {
				_ = file.Close()
				return err
			}
			err = unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
			if err == nil {
				locked = true
				break
			}
			if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EAGAIN) {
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
		if !locked {
			_ = file.Close()
			continue
		}
		fdInfo, fdErr := file.Stat()
		pathInfo, pathErr := os.Lstat(path)
		if fdErr != nil || pathErr != nil || !os.SameFile(fdInfo, pathInfo) {
			_ = unix.Flock(int(file.Fd()), unix.LOCK_UN)
			_ = file.Close()
			continue
		}
		defer func() {
			// Remove only after fn returns and while still holding the flock, so
			// a new opener cannot enter fn concurrently with the outgoing owner.
			_ = os.Remove(path)
			_ = unix.Flock(int(file.Fd()), unix.LOCK_UN)
			_ = file.Close()
		}()
		return fn()
	}
}
