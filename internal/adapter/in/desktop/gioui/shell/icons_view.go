//go:build desktop || desktop_gio

package shell

import (
	"image"
	"image/color"

	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

type iconButtonVariant uint8

const (
	iconButtonDefault iconButtonVariant = iota
	iconButtonDanger
)

func (s *Shell) layoutIconActionButton(gtx layout.Context, button *widget.Clickable, kind uikit.IconKind, tooltip string, action func()) layout.Dimensions {
	return s.layoutIconButton(gtx, button, kind, tooltip, iconButtonDefault, action)
}

func (s *Shell) layoutIconButton(gtx layout.Context, button *widget.Clickable, kind uikit.IconKind, tooltip string, variant iconButtonVariant, action func()) layout.Dimensions {
	if button.Clicked(gtx) && action != nil {
		action()
		gtx.Execute(op.InvalidateCmd{})
	}
	size := gtx.Dp(28)
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(tooltip).Add(gtx.Ops)
	background := color.NRGBA{}
	foreground := s.theme.Colors.OnSurfaceVariant
	switch {
	case variant == iconButtonDanger && button.Hovered():
		background = s.theme.Colors.ErrorContainer
		foreground = s.theme.Colors.OnErrorContainer
	case button.Pressed():
		background = s.theme.Colors.SurfaceContainerHighest
		foreground = s.theme.Colors.OnSurface
	case button.Hovered():
		background = s.theme.Colors.SurfaceContainerHigh
		foreground = s.theme.Colors.OnSurface
	}
	dims := button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return s.roundedSurface(gtx, uikit.ShapeSmall, background, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return uikit.LayoutActionIcon(gtx, kind, 15, foreground)
			})
		})
	})
	if gtx.Focused(button) {
		widget.Border{Color: uikit.WithAlpha(s.theme.Colors.Secondary, 0.65), CornerRadius: uikit.ShapeSmall, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: dims.Size}
		})
	}
	return dims
}
