//go:build desktop || desktop_gio

package uikit

import (
	"embed"
	"io/fs"
	"path/filepath"
	"sort"
	"sync"

	gioopentype "gioui.org/font/opentype"
	"gioui.org/text"
	"gioui.org/widget/material"
)

// Embedded static font faces (IBM Plex Sans, JetBrains Mono; OFL — see
// fonts/LICENSE-*.txt). Registering them with the shaper lets shaping start
// from small static faces instead of discovering and parsing system fonts:
// macOS's SF faces are variable fonts whose glyph-variation tables cost
// tens of MB of parsed heap at first shape. System fonts remain enabled in
// the shaper as fallback for glyphs these faces lack (CJK, emoji).
//
//go:embed fonts/*.ttf
var embeddedFontFiles embed.FS

var embeddedCollection = loadEmbeddedCollection()

// NewShaper builds a fresh text shaper over the embedded collection (with
// system fonts retained as fallback). Shapers accumulate shaping/glyph
// caches as text is laid out; callers swap in a fresh shaper to drop them,
// e.g. on session switch, instead of letting caches grow across sessions.
func NewShaper() *text.Shaper {
	return text.NewShaper(text.WithCollection(embeddedCollection))
}

// FallbackTheme returns a lazily initialized process-wide Material theme for
// callers that receive a Chrome without Material populated (typically tests).
// Calling material.NewTheme() per label per frame wastes heap and GC cycles.
var FallbackTheme = sync.OnceValue(material.NewTheme)

// FallbackShaper returns the shared fallback shaper without per-call allocation.
func FallbackShaper() *text.Shaper {
	return FallbackTheme().Shaper
}

func loadEmbeddedCollection() []text.FontFace {
	entries, err := fs.ReadDir(embeddedFontFiles, "fonts")
	if err != nil {
		return nil
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	faces := make([]text.FontFace, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".ttf" {
			continue
		}
		data, err := embeddedFontFiles.ReadFile("fonts/" + entry.Name())
		if err != nil {
			continue
		}
		face, err := gioopentype.Parse(data)
		if err != nil {
			continue
		}
		// Preserve the parsed family, weight, and style metadata so the
		// font map selects the right static face per weight before falling
		// back for scripts IBM Plex Sans does not cover (such as Thai).
		faces = append(faces, text.FontFace{Face: face, Font: face.Font()})
	}
	return faces
}
