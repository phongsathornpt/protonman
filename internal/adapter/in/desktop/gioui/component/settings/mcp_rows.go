//go:build desktop || desktop_gio

package settings

import (
	"image/color"
	"strings"

	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

type MCPIntegration struct {
	Name, Command string
	Args, Env     []string
}

// LayoutMCPIntegrationRow owns flat row presentation, selection, and click state.
func (c *Component) LayoutMCPIntegrationRow(gtx layout.Context, item MCPIntegration, selected, enabled bool, chrome Chrome) layout.Dimensions {
	mcp := &c.mcp
	button := mcp.IntegrationButtons[item.Name]
	if button == nil {
		if mcp.IntegrationButtons == nil {
			mcp.IntegrationButtons = make(map[string]*widget.Clickable)
		}
		button = new(widget.Clickable)
		mcp.IntegrationButtons[item.Name] = button
	}
	rowContext := gtx
	if !enabled {
		rowContext = gtx.Disabled()
	}
	if enabled && button.Clicked(rowContext) && !selected {
		target := item
		c.navigate(func() {
			c.clearMCPEditors()
			mcp.SelectedName = target.Name
			mcp.EditorKey = ""
			mcp.FormVisible = true
			mcp.ConfirmDelete = false
			mcp.ShowValidation = false
		})
		gtx.Execute(op.InvalidateCmd{})
	}
	semantic.Button.Add(rowContext.Ops)
	semantic.EnabledOp(enabled).Add(rowContext.Ops)
	semantic.SelectedOp(selected).Add(rowContext.Ops)
	semantic.DescriptionOp("Edit MCP integration " + item.Name).Add(rowContext.Ops)
	background := color.NRGBA{}
	border := color.NRGBA{}
	borderWidth := 0
	if selected {
		background = uikit.InterpolateColor(chrome.Colors.SurfaceContainerHigh, chrome.Colors.SurfaceContainerHighest, 0.78)
		border = uikit.WithAlpha(chrome.Colors.Primary, 0.34)
		borderWidth = 1
	} else if enabled && button.Hovered() {
		background = uikit.InterpolateColor(chrome.Colors.SurfaceContainerHigh, chrome.Colors.SurfaceContainerHighest, 0.38)
	}
	command := strings.TrimSpace(item.Command)
	if len(item.Args) > 0 {
		if command != "" {
			command += " "
		}
		command += strings.Join(item.Args, " ")
	}
	if command == "" {
		command = "No command configured"
	}
	return button.Layout(rowContext, func(gtx layout.Context) layout.Dimensions {
		content := func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 9, Bottom: 9, Left: 11, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, item.Name, uikit.TextLabelLarge, font.SemiBold, chrome.Colors.OnSurface, 1)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layoutSettingsBadge(gtx, chrome, "stdio", uikit.InterpolateColor(chrome.Colors.SurfaceContainerHigh, chrome.Colors.SurfaceContainerHighest, 0.35), chrome.Colors.OnSurfaceVariant)
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, command, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												if chrome.ActionIcon == nil {
													return layout.Dimensions{}
												}
												return chrome.ActionIcon(gtx, uikit.IconEdit, 12, chrome.Colors.OnSurfaceVariant)
											}),
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
													return chrome.Label(gtx, "Edit", uikit.TextLabelSmall, font.Medium, chrome.Colors.OnSurfaceVariant, 1)
												})
											}),
										)
									})
								}),
							)
						})
					}),
				)
			})
		}
		var dims layout.Dimensions
		if borderWidth > 0 {
			dims = chrome.BorderSurface(gtx, uikit.ShapeMedium, background, border, borderWidth, content)
		} else {
			dims = chrome.RoundedSurface(gtx, uikit.ShapeMedium, background, content)
		}
		if enabled && gtx.Focused(button) {
			widget.Border{Color: uikit.WithAlpha(chrome.Colors.Primary, 0.75), CornerRadius: uikit.ShapeMedium, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: dims.Size}
			})
		}
		return dims
	})
}
