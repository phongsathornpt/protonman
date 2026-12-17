//go:build desktop || desktop_gio

package uikit

import (
	"image/color"
	"math"

	"gioui.org/font"
	"gioui.org/widget/material"
)

// Theme is the resolved desktop palette plus the Gio material theme the widgets
// need. Colors is the one colour vocabulary: components and the shell both read
// these fields directly, so a token can never drift between a palette and the
// struct handed to a component.
type Theme struct {
	Material *material.Theme
	Colors   Colors
}

type catppuccinFlavor struct {
	dark                                                         bool
	base, mantle, crust                                          uint32
	surface0, surface1, surface2                                 uint32
	overlay0, subtext0, subtext1, text                           uint32
	mauve, blue, green, yellow, red, peach, teal, lavender, pink uint32
}

var catppuccinPalettes = map[string]catppuccinFlavor{
	"latte": {
		dark: false, base: 0xeff1f5, mantle: 0xe6e9ef, crust: 0xdce0e8,
		surface0: 0xccd0da, surface1: 0xbcc0cc, surface2: 0xacb0be,
		overlay0: 0x9ca0b0, subtext0: 0x6c6f85, subtext1: 0x5c5f77, text: 0x4c4f69,
		mauve: 0x8839ef, blue: 0x1e66f5, green: 0x40a02b, yellow: 0xdf8e1d,
		red: 0xd20f39, peach: 0xfe640b, teal: 0x179299, lavender: 0x7287fd, pink: 0xea76cb,
	},
	"frappe": {
		dark: true, base: 0x303446, mantle: 0x292c3c, crust: 0x232634,
		surface0: 0x414559, surface1: 0x51576d, surface2: 0x626880,
		overlay0: 0x737994, subtext0: 0xa5adce, subtext1: 0xb5bfe2, text: 0xc6d0f5,
		mauve: 0xca9ee6, blue: 0x8caaee, green: 0xa6d189, yellow: 0xe5c890,
		red: 0xe78284, peach: 0xef9f76, teal: 0x81c8be, lavender: 0xbabbf1, pink: 0xf4b8e4,
	},
	"macchiato": {
		dark: true, base: 0x24273a, mantle: 0x1e2030, crust: 0x181926,
		surface0: 0x363a4f, surface1: 0x494d64, surface2: 0x5b6078,
		overlay0: 0x6e738d, subtext0: 0xa5adcb, subtext1: 0xb8c0e0, text: 0xcad3f5,
		mauve: 0xc6a0f6, blue: 0x8aadf4, green: 0xa6da95, yellow: 0xeed49f,
		red: 0xed8796, peach: 0xf5a97f, teal: 0x8bd5ca, lavender: 0xb7bdf8, pink: 0xf5bde6,
	},
	"mocha": {
		dark: true, base: 0x1e1e2e, mantle: 0x181825, crust: 0x11111b,
		surface0: 0x313244, surface1: 0x45475a, surface2: 0x585b70,
		overlay0: 0x6c7086, subtext0: 0xa6adc8, subtext1: 0xbac2de, text: 0xcdd6f4,
		mauve: 0xcba6f7, blue: 0x89b4fa, green: 0xa6e3a1, yellow: 0xf9e2af,
		red: 0xf38ba8, peach: 0xfab387, teal: 0x94e2d5, lavender: 0xb4befe, pink: 0xf5c2e7,
	},
}

// NewTheme resolves the requested mode into a Theme. An unrecognised mode falls
// back to Catppuccin Latte so a bad preference can never produce an unstyled frame.
func NewTheme(mode string) *Theme {
	flavorName := NormalizeThemeMode(mode)
	if flavorName == "system" {
		flavorName = "latte"
	}
	flavor, ok := catppuccinPalettes[flavorName]
	if !ok {
		flavor = catppuccinPalettes["latte"]
	}

	baseline := material.NewTheme()
	baseline.Shaper = NewShaper()
	// Gio normalizes family names (lowercase, spaces stripped) before matching
	// loaded system faces, so "SF Pro" never resolves: macOS registers the SF
	// UI family as "System Font" (normalized "systemfont"). Keep the stack to
	// names fontconfig/fontscan actually expose, with "sans-serif" as the
	// cross-platform generic fallback.
	//
	// Embedded static faces (IBM Plex Sans, see fonts.go) lead deliberately:
	// macOS's "System Font" is a variable font, and go-text eagerly parses
	// its glyph-variation deltas (gvar) at first shape — ~35MB of live heap
	// plus a startup allocation peak that inflated the reserved arena
	// high-water mark. System fonts stay enabled in the shaper purely as
	// fallback for glyphs the embedded faces lack (CJK, emoji, Thai); the
	// explicit Thai families keep medium/semibold headings from selecting a
	// Latin-only fallback face on macOS.
	baseline.Face = font.Typeface("IBM Plex Sans, Sukhumvit Set, Thonburi, Noto Sans Thai, Helvetica Neue, sans-serif")
	baseline.TextSize = 16
	baseline.FingerSize = 44

	instance := &Theme{Material: baseline}
	applyCatppuccinTheme(instance, flavor)
	baseline.Palette = material.Palette{
		Bg:         instance.Colors.Surface,
		Fg:         instance.Colors.OnSurface,
		ContrastBg: instance.Colors.Primary,
		ContrastFg: instance.Colors.OnPrimary,
	}
	return instance
}

// colorsByMode caches the contrast-adjusted palette per flavor. Building one
// runs ~14 ensureContrast searches with math.Pow luminance; the flavors are
// compile-time constants, so ColorsForMode must never rebuild them per call
// (settings previews call it per tile per frame).
var colorsByMode = func() map[string]Colors {
	byFlavor := make(map[string]Colors, len(catppuccinPalettes)+1)
	for name, flavor := range catppuccinPalettes {
		instance := &Theme{}
		applyCatppuccinTheme(instance, flavor)
		byFlavor[name] = instance.Colors
	}
	byFlavor["system"] = byFlavor["latte"]
	return byFlavor
}()

// ColorsForMode resolves a theme mode to its color palette without constructing
// a material theme. Settings previews use it to render accurate theme swatches.
func ColorsForMode(mode string) Colors {
	if colors, ok := colorsByMode[NormalizeThemeMode(mode)]; ok {
		return colors
	}
	return colorsByMode["latte"]
}

func applyCatppuccinTheme(instance *Theme, p catppuccinFlavor) {
	c := &instance.Colors
	base := rgba(p.base)
	surface0 := rgba(p.surface0)
	surface1 := rgba(p.surface1)
	if p.dark {
		// Antigravity-inspired chrome: deeper neutral blue-charcoal canvas with
		// quiet, low-contrast borders. Accent hues stay Catppuccin so themes keep
		// their identity while large surfaces recede.
		crust := rgba(p.crust)
		c.Surface = mixColor(crust, base, 0.24)
		c.SurfaceDim = mixColor(crust, base, 0.10)
		c.SurfaceBright = mixColor(base, surface0, 0.22)
		c.SurfaceContainerLowest = mixColor(crust, base, 0.05)
		c.SurfaceContainerLow = mixColor(c.Surface, surface0, 0.20)
		c.SurfaceContainer = mixColor(c.Surface, surface0, 0.32)
		c.SurfaceContainerHigh = mixColor(c.Surface, surface0, 0.50)
		c.SurfaceContainerHighest = mixColor(surface0, surface1, 0.25)
		c.Outline = mixColor(rgba(p.overlay0), c.Surface, 0.25)
		c.OutlineVariant = mixColor(surface0, c.Surface, 0.22)
	} else {
		c.Surface = base
		c.SurfaceDim = rgba(p.mantle)
		c.SurfaceBright = mixColor(base, color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}, 0.6)
		c.SurfaceContainerLowest = mixColor(base, color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}, 0.75)
		c.SurfaceContainerLow = mixColor(base, color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}, 0.35)
		c.SurfaceContainer = base
		c.SurfaceContainerHigh = rgba(p.mantle)
		c.SurfaceContainerHighest = surface0
		c.Outline = rgba(p.overlay0)
		c.OutlineVariant = mixColor(surface0, surface1, 0.45)
	}
	containerBase := base
	if p.dark {
		containerBase = c.Surface
	}
	c.OnSurface = ensureContrast(rgba(p.text), c.Surface, 4.8, p.dark)
	c.OnSurfaceVariant = ensureContrast(rgba(p.subtext0), c.SurfaceContainerHigh, 4.6, p.dark)

	c.Primary = rgba(p.mauve)
	if p.dark {
		c.OnPrimary = rgba(p.base)
	} else {
		c.OnPrimary = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	}
	c.OnPrimary = ensureContrast(c.OnPrimary, c.Primary, 4.6, p.dark)
	c.PrimaryContainer = mixColor(containerBase, rgba(p.mauve), ternaryFloat(p.dark, 0.28, 0.20))
	c.OnPrimaryContainer = ensureContrast(mixColor(rgba(p.mauve), rgba(p.text), 0.58), c.PrimaryContainer, 4.6, p.dark)
	c.InversePrimary = rgba(p.lavender)

	c.Secondary = rgba(p.blue)
	c.OnSecondary = ensureContrast(ternaryColor(p.dark, rgba(p.base), color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}), c.Secondary, 4.6, p.dark)
	c.SecondaryContainer = mixColor(containerBase, rgba(p.blue), ternaryFloat(p.dark, 0.24, 0.16))
	c.OnSecondaryContainer = ensureContrast(mixColor(rgba(p.blue), rgba(p.text), 0.55), c.SecondaryContainer, 4.6, p.dark)

	c.Tertiary = rgba(p.pink)
	c.OnTertiary = ensureContrast(ternaryColor(p.dark, rgba(p.base), color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}), c.Tertiary, 4.6, p.dark)
	c.TertiaryContainer = mixColor(containerBase, rgba(p.pink), ternaryFloat(p.dark, 0.22, 0.16))
	c.OnTertiaryContainer = ensureContrast(mixColor(rgba(p.pink), rgba(p.text), 0.55), c.TertiaryContainer, 4.6, p.dark)

	c.ErrorContainer = mixColor(containerBase, rgba(p.red), ternaryFloat(p.dark, 0.24, 0.15))
	c.OnErrorContainer = ensureContrast(mixColor(rgba(p.red), rgba(p.text), 0.52), c.ErrorContainer, 4.6, p.dark)
	c.SuccessContainer = mixColor(containerBase, rgba(p.green), ternaryFloat(p.dark, 0.22, 0.15))
	c.OnSuccessContainer = ensureContrast(mixColor(rgba(p.green), rgba(p.text), 0.52), c.SuccessContainer, 4.6, p.dark)
	c.WarningContainer = mixColor(containerBase, rgba(p.yellow), ternaryFloat(p.dark, 0.22, 0.17))
	c.OnWarningContainer = ensureContrast(mixColor(rgba(p.yellow), rgba(p.text), 0.58), c.WarningContainer, 4.6, p.dark)

	c.Strength = rgba(p.peach)
	c.StrengthContainer = mixColor(containerBase, rgba(p.peach), ternaryFloat(p.dark, 0.24, 0.16))
	c.OnStrengthContainer = ensureContrast(mixColor(rgba(p.peach), rgba(p.text), 0.55), c.StrengthContainer, 4.6, p.dark)
	c.Agility = rgba(p.teal)
	c.AgilityContainer = mixColor(containerBase, rgba(p.teal), ternaryFloat(p.dark, 0.22, 0.16))
	c.OnAgilityContainer = ensureContrast(mixColor(rgba(p.teal), rgba(p.text), 0.55), c.AgilityContainer, 4.6, p.dark)
	c.Intelligence = rgba(p.lavender)
	c.IntelligenceContainer = mixColor(containerBase, rgba(p.lavender), ternaryFloat(p.dark, 0.24, 0.16))
	c.OnIntelligenceContainer = ensureContrast(mixColor(rgba(p.lavender), rgba(p.text), 0.55), c.IntelligenceContainer, 4.6, p.dark)

	c.DiffAdded = rgba(p.green)
	c.DiffAddedContainer = c.SuccessContainer
	c.OnDiffAddedContainer = c.OnSuccessContainer
	c.DiffDeleted = rgba(p.red)
	c.DiffDeletedContainer = c.ErrorContainer
	c.OnDiffDeletedContainer = c.OnErrorContainer
}

func ternaryFloat(dark bool, darkValue, lightValue float32) float32 {
	if dark {
		return darkValue
	}
	return lightValue
}

func ternaryColor(dark bool, darkValue, lightValue color.NRGBA) color.NRGBA {
	if dark {
		return darkValue
	}
	return lightValue
}

func mixColor(a, b color.NRGBA, t float32) color.NRGBA {
	if t <= 0 {
		return a
	}
	if t >= 1 {
		return b
	}
	inv := 1 - t
	return color.NRGBA{
		R: uint8(float32(a.R)*inv + float32(b.R)*t + 0.5),
		G: uint8(float32(a.G)*inv + float32(b.G)*t + 0.5),
		B: uint8(float32(a.B)*inv + float32(b.B)*t + 0.5),
		A: 0xff,
	}
}

func ensureContrast(fg, bg color.NRGBA, target float64, darkBackground bool) color.NRGBA {
	if colorContrastRatio(fg, bg) >= target {
		return fg
	}
	targetColor := color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	if !darkBackground {
		targetColor = color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: 0xff}
	}
	for step := 1; step <= 20; step++ {
		candidate := mixColor(fg, targetColor, float32(step)/20*0.95)
		if colorContrastRatio(candidate, bg) >= target {
			return candidate
		}
	}
	return targetColor
}

func colorContrastRatio(fg, bg color.NRGBA) float64 {
	light := math.Max(colorRelativeLuminance(fg), colorRelativeLuminance(bg))
	dark := math.Min(colorRelativeLuminance(fg), colorRelativeLuminance(bg))
	return (light + 0.05) / (dark + 0.05)
}

func colorRelativeLuminance(value color.NRGBA) float64 {
	channel := func(v uint8) float64 {
		c := float64(v) / 255
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(value.R) + 0.7152*channel(value.G) + 0.0722*channel(value.B)
}

// TextFont returns the UI face at the requested weight.
func (t *Theme) TextFont(weight font.Weight) font.Font {
	return font.Font{Typeface: t.Material.Face, Weight: weight}
}

// MonoFont returns the monospace face at the requested weight. Embedded
// JetBrains Mono leads for the same reason IBM Plex Sans does above: static
// faces avoid the variable-font (gvar) parse cost of system mono fonts.
func (t *Theme) MonoFont(weight font.Weight) font.Font {
	// Thai fallback families mirror the text stack: without them JetBrains
	// Mono's bold/italic system fallback resolves to Latin-only faces and
	// Thai code/diff/terminal text renders as missing-glyph boxes.
	return font.Font{Typeface: font.Typeface("JetBrains Mono, Sukhumvit Set, Thonburi, Noto Sans Thai, Menlo, monospace"), Weight: weight}
}

func rgba(value uint32) color.NRGBA {
	return color.NRGBA{
		A: 0xff,
		R: uint8(value >> 16),
		G: uint8(value >> 8),
		B: uint8(value),
	}
}

// normalizeLegacyTheme maps historical theme identifiers onto Catppuccin.
func normalizeLegacyTheme(value string) string {
	switch value {
	case "light", "macos-light", "slate-light":
		return "latte"
	case "dark", "macos-dark", "slate-dark":
		return "mocha"
	}
	return value
}
