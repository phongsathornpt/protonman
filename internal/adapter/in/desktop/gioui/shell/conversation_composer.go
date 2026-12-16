//go:build desktop || desktop_gio

package shell

import (
	"image"
	"io"
	"strings"

	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/semantic"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

// The composer: input editor, action buttons, context chips, and per-session
// draft persistence.

// composerText returns the editor contents without paying Editor().Text()'s
// full copy on every frame (it is read several times per Layout). The cache
// is invalidated at every mutation site: Change/Select events, paste insert,
// and programmatic SetText via setComposerText.
func (s *Shell) composerText() string {
	if s.composerTextValid {
		return s.composerTextCached
	}
	text := s.conversationUI.Editor().Text()
	s.composerTextCached = text
	s.composerTextValid = true
	return text
}

func (s *Shell) invalidateComposerText() {
	s.composerTextValid = false
	s.composerMentionsValid = false
}

// composerMentions caches agent-mention extraction over composerText: the
// extraction converts the whole draft to runes, which layout otherwise paid
// a second time per frame for the chip row.
func (s *Shell) composerMentions() []controller.AgentMention {
	if s.composerMentionsValid {
		return s.composerMentionsCached
	}
	mentions := controller.ExtractAgentMentions(s.composerText())
	s.composerMentionsCached = mentions
	s.composerMentionsValid = true
	return mentions
}

func (s *Shell) layoutComposer(gtx layout.Context, session desktopstate.SessionState, snapshot controller.Snapshot) layout.Dimensions {
	s.pollComposerImageTasks(gtx)
	busy := controller.SessionBusy(session.Status)
	connected := sessionConnection(snapshot, session.AgentID) == controller.ConnectionConnected
	loading := snapshot.HistoryState == controller.HistoryStateLoading
	canSend := connected && !busy && !loading
	canEdit := canSend && !s.settingsComponent.IsOpen()
	compact := gtx.Constraints.Max.X < gtx.Dp(480)
	helper := composerHelper(compact, busy, loading, connected)
	s.activeWorkspace = session.Workspace
	s.conversationUI.Editor().ReadOnly = !canEdit
	if canEdit {
		s.handleComposerPasteEvents(gtx, session.Workspace)
		s.refreshMentionState(session.Workspace)
		if s.mentionActive && len(s.mentionItems) > 0 {
			for {
				evt, ok := gtx.Event(key.Filter{Focus: s.conversationUI.Editor(), Name: key.NameUpArrow})
				if !ok {
					break
				}
				if e, ok := evt.(key.Event); ok && e.State == key.Press {
					s.mentionSelectedIndex--
					if s.mentionSelectedIndex < 0 {
						s.mentionSelectedIndex = len(s.mentionItems) - 1
					}
				}
			}
			for {
				evt, ok := gtx.Event(key.Filter{Focus: s.conversationUI.Editor(), Name: key.NameDownArrow})
				if !ok {
					break
				}
				if e, ok := evt.(key.Event); ok && e.State == key.Press {
					s.mentionSelectedIndex++
					if s.mentionSelectedIndex >= len(s.mentionItems) {
						s.mentionSelectedIndex = 0
					}
				}
			}
			for {
				evt, ok := gtx.Event(key.Filter{Focus: s.conversationUI.Editor(), Name: key.NameTab})
				if !ok {
					break
				}
				if e, ok := evt.(key.Event); ok && e.State == key.Press {
					s.applySelectedMention()
				}
			}
			for {
				evt, ok := gtx.Event(key.Filter{Focus: s.conversationUI.Editor(), Name: key.NameEscape})
				if !ok {
					break
				}
				if e, ok := evt.(key.Event); ok && e.State == key.Press {
					s.mentionDismissed = true
					s.mentionDismissedQuery = s.mentionContext.Query
					s.mentionActive = false
				}
			}
		}
		for {
			event, ok := s.conversationUI.Editor().Update(gtx)
			if !ok {
				break
			}
			switch event.(type) {
			case widget.ChangeEvent:
				s.composerError = ""
				s.invalidateComposerText()
				s.mentionStateDirty = true
				s.refreshMentionState(session.Workspace)
			case widget.SelectEvent:
				s.invalidateComposerText()
				s.mentionStateDirty = true
				s.refreshMentionState(session.Workspace)
			}
			if submit, ok := event.(widget.SubmitEvent); ok {
				if s.mentionActive && len(s.mentionItems) > 0 {
					s.applySelectedMention()
				} else {
					s.submitComposer(submit.Text)
				}
			}
		}
	}

	composerText := s.composerText()
	agentMentions := s.composerMentions()
	sendable := strings.TrimSpace(composerText) != "" || len(s.composerImages) > 0

	outerInset := uikit.Inset{Top: 6, Bottom: 16, Left: 16, Right: 16}
	if compact {
		outerInset = uikit.Inset{Top: 4, Bottom: 8, Left: 8, Right: 8}
	}

	helperColor := s.theme.Colors.OnSurfaceVariant
	if s.composerError != "" {
		helper = s.composerError
		helperColor = s.theme.Colors.OnErrorContainer
	}

	borderColor := s.theme.Colors.OutlineVariant
	borderWidth := 1
	if gtx.Focused(s.conversationUI.Editor()) {
		borderColor = s.theme.Colors.Primary
		borderWidth = 2
	}

	return layout.Stack{Alignment: layout.Center}.Layout(gtx, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(uikit.ConversationContentMaxWidth))
		return outerInset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			containerChildren := make([]layout.FlexChild, 0, 2)
			if s.mentionActive && len(s.mentionItems) > 0 {
				containerChildren = append(containerChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutMentionPopup(gtx)
				}))
			} else if s.skillPopoverVisible {
				containerChildren = append(containerChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutSkillsPopover(gtx, session, canSend)
				}))
			} else if s.runtimeComponent.Widgets().ModelPopoverVisible {
				containerChildren = append(containerChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutModelPopover(gtx, session, snapshot, canSend)
				}))
			} else if s.runtimeComponent.Widgets().ReasoningPopoverVisible {
				containerChildren = append(containerChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutReasoningPopover(gtx, session, canSend)
				}))
			} else if s.runtimeComponent.Widgets().PermissionModePopoverVisible {
				containerChildren = append(containerChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutPermissionModePopover(gtx, session, canSend)
				}))
			}

			containerChildren = append(containerChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.roundedBorderSurface(gtx, shapeExtraLarge, s.theme.Colors.SurfaceContainer, borderColor, borderWidth, func(gtx layout.Context) layout.Dimensions {
					innerInset := uikit.Inset{Top: 10, Bottom: 10, Left: 14, Right: 14}
					if compact {
						innerInset = uikit.Inset{Top: 6, Bottom: 6, Left: 10, Right: 10}
					}
					return innerInset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						contentChildren := make([]layout.FlexChild, 0, 5)
						if len(agentMentions) > 0 {
							contentChildren = append(contentChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return s.layoutComposerAgentChipRowMentions(gtx, canSend, composerText, agentMentions)
								})
							}))
						}
						if len(s.composerImages) > 0 {
							contentChildren = append(contentChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return s.layoutComposerImageChips(gtx, canEdit, compact)
								})
							}))
						}
						contentChildren = append(contentChildren,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return s.layoutComposerEditor(gtx, canSend, compact)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									toolbar := make([]layout.FlexChild, 0, 4)
									importantHelper := s.composerError != "" || busy || loading || !connected
									if importantHelper && helper != "" {
										toolbar = append(toolbar, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
											return uikit.Inset{Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return s.layoutLabel(gtx, helper, textLabelSmall, font.Normal, helperColor, 2)
											})
										}))
									} else {
										toolbar = append(toolbar,
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return s.layoutComposerContextChips(gtx, session, snapshot, canSend, compact)
											}),
											layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
										)
									}
									toolbar = append(toolbar,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											attachEnabled := canEdit && !s.imageTaskPending && len(s.composerImages) < maxComposerImages
											return uikit.Inset{Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return s.layoutComposerAttachButton(gtx, attachEnabled, s.imageTaskPending)
											})
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											if busy {
												return s.layoutComposerActionButton(gtx, s.conversationUI.StopButton(), "Stop", "Stop prompt", connected, true, s.bind.CancelPrompt)
											}
											label := "↑"
											if !compact {
												label = "Send"
											}
											return s.layoutComposerActionButton(gtx, s.conversationUI.SendButton(), label, "Send prompt", canSend && sendable, false, func() {
												s.submitComposer(composerText)
											})
										}),
									)
									return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, toolbar...)
								})
							}),
						)
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx, contentChildren...)
					})
				})
			}))

			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, containerChildren...)
		})
	}))
}

func (s *Shell) layoutComposerActionButton(gtx layout.Context, button *widget.Clickable, icon, tooltip string, enabled, danger bool, action func()) layout.Dimensions {
	if enabled && button.Clicked(gtx) && action != nil {
		action()
	}
	if !enabled {
		gtx = gtx.Disabled()
	}
	size := gtx.Dp(32)
	width := size
	if icon == "Send" {
		width = gtx.Dp(76)
	}
	gtx.Constraints.Min = image.Pt(width, size)
	gtx.Constraints.Max = image.Pt(width, size)
	semantic.Button.Add(gtx.Ops)
	semantic.EnabledOp(gtx.Enabled()).Add(gtx.Ops)
	semantic.DescriptionOp(tooltip).Add(gtx.Ops)
	bg := s.theme.Colors.Primary
	fg := s.theme.Colors.OnPrimary
	if danger {
		bg = s.theme.Colors.ErrorContainer
		fg = s.theme.Colors.OnErrorContainer
	}
	if !gtx.Enabled() {
		bg = s.theme.Colors.SurfaceContainerHigh
		fg = s.theme.Colors.OnSurfaceVariant
	} else if button.Pressed() {
		bg = uikit.Darken(bg, 0.12)
	} else if button.Hovered() && !danger {
		bg = s.theme.Colors.PrimaryContainer
		fg = s.theme.Colors.OnPrimaryContainer
	}
	dims := button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return s.roundedSurface(gtx, shapeFull, bg, func(gtx layout.Context) layout.Dimensions {
			return layout.Stack{Alignment: layout.Center}.Layout(gtx, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				kind := uikit.KindSend
				if icon == "Stop" {
					kind = uikit.KindStop
				}
				if icon == "↑" || icon == "Stop" {
					return uikit.LayoutActionIcon(gtx, kind, 16, fg)
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.LayoutActionIcon(gtx, kind, 16, fg) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return s.layoutLabel(gtx, icon, textTitleMedium, font.Bold, fg, 1)
						})
					}),
				)
			}))
		})
	})
	if enabled && gtx.Focused(button) {
		widget.Border{Color: s.theme.Colors.Primary, CornerRadius: shapeFull, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: dims.Size}
		})
	}
	return dims
}

func composerHelper(compact, busy, loading, connected bool) string {
	switch {
	case busy:
		return "Use Stop to cancel the active turn"
	case loading:
		return "Prompting resumes after session history finishes loading"
	case !connected:
		return "Reconnect to the ACP runtime before sending"
	case compact:
		return ""
	default:
		return "Enter sends · Shift+Enter adds a line"
	}
}

func (s *Shell) layoutComposerEditor(gtx layout.Context, enabled, compact bool) layout.Dimensions {
	minHeight, maxHeight, verticalInset := gtx.Dp(44), gtx.Dp(180), unit.Dp(8)
	if compact {
		minHeight, maxHeight, verticalInset = gtx.Dp(40), gtx.Dp(140), unit.Dp(6)
	}
	gtx.Constraints.Min.Y = minHeight
	gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, maxHeight)
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	textColor := s.theme.Colors.OnSurface
	if !enabled {
		textColor = s.theme.Colors.OnSurfaceVariant
	}
	textMaterial := op.Record(gtx.Ops)
	paint.ColorOp{Color: textColor}.Add(gtx.Ops)
	textCall := textMaterial.Stop()
	selectionMaterial := op.Record(gtx.Ops)
	paint.ColorOp{Color: s.theme.Colors.PrimaryContainer}.Add(gtx.Ops)
	selectionCall := selectionMaterial.Stop()
	return uikit.Inset{Top: verticalInset, Bottom: verticalInset, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		children := []layout.StackChild{
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				semantic.DescriptionOp("Message Protonman. Press Enter to send; Shift+Enter to insert a new line.").Add(gtx.Ops)
				return s.conversationUI.Editor().Layout(gtx, s.theme.Material.Shaper, s.theme.TextFont(font.Normal), textBodyMedium, textCall, selectionCall)
			}),
		}
		if strings.TrimSpace(s.composerText()) == "" && !gtx.Focused(s.conversationUI.Editor()) {
			children = append(children, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return s.layoutLabel(gtx, "Message Protonman…", textBodyMedium, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
			}))
		}
		dims := layout.Stack{Alignment: layout.NW}.Layout(gtx, children...)
		defer clip.Rect(image.Rectangle{Max: dims.Size}).Push(gtx.Ops).Pop()
		event.Op(gtx.Ops, &s.composerPasteTag)
		return dims
	})
}

func (s *Shell) handleComposerPasteEvents(gtx layout.Context, workspace string) {
	for {
		evt, ok := gtx.Event(key.Filter{Focus: s.conversationUI.Editor(), Name: "V", Required: key.ModShortcut})
		if !ok {
			break
		}
		if e, ok := evt.(key.Event); ok && e.State == key.Press {
			gtx.Execute(clipboard.ReadCmd{Tag: &s.composerPasteTag})
			s.startComposerClipboardImagePaste()
		}
	}
	for {
		evt, ok := gtx.Event(transfer.TargetFilter{Target: &s.composerPasteTag, Type: "application/text"})
		if !ok {
			break
		}
		data, ok := evt.(transfer.DataEvent)
		if !ok || data.Open == nil {
			continue
		}
		reader := data.Open()
		content, err := io.ReadAll(io.LimitReader(reader, 1<<20))
		_ = reader.Close()
		if err != nil || len(content) == 0 {
			continue
		}
		if s.conversationUI.Editor().Insert(string(content)) > 0 {
			s.invalidateComposerText()
			s.mentionStateDirty = true
			s.refreshMentionState(workspace)
		}
	}
}

func (s *Shell) submitComposer(text string) {
	text = strings.TrimSpace(text)
	images := s.composerImagePaths()
	if text == "" && len(images) == 0 {
		return
	}
	expanded, err := controller.ExpandPrompt(text, s.activeWorkspace, images)
	if err != nil {
		s.composerError = err.Error()
		return
	}
	s.composerError = ""
	if reason := s.bind.SendPrompt(expanded); reason != "" {
		s.composerError = "Prompt not sent · " + reason
		return
	}
	key := controller.SessionRefStorageKey(desktopstate.SessionRef{AgentID: s.activeSessionAgentID, SessionID: s.activeSessionID})
	s.setComposerText("")
	s.clearComposerImages()
	s.mentionActive = false
	s.mentionItems = nil
	s.forgetComposerDraft(key)
	s.forgetComposerImageDraft(key, false)
	s.conversationUI.Timeline().ScrollToEnd = true
	s.conversationUI.Timeline().Position = layout.Position{}
}

func (s *Shell) rememberComposerDraft(sessionID, draft string) {
	s.conversationUI.SaveDraft(sessionID, draft)
}

func (s *Shell) takeComposerDraft(sessionID string) string {
	return s.conversationUI.TakeDraft(sessionID)
}

func (s *Shell) forgetComposerDraft(sessionID string) {
	s.conversationUI.ForgetDraft(sessionID)
}
