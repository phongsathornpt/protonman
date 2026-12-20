//go:build desktop || desktop_gio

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
	"os"
	"path/filepath"
	"strings"

	_ "golang.org/x/image/webp"

	"github.com/phongsathornpt/protonman/internal/base/pathutil"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
	"github.com/phongsathornpt/protonman/internal/feature/imageprep"
)

const maxReplayAttachmentBytes = imageprep.MaxSnapshotBytes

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

func attachmentFromPath(path string, source string) desktopstate.AttachmentState {
	name := filepath.Base(path)
	mime := pathutil.ImageMIMEForPath(path)
	format := formatForMIME(mime, filepath.Ext(path))
	attachment := desktopstate.AttachmentState{
		ID:     path,
		Name:   name,
		Path:   path,
		MIME:   mime,
		Format: format,
		Source: source,
	}
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		attachment.SizeBytes = info.Size()
	}
	if snapshot, err := imageprep.SnapshotLocal(path); err == nil {
		attachment.Width = snapshot.Width
		attachment.Height = snapshot.Height
		attachment.MIME = snapshot.MIMEType
		attachment.SizeBytes = int64(len(snapshot.Bytes))
		attachment.Format = formatForMIME(snapshot.MIMEType, filepath.Ext(path))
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

// attachmentFromImageContent extracts an image block from ACP content JSON and
// materializes it into the bounded desktop attachment cache so the viewer can
// reopen replayed history images without retaining base64 in controller state.
func attachmentFromImageContent(raw json.RawMessage) (desktopstate.AttachmentState, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return desktopstate.AttachmentState{}, false
	}
	var blocks []imageContentBlock
	switch raw[0] {
	case '{':
		var block imageContentBlock
		if json.Unmarshal(raw, &block) != nil || block.Type != "image" {
			return desktopstate.AttachmentState{}, false
		}
		blocks = []imageContentBlock{block}
	case '[':
		if json.Unmarshal(raw, &blocks) != nil {
			return desktopstate.AttachmentState{}, false
		}
	default:
		return desktopstate.AttachmentState{}, false
	}
	for _, block := range blocks {
		if block.Type != "image" || strings.TrimSpace(block.Data) == "" {
			continue
		}
		attachment, ok := materializeImageContent(block)
		if ok {
			return attachment, true
		}
	}
	return desktopstate.AttachmentState{}, false
}

func materializeImageContent(block imageContentBlock) (desktopstate.AttachmentState, bool) {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(block.Data))
	if err != nil || len(decoded) == 0 || len(decoded) > maxReplayAttachmentBytes {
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
		return fmt.Errorf("install attachment cache: %w", err)
	}
	return nil
}
