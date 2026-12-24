//go:build desktop_wails

package controller

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	_ "golang.org/x/image/webp"

	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/imageprep"
	"github.com/phongsathornpt/protonman/packages/shared/pathutil"
	"github.com/phongsathornpt/protonman/packages/shared/safeio"
)

const (
	maxReplayAttachmentBytes = imageprep.MaxSnapshotBytes
	maxAttachmentCacheFiles  = 128
	maxAttachmentCacheBytes  = 64 << 20
	maxAttachmentCacheAge    = 14 * 24 * time.Hour
)

func PromptAttachmentsFromPaths(paths []string) []desktopstate.AttachmentState {
	if len(paths) == 0 {
		return nil
	}
	out := make([]desktopstate.AttachmentState, 0, len(paths))
	seen := make(map[string]bool, len(paths))
	for _, raw := range paths {
		path := strings.TrimSpace(raw)
		if path == "" {
			continue
		}
		clean := filepath.Clean(path)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, attachmentFromPath(clean, "Composer attachment"))
	}
	return out
}

func localAttachmentID(path string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(path)))
	return "local-" + hex.EncodeToString(sum[:16])
}

func attachmentFromPath(path string, source string) desktopstate.AttachmentState {
	name := filepath.Base(path)
	mime := pathutil.ImageMIMEForPath(path)
	format := formatForMIME(mime, filepath.Ext(path))
	attachment := desktopstate.AttachmentState{
		ID:     localAttachmentID(path),
		Name:   name,
		Path:   path,
		MIME:   mime,
		Format: format,
		Source: source,
	}
	if snapshot, err := imageprep.SnapshotLocal(path); err == nil {
		attachment.Width = snapshot.Width
		attachment.Height = snapshot.Height
		attachment.MIME = snapshot.MIMEType
		attachment.SizeBytes = int64(len(snapshot.Bytes))
		attachment.Format = formatForMIME(snapshot.MIMEType, filepath.Ext(path))
		return attachment
	}
	if info, err := safeio.Stat(path); err == nil && info.Mode().IsRegular() {
		attachment.SizeBytes = info.Size()
	}
	return attachment
}

func formatForMIME(mime string, ext string) string {
	value := strings.ToLower(strings.TrimSpace(mime))
	switch {
	case strings.Contains(value, "png") || strings.EqualFold(ext, ".png"):
		return "PNG"
	case strings.Contains(value, "jpeg") || strings.Contains(value, "jpg") || strings.EqualFold(ext, ".jpg") || strings.EqualFold(ext, ".jpeg"):
		return "JPEG"
	case strings.Contains(value, "gif") || strings.EqualFold(ext, ".gif"):
		return "GIF"
	case strings.Contains(value, "webp") || strings.EqualFold(ext, ".webp"):
		return "WEBP"
	default:
		trimmed := strings.ToUpper(strings.TrimPrefix(ext, "."))
		if trimmed == "" {
			return "IMAGE"
		}
		return trimmed
	}
}

func extensionForMIME(mime string) string {
	switch formatForMIME(mime, "") {
	case "PNG":
		return ".png"
	case "JPEG":
		return ".jpg"
	case "GIF":
		return ".gif"
	case "WEBP":
		return ".webp"
	default:
		return ".img"
	}
}

type imageContentBlock struct {
	Type     string `json:"type"`
	Name     string `json:"name"`
	MIMEType string `json:"mimeType"`
	Data     string `json:"data"`
}

// attachmentFromImageContent extracts the first valid image block from ACP
// content JSON and materializes it into the bounded desktop attachment cache.
func attachmentFromImageContent(raw json.RawMessage) (desktopstate.AttachmentState, bool) {
	attachments := attachmentsFromImageContent(raw)
	if len(attachments) == 0 {
		return desktopstate.AttachmentState{}, false
	}
	return attachments[0], true
}

// attachmentsFromImageContent extracts all valid image blocks from ACP content
// JSON and materializes them into the bounded desktop attachment cache so the
// viewer can reopen replayed history images without retaining base64 in state.
func attachmentsFromImageContent(raw json.RawMessage) []desktopstate.AttachmentState {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	var blocks []imageContentBlock
	switch raw[0] {
	case '{':
		var block imageContentBlock
		if json.Unmarshal(raw, &block) != nil || block.Type != "image" {
			return nil
		}
		blocks = []imageContentBlock{block}
	case '[':
		if json.Unmarshal(raw, &blocks) != nil {
			return nil
		}
	default:
		return nil
	}
	out := make([]desktopstate.AttachmentState, 0, len(blocks))
	for _, block := range blocks {
		if block.Type != "image" || strings.TrimSpace(block.Data) == "" {
			continue
		}
		if attachment, ok := materializeImageContent(block); ok {
			out = append(out, attachment)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func decodeBase64Bounded(encoded string, maxBytes int) ([]byte, error) {
	decoder := base64.NewDecoder(base64.StdEncoding, strings.NewReader(strings.TrimSpace(encoded)))
	raw, err := io.ReadAll(io.LimitReader(decoder, int64(maxBytes)+1))
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || len(raw) > maxBytes {
		return nil, fmt.Errorf("decoded attachment exceeds %d bytes", maxBytes)
	}
	return raw, nil
}

func materializeImageContent(block imageContentBlock) (desktopstate.AttachmentState, bool) {
	decoded, err := decodeBase64Bounded(block.Data, maxReplayAttachmentBytes)
	if err != nil {
		return desktopstate.AttachmentState{}, false
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(decoded))
	if err != nil {
		return desktopstate.AttachmentState{}, false
	}
	if err := imageprep.ValidateSourceDimensions(config.Width, config.Height); err != nil {
		return desktopstate.AttachmentState{}, false
	}
	mime := strings.TrimSpace(block.MIMEType)
	if mime == "" {
		mime = pathutil.ImageMIMEForPath("image." + format)
	}
	digest := sha256.Sum256(decoded)
	hexDigest := hex.EncodeToString(digest[:])
	ext := extensionForMIME(mime)
	dir, err := attachmentCacheDir()
	if err != nil {
		return desktopstate.AttachmentState{}, false
	}
	path := filepath.Join(dir, hexDigest+ext)
	if info, statErr := os.Stat(path); statErr != nil || !info.Mode().IsRegular() {
		if err := writeAttachmentCacheFile(dir, path, decoded); err != nil {
			return desktopstate.AttachmentState{}, false
		}
		pruneAttachmentCache(dir, path, maxAttachmentCacheFiles, maxAttachmentCacheBytes, maxAttachmentCacheAge, time.Now())
	}
	name := strings.TrimSpace(block.Name)
	if name == "" {
		name = "attachment-" + hexDigest[:8] + ext
	}
	return desktopstate.AttachmentState{
		ID:        hexDigest,
		Name:      name,
		Path:      path,
		Width:     config.Width,
		Height:    config.Height,
		SizeBytes: int64(len(decoded)),
		MIME:      mime,
		Format:    strings.ToUpper(format),
		Source:    "Session attachment",
	}, true
}

func attachmentCacheDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil || strings.TrimSpace(base) == "" {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "protonman", "attachments")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func writeAttachmentCacheFile(dir, path string, raw []byte) (writeErr error) {
	temp, err := os.CreateTemp(dir, ".attachment-*.tmp")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	closed := false
	defer func() {
		if !closed {
			_ = temp.Close()
		}
		_ = os.Remove(tempName)
	}()
	if err := temp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := temp.Write(raw); err != nil {
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	closed = true
	if err := os.Rename(tempName, path); err != nil {
		if info, statErr := os.Stat(path); statErr == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return nil
		}
		return fmt.Errorf("install attachment cache: %w", err)
	}
	return nil
}

func pruneAttachmentCache(dir, keepPath string, maxFiles int, maxBytes int64, maxAge time.Duration, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type cachedFile struct {
		path    string
		size    int64
		modTime time.Time
	}
	keepClean := filepath.Clean(keepPath)
	files := make([]cachedFile, 0, len(entries))
	var totalBytes int64
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".attachment-") {
			continue
		}
		fullPath := filepath.Join(dir, entry.Name())
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, cachedFile{path: fullPath, size: info.Size(), modTime: info.ModTime()})
		totalBytes += info.Size()
	}
	slices.SortFunc(files, func(a, b cachedFile) int {
		if a.modTime.Before(b.modTime) {
			return -1
		}
		if a.modTime.After(b.modTime) {
			return 1
		}
		return strings.Compare(a.path, b.path)
	})
	remaining := len(files)
	for _, file := range files {
		if filepath.Clean(file.path) == keepClean {
			continue
		}
		expired := maxAge > 0 && now.Sub(file.modTime) > maxAge
		overLimit := (maxFiles > 0 && remaining > maxFiles) || (maxBytes > 0 && totalBytes > maxBytes)
		if !expired && !overLimit {
			continue
		}
		if os.Remove(file.path) == nil {
			remaining--
			totalBytes -= file.size
		}
	}
}
