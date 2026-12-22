package sessionfs

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/session"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

const (
	maxSessionAttachmentBytes = 32 * 1024 * 1024
	// maxSessionAttachmentsTotalBytes bounds unique decoded attachment bytes
	// hydrated for one session. Per-image limits alone allowed a session with
	// many historical images to materialize an unbounded amount of base64.
	maxSessionAttachmentsTotalBytes = 64 * 1024 * 1024
	maxAttachmentDigestCacheEntries = 1024
)

type attachmentDigest struct {
	name string
	size int
}

// attachmentDigestCache maps a SHA-256 of the base64 input string to the
// externalized blob identity. It stores only digests and names so repeated
// saves of a conversation with unchanged images avoid decoding every image
// payload again without retaining the payload itself.
type attachmentDigestCache struct {
	mu      sync.Mutex
	entries map[[32]byte]attachmentDigest
}

func (c *attachmentDigestCache) lookup(key [32]byte, attachmentsDir string) (attachmentDigest, bool) {
	c.mu.Lock()
	entry, ok := c.entries[key]
	c.mu.Unlock()
	if !ok {
		return attachmentDigest{}, false
	}
	if _, err := os.Stat(filepath.Join(attachmentsDir, entry.name)); err != nil {
		c.mu.Lock()
		if current, exists := c.entries[key]; exists && current == entry {
			delete(c.entries, key)
		}
		c.mu.Unlock()
		return attachmentDigest{}, false
	}
	return entry, true
}

func (c *attachmentDigestCache) remember(key [32]byte, entry attachmentDigest) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[[32]byte]attachmentDigest)
	}
	if len(c.entries) >= maxAttachmentDigestCacheEntries {
		c.entries = make(map[[32]byte]attachmentDigest)
	}
	c.entries[key] = entry
}

func sha256StringDigest(value string) [32]byte {
	hasher := sha256.New()
	var buffer [32 * 1024]byte
	for len(value) > 0 {
		chunk := value
		if len(chunk) > len(buffer) {
			chunk = chunk[:len(buffer)]
		}
		copy(buffer[:], chunk)
		_, _ = hasher.Write(buffer[:len(chunk)])
		value = value[len(chunk):]
	}
	var digest [32]byte
	hasher.Sum(digest[:0])
	return digest
}

func (s *FileStore) externalizeImageParts(resources session.Resources, state State) (State, error) {
	return s.externalizeImagePartsWithinBudget(resources, state, maxSessionAttachmentsTotalBytes)
}

func (s *FileStore) externalizeImagePartsWithinBudget(resources session.Resources, state State, maxTotalBytes int) (State, error) {
	needsDirectory := false
	decodedByDigest := make(map[[32]byte]attachmentDigest)
	seenBlobs := make(map[string]struct{})
	totalBytes := 0
	countBlob := func(name string, size int) error {
		if _, seen := seenBlobs[name]; seen {
			return nil
		}
		if maxTotalBytes > 0 && totalBytes+size > maxTotalBytes {
			return fmt.Errorf("session attachments exceed %d byte aggregate limit", maxTotalBytes)
		}
		seenBlobs[name] = struct{}{}
		totalBytes += size
		return nil
	}
	for messageIndex := range state.Messages {
		for partIndex := range state.Messages[messageIndex].Parts {
			part := &state.Messages[messageIndex].Parts[partIndex]
			if part.Type != domain.ContentPartImage {
				continue
			}
			if strings.TrimSpace(part.Data) == "" {
				name := strings.TrimSpace(part.Blob)
				if name == "" {
					return State{}, fmt.Errorf("session image part has neither data nor blob reference")
				}
				if err := validateAttachmentBlobName(name); err != nil {
					return State{}, err
				}
				if _, seen := seenBlobs[name]; !seen {
					info, statErr := os.Stat(filepath.Join(resources.Attachments, name))
					if statErr != nil {
						return State{}, fmt.Errorf("stat session attachment %q: %w", name, statErr)
					}
					if !info.Mode().IsRegular() {
						return State{}, fmt.Errorf("session attachment %q is not a regular file", name)
					}
					if info.Size() > maxSessionAttachmentBytes {
						return State{}, fmt.Errorf("session attachment %q exceeds %d byte limit", name, maxSessionAttachmentBytes)
					}
					if err := countBlob(name, int(info.Size())); err != nil {
						return State{}, err
					}
				}
				part.Blob = name
				continue
			}
			needsDirectory = true
			data := part.Data
			key := sha256StringDigest(data)
			entry, ok := decodedByDigest[key]
			if !ok {
				entry, ok = s.attachmentDigests.lookup(key, resources.Attachments)
				if !ok {
					raw, err := base64.StdEncoding.DecodeString(data)
					if err != nil {
						return State{}, fmt.Errorf("decode session image part: %w", err)
					}
					if len(raw) > maxSessionAttachmentBytes {
						return State{}, fmt.Errorf("session image part exceeds %d byte limit", maxSessionAttachmentBytes)
					}
					entry = attachmentDigest{name: attachmentBlobName(raw), size: len(raw)}
					if err := countBlob(entry.name, entry.size); err != nil {
						return State{}, err
					}
					if err := writeAttachmentBlob(resources.Attachments, entry.name, raw); err != nil {
						return State{}, err
					}
					s.attachmentDigests.remember(key, entry)
					raw = nil
				} else if err := countBlob(entry.name, entry.size); err != nil {
					return State{}, err
				}
				decodedByDigest[key] = entry
			}
			part.Blob = entry.name
			part.Data = ""
		}
	}
	if needsDirectory {
		if err := os.Chmod(resources.Attachments, 0o700); err != nil {
			return State{}, fmt.Errorf("protect session attachment directory: %w", err)
		}
	}
	return state, nil
}

func hydrateImageParts(resources session.Resources, state State) (State, error) {
	return hydrateImagePartsWithinBudget(resources, state, maxSessionAttachmentsTotalBytes)
}

func hydrateImagePartsWithinBudget(resources session.Resources, state State, maxTotalBytes int) (State, error) {
	hydrated := make(map[string]string)
	totalBytes := 0
	for messageIndex := range state.Messages {
		for partIndex := range state.Messages[messageIndex].Parts {
			part := &state.Messages[messageIndex].Parts[partIndex]
			if part.Type != domain.ContentPartImage || strings.TrimSpace(part.Data) != "" {
				continue
			}
			name := strings.TrimSpace(part.Blob)
			if err := validateAttachmentBlobName(name); err != nil {
				return State{}, err
			}
			data, ok := hydrated[name]
			if !ok {
				path := filepath.Join(resources.Attachments, name)
				file, err := os.Open(path)
				if err != nil {
					return State{}, fmt.Errorf("open session attachment %q: %w", name, err)
				}
				readLimit := maxSessionAttachmentBytes
				aggregateBounded := false
				if maxTotalBytes > 0 {
					remaining := maxTotalBytes - totalBytes
					if remaining < 0 {
						remaining = 0
					}
					if remaining < readLimit {
						readLimit = remaining
						aggregateBounded = true
					}
				}
				raw, readErr := io.ReadAll(io.LimitReader(file, int64(readLimit)+1))
				closeErr := file.Close()
				if readErr != nil {
					return State{}, fmt.Errorf("read session attachment %q: %w", name, readErr)
				}
				if closeErr != nil {
					return State{}, fmt.Errorf("close session attachment %q: %w", name, closeErr)
				}
				if len(raw) > readLimit {
					if aggregateBounded {
						return State{}, fmt.Errorf("session attachments exceed %d byte aggregate limit", maxTotalBytes)
					}
					return State{}, fmt.Errorf("session attachment %q exceeds %d byte limit", name, maxSessionAttachmentBytes)
				}
				if maxTotalBytes > 0 && totalBytes+len(raw) > maxTotalBytes {
					return State{}, fmt.Errorf("session attachments exceed %d byte aggregate limit", maxTotalBytes)
				}
				if attachmentBlobName(raw) != name {
					return State{}, fmt.Errorf("session attachment %q failed digest verification", name)
				}
				totalBytes += len(raw)
				data = base64.StdEncoding.EncodeToString(raw)
				raw = nil
				hydrated[name] = data
			}
			part.Data = data
		}
	}
	return state, nil
}

func attachmentBlobName(raw []byte) string {
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:]) + ".img"
}

func validateAttachmentBlobName(name string) error {
	if name == "" || filepath.Base(name) != name || !strings.HasSuffix(name, ".img") {
		return fmt.Errorf("invalid session attachment reference %q", name)
	}
	hexDigest := strings.TrimSuffix(name, ".img")
	if len(hexDigest) != sha256.Size*2 {
		return fmt.Errorf("invalid session attachment reference %q", name)
	}
	if _, err := hex.DecodeString(hexDigest); err != nil {
		return fmt.Errorf("invalid session attachment reference %q: %w", name, err)
	}
	return nil
}

func writeAttachmentBlob(root, name string, raw []byte) (writeErr error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return fmt.Errorf("create session attachment directory: %w", err)
	}
	path := filepath.Join(root, name)
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() == int64(len(raw)) {
		return nil
	}
	file, err := os.CreateTemp(root, ".attachment-*.tmp")
	if err != nil {
		return fmt.Errorf("create session attachment temp file: %w", err)
	}
	temporaryPath := file.Name()
	closed := false
	defer func() {
		if !closed {
			if closeErr := file.Close(); closeErr != nil && writeErr == nil {
				writeErr = closeErr
			}
		}
		_ = os.Remove(temporaryPath)
	}()
	if err := file.Chmod(0o600); err != nil {
		return fmt.Errorf("protect session attachment temp file: %w", err)
	}
	if _, err := file.Write(raw); err != nil {
		return fmt.Errorf("write session attachment: %w", err)
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync session attachment: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close session attachment: %w", err)
	}
	closed = true
	if err := os.Rename(temporaryPath, path); err != nil {
		return fmt.Errorf("install session attachment: %w", err)
	}
	return nil
}

// pruneAttachmentBlobs removes digest-named image sidecars that are no longer
// referenced by the committed session state. Unknown files are left untouched:
// this cleanup owns only the blob namespace it can validate.
func pruneAttachmentBlobs(resources session.Resources, state State) error {
	referenced := make(map[string]struct{})
	for _, message := range state.Messages {
		for _, part := range message.Parts {
			if part.Type != domain.ContentPartImage {
				continue
			}
			name := strings.TrimSpace(part.Blob)
			if name == "" {
				continue
			}
			if err := validateAttachmentBlobName(name); err != nil {
				return err
			}
			referenced[name] = struct{}{}
		}
	}

	entries, err := os.ReadDir(resources.Attachments)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read session attachment directory for cleanup: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if validateAttachmentBlobName(name) != nil {
			continue
		}
		if _, keep := referenced[name]; keep {
			continue
		}
		if err := os.Remove(filepath.Join(resources.Attachments, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove stale session attachment %q: %w", name, err)
		}
	}
	return nil
}
