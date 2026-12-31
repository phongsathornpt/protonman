//go:build desktop_mygo

package mygoui

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"

	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/imageprep"
)

type preparedDraftAttachment struct {
	name   string
	path   string
	mime   string
	width  int
	height int
	size   int64
	digest string
}

func sha256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func prepareDraftSnapshots(paths []string, limit int) ([]preparedDraftAttachment, []string) {
	if limit < 0 {
		limit = 0
	}
	var shots []preparedDraftAttachment
	var errs []string
	seenPath := make(map[string]struct{}, len(paths))
	seenDigest := make(map[string]struct{}, len(paths))
	for _, raw := range paths {
		clean := filepath.Clean(strings.TrimSpace(raw))
		if clean == "" {
			continue
		}
		if _, dup := seenPath[clean]; dup {
			continue
		}
		if len(shots) >= limit {
			errs = append(errs, fmt.Sprintf("Maximum %d images per prompt.", maxDraftAttachments))
			break
		}
		seenPath[clean] = struct{}{}
		shot, err := imageprep.SnapshotLocal(clean)
		if err != nil {
			if errors.Is(err, image.ErrFormat) || strings.Contains(strings.ToLower(err.Error()), "unknown format") || strings.Contains(strings.ToLower(err.Error()), "unsupported") {
				errs = append(errs, fmt.Sprintf("Unsupported file: %s", filepath.Base(clean)))
			} else {
				errs = append(errs, fmt.Sprintf("%s: %v", filepath.Base(clean), err))
			}
			continue
		}
		if !allowedImageMIME(shot.MIMEType) {
			errs = append(errs, fmt.Sprintf("Unsupported file: %s", filepath.Base(clean)))
			continue
		}
		digest := sha256Hex(shot.Bytes)
		if _, dup := seenDigest[digest]; dup {
			continue
		}
		seenDigest[digest] = struct{}{}
		shots = append(shots, preparedDraftAttachment{
			name:   filepath.Base(clean),
			path:   clean,
			mime:   shot.MIMEType,
			width:  shot.Width,
			height: shot.Height,
			size:   int64(len(shot.Bytes)),
			digest: digest,
		})
	}
	return shots, errs
}

func (s *appStore) addDraftAttachmentPaths(paths []string) {
	if len(paths) == 0 || s.ctrl == nil {
		return
	}
	key := s.activeDraftKey(s.ctrl.Snapshot())
	shots, errs := prepareDraftSnapshots(paths, maxDraftAttachments)
	s.commitDraftAttachments(key, shots, errs)
}

func (s *appStore) addDraftAttachmentPathsAsync(targetKey string, paths []string) {
	if len(paths) == 0 || s.ctrl == nil {
		return
	}
	s.mu.Lock()
	remaining := maxDraftAttachments - len(s.draftAttachmentsBySession[targetKey])
	s.mu.Unlock()
	if remaining <= 0 {
		s.commitDraftAttachments(targetKey, nil, []string{fmt.Sprintf("Maximum %d images per prompt.", maxDraftAttachments)})
		return
	}
	go func() {
		shots, errs := prepareDraftSnapshots(paths, remaining)
		s.post(func() {
			s.commitDraftAttachments(targetKey, shots, errs)
		})
	}()
}

func (s *appStore) commitDraftAttachments(key string, shots []preparedDraftAttachment, errs []string) {
	if s.ctrl == nil {
		return
	}
	activeKey := s.activeDraftKey(s.ctrl.Snapshot())
	s.mu.Lock()
	existing := append([]desktopstate.AttachmentState(nil), s.draftAttachmentsBySession[key]...)
	seenPath := make(map[string]struct{}, len(existing))
	seenDigest := make(map[string]struct{}, len(existing))
	for _, a := range existing {
		seenPath[a.Path] = struct{}{}
		if d := s.draftDigestsByID[a.ID]; d != "" {
			seenDigest[d] = struct{}{}
		}
	}
	added := 0
	allErrs := append([]string(nil), errs...)
	for _, shot := range shots {
		if _, dup := seenPath[shot.path]; dup {
			continue
		}
		if shot.digest != "" {
			if _, dup := seenDigest[shot.digest]; dup {
				continue
			}
		}
		if len(existing) >= maxDraftAttachments {
			maxMsg := fmt.Sprintf("Maximum %d images per prompt.", maxDraftAttachments)
			if len(allErrs) == 0 || allErrs[len(allErrs)-1] != maxMsg {
				allErrs = append(allErrs, maxMsg)
			}
			break
		}
		id := fmt.Sprintf("draft-%d-%d", time.Now().UnixNano(), added)
		existing = append(existing, desktopstate.AttachmentState{
			ID:        id,
			Name:      shot.name,
			Path:      shot.path,
			MIME:      shot.mime,
			Width:     shot.width,
			Height:    shot.height,
			SizeBytes: shot.size,
			Source:    "file",
		})
		seenPath[shot.path] = struct{}{}
		if shot.digest != "" {
			seenDigest[shot.digest] = struct{}{}
			s.draftDigestsByID[id] = shot.digest
		}
		added++
	}
	s.draftAttachmentsBySession[key] = existing
	errMsg := strings.Join(allErrs, " ")
	s.draftErrorBySession[key] = errMsg
	s.mu.Unlock()
	if activeKey == key {
		s.composerError.Set(errMsg)
	}
	s.syncNow()
}

func (s *appStore) addDraftAttachmentBytes(name string, data []byte, _ string) {
	if len(data) == 0 || s.ctrl == nil {
		return
	}
	snap := s.ctrl.Snapshot()
	key := s.activeDraftKey(snap)
	digest := sha256Hex(data)
	s.mu.Lock()
	existing := append([]desktopstate.AttachmentState(nil), s.draftAttachmentsBySession[key]...)
	for _, a := range existing {
		if s.draftDigestsByID[a.ID] == digest {
			s.mu.Unlock()
			return
		}
	}
	if len(existing) >= maxDraftAttachments {
		msg := fmt.Sprintf("Maximum %d images per prompt.", maxDraftAttachments)
		s.draftErrorBySession[key] = msg
		s.mu.Unlock()
		s.composerError.Set(msg)
		s.syncNow()
		return
	}
	s.mu.Unlock()

	tmpPath, width, height, err := imageprep.ValidateAndWriteTempPNG(data)
	if err != nil {
		msg := err.Error()
		s.mu.Lock()
		s.draftErrorBySession[key] = msg
		s.mu.Unlock()
		if s.activeDraftKey(s.ctrl.Snapshot()) == key {
			s.composerError.Set(msg)
		}
		s.syncNow()
		return
	}
	if name == "" {
		name = "pasted-image.png"
	}
	id := fmt.Sprintf("draft-%d", time.Now().UnixNano())
	s.mu.Lock()
	existing = append([]desktopstate.AttachmentState(nil), s.draftAttachmentsBySession[key]...)
	for _, a := range existing {
		if s.draftDigestsByID[a.ID] == digest {
			s.mu.Unlock()
			_ = os.Remove(tmpPath)
			return
		}
	}
	if len(existing) >= maxDraftAttachments {
		msg := fmt.Sprintf("Maximum %d images per prompt.", maxDraftAttachments)
		s.draftErrorBySession[key] = msg
		s.mu.Unlock()
		_ = os.Remove(tmpPath)
		if s.activeDraftKey(s.ctrl.Snapshot()) == key {
			s.composerError.Set(msg)
		}
		s.syncNow()
		return
	}
	existing = append(existing, desktopstate.AttachmentState{
		ID:        id,
		Name:      name,
		Path:      tmpPath,
		MIME:      "image/png",
		Width:     width,
		Height:    height,
		SizeBytes: int64(len(data)),
		Source:    "clipboard",
	})
	s.draftAttachmentsBySession[key] = existing
	s.draftDigestsByID[id] = digest
	s.ownedTempFiles[tmpPath] = true
	s.draftErrorBySession[key] = ""
	s.mu.Unlock()
	if s.activeDraftKey(s.ctrl.Snapshot()) == key {
		s.composerError.Set("")
	}
	s.syncNow()
}

func (s *appStore) removeDraftAttachment(id string) {
	if s.ctrl == nil {
		return
	}
	snap := s.ctrl.Snapshot()
	key := s.activeDraftKey(snap)
	var removePaths []string
	clearErr := false
	s.mu.Lock()
	items := s.draftAttachmentsBySession[key]
	filtered := make([]desktopstate.AttachmentState, 0, len(items))
	for _, a := range items {
		if a.ID == id {
			delete(s.draftDigestsByID, a.ID)
			if s.ownedTempFiles[a.Path] {
				delete(s.ownedTempFiles, a.Path)
				removePaths = append(removePaths, a.Path)
			}
			continue
		}
		filtered = append(filtered, a)
	}
	if len(filtered) == 0 {
		delete(s.draftAttachmentsBySession, key)
		clearErr = true
	} else {
		s.draftAttachmentsBySession[key] = filtered
		if len(filtered) < maxDraftAttachments && strings.HasPrefix(s.draftErrorBySession[key], "Maximum ") {
			clearErr = true
		}
	}
	if clearErr {
		delete(s.draftErrorBySession, key)
	}
	s.mu.Unlock()
	for _, p := range removePaths {
		_ = os.Remove(p)
	}
	if clearErr {
		s.composerError.Set("")
	}
	s.syncNow()
}

func (s *appStore) clearComposerError() {
	if s.ctrl != nil {
		key := s.activeDraftKey(s.ctrl.Snapshot())
		s.mu.Lock()
		delete(s.draftErrorBySession, key)
		s.mu.Unlock()
	}
	s.composerError.Set("")
}

func (s *appStore) findDraftAttachment(id string) (desktopstate.AttachmentState, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, list := range s.draftAttachmentsBySession {
		for _, a := range list {
			if a.ID == id {
				return a, true
			}
		}
	}
	return desktopstate.AttachmentState{}, false
}

func (s *appStore) cleanupOwnedTempFiles() {
	s.mu.Lock()
	paths := make([]string, 0, len(s.ownedTempFiles))
	for p := range s.ownedTempFiles {
		paths = append(paths, p)
	}
	clear(s.ownedTempFiles)
	s.mu.Unlock()
	for _, p := range paths {
		_ = os.Remove(p)
	}
}
