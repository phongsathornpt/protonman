package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/phongsathornpt/protonman/packages/shared/fsutil"
	"github.com/phongsathornpt/protonman/packages/shared/safeio"
)

func decodeDocument(data []byte, path, label string) (fileDocument, error) {
	var doc fileDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return fileDocument{}, fmt.Errorf("decode %s %q: %w", label, path, err)
	}
	return doc, nil
}

func readDocument(path, label string, rejectSymlink bool) (fileDocument, bool, error) {
	if rejectSymlink {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return fileDocument{}, false, nil
		}
		if err != nil {
			return fileDocument{}, false, fmt.Errorf("inspect %s %q: %w", label, path, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fileDocument{}, false, fmt.Errorf("refusing %s write through symlink: %s", label, path)
		}
	}
	const maxConfigBytes = 4 << 20
	data, err := safeio.ReadFileBounded(path, maxConfigBytes, safeio.ReadOptions{RejectSymlink: rejectSymlink, RequireRegular: true})
	if errors.Is(err, os.ErrNotExist) {
		return fileDocument{}, false, nil
	}
	if err != nil {
		return fileDocument{}, false, fmt.Errorf("read %s %q: %w", label, path, err)
	}
	doc, err := decodeDocument(data, path, label)
	if err != nil {
		return fileDocument{}, false, err
	}
	return doc, true, nil
}

func writeDocumentAtomic(dir, path, label string, mode os.FileMode, doc fileDocument) error {
	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s json: %w", label, err)
	}
	encoded = append(encoded, '\n')
	if err := fsutil.WriteAtomic(context.Background(), path, encoded, fsutil.WriteOptions{
		FileMode:    mode,
		TempPattern: ".config-*.tmp",
	}); err != nil {
		return fmt.Errorf("persist %s: %w", label, err)
	}
	return nil
}
