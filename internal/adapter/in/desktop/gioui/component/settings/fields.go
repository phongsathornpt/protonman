//go:build desktop || desktop_gio

package settings

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

func fillSettingsConstraints(gtx layout.Context) layout.Context {
	if gtx.Constraints.Max.X > 0 {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
	}
	if gtx.Constraints.Max.Y > 0 {
		gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
	}
	return gtx
}

func layoutSettingsVerticalDivider(gtx layout.Context, chrome Chrome) layout.Dimensions {
	width := gtx.Dp(1)
	height := max(1, gtx.Constraints.Max.Y)
	gtx.Constraints.Min = image.Pt(width, height)
	gtx.Constraints.Max = image.Pt(width, height)
	paint.FillShape(gtx.Ops, chrome.Colors.OutlineVariant, clip.Rect{Max: image.Pt(width, height)}.Op())
	return layout.Dimensions{Size: image.Pt(width, height)}
}

func layoutSettingsEditor(gtx layout.Context, chrome Chrome, label, hint string, editor *widget.Editor, enabled bool, minHeight unit.Dp, errorText string) layout.Dimensions {
	textColor := chrome.Colors.OnSurface
	if !enabled {
		textColor = chrome.Colors.OnSurfaceVariant
	}
	height := gtx.Dp(minHeight)
	children := make([]layout.FlexChild, 0, 3)
	if strings.TrimSpace(label) != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, label, uikit.TextLabelSmall, font.Medium, chrome.Colors.OnSurfaceVariant, 1)
			})
		}))
	}
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		borderColor := chrome.Colors.OutlineVariant
		borderWidth := 1
		if enabled && gtx.Focused(editor) {
			borderColor = chrome.Colors.Primary
			borderWidth = 2
		}
		if errorText != "" {
			borderColor = chrome.Colors.OnErrorContainer
		}
		return chrome.BorderSurface(gtx, uikit.ShapeSmall, chrome.Colors.Surface, borderColor, borderWidth, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = height
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			return uikit.Inset{Top: 8, Bottom: 8, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				ed := material.Editor(chrome.Material, editor, hint)
				ed.TextSize = uikit.TextLabelMedium
				ed.Color = textColor
				ed.HintColor = chrome.Colors.OnSurfaceVariant
				ed.SelectionColor = chrome.Colors.PrimaryContainer
				return ed.Layout(gtx)
			})
		})
	}))
	if errorText != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if chrome.ActionIcon == nil {
							return layout.Dimensions{}
						}
						return chrome.ActionIcon(gtx, uikit.IconWarning, 12, chrome.Colors.OnErrorContainer)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, errorText, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnErrorContainer, 2)
						})
					}),
				)
			})
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func layoutSettingsIconButton(gtx layout.Context, chrome Chrome, button *widget.Clickable, icon uikit.Icon, size unit.Dp, description string, enabled bool) layout.Dimensions {
	btnGtx := gtx
	if !enabled {
		btnGtx = btnGtx.Disabled()
	}
	sizePx := btnGtx.Dp(size)
	btnGtx.Constraints.Min = image.Pt(sizePx, sizePx)
	btnGtx.Constraints.Max = image.Pt(sizePx, sizePx)
	background := color.NRGBA{}
	foreground := chrome.Colors.OnSurfaceVariant
	if !enabled {
		foreground = chrome.Colors.Outline
	} else if button.Hovered() {
		background = chrome.Colors.SurfaceContainerHighest
		foreground = chrome.Colors.OnSurface
	}
	semantic.Button.Add(btnGtx.Ops)
	semantic.EnabledOp(enabled).Add(btnGtx.Ops)
	semantic.DescriptionOp(description).Add(btnGtx.Ops)
	dims := button.Layout(btnGtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(sizePx, sizePx)
		gtx.Constraints.Max = image.Pt(sizePx, sizePx)
		return chrome.RoundedSurface(gtx, uikit.ShapeSmall, background, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if chrome.ActionIcon == nil {
					return layout.Dimensions{}
				}
				return chrome.ActionIcon(gtx, icon, 14, foreground)
			})
		})
	})
	if enabled && btnGtx.Focused(button) {
		widget.Border{Color: chrome.Colors.Primary, CornerRadius: uikit.ShapeSmall, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: dims.Size}
		})
	}
	return dims
}

func layoutSettingsOutlineButton(gtx layout.Context, chrome Chrome, button *widget.Clickable, label string, enabled bool, action func()) layout.Dimensions {
	if enabled && button.Clicked(gtx) && action != nil {
		action()
		gtx.Execute(op.InvalidateCmd{})
	}
	btnGtx := gtx
	if !enabled {
		btnGtx = btnGtx.Disabled()
	}
	background := chrome.Colors.SurfaceContainerLow
	border := chrome.Colors.OutlineVariant
	foreground := chrome.Colors.OnSurface
	if !enabled {
		foreground = chrome.Colors.Outline
	} else if button.Pressed() {
		background = chrome.Colors.SurfaceContainerHighest
	} else if button.Hovered() {
		background = chrome.Colors.SurfaceContainerHigh
		border = chrome.Colors.Primary
		foreground = chrome.Colors.Primary
	}
	height := btnGtx.Dp(32)
	semantic.Button.Add(btnGtx.Ops)
	semantic.EnabledOp(enabled).Add(btnGtx.Ops)
	semantic.DescriptionOp(label).Add(btnGtx.Ops)
	return button.Layout(btnGtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		return chrome.BorderSurface(gtx, uikit.ShapeSmall, background, border, 1, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = height
			return uikit.Inset{Top: 6, Bottom: 6, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, label, uikit.TextLabelSmall, font.SemiBold, foreground, 1)
			})
		})
	})
}

func layoutSettingsBackRow(gtx layout.Context, chrome Chrome, button *widget.Clickable, label string, action func()) layout.Dimensions {
	if button.Clicked(gtx) && action != nil {
		action()
		gtx.Execute(op.InvalidateCmd{})
	}
	background := color.NRGBA{}
	if button.Hovered() {
		background = chrome.Colors.SurfaceContainerHighest
	}
	gtx.Constraints.Min.Y = gtx.Dp(36)
	return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = gtx.Dp(36)
		return chrome.RoundedSurface(gtx, uikit.ShapeSmall, background, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 8, Bottom: 8, Left: 8, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if chrome.ActionIcon == nil {
							return layout.Dimensions{}
						}
						return chrome.ActionIcon(gtx, uikit.IconChevronLeft, 12, chrome.Colors.Primary)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, label, uikit.TextLabelSmall, font.SemiBold, chrome.Colors.Primary, 1)
						})
					}),
				)
			})
		})
	})
}

func layoutSettingsSectionLabel(gtx layout.Context, chrome Chrome, label string) layout.Dimensions {
	return chrome.Label(gtx, label, uikit.TextLabelSmall, font.Bold, chrome.Colors.OnSurfaceVariant, 1)
}

func layoutSettingsBadge(gtx layout.Context, chrome Chrome, label string, background, foreground color.NRGBA) layout.Dimensions {
	return chrome.RoundedSurface(gtx, uikit.ShapeSmall, background, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 2, Bottom: 2, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return chrome.Label(gtx, label, uikit.TextLabelSmall, font.SemiBold, foreground, 1)
		})
	})
}

func layoutSettingsInlineWarning(gtx layout.Context, chrome Chrome, text string) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if chrome.ActionIcon == nil {
				return layout.Dimensions{}
			}
			return chrome.ActionIcon(gtx, uikit.IconWarning, 12, chrome.Colors.OnErrorContainer)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, text, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnErrorContainer, 2)
			})
		}),
	)
}
