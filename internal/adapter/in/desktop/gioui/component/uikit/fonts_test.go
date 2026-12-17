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

func TestThemeFacesIncludeThaiFallback(t *testing.T) {
	theme := NewTheme("mocha")
	for name, face := range map[string]string{
		"text": string(theme.Material.Face),
		"mono": string(theme.MonoFont(font.Normal).Typeface),
	} {
		for _, family := range []string{"Sukhumvit Set", "Thonburi", "Noto Sans Thai"} {
			if !strings.Contains(face, family) {
				t.Fatalf("%s face %q missing Thai-capable fallback %q", name, face, family)
			}
		}
	}
}

func TestThaiFallbackShapesAcrossTextAndMonoVariants(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS Thai fallback fonts are only guaranteed on darwin")
	}
	theme := NewTheme("mocha")
	const sample = "ตรวจสอบภาษาไทย กำลังทำงาน ขึ้น ลง ป่าร้อน กินน้ำ ที่นี่ นั่น ผู้ใหญ่ ฤดู"
	variants := []struct {
		name string
		font font.Font
	}{}
	for _, weight := range []font.Weight{font.Normal, font.Medium, font.SemiBold, font.Bold} {
		variants = append(variants,
			struct {
				name string
				font font.Font
			}{"text", theme.TextFont(weight)},
			struct {
				name string
				font font.Font
			}{"mono", theme.MonoFont(weight)},
		)
	}
	variants = append(variants,
		struct {
			name string
			font font.Font
		}{"text italic", font.Font{Typeface: theme.TextFont(font.Normal).Typeface, Style: font.Italic}},
		struct {
			name string
			font font.Font
		}{"mono italic", font.Font{Typeface: theme.MonoFont(font.Normal).Typeface, Style: font.Italic}},
	)
	for _, variant := range variants {
		shaper := NewShaper()
		shaper.LayoutString(text.Parameters{
			Font:     variant.font,
			PxPerEm:  1500,
			MaxLines: 2,
			MaxWidth: 900,
		}, sample)
		checked := 0
		for g, ok := shaper.NextGlyph(); ok; g, ok = shaper.NextGlyph() {
			if g.Runes == 0 {
				continue
			}
			checked++
			if uint32(g.ID) == 0 {
				t.Fatalf("%s %+v rendered a missing glyph for Thai text", variant.name, variant.font)
			}
		}
		if checked < 40 {
			t.Fatalf("%s produced only %d glyphs for Thai sample; combining marks may have been dropped", variant.name, checked)
		}
	}
}
