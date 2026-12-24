package imageprep

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"path/filepath"
	"strings"

	"github.com/phongsathornpt/protonman/packages/shared/safeio"
	_ "golang.org/x/image/webp"
)

const MaxSnapshotBytes = 32 * 1024 * 1024

type Snapshot struct {
	MIMEType string
	Bytes    []byte
	Digest   [32]byte
	Width    int
	Height   int
}

// CloneBytes returns an owned copy of the immutable snapshot payload. Callers
// crossing an API boundary may encode this payload without retaining the
// temporary source file or mutating the canonical snapshot.
func (s Snapshot) CloneBytes() []byte {
	return append([]byte(nil), s.Bytes...)
}

// ValidateSourceDimensions applies the same allocation-safety bound used before
// full image decode. Input adapters can reject unsafe images before enqueueing.
func ValidateSourceDimensions(width, height int) error {
	return validateSourceDimensions(width, height)
}

func SnapshotLocal(path string) (Snapshot, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return Snapshot{}, fmt.Errorf("image path is empty")
	}
	data, err := safeio.ReadFileBounded(path, MaxSnapshotBytes, safeio.ReadOptions{
		RejectSymlink:  true,
		RequireRegular: true,
	})
	if err != nil {
		if errors.Is(err, safeio.ErrTooLarge) {
			return Snapshot{}, fmt.Errorf("image %q exceeds %d byte limit", filepath.Base(path), MaxSnapshotBytes)
		}
		return Snapshot{}, fmt.Errorf("read image %q: %w", filepath.Base(path), err)
	}

	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Snapshot{}, fmt.Errorf("decode image %q: %w", filepath.Base(path), err)
	}
	mime, ok := mimeForFormat(format)
	if !ok {
		return Snapshot{}, fmt.Errorf("unsupported image format %q", format)
	}
	if err := ValidateSourceDimensions(config.Width, config.Height); err != nil {
		return Snapshot{}, fmt.Errorf("image %q: %w", filepath.Base(path), err)
	}

	return Snapshot{
		MIMEType: mime,
		Bytes:    data,
		Digest:   sha256.Sum256(data),
		Width:    config.Width,
		Height:   config.Height,
	}, nil
}

func mimeForFormat(format string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "png":
		return "image/png", true
	case "jpeg":
		return "image/jpeg", true
	case "gif":
		return "image/gif", true
	case "webp":
		return "image/webp", true
	default:
		return "", false
	}
}
