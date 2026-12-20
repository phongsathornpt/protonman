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
	"gioui.org/io/pointer"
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

func (s *Shell) composerEditable(session desktopstate.SessionState, snapshot controller.Snapshot) bool {
	busy := controller.SessionBusy(session.Status)
	questionOpen := activeQuestion(snapshot.State, session.ID, session.AgentID) != nil
	blockingBusy := busy && !questionOpen
	connected := sessionConnection(snapshot, session.AgentID) == controller.ConnectionConnected
	// History loading disables Send (the controller queues prompts until load
	// finishes) but must not freeze the editor: drafting can continue while
	// the transcript loads.
	return connected && !blockingBusy && !s.settingsComponent.IsOpen()
}

func (s *Shell) layoutComposer(gtx layout.Context, session desktopstate.SessionState, snapshot controller.Snapshot) layout.Dimensions {
	return s.layoutComposerWithDrop(gtx, session, snapshot, s.externalDropOverlayProgress(gtx))
}

func (s *Shell) layoutComposerWithDrop(gtx layout.Context, session desktopstate.SessionState, snapshot controller.Snapshot, dropProgress float32) layout.Dimensions {
	s.pollComposerImageTasks(gtx)
	busy := controller.SessionBusy(session.Status)
	questionOpen := activeQuestion(snapshot.State, session.ID, session.AgentID) != nil
	blockingBusy := busy && !questionOpen
	connected := sessionConnection(snapshot, session.AgentID) == controller.ConnectionConnected
	loading := snapshot.HistoryState == controller.HistoryStateLoading
	canSend := connected && !blockingBusy && !loading
	canEdit := s.composerEditable(session, snapshot)
	compact := gtx.Constraints.Max.X < gtx.Dp(480)
	helper := composerHelper(compact, blockingBusy, loading, connected)
	if questionOpen && connected && !loading {
		helper = "Sending a new message cancels the open question"
	}
	s.activeWorkspace = session.Workspace
	s.externalDropEnabled = canEdit
	if !canEdit {
		s.ClearExternalDropHover()
	}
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
					gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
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
				switch {
				case s.mentionActive && len(s.mentionItems) > 0:
					s.applySelectedMention()
					gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
				case loading:
					// Keep the draft; Send is disabled until history loads.
					gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
				default:
					s.submitComposer(submit.Text)
				}
			}
		}
	}

	composerText := s.composerText()
	agentMentions := s.composerMentions()
	sendable := strings.TrimSpace(composerText) != "" || len(s.composerImages) > 0

	outerInset := uikit.Inset{Top: 6, Bottom: 14, Left: 16, Right: 16}
	if compact {
		outerInset = uikit.Inset{Top: 4, Bottom: 8, Left: 8, Right: 8}
	}
	helperImportant := blockingBusy || loading || !connected
	helperColor := s.theme.Colors.OnSurfaceVariant
	if helperImportant {
		if !connected {
			helperColor = s.theme.Colors.OnErrorContainer
		} else {
			helperColor = s.theme.Colors.OnWarningContainer
		}
	}

	// Single-layer card matching the Phase 1 shell reference: quiet 1dp
	// hairline border over SurfaceContainer, brightening slightly on focus and
	// interpolating to Primary + primary/15 tint during external drag-over.
	baseBorder := uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.85)
	if gtx.Focused(s.conversationUI.Editor()) {
		baseBorder = uikit.InterpolateColor(s.theme.Colors.OutlineVariant, s.theme.Colors.OnSurfaceVariant, 0.30)
	}
	cardBackground := s.theme.Colors.SurfaceContainer
	cardBorder := uikit.InterpolateColor(baseBorder, s.theme.Colors.Primary, dropProgress)

	dims := layout.Stack{Alignment: layout.Center}.Layout(gtx, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(uikit.ComposerMaxWidth))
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
				return layout.Stack{Alignment: layout.Center}.Layout(gtx,
					layout.Stacked(func(gtx layout.Context) layout.Dimensions {
						renderPanel := func(gtx layout.Context) layout.Dimensions {
							inner := func(gtx layout.Context) layout.Dimensions {
								return s.roundedBorderSurface(gtx, shapeComposer, cardBackground, cardBorder, 1, func(gtx layout.Context) layout.Dimensions {
									innerInset := uikit.Inset{Top: 12, Bottom: 10, Left: 15, Right: 14}
									if compact {
										innerInset = uikit.Inset{Top: 8, Bottom: 7, Left: 10, Right: 9}
									}
									return innerInset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										contentChildren := make([]layout.FlexChild, 0, 6)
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
										if s.composerError != "" {
											contentChildren = append(contentChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return uikit.Inset{Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
													return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
														layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
															return s.layoutLabel(gtx, s.composerError, textLabelSmall, font.Normal, s.theme.Colors.OnErrorContainer, 3)
														}),
														layout.Rigid(func(gtx layout.Context) layout.Dimensions {
															return s.layoutButton(gtx, &s.composerErrorDismiss, "Dismiss", true, func() {
																s.composerError = ""
															})
														}),
													)
												})
											}))
										}
										contentChildren = append(contentChildren,
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return s.layoutComposerEditor(gtx, canSend, compact)
											}),
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
													toolbar := []layout.FlexChild{
														layout.Rigid(func(gtx layout.Context) layout.Dimensions {
															attachEnabled := canEdit && !s.imageTaskPending && len(s.composerImages) < maxComposerImages
															return s.layoutComposerAttachButton(gtx, attachEnabled, s.imageTaskPending)
														}),
														layout.Rigid(func(gtx layout.Context) layout.Dimensions {
															return s.layoutComposerContextChips(gtx, session, snapshot, canSend, compact)
														}),
														layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
														layout.Rigid(func(gtx layout.Context) layout.Dimensions {
															if busy && (!questionOpen || !sendable) {
																return s.layoutComposerActionButton(gtx, s.conversationUI.StopButton(), "Stop", "Stop prompt", connected, true, s.bind.CancelPrompt)
															}
															return s.layoutComposerActionButton(gtx, s.conversationUI.SendButton(), "Send", "Send prompt", canSend && sendable, false, func() {
																// Match Enter semantics: an open mention menu
																// applies its selection before sending instead
																// of submitting the raw partial query.
																if s.mentionActive && len(s.mentionItems) > 0 {
																	s.applySelectedMention()
																}
																s.submitComposer(s.composerText())
															})
														}),
													}
													return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, toolbar...)
												})
											}),
										)
										return layout.Flex{Axis: layout.Vertical}.Layout(gtx, contentChildren...)
									})
								})
							}
							if dropProgress <= 0.01 {
								return inner(gtx)
							}
							macro := op.Record(gtx.Ops)
							dims := inner(gtx)
							call := macro.Stop()
							call.Add(gtx.Ops)
							if dims.Size.X > 0 && dims.Size.Y > 0 {
								// Match the reference's full-card overlay: paint the
								// primary/15 tint on top of card content (softening the
								// placeholder and toolbar) and center the drop hint over
								// the full outer card bounds rather than inner padding.
								radius := gtx.Dp(shapeComposer)
								tintClip := clip.UniformRRect(image.Rectangle{Max: dims.Size}, radius).Push(gtx.Ops)
								tint := uikit.WithAlpha(s.theme.Colors.Primary, s.composerDropTintAlpha(dropProgress))
								paint.FillShape(gtx.Ops, tint, clip.Rect{Max: dims.Size}.Op())
								tintClip.Pop()

								overlayGtx := gtx
								overlayGtx.Constraints.Min = dims.Size
								overlayGtx.Constraints.Max = dims.Size
								opacity := paint.PushOpacity(gtx.Ops, dropProgress)
								layout.Center.Layout(overlayGtx, func(gtx layout.Context) layout.Dimensions {
									return s.layoutComposerDropLabel(gtx)
								})
								opacity.Pop()
							}
							return dims
						}
						return renderPanel(gtx)
					}),
				)
			}))
			if helper != "" && helperImportant {
				containerChildren = append(containerChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 6, Left: 2, Right: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						rows := []layout.FlexChild{
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
						}
						if helperImportant {
							rows = append(rows,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									dotColor := helperColor
									dot := gtx.Dp(6)
									gtx.Constraints.Min = image.Pt(dot, dot)
									gtx.Constraints.Max = image.Pt(dot, dot)
									defer clip.Ellipse{Max: image.Pt(dot, dot)}.Push(gtx.Ops).Pop()
									paint.Fill(gtx.Ops, dotColor)
									return layout.Dimensions{Size: gtx.Constraints.Min}
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutLabel(gtx, helper, textLabelSmall, font.Normal, helperColor, 1)
									})
								}),
							)
						} else {
							rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, helper, textLabelSmall, font.Normal, helperColor, 1)
							}))
						}
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, rows...)
					})
				}))
			}

			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, containerChildren...)
		})
	}))
	if dims.Size.X > 0 && dims.Size.Y > 0 {
		// Publish the composer plus its outer breathing room as the native drop
		// hit-test area so the timeline and composer targets meet without a
		// dead gap at the shared edge. The tag is pass-through and placed after
		// the content ops so it never clips popovers or blocks pointer input.
		dropClip := clip.Rect(image.Rectangle{Max: dims.Size}).Push(gtx.Ops)
		passStack := pointer.PassOp{}.Push(gtx.Ops)
		event.Op(gtx.Ops, &s.composerDropTag)
		passStack.Pop()
		dropClip.Pop()
	}
	return dims
}

func (s *Shell) layoutComposerActionButton(gtx layout.Context, button *widget.Clickable, icon, tooltip string, enabled, danger bool, action func()) layout.Dimensions {
	if enabled && button.Clicked(gtx) && action != nil {
		action()
	}
	if !enabled {
		gtx = gtx.Disabled()
	}
	size := gtx.Dp(28)
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	semantic.Button.Add(gtx.Ops)
	semantic.EnabledOp(gtx.Enabled()).Add(gtx.Ops)
	semantic.DescriptionOp(tooltip).Add(gtx.Ops)
	bg := s.theme.Colors.Primary
	fg := s.theme.Colors.OnPrimary
	if !gtx.Enabled() {
		bg = s.theme.Colors.PrimaryContainer
		fg = s.theme.Colors.OnPrimaryContainer
	} else if button.Pressed() {
		bg = uikit.Darken(bg, 0.12)
	} else if button.Hovered() {
		bg = uikit.InterpolateColor(bg, s.theme.Colors.Secondary, 0.18)
	}
	_ = danger
	dims := button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return s.roundedSurface(gtx, shapeFull, bg, func(gtx layout.Context) layout.Dimensions {
			return layout.Stack{Alignment: layout.Center}.Layout(gtx, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				kind := uikit.KindSend
				if icon == "Stop" {
					kind = uikit.KindStop
				}
				return uikit.LayoutActionIcon(gtx, kind, 16, fg)
			}))
		})
	})
	if enabled && gtx.Focused(button) {
		widget.Border{Color: uikit.WithAlpha(s.theme.Colors.Secondary, 0.7), CornerRadius: shapeFull, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: dims.Size}
		})
	}
	return dims
}

func composerHelper(compact, busy, loading, connected bool) string {
	switch {
	case !connected:
		// Disconnected takes precedence: Stop is disabled while offline, so
		// suggesting it (busy text) would mislead.
		return "Reconnect to the ACP runtime before sending"
	case busy:
		return "Use Stop to cancel the active turn"
	case loading:
		return "Prompting resumes after session history finishes loading"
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
	innerMinHeight := max(0, minHeight-2*gtx.Dp(verticalInset))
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
	paint.ColorOp{Color: s.theme.Colors.SecondaryContainer}.Add(gtx.Ops)
	selectionCall := selectionMaterial.Stop()
	return uikit.Inset{Top: verticalInset, Bottom: verticalInset}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		children := []layout.StackChild{
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				// Fill the editor's full min-height so clicking anywhere in the
				// input box (not just the first text line) focuses the editor.
				gtx.Constraints.Min.Y = min(gtx.Constraints.Max.Y, innerMinHeight)
				editorDescription := "Ask Protonman anything. Press Enter to send; Shift+Enter to insert a new line."
				if s.externalDropActive {
					editorDescription += " Image drag active: release anywhere in this chat to attach images to this message."
				}
				semantic.DescriptionOp(editorDescription).Add(gtx.Ops)
				return s.conversationUI.Editor().Layout(gtx, s.theme.Material.Shaper, s.theme.TextFont(font.Normal), textBodyMedium, textCall, selectionCall)
			}),
		}
		if strings.TrimSpace(s.composerText()) == "" {
			children = append(children, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutLabel(gtx, "Ask anything, @ to mention, / for actions", textBodyMedium, font.Normal, uikit.InterpolateColor(s.theme.Colors.OnSurfaceVariant, s.theme.Colors.SurfaceContainer, 0.22), 1)
				})
			}))
		}
		dims := layout.Stack{Alignment: layout.NW}.Layout(gtx, children...)
		// The paste target covers the editor but must not swallow pointer
		// input: mark it pass-through so clicks still reach the Editor's own
		// clickable area beneath this tag.
		clipStack := clip.Rect(image.Rectangle{Max: dims.Size}).Push(gtx.Ops)
		passStack := pointer.PassOp{}.Push(gtx.Ops)
		event.Op(gtx.Ops, &s.composerPasteTag)
		passStack.Pop()
		clipStack.Pop()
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
			// Unified paste classification handles local image files, raw image
			// data, and plain text so image payloads win mixed clipboard content.
			s.startComposerClipboardPaste()
			// Tests that inject readClipboardImage also exercise the legacy Gio
			// transfer-text path; production classification owns text itself so
			// an image clipboard can win over mixed text without duplication.
			if s.readClipboardImage != nil {
				gtx.Execute(clipboard.ReadCmd{Tag: &s.composerPasteTag})
			}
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
	// Sending a fresh prompt supersedes an open questionnaire; the controller
	// declines its pending request before queueing this turn.
	if s.activeQuestionRequestID != "" {
		delete(s.questionStates, s.activeQuestionRequestID)
		s.activeQuestionRequestID = ""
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
	s.closePopovers()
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
