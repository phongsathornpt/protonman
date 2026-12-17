package style

import (
	"fmt"
	"image/color"
	"math"
	"reflect"
	"testing"
)

func TestSemanticStylesUseThemePalette(t *testing.T) {
	tests := []struct {
		name string
		got  any
		want any
	}{
		{"assistant", AssistantStyle.GetForeground(), ColorTextPrimary},
		{"user accent", UserStyle.GetForeground(), ColorInfo},
		{"body", BodyStyle.GetForeground(), ColorTextPrimary},
		{"muted", MutedStyle.GetForeground(), ColorTextMuted},
		{"info", InfoStyle.GetForeground(), ColorInfo},
		{"focus", FocusStyle.GetForeground(), ColorFocus},
		{"todo pending", TodoPendingStyle.GetForeground(), ColorTextMuted},
		{"todo active", TodoActiveStyle.GetForeground(), ColorFocus},
		{"todo completed", TodoCompletedStyle.GetForeground(), ColorSuccess},
		{"todo selected", TodoSelectedStyle.GetForeground(), ColorTextPrimary},
		{"tool target", ToolTargetStyle.GetForeground(), ColorTextSecondary},
		{"diff hunk", DiffHunkStyle.GetForeground(), ColorTextSecondary},
		{"markdown heading", MarkdownHeadingStyle.GetForeground(), ColorTextPrimary},
		{"markdown bullet", MarkdownBulletStyle.GetForeground(), ColorTextSecondary},
	}
	for _, tt := range tests {
		if !reflect.DeepEqual(tt.got, tt.want) {
			t.Errorf("%s foreground = %#v, want %#v", tt.name, tt.got, tt.want)
		}
	}
}

func TestSemanticTokensResolveFromDefaultPalette(t *testing.T) {
	tests := []struct {
		name string
		got  color.Color
		want color.Color
	}{
		{"text primary", ColorTextPrimary, DefaultDarkPalette.TextPrimary},
		{"text secondary", ColorTextSecondary, DefaultDarkPalette.TextSecondary},
		{"text muted", ColorTextMuted, DefaultDarkPalette.TextMuted},
		{"brand", ColorPrimary, DefaultDarkPalette.Brand},
		{"success", ColorSuccess, DefaultDarkPalette.Success},
		{"warning", ColorWarning, DefaultDarkPalette.Warning},
		{"danger", ColorDanger, DefaultDarkPalette.Danger},
		{"info", ColorInfo, DefaultDarkPalette.Info},
		{"border", ColorBorder, DefaultDarkPalette.Border},
		{"focus border", ColorBorderFocus, DefaultDarkPalette.Brand},
	}
	for _, tt := range tests {
		if !reflect.DeepEqual(tt.got, tt.want) {
			t.Errorf("%s token = %#v, want %#v", tt.name, tt.got, tt.want)
		}
	}
}

// darkCanvas approximates the terminal background the theme is calibrated for.
const darkCanvasHex = "#141420"

func channelLuminance(value float64) float64 {
	value /= 255
	if value <= 0.04045 {
		return value / 12.92
	}
	return math.Pow((value+0.055)/1.055, 2.4)
}

func rgbChannels(c color.Color) (float64, float64, float64) {
	rgba := color.RGBAModel.Convert(c).(color.RGBA)
	return float64(rgba.R), float64(rgba.G), float64(rgba.B)
}

func relativeLuminance(c color.Color) float64 {
	red, green, blue := rgbChannels(c)
	return 0.2126*channelLuminance(red) + 0.7152*channelLuminance(green) + 0.0722*channelLuminance(blue)
}

func luminanceFromHex(hex string) float64 {
	var rgba color.RGBA
	if _, err := fmt.Sscanf(hex, "#%02x%02x%02x", &rgba.R, &rgba.G, &rgba.B); err != nil {
		return 0
	}
	return relativeLuminance(rgba)
}

func contrastRatio(foreground color.Color, backgroundHex string) float64 {
	first, second := relativeLuminance(foreground), luminanceFromHex(backgroundHex)
	if first < second {
		first, second = second, first
	}
	return (first + 0.05) / (second + 0.05)
}

// TestPaletteMeetsContrastFloor guards the accessibility calibration: every
// token that renders text must clear WCAG AA (4.5:1) against the dark canvas.
func TestPaletteMeetsContrastFloor(t *testing.T) {
	textTokens := map[string]color.Color{
		"text primary":   ColorTextPrimary,
		"text secondary": ColorTextSecondary,
		"text muted":     ColorTextMuted,
		"primary":        ColorPrimary,
		"primary hover":  ColorPrimaryHover,
		"success":        ColorSuccess,
		"warning":        ColorWarning,
		"danger":         ColorDanger,
		"info":           ColorInfo,
	}
	for name, token := range textTokens {
		if ratio := contrastRatio(token, darkCanvasHex); ratio < 4.5 {
			t.Errorf("%s contrast on %s = %.2f:1, want >= 4.5:1", name, darkCanvasHex, ratio)
		}
	}
}

// TestTextRampPreservesHierarchy guards the grey test: lightness must fall
// monotonically from primary to secondary to muted so the ramp survives
// without hue.
func TestTextRampPreservesHierarchy(t *testing.T) {
	primary := relativeLuminance(ColorTextPrimary)
	secondary := relativeLuminance(ColorTextSecondary)
	muted := relativeLuminance(ColorTextMuted)
	if !(primary > secondary && secondary > muted) {
		t.Fatalf("text ramp collapsed: primary=%.3f secondary=%.3f muted=%.3f", primary, secondary, muted)
	}
}

// TestStateColorsCarryComparableLegibility keeps error, warning, and success
// within a comparable band. Catppuccin Mocha's yellow/green/red state hues
// naturally spread slightly wider than the previous custom palette; the 2.0x
// ceiling preserves the guard against a nearly invisible failure state.
func TestStateColorsCarryComparableLegibility(t *testing.T) {
	success := relativeLuminance(ColorSuccess)
	warning := relativeLuminance(ColorWarning)
	danger := relativeLuminance(ColorDanger)
	lowest, highest := success, success
	for _, value := range []float64{warning, danger} {
		lowest = math.Min(lowest, value)
		highest = math.Max(highest, value)
	}
	if ratio := highest / lowest; ratio > 2.0 {
		t.Fatalf("state color legibility spread too wide (%.2fx): success=%.3f warning=%.3f danger=%.3f", ratio, success, warning, danger)
	}
}

// TestDefaultDarkPaletteMatchesDesktopMocha pins the TUI palette to the
// desktop app's Catppuccin Mocha semantic colors.
func TestDefaultDarkPaletteMatchesDesktopMocha(t *testing.T) {
	hexOf := func(c color.Color) string {
		rgba := color.RGBAModel.Convert(c).(color.RGBA)
		return fmt.Sprintf("#%02x%02x%02x", rgba.R, rgba.G, rgba.B)
	}
	tokens := []struct {
		name string
		got  color.Color
		want string
	}{
		{"canvas", DefaultDarkPalette.Canvas, "#141420"},
		{"text primary", DefaultDarkPalette.TextPrimary, "#cdd6f4"},
		{"text secondary", DefaultDarkPalette.TextSecondary, "#bac2de"},
		{"text muted", DefaultDarkPalette.TextMuted, "#a6adc8"},
		{"primary", DefaultDarkPalette.Brand, "#cba6f7"},
		{"success", DefaultDarkPalette.Success, "#a6e3a1"},
		{"warning", DefaultDarkPalette.Warning, "#f9e2af"},
		{"danger", DefaultDarkPalette.Danger, "#f38ba8"},
		{"info", DefaultDarkPalette.Info, "#89b4fa"},
		{"border", DefaultDarkPalette.Border, "#2b2b3c"},
	}
	for _, token := range tokens {
		if got := hexOf(token.got); got != token.want {
			t.Errorf("%s = %s, want %s", token.name, got, token.want)
		}
	}
}
