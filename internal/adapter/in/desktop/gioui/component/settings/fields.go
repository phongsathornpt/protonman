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
		if enabled && gtx.Focused(editor) {
			borderColor = uikit.InterpolateColor(chrome.Colors.OutlineVariant, chrome.Colors.OnSurfaceVariant, 0.35)
		}
		if errorText != "" {
			borderColor = chrome.Colors.OnErrorContainer
		}
		return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.Surface, borderColor, 1, func(gtx layout.Context) layout.Dimensions {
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
			return uikit.Inset{Top: 5, Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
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

// layoutSettingsPasswordEditor is the single-line editor variant with an
// in-field trailing action (show/hide secret). Keeping the action inside the
// field avoids a floating icon on its own row and keeps the form rhythm
// aligned with the surrounding inputs.
func layoutSettingsPasswordEditor(gtx layout.Context, chrome Chrome, label, hint string, editor *widget.Editor, enabled bool, minHeight unit.Dp, toggle *widget.Clickable, toggleIcon uikit.Icon, toggleDescription string) layout.Dimensions {
	textColor := chrome.Colors.OnSurface
	if !enabled {
		textColor = chrome.Colors.OnSurfaceVariant
	}
	height := gtx.Dp(minHeight)
	children := make([]layout.FlexChild, 0, 2)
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
		if enabled && gtx.Focused(editor) {
			borderColor = uikit.InterpolateColor(chrome.Colors.OutlineVariant, chrome.Colors.OnSurfaceVariant, 0.35)
		}
		return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.Surface, borderColor, 1, func(gtx layout.Context) layout.Dimensions {
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			gtx.Constraints.Min.Y = height
			gtx.Constraints.Max.Y = height
			return uikit.Inset{Top: 4, Bottom: 4, Left: 10, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				// Drop the tight inner minimum before laying out the row so the
				// editor and trailing icon center instead of stretching.
				return layout.Stack{Alignment: layout.W}.Layout(gtx, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							ed := material.Editor(chrome.Material, editor, hint)
							ed.TextSize = uikit.TextLabelMedium
							ed.Color = textColor
							ed.HintColor = chrome.Colors.OnSurfaceVariant
							ed.SelectionColor = chrome.Colors.PrimaryContainer
							return ed.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layoutSettingsIconButton(gtx, chrome, toggle, toggleIcon, unit.Dp(28), toggleDescription, enabled)
						}),
					)
				}))
			})
		})
	}))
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

type settingsActionVariant uint8

const (
	settingsActionSecondary settingsActionVariant = iota
	settingsActionPrimary
	settingsActionGhost
	settingsActionGhostAccent
	settingsActionDanger
	settingsActionDangerSolid
	settingsActionTonal
)

// layoutSettingsActionButton renders the compact modal action vocabulary.
// All variants share one height and corner radius so primary, secondary, and
// destructive actions align cleanly in the same row.
func layoutSettingsActionButton(gtx layout.Context, chrome Chrome, button *widget.Clickable, label string, enabled bool, heightDp unit.Dp, variant settingsActionVariant, action func()) layout.Dimensions {
	if enabled && action != nil && button.Clicked(gtx) {
		action()
		gtx.Execute(op.InvalidateCmd{})
	}
	if !enabled {
		gtx = gtx.Disabled()
	}
	if heightDp <= 0 {
		heightDp = 34
	}
	height := gtx.Dp(heightDp)
	background := color.NRGBA{}
	foreground := chrome.Colors.OnSurface
	borderColor := color.NRGBA{}
	borderWidth := 0
	padding := unit.Dp(10)
	switch variant {
	case settingsActionPrimary:
		background = chrome.Colors.Primary
		foreground = chrome.Colors.OnPrimary
		padding = 12
	case settingsActionGhost:
		foreground = chrome.Colors.OnSurfaceVariant
	case settingsActionGhostAccent:
		foreground = chrome.Colors.Primary
	case settingsActionDanger:
		foreground = chrome.Colors.OnErrorContainer
	case settingsActionDangerSolid:
		background = chrome.Colors.ErrorContainer
		foreground = chrome.Colors.OnErrorContainer
	case settingsActionTonal:
		background = uikit.InterpolateColor(chrome.Colors.SurfaceContainerHigh, chrome.Colors.SurfaceContainerHighest, 0.35)
		foreground = chrome.Colors.OnSurfaceVariant
	case settingsActionSecondary:
		background = chrome.Colors.SurfaceContainerLow
		foreground = chrome.Colors.OnSurface
		borderColor = chrome.Colors.OutlineVariant
		borderWidth = 1
	}
	if !enabled {
		background = color.NRGBA{}
		foreground = chrome.Colors.Outline
		if variant == settingsActionPrimary || variant == settingsActionDangerSolid || variant == settingsActionTonal {
			background = chrome.Colors.SurfaceContainerLow
		}
		if variant == settingsActionSecondary {
			borderColor = uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.65)
		}
	} else if button.Pressed() {
		switch variant {
		case settingsActionPrimary:
			background = uikit.InterpolateColor(background, chrome.Colors.OnSurface, 0.16)
		case settingsActionGhost, settingsActionGhostAccent:
			background = chrome.Colors.SurfaceContainerHighest
			foreground = chrome.Colors.OnSurface
		case settingsActionDanger:
			background = chrome.Colors.ErrorContainer
			foreground = chrome.Colors.OnErrorContainer
		case settingsActionTonal:
			background = uikit.InterpolateColor(chrome.Colors.SurfaceContainerHigh, chrome.Colors.SurfaceContainerHighest, 0.72)
			foreground = chrome.Colors.OnSurface
		default:
			background = uikit.Darken(background, 0.10)
		}
	} else if button.Hovered() {
		switch variant {
		case settingsActionPrimary:
			background = uikit.InterpolateColor(background, chrome.Colors.OnSurface, 0.10)
		case settingsActionGhost:
			background = chrome.Colors.SurfaceContainerHighest
			foreground = chrome.Colors.OnSurface
		case settingsActionGhostAccent:
			background = chrome.Colors.PrimaryContainer
			foreground = chrome.Colors.OnPrimaryContainer
		case settingsActionDanger:
			background = chrome.Colors.ErrorContainer
			foreground = chrome.Colors.OnErrorContainer
		case settingsActionDangerSolid:
			background = uikit.InterpolateColor(background, chrome.Colors.OnErrorContainer, 0.12)
		case settingsActionTonal:
			background = uikit.InterpolateColor(chrome.Colors.SurfaceContainerHigh, chrome.Colors.SurfaceContainerHighest, 0.72)
			foreground = chrome.Colors.OnSurface
		default:
			background = chrome.Colors.SurfaceContainerHighest
		}
	}
	semantic.Button.Add(gtx.Ops)
	semantic.EnabledOp(enabled).Add(gtx.Ops)
	semantic.DescriptionOp(label).Add(gtx.Ops)
	gtx.Constraints.Min.Y = height
	draw := func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Left: padding, Right: padding}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Stack{Alignment: layout.Center}.Layout(gtx, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, label, uikit.TextLabelMedium, font.SemiBold, foreground, 1)
			}))
		})
	}
	var dims layout.Dimensions
	surface := func(gtx layout.Context) layout.Dimensions {
		if borderWidth > 0 {
			return chrome.BorderSurface(gtx, uikit.ShapeMedium, background, borderColor, borderWidth, draw)
		}
		return chrome.RoundedSurface(gtx, uikit.ShapeMedium, background, draw)
	}
	if button != nil {
		dims = button.Layout(gtx, surface)
	} else {
		dims = surface(gtx)
	}
	if enabled && button != nil && gtx.Focused(button) {
		widget.Border{Color: chrome.Colors.Primary, CornerRadius: uikit.ShapeMedium, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: dims.Size}
		})
	}
	return dims
}

func layoutSettingsOutlineButton(gtx layout.Context, chrome Chrome, button *widget.Clickable, label string, enabled bool, action func()) layout.Dimensions {
	return layoutSettingsActionButton(gtx, chrome, button, label, enabled, 32, settingsActionSecondary, action)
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
	dims := button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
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
	if gtx.Focused(button) {
		widget.Border{Color: uikit.WithAlpha(chrome.Colors.Primary, 0.75), CornerRadius: uikit.ShapeSmall, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: dims.Size}
		})
	}
	return dims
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

// layoutSettingsScrollHint draws a quiet bottom-center chevron while a compact
// settings pane still has content below the fold.
func layoutSettingsScrollHint(gtx layout.Context, chrome Chrome, viewportW, viewportH int) {
	if chrome.ActionIcon == nil || viewportW <= 0 || viewportH <= 0 {
		return
	}
	size := gtx.Dp(26)
	hintGtx := gtx
	hintGtx.Constraints = layout.Exact(image.Pt(size, size))
	trans := op.Offset(image.Pt((viewportW-size)/2, viewportH-size-8)).Push(gtx.Ops)
	bg := uikit.InterpolateColor(chrome.Colors.SurfaceContainerHigh, chrome.Colors.SurfaceContainerHighest, 0.85)
	chrome.RoundedSurface(hintGtx, uikit.ShapeFull, bg, func(gtx layout.Context) layout.Dimensions {
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return chrome.ActionIcon(gtx, uikit.IconChevronDown, 12, chrome.Colors.OnSurfaceVariant)
		})
	})
	trans.Pop()
}
