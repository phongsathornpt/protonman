// Package safeio provides bounded, symlink-aware file and stream reads.
package safeio

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// ErrTooLarge indicates a read exceeded its configured byte limit.
var ErrTooLarge = errors.New("input exceeds maximum allowed size")

// ReadOptions controls safety checks performed by ReadFileBounded.
type ReadOptions struct {
	RejectSymlink  bool
	RequireRegular bool
}

// ReadAllBounded reads up to maxBytes from r, returning ErrTooLarge if r
// contains more than maxBytes bytes.
func ReadAllBounded(r io.Reader, maxBytes int64) ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	if maxBytes <= 0 {
		return nil, fmt.Errorf("invalid maxBytes limit: %d", maxBytes)
	}
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("%w (%d bytes)", ErrTooLarge, maxBytes)
	}
	return data, nil
}

// ReadFileBounded safely reads a file up to maxBytes bytes, optionally
// rejecting symlinks and non-regular files and verifying file identity across
// Lstat/Open to avoid TOCTOU races.
func ReadFileBounded(path string, maxBytes int64, opts ReadOptions) ([]byte, error) {
	if maxBytes <= 0 {
		return nil, fmt.Errorf("invalid maxBytes limit: %d", maxBytes)
	}
	linfo, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if opts.RejectSymlink && linfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing symlink %q", path)
	}
	if opts.RequireRegular {
		if opts.RejectSymlink {
			if !linfo.Mode().IsRegular() {
				return nil, fmt.Errorf("path %q is not a regular file", path)
			}
		} else if linfo.Mode()&os.ModeSymlink == 0 && !linfo.Mode().IsRegular() {
			return nil, fmt.Errorf("path %q is not a regular file", path)
		}
	}
	file, err := openFileSafe(path, opts.RejectSymlink)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	finfo, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if opts.RequireRegular && !finfo.Mode().IsRegular() {
		return nil, fmt.Errorf("path %q is not a regular file", path)
	}
	if opts.RejectSymlink && !os.SameFile(linfo, finfo) {
		return nil, fmt.Errorf("file %q changed during open", path)
	}
	if finfo.Size() > maxBytes {
		return nil, fmt.Errorf("file %q: %w (%d bytes)", path, ErrTooLarge, maxBytes)
	}
	data, err := ReadAllBounded(file, maxBytes)
	if err != nil {
		return nil, fmt.Errorf("read %q: %w", path, err)
	}
	return data, nil
}
