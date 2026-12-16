//go:build desktop || desktop_gio

package shell

import (
	"fmt"
	"image"
	"image/color"
	"io"
	"strings"

	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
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
	displayCmd := strings.TrimSpace(request.Command)
	if displayCmd == "" {
		displayCmd = strings.TrimSpace(request.Detail)
	}
	borderColor := s.theme.Colors.OutlineVariant
	borderWidth := 1
	if isElevatedRisk {
		borderColor = s.theme.Colors.OnErrorContainer
		borderWidth = 2
	}
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutRequestCardHeader(gtx, uikit.KindBolt, "Permission required", request.Title, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						label := toolLabel
						if isElevatedRisk {
							label = "High risk · " + label
						}
						bg := s.theme.Colors.SurfaceContainerLow
						fg := s.theme.Colors.OnSurfaceVariant
						if isElevatedRisk {
							bg = s.theme.Colors.ErrorContainer
							fg = s.theme.Colors.OnErrorContainer
						}
						return s.roundedSurface(gtx, shapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 2, Bottom: 2, Left: 7, Right: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, label, textLabelSmall, font.SemiBold, fg, 1)
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if qTotal <= 1 {
							return layout.Dimensions{}
						}
						return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return s.layoutLabel(gtx, fmt.Sprintf("%d of %d", qIdx, qTotal), textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
						})
					}),
				)
			})
		}),
	}
	if displayCmd != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return s.roundedBorderSurface(gtx, shapeMedium, s.theme.Colors.SurfaceContainerLowest, s.theme.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 8, Bottom: 8, Left: 12, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return s.layoutMonoLabel(gtx, displayCmd, textLabelMedium, font.Normal, s.theme.Colors.OnSurface, 6)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if s.permissionCopyButtons[request.RequestID] == nil {
									s.permissionCopyButtons[request.RequestID] = new(widget.Clickable)
								}
								copyBtn := s.permissionCopyButtons[request.RequestID]
								return s.layoutIconActionButton(gtx, copyBtn, uikit.KindCopy, "Copy command", func() {
									gtx.Execute(clipboard.WriteCmd{
										Type: "application/text",
										Data: io.NopCloser(strings.NewReader(displayCmd)),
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
			if toggleBtn.Clicked(gtx) {
				s.permissionRawToggles[request.RequestID] = !s.permissionRawToggles[request.RequestID]
			}
			expanded := s.permissionRawToggles[request.RequestID]
			toggleLabel := "Show raw parameters (JSON)"
			chevron := uikit.KindChevronRight
			if expanded {
				toggleLabel = "Hide raw parameters (JSON)"
				chevron = uikit.KindChevronDown
			}
			return uikit.Inset{Top: 4, Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return material.Clickable(gtx, toggleBtn, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.LayoutActionIcon(gtx, chevron, 11, s.theme.Colors.OnSurfaceVariant)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutLabel(gtx, toggleLabel, textLabelSmall, font.Medium, s.theme.Colors.OnSurfaceVariant, 1)
									})
								}),
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !expanded {
							return layout.Dimensions{}
						}
						return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return s.roundedBorderSurface(gtx, shapeSmall, s.theme.Colors.SurfaceContainerLowest, s.theme.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 6, Bottom: 6, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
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
		options := make([]layout.FlexChild, 0, len(request.Options))
		for _, option := range request.Options {
			option := option
			btn := s.permissionButtons[request.RequestID][option.ID]
			options = append(options, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.layoutPermissionOptionRow(gtx, btn, request.RequestID, option)
			}))
		}
		return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, options...)
		})
	}))
	return s.roundedBorderSurface(gtx, shapeLarge, s.theme.Colors.SurfaceContainerHigh, borderColor, borderWidth, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 14, Bottom: 14, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
	})
}

func (s *Shell) layoutPermissionOptionRow(gtx layout.Context, button *widget.Clickable, requestID string, option desktopstate.PermissionOption) layout.Dimensions {
	if button == nil {
		return layout.Dimensions{}
	}
	optLower := strings.ToLower(option.ID + " " + option.Name)
	deny := strings.Contains(optLower, "reject") || strings.Contains(optLower, "deny")
	session := strings.Contains(optLower, "session") || strings.Contains(optLower, "always")
	primary := !deny && !session
	if button.Clicked(gtx) {
		s.bind.ResolvePermission(requestID, option.ID)
	}
	background := s.theme.Colors.SurfaceContainerLow
	foreground := s.theme.Colors.OnSurface
	border := s.theme.Colors.OutlineVariant
	icon := uikit.KindCheck
	hint := ""
	switch {
	case deny:
		background = s.theme.Colors.ErrorContainer
		foreground = s.theme.Colors.OnErrorContainer
		border = s.theme.Colors.ErrorContainer
		icon = uikit.KindClose
		hint = "Esc"
	case session:
		icon = uikit.KindStar
	case primary:
		background = s.theme.Colors.PrimaryContainer
		foreground = s.theme.Colors.OnPrimaryContainer
		border = s.theme.Colors.Primary
		hint = "Enter"
	}
	if button.Hovered() && !button.Pressed() {
		background = s.theme.Colors.SurfaceContainerHighest
	}
	if button.Pressed() {
		background = uikit.Darken(background, 0.12)
	}
	gtx.Constraints.Min.Y = gtx.Dp(38)
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp("Permission option " + option.Name).Add(gtx.Ops)
	return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = gtx.Dp(38)
			return s.roundedBorderSurface(gtx, shapeMedium, background, border, 1, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 8, Bottom: 8, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.LayoutActionIcon(gtx, icon, 14, foreground)
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, option.Name, textLabelMedium, font.SemiBold, foreground, 1)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if hint == "" {
								return layout.Dimensions{}
							}
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, hint, textLabelSmall, font.Medium, s.theme.Colors.OnSurfaceVariant, 1)
							})
						}),
					)
				})
			})
		})
	})
}

func (s *Shell) layoutQuestionRequestCard(gtx layout.Context, request desktopstate.QuestionRequest, qs *questionInteractionState) layout.Dimensions {
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutRequestCardHeader(gtx, uikit.KindInfo, "Question from Agent", "Choose an answer", nil)
		}),
	}
	for _, q := range request.Questions {
		q := q
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 12, Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return s.layoutLabel(gtx, q.Question, textBodyMedium, font.Medium, s.theme.Colors.OnSurface, 4)
			})
		}))
		if len(q.Options) > 0 {
			options := make([]layout.FlexChild, 0, len(q.Options))
			for optIdx, opt := range q.Options {
				optIdx, opt := optIdx, opt
				options = append(options, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					selected := qs.selectedOptions[opt]
					btn := qs.optionButtons[opt]
					return s.layoutQuestionOptionRow(gtx, btn, opt, optIdx+1, selected, q.Multiple, opt == q.Recommended)
				}))
			}
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, options...)
			}))
		}
	}
	children = append(children,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 10, Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return s.roundedBorderSurface(gtx, shapeMedium, s.theme.Colors.SurfaceContainerLowest, s.theme.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 8, Bottom: 8, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						ed := material.Editor(s.theme.Material, &qs.customAnswer, "Or type a custom answer…")
						ed.TextSize = textLabelMedium
						ed.Color = s.theme.Colors.OnSurface
						ed.HintColor = s.theme.Colors.OnSurfaceVariant
						return ed.Layout(gtx)
					})
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutButton(gtx, &qs.declineButton, "Decline (Esc)", true, func() {
						delete(s.questionStates, request.RequestID)
						if s.bind.ResolveQuestion != nil {
							s.bind.ResolveQuestion(request.RequestID, desktopstate.QuestionResponse{
								Status: "declined",
								Answer: "User declined to answer",
							})
						}
					})
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					hasAnswer := len(qs.selectedOptions) > 0 || strings.TrimSpace(qs.customAnswer.Text()) != ""
					return s.layoutPrimaryButton(gtx, &qs.submitButton, "Submit (Enter)", hasAnswer, func() {
						var selected []string
						for opt, sel := range qs.selectedOptions {
							if sel {
								selected = append(selected, opt)
							}
						}
						custom := strings.TrimSpace(qs.customAnswer.Text())
						answer := strings.Join(selected, ", ")
						if custom != "" {
							if answer != "" {
								answer += "\n" + custom
							} else {
								answer = custom
							}
						}
						delete(s.questionStates, request.RequestID)
						if s.bind.ResolveQuestion != nil {
							s.bind.ResolveQuestion(request.RequestID, desktopstate.QuestionResponse{
								Status:          "answered",
								Answer:          answer,
								SelectedOptions: selected,
							})
						}
					})
				}),
			)
		}),
	)
	return s.roundedBorderSurface(gtx, shapeLarge, s.theme.Colors.SurfaceContainerHigh, s.theme.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 14, Bottom: 14, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
	})
}

func (s *Shell) layoutQuestionOptionRow(gtx layout.Context, button *widget.Clickable, option string, number int, selected, multiple, recommended bool) layout.Dimensions {
	background := s.theme.Colors.SurfaceContainerLow
	foreground := s.theme.Colors.OnSurface
	border := s.theme.Colors.OutlineVariant
	if selected {
		background = s.theme.Colors.PrimaryContainer
		foreground = s.theme.Colors.OnPrimaryContainer
		border = s.theme.Colors.Primary
	}
	gtx.Constraints.Min.Y = gtx.Dp(38)
	return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return material.Clickable(gtx, button, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = gtx.Dp(38)
			return s.roundedBorderSurface(gtx, shapeMedium, background, border, 1, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 8, Bottom: 8, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return s.layoutSelectionIndicator(gtx, selected, multiple)
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, option, textLabelMedium, font.Medium, foreground, 2)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if recommended {
								return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return s.roundedSurface(gtx, shapeSmall, s.theme.Colors.SurfaceContainerHigh, func(gtx layout.Context) layout.Dimensions {
										return uikit.Inset{Top: 2, Bottom: 2, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
												layout.Rigid(func(gtx layout.Context) layout.Dimensions {
													return uikit.LayoutActionIcon(gtx, uikit.KindStar, 11, s.theme.Colors.Primary)
												}),
												layout.Rigid(func(gtx layout.Context) layout.Dimensions {
													return uikit.Inset{Left: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
														return s.layoutLabel(gtx, "Recommended", textLabelSmall, font.SemiBold, s.theme.Colors.OnSurfaceVariant, 1)
													})
												}),
											)
										})
									})
								})
							}
							return layout.Dimensions{}
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, fmt.Sprintf("[%d]", number), textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
							})
						}),
					)
				})
			})
		})
	})
}

func (s *Shell) layoutSelectionIndicator(gtx layout.Context, selected, multiple bool) layout.Dimensions {
	size := gtx.Dp(16)
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	radius := size / 2
	if multiple {
		radius = gtx.Dp(3)
	}
	borderColor := s.theme.Colors.Outline
	fillColor := s.theme.Colors.SurfaceContainerLowest
	if selected {
		borderColor = s.theme.Colors.Primary
		fillColor = s.theme.Colors.Primary
	}
	roundRect := func(r image.Rectangle, rad int) clip.RRect {
		return clip.RRect{Rect: r, NW: rad, NE: rad, SE: rad, SW: rad}
	}
	paint.FillShape(gtx.Ops, borderColor, roundRect(image.Rect(0, 0, size, size), radius).Op(gtx.Ops))
	if !selected {
		inner := max(0, radius-1)
		paint.FillShape(gtx.Ops, fillColor, roundRect(image.Rect(1, 1, size-1, size-1), inner).Op(gtx.Ops))
		return layout.Dimensions{Size: image.Pt(size, size)}
	}
	if multiple {
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return uikit.LayoutActionIcon(gtx, uikit.KindCheck, 10, s.theme.Colors.OnPrimary)
		})
	}
	inner := size / 2
	off := (size - inner) / 2
	paint.FillShape(gtx.Ops, s.theme.Colors.OnPrimary, roundRect(image.Rect(off, off, off+inner, off+inner), inner/2).Op(gtx.Ops))
	return layout.Dimensions{Size: image.Pt(size, size)}
}
