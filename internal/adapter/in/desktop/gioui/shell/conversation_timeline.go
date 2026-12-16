//go:build desktop || desktop_gio

package shell

import (
	"fmt"
	"image/color"
	"io"
	"strconv"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/key"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"

	conversationcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/conversation"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

// Timeline layout: the ordered list of timeline items, per-item disclosure
// controls, and the jump-to-bottom affordance.
type transcriptRowKind uint8

const (
	transcriptRowUser transcriptRowKind = iota
	transcriptRowAssistant
	transcriptRowActivity
	transcriptRowPermission
	transcriptRowStatus
)

// transcriptRow is a structural index into the session timeline, never a copy
// of timeline items: rows are cached across frames (see Shell.transcriptRows)
// while item text/status mutate in place during streaming. Layout reads the
// live item through SessionState.Timeline[index]. Activity rows cover the
// consecutive tool run [index, toolsEnd); hasSubagents/agentCount describe the
// session's subagent slice, which layout also reads live.
type transcriptRow struct {
	kind         transcriptRowKind
	index        int
	toolsEnd     int
	summary      string
	agentCount   int
	hasSubagents bool
}

func (r transcriptRow) toolCount() int {
	if r.toolsEnd > r.index {
		return r.toolsEnd - r.index
	}
	return 0
}

func activitySummary(tools, agents int) string {
	steps := tools + agents
	summary := fmt.Sprintf("%d step%s", steps, pluralSuffix(steps))
	if tools > 0 {
		summary += fmt.Sprintf(" · %d tool%s", tools, pluralSuffix(tools))
	}
	if agents > 0 {
		summary += fmt.Sprintf(" · %d agent%s", agents, pluralSuffix(agents))
	}
	return summary
}

func buildTranscriptRows(session desktopstate.SessionState) []transcriptRow {
	rows := make([]transcriptRow, 0, len(session.Timeline)+2)
	var activeActivity *transcriptRow
	flushActivity := func() {
		activeActivity = nil
	}
	for index, item := range session.Timeline {
		switch item.Kind {
		case desktopstate.TimelineUser:
			flushActivity()
			rows = append(rows, transcriptRow{kind: transcriptRowUser, index: index})
		case desktopstate.TimelineAssistant:
			flushActivity()
			rows = append(rows, transcriptRow{kind: transcriptRowAssistant, index: index})
		case desktopstate.TimelineTool:
			if activeActivity == nil {
				rows = append(rows, transcriptRow{kind: transcriptRowActivity, index: index})
				activeActivity = &rows[len(rows)-1]
			}
			activeActivity.toolsEnd = index + 1
		case desktopstate.TimelinePermission:
			flushActivity()
			rows = append(rows, transcriptRow{kind: transcriptRowPermission, index: index})
		case desktopstate.TimelineStatus:
			flushActivity()
			rows = append(rows, transcriptRow{kind: transcriptRowStatus, index: index})
		default:
			flushActivity()
			rows = append(rows, transcriptRow{kind: transcriptRowAssistant, index: index})
		}
	}
	if len(session.Subagents) > 0 {
		flushActivity()
		if n := len(rows); n > 0 && rows[n-1].kind == transcriptRowActivity && !rows[n-1].hasSubagents {
			rows[n-1].hasSubagents = true
			rows[n-1].agentCount = len(session.Subagents)
		} else {
			rows = append(rows, transcriptRow{
				kind: transcriptRowActivity, index: len(session.Timeline),
				hasSubagents: true, agentCount: len(session.Subagents),
			})
		}
	}
	for i := range rows {
		if rows[i].kind == transcriptRowActivity {
			rows[i].summary = activitySummary(rows[i].toolCount(), rows[i].agentCount)
		}
	}
	return rows
}

// transcriptRowsCache memoizes buildTranscriptRows. Structure is validated by
// session identity, timeline length, boundary/midpoint item identity+kind,
// and subagent presence: appends, front-pruning (retention), and history
// replacement all break at least one check, while in-place text/status
// streaming mutations (which layout reads live) correctly keep hitting.
type transcriptRowsCache struct {
	valid        bool
	sessionID    string
	agentID      string
	timelineLen  int
	firstID      string
	firstKind    desktopstate.TimelineKind
	midID        string
	midKind      desktopstate.TimelineKind
	lastID       string
	lastKind     desktopstate.TimelineKind
	hasSubagents bool
	rows         []transcriptRow
}

func transcriptProbe(timeline []desktopstate.TimelineItem, index int) (string, desktopstate.TimelineKind) {
	if index < 0 || index >= len(timeline) {
		return "", ""
	}
	return timeline[index].ID, timeline[index].Kind
}

func (s *Shell) transcriptRows(session desktopstate.SessionState) []transcriptRow {
	timeline := session.Timeline
	firstID, firstKind := transcriptProbe(timeline, 0)
	midID, midKind := transcriptProbe(timeline, len(timeline)/2)
	lastID, lastKind := transcriptProbe(timeline, len(timeline)-1)
	hasSubagents := len(session.Subagents) > 0
	cache := &s.transcriptCache
	if cache.valid && cache.sessionID == session.ID && cache.agentID == session.AgentID &&
		cache.timelineLen == len(timeline) && cache.firstID == firstID && cache.firstKind == firstKind &&
		cache.midID == midID && cache.midKind == midKind && cache.lastID == lastID && cache.lastKind == lastKind &&
		cache.hasSubagents == hasSubagents {
		return cache.rows
	}
	rows := buildTranscriptRows(session)
	*cache = transcriptRowsCache{
		valid: true, sessionID: session.ID, agentID: session.AgentID,
		timelineLen: len(timeline), firstID: firstID, firstKind: firstKind,
		midID: midID, midKind: midKind, lastID: lastID, lastKind: lastKind,
		hasSubagents: hasSubagents, rows: rows,
	}
	return rows
}

func (s *Shell) layoutConversation(gtx layout.Context, session desktopstate.SessionState, history controller.HistoryState) layout.Dimensions {
	return s.layoutConversationWithSnapshot(gtx, session, controller.Snapshot{HistoryState: history})
}

func (s *Shell) layoutConversationWithSnapshot(gtx layout.Context, session desktopstate.SessionState, snapshot controller.Snapshot) layout.Dimensions {
	history := snapshot.HistoryState
	rows := s.transcriptRows(session)
	return s.conversationUI.LayoutTranscript(gtx, conversationcomponent.TranscriptInput{
		Session: session, HistoryLoading: history == controller.HistoryStateLoading,
		OverlayOpen: func() bool {
			return s.runtimeComponent.Widgets().ModelPopoverVisible || s.runtimeComponent.Widgets().ReasoningPopoverVisible || s.runtimeComponent.Widgets().PermissionModePopoverVisible || (s.mentionActive && len(s.mentionItems) > 0)
		},
		MaxTextWidth: maxConversationTextWidth,
		Chrome: conversationcomponent.TranscriptChrome{
			SecondaryContainer: s.theme.Colors.SecondaryContainer, OnSecondaryContainer: s.theme.Colors.OnSecondaryContainer,
			Label: s.layoutLabel, RoundedSurface: s.roundedSurface,
		},
		Empty: func(gtx layout.Context) layout.Dimensions {
			if snapshot.HistoryState == controller.HistoryStateLoading {
				return s.layoutSessionSkeleton(gtx)
			}
			return s.layoutEmptyState(gtx, session, snapshot)
		},
		RowCount: len(rows),
		Row: func(gtx layout.Context, index int) layout.Dimensions {
			row := rows[index]
			switch row.kind {
			case transcriptRowActivity:
				return s.layoutActivityGroup(gtx, session, row)
			default:
				return s.layoutTimelineItem(gtx, session.ID, row.index, session.Timeline[row.index])
			}
		},
		ActiveThinking: s.layoutActiveThinkingIndicator,
		JumpToBottom:   s.layoutJumpToBottomButton,
	})
}

func activityGroupKey(session desktopstate.SessionState, row transcriptRow) string {
	if row.toolCount() > 0 {
		first := session.Timeline[row.index]
		if first.ID != "" {
			return session.ID + ":activity:" + first.ID
		}
		return session.ID + ":activity:#" + strconv.Itoa(row.index)
	}
	if row.hasSubagents && len(session.Subagents) > 0 {
		return session.ID + ":activity:agents:" + session.Subagents[0].ID
	}
	return session.ID + ":activity:#" + strconv.Itoa(row.index)
}

// activityGroupPageSize bounds how many steps an expanded activity group
// shapes per frame. A group is a single transcript List row, so without this
// cap one long tool run defeats row virtualization entirely.
const activityGroupPageSize = 16

// maxShellButtonEntries bounds the lazily-created per-item button maps.
// Entries otherwise accumulate for every item ever laid out in a session;
// past the cap the map is cleared wholesale (buttons recreate lazily, at
// most losing one in-flight press). The cap mirrors timeline retention size.
const maxShellButtonEntries = 8192

func pruneButtonMap[K comparable, V any](m map[K]V) {
	if len(m) > maxShellButtonEntries {
		clear(m)
	}
}

func (s *Shell) activityButton(key string) *widget.Clickable {
	if s.activityButtons == nil {
		s.activityButtons = make(map[string]*widget.Clickable)
	}
	btn := s.activityButtons[key]
	if btn == nil {
		pruneButtonMap(s.activityButtons)
		btn = new(widget.Clickable)
		s.activityButtons[key] = btn
	}
	return btn
}

func (s *Shell) layoutActivityGroup(gtx layout.Context, session desktopstate.SessionState, row transcriptRow) layout.Dimensions {
	key := activityGroupKey(session, row)
	btn := s.activityButton(key)
	expanded := true
	if value, ok := s.activityExpanded[key]; ok {
		expanded = value
	}
	if btn.Clicked(gtx) {
		expanded = !expanded
		if s.activityExpanded == nil {
			s.activityExpanded = make(map[string]bool)
		}
		s.activityExpanded[key] = expanded
	}

	var tools []desktopstate.TimelineItem
	if row.toolsEnd > row.index {
		tools = session.Timeline[row.index:row.toolsEnd]
	}
	var agents []desktopstate.SubagentState
	if row.hasSubagents {
		agents = session.Subagents
	}
	summary := row.summary
	if summary == "" {
		summary = activitySummary(len(tools), len(agents))
	}
	statusLabel := ""
	statusBg := s.theme.Colors.PrimaryContainer
	statusFg := s.theme.Colors.OnPrimaryContainer
	failed := false
	running := false
	for _, tool := range tools {
		status := strings.TrimSpace(tool.Status)
		switch {
		case strings.EqualFold(status, "failed"), strings.EqualFold(status, "error"):
			failed = true
		case strings.EqualFold(status, "running"), strings.EqualFold(status, "in_progress"), strings.EqualFold(status, "queued"):
			running = true
		}
	}
	for _, agent := range agents {
		status := strings.TrimSpace(agent.Status)
		switch {
		case strings.EqualFold(status, "failed"), strings.EqualFold(status, "error"), strings.EqualFold(status, "b"):
			failed = true
		case strings.EqualFold(status, "running"), strings.EqualFold(status, "farming"), strings.EqualFold(status, "roaming"), strings.EqualFold(status, "sticking"), strings.EqualFold(status, "queued"):
			running = true
		}
	}
	if failed {
		statusLabel = "Failed"
		statusBg = s.theme.Colors.ErrorContainer
		statusFg = s.theme.Colors.OnErrorContainer
	} else if running {
		statusLabel = "Running"
	}

	chevron := uikit.KindChevronDown
	if !expanded {
		chevron = uikit.KindChevronRight
	}

	return uikit.Inset{Top: 4, Bottom: 8, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return s.roundedBorderSurface(gtx, shapeLarge, s.theme.Colors.SurfaceContainerLow, s.theme.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.Y = gtx.Dp(36)
						semantic.Button.Add(gtx.Ops)
						semantic.DescriptionOp("Activity: " + summary).Add(gtx.Ops)
						return uikit.Inset{Top: 6, Bottom: 6, Left: 12, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.LayoutActionIcon(gtx, uikit.KindBolt, 12, s.theme.Colors.Primary)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutLabel(gtx, "Activity", textLabelSmall, font.SemiBold, s.theme.Colors.OnSurface, 1)
									})
								}),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutLabel(gtx, summary, textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
									})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if statusLabel == "" {
										return layout.Dimensions{}
									}
									return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.roundedSurface(gtx, shapeSmall, statusBg, func(gtx layout.Context) layout.Dimensions {
											return uikit.Inset{Top: 1, Bottom: 1, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return s.layoutLabel(gtx, statusLabel, textLabelSmall, font.SemiBold, statusFg, 1)
											})
										})
									})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return uikit.LayoutActionIcon(gtx, chevron, 12, s.theme.Colors.OnSurfaceVariant)
									})
								}),
							)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if !expanded {
						return layout.Dimensions{}
					}
					steps := len(tools) + len(agents)
					showAll := s.activityPageAll[key]
					limit := steps
					if !showAll && steps > activityGroupPageSize {
						limit = activityGroupPageSize
					}
					body := make([]layout.FlexChild, 0, min(steps, limit)+1)
					rendered := 0
					for i, tool := range tools {
						if rendered >= limit {
							break
						}
						rendered++
						index := row.index + i
						body = append(body, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return s.layoutToolItem(gtx, session.ID, index, tool, s.theme.Colors.OnSurface)
						}))
					}
					for _, agent := range agents {
						if rendered >= limit {
							break
						}
						rendered++
						body = append(body, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return s.layoutSubagentItem(gtx, agent)
						}))
					}
					if steps > activityGroupPageSize {
						pageBtn := s.activityButton(key + ":page")
						label := fmt.Sprintf("Show %d more steps", steps-limit)
						if showAll {
							label = "Show less"
						}
						if pageBtn.Clicked(gtx) {
							if s.activityPageAll == nil {
								s.activityPageAll = make(map[string]bool)
							}
							s.activityPageAll[key] = !showAll
						}
						body = append(body, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return pageBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 4, Bottom: 4, Left: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return s.layoutLabel(gtx, label, textLabelSmall, font.Medium, s.theme.Colors.Primary, 1)
								})
							})
						}))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, body...)
				}),
			)
		})
	})
}

func pluralSuffix(count int) string {
	if count == 1 {
		return ""
	}
	return "s"
}

func conversationButtonKey(sessionID, role string, index int, item desktopstate.TimelineItem) string {
	if item.ID != "" {
		return sessionID + ":" + role + ":" + item.ID
	}
	return sessionID + ":" + role + ":#" + fmt.Sprint(index)
}

func (s *Shell) layoutTimelineItem(gtx layout.Context, sessionID string, index int, item desktopstate.TimelineItem) layout.Dimensions {
	descriptionItem := item
	if item.Streaming {
		descriptionItem.Text = streamingText(item.Text)
	}
	itemKey := makeConversationCacheKey(sessionID, index, item)

	if item.Kind == desktopstate.TimelineUser {
		msgKey := conversationButtonKey(sessionID, "user", index, item)
		return uikit.Inset{Top: 8, Bottom: 8, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			semantic.DescriptionOp(s.conversationDescription(itemKey, descriptionItem)).Add(gtx.Ops)
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Spacer{}.Layout(gtx)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					maxUserWidth := min(gtx.Dp(uikit.UserBubbleMaxWidth), int(float32(gtx.Constraints.Max.X)*0.75))
					if maxUserWidth < gtx.Dp(uikit.UserBubbleMinWidth) {
						maxUserWidth = min(gtx.Constraints.Max.X, gtx.Dp(uikit.UserBubbleMaxWidth))
					}
					gtx.Constraints.Max.X = maxUserWidth
					return s.roundedBorderSurface(gtx, shapeLarge, s.theme.Colors.SurfaceContainerHigh, s.theme.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 8, Bottom: 10, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return s.layoutLabel(gtx, "You", textLabelSmall, font.SemiBold, s.theme.Colors.Primary, 1)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return uikit.Inset{Left: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return s.layoutUserRetryButton(gtx, msgKey, item.Text)
											})
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return s.layoutMessageCopyButton(gtx, msgKey, item.Text)
											})
										}),
									)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										if len(item.Text) > maxMarkdownRenderBytes {
											return s.layoutLargeMessage(gtx, itemKey, item.Text, s.theme.Colors.OnSurface)
										}
										return s.layoutLabel(gtx, item.Text, textBodyMedium, font.Normal, s.theme.Colors.OnSurface, 0)
									})
								}),
							)
						})
					})
				}),
			)
		})
	}

	if item.Kind == desktopstate.TimelineTool {
		return s.layoutToolItem(gtx, sessionID, index, item, s.theme.Colors.OnSurface)
	}

	if item.Kind == desktopstate.TimelinePermission {
		return s.layoutPermissionAuditItem(gtx, item)
	}

	if item.Kind == desktopstate.TimelineStatus {
		return uikit.Inset{Top: 6, Bottom: 6, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return s.roundedBorderSurface(gtx, shapeMedium, s.theme.Colors.ErrorContainer, s.theme.Colors.OnErrorContainer, 1, func(gtx layout.Context) layout.Dimensions {
				semantic.DescriptionOp(conversationItemDescription(descriptionItem)).Add(gtx.Ops)
				return uikit.Inset{Top: 10, Bottom: 10, Left: 12, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.LayoutActionIcon(gtx, uikit.KindWarning, 14, s.theme.Colors.OnErrorContainer)
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, item.Text, textBodyMedium, font.Medium, s.theme.Colors.OnErrorContainer, 0)
							})
						}),
					)
				})
			})
		})
	}

	// Assistant message
	key := makeConversationCacheKey(sessionID, index, item)
	parsed := s.parsedThinkingRev(key, item.Text, item.Rev)
	foreground := s.theme.Colors.OnSurface

	return uikit.Inset{Top: 8, Bottom: 12, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.DescriptionOp(s.conversationDescription(key, descriptionItem)).Add(gtx.Ops)
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				msgKey := conversationButtonKey(sessionID, "asst", index, item)
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.LayoutActionIcon(gtx, uikit.KindBrandLogo, 16, s.theme.Colors.Primary)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return s.layoutLabel(gtx, "Protonman", textLabelLarge, font.Bold, s.theme.Colors.Primary, 1)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return s.roundedSurface(gtx, shapeSmall, s.theme.Colors.PrimaryContainer, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 2, Bottom: 2, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return s.layoutLabel(gtx, "AI", textLabelSmall, font.SemiBold, s.theme.Colors.OnPrimaryContainer, 1)
								})
							})
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Spacer{}.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						copyContent := parsed.responseText
						if copyContent == "" {
							copyContent = item.Text
						}
						if strings.TrimSpace(copyContent) == "" {
							return layout.Dimensions{}
						}
						return s.layoutMessageCopyButton(gtx, msgKey, copyContent)
					}),
				)
			}),
		}

		if parsed.hasThinking {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutThinkingBlock(gtx, key, parsed)
				})
			}))
		}

		if parsed.responseText != "" {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					if item.Streaming {
						return s.layoutLabel(gtx, streamingText(parsed.responseText), textBodyMedium, font.Normal, foreground, 6)
					}
					if len(parsed.responseText) > maxMarkdownRenderBytes {
						return s.layoutLargeMessage(gtx, key, parsed.responseText, foreground)
					}
					return s.layoutRichResponse(gtx, key, s.responseBlocks(key, parsed.responseText), foreground)
				})
			}))
		} else if parsed.hasThinking && !parsed.thinkingDone {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutLabel(gtx, "Thinking and reasoning…", textLabelMedium, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
				})
			}))
		}

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (s *Shell) layoutLargeMessage(gtx layout.Context, key conversationCacheKey, source string, foreground color.NRGBA) layout.Dimensions {
	buttons := s.largeMessageDisclosureButtons(key)
	expanded := s.conversationExpanded[key]
	if !expanded {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.layoutLabel(gtx, largeMessagePreview(source), textBodyMedium, font.Normal, foreground, largeMessagePreviewLines)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.layoutButton(gtx, &buttons.show, "Show full message", true, func() {
					s.conversationExpanded[key] = true
					s.conversationPage[key] = 0
				})
			}),
		)
	}

	page := s.conversationPage[key]
	pageCount := (len(source) + messagePageBytes - 1) / messagePageBytes
	if page < 0 {
		page = 0
	} else if page >= pageCount {
		page = pageCount - 1
	}
	s.conversationPage[key] = page
	text, _, end := largeMessageWindow(source, page)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutLabel(gtx, text, textBodyMedium, font.Normal, foreground, 0)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			label := "Part " + strconv.Itoa(page+1) + " of " + strconv.Itoa(pageCount)
			return s.layoutLabel(gtx, label, textLabelMedium, font.Medium, foreground, 1)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutButton(gtx, &buttons.previous, "Previous part", page > 0, func() {
						if s.conversationPage[key] > 0 {
							s.conversationPage[key]--
						}
					})
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Spacer{}.Layout(gtx)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutButton(gtx, &buttons.next, "Next part", end < len(source), func() {
						s.conversationPage[key]++
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return s.layoutButton(gtx, &buttons.collapse, "Show less", true, func() {
							s.conversationExpanded[key] = false
							s.conversationPage[key] = 0
						})
					})
				}),
			)
		}),
	)
}

func (s *Shell) largeMessageDisclosureButtons(key conversationCacheKey) *conversationDisclosureButtons {
	if s.conversationExpanded == nil {
		s.conversationExpanded = make(map[conversationCacheKey]bool)
	}
	if s.conversationPage == nil {
		s.conversationPage = make(map[conversationCacheKey]int)
	}
	if s.conversationExpandButtons == nil {
		s.conversationExpandButtons = make(map[conversationCacheKey]*conversationDisclosureButtons)
	}
	buttons := s.conversationExpandButtons[key]
	if buttons == nil {
		s.admitExpansionKey(key)
		buttons = new(conversationDisclosureButtons)
		s.conversationExpandButtons[key] = buttons
	}
	return buttons
}

func (s *Shell) admitExpansionKey(key conversationCacheKey) {
	if oldest, _, evicted := s.expansionOrder.Put(key, struct{}{}); evicted {
		delete(s.conversationExpandButtons, oldest)
		delete(s.toolOutputPages, oldest)
		delete(s.conversationExpanded, oldest)
		delete(s.conversationPage, oldest)
	}
}

func largeMessageWindow(source string, page int) (string, int, int) {
	return conversationcomponent.LargeMessageWindow(source, page)
}

func largeMessagePreview(source string) string {
	return conversationcomponent.LargeMessagePreview(source)
}

func (s *Shell) layoutJumpToBottomButton(gtx layout.Context) layout.Dimensions {
	return s.conversationUI.LayoutJumpToBottom(gtx, conversationcomponent.JumpChrome{
		SurfaceContainerHighest: s.theme.Colors.SurfaceContainerHighest,
		PrimaryContainer:        s.theme.Colors.PrimaryContainer, OutlineVariant: s.theme.Colors.OutlineVariant,
		Primary: s.theme.Colors.Primary, OnPrimaryContainer: s.theme.Colors.OnPrimaryContainer,
		Icon: func(gtx layout.Context, tint color.NRGBA) layout.Dimensions {
			return uikit.LayoutActionIcon(gtx, uikit.KindChevronDown, 14, tint)
		},
		Label: s.layoutLabel, RoundedSurface: s.roundedSurface, BorderSurface: s.roundedBorderSurface,
	}, func() {
		s.closePopovers()
		gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
		s.conversationUI.Timeline().ScrollToEnd = true
		s.conversationUI.Timeline().Position = layout.Position{}
		gtx.Execute(op.InvalidateCmd{})
	})
}

func (s *Shell) layoutMessageCopyButton(gtx layout.Context, keyStr, text string) layout.Dimensions {
	if s.messageCopyButtons == nil {
		s.messageCopyButtons = make(map[string]*widget.Clickable)
	}
	btn, ok := s.messageCopyButtons[keyStr]
	if !ok {
		pruneButtonMap(s.messageCopyButtons)
		btn = new(widget.Clickable)
		s.messageCopyButtons[keyStr] = btn
	}

	if btn.Clicked(gtx) {
		gtx.Execute(clipboard.WriteCmd{
			Type: "application/text",
			Data: io.NopCloser(strings.NewReader(text)),
		})
		if s.messageCopiedAt == nil {
			s.messageCopiedAt = make(map[string]time.Time)
		}
		s.messageCopiedAt[keyStr] = time.Now()
	}

	copied := false
	if s.messageCopiedAt != nil {
		if t, ok := s.messageCopiedAt[keyStr]; ok {
			if time.Since(t) < 2*time.Second {
				copied = true
			} else {
				delete(s.messageCopiedAt, keyStr)
			}
		}
	}

	btnText := "Copy"
	btnColor := s.theme.Colors.OnSurfaceVariant
	if copied {
		btnText = "Copied"
		btnColor = s.theme.Colors.OnSuccessContainer
	} else if btn.Hovered() {
		btnColor = s.theme.Colors.Primary
	}

	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 2, Bottom: 2, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if copied {
						return uikit.LayoutActionIcon(gtx, uikit.KindCheck, 12, btnColor)
					}
					return uikit.LayoutActionIcon(gtx, uikit.KindCopy, 12, btnColor)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return s.layoutLabel(gtx, btnText, textLabelSmall, font.Medium, btnColor, 1)
					})
				}),
			)
		})
	})
}

func (s *Shell) layoutUserRetryButton(gtx layout.Context, keyStr, text string) layout.Dimensions {
	if s.userRetryButtons == nil {
		s.userRetryButtons = make(map[string]*widget.Clickable)
	}
	btn, ok := s.userRetryButtons[keyStr]
	if !ok {
		pruneButtonMap(s.userRetryButtons)
		btn = new(widget.Clickable)
		s.userRetryButtons[keyStr] = btn
	}

	if btn.Clicked(gtx) {
		s.setComposerText(text)
		s.conversationUI.Editor().SetCaret(len(text), len(text))
		s.composerError = ""
		gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
	}

	btnColor := s.theme.Colors.OnSurfaceVariant
	if btn.Hovered() {
		btnColor = s.theme.Colors.Primary
	}

	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 2, Bottom: 2, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.LayoutActionIcon(gtx, uikit.KindCompose, 12, btnColor)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return s.layoutLabel(gtx, "Retry", textLabelSmall, font.Medium, btnColor, 1)
					})
				}),
			)
		})
	})
}
