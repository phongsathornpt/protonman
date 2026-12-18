//go:build desktop || desktop_gio

package shell

import (
	"image"
	"image/color"
	"math"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

const (
	dropGlowImageWidth  = 160
	dropGlowImageHeight = 120
)

// dropGlowImageOp lazily builds a soft elliptical radial glow for the active
// theme. The bitmap is tiny and cached per theme, then scaled by the layout so
// the overlay reads as a centered spotlight rather than a full-width band.
func (s *Shell) dropGlowImageOp() paint.ImageOp {
	if s.dropGlowTheme == s.theme && s.dropGlowImage.Size().X > 0 {
		return s.dropGlowImage
	}
	primary := s.theme.Colors.Primary
	peak := float32(0.28)
	if !s.isDarkTheme() {
		peak = float32(0.24)
	}
	img := image.NewNRGBA(image.Rect(0, 0, dropGlowImageWidth, dropGlowImageHeight))
	for y := 0; y < dropGlowImageHeight; y++ {
		ny := (float32(y)+0.5)/float32(dropGlowImageHeight)*2 - 1
		for x := 0; x < dropGlowImageWidth; x++ {
			nx := (float32(x)+0.5)/float32(dropGlowImageWidth)*2 - 1
			distance := float32(math.Hypot(float64(nx), float64(ny)))
			if distance >= 1 {
				continue
			}
			t := 1 - distance
			weight := t * t * (3 - 2*t)
			alpha := uint8(peak*weight*255 + 0.5)
			if alpha == 0 {
				continue
			}
			img.SetNRGBA(x, y, color.NRGBA{R: primary.R, G: primary.G, B: primary.B, A: alpha})
		}
	}
	s.dropGlowTheme = s.theme
	s.dropGlowImage = paint.NewImageOp(img)
	return s.dropGlowImage
}

// layoutUnifiedDropOverlay centers a soft borderless glow over the whole
// conversation pane (timeline plus composer). The gradient fades to transparent
// at the top and bottom so the overlay has no frame or hard edge.
func (s *Shell) layoutUnifiedDropOverlay(gtx layout.Context, progress float32) layout.Dimensions {
	if progress <= 0 {
		return layout.Dimensions{}
	}
	area := gtx.Constraints.Max
	if area.X <= 0 || area.Y <= 0 {
		return layout.Dimensions{}
	}
	gtx.Constraints.Min = area
	gtx.Constraints.Max = area

	opacity := paint.PushOpacity(gtx.Ops, progress)
	defer opacity.Pop()

	glowWidth := min(float32(area.X)*0.9, float32(gtx.Dp(unit.Dp(1040))), float32(area.Y)*1.15)
	if glowWidth > 1 {
		pixelScale := max(float32(gtx.Metric.PxPerDp), 1)
		scale := glowWidth / (float32(dropGlowImageWidth) * pixelScale)
		glowGtx := gtx
		glowGtx.Constraints = layout.Constraints{Min: area, Max: area}
		widget.Image{
			Src:      s.dropGlowImageOp(),
			Fit:      widget.Unscaled,
			Position: layout.Center,
			Scale:    scale,
		}.Layout(glowGtx)
	}

	// A single borderless hint sits in the middle of the conversation pane so
	// the timeline and composer read as one shared target. Compact panes
	// collapse it to a single-line capsule.
	compact := area.X < gtx.Dp(520)
	cardGtx := gtx
	cardConstraints := layout.Constraints{
		Max: image.Pt(max(0, area.X-gtx.Dp(32)), area.Y),
	}
	if compact {
		cardConstraints.Max.X = min(cardConstraints.Max.X, gtx.Dp(320))
	} else {
		cardConstraints.Max.X = min(cardConstraints.Max.X, gtx.Dp(440))
	}
	cardGtx.Constraints = cardConstraints
	macro := op.Record(cardGtx.Ops)
	var dims layout.Dimensions
	if compact {
		dims = s.layoutDropCapsule(cardGtx, true, "Drop images anywhere")
	} else {
		dims = s.layoutExternalDropCallout(cardGtx, false)
	}
	call := macro.Stop()
	x := max(0, (area.X-dims.Size.X)/2)
	slide := gtx.Dp(unit.Dp((1 - progress) * 8))
	y := max(0, (area.Y-dims.Size.Y)/2+slide)
	offset := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	offset.Pop()
	return layout.Dimensions{Size: area}
}

// composerDropSurface is the gentle surface tint applied to the composer while
// the unified drop overlay is visible. It stays quiet so the composer reads as
// part of the shared drop surface instead of a second framed target.
func (s *Shell) composerDropSurface() color.NRGBA {
	tint := float32(0.24)
	if !s.isDarkTheme() {
		tint = 0.16
	}
	return uikit.InterpolateColor(s.theme.Colors.SurfaceContainer, s.theme.Colors.PrimaryContainer, tint)
}

func (s *Shell) isDarkTheme() bool {
	c := s.theme.Colors.Surface
	luminance := 0.299*float32(c.R) + 0.587*float32(c.G) + 0.114*float32(c.B)
	return luminance < 128
}

// dropCalloutSurface picks an elevated card surface that stays brighter than
// the target in light themes and lighter than the canvas in dark themes, then
// warms it slightly with the primary container for cohesion with the halo.
func (s *Shell) dropCalloutSurface() color.NRGBA {
	base := s.theme.Colors.SurfaceContainerLowest
	tint := float32(0.18)
	if s.isDarkTheme() {
		base = s.theme.Colors.SurfaceContainerHighest
		tint = 0.34
	}
	return uikit.InterpolateColor(base, s.theme.Colors.PrimaryContainer, tint)
}

func (s *Shell) paintDropCalloutShadow(gtx layout.Context, size image.Point, radius unit.Dp) {
	if size.X <= 0 || size.Y <= 0 {
		return
	}
	corner := clampCornerRadiusPx(gtx, radius, size)
	strength := float32(1)
	if s.isDarkTheme() {
		strength = 1.35
	}
	layers := []struct {
		offsetY unit.Dp
		spread  unit.Dp
		alpha   float32
	}{
		{offsetY: 1, spread: 0, alpha: 0.15},
		{offsetY: 3, spread: 1, alpha: 0.10},
		{offsetY: 8, spread: 3, alpha: 0.05},
	}
	for _, layer := range layers {
		pad := gtx.Dp(layer.spread)
		dy := gtx.Dp(layer.offsetY)
		rect := image.Rect(-pad, -pad+dy, size.X+pad, size.Y+pad+dy)
		if rect.Dx() <= 0 || rect.Dy() <= 0 {
			continue
		}
		shape := clip.UniformRRect(rect, corner+pad)
		alpha := min(1, layer.alpha*strength)
		paint.FillShape(gtx.Ops, color.NRGBA{A: uint8(float32(255)*alpha + 0.5)}, shape.Op(gtx.Ops))
	}
}

// layoutExternalDropCallout renders the borderless primary timeline callout
// card as a centered vertical stack: icon badge, title, then release hint.
// Elevation comes from the soft drop shadow and surface tint only.
func (s *Shell) layoutExternalDropCallout(gtx layout.Context, compact bool) layout.Dimensions {
	background := s.dropCalloutSurface()
	macro := op.Record(gtx.Ops)
	dims := s.roundedSurface(gtx, unit.Dp(20), background, func(gtx layout.Context) layout.Dimensions {
		inset := uikit.Inset{Top: 22, Bottom: 20, Left: 30, Right: 30}
		if compact {
			inset = uikit.Inset{Top: 12, Bottom: 12, Left: 16, Right: 16}
		}
		return inset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			children := []layout.FlexChild{
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutDropIconBadge(gtx, gtx.Dp(38), 19, shapeFull)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return s.layoutLabel(gtx, "Drop images anywhere", textTitleSmall, font.SemiBold, s.theme.Colors.OnSurface, 1)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return s.layoutLabel(gtx, "Release to attach to your message in the timeline or composer", textBodySmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 2)
					})
				}),
			}
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, children...)
		})
	})
	call := macro.Stop()
	// Shadows are emitted before the replayed card so the elevated surface sits
	// on top of its own soft drop shadow.
	s.paintDropCalloutShadow(gtx, dims.Size, unit.Dp(20))
	call.Add(gtx.Ops)
	return dims
}

// layoutDropCapsule renders the compact borderless drop capsule as a single
// line so it stays legible on the composer seam and narrow timelines.
func (s *Shell) layoutDropCapsule(gtx layout.Context, compact bool, label string) layout.Dimensions {
	background := s.dropCalloutSurface()
	macro := op.Record(gtx.Ops)
	dims := s.roundedSurface(gtx, shapeFull, background, func(gtx layout.Context) layout.Dimensions {
		inset := uikit.Inset{Top: 4, Bottom: 4, Left: 5, Right: 13}
		badgeSize, iconSize := gtx.Dp(22), unit.Dp(13)
		if compact {
			inset = uikit.Inset{Top: 3, Bottom: 3, Left: 4, Right: 10}
			badgeSize, iconSize = gtx.Dp(18), unit.Dp(11)
		}
		return inset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutDropIconBadge(gtx, badgeSize, iconSize, shapeFull)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return s.layoutLabel(gtx, label, textLabelSmall, font.SemiBold, s.theme.Colors.OnSurface, 1)
					})
				}),
			)
		})
	})
	call := macro.Stop()
	s.paintDropCalloutShadow(gtx, dims.Size, shapeFull)
	call.Add(gtx.Ops)
	return dims
}

// layoutDropIconBadge renders the quiet circular primary-tinted badge that
// carries the image glyph. It is borderless to match the hint card.
func (s *Shell) layoutDropIconBadge(gtx layout.Context, size int, iconSize unit.Dp, radius unit.Dp) layout.Dimensions {
	if size <= 0 {
		return layout.Dimensions{}
	}
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	background := uikit.WithAlpha(s.theme.Colors.Primary, 0.16)
	return s.roundedSurface(gtx, radius, background, func(gtx layout.Context) layout.Dimensions {
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return uikit.LayoutActionIcon(gtx, uikit.KindImage, iconSize, s.theme.Colors.Primary)
		})
	})
}
