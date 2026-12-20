//go:build (desktop || desktop_gio) && (darwin || linux || windows)

package shell

import (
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
	path, _, _, err := imageprep.ValidateAndWriteTempPNG(raw)
	if err != nil {
		return "", false, err
	}
	return path, true, nil
}
