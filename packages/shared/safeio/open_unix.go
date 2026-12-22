//go:build unix

package safeio

import (
	"os"

	"golang.org/x/sys/unix"
)

func openFileSafe(path string, rejectSymlink bool) (*os.File, error) {
	flags := os.O_RDONLY | unix.O_NONBLOCK
	if rejectSymlink {
		flags |= unix.O_NOFOLLOW
	}
	return os.OpenFile(path, flags, 0)
}
