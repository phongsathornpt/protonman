//go:build desktop || desktop_gio

package shell

import (
	"fmt"
	"image"
	"image/color"
	"io"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func (s *Shell) layoutMonoLabel(gtx layout.Context, value string, size unit.Sp, weight font.Weight, color color.NRGBA, maxLines int) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	paint.ColorOp{Color: color}.Add(gtx.Ops)
	return widget.Label{MaxLines: maxLines}.Layout(gtx, s.theme.Material.Shaper, s.theme.MonoFont(weight), size, value, macro.Stop())
}

func (s *Shell) layoutRequestCardHeader(gtx layout.Context, icon uikit.IconKind, kindLabel, title string, trailing func(layout.Context) layout.Dimensions) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			size := gtx.Dp(28)
			gtx.Constraints.Min = image.Pt(size, size)
			gtx.Constraints.Max = image.Pt(size, size)
			return s.roundedSurface(gtx, shapeSmall, s.theme.Colors.PrimaryContainer, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min = image.Pt(size, size)
				gtx.Constraints.Max = image.Pt(size, size)
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return uikit.LayoutActionIcon(gtx, icon, 14, s.theme.Colors.OnPrimaryContainer)
				})
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return s.layoutLabel(gtx, kindLabel, textLabelSmall, font.Medium, s.theme.Colors.OnSurfaceVariant, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return s.layoutLabel(gtx, title, textTitleSmall, font.SemiBold, s.theme.Colors.OnSurface, 1)
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if trailing == nil {
				return layout.Dimensions{}
			}
			return trailing(gtx)
		}),
	)
}

func centerFixedHeight(gtx layout.Context, height int, content layout.Widget) layout.Dimensions {
	// Fixed-height rows pass their minimum height down through constraints;
	// labels then grow to that height but paint their glyph at the top. Center
	// natural-height content explicitly instead so icons, labels, and keycaps
	// share one optical center.
	gtx.Constraints.Min.Y = 0
	macro := op.Record(gtx.Ops)
	dims := content(gtx)
	call := macro.Stop()
	offset := max(0, (height-dims.Size.Y)/2)
	trans := op.Offset(image.Pt(0, offset)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	trans.Pop()
	dims.Size.Y = max(dims.Size.Y, height)
	return dims
}

func (s *Shell) layoutPermissionMetaChip(gtx layout.Context, label string, bg, fg color.NRGBA) layout.Dimensions {
	return s.roundedSurface(gtx, shapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 2, Bottom: 2, Left: 7, Right: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return s.layoutLabel(gtx, label, textLabelSmall, font.Medium, fg, 1)
		})
	})
}

func (s *Shell) layoutPermissionKeycap(gtx layout.Context, label string, bg, fg color.NRGBA) layout.Dimensions {
	return s.roundedSurface(gtx, shapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 2, Bottom: 2, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return s.layoutLabel(gtx, label, textLabelSmall, font.Medium, fg, 1)
		})
	})
}

type permissionOptionKind uint8

const (
	permissionOptionAllowOnce permissionOptionKind = iota
	permissionOptionAllowSession
	permissionOptionAllowAlways
	permissionOptionDeny
)

func classifyPermissionOption(option desktopstate.PermissionOption) permissionOptionKind {
	optLower := strings.ToLower(option.ID + " " + option.Name + " " + option.Kind)
	switch {
	case strings.Contains(optLower, "reject"), strings.Contains(optLower, "deny"):
		return permissionOptionDeny
	case strings.Contains(optLower, "session"):
		return permissionOptionAllowSession
	case strings.Contains(optLower, "always"), strings.Contains(optLower, "project"), strings.Contains(optLower, "global"):
		return permissionOptionAllowAlways
	default:
		return permissionOptionAllowOnce
	}
}

// orderedPermissionOptions keeps the compact action bar predictable: secondary
// and destructive choices sit on the left, while the primary allow action is
// anchored at the right edge like Antigravity's approval controls.
func orderedPermissionOptions(options []desktopstate.PermissionOption) []desktopstate.PermissionOption {
	var deny, session, always, once []desktopstate.PermissionOption
	for _, option := range options {
		switch classifyPermissionOption(option) {
		case permissionOptionDeny:
			deny = append(deny, option)
		case permissionOptionAllowSession:
			session = append(session, option)
		case permissionOptionAllowAlways:
			always = append(always, option)
		default:
			once = append(once, option)
		}
	}
	ordered := make([]desktopstate.PermissionOption, 0, len(options))
	ordered = append(ordered, deny...)
	ordered = append(ordered, session...)
	ordered = append(ordered, always...)
	ordered = append(ordered, once...)
	return ordered
}

func (s *Shell) layoutPermissionRequestCard(gtx layout.Context, state desktopstate.State, request desktopstate.PermissionRequest) layout.Dimensions {
	qIdx := 1
	qTotal := 0
	for _, p := range state.PermissionInbox {
		if p.SessionID == request.SessionID {
			qTotal++
			if p.RequestID == request.RequestID {
				qIdx = qTotal
			}
		}
	}
	isElevatedRisk := request.Risk == "destructive" || strings.Contains(strings.ToLower(request.Risk), "destructive") || strings.Contains(strings.ToLower(request.Risk), "high")
	toolLabel := strings.TrimSpace(request.ToolName)
	if toolLabel == "" {
		toolLabel = "Tool"
	}
	title := strings.TrimSpace(request.Title)
	if title == "" {
		title = "Tool permission"
	}
	displayCmd := strings.TrimSpace(request.Command)
	if displayCmd == "" {
		displayCmd = strings.TrimSpace(request.Detail)
	}
	borderColor := uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.72)
	borderWidth := 1
	if isElevatedRisk {
		borderColor = s.theme.Colors.OnErrorContainer
		borderWidth = 2
	}
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutRequestCardHeader(gtx, uikit.KindBolt, "Permission required", title, func(gtx layout.Context) layout.Dimensions {
				chips := make([]layout.FlexChild, 0, 3)
				if isElevatedRisk {
					chips = append(chips, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return s.layoutPermissionMetaChip(gtx, "High risk", s.theme.Colors.ErrorContainer, s.theme.Colors.OnErrorContainer)
					}))
				}
				if toolLabel != "" && !strings.Contains(strings.ToLower(title), strings.ToLower(toolLabel)) {
					chips = append(chips, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return s.layoutPermissionMetaChip(gtx, toolLabel, s.theme.Colors.SurfaceContainerLow, s.theme.Colors.OnSurfaceVariant)
					}))
				}
				if qTotal > 1 {
					chips = append(chips, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return s.layoutPermissionMetaChip(gtx, fmt.Sprintf("%d of %d", qIdx, qTotal), s.theme.Colors.SurfaceContainerLow, s.theme.Colors.OnSurfaceVariant)
					}))
				}
				if len(chips) == 0 {
					return layout.Dimensions{}
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(6)}.Layout(gtx, chips...)
			})
		}),
	}
	if displayCmd != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return s.roundedBorderSurface(gtx, shapeMedium, s.theme.Colors.SurfaceContainerLowest, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.72), 1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 10, Bottom: 10, Left: 14, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return s.layoutMonoLabel(gtx, displayCmd, textLabelMedium, font.Normal, s.theme.Colors.OnSurface, 8)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if s.permissionCopyButtons[request.RequestID] == nil {
									s.permissionCopyButtons[request.RequestID] = new(widget.Clickable)
								}
								copyBtn := s.permissionCopyButtons[request.RequestID]
								copiedAt := s.permissionCopiedAt[request.RequestID]
								copied := !copiedAt.IsZero() && gtx.Now.Sub(copiedAt) >= 0 && gtx.Now.Sub(copiedAt) < 1500*time.Millisecond
								if !copiedAt.IsZero() && !copied {
									delete(s.permissionCopiedAt, request.RequestID)
								}
								if copied {
									gtx.Execute(op.InvalidateCmd{At: copiedAt.Add(1500 * time.Millisecond)})
								}
								icon := uikit.KindCopy
								tooltip := "Copy command"
								if copied {
									icon = uikit.KindCheck
									tooltip = "Copied"
								}
								return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return s.layoutIconActionButton(gtx, copyBtn, icon, tooltip, func() {
										gtx.Execute(clipboard.WriteCmd{
											Type: "application/text",
											Data: io.NopCloser(strings.NewReader(displayCmd)),
										})
										if s.permissionCopiedAt == nil {
											s.permissionCopiedAt = make(map[string]time.Time)
										}
										s.permissionCopiedAt[request.RequestID] = gtx.Now
									})
								})
							}),
						)
					})
				})
			})
		}))
	}
	if strings.TrimSpace(request.RawJSON) != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if s.permissionRawClickable[request.RequestID] == nil {
				s.permissionRawClickable[request.RequestID] = new(widget.Clickable)
			}
			toggleBtn := s.permissionRawClickable[request.RequestID]
			expanded := s.permissionRawToggles[request.RequestID]
			if toggleBtn.Clicked(gtx) {
				expanded = !expanded
				s.permissionRawToggles[request.RequestID] = expanded
				gtx.Execute(op.InvalidateCmd{})
			}
			toggleLabel := "Show raw parameters (JSON)"
			chevron := uikit.KindChevronRight
			if expanded {
				toggleLabel = "Hide raw parameters (JSON)"
				chevron = uikit.KindChevronDown
			}
			return uikit.Inset{Top: 6, Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						hoverBG := color.NRGBA{}
						if toggleBtn.Hovered() {
							hoverBG = s.theme.Colors.SurfaceContainerLow
						}
						return material.Clickable(gtx, toggleBtn, func(gtx layout.Context) layout.Dimensions {
							return s.roundedSurface(gtx, shapeSmall, hoverBG, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 4, Bottom: 4, Left: 6, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return uikit.LayoutActionIcon(gtx, chevron, 11, s.theme.Colors.OnSurfaceVariant)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return s.layoutLabel(gtx, toggleLabel, textLabelSmall, font.Medium, s.theme.Colors.OnSurfaceVariant, 1)
											})
										}),
									)
								})
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !expanded {
							return layout.Dimensions{}
						}
						return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return s.roundedBorderSurface(gtx, shapeSmall, s.theme.Colors.SurfaceContainerLowest, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.72), 1, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 8, Bottom: 8, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return s.layoutMonoLabel(gtx, request.RawJSON, textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 16)
								})
							})
						})
					}),
				)
			})
		}))
	}
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		ordered := orderedPermissionOptions(request.Options)
		if len(ordered) == 0 {
			return layout.Dimensions{}
		}
		// Keep the action strip compact and right-aligned; split into rows of
		// three when a provider advertises more than the common three options.
		const optionsPerRow = 3
		rows := make([][]desktopstate.PermissionOption, 0, (len(ordered)+optionsPerRow-1)/optionsPerRow)
		for i := 0; i < len(ordered); i += optionsPerRow {
			end := min(i+optionsPerRow, len(ordered))
			rows = append(rows, ordered[i:end])
		}
		return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			rowWidgets := make([]layout.FlexChild, 0, len(rows))
			for _, rowOptions := range rows {
				rowOptions := rowOptions
				rowWidgets = append(rowWidgets, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					buttons := make([]layout.FlexChild, 0, len(rowOptions))
					for _, option := range rowOptions {
						option := option
						btn := s.permissionButtons[request.RequestID][option.ID]
						buttons = append(buttons, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return s.layoutPermissionActionButton(gtx, btn, request.RequestID, option)
						}))
					}
					if gtx.Constraints.Max.X > 0 {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
					}
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceEnd, Gap: gtx.Dp(8)}.Layout(gtx, buttons...)
				}))
			}
			return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(8)}.Layout(gtx, rowWidgets...)
		})
	}))
	return s.roundedBorderSurface(gtx, shapeExtraLarge, s.theme.Colors.SurfaceContainerHigh, borderColor, borderWidth, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 14, Bottom: 14, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
	})
}

func (s *Shell) layoutPermissionActionButton(gtx layout.Context, button *widget.Clickable, requestID string, option desktopstate.PermissionOption) layout.Dimensions {
	if button == nil {
		return layout.Dimensions{}
	}
	kind := classifyPermissionOption(option)
	if button.Clicked(gtx) {
		s.bind.ResolvePermission(requestID, option.ID)
		gtx.Execute(op.InvalidateCmd{})
	}
	base := s.theme.Colors.SurfaceContainerLow
	background := base
	border := uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.9)
	foreground := s.theme.Colors.OnSurface
	iconColor := s.theme.Colors.OnSurfaceVariant
	icon := uikit.KindCheck
	weight := font.Medium
	hint := ""
	keycapBG := s.theme.Colors.SurfaceContainerHigh
	keycapFG := s.theme.Colors.OnSurfaceVariant
	switch kind {
	case permissionOptionDeny:
		background = uikit.InterpolateColor(base, s.theme.Colors.ErrorContainer, 0.20)
		border = uikit.WithAlpha(s.theme.Colors.OnErrorContainer, 0.30)
		foreground = s.theme.Colors.OnErrorContainer
		iconColor = s.theme.Colors.OnErrorContainer
		icon = uikit.KindClose
		hint = "Esc"
		keycapBG = uikit.InterpolateColor(s.theme.Colors.SurfaceContainerHigh, s.theme.Colors.ErrorContainer, 0.35)
		keycapFG = s.theme.Colors.OnErrorContainer
	case permissionOptionAllowSession:
		icon = uikit.KindStar
		iconColor = s.theme.Colors.Primary
	case permissionOptionAllowAlways:
		icon = uikit.KindStar
		iconColor = s.theme.Colors.Primary
	default:
		background = s.theme.Colors.Primary
		border = s.theme.Colors.Primary
		foreground = s.theme.Colors.OnPrimary
		iconColor = s.theme.Colors.OnPrimary
		icon = uikit.KindCheck
		weight = font.SemiBold
		hint = "Enter"
		keycapBG = uikit.WithAlpha(s.theme.Colors.OnPrimary, 0.18)
		keycapFG = s.theme.Colors.OnPrimary
	}
	if button.Hovered() && !button.Pressed() {
		switch kind {
		case permissionOptionDeny:
			background = uikit.InterpolateColor(base, s.theme.Colors.ErrorContainer, 0.36)
			border = uikit.WithAlpha(s.theme.Colors.OnErrorContainer, 0.46)
		case permissionOptionAllowSession, permissionOptionAllowAlways:
			background = s.theme.Colors.SurfaceContainerHighest
		default:
			background = uikit.InterpolateColor(s.theme.Colors.Primary, s.theme.Colors.OnSurface, 0.12)
			border = background
		}
	}
	if button.Pressed() {
		background = uikit.Darken(background, 0.12)
		if kind == permissionOptionAllowOnce {
			border = background
		}
	}
	gtx.Constraints.Min.Y = gtx.Dp(32)
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp("Permission option " + option.Name).Add(gtx.Ops)
	dims := button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = gtx.Dp(32)
		return s.roundedBorderSurface(gtx, shapeMedium, background, border, 1, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 7, Bottom: 7, Left: 11, Right: 11}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return centerFixedHeight(gtx, gtx.Dp(18), func(gtx layout.Context) layout.Dimensions {
					items := []layout.FlexChild{
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.LayoutActionIcon(gtx, icon, 14, iconColor)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if gtx.Constraints.Max.X > gtx.Dp(240) {
								gtx.Constraints.Max.X = gtx.Dp(240)
							}
							return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, option.Name, textLabelSmall, weight, foreground, 1)
							})
						}),
					}
					if hint != "" {
						items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutPermissionKeycap(gtx, hint, keycapBG, keycapFG)
							})
						}))
					}
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, items...)
				})
			})
		})
	})
	if gtx.Focused(button) {
		widget.Border{Color: uikit.WithAlpha(s.theme.Colors.Secondary, 0.65), CornerRadius: shapeMedium, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: dims.Size}
		})
	}
	return dims
}

func (s *Shell) layoutQuestionRequestCard(gtx layout.Context, request desktopstate.QuestionRequest, qs *questionInteractionState) layout.Dimensions {
	if len(request.Questions) == 0 || len(qs.items) == 0 {
		return layout.Dimensions{}
	}
	qs.clampActive(len(request.Questions))
	index := qs.activeQuestion
	question := request.Questions[index]
	item := &qs.items[index]
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutQuestionHeader(gtx, request, qs, index)
		}),
	}
	if !qs.collapsed {
		ordered := orderedQuestionOptions(question)
		options := make([]layout.FlexChild, 0, len(ordered)+1)
		for optIdx, opt := range ordered {
			optIdx, opt := optIdx, opt
			options = append(options, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				btn := item.optionButtons[opt]
				return s.layoutQuestionOptionRow(gtx, btn, opt, optIdx+1, item.selectedOptions[opt], question.Multiple, opt == question.Recommended)
			}))
		}
		options = append(options, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutQuestionOtherRow(gtx, item, len(ordered)+1)
		}))
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, options...)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutQuestionFooter(gtx, request, qs, index)
				})
			}),
		)
	}
	inset := uikit.Inset{Top: 14, Bottom: 12, Left: 16, Right: 12}
	if qs.collapsed {
		inset = uikit.Inset{Top: 12, Bottom: 12, Left: 16, Right: 12}
	}
	return s.roundedBorderSurface(gtx, shapeExtraLarge, s.theme.Colors.SurfaceContainerHigh, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.72), 1, func(gtx layout.Context) layout.Dimensions {
		return inset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
	})
}

func (s *Shell) layoutQuestionHeader(gtx layout.Context, request desktopstate.QuestionRequest, qs *questionInteractionState, index int) layout.Dimensions {
	question := request.Questions[index]
	titleLines := 4
	if qs.collapsed {
		titleLines = 1
	}
	textChildren := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutLabel(gtx, question.Question, textBodyLarge, font.Medium, s.theme.Colors.OnSurface, titleLines)
		}),
	}
	if question.Multiple && !qs.collapsed {
		textChildren = append(textChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return s.layoutLabel(gtx, "Select all that apply", textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
			})
		}))
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return s.layoutQuestionAgentIcon(gtx)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, textChildren...)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			icon := uikit.KindChevronDown
			tooltip := "Collapse question"
			if qs.collapsed {
				icon = uikit.KindChevronRight
				tooltip = "Expand question"
			}
			return s.layoutIconActionButton(gtx, &qs.collapseButton, icon, tooltip, func() {
				qs.collapsed = !qs.collapsed
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutIconActionButton(gtx, &qs.closeButton, uikit.KindClose, "Cancel questionnaire", func() {
				s.declineQuestion(request)
			})
		}),
	)
}

func (s *Shell) layoutQuestionAgentIcon(gtx layout.Context) layout.Dimensions {
	size := gtx.Dp(18)
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	return layout.Stack{Alignment: layout.NW}.Layout(gtx,
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			off := op.Offset(image.Pt(0, gtx.Dp(2))).Push(gtx.Ops)
			defer off.Pop()
			return uikit.LayoutActionIcon(gtx, uikit.KindQuestion, 16, s.theme.Colors.OnSurfaceVariant)
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			dotSize := gtx.Dp(5)
			dotGtx := gtx
			dotGtx.Constraints.Min = image.Pt(dotSize, dotSize)
			dotGtx.Constraints.Max = image.Pt(dotSize, dotSize)
			off := op.Offset(image.Pt(gtx.Dp(12), 0)).Push(gtx.Ops)
			defer off.Pop()
			return s.roundedSurface(dotGtx, shapeFull, s.theme.Colors.Primary, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(dotSize, dotSize)}
			})
		}),
	)
}

func (s *Shell) layoutQuestionProgress(gtx layout.Context, qs *questionInteractionState, questions []desktopstate.QuestionItemState) layout.Dimensions {
	count := len(questions)
	if count < 2 {
		return layout.Dimensions{}
	}
	height := gtx.Dp(4)
	segmentDp := 18
	if count > 5 {
		segmentDp = max(6, 96/count)
	}
	gapDp := 4
	children := make([]layout.FlexChild, 0, count*2-1)
	for i := range questions {
		i := i
		if i > 0 {
			gap := gtx.Dp(unit.Dp(gapDp))
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(gap, height)}
			}))
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			width := gtx.Dp(unit.Dp(segmentDp))
			gtx.Constraints.Min = image.Pt(width, height)
			gtx.Constraints.Max = image.Pt(width, height)
			segmentColor := uikit.WithAlpha(s.theme.Colors.OnSurfaceVariant, 0.4)
			if i == qs.activeQuestion {
				segmentColor = s.theme.Colors.Primary
			} else if qs.itemAnswered(i, questions[i]) {
				segmentColor = uikit.WithAlpha(s.theme.Colors.Primary, 0.55)
			}
			return s.roundedSurface(gtx, shapeFull, segmentColor, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(width, height)}
			})
		}))
	}
	semantic.DescriptionOp(fmt.Sprintf("Question %d of %d", qs.activeQuestion+1, count)).Add(gtx.Ops)
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
}

func (s *Shell) layoutQuestionFooter(gtx layout.Context, request desktopstate.QuestionRequest, qs *questionInteractionState, index int) layout.Dimensions {
	multi := len(request.Questions) > 1
	children := make([]layout.FlexChild, 0, 6)
	if multi {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutQuestionProgress(gtx, qs, request.Questions)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return s.layoutLabel(gtx, fmt.Sprintf("Question %d of %d", index+1, len(request.Questions)), textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
					})
				}),
			)
		}))
	}
	children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		return layout.Spacer{}.Layout(gtx)
	}))
	if multi && index > 0 {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutQuestionTextAction(gtx, &qs.backButton, "Back", true, qs.previous)
		}))
	}
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return s.layoutQuestionTextAction(gtx, &qs.skipButton, "Skip", true, func() {
			s.declineQuestion(request)
		})
	}))
	if multi && index < len(request.Questions)-1 {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return s.layoutQuestionPrimaryAction(gtx, &qs.nextButton, "Next", qs.itemAnswered(index, request.Questions[index]), func() {
					qs.next(len(request.Questions))
				})
			})
		}))
	} else {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return s.layoutQuestionPrimaryAction(gtx, &qs.submitButton, "Submit", qs.allAnswered(request.Questions), func() {
					s.submitQuestion(request, qs)
				})
			})
		}))
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
}

func (s *Shell) layoutQuestionTextAction(gtx layout.Context, button *widget.Clickable, label string, enabled bool, action func()) layout.Dimensions {
	if enabled && action != nil && button.Clicked(gtx) {
		action()
		gtx.Execute(op.InvalidateCmd{})
	}
	if !enabled {
		gtx = gtx.Disabled()
	}
	height := gtx.Dp(36)
	background := color.NRGBA{}
	foreground := s.theme.Colors.OnSurfaceVariant
	if !enabled {
		foreground = s.theme.Colors.Outline
	} else if button.Pressed() {
		background = s.theme.Colors.SurfaceContainerHighest
		foreground = s.theme.Colors.OnSurface
	} else if button.Hovered() {
		background = s.theme.Colors.SurfaceContainerHigh
		foreground = s.theme.Colors.OnSurface
	}
	semantic.Button.Add(gtx.Ops)
	semantic.EnabledOp(enabled).Add(gtx.Ops)
	semantic.DescriptionOp(label).Add(gtx.Ops)
	return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		return s.roundedSurface(gtx, shapeMedium, background, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 8, Bottom: 8, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Stack{Alignment: layout.Center}.Layout(gtx, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					return s.layoutLabel(gtx, label, textLabelMedium, font.Medium, foreground, 1)
				}))
			})
		})
	})
}

func (s *Shell) layoutQuestionPrimaryAction(gtx layout.Context, button *widget.Clickable, label string, enabled bool, action func()) layout.Dimensions {
	if enabled && action != nil && button.Clicked(gtx) {
		action()
		gtx.Execute(op.InvalidateCmd{})
	}
	if !enabled {
		gtx = gtx.Disabled()
	}
	height := gtx.Dp(36)
	background := s.theme.Colors.Primary
	foreground := s.theme.Colors.OnPrimary
	if !enabled {
		background = s.theme.Colors.SurfaceContainerHigh
		foreground = s.theme.Colors.Outline
	} else if button.Pressed() {
		background = uikit.Darken(background, 0.12)
	} else if button.Hovered() {
		background = uikit.InterpolateColor(background, s.theme.Colors.OnSurface, 0.10)
	}
	semantic.Button.Add(gtx.Ops)
	semantic.EnabledOp(enabled).Add(gtx.Ops)
	semantic.DescriptionOp(label).Add(gtx.Ops)
	dims := button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		return s.roundedSurface(gtx, shapeFull, background, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 8, Bottom: 8, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Stack{Alignment: layout.Center}.Layout(gtx, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					return s.layoutLabel(gtx, label, textLabelMedium, font.SemiBold, foreground, 1)
				}))
			})
		})
	})
	if enabled && gtx.Focused(button) {
		widget.Border{Color: uikit.WithAlpha(s.theme.Colors.Primary, 0.75), CornerRadius: shapeFull, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: dims.Size}
		})
	}
	return dims
}

func (s *Shell) layoutQuestionOptionRow(gtx layout.Context, button *widget.Clickable, option string, number int, selected, multiple, recommended bool) layout.Dimensions {
	if button == nil {
		return layout.Dimensions{}
	}
	background := color.NRGBA{}
	if selected {
		background = uikit.InterpolateColor(s.theme.Colors.SurfaceContainerHigh, s.theme.Colors.PrimaryContainer, 0.28)
	}
	if button.Hovered() && !button.Pressed() {
		if selected {
			background = uikit.InterpolateColor(s.theme.Colors.SurfaceContainerHigh, s.theme.Colors.PrimaryContainer, 0.38)
		} else {
			background = s.theme.Colors.SurfaceContainerHigh
		}
	} else if button.Pressed() {
		if selected {
			background = uikit.Darken(background, 0.08)
		} else {
			background = s.theme.Colors.SurfaceContainerHighest
		}
	}
	label := option
	if recommended {
		label = "(Recommended) " + option
	}
	weight := font.Normal
	if selected {
		weight = font.Medium
	}
	return s.roundedSurface(gtx, shapeMedium, background, func(gtx layout.Context) layout.Dimensions {
		return material.Clickable(gtx, button, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = gtx.Dp(44)
			semantic.SelectedOp(selected).Add(gtx.Ops)
			semantic.DescriptionOp(label).Add(gtx.Ops)
			return uikit.Inset{Top: 6, Bottom: 6, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return s.layoutQuestionKeycap(gtx, number, selected)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return s.layoutLabel(gtx, label, textLabelLarge, weight, s.theme.Colors.OnSurface, 3)
						})
					}),
				)
			})
		})
	})
}

func (s *Shell) layoutQuestionOtherRow(gtx layout.Context, item *questionItemInteractionState, number int) layout.Dimensions {
	focused := gtx.Focused(&item.customAnswer)
	active := focused || strings.TrimSpace(item.customAnswer.Text()) != ""
	background := color.NRGBA{}
	if active {
		background = uikit.InterpolateColor(s.theme.Colors.SurfaceContainerHigh, s.theme.Colors.PrimaryContainer, 0.16)
	}
	return s.roundedSurface(gtx, shapeMedium, background, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 6, Bottom: 6, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = gtx.Dp(32)
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutQuestionKeycap(gtx, number, active)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						ed := material.Editor(s.theme.Material, &item.customAnswer, "Other (write your answer)")
						ed.TextSize = textLabelLarge
						ed.Color = s.theme.Colors.OnSurface
						ed.HintColor = s.theme.Colors.OnSurfaceVariant
						ed.SelectionColor = s.theme.Colors.PrimaryContainer
						return ed.Layout(gtx)
					})
				}),
			)
		})
	})
}

func (s *Shell) layoutQuestionKeycap(gtx layout.Context, number int, selected bool) layout.Dimensions {
	size := gtx.Dp(22)
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	background := s.theme.Colors.SurfaceContainerHighest
	foreground := s.theme.Colors.OnSurfaceVariant
	if selected {
		background = s.theme.Colors.Primary
		foreground = s.theme.Colors.OnPrimary
	}
	return s.roundedSurface(gtx, shapeSmall, background, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(size, size)
		gtx.Constraints.Max = image.Pt(size, size)
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return s.layoutLabel(gtx, fmt.Sprintf("%d", number), textLabelSmall, font.Medium, foreground, 1)
		})
	})
}
