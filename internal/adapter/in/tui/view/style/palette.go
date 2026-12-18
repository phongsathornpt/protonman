package style

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Palette contains raw visual colors only. Presentation code should consume
// semantic tokens from semantic.go instead of reaching into this palette.
// That keeps component intent stable when the visual palette changes.
type Palette struct {
	Canvas        color.Color
	TextPrimary   color.Color
	TextSecondary color.Color
	TextMuted     color.Color
	Brand         color.Color
	BrandAccent   color.Color
	BrandHover    color.Color
	BrandStrong   color.Color
	Success       color.Color
	Warning       color.Color
	Danger        color.Color
	Info          color.Color
	Border        color.Color
	BorderSubtle  color.Color
}

// DefaultDarkPalette is the canonical Protonman terminal palette, aligned with
// the desktop app's Catppuccin Mocha theme (mauve primary accent, blue info,
// green/yellow/red state colors, and the deeper Antigravity-style surface).
// The canvas is informational: terminals own the actual background, so
// components should avoid painting full-screen backgrounds.
var DefaultDarkPalette = Palette{
	Canvas:        lipgloss.Color("#141420"), // desktop dark Surface
	TextPrimary:   lipgloss.Color("#cdd6f4"), // Catppuccin Mocha text
	TextSecondary: lipgloss.Color("#bac2de"), // Catppuccin Mocha subtext1
	TextMuted:     lipgloss.Color("#a6adc8"), // Catppuccin Mocha subtext0
	Brand:         lipgloss.Color("#cba6f7"), // Catppuccin Mocha mauve (Primary)
	BrandAccent:   lipgloss.Color("#f5c2e7"), // Catppuccin Mocha pink (logo gradient)
	BrandHover:    lipgloss.Color("#d7bbfa"), // lightened mauve hover
	BrandStrong:   lipgloss.Color("#b48ef0"), // deeper mauve
	Success:       lipgloss.Color("#a6e3a1"), // Catppuccin Mocha green
	Warning:       lipgloss.Color("#f9e2af"), // Catppuccin Mocha yellow
	Danger:        lipgloss.Color("#f38ba8"), // Catppuccin Mocha red
	Info:          lipgloss.Color("#89b4fa"), // Catppuccin Mocha blue
	Border:        lipgloss.Color("#2b2b3c"), // desktop OutlineVariant
	BorderSubtle:  lipgloss.Color("#1a1a27"), // desktop SurfaceContainerLow
}
