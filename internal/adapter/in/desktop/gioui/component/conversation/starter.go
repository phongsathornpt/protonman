//go:build desktop || desktop_gio

package conversation

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

type StarterPrompt struct {
	Icon        StarterIcon
	Title       string
	Description string
	Prompt      string
}

type StarterIcon uint8

const (
	StarterSearch StarterIcon = iota
	StarterFolder
	StarterTerminal
	StarterCompose
)

var starterPrompts = [...]StarterPrompt{
	{Icon: StarterSearch, Title: "Explore code", Description: "Trace architecture, entry points, and workflows", Prompt: "Explore this codebase: trace the architecture, entry points, and main workflows."},
	{Icon: StarterCompose, Title: "Implement a change", Description: "Plan and implement a focused code change", Prompt: "Help me implement a focused change in this codebase."},
	{Icon: StarterTerminal, Title: "Debug an issue", Description: "Reproduce the failure and isolate the root cause", Prompt: "Help me debug an issue: reproduce the failure, isolate the root cause, and propose a fix."},
	{Icon: StarterFolder, Title: "Review changes", Description: "Inspect the current diff for bugs and risks", Prompt: "Review the current changes for bugs, risks, and missing verification."},
}

func StarterPrompts() []StarterPrompt { return starterPrompts[:] }

type StarterChrome struct {
	SurfaceContainerHigh, SurfaceContainerHighest, OutlineVariant color.NRGBA
	Primary, OnSurface, OnSurfaceVariant                          color.NRGBA
	BorderSurface                                                 func(layout.Context, unit.Dp, color.NRGBA, color.NRGBA, int, layout.Widget) layout.Dimensions
	Label                                                         func(layout.Context, string, unit.Sp, font.Weight, color.NRGBA, int) layout.Dimensions
	Icon                                                          func(layout.Context, StarterIcon, unit.Dp, color.NRGBA) layout.Dimensions
}

func (c *Component) LayoutStarterCard(gtx layout.Context, index int, chrome StarterChrome, onSelect func(string)) layout.Dimensions {
	if index < 0 || index >= len(starterPrompts) {
		return layout.Dimensions{}
	}
	prompt := starterPrompts[index]
	button := c.StarterButton(index)
	if button.Clicked(gtx) && onSelect != nil {
		onSelect(prompt.Prompt)
	}
	background, border := chrome.SurfaceContainerHigh, chrome.OutlineVariant
	if button.Hovered() {
		background, border = chrome.SurfaceContainerHighest, chrome.Primary
	}
	return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return chrome.BorderSurface(gtx, uikit.ShapeLarge, background, border, 1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 12, Bottom: 12, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							size := gtx.Dp(30)
							gtx.Constraints.Min = image.Pt(size, size)
							gtx.Constraints.Max = image.Pt(size, size)
							bg := uikit.WithAlpha(chrome.Primary, 0.14)
							return chrome.BorderSurface(gtx, uikit.ShapeSmall, bg, uikit.WithAlpha(chrome.Primary, 0.35), 1, func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min = image.Pt(size, size)
								gtx.Constraints.Max = image.Pt(size, size)
								return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Icon(gtx, prompt.Icon, 16, chrome.Primary)
								})
							})
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, prompt.Title, uikit.TextLabelLarge, font.SemiBold, chrome.OnSurface, 1)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, prompt.Description, uikit.TextLabelSmall, font.Normal, chrome.OnSurfaceVariant, 2)
								})
							}),
						)
					}),
				)
			})
		})
	})
}
