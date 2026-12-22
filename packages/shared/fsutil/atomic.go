package fsutil

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/phongsathornpt/protonman/packages/shared/safeio"
)

// WriteOptions configures atomic file persistence.
type WriteOptions struct {
	DirMode      os.FileMode
	FileMode     os.FileMode
	PreserveMode bool
	SyncDir      bool
	TempPattern  string
}

// WriteAtomic persists data to path via a same-directory temp file, applying
// permissions, fsyncing, checking context cancellation, and atomically renaming.
func WriteAtomic(ctx context.Context, path string, data []byte, opts WriteOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	dirMode := opts.DirMode
	if dirMode == 0 {
		dirMode = 0o700
	}
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return fmt.Errorf("create directory %q: %w", dir, err)
	}
	if opts.DirMode != 0 {
		if err := os.Chmod(dir, dirMode); err != nil {
			return fmt.Errorf("chmod directory %q: %w", dir, err)
		}
	}
	fileMode := opts.FileMode
	if fileMode == 0 {
		fileMode = 0o600
	}
	if opts.PreserveMode {
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			fileMode = info.Mode().Perm()
		}
	}
	pattern := opts.TempPattern
	if pattern == "" {
		pattern = ".tmp-*"
	}
	tmp, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return fmt.Errorf("create temp file in %q: %w", dir, err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	if err := tmp.Chmod(fileMode); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename temp file to %q: %w", path, err)
	}
	if opts.SyncDir {
		if dirFile, err := os.Open(dir); err == nil {
			_ = dirFile.Sync()
			_ = dirFile.Close()
		}
	}
	return nil
}

// CreateRootTemp creates an exclusively opened temporary file inside root.
func CreateRootTemp(root *os.Root, prefix string) (*os.File, string, error) {
	if root == nil {
		return nil, "", errors.New("root handle is required")
	}
	var suffix [8]byte
	for range 16 {
		if _, err := rand.Read(suffix[:]); err != nil {
			return nil, "", fmt.Errorf("generate temporary file name: %w", err)
		}
		name := fmt.Sprintf(".%s-%s.tmp", prefix, hex.EncodeToString(suffix[:]))
		file, err := root.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return nil, "", fmt.Errorf("create temporary file: %w", err)
		}
		return file, name, nil
	}
	return nil, "", errors.New("could not allocate unique temporary file")
}

// ReadJSON decodes JSON from path into dst with bounded size protection.
// It returns (false, nil) when the file does not exist.
func ReadJSON(path string, maxBytes int64, dst any) (bool, error) {
	data, err := safeio.ReadFileBounded(path, maxBytes, safeio.ReadOptions{RejectSymlink: true, RequireRegular: true})
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return true, err
	}
	return true, nil
}

// ScanTopLevelJSONString scans a JSON object stream for a single top-level string
// field without decoding the entire document.
func ScanTopLevelJSONString(r io.Reader, key string) (string, bool, error) {
	dec := json.NewDecoder(r)
	token, err := dec.Token()
	if err != nil {
		return "", false, err
	}
	delim, ok := token.(json.Delim)
	if !ok || delim != '{' {
		return "", false, errors.New("expected JSON object")
	}
	for dec.More() {
		nameToken, err := dec.Token()
		if err != nil {
			return "", false, err
		}
		name, ok := nameToken.(string)
		if !ok {
			return "", false, errors.New("expected JSON object key")
		}
		if name == key {
			var value string
			if err := dec.Decode(&value); err != nil {
				return "", false, err
			}
			return strings.TrimSpace(value), true, nil
		}
		var discard json.RawMessage
		if err := dec.Decode(&discard); err != nil {
			return "", false, err
		}
	}
	return "", false, nil
}
