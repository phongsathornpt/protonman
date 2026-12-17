//go:build desktop || desktop_gio

package uikit

import (
	"runtime"
	"strings"
	"testing"

	"gioui.org/font"
	"gioui.org/text"
)

func TestEmbeddedFontFacesKeepMetadata(t *testing.T) {
	if len(embeddedCollection) == 0 {
		t.Fatal("embedded font collection is empty")
	}
	families := make(map[string]map[font.Weight]bool)
	for _, face := range embeddedCollection {
		family := strings.TrimSpace(string(face.Font.Typeface))
		if family == "" {
			t.Fatal("embedded font face has empty family metadata")
		}
		if families[family] == nil {
			families[family] = make(map[font.Weight]bool)
		}
		families[family][face.Font.Weight] = true
	}
	for _, family := range []string{"IBM Plex Sans", "JetBrains Mono"} {
		if families[family] == nil {
			t.Fatalf("embedded collection missing %q", family)
		}
	}
	for _, weight := range []font.Weight{font.Normal, font.Medium, font.SemiBold, font.Bold} {
		if !families["IBM Plex Sans"][weight] {
			t.Fatalf("embedded collection missing IBM Plex Sans weight %v", weight)
		}
	}
	for _, weight := range []font.Weight{font.Normal, font.Bold} {
		if !families["JetBrains Mono"][weight] {
			t.Fatalf("embedded collection missing JetBrains Mono weight %v", weight)
		}
	}
}

func TestThemeFaceIncludesThaiFallback(t *testing.T) {
	face := string(NewTheme("mocha").Material.Face)
	for _, family := range []string{"IBM Plex Sans", "Sukhumvit Set", "Thonburi", "Noto Sans Thai"} {
		if !strings.Contains(face, family) {
			t.Fatalf("theme face %q missing Thai-capable fallback %q", face, family)
		}
	}
}

func TestThaiFallbackShapesAtSupportedWeights(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS Thai fallback fonts are only guaranteed on darwin")
	}
	theme := NewTheme("mocha")
	for _, weight := range []font.Weight{font.Normal, font.Medium, font.SemiBold, font.Bold} {
		shaper := NewShaper()
		shaper.LayoutString(text.Parameters{
			Font:     theme.TextFont(weight),
			PxPerEm:  1400,
			MaxLines: 1,
			MaxWidth: 2000,
		}, "ตรวจสอบ topbar")
		checked := 0
		for g, ok := shaper.NextGlyph(); ok; g, ok = shaper.NextGlyph() {
			if g.Runes == 0 {
				continue
			}
			checked++
			if uint32(g.ID) == 0 {
				t.Fatalf("weight %v rendered a missing glyph for Thai text", weight)
			}
		}
		if checked == 0 {
			t.Fatalf("weight %v produced no glyphs for Thai text", weight)
		}
	}
}
