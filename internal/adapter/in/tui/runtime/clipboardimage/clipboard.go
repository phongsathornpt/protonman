//go:build darwin || linux

package clipboardimage

import (
	"fmt"

	"github.com/phongsathornpt/protonman/internal/feature/imageprep"
	"golang.design/x/clipboard"
)

type Result struct {
	Path   string
	Width  int
	Height int
	Err    error
}

func Load() Result {
	var result Result
	if err := clipboard.Init(); err != nil {
		result.Err = fmt.Errorf("clipboard unavailable: %w", err)
		return result
	}
	raw := clipboard.Read(clipboard.FmtImage)
	if len(raw) == 0 {
		result.Err = fmt.Errorf("clipboard does not contain an image")
		return result
	}
	path, w, h, err := imageprep.ValidateAndWriteTempPNG(raw)
	if err != nil {
		result.Err = err
		return result
	}
	result.Path = path
	result.Width = w
	result.Height = h
	return result
}

func WriteTempPNG(raw []byte) (string, error) {
	path, _, _, err := imageprep.ValidateAndWriteTempPNG(raw)
	return path, err
}
