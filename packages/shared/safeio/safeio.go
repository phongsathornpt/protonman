// Package safeio provides bounded, symlink-aware file and stream reads.
package safeio

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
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

// OpenParentRoot pins path's parent directory using os.OpenRoot after
// rejecting empty paths, NUL bytes, and non-leaf base names.
func OpenParentRoot(path string) (*os.Root, string, error) {
	if path == "" || strings.ContainsRune(path, 0) {
		return nil, "", fmt.Errorf("invalid path %q", path)
	}
	clean := filepath.Clean(path)
	dir := filepath.Dir(clean)
	base := filepath.Base(clean)
	if base == "" || base == "." || base == ".." || base == string(filepath.Separator) {
		return nil, "", fmt.Errorf("path %q is not a regular file", path)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, "", err
	}
	return root, base, nil
}

// Stat inspects path through its pinned parent directory root.
func Stat(path string) (os.FileInfo, error) {
	root, base, err := OpenParentRoot(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.Stat(base)
}

// OpenFile safely opens path for reading using a pinned parent directory root,
// optionally rejecting symlinks and non-regular files and verifying file
// identity across Lstat/Open to avoid TOCTOU races.
func OpenFile(path string, opts ReadOptions) (*os.File, os.FileInfo, error) {
	root, base, err := OpenParentRoot(path)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = root.Close() }()

	linfo, err := root.Lstat(base)
	if err != nil {
		return nil, nil, err
	}
	if opts.RejectSymlink && linfo.Mode()&os.ModeSymlink != 0 {
		return nil, nil, fmt.Errorf("refusing symlink %q", path)
	}
	openRoot := root
	openBase := base
	openRejectSymlink := opts.RejectSymlink
	if !opts.RejectSymlink && linfo.Mode()&os.ModeSymlink != 0 {
		resolved, evalErr := filepath.EvalSymlinks(filepath.Clean(path))
		if evalErr != nil {
			return nil, nil, evalErr
		}
		targetRoot, targetBase, openErr := OpenParentRoot(resolved)
		if openErr != nil {
			return nil, nil, openErr
		}
		defer func() { _ = targetRoot.Close() }()
		openRoot = targetRoot
		openBase = targetBase
		openRejectSymlink = true
		linfo, err = openRoot.Lstat(openBase)
		if err != nil {
			return nil, nil, err
		}
		if opts.RequireRegular && !linfo.Mode().IsRegular() {
			return nil, nil, fmt.Errorf("path %q is not a regular file", path)
		}
	} else if opts.RequireRegular && !linfo.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("path %q is not a regular file", path)
	}
	file, err := openFileSafe(openRoot, openBase, openRejectSymlink)
	if err != nil {
		return nil, nil, err
	}
	finfo, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, nil, err
	}
	if opts.RequireRegular && !finfo.Mode().IsRegular() {
		_ = file.Close()
		return nil, nil, fmt.Errorf("path %q is not a regular file", path)
	}
	if openRejectSymlink && !os.SameFile(linfo, finfo) {
		_ = file.Close()
		return nil, nil, fmt.Errorf("file %q changed during open", path)
	}
	return file, finfo, nil
}

// ReadFileBounded safely reads a file up to maxBytes bytes, optionally
// rejecting symlinks and non-regular files and verifying file identity across
// Lstat/Open to avoid TOCTOU races.
func ReadFileBounded(path string, maxBytes int64, opts ReadOptions) ([]byte, error) {
	if maxBytes <= 0 {
		return nil, fmt.Errorf("invalid maxBytes limit: %d", maxBytes)
	}
	file, finfo, err := OpenFile(path, opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	if finfo.Size() > maxBytes {
		return nil, fmt.Errorf("file %q: %w (%d bytes)", path, ErrTooLarge, maxBytes)
	}
	data, err := ReadAllBounded(file, maxBytes)
	if err != nil {
		return nil, fmt.Errorf("read %q: %w", path, err)
	}
	return data, nil
}
