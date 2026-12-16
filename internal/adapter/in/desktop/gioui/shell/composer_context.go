//go:build desktop || desktop_gio

package shell

import (
	"fmt"
	"image"
	"strings"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

const (
	skillPopoverRowHeight = 34
	skillPopoverMaxHeight = 204
)

func (s *Shell) skillToggleButton(name string) *widget.Clickable {
	if s.skillToggleButtons == nil {
		s.skillToggleButtons = make(map[string]*widget.Clickable)
	}
	button := s.skillToggleButtons[name]
	if button == nil {
		pruneButtonMap(s.skillToggleButtons)
		button = new(widget.Clickable)
		s.skillToggleButtons[name] = button
	}
	return button
}

func (s *Shell) toggleSkillPopover(session desktopstate.SessionState, enabled bool, gtx layout.Context) {
	if !enabled {
		return
	}
	if s.skillPopoverVisible {
		s.closePopovers()
		gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
		return
	}
	wasAtTail := !s.conversationUI.Timeline().Position.BeforeEnd
	s.closePopovers()
	if wasAtTail {
		s.tailFollowBeforeOverlay = true
	}
	s.skillPopoverVisible = true
	s.mentionActive = false
	s.mentionDismissed = false
	s.mentionItems = nil
	if s.bind.RefreshRuntime != nil {
		s.bind.RefreshRuntime()
	}
	gtx.Execute(op.InvalidateCmd{})
}

func (s *Shell) layoutComposerAgentChipRow(gtx layout.Context, enabled bool) layout.Dimensions {
	text := s.composerText()
	return s.layoutComposerAgentChipRowMentions(gtx, enabled, text, s.composerMentions())
}

func (s *Shell) layoutComposerAgentChipRowMentions(gtx layout.Context, enabled bool, text string, mentions []controller.AgentMention) layout.Dimensions {
	if len(mentions) == 0 {
		return layout.Dimensions{}
	}
	chips := s.layoutComposerAgentChips(gtx, enabled, text, mentions)
	if len(chips) == 0 {
		return layout.Dimensions{}
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, chips...)
}

func (s *Shell) layoutComposerAgentChips(gtx layout.Context, enabled bool, text string, mentions []controller.AgentMention) []layout.FlexChild {
	seen := make(map[string]bool, len(mentions))
	var profiles []string
	for _, mention := range mentions {
		if seen[mention.Profile] {
			continue
		}
		seen[mention.Profile] = true
		profiles = append(profiles, mention.Profile)
		if len(profiles) == len(s.agentChipButtons) {
			break
		}
	}
	chips := make([]layout.FlexChild, 0, len(profiles))
	for index, profile := range profiles {
		index, profile := index, profile
		chips = append(chips, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			button := &s.agentChipButtons[index]
			if enabled && button.Clicked(gtx) {
				selStart, _ := s.conversationUI.Editor().Selection()
				newText, caret := controller.RemoveAgentMentionsWithCaret(text, profile, selStart)
				s.setComposerText(newText)
				runes := len([]rune(newText))
				if caret > runes {
					caret = runes
				}
				if caret < 0 {
					caret = 0
				}
				s.conversationUI.Editor().SetCaret(caret, caret)
				s.mentionStateDirty = true
				s.refreshMentionState(s.activeWorkspace)
				gtx.Execute(op.InvalidateCmd{})
			}
			return s.layoutComposerAgentChip(gtx, button, profile, enabled)
		}))
	}
	return chips
}

func (s *Shell) layoutComposerAgentChip(gtx layout.Context, button *widget.Clickable, profile string, enabled bool) layout.Dimensions {
	badge := agentProfileBadge(profile)
	bg := s.theme.Colors.SecondaryContainer
	fg := s.theme.Colors.OnSecondaryContainer
	switch profile {
	case "strength":
		bg, fg = s.theme.Colors.StrengthContainer, s.theme.Colors.OnStrengthContainer
	case "agility":
		bg, fg = s.theme.Colors.AgilityContainer, s.theme.Colors.OnAgilityContainer
	case "intelligence":
		bg, fg = s.theme.Colors.IntelligenceContainer, s.theme.Colors.OnIntelligenceContainer
	}
	if enabled && button.Pressed() {
		bg = uikit.Darken(bg, 0.12)
	} else if enabled && button.Hovered() {
		bg = s.theme.Colors.SurfaceContainerHighest
		fg = s.theme.Colors.OnSurface
	}
	chipGtx := gtx
	if !enabled {
		chipGtx = chipGtx.Disabled()
	}
	semantic.Button.Add(chipGtx.Ops)
	semantic.EnabledOp(enabled).Add(chipGtx.Ops)
	semantic.DescriptionOp("Assigned agent " + profile + ". Activate to remove mention").Add(chipGtx.Ops)
	return button.Layout(chipGtx, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return s.roundedSurface(gtx, shapeFull, bg, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 2, Bottom: 2, Left: 8, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return s.layoutLabel(gtx, "Agent: "+badge, textLabelSmall, font.SemiBold, fg, 1)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return uikit.LayoutActionIcon(gtx, uikit.KindClose, 9, fg)
							})
						}),
					)
				})
			})
		})
	})
}

func agentProfileBadge(profile string) string {
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "strength":
		return "STR"
	case "agility":
		return "AGI"
	case "intelligence":
		return "INT"
	default:
		return strings.ToUpper(strings.TrimSpace(profile))
	}
}

func (s *Shell) layoutSkillsPopover(gtx layout.Context, session desktopstate.SessionState, enabled bool) layout.Dimensions {
	if s.skillCloseButton.Clicked(gtx) {
		s.skillPopoverVisible = false
		gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
	}
	active := 0
	for _, skill := range session.Skills {
		if skill.Active {
			active++
		}
	}
	return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return s.roundedBorderSurface(gtx, shapeLarge, s.theme.Colors.SurfaceContainerHigh, s.theme.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 8, Bottom: 8, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Bottom: 6, Left: 4, Right: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return s.layoutLabel(gtx, "Skills", textTitleSmall, font.SemiBold, s.theme.Colors.OnSurface, 1)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutLabel(gtx, fmt.Sprintf("%d/%d active", active, len(session.Skills)), textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
									})
								}),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return s.layoutComposerMiniButton(gtx, &s.skillCloseButton, uikit.KindClose, "Close skills picker")
								}),
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if len(session.Skills) == 0 {
							return uikit.Inset{Top: 4, Bottom: 4, Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, "No agent skills discovered. Add skills to ~/.protonman/skills/ or .protonman/skills/ in your workspace.", textBodySmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 3)
							})
						}
						height := min(len(session.Skills)*gtx.Dp(skillPopoverRowHeight)+gtx.Dp(8), gtx.Dp(skillPopoverMaxHeight))
						gtx.Constraints.Min.Y = height
						gtx.Constraints.Max.Y = height
						return s.skillToggleList.Layout(gtx, len(session.Skills), func(gtx layout.Context, index int) layout.Dimensions {
							return s.layoutSkillPopoverRow(gtx, session, session.Skills[index], enabled)
						})
					}),
				)
			})
		})
	})
}

func (s *Shell) layoutComposerMiniButton(gtx layout.Context, button *widget.Clickable, icon uikit.IconKind, description string) layout.Dimensions {
	background := s.theme.Colors.SurfaceContainerHigh
	foreground := s.theme.Colors.OnSurfaceVariant
	if button.Hovered() {
		background = s.theme.Colors.SurfaceContainerHighest
		foreground = s.theme.Colors.OnSurface
	}
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(description).Add(gtx.Ops)
	return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		size := gtx.Dp(24)
		gtx.Constraints.Min = image.Pt(size, size)
		gtx.Constraints.Max = image.Pt(size, size)
		return s.roundedSurface(gtx, shapeSmall, background, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return uikit.LayoutActionIcon(gtx, icon, 12, foreground)
			})
		})
	})
}

func (s *Shell) layoutSkillPopoverRow(gtx layout.Context, session desktopstate.SessionState, skill desktopstate.SkillState, enabled bool) layout.Dimensions {
	button := s.skillToggleButton(skill.Name)
	if enabled && button.Clicked(gtx) {
		if s.bind.ToggleSkill != nil {
			s.bind.ToggleSkill(session.ID, skill.Name)
		}
	}
	background := s.theme.Colors.SurfaceContainerHigh
	foreground := s.theme.Colors.OnSurface
	meta := s.theme.Colors.OnSurfaceVariant
	if skill.Active {
		background = s.theme.Colors.PrimaryContainer
		foreground = s.theme.Colors.OnPrimaryContainer
		meta = s.theme.Colors.OnPrimaryContainer
	} else if enabled && button.Pressed() {
		background = s.theme.Colors.SurfaceContainerHighest
	} else if enabled && button.Hovered() {
		background = s.theme.Colors.SurfaceContainerHighest
	}
	rowGtx := gtx
	if !enabled {
		rowGtx = rowGtx.Disabled()
	}
	semantic.Button.Add(rowGtx.Ops)
	semantic.EnabledOp(enabled).Add(rowGtx.Ops)
	semantic.SelectedOp(skill.Active).Add(rowGtx.Ops)
	semantic.DescriptionOp("Toggle skill " + skill.Name).Add(rowGtx.Ops)
	compact := rowGtx.Constraints.Max.X < rowGtx.Dp(460)
	return uikit.Inset{Top: 1, Bottom: 1}.Layout(rowGtx, func(gtx layout.Context) layout.Dimensions {
		return button.Layout(rowGtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = gtx.Dp(skillPopoverRowHeight - 2)
			return s.roundedSurface(gtx, shapeMedium, background, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 4, Bottom: 4, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							size := gtx.Dp(12)
							gtx.Constraints.Min = image.Pt(size, size)
							gtx.Constraints.Max = image.Pt(size, size)
							if !skill.Active {
								return layout.Dimensions{Size: gtx.Constraints.Min}
							}
							return uikit.LayoutActionIcon(gtx, uikit.KindCheck, 12, foreground)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, skill.Name, textLabelSmall, font.SemiBold, foreground, 1)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							scope := strings.TrimSpace(skill.Scope)
							if scope == "" {
								return layout.Dimensions{}
							}
							if skill.Locked {
								scope += " locked"
							}
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, scope, uikit.TextLabelSmall, font.Normal, meta, 1)
							})
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							if compact || strings.TrimSpace(skill.Description) == "" {
								return layout.Spacer{}.Layout(gtx)
							}
							return uikit.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, skill.Description, textLabelSmall, font.Normal, meta, 1)
							})
						}),
					)
				})
			})
		})
	})
}
