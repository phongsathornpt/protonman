//go:build desktop || desktop_gio

package shell

import (
	"image"
	"image/color"

	"gioui.org/gesture"
	"gioui.org/io/semantic"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

// WindowChromeStyle selects the host window decoration layout drawn inside the
// shell while OS decorations are disabled.
type WindowChromeStyle uint8

const (
	// WindowChromeDefault uses right-aligned minimize, maximize/restore, and
	// close buttons.
	WindowChromeDefault WindowChromeStyle = iota
	// WindowChromeMacOS uses left-aligned traffic lights and reserves a top
	// strip over the sidebar for dragging the window.
	WindowChromeMacOS
)

const (
	macOSTitleBarHeight           = unit.Dp(44)
	macOSTrafficLightZone         = unit.Dp(64)
	macOSTrafficLightLeadingInset = unit.Dp(8)
	macOSTrafficLightHitSize      = unit.Dp(20)
	macOSTrafficLightCircleSize   = unit.Dp(13)
	macOSTrafficLightGlyphSize    = unit.Dp(8)
	macOSTrafficLightGlyphAlpha   = 0xc0
	macOSTrafficLightPressDarken  = 0.12
)

type trafficLightTone uint8

const (
	trafficLightClose trafficLightTone = iota
	trafficLightMinimize
	trafficLightZoom
)

func trafficLightColor(tone trafficLightTone) color.NRGBA {
	switch tone {
	case trafficLightMinimize:
		return color.NRGBA{R: 0xFE, G: 0xBC, B: 0x2E, A: 0xFF}
	case trafficLightZoom:
		return color.NRGBA{R: 0x28, G: 0xC8, B: 0x40, A: 0xFF}
	default:
		return color.NRGBA{R: 0xFF, G: 0x5F, B: 0x57, A: 0xFF}
	}
}

var macOSTrafficLightGlyphColor = color.NRGBA{R: 0x1B, G: 0x1B, B: 0x1B, A: macOSTrafficLightGlyphAlpha}

// layoutWindowDragRegion marks a non-interactive title-bar area as a window
// drag handle and toggles maximize/restore on double-click.
func (s *Shell) layoutWindowDragRegion(gtx layout.Context, area clip.Rect) {
	stack := area.Push(gtx.Ops)
	system.ActionInputOp(system.ActionMove).Add(gtx.Ops)
	s.windowTitleClick.Add(gtx.Ops)
	stack.Pop()
	for {
		ev, ok := s.windowTitleClick.Update(gtx.Source)
		if !ok {
			break
		}
		if ev.Kind == gesture.KindClick && ev.NumClicks >= 2 {
			s.bind.Window.ToggleMaximize(s.maximized)
			gtx.Execute(op.InvalidateCmd{})
		}
	}
}

// layoutWindowControls renders the platform-appropriate title-bar controls.
func (s *Shell) layoutWindowControls(gtx layout.Context) layout.Dimensions {
	if s.windowChrome == WindowChromeMacOS {
		return layout.Dimensions{}
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutWindowControlButton(gtx, &s.windowMinimizeButton, uikit.KindMinimize, "Minimize window", false, s.bind.Window.Minimize)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			kind := uikit.KindWindowMaximize
			tooltip := "Maximize window"
			if s.maximized {
				kind = uikit.KindWindowRestore
				tooltip = "Restore window"
			}
			return s.layoutWindowControlButton(gtx, &s.windowMaximizeButton, kind, tooltip, false, func() {
				s.bind.Window.ToggleMaximize(s.maximized)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutWindowControlButton(gtx, &s.windowCloseButton, uikit.KindClose, "Close window", true, s.bind.Window.Close)
		}),
	)
}

func (s *Shell) layoutWindowControlButton(gtx layout.Context, button *widget.Clickable, kind uikit.IconKind, tooltip string, danger bool, action func()) layout.Dimensions {
	variant := iconButtonDefault
	if danger {
		variant = iconButtonDanger
	}
	return s.layoutIconButton(gtx, button, kind, tooltip, variant, action)
}

func (s *Shell) layoutMacOSTrafficLightsOverlay(gtx layout.Context) {
	hit := gtx.Dp(macOSTrafficLightHitSize)
	if hit <= 0 {
		return
	}
	width, height := hit*3, hit
	// Center the traffic lights vertically across the full title-bar strip.
	// The odd circle diameter inside the even hit box truncates half a pixel
	// when Gio centers it, so bias the offset by one pixel to keep the visual
	// center on the title-bar midline.
	offsetY := (gtx.Dp(macOSTitleBarHeight)-hit)/2 + 1
	if offsetY < 0 {
		offsetY = 0
	}
	offset := op.Offset(image.Pt(gtx.Dp(macOSTrafficLightLeadingInset), offsetY)).Push(gtx.Ops)
	defer offset.Pop()
	sub := gtx
	sub.Constraints = layout.Constraints{
		Min: image.Pt(width, height),
		Max: image.Pt(width, height),
	}
	s.layoutMacOSTrafficLights(sub)
}

func (s *Shell) layoutMacOSTrafficLights(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutTrafficLightButton(gtx, &s.windowCloseButton, trafficLightClose, uikit.KindClose, "Close window", s.bind.Window.Close)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutTrafficLightButton(gtx, &s.windowMinimizeButton, trafficLightMinimize, uikit.KindMinimize, "Minimize window", s.bind.Window.Minimize)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			kind := uikit.KindWindowMaximize
			tooltip := "Zoom window"
			if s.maximized {
				kind = uikit.KindWindowRestore
				tooltip = "Restore window"
			}
			return s.layoutTrafficLightButton(gtx, &s.windowMaximizeButton, trafficLightZoom, kind, tooltip, func() {
				s.bind.Window.ToggleMaximize(s.maximized)
			})
		}),
	)
}

func (s *Shell) layoutTrafficLightButton(gtx layout.Context, button *widget.Clickable, tone trafficLightTone, kind uikit.IconKind, tooltip string, action func()) layout.Dimensions {
	if button.Clicked(gtx) && action != nil {
		action()
		gtx.Execute(op.InvalidateCmd{})
	}
	hit := gtx.Dp(macOSTrafficLightHitSize)
	gtx.Constraints.Min = image.Pt(hit, hit)
	gtx.Constraints.Max = image.Pt(hit, hit)
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(tooltip).Add(gtx.Ops)
	showGlyph := button.Hovered() || button.Pressed() || gtx.Focused(button)
	dims := button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			circle := gtx.Dp(macOSTrafficLightCircleSize)
			gtx.Constraints.Min = image.Pt(circle, circle)
			gtx.Constraints.Max = image.Pt(circle, circle)
			fill := trafficLightColor(tone)
			if button.Pressed() {
				fill = uikit.Darken(fill, macOSTrafficLightPressDarken)
			}
			return s.roundedSurface(gtx, shapeFull, fill, func(gtx layout.Context) layout.Dimensions {
				if !showGlyph {
					return layout.Dimensions{Size: image.Pt(circle, circle)}
				}
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return uikit.LayoutActionIcon(gtx, kind, macOSTrafficLightGlyphSize, macOSTrafficLightGlyphColor)
				})
			})
		})
	})
	if gtx.Focused(button) {
		widget.Border{Color: s.theme.Colors.Primary, CornerRadius: shapeFull, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: dims.Size}
		})
	}
	return dims
}
