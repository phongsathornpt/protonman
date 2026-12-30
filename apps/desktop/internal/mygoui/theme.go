//go:build desktop_mygo

package mygoui

import (
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/theme"
)

const (
	fontSans = `-apple-system, "SF Pro Text", "IBM Plex Sans", "Sukhumvit Set", "Noto Sans Thai", "Helvetica Neue", Arial, sans-serif`
	fontMono = `"JetBrains Mono", "SF Mono", Menlo, Monaco, Consolas, monospace`

	radiusSM = float32(6)
	radiusMD = float32(8)
	radiusLG = float32(12)
	radiusXL = float32(16)
)

// CatppuccinTokens holds semantic color tokens for the four Catppuccin palettes.
type CatppuccinTokens struct {
	Name               string
	Dark               bool
	PageBG             ui.Color
	SurfaceLowest      ui.Color
	Surface            ui.Color
	SurfaceLow         ui.Color
	SurfaceContainer   ui.Color
	SurfaceHigh        ui.Color
	SurfaceHighest     ui.Color
	Outline            ui.Color
	OutlineControl     ui.Color
	OutlineVar         ui.Color
	BorderSubtle       ui.Color
	ZebraRow           ui.Color
	FG                 ui.Color
	Muted              ui.Color
	Faint              ui.Color
	Primary            ui.Color
	PrimaryContainer   ui.Color
	OnPrimary          ui.Color
	OnPrimaryContainer ui.Color
	Success            ui.Color
	SuccessContainer   ui.Color
	Warn               ui.Color
	WarnContainer      ui.Color
	Danger             ui.Color
	DangerContainer    ui.Color
	Info               ui.Color
	InfoContainer      ui.Color
	SynKW              ui.Color
	SynStr             ui.Color
	SynCmt             ui.Color
	SynNum             ui.Color
	SynType            ui.Color
	SynFn              ui.Color
	DiffGutterBG       ui.Color
	Scrim              ui.Color
	TermBG             ui.Color
	TermFG             ui.Color
	TermCursor         ui.Color
	TermSelection      ui.Color
	TermANSI           [16]ui.Color
}

var mochaTokens = CatppuccinTokens{
	Name:               "mocha",
	Dark:               true,
	PageBG:             ui.Hex("#0b0c13"),
	SurfaceLowest:      ui.Hex("#10111a"),
	Surface:            ui.Hex("#141520"),
	SurfaceLow:         ui.Hex("#181926"),
	SurfaceContainer:   ui.Hex("#1b1d2b"),
	SurfaceHigh:        ui.Hex("#232537"),
	SurfaceHighest:     ui.Hex("#2c2f44"),
	Outline:            ui.Hex("#646880"),
	OutlineControl:     ui.Hex("#747892"),
	OutlineVar:         ui.Hex("#2b2d3e"),
	BorderSubtle:       ui.RGBA(205, 214, 244, 0.06),
	ZebraRow:           ui.RGBA(205, 214, 244, 0.028),
	FG:                 ui.Hex("#cdd6f4"),
	Muted:              ui.Hex("#adb4cf"),
	Faint:              ui.Hex("#9ea5bf"),
	Primary:            ui.Hex("#cba6f7"),
	PrimaryContainer:   ui.RGBA(203, 166, 247, 0.16),
	OnPrimary:          ui.Hex("#11111b"),
	OnPrimaryContainer: ui.Hex("#e3ccff"),
	Success:            ui.Hex("#a6e3a1"),
	SuccessContainer:   ui.RGBA(166, 227, 161, 0.12),
	Warn:               ui.Hex("#f9e2af"),
	WarnContainer:      ui.RGBA(249, 226, 175, 0.12),
	Danger:             ui.Hex("#f38ba8"),
	DangerContainer:    ui.RGBA(243, 139, 168, 0.13),
	Info:               ui.Hex("#89b4fa"),
	InfoContainer:      ui.RGBA(137, 180, 250, 0.13),
	SynKW:              ui.Hex("#cba6f7"),
	SynStr:             ui.Hex("#a6e3a1"),
	SynCmt:             ui.Hex("#9ea5bf"),
	SynNum:             ui.Hex("#fab387"),
	SynType:            ui.Hex("#f9e2af"),
	SynFn:              ui.Hex("#89b4fa"),
	DiffGutterBG:       ui.RGBA(205, 214, 244, 0.03),
	Scrim:              ui.RGBA(8, 8, 16, 0.72),
	TermBG:             ui.Hex("#11111b"),
	TermFG:             ui.Hex("#cdd6f4"),
	TermCursor:         ui.Hex("#f5e0dc"),
	TermSelection:      ui.Hex("#45475a"),
	TermANSI: [16]ui.Color{
		ui.Hex("#45475a"), ui.Hex("#f38ba8"), ui.Hex("#a6e3a1"), ui.Hex("#f9e2af"),
		ui.Hex("#89b4fa"), ui.Hex("#cba6f7"), ui.Hex("#94e2d5"), ui.Hex("#bac2de"),
		ui.Hex("#7f849c"), ui.Hex("#f38ba8"), ui.Hex("#a6e3a1"), ui.Hex("#f9e2af"),
		ui.Hex("#89b4fa"), ui.Hex("#cba6f7"), ui.Hex("#94e2d5"), ui.Hex("#a6adc8"),
	},
}

var latteTokens = CatppuccinTokens{
	Name:               "latte",
	Dark:               false,
	PageBG:             ui.Hex("#dce0e8"),
	SurfaceLowest:      ui.Hex("#ffffff"),
	Surface:            ui.Hex("#eff1f5"),
	SurfaceLow:         ui.Hex("#f6f7fa"),
	SurfaceContainer:   ui.Hex("#ffffff"),
	SurfaceHigh:        ui.Hex("#e6e9ef"),
	SurfaceHighest:     ui.Hex("#dce0e8"),
	Outline:            ui.Hex("#7c8094"),
	OutlineControl:     ui.Hex("#6b6f84"),
	OutlineVar:         ui.Hex("#d4d7e0"),
	BorderSubtle:       ui.RGBA(44, 47, 69, 0.07),
	ZebraRow:           ui.RGBA(44, 47, 69, 0.03),
	FG:                 ui.Hex("#2c2f45"),
	Muted:              ui.Hex("#454860"),
	Faint:              ui.Hex("#52576d"),
	Primary:            ui.Hex("#6d28d9"),
	PrimaryContainer:   ui.RGBA(109, 40, 217, 0.12),
	OnPrimary:          ui.Hex("#ffffff"),
	OnPrimaryContainer: ui.Hex("#5b21b6"),
	Success:            ui.Hex("#176627"),
	SuccessContainer:   ui.RGBA(23, 102, 39, 0.11),
	Warn:               ui.Hex("#8a4f00"),
	WarnContainer:      ui.RGBA(138, 79, 0, 0.11),
	Danger:             ui.Hex("#b4233c"),
	DangerContainer:    ui.RGBA(180, 35, 60, 0.10),
	Info:               ui.Hex("#1d4ed8"),
	InfoContainer:      ui.RGBA(29, 78, 216, 0.09),
	SynKW:              ui.Hex("#6d28d9"),
	SynStr:             ui.Hex("#176627"),
	SynCmt:             ui.Hex("#52576d"),
	SynNum:             ui.Hex("#b44300"),
	SynType:            ui.Hex("#945200"),
	SynFn:              ui.Hex("#1d4ed8"),
	DiffGutterBG:       ui.RGBA(44, 47, 69, 0.035),
	Scrim:              ui.RGBA(18, 20, 34, 0.40),
	TermBG:             ui.Hex("#eff1f5"),
	TermFG:             ui.Hex("#4c4f69"),
	TermCursor:         ui.Hex("#9c4a3c"),
	TermSelection:      ui.Hex("#ccd0da"),
	TermANSI: [16]ui.Color{
		ui.Hex("#4c4f69"), ui.Hex("#b4233c"), ui.Hex("#1e6b27"), ui.Hex("#8a5200"),
		ui.Hex("#184fd1"), ui.Hex("#6d28d9"), ui.Hex("#0e6670"), ui.Hex("#595e75"),
		ui.Hex("#595e75"), ui.Hex("#b4233c"), ui.Hex("#1e6b27"), ui.Hex("#8a5200"),
		ui.Hex("#184fd1"), ui.Hex("#6d28d9"), ui.Hex("#0e6670"), ui.Hex("#454860"),
	},
}

var frappeTokens = CatppuccinTokens{
	Name:               "frappe",
	Dark:               true,
	PageBG:             ui.Hex("#1e202c"),
	SurfaceLowest:      ui.Hex("#232634"),
	Surface:            ui.Hex("#292c3c"),
	SurfaceLow:         ui.Hex("#2d3142"),
	SurfaceContainer:   ui.Hex("#303446"),
	SurfaceHigh:        ui.Hex("#3b3f54"),
	SurfaceHighest:     ui.Hex("#454a63"),
	Outline:            ui.Hex("#7a819c"),
	OutlineControl:     ui.Hex("#8d94b0"),
	OutlineVar:         ui.Hex("#414559"),
	BorderSubtle:       ui.RGBA(198, 208, 245, 0.07),
	ZebraRow:           ui.RGBA(198, 208, 245, 0.03),
	FG:                 ui.Hex("#c6d0f5"),
	Muted:              ui.Hex("#bfc8eb"),
	Faint:              ui.Hex("#b4bce0"),
	Primary:            ui.Hex("#e0c0f5"),
	PrimaryContainer:   ui.RGBA(224, 192, 245, 0.16),
	OnPrimary:          ui.Hex("#232634"),
	OnPrimaryContainer: ui.Hex("#eddbf9"),
	Success:            ui.Hex("#a6d189"),
	SuccessContainer:   ui.RGBA(166, 209, 137, 0.14),
	Warn:               ui.Hex("#e5c890"),
	WarnContainer:      ui.RGBA(229, 200, 144, 0.14),
	Danger:             ui.Hex("#f7babd"),
	DangerContainer:    ui.RGBA(247, 186, 189, 0.14),
	Info:               ui.Hex("#b2caf7"),
	InfoContainer:      ui.RGBA(178, 202, 247, 0.14),
	SynKW:              ui.Hex("#e0c0f5"),
	SynStr:             ui.Hex("#a6d189"),
	SynCmt:             ui.Hex("#b4bce0"),
	SynNum:             ui.Hex("#ef9f76"),
	SynType:            ui.Hex("#e5c890"),
	SynFn:              ui.Hex("#8caaee"),
	DiffGutterBG:       ui.RGBA(198, 208, 245, 0.035),
	Scrim:              ui.RGBA(18, 20, 30, 0.68),
	TermBG:             ui.Hex("#232634"),
	TermFG:             ui.Hex("#c6d0f5"),
	TermCursor:         ui.Hex("#f2d5cf"),
	TermSelection:      ui.Hex("#51576d"),
	TermANSI: [16]ui.Color{
		ui.Hex("#51576d"), ui.Hex("#e78284"), ui.Hex("#a6d189"), ui.Hex("#e5c890"),
		ui.Hex("#8caaee"), ui.Hex("#ca9ee6"), ui.Hex("#81c8be"), ui.Hex("#b5bfe2"),
		ui.Hex("#949cbb"), ui.Hex("#e78284"), ui.Hex("#a6d189"), ui.Hex("#e5c890"),
		ui.Hex("#8caaee"), ui.Hex("#ca9ee6"), ui.Hex("#81c8be"), ui.Hex("#a5adce"),
	},
}

var macchiatoTokens = CatppuccinTokens{
	Name:               "macchiato",
	Dark:               true,
	PageBG:             ui.Hex("#141621"),
	SurfaceLowest:      ui.Hex("#181926"),
	Surface:            ui.Hex("#1e2030"),
	SurfaceLow:         ui.Hex("#212436"),
	SurfaceContainer:   ui.Hex("#24273a"),
	SurfaceHigh:        ui.Hex("#30344a"),
	SurfaceHighest:     ui.Hex("#3b405a"),
	Outline:            ui.Hex("#6c728d"),
	OutlineControl:     ui.Hex("#7e84a0"),
	OutlineVar:         ui.Hex("#363a4f"),
	BorderSubtle:       ui.RGBA(202, 211, 245, 0.07),
	ZebraRow:           ui.RGBA(202, 211, 245, 0.03),
	FG:                 ui.Hex("#cad3f5"),
	Muted:              ui.Hex("#b8c1dc"),
	Faint:              ui.Hex("#a6aec9"),
	Primary:            ui.Hex("#d1b2f7"),
	PrimaryContainer:   ui.RGBA(209, 178, 247, 0.16),
	OnPrimary:          ui.Hex("#181926"),
	OnPrimaryContainer: ui.Hex("#e4cffc"),
	Success:            ui.Hex("#a6da95"),
	SuccessContainer:   ui.RGBA(166, 218, 149, 0.14),
	Warn:               ui.Hex("#eed49f"),
	WarnContainer:      ui.RGBA(238, 212, 159, 0.14),
	Danger:             ui.Hex("#f5a6b3"),
	DangerContainer:    ui.RGBA(245, 166, 179, 0.14),
	Info:               ui.Hex("#98b7f7"),
	InfoContainer:      ui.RGBA(152, 183, 247, 0.14),
	SynKW:              ui.Hex("#d1b2f7"),
	SynStr:             ui.Hex("#a6da95"),
	SynCmt:             ui.Hex("#a6aec9"),
	SynNum:             ui.Hex("#f5a97f"),
	SynType:            ui.Hex("#eed49f"),
	SynFn:              ui.Hex("#8aadf4"),
	DiffGutterBG:       ui.RGBA(202, 211, 245, 0.035),
	Scrim:              ui.RGBA(12, 14, 22, 0.70),
	TermBG:             ui.Hex("#181926"),
	TermFG:             ui.Hex("#cad3f5"),
	TermCursor:         ui.Hex("#f4dbd6"),
	TermSelection:      ui.Hex("#494d64"),
	TermANSI: [16]ui.Color{
		ui.Hex("#494d64"), ui.Hex("#ed8796"), ui.Hex("#a6da95"), ui.Hex("#eed49f"),
		ui.Hex("#8aadf4"), ui.Hex("#c6a0f6"), ui.Hex("#8bd5ca"), ui.Hex("#b8c0e0"),
		ui.Hex("#8a91ab"), ui.Hex("#ed8796"), ui.Hex("#a6da95"), ui.Hex("#eed49f"),
		ui.Hex("#8aadf4"), ui.Hex("#c6a0f6"), ui.Hex("#8bd5ca"), ui.Hex("#a5adcb"),
	},
}

func withAlpha(c ui.Color, a float32) ui.Color {
	return ui.RGBA(c.R, c.G, c.B, a)
}

func catppuccinToLobeTokens(tok CatppuccinTokens) theme.Tokens {
	var t theme.Tokens
	if tok.Dark {
		t = *theme.Dark()
	} else {
		t = *theme.Light()
	}
	t.Dark = tok.Dark
	t.BgLayout = tok.PageBG
	t.BgBase = tok.Surface
	t.BgContainer = tok.SurfaceContainer
	t.BgContainerSecondary = tok.SurfaceLow
	t.BgElevated = tok.SurfaceHigh
	t.BgSpotlight = tok.SurfaceHighest
	t.BgMask = tok.Scrim
	t.BgTextHover = tok.SurfaceHigh
	t.BgTextActive = tok.SurfaceHighest
	// Keep interactive control borders legible on both resting and elevated
	// surfaces (WCAG 1.4.11) while keeping structural dividers quiet.
	t.Border = tok.OutlineControl
	t.BorderSecondary = tok.OutlineVar
	t.BorderDisabled = tok.OutlineVar
	t.BorderBg = tok.Surface
	t.Split = tok.BorderSubtle

	// lobe-mygo Fill* tokens are translucent overlays layered onto BgContainer.
	// Using opaque surfaces breaks Button hover, Progress tracks, default Tags,
	// and table header hierarchy.
	if tok.Dark {
		t.Fill = withAlpha(tok.FG, 0.16)
		t.FillSecondary = withAlpha(tok.FG, 0.11)
		t.FillTertiary = withAlpha(tok.FG, 0.08)
		t.FillQuaternary = withAlpha(tok.FG, 0.04)
	} else {
		t.Fill = withAlpha(tok.FG, 0.14)
		t.FillSecondary = withAlpha(tok.FG, 0.09)
		t.FillTertiary = withAlpha(tok.FG, 0.06)
		t.FillQuaternary = withAlpha(tok.FG, 0.03)
	}
	t.FillAlter = t.FillQuaternary
	t.FillContent = t.FillSecondary
	t.FillContentHover = t.Fill

	primaryHoverBg := withAlpha(tok.Primary, 0.18)
	if !tok.Dark {
		primaryHoverBg = withAlpha(tok.Primary, 0.14)
	}
	t.Primary = tok.Primary
	t.PrimaryBg = tok.PrimaryContainer
	t.PrimaryBgHover = primaryHoverBg
	t.PrimaryBorder = tok.Primary
	t.PrimaryBorderHover = theme.Mix(tok.Primary, tok.FG, 0.16)
	t.PrimaryHover = theme.Mix(tok.Primary, tok.FG, 0.14)
	t.PrimaryActive = theme.Mix(tok.Primary, tok.OnPrimary, 0.12)
	t.PrimaryText = tok.OnPrimaryContainer
	t.PrimaryTextHover = tok.OnPrimaryContainer
	t.PrimaryTextActive = tok.Primary
	t.PrimaryForeground = tok.OnPrimary
	t.PrimaryFill = tok.Primary
	t.PrimaryFillSecondary = primaryHoverBg
	t.PrimaryFillTertiary = tok.PrimaryContainer
	t.PrimaryFillQuaternary = withAlpha(tok.Primary, 0.24)

	// Map Purple*, Volcano, Geekblue, and Yellow so Tags, code/diff syntax
	// colors, and text highlights match Catppuccin instead of lobe-mygo defaults.
	t.Purple = tok.Primary
	t.PurpleActive = tok.OnPrimaryContainer
	t.PurpleFillTertiary = tok.PrimaryContainer
	t.PurpleFillQuaternary = withAlpha(tok.Primary, 0.24)
	t.Volcano = tok.Danger
	t.Geekblue = tok.SynFn
	t.Yellow = tok.WarnContainer

	t.Success = tok.Success
	t.SuccessBg = tok.SuccessContainer
	t.SuccessBgHover = tok.SuccessContainer
	t.SuccessBorder = tok.Success
	t.SuccessBorderHover = tok.Success
	t.SuccessHover = tok.Success
	t.SuccessActive = tok.Success
	t.SuccessText = tok.Success
	t.SuccessTextHover = tok.Success
	t.SuccessTextActive = tok.Success
	t.SuccessFill = tok.Success
	t.SuccessFillSecondary = withAlpha(tok.Success, 0.20)
	t.SuccessFillTertiary = tok.SuccessContainer
	t.SuccessFillQuaternary = withAlpha(tok.Success, 0.22)

	t.Warning = tok.Warn
	t.WarningBg = tok.WarnContainer
	t.WarningBgHover = tok.WarnContainer
	t.WarningBorder = tok.Warn
	t.WarningBorderHover = tok.Warn
	t.WarningHover = tok.Warn
	t.WarningActive = tok.Warn
	t.WarningText = tok.Warn
	t.WarningTextHover = tok.Warn
	t.WarningTextActive = tok.Warn
	t.WarningFill = tok.Warn
	t.WarningFillSecondary = withAlpha(tok.Warn, 0.20)
	t.WarningFillTertiary = tok.WarnContainer
	t.WarningFillQuaternary = withAlpha(tok.Warn, 0.22)

	t.Error = tok.Danger
	t.ErrorBg = tok.DangerContainer
	t.ErrorBgHover = tok.DangerContainer
	t.ErrorBgActive = tok.DangerContainer
	t.ErrorBorder = tok.Danger
	t.ErrorBorderHover = tok.Danger
	t.ErrorHover = tok.Danger
	t.ErrorActive = tok.Danger
	t.ErrorText = tok.Danger
	t.ErrorTextHover = tok.Danger
	t.ErrorTextActive = tok.Danger
	t.ErrorFill = tok.Danger
	t.ErrorFillSecondary = withAlpha(tok.Danger, 0.20)
	t.ErrorFillTertiary = tok.DangerContainer
	t.ErrorFillQuaternary = withAlpha(tok.Danger, 0.22)

	t.Info = tok.Info
	t.InfoBg = tok.InfoContainer
	t.InfoBgHover = tok.InfoContainer
	t.InfoBorder = tok.Info
	t.InfoBorderHover = tok.Info
	t.InfoHover = tok.Info
	t.InfoActive = tok.Info
	t.InfoText = tok.Info
	t.InfoTextHover = tok.Info
	t.InfoTextActive = tok.Info
	t.InfoFill = tok.Info
	t.InfoFillSecondary = withAlpha(tok.Info, 0.20)
	t.InfoFillTertiary = tok.InfoContainer
	t.InfoFillQuaternary = withAlpha(tok.Info, 0.22)

	t.Text = tok.FG
	t.TextBase = tok.FG
	t.TextHeading = tok.FG
	t.TextLabel = tok.FG
	t.TextSecondary = tok.Muted
	t.TextDescription = tok.Faint
	t.TextTertiary = tok.Faint
	t.TextQuaternary = tok.Faint
	t.TextPlaceholder = tok.Faint
	t.TextDisabled = withAlpha(tok.Faint, 0.72)
	t.TextLightSolid = tok.OnPrimary
	t.Icon = tok.Muted
	t.IconHover = tok.FG
	t.Link = tok.Primary
	t.LinkHover = tok.OnPrimaryContainer
	t.LinkActive = tok.Primary

	t.BorderRadiusSM = radiusSM
	t.BorderRadius = radiusMD
	t.BorderRadiusLG = radiusLG
	t.FontSize = 13
	return t
}

// Package-level theme singletons (theme.NewConfig remembers every created config).
var (
	mochaThemeCfg     = theme.NewConfig(catppuccinToLobeTokens(mochaTokens), catppuccinToLobeTokens(mochaTokens))
	latteThemeCfg     = theme.NewConfig(catppuccinToLobeTokens(latteTokens), catppuccinToLobeTokens(latteTokens))
	frappeThemeCfg    = theme.NewConfig(catppuccinToLobeTokens(frappeTokens), catppuccinToLobeTokens(frappeTokens))
	macchiatoThemeCfg = theme.NewConfig(catppuccinToLobeTokens(macchiatoTokens), catppuccinToLobeTokens(macchiatoTokens))
	systemThemeCfg    = theme.NewConfig(catppuccinToLobeTokens(latteTokens), catppuccinToLobeTokens(mochaTokens))
)

func themeConfigFor(name string) *theme.Config {
	switch name {
	case "latte":
		return latteThemeCfg
	case "frappe":
		return frappeThemeCfg
	case "macchiato":
		return macchiatoThemeCfg
	case "system":
		return systemThemeCfg
	default:
		return mochaThemeCfg
	}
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

func applyWindowTheme(c *ui.Context, name string) {
	if c == nil {
		return
	}
	cfg := themeConfigFor(name)
	dark := true
	if name == "latte" {
		dark = false
	} else if name == "system" {
		if cur := c.Theme(); cur != nil {
			dark = cur.Dark
		}
	}
	if t := cfg.Theme(dark); t != nil {
		t.Dark = dark
		t.FontSize = 13
		t.Radius = radiusSM
		t.ScrollbarWidth = 6
		c.SetTheme(t)
	}
	cfg.Apply(c)
}

func (s *appStore) tokens(c *ui.Context) CatppuccinTokens {
	osDark := true
	if c != nil {
		if cur := c.Theme(); cur != nil {
			osDark = cur.Dark
		}
	}
	return resolveTokens(s.themeName, osDark)
}

func statusDotColor(tok CatppuccinTokens, state string) ui.Color {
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
