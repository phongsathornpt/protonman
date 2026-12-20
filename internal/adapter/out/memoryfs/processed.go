package memoryfs

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/phongsathornpt/protonman/internal/platform/fsutil"
)

type processedFile struct {
	Version   int               `json:"version"`
	Revisions map[string]uint64 `json:"revisions"`
}

func (s *FileStore) ProcessedRevision(ctx context.Context, sessionID string) (uint64, bool, error) {
	sessionID = strings.TrimSpace(sessionID)
	if !safeSegment(sessionID) {
		return 0, false, fmt.Errorf("invalid memory session id %q", sessionID)
	}
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	state, err := s.loadProcessed()
	if err != nil {
		return 0, false, err
	}
	revision, ok := state.Revisions[sessionID]
	return revision, ok, nil
}

func (s *FileStore) MarkProcessed(ctx context.Context, sessionID string, revision uint64) error {
	sessionID = strings.TrimSpace(sessionID)
	if !safeSegment(sessionID) {
		return fmt.Errorf("invalid memory session id %q", sessionID)
	}
	dir := filepath.Join(s.root, "v1", "sources")
	return s.withScopeLock(ctx, dir, func() error {
		state, err := s.loadProcessed()
		if err != nil {
			return err
		}
		if previous, ok := state.Revisions[sessionID]; ok && previous >= revision {
			return nil
		}
		state.Revisions[sessionID] = revision
		return s.writeProcessed(ctx, state)
	})
}

func (s *FileStore) loadProcessed() (processedFile, error) {
	path := filepath.Join(s.root, "v1", "sources", "processed.json")
	var state processedFile
	found, err := fsutil.ReadJSON(path, 16<<20, &state)
	if err != nil {
		return processedFile{}, fmt.Errorf("decode processed memory revisions: %w", err)
	}
	if !found {
		return processedFile{Version: schemaVersion, Revisions: map[string]uint64{}}, nil
	}
	if state.Version != schemaVersion {
		return processedFile{}, fmt.Errorf("unsupported processed memory version %d", state.Version)
	}
	if state.Revisions == nil {
		state.Revisions = map[string]uint64{}
	}
	return state, nil
}

func (s *FileStore) writeProcessed(ctx context.Context, state processedFile) error {
	dir := filepath.Join(s.root, "v1", "sources")
	encoded, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode processed memory revisions: %w", err)
	}
	encoded = append(encoded, '\n')
	if err := fsutil.WriteAtomic(ctx, filepath.Join(dir, "processed.json"), encoded, fsutil.WriteOptions{
		DirMode:     0o700,
		FileMode:    0o600,
		TempPattern: ".processed-*.tmp",
	}); err != nil {
		return fmt.Errorf("install processed memory revisions: %w", err)
	}
	return nil
}
