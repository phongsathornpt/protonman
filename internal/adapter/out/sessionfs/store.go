// Package sessionfs implements the filesystem session repository adapter.
package sessionfs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/phongsathornpt/protonman/internal/core/session"
	"github.com/phongsathornpt/protonman/pkg/proton-sdk/domain"
)

type State = session.State
type Summary = session.Summary
type ListOptions = session.ListOptions

var _ session.Repository = (*FileStore)(nil)
var _ session.MetadataRepository = (*FileStore)(nil)

// FileStore stores each session as an aggregate directory below root:
// <root>/<session-id>/state.json.
type FileStore struct {
	root string
	// attachmentDigests avoids re-decoding unchanged base64 image payloads on
	// repeated saves. It stores only digests and blob names.
	attachmentDigests attachmentDigestCache
}

func NewFileStore(root string) (*FileStore, error) {
	if strings.TrimSpace(root) == "" {
		return nil, fmt.Errorf("session store root is required")
	}
	return &FileStore{root: root}, nil
}

func (s *FileStore) decodeState(ctx context.Context, sessionID string) (State, bool, error) {
	if err := session.ValidateID(sessionID); err != nil {
		return State{}, false, err
	}
	if err := ctx.Err(); err != nil {
		return State{}, false, fmt.Errorf("before loading session: %w", err)
	}
	file, err := os.Open(s.path(sessionID))
	if errors.Is(err, os.ErrNotExist) {
		return State{}, false, nil
	}
	if err != nil {
		return State{}, false, fmt.Errorf("open session state: %w", err)
	}
	var state State
	decodeErr := json.NewDecoder(file).Decode(&state)
	closeErr := file.Close()
	if decodeErr != nil {
		return State{}, false, fmt.Errorf("decode session state: %w", decodeErr)
	}
	if closeErr != nil {
		return State{}, false, fmt.Errorf("close session state: %w", closeErr)
	}
	return state, true, nil
}

func (s *FileStore) Load(ctx context.Context, sessionID string) (State, bool, error) {
	state, found, err := s.decodeState(ctx, sessionID)
	if err != nil || !found {
		return state, found, err
	}
	resources, err := session.ResolveResources(s.root, sessionID)
	if err != nil {
		return State{}, false, err
	}
	state, err = hydrateImageParts(resources, state)
	if err != nil {
		return State{}, false, err
	}
	state, err = session.NormalizeLoadedState(sessionID, state)
	if err != nil {
		return State{}, false, err
	}
	return state, true, nil
}

// LoadMetadata decodes persisted state without reading or base64-encoding image
// sidecars. Metadata callers keep only blob references on image parts.
func (s *FileStore) LoadMetadata(ctx context.Context, sessionID string) (State, bool, error) {
	state, found, err := s.decodeState(ctx, sessionID)
	if err != nil || !found {
		return state, found, err
	}
	state, err = session.NormalizeLoadedState(sessionID, state)
	if err != nil {
		return State{}, false, err
	}
	return state, true, nil
}

// LoadSummary reads only the fields ListSummaries needs, streaming the
// messages array element by element instead of materializing every message:
// it captures the preview from the first user message and counts the rest.
// Startup listing hundreds of sessions previously parsed every full state
// (all messages) per session and inflated peak heap with transient clones.
// errSummaryWorkspaceMismatch stops summary decoding as soon as a session's
// workspace_key differs from the requested filter. State documents serialize
// workspace_key near the top, so project listings avoid reading every large
// messages array in other workspaces.
var errSummaryWorkspaceMismatch = errors.New("summary workspace mismatch")

func (s *FileStore) LoadSummary(ctx context.Context, sessionID string) (Summary, bool, error) {
	return s.loadSummary(ctx, sessionID, "")
}

func (s *FileStore) loadSummary(ctx context.Context, sessionID, workspaceFilter string) (Summary, bool, error) {
	if err := session.ValidateID(sessionID); err != nil {
		return Summary{}, false, err
	}
	if err := ctx.Err(); err != nil {
		return Summary{}, false, fmt.Errorf("before loading session summary: %w", err)
	}
	file, err := os.Open(s.path(sessionID))
	if errors.Is(err, os.ErrNotExist) {
		return Summary{}, false, nil
	}
	if err != nil {
		return Summary{}, false, fmt.Errorf("open session state: %w", err)
	}
	defer file.Close()

	summary := Summary{ID: sessionID}
	dec := json.NewDecoder(file)
	if err := decodeSummaryObject(dec, &summary, workspaceFilter); err != nil {
		if errors.Is(err, errSummaryWorkspaceMismatch) {
			return summary, true, nil
		}
		return Summary{}, false, fmt.Errorf("decode session state: %w", err)
	}
	return summary, true, nil
}

func decodeSummaryObject(dec *json.Decoder, summary *Summary, workspaceFilter string) error {
	token, err := dec.Token()
	if err != nil {
		return err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return fmt.Errorf("expected state object")
	}
	for dec.More() {
		keyToken, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := keyToken.(string)
		switch key {
		case "workspace_key":
			err = dec.Decode(&summary.WorkspaceKey)
			if err == nil && workspaceFilter != "" && summary.WorkspaceKey != workspaceFilter {
				return errSummaryWorkspaceMismatch
			}
		case "workspace_name":
			err = dec.Decode(&summary.WorkspaceName)
		case "workspace_path":
			err = dec.Decode(&summary.WorkspacePath)
		case "title":
			err = dec.Decode(&summary.Title)
		case "created_at":
			err = dec.Decode(&summary.CreatedAt)
		case "updated_at":
			err = dec.Decode(&summary.UpdatedAt)
		case "agent_profile":
			err = dec.Decode(&summary.AgentProfile)
		case "reasoning_effort":
			err = dec.Decode(&summary.ReasoningEffort)
		case "low_concurrency_mode":
			err = dec.Decode(&summary.LowConcurrencyMode)
		case "messages":
			err = decodeSummaryMessages(dec, summary)
		default:
			var skip json.RawMessage
			err = dec.Decode(&skip)
		}
		if err != nil {
			return err
		}
	}
	_, err = dec.Token()
	return err
}

func decodeSummaryMessages(dec *json.Decoder, summary *Summary) error {
	token, err := dec.Token()
	if err != nil {
		return err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '[' {
		return fmt.Errorf("expected messages array")
	}
	for dec.More() {
		var message struct {
			Role    domain.Role `json:"role"`
			Content string      `json:"content,omitempty"`
		}
		if err := dec.Decode(&message); err != nil {
			return err
		}
		summary.MessageCount++
		if summary.Preview == "" && message.Role == domain.RoleUser {
			summary.Preview = session.Preview([]session.Message{{Role: message.Role, Content: message.Content}})
		}
	}
	_, err = dec.Token()
	return err
}

func (s *FileStore) LatestSession(ctx context.Context, prefix string) (string, State, bool, error) {
	ids, err := s.List(ctx, prefix)
	if err != nil {
		return "", State{}, false, err
	}
	for _, id := range ids {
		state, found, loadErr := s.Load(ctx, id)
		if loadErr == nil && found {
			return id, state, true, nil
		}
	}
	return "", State{}, false, nil
}

func (s *FileStore) Save(ctx context.Context, sessionID string, state State) error {
	if err := session.ValidateID(sessionID); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("before saving session: %w", err)
	}
	return s.withSessionLock(ctx, sessionID, func() error { return s.saveLocked(ctx, sessionID, state) })
}

func (s *FileStore) saveLocked(ctx context.Context, sessionID string, state State) (saveErr error) {
	var existing *State
	if loaded, found, loadErr := s.LoadMetadata(ctx, sessionID); loadErr != nil {
		return loadErr
	} else if found {
		existing = &loaded
	}
	prepared, err := session.PrepareStateForSave(sessionID, state, existing, time.Now().UTC())
	if err != nil {
		return err
	}
	resources, err := session.ResolveResources(s.root, sessionID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(resources.Root, 0o700); err != nil {
		return fmt.Errorf("create session directory: %w", err)
	}
	if err := os.Chmod(resources.Root, 0o700); err != nil {
		return fmt.Errorf("protect session directory: %w", err)
	}
	prepared, err = s.externalizeImageParts(resources, prepared)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(resources.Root, ".state-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary session state: %w", err)
	}
	temporaryPath := file.Name()
	closed := false
	defer func() {
		if !closed {
			if closeErr := file.Close(); closeErr != nil && saveErr == nil {
				saveErr = fmt.Errorf("close temporary session state: %w", closeErr)
			}
		}
		if removeErr := os.Remove(temporaryPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) && saveErr == nil {
			saveErr = fmt.Errorf("remove temporary session state: %w", removeErr)
		}
	}()
	if err := file.Chmod(0o600); err != nil {
		return fmt.Errorf("protect temporary session state: %w", err)
	}
	if err := json.NewEncoder(file).Encode(prepared); err != nil {
		return fmt.Errorf("encode session state: %w", err)
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync session state: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close session state: %w", err)
	}
	closed = true
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("before installing session state: %w", err)
	}
	if err := os.Rename(temporaryPath, resources.State); err != nil {
		return fmt.Errorf("install session state: %w", err)
	}
	// State installation is the commit point. Sidecar cleanup happens only
	// afterwards so a crash can leak an orphan but can never leave state.json
	// referencing a blob that was deleted before commit. Cleanup failure is
	// therefore non-fatal; reporting Save as failed after commit would make a
	// retry race the already-advanced session revision.
	if err := pruneAttachmentBlobs(resources, prepared); err != nil {
		slog.WarnContext(ctx, "session attachment cleanup failed", "session_id", sessionID, "error", err)
	}
	return nil
}

func (s *FileStore) Delete(ctx context.Context, sessionID string) error {
	if err := session.ValidateID(sessionID); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("before deleting session: %w", err)
	}
	return s.withSessionLock(ctx, sessionID, func() error {
		resources, err := session.ResolveResources(s.root, sessionID)
		if err != nil {
			return err
		}
		if err := os.RemoveAll(resources.Root); err != nil {
			return fmt.Errorf("delete session directory: %w", err)
		}
		return nil
	})
}

const sessionLockStaleAfter = 2 * time.Minute

func (s *FileStore) withSessionLock(ctx context.Context, sessionID string, fn func() error) error {
	if err := os.MkdirAll(s.root, 0o700); err != nil {
		return fmt.Errorf("create session store: %w", err)
	}
	if err := os.Chmod(s.root, 0o700); err != nil {
		return fmt.Errorf("protect session store: %w", err)
	}
	lockPath := filepath.Join(s.root, "."+sessionID+".lock")
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := os.Mkdir(lockPath, 0o700)
		if err == nil {
			defer os.Remove(lockPath)
			return fn()
		}
		if !errors.Is(err, os.ErrExist) {
			return fmt.Errorf("acquire session lock: %w", err)
		}
		if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > sessionLockStaleAfter {
			_ = os.Remove(lockPath)
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

type candidate struct {
	id      string
	modTime time.Time
}

func (s *FileStore) List(ctx context.Context, prefix string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("before listing sessions: %w", err)
	}
	entries, err := os.ReadDir(s.root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read session directory: %w", err)
	}
	byID := make(map[string]candidate, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		id := entry.Name()
		statePath := filepath.Join(s.root, id, session.StateFileName)
		if _, statErr := os.Stat(statePath); statErr != nil {
			continue
		}
		if err := session.ValidateID(id); err != nil {
			continue
		}
		if prefix != "" && id != prefix && !strings.HasPrefix(id, prefix+"-") {
			continue
		}
		info, statErr := os.Stat(statePath)
		if statErr != nil {
			continue
		}
		cand := candidate{id: id, modTime: info.ModTime()}
		if previous, exists := byID[id]; !exists || cand.modTime.After(previous.modTime) {
			byID[id] = cand
		}
	}
	candidates := make([]candidate, 0, len(byID))
	for _, cand := range byID {
		candidates = append(candidates, cand)
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].modTime.Equal(candidates[j].modTime) {
			return candidates[i].id > candidates[j].id
		}
		return candidates[i].modTime.After(candidates[j].modTime)
	})
	ids := make([]string, 0, len(candidates))
	for _, cand := range candidates {
		ids = append(ids, cand.id)
	}
	return ids, nil
}

func (s *FileStore) ListSummaries(ctx context.Context, options ListOptions) ([]Summary, error) {
	ids, err := s.List(ctx, options.Prefix)
	if err != nil {
		return nil, err
	}
	results := make([]Summary, len(ids))
	loaded := make([]bool, len(ids))
	workers := min(8, max(1, runtime.GOMAXPROCS(0)), len(ids))
	if workers <= 1 {
		for index, id := range ids {
			summary, found, loadErr := s.loadSummary(ctx, id, options.WorkspaceKey)
			if loadErr != nil || !found {
				continue
			}
			if options.WorkspaceKey != "" && summary.WorkspaceKey != options.WorkspaceKey {
				continue
			}
			results[index] = summary
			loaded[index] = true
		}
	} else {
		jobs := make(chan int)
		var wg sync.WaitGroup
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				for index := range jobs {
					if ctx.Err() != nil {
						return
					}
					summary, found, loadErr := s.loadSummary(ctx, ids[index], options.WorkspaceKey)
					if loadErr != nil || !found {
						continue
					}
					if options.WorkspaceKey != "" && summary.WorkspaceKey != options.WorkspaceKey {
						continue
					}
					results[index] = summary
					loaded[index] = true
				}
			}()
		}
		for index := range ids {
			select {
			case <-ctx.Done():
				close(jobs)
				wg.Wait()
				return nil, fmt.Errorf("list session summaries: %w", ctx.Err())
			case jobs <- index:
			}
		}
		close(jobs)
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("list session summaries: %w", err)
		}
	}
	summaries := make([]Summary, 0, len(ids))
	for index := range ids {
		if loaded[index] {
			summaries = append(summaries, results[index])
		}
	}
	sort.Slice(summaries, func(i, j int) bool {
		if summaries[i].UpdatedAt.Equal(summaries[j].UpdatedAt) {
			return summaries[i].ID > summaries[j].ID
		}
		return summaries[i].UpdatedAt.After(summaries[j].UpdatedAt)
	})
	offset := options.Offset
	if offset < 0 {
		offset = 0
	}
	if offset >= len(summaries) {
		return []Summary{}, nil
	}
	summaries = summaries[offset:]
	if options.Limit > 0 && len(summaries) > options.Limit {
		summaries = summaries[:options.Limit]
	}
	return summaries, nil
}

func (s *FileStore) path(sessionID string) string {
	resources, _ := session.ResolveResources(s.root, sessionID)
	return resources.State
}
