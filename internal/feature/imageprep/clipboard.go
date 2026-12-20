package imageprep

import (
	"bytes"
	"fmt"
	"image"
	_ "image/png"
	"os"
)

// ValidateAndWriteTempPNG checks size, PNG format, and dimensions before
// persisting raw bytes to a private (0o600) temporary PNG file.
func ValidateAndWriteTempPNG(raw []byte) (path string, width int, height int, writeErr error) {
	if len(raw) > MaxSnapshotBytes {
		return "", 0, 0, fmt.Errorf("clipboard image exceeds %d byte limit", MaxSnapshotBytes)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return "", 0, 0, fmt.Errorf("decode clipboard image: %w", err)
	}
	if format != "png" {
		return "", 0, 0, fmt.Errorf("clipboard image format %q is not PNG", format)
	}
	if err := ValidateSourceDimensions(config.Width, config.Height); err != nil {
		return "", 0, 0, fmt.Errorf("clipboard image: %w", err)
	}
	file, err := os.CreateTemp("", "protonman-clipboard-*.png")
	if err != nil {
		return "", 0, 0, fmt.Errorf("create clipboard image temp file: %w", err)
	}
	path = file.Name()
	closed := false
	defer func() {
		if !closed {
			if err := file.Close(); err != nil && writeErr == nil {
				writeErr = fmt.Errorf("close clipboard image temp file: %w", err)
			}
		}
		if writeErr != nil {
			_ = os.Remove(path)
		}
	}()
	if err := file.Chmod(0o600); err != nil {
		return "", 0, 0, fmt.Errorf("protect clipboard image temp file: %w", err)
	}
	if _, err := file.Write(raw); err != nil {
		return "", 0, 0, fmt.Errorf("write clipboard image temp file: %w", err)
	}
	if err := file.Close(); err != nil {
		return "", 0, 0, fmt.Errorf("close clipboard image temp file: %w", err)
	}
	closed = true
	return path, config.Width, config.Height, nil
}
