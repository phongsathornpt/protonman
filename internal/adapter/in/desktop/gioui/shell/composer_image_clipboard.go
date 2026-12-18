//go:build (desktop || desktop_gio) && (darwin || linux || windows)

package shell

import (
	"bytes"
	"fmt"
	"image"
	"os"

	"golang.design/x/clipboard"

	"github.com/phongsathornpt/protonman/internal/feature/imageprep"
)

func defaultReadClipboardImagePath() (string, bool, error) {
	if err := clipboard.Init(); err != nil {
		return "", false, nil
	}
	raw := clipboard.Read(clipboard.FmtImage)
	if len(raw) == 0 {
		return "", false, nil
	}
	if len(raw) > imageprep.MaxSnapshotBytes {
		return "", false, fmt.Errorf("clipboard image exceeds %d byte limit", imageprep.MaxSnapshotBytes)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return "", false, fmt.Errorf("decode clipboard image: %w", err)
	}
	if format != "png" {
		return "", false, fmt.Errorf("clipboard image format %q is not supported", format)
	}
	if err := imageprep.ValidateSourceDimensions(config.Width, config.Height); err != nil {
		return "", false, fmt.Errorf("clipboard image: %w", err)
	}
	file, err := os.CreateTemp("", "protonman-clipboard-*.png")
	if err != nil {
		return "", false, fmt.Errorf("create clipboard image temp file: %w", err)
	}
	path := file.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(path)
		}
	}()
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return "", false, fmt.Errorf("protect clipboard image temp file: %w", err)
	}
	if _, err := file.Write(raw); err != nil {
		_ = file.Close()
		return "", false, fmt.Errorf("write clipboard image temp file: %w", err)
	}
	if err := file.Close(); err != nil {
		return "", false, fmt.Errorf("close clipboard image temp file: %w", err)
	}
	cleanup = false
	return path, true, nil
}
