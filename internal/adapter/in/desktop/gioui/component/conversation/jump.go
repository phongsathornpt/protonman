//go:build desktop || desktop_gio

package conversation

import (
	"image"
	"image/color"

	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/unit"
)

type JumpChrome struct {
	SurfaceContainerHigh, SurfaceContainerHighest, OutlineVariant color.NRGBA
	OnSurface, OnSurfaceVariant                                   color.NRGBA
	Icon                                                          func(layout.Context, color.NRGBA) layout.Dimensions
	BorderSurface                                                 func(layout.Context, unit.Dp, color.NRGBA, color.NRGBA, int, layout.Widget) layout.Dimensions
}

// LayoutJumpToBottom renders a compact circular scroll-to-bottom control that
// floats at the transcript edge, similar to the Antigravity chat viewport.
func (c *Component) LayoutJumpToBottom(gtx layout.Context, chrome JumpChrome, onJump func()) layout.Dimensions {
	button := &c.jumpToBottom
	if button.Clicked(gtx) && onJump != nil {
		onJump()
	}
	background, foreground := chrome.SurfaceContainerHigh, chrome.OnSurfaceVariant
	if button.Pressed() {
		background = chrome.SurfaceContainerHighest
		foreground = chrome.OnSurface
	} else if button.Hovered() {
		background = chrome.SurfaceContainerHighest
		foreground = chrome.OnSurface
	}
	size := gtx.Dp(30)
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp("Jump to bottom of conversation").Add(gtx.Ops)
	return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(size, size)
		gtx.Constraints.Max = image.Pt(size, size)
		return chrome.BorderSurface(gtx, unit.Dp(15), background, chrome.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Icon(gtx, foreground)
			})
		})
	})
}
