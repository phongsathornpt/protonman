//go:build desktop || desktop_gio

package shell

import (
	"image/color"
	"math"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

// The drag-over state is deliberately quiet: the conversation pane
// gets a primary/10 tint, the composer card gets a primary border and a
// primary/15 surface tint, and a centered image icon + "Drop images to attach"
// label replaces the composer's visual focus. There is no floating modal card
// and no radial spotlight.

// primaryTintLinearAlpha converts an sRGB primary overlay fraction (e.g. 0.10
// or 0.15) into Gio's linear-light alpha blend so the rendered tint matches CSS
// color-mix / rgba(primary, alpha) instead of looking heavily over-saturated.
func (s *Shell) primaryTintLinearAlpha(base color.NRGBA, srgbAlpha, progress float32) float32 {
	target := uikit.InterpolateColor(base, s.theme.Colors.Primary, srgbAlpha)
	linearAvg := func(c color.NRGBA) float64 {
		channel := func(v uint8) float64 {
			return math.Pow(float64(v)/255, 2.2)
		}
		return (channel(c.R) + channel(c.G) + channel(c.B)) / 3
	}
	baseLinear := linearAvg(base)
	primaryLinear := linearAvg(s.theme.Colors.Primary)
	if primaryLinear <= baseLinear {
		return srgbAlpha * progress
	}
	alpha := (linearAvg(target) - baseLinear) / (primaryLinear - baseLinear)
	return float32(math.Max(0, math.Min(1, alpha))) * progress
}

// conversationDropTintAlpha converts the reference's sRGB 10% overlay into
// Gio's linear-light alpha blend so the visible tint matches the CSS
// rgba(primary, .10) result instead of looking roughly 30% opaque.
func (s *Shell) conversationDropTintAlpha(progress float32) float32 {
	return s.primaryTintLinearAlpha(s.theme.Colors.Surface, 0.10, progress)
}

// composerDropTintAlpha converts the reference's sRGB 15% composer overlay
// into Gio's linear-light alpha blend.
func (s *Shell) composerDropTintAlpha(progress float32) float32 {
	return s.primaryTintLinearAlpha(s.theme.Colors.SurfaceContainer, 0.15, progress)
}

// layoutConversationDropTint paints the shared primary/10 conversation tint over
// the whole conversation pane while a drag is active.
func (s *Shell) layoutConversationDropTint(gtx layout.Context, progress float32) layout.Dimensions {
	if progress <= 0 {
		return layout.Dimensions{}
	}
	area := gtx.Constraints.Max
	if area.X <= 0 || area.Y <= 0 {
		return layout.Dimensions{}
	}
	tint := uikit.WithAlpha(s.theme.Colors.Primary, s.conversationDropTintAlpha(progress))
	paint.FillShape(gtx.Ops, tint, clip.Rect{Max: area}.Op())
	return layout.Dimensions{Size: area}
}

// composerDropSurface applies the primary/15 highlight over the
// composer card surface.
func (s *Shell) composerDropSurface() color.NRGBA {
	return uikit.InterpolateColor(s.theme.Colors.SurfaceContainer, s.theme.Colors.Primary, 0.15)
}

// dropLabelColor matches the reference's white label on dark themes and
// foreground ink on light themes.
func (s *Shell) dropLabelColor() color.NRGBA {
	c := s.theme.Colors.Surface
	luminance := 0.299*float32(c.R) + 0.587*float32(c.G) + 0.114*float32(c.B)
	if luminance < 128 {
		return color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	}
	return s.theme.Colors.OnSurface
}

// layoutComposerDropLabel renders the centered drop hint shown inside the
// highlighted composer card while a file is dragged over the conversation.
func (s *Shell) layoutComposerDropLabel(gtx layout.Context) layout.Dimensions {
	labelColor := s.dropLabelColor()
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.LayoutActionIcon(gtx, uikit.KindImage, 16, labelColor)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return s.layoutLabel(gtx, "Drop images to attach", textLabelMedium, font.Medium, labelColor, 1)
			})
		}),
	)
}
