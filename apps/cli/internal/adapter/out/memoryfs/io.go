package memoryfs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/memory"
	"github.com/phongsathornpt/protonman/packages/shared/fsutil"
)

func (s *FileStore) loadUnlocked(dir string, scope memory.Scope, workspaceKey string) ([]memory.Entry, []string, error) {
	file, err := os.Open(filepath.Join(dir, "index.json"))
	if errors.Is(err, os.ErrNotExist) {
		return []memory.Entry{}, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("open memory index: %w", err)
	}
	var index indexFile
	decodeErr := json.NewDecoder(file).Decode(&index)
	closeErr := file.Close()
	if decodeErr != nil {
		return nil, nil, fmt.Errorf("decode memory index: %w", decodeErr)
	}
	if closeErr != nil {
		return nil, nil, fmt.Errorf("close memory index: %w", closeErr)
	}
	if index.Version != schemaVersion {
		return nil, nil, fmt.Errorf("unsupported memory index version %d", index.Version)
	}
	entries, err := validateEntries(scope, workspaceKey, index.Entries)
	if err != nil {
		return nil, nil, err
	}
	return entries, normalizeForgotten(index.Forgotten), nil
}

// normalizeForgotten returns the tombstone set de-duplicated in insertion order.
// Order is preserved (not sorted) so that when the set exceeds its bound the
// oldest forgets are evicted first rather than an arbitrary ID.
func normalizeForgotten(ids []string) []string {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func forgottenSet(ids []string) map[string]struct{} {
	if len(ids) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		set[id] = struct{}{}
	}
	return set
}

// filterForgotten drops entries whose ID is tombstoned.
func filterForgotten(entries []memory.Entry, set map[string]struct{}) []memory.Entry {
	if len(set) == 0 {
		return entries
	}
	kept := make([]memory.Entry, 0, len(entries))
	for _, entry := range entries {
		if _, drop := set[entry.ID]; drop {
			continue
		}
		kept = append(kept, entry)
	}
	return kept
}

// mergeForgotten appends newly forgotten IDs to the existing ordered tombstone
// set. Tombstones are retained indefinitely because Forget is a durable user
// correction; eviction would allow extraction to resurrect the entry.
func mergeForgotten(existing []string, added map[string]struct{}) []string {
	unique := normalizeForgotten(existing)
	if len(added) == 0 {
		return unique
	}
	present := make(map[string]struct{}, len(unique))
	for _, id := range unique {
		present[id] = struct{}{}
	}
	// Sort the additions for determinism, then append.
	newIDs := make([]string, 0, len(added))
	for id := range added {
		newIDs = append(newIDs, id)
	}
	sort.Strings(newIDs)
	for _, id := range newIDs {
		if _, ok := present[id]; ok {
			continue
		}
		present[id] = struct{}{}
		unique = append(unique, id)
	}
	return unique
}

func (s *FileStore) writeUnlocked(ctx context.Context, dir string, entries []memory.Entry, forgotten []string) (writeErr error) {
	encoded, err := json.MarshalIndent(indexFile{Version: schemaVersion, Entries: entries, Forgotten: normalizeForgotten(forgotten)}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode memory index: %w", err)
	}
	encoded = append(encoded, '\n')
	if err := fsutil.WriteAtomic(ctx, filepath.Join(dir, "index.json"), encoded, fsutil.WriteOptions{
		DirMode:     0o700,
		FileMode:    0o600,
		TempPattern: ".index-*.tmp",
	}); err != nil {
		return fmt.Errorf("install memory index: %w", err)
	}
	// Publish a new revision only after the write is durable, so a consumer that
	// observes the change is guaranteed to read the committed index.
	s.revision.Add(1)
	return nil
}

func (s *FileStore) withScopeLock(ctx context.Context, dir string, fn func() error) error {
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return fmt.Errorf("create memory store: %w", err)
	}
	if err := os.Chmod(parent, 0o700); err != nil {
		return fmt.Errorf("protect memory store: %w", err)
	}
	lockPath := dir + ".lock"
	if err := fsutil.WithFileLock(ctx, lockPath, fn); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		return fmt.Errorf("acquire memory lock: %w", err)
	}
	return nil
}
