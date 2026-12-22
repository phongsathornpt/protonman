package userprefs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/phongsathornpt/protonman/packages/shared/appdirs"
	"github.com/phongsathornpt/protonman/packages/shared/fsutil"
	"github.com/phongsathornpt/protonman/packages/shared/safeio"
)

const (
	maxConfigBytes = 4 << 20
	lockSuffix     = ".lock"
)

var writeMu sync.Mutex

// WithConfigLock serializes user config.json mutations both in-process and
// across CLI/Desktop OS processes using a shared advisory flock file.
func WithConfigLock(ctx context.Context, configPath string, fn func() error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	return fsutil.WithFileLock(ctx, configPath+lockSuffix, fn)
}

// LoadKey reads a single JSON value from the top-level "preferences" map in
// ~/.protonman/config.json (or homeDir/.protonman/config.json when provided).
// Returns (nil, false, nil) when the file or key does not exist.
func LoadKey(ctx context.Context, homeDir, key string) (json.RawMessage, bool, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
	}
	dirs, err := appdirs.Resolve(homeDir)
	if err != nil {
		return nil, false, err
	}
	doc, exists, err := readRawDocument(dirs.Config)
	if err != nil || !exists {
		return nil, false, err
	}
	rawPrefs, ok := doc["preferences"]
	if !ok || len(rawPrefs) == 0 {
		return nil, false, nil
	}
	var prefs map[string]json.RawMessage
	if err := json.Unmarshal(rawPrefs, &prefs); err != nil {
		return nil, false, fmt.Errorf("decode config preferences: %w", err)
	}
	val, ok := prefs[key]
	if !ok || len(val) == 0 {
		return nil, false, nil
	}
	return append(json.RawMessage(nil), val...), true, nil
}

// SaveKey atomically updates a single JSON value in the top-level "preferences"
// map of ~/.protonman/config.json, preserving all other fields and keys.
// Writes are synchronized across processes via WithConfigLock and reject symlinks.
func SaveKey(ctx context.Context, homeDir, key string, value json.RawMessage) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("preference key must not be empty")
	}
	if !json.Valid(value) {
		return fmt.Errorf("invalid JSON value for preference %q", key)
	}
	dirs, err := appdirs.Resolve(homeDir)
	if err != nil {
		return err
	}
	return WithConfigLock(ctx, dirs.Config, func() error {
		doc, _, err := readRawDocument(dirs.Config)
		if err != nil {
			return err
		}
		if doc == nil {
			doc = make(map[string]json.RawMessage)
		}
		prefs := make(map[string]json.RawMessage)
		if rawPrefs, ok := doc["preferences"]; ok && len(rawPrefs) > 0 {
			if err := json.Unmarshal(rawPrefs, &prefs); err != nil {
				return fmt.Errorf("decode config preferences: %w", err)
			}
		}
		if prefs == nil {
			prefs = make(map[string]json.RawMessage)
		}
		prefs[key] = append(json.RawMessage(nil), value...)
		encodedPrefs, err := json.Marshal(prefs)
		if err != nil {
			return fmt.Errorf("encode config preferences: %w", err)
		}
		doc["preferences"] = encodedPrefs
		encodedDoc, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return fmt.Errorf("encode config file: %w", err)
		}
		encodedDoc = append(encodedDoc, '\n')
		return fsutil.WriteAtomic(ctx, dirs.Config, encodedDoc, fsutil.WriteOptions{
			DirMode:  0o700,
			FileMode: 0o600,
			SyncDir:  true,
		})
	})
}

func readRawDocument(path string) (map[string]json.RawMessage, bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("inspect config file %q: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, false, fmt.Errorf("refusing config access through symlink: %s", path)
	}
	data, err := safeio.ReadFileBounded(path, maxConfigBytes, safeio.ReadOptions{
		RejectSymlink:  true,
		RequireRegular: true,
	})
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read config file %q: %w", path, err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, false, fmt.Errorf("decode config file %q: %w", path, err)
	}
	return doc, true, nil
}
