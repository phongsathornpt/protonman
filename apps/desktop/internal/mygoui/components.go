//go:build desktop_mygo

package mygoui

import (
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/display"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/theme"
)

func ghostIconBtn(c *ui.Context, iconID, label string, onClick func()) ui.Element {
	el := action.ActionIcon(c, iconSVG(iconID), action.ActionIconProps{
		Variant:   action.ActionIconBorderless,
		BlockSize: 28,
		GlyphSize: 15,
		Title:     label,
	})
	if el.Clicked() && onClick != nil {
		onClick()
	}
	return el
}

func actionButton(c *ui.Context, tok CatppuccinTokens, label, tone string, onClick func()) ui.Element {
	var el ui.Element
	switch tone {
	case "primary":
		el = action.Button(c, label, action.ButtonProps{
			Variant: action.Primary,
			Size:    theme.Small,
		})
	case "danger":
		el = dangerButton(c, tok, label)
	case "ghost":
		el = action.Button(c, label, action.ButtonProps{
			Variant: action.Text,
			Size:    theme.Small,
		})
	case "link":
		el = action.Button(c, label, action.ButtonProps{
			Variant: action.Link,
			Size:    theme.Small,
		})
	case "filled":
		el = action.Button(c, label, action.ButtonProps{
			Variant: action.Filled,
			Size:    theme.Small,
		})
	default:
		el = action.Button(c, label, action.ButtonProps{
			Variant: action.Default,
			Size:    theme.Small,
		})
	}
	if el.Clicked() && onClick != nil {
		onClick()
	}
	return el
}

// dangerButton is minimal Protonman glue because lobe-mygo's ButtonProps does
// not carry a Danger flag.
func dangerButton(c *ui.Context, tok CatppuccinTokens, label string) ui.Element {
	b := ui.ButtonBase(c).
		Label(label).
		PaddingX(10).
		Height(24).
		Radius(radiusSM).
		Background(tok.DangerContainer).
		Border(1, tok.Danger).
		Row().AlignItems(ui.Center).Justify(ui.Center).
		Cursor(ui.CursorPointer).
		Shrink(0)
	b.Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(tok.Danger).NoWrap()
	})
	return b
}

func ghostLinkBtn(c *ui.Context, label string, onClick func()) ui.Element {
	el := action.Button(c, label, action.ButtonProps{
		Variant: action.Text,
		Size:    theme.Small,
	}).MarginStart(-8).Shrink(0)
	if el.Clicked() && onClick != nil {
		onClick()
	}
	return el
}

func pillButton(c *ui.Context, tok CatppuccinTokens, label string, active bool, onClick func()) ui.Element {
	var el ui.Element
	if active {
		el = action.Button(c, label, action.ButtonProps{
			Variant: action.Filled,
			Size:    theme.Small,
		}).Background(tok.PrimaryContainer).Border(1, tok.Primary).TextColor(tok.OnPrimaryContainer)
	} else {
		el = action.Button(c, label, action.ButtonProps{
			Variant: action.Default,
			Size:    theme.Small,
		})
	}
	if el.Clicked() && onClick != nil {
		onClick()
	}
	return el
}

func roundIconBtn(c *ui.Context, tok CatppuccinTokens, iconID, label, tone string, onClick func()) ui.Element {
	el := action.ActionIcon(c, iconSVG(iconID), action.ActionIconProps{
		Variant:   action.ActionIconFilled,
		BlockSize: 30,
		GlyphSize: 14,
		Title:     label,
	}).Radius(15).Shrink(0)
	switch tone {
	case "danger":
		el.Background(tok.Danger).Border(1, tok.Danger).TextColor(tok.OnPrimary)
	case "neutral":
		el.Background(tok.SurfaceHigh).Border(1, tok.OutlineVar).TextColor(tok.FG)
	default:
		el.Background(tok.Primary).Border(1, tok.Primary).TextColor(tok.OnPrimary)
	}
	if el.Clicked() && onClick != nil {
		onClick()
	}
	return el
}

func kbdCap(c *ui.Context, key string) ui.Element {
	return display.Hotkey(c, key, display.HotkeyProps{
		Compact: true,
		Size:    theme.Small,
	})
}

func badgePill(c *ui.Context, text, tone string) ui.Element {
	var col display.TagColor
	switch tone {
	case "accent", "mcp":
		col = display.TagPurple
	case "ok", "allow", "low":
		col = display.TagSuccess
	case "warn", "ask", "medium":
		col = display.TagWarning
	case "danger", "deny", "high", "critical", "err":
		col = display.TagError
	case "info":
		col = display.TagInfo
	default:
		col = ""
	}
	return display.Tag(c, text, display.TagProps{
		Variant: display.TagFilled,
		Color:   col,
		Size:    theme.Small,
		Round:   true,
	}).Shrink(0)
}

func statusDot(c *ui.Context, tok CatppuccinTokens, state string, size float32) ui.Element {
	return ui.Box(c).
		Width(size).
		Height(size).
		Radius(size / 2).
		Background(statusDotColor(tok, state)).
		Shrink(0)
}

func sectionLabel(c *ui.Context, tok CatppuccinTokens, text string) ui.Element {
	return ui.Text(c, text).
		FontSize(10.5).
		FontWeight(600).
		LetterSpacing(0.6).
		TextColor(tok.Faint).
		NoWrap()
}

func hDivider(c *ui.Context) ui.Element {
	return layout.Divider(c, layout.DividerProps{}).Shrink(0)
}

func vDivider(c *ui.Context) ui.Element {
	return layout.Divider(c, layout.DividerProps{Vertical: true}).Shrink(0)
}
