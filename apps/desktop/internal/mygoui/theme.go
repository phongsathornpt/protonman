//go:build desktop_mygo

package mygoui

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	fontSans = `-apple-system, "SF Pro Text", "IBM Plex Sans", "Sukhumvit Set", "Noto Sans Thai", "Helvetica Neue", Arial, sans-serif`
	fontMono = `"JetBrains Mono", "SF Mono", Menlo, Monaco, Consolas, monospace`

	radiusXS = float32(4)
	radiusSM = float32(6)
	radiusMD = float32(8)
	radiusLG = float32(12)
	radiusXL = float32(16)

	spinnerSM = float32(10)
	spinnerMD = float32(12)
	spinnerLG = float32(16)
)

// CatppuccinTokens holds semantic color tokens for the four Catppuccin palettes.
type CatppuccinTokens struct {
	Name               string
	Dark               bool
	PageBG             s.Color
	SurfaceLowest      s.Color
	Surface            s.Color
	SurfaceLow         s.Color
	SurfaceContainer   s.Color
	SurfaceHigh        s.Color
	SurfaceHighest     s.Color
	Outline            s.Color
	OutlineControl     s.Color
	OutlineVar         s.Color
	BorderSubtle       s.Color
	ZebraRow           s.Color
	FG                 s.Color
	Muted              s.Color
	Faint              s.Color
	Primary            s.Color
	PrimaryContainer   s.Color
	OnPrimary          s.Color
	OnPrimaryContainer s.Color
	Success            s.Color
	SuccessContainer   s.Color
	Warn               s.Color
	WarnContainer      s.Color
	Danger             s.Color
	DangerContainer    s.Color
	Info               s.Color
	InfoContainer      s.Color
	SynKW              s.Color
	SynStr             s.Color
	SynCmt             s.Color
	SynNum             s.Color
	SynType            s.Color
	SynFn              s.Color
	DiffGutterBG       s.Color
	Scrim              s.Color
	TermBG             s.Color
	TermFG             s.Color
	TermCursor         s.Color
	TermSelection      s.Color
	TermANSI           [16]s.Color
}

var mochaTokens = CatppuccinTokens{
	Name:               "mocha",
	Dark:               true,
	PageBG:             s.Hex("#0b0c13"),
	SurfaceLowest:      s.Hex("#10111a"),
	Surface:            s.Hex("#141520"),
	SurfaceLow:         s.Hex("#181926"),
	SurfaceContainer:   s.Hex("#1b1d2b"),
	SurfaceHigh:        s.Hex("#232537"),
	SurfaceHighest:     s.Hex("#2c2f44"),
	Outline:            s.Hex("#646880"),
	OutlineControl:     s.Hex("#747892"),
	OutlineVar:         s.Hex("#2b2d3e"),
	BorderSubtle:       s.RGBA(205, 214, 244, 0.06),
	ZebraRow:           s.RGBA(205, 214, 244, 0.028),
	FG:                 s.Hex("#cdd6f4"),
	Muted:              s.Hex("#adb4cf"),
	Faint:              s.Hex("#9ea5bf"),
	Primary:            s.Hex("#cba6f7"),
	PrimaryContainer:   s.RGBA(203, 166, 247, 0.16),
	OnPrimary:          s.Hex("#11111b"),
	OnPrimaryContainer: s.Hex("#e3ccff"),
	Success:            s.Hex("#a6e3a1"),
	SuccessContainer:   s.RGBA(166, 227, 161, 0.12),
	Warn:               s.Hex("#f9e2af"),
	WarnContainer:      s.RGBA(249, 226, 175, 0.12),
	Danger:             s.Hex("#f38ba8"),
	DangerContainer:    s.RGBA(243, 139, 168, 0.13),
	Info:               s.Hex("#89b4fa"),
	InfoContainer:      s.RGBA(137, 180, 250, 0.13),
	SynKW:              s.Hex("#cba6f7"),
	SynStr:             s.Hex("#a6e3a1"),
	SynCmt:             s.Hex("#9ea5bf"),
	SynNum:             s.Hex("#fab387"),
	SynType:            s.Hex("#f9e2af"),
	SynFn:              s.Hex("#89b4fa"),
	DiffGutterBG:       s.RGBA(205, 214, 244, 0.03),
	Scrim:              s.RGBA(8, 8, 16, 0.72),
	TermBG:             s.Hex("#11111b"),
	TermFG:             s.Hex("#cdd6f4"),
	TermCursor:         s.Hex("#f5e0dc"),
	TermSelection:      s.Hex("#45475a"),
	TermANSI: [16]s.Color{
		s.Hex("#45475a"), s.Hex("#f38ba8"), s.Hex("#a6e3a1"), s.Hex("#f9e2af"),
		s.Hex("#89b4fa"), s.Hex("#cba6f7"), s.Hex("#94e2d5"), s.Hex("#bac2de"),
		s.Hex("#7f849c"), s.Hex("#f38ba8"), s.Hex("#a6e3a1"), s.Hex("#f9e2af"),
		s.Hex("#89b4fa"), s.Hex("#cba6f7"), s.Hex("#94e2d5"), s.Hex("#a6adc8"),
	},
}

var latteTokens = CatppuccinTokens{
	Name:               "latte",
	Dark:               false,
	PageBG:             s.Hex("#dce0e8"),
	SurfaceLowest:      s.Hex("#ffffff"),
	Surface:            s.Hex("#eff1f5"),
	SurfaceLow:         s.Hex("#f6f7fa"),
	SurfaceContainer:   s.Hex("#ffffff"),
	SurfaceHigh:        s.Hex("#e6e9ef"),
	SurfaceHighest:     s.Hex("#dce0e8"),
	Outline:            s.Hex("#7c8094"),
	OutlineControl:     s.Hex("#6b6f84"),
	OutlineVar:         s.Hex("#d4d7e0"),
	BorderSubtle:       s.RGBA(44, 47, 69, 0.07),
	ZebraRow:           s.RGBA(44, 47, 69, 0.03),
	FG:                 s.Hex("#2c2f45"),
	Muted:              s.Hex("#454860"),
	Faint:              s.Hex("#52576d"),
	Primary:            s.Hex("#6d28d9"),
	PrimaryContainer:   s.RGBA(109, 40, 217, 0.12),
	OnPrimary:          s.Hex("#ffffff"),
	OnPrimaryContainer: s.Hex("#5b21b6"),
	Success:            s.Hex("#176627"),
	SuccessContainer:   s.RGBA(23, 102, 39, 0.11),
	Warn:               s.Hex("#8a4f00"),
	WarnContainer:      s.RGBA(138, 79, 0, 0.11),
	Danger:             s.Hex("#b4233c"),
	DangerContainer:    s.RGBA(180, 35, 60, 0.10),
	Info:               s.Hex("#1d4ed8"),
	InfoContainer:      s.RGBA(29, 78, 216, 0.09),
	SynKW:              s.Hex("#6d28d9"),
	SynStr:             s.Hex("#176627"),
	SynCmt:             s.Hex("#52576d"),
	SynNum:             s.Hex("#b44300"),
	SynType:            s.Hex("#945200"),
	SynFn:              s.Hex("#1d4ed8"),
	DiffGutterBG:       s.RGBA(44, 47, 69, 0.035),
	Scrim:              s.RGBA(18, 20, 34, 0.40),
	TermBG:             s.Hex("#eff1f5"),
	TermFG:             s.Hex("#4c4f69"),
	TermCursor:         s.Hex("#9c4a3c"),
	TermSelection:      s.Hex("#ccd0da"),
	TermANSI: [16]s.Color{
		s.Hex("#4c4f69"), s.Hex("#b4233c"), s.Hex("#1e6b27"), s.Hex("#8a5200"),
		s.Hex("#184fd1"), s.Hex("#6d28d9"), s.Hex("#0e6670"), s.Hex("#595e75"),
		s.Hex("#595e75"), s.Hex("#b4233c"), s.Hex("#1e6b27"), s.Hex("#8a5200"),
		s.Hex("#184fd1"), s.Hex("#6d28d9"), s.Hex("#0e6670"), s.Hex("#454860"),
	},
}

var frappeTokens = CatppuccinTokens{
	Name:               "frappe",
	Dark:               true,
	PageBG:             s.Hex("#1e202c"),
	SurfaceLowest:      s.Hex("#232634"),
	Surface:            s.Hex("#292c3c"),
	SurfaceLow:         s.Hex("#2d3142"),
	SurfaceContainer:   s.Hex("#303446"),
	SurfaceHigh:        s.Hex("#3b3f54"),
	SurfaceHighest:     s.Hex("#454a63"),
	Outline:            s.Hex("#7a819c"),
	OutlineControl:     s.Hex("#8d94b0"),
	OutlineVar:         s.Hex("#414559"),
	BorderSubtle:       s.RGBA(198, 208, 245, 0.07),
	ZebraRow:           s.RGBA(198, 208, 245, 0.03),
	FG:                 s.Hex("#c6d0f5"),
	Muted:              s.Hex("#bfc8eb"),
	Faint:              s.Hex("#b4bce0"),
	Primary:            s.Hex("#e0c0f5"),
	PrimaryContainer:   s.RGBA(224, 192, 245, 0.16),
	OnPrimary:          s.Hex("#232634"),
	OnPrimaryContainer: s.Hex("#eddbf9"),
	Success:            s.Hex("#a6d189"),
	SuccessContainer:   s.RGBA(166, 209, 137, 0.14),
	Warn:               s.Hex("#e5c890"),
	WarnContainer:      s.RGBA(229, 200, 144, 0.14),
	Danger:             s.Hex("#f7babd"),
	DangerContainer:    s.RGBA(247, 186, 189, 0.14),
	Info:               s.Hex("#b2caf7"),
	InfoContainer:      s.RGBA(178, 202, 247, 0.14),
	SynKW:              s.Hex("#e0c0f5"),
	SynStr:             s.Hex("#a6d189"),
	SynCmt:             s.Hex("#b4bce0"),
	SynNum:             s.Hex("#ef9f76"),
	SynType:            s.Hex("#e5c890"),
	SynFn:              s.Hex("#8caaee"),
	DiffGutterBG:       s.RGBA(198, 208, 245, 0.035),
	Scrim:              s.RGBA(18, 20, 30, 0.68),
	TermBG:             s.Hex("#232634"),
	TermFG:             s.Hex("#c6d0f5"),
	TermCursor:         s.Hex("#f2d5cf"),
	TermSelection:      s.Hex("#51576d"),
	TermANSI: [16]s.Color{
		s.Hex("#51576d"), s.Hex("#e78284"), s.Hex("#a6d189"), s.Hex("#e5c890"),
		s.Hex("#8caaee"), s.Hex("#ca9ee6"), s.Hex("#81c8be"), s.Hex("#b5bfe2"),
		s.Hex("#949cbb"), s.Hex("#e78284"), s.Hex("#a6d189"), s.Hex("#e5c890"),
		s.Hex("#8caaee"), s.Hex("#ca9ee6"), s.Hex("#81c8be"), s.Hex("#a5adce"),
	},
}

var macchiatoTokens = CatppuccinTokens{
	Name:               "macchiato",
	Dark:               true,
	PageBG:             s.Hex("#141621"),
	SurfaceLowest:      s.Hex("#181926"),
	Surface:            s.Hex("#1e2030"),
	SurfaceLow:         s.Hex("#212436"),
	SurfaceContainer:   s.Hex("#24273a"),
	SurfaceHigh:        s.Hex("#30344a"),
	SurfaceHighest:     s.Hex("#3b405a"),
	Outline:            s.Hex("#6c728d"),
	OutlineControl:     s.Hex("#7e84a0"),
	OutlineVar:         s.Hex("#363a4f"),
	BorderSubtle:       s.RGBA(202, 211, 245, 0.07),
	ZebraRow:           s.RGBA(202, 211, 245, 0.03),
	FG:                 s.Hex("#cad3f5"),
	Muted:              s.Hex("#b8c1dc"),
	Faint:              s.Hex("#a6aec9"),
	Primary:            s.Hex("#d1b2f7"),
	PrimaryContainer:   s.RGBA(209, 178, 247, 0.16),
	OnPrimary:          s.Hex("#181926"),
	OnPrimaryContainer: s.Hex("#e4cffc"),
	Success:            s.Hex("#a6da95"),
	SuccessContainer:   s.RGBA(166, 218, 149, 0.14),
	Warn:               s.Hex("#eed49f"),
	WarnContainer:      s.RGBA(238, 212, 159, 0.14),
	Danger:             s.Hex("#f5a6b3"),
	DangerContainer:    s.RGBA(245, 166, 179, 0.14),
	Info:               s.Hex("#98b7f7"),
	InfoContainer:      s.RGBA(152, 183, 247, 0.14),
	SynKW:              s.Hex("#d1b2f7"),
	SynStr:             s.Hex("#a6da95"),
	SynCmt:             s.Hex("#a6aec9"),
	SynNum:             s.Hex("#f5a97f"),
	SynType:            s.Hex("#eed49f"),
	SynFn:              s.Hex("#8aadf4"),
	DiffGutterBG:       s.RGBA(202, 211, 245, 0.035),
	Scrim:              s.RGBA(12, 14, 22, 0.70),
	TermBG:             s.Hex("#181926"),
	TermFG:             s.Hex("#cad3f5"),
	TermCursor:         s.Hex("#f4dbd6"),
	TermSelection:      s.Hex("#494d64"),
	TermANSI: [16]s.Color{
		s.Hex("#494d64"), s.Hex("#ed8796"), s.Hex("#a6da95"), s.Hex("#eed49f"),
		s.Hex("#8aadf4"), s.Hex("#c6a0f6"), s.Hex("#8bd5ca"), s.Hex("#b8c0e0"),
		s.Hex("#8a91ab"), s.Hex("#ed8796"), s.Hex("#a6da95"), s.Hex("#eed49f"),
		s.Hex("#8aadf4"), s.Hex("#c6a0f6"), s.Hex("#8bd5ca"), s.Hex("#a5adcb"),
	},
}

func colorMix(a, b s.Color, ratio float64) s.Color {
	if ratio < 0 {
		ratio = 0
	} else if ratio > 1 {
		ratio = 1
	}
	lerp := func(x, y uint8) uint8 {
		return uint8(math.Round(float64(x)*(1-ratio) + float64(y)*ratio))
	}
	return s.RGB(lerp(a.R, b.R), lerp(a.G, b.G), lerp(a.B, b.B))
}

func resolveTokens(name string, osDark bool) CatppuccinTokens {
	switch name {
	case "latte":
		return latteTokens
	case "frappe":
		return frappeTokens
	case "macchiato":
		return macchiatoTokens
	case "system":
		if osDark {
			return mochaTokens
		}
		return latteTokens
	default:
		return mochaTokens
	}
}

func toUITheme(tok CatppuccinTokens) *ui.Theme {
	return &ui.Theme{
		Dark:              tok.Dark,
		Background:        tok.Surface,
		Surface:           tok.SurfaceContainer,
		SurfaceHover:      tok.SurfaceHigh,
		SurfacePressed:    tok.SurfaceHighest,
		Border:            tok.OutlineControl,
		BorderStrong:      tok.Outline,
		Text:              tok.FG,
		TextMuted:         tok.Muted,
		Accent:            tok.Primary,
		AccentHover:       colorMix(tok.Primary, tok.FG, 0.14),
		AccentPressed:     colorMix(tok.Primary, tok.OnPrimary, 0.12),
		AccentText:        tok.OnPrimary,
		Danger:            tok.Danger,
		Warning:           tok.Warn,
		Success:           tok.Success,
		Selection:         tok.PrimaryContainer,
		Focus:             tok.Primary,
		FocusRingWidth:    2,
		FocusRingOffset:   1,
		Scrollbar:         tok.Outline,
		ScrollbarWidth:    6,
		Inverse:           tok.FG,
		InverseText:       tok.SurfaceLowest,
		MenuHighlight:     tok.PrimaryContainer,
		MenuHighlightText: tok.FG,
		Radius:            radiusSM,
		FontSize:          13,
	}
}

func applyWindowTheme(c *ui.Context, name string) {
	if c == nil {
		return
	}
	if name == "system" {
		c.SetThemes(toUITheme(latteTokens), toUITheme(mochaTokens))
		return
	}
	c.SetTheme(toUITheme(resolveTokens(name, true)))
}

func statusDotColor(tok CatppuccinTokens, state string) s.Color {
	switch state {
	case "online", "connected", "ready", "completed":
		return tok.Success
	case "warn", "auth_required", "starting", "running", "working", "waiting_permission", "waiting_user":
		return tok.Warn
	case "error", "failed", "offline":
		return tok.Danger
	default:
		return tok.Faint
	}
}

var (
	styleFull       = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	styleRowBetween = s.Of(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween))
	styleTruncate   = s.Of(s.NoWrap(true), s.Ellipsis("…"))
)
