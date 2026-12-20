//go:build desktop || desktop_gio

package shell

import (
	"fmt"
	"image"
	"image/color"
	"io"
	"strconv"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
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
	transcriptRowTool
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
// and subagent count: appends, front-pruning (retention), and history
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
	subagentsLen int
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
	// Subagent count (not just presence) is part of the key: replay delivers
	// several subagent upserts with no timeline change, and the cached rows'
	// summary/agentCount must track the live count, not the first arrival.
	subagentsLen := len(session.Subagents)
	cache := &s.transcriptCache
	if cache.valid && cache.sessionID == session.ID && cache.agentID == session.AgentID &&
		cache.timelineLen == len(timeline) && cache.firstID == firstID && cache.firstKind == firstKind &&
		cache.midID == midID && cache.midKind == midKind && cache.lastID == lastID && cache.lastKind == lastKind &&
		cache.subagentsLen == subagentsLen {
		return cache.rows
	}
	rows := buildTranscriptRows(session)
	*cache = transcriptRowsCache{
		valid: true, sessionID: session.ID, agentID: session.AgentID,
		timelineLen: len(timeline), firstID: firstID, firstKind: firstKind,
		midID: midID, midKind: midKind, lastID: lastID, lastKind: lastKind,
		subagentsLen: subagentsLen, rows: rows,
	}
	return rows
}

func (s *Shell) layoutConversation(gtx layout.Context, session desktopstate.SessionState, history controller.HistoryState) layout.Dimensions {
	return s.layoutConversationWithSnapshot(gtx, session, controller.Snapshot{HistoryState: history})
}

func (s *Shell) layoutConversationWithSnapshot(gtx layout.Context, session desktopstate.SessionState, snapshot controller.Snapshot) layout.Dimensions {
	region := image.Rectangle{Max: gtx.Constraints.Max}
	dims := layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return s.layoutTranscriptContent(gtx, session, snapshot)
		}),
	)
	if region.Empty() {
		region = image.Rectangle{Max: dims.Size}
	}
	if !region.Empty() {
		// Publish the transcript region as a native drop target. The input tag
		// is pass-through so it never blocks timeline scrolling, selection, or
		// per-message controls.
		dropClip := clip.Rect(region).Push(gtx.Ops)
		passStack := pointer.PassOp{}.Push(gtx.Ops)
		event.Op(gtx.Ops, &s.transcriptDropTag)
		passStack.Pop()
		dropClip.Pop()
	}
	return dims
}

func (s *Shell) layoutTranscriptContent(gtx layout.Context, session desktopstate.SessionState, snapshot controller.Snapshot) layout.Dimensions {
	history := snapshot.HistoryState
	rows := s.transcriptRows(session)
	return s.conversationUI.LayoutTranscript(gtx, conversationcomponent.TranscriptInput{
		Session: session, HistoryLoading: history == controller.HistoryStateLoading,
		OverlayOpen: func() bool {
			return s.hasComposerOverlayOpen()
		},
		MaxTextWidth: maxConversationTextWidth,
		Chrome: conversationcomponent.TranscriptChrome{
			Background: s.theme.Colors.Surface, SurfaceContainerLow: s.theme.Colors.SurfaceContainerLow, OnSurfaceVariant: s.theme.Colors.OnSurfaceVariant,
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
		pruneButtonMap(s.activityExpanded)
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
	summary := summarizeActivitySteps(tools, agents)
	running := false
	for _, tool := range tools {
		if isRunningToolStatus(tool.Status) {
			running = true
		}
	}
	for _, agent := range agents {
		if isRunningAgentStatus(agent.Status) {
			running = true
		}
	}
	elapsed := activityElapsed(tools, gtx.Now)

	chevron := uikit.KindChevronDown
	if !expanded {
		chevron = uikit.KindChevronRight
	}

	return uikit.Inset{Top: 2, Bottom: 2, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.Y = gtx.Dp(28)
					semantic.Button.Add(gtx.Ops)
					semantic.DescriptionOp("Activity: " + summary).Add(gtx.Ops)
					hoverBg := color.NRGBA{}
					if btn.Pressed() {
						hoverBg = s.theme.Colors.SurfaceContainerHigh
					} else if btn.Hovered() {
						hoverBg = s.theme.Colors.SurfaceContainerLow
					}
					return s.roundedSurface(gtx, shapeSmall, hoverBg, func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 4, Bottom: 4, Left: 2, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							children := []layout.FlexChild{
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.LayoutActionIcon(gtx, chevron, 11, s.theme.Colors.OnSurfaceVariant)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										if running {
											return s.layoutShimmerLabel(gtx, summary, textLabelSmall, font.Normal, 1)
										}
										return s.layoutLabel(gtx, summary, textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
									})
								}),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
							}
							if elapsed != "" {
								children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return s.layoutLabel(gtx, elapsed, textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
								}))
							}
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
						})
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
						return s.layoutToolItem(gtx, session.ID, index, tool, s.theme.Colors.OnSurface, true)
					}))
				}
				for _, agent := range agents {
					if rendered >= limit && !isRunningAgentStatus(agent.Status) {
						continue
					}
					rendered++
					body = append(body, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return s.layoutSubagentItem(gtx, session.ID, agent, true)
					}))
				}
				if steps > activityGroupPageSize && rendered < steps {
					pageBtn := s.activityButton(key + ":page")
					label := fmt.Sprintf("Show %d more steps", steps-rendered)
					if showAll {
						label = "Show less"
					}
					if pageBtn.Clicked(gtx) {
						if s.activityPageAll == nil {
							s.activityPageAll = make(map[string]bool)
						}
						pruneButtonMap(s.activityPageAll)
						s.activityPageAll[key] = !showAll
					}
					body = append(body, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return pageBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.Y = gtx.Dp(32)
							return uikit.Inset{Top: 4, Bottom: 4, Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, label, textLabelSmall, font.Medium, s.theme.Colors.Secondary, 1)
							})
						})
					}))
				} else if showAll && steps > activityGroupPageSize {
					pageBtn := s.activityButton(key + ":page")
					if pageBtn.Clicked(gtx) {
						if s.activityPageAll == nil {
							s.activityPageAll = make(map[string]bool)
						}
						pruneButtonMap(s.activityPageAll)
						s.activityPageAll[key] = false
					}
					body = append(body, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return pageBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.Y = gtx.Dp(32)
							return uikit.Inset{Top: 4, Bottom: 4, Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, "Show less", textLabelSmall, font.Medium, s.theme.Colors.Secondary, 1)
							})
						})
					}))
				}
				return uikit.Inset{Top: 2, Bottom: 6, Left: 2, Right: 0}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutLeftBorderBlock(gtx, 14, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx, body...)
					})
				})
			}),
		)
	})
}

func isRunningToolStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "running", "in_progress", "queued":
		return true
	}
	return false
}

func isRunningAgentStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "running", "farming", "roaming", "sticking", "queued":
		return true
	}
	return false
}

func summarizeActivitySteps(tools []desktopstate.TimelineItem, agents []desktopstate.SubagentState) string {
	explored, commands, edits, otherTools := 0, 0, 0, 0
	for _, tool := range tools {
		verb, _ := splitToolAction(tool.Title)
		switch strings.ToLower(verb) {
		case "read", "searched", "found", "listed":
			explored++
		case "ran":
			commands++
		case "edited", "wrote":
			edits++
		default:
			otherTools++
		}
	}
	parts := make([]string, 0, 5)
	if explored > 0 {
		parts = append(parts, fmt.Sprintf("Explored %d file%s", explored, pluralSuffix(explored)))
	}
	if commands > 0 {
		parts = append(parts, fmt.Sprintf("ran %d command%s", commands, pluralSuffix(commands)))
	}
	if edits > 0 {
		parts = append(parts, fmt.Sprintf("edited %d file%s", edits, pluralSuffix(edits)))
	}
	if otherTools > 0 {
		label := fmt.Sprintf("%d step%s", otherTools, pluralSuffix(otherTools))
		if len(parts) == 0 {
			label = fmt.Sprintf("Ran %d step%s", otherTools, pluralSuffix(otherTools))
		}
		parts = append(parts, label)
	}
	if len(agents) > 0 {
		parts = append(parts, fmt.Sprintf("%d subagent%s", len(agents), pluralSuffix(len(agents))))
	}
	if len(parts) == 0 {
		return activitySummary(len(tools), len(agents))
	}
	joined := strings.Join(parts, ", ")
	if joined[0] >= 'a' && joined[0] <= 'z' {
		joined = strings.ToUpper(joined[:1]) + joined[1:]
	}
	return joined
}

func activityElapsed(tools []desktopstate.TimelineItem, now time.Time) string {
	var earliest, latest time.Time
	running := false
	for _, tool := range tools {
		if !tool.StartedAt.IsZero() && (earliest.IsZero() || tool.StartedAt.Before(earliest)) {
			earliest = tool.StartedAt
		}
		if !tool.FinishedAt.IsZero() && (latest.IsZero() || tool.FinishedAt.After(latest)) {
			latest = tool.FinishedAt
		}
		if isRunningToolStatus(tool.Status) {
			running = true
		}
	}
	if earliest.IsZero() {
		return ""
	}
	if running && !now.IsZero() && (latest.IsZero() || latest.Before(now)) {
		latest = now
	}
	if latest.IsZero() || latest.Before(earliest) {
		return ""
	}
	seconds := int(latest.Sub(earliest) / time.Second)
	if seconds < 0 {
		seconds = 0
	}
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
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
		return uikit.Inset{Top: 12, Bottom: 4, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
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
					children := []layout.FlexChild{
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return s.roundedBorderSurface(gtx, shapeLarge, s.theme.Colors.SurfaceContainerLow, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.55), 1, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 9, Bottom: 9, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									if len(item.Text) > maxMarkdownRenderBytes {
										return s.layoutLargeMessage(gtx, itemKey, item.Text, s.theme.Colors.OnSurface)
									}
									return s.layoutLabel(gtx, item.Text, textChatBody, font.Normal, s.theme.Colors.OnSurface, 0)
								})
							})
						}),
					}
					if len(item.Attachments) > 0 {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return s.layoutUserAttachmentStrip(gtx, sessionID, item, index)
						}))
					}
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return s.layoutUserRetryButton(gtx, msgKey, item.Text)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutMessageCopyButton(gtx, msgKey, item.Text)
									})
								}),
							)
						})
					}))
					return layout.Flex{Axis: layout.Vertical, Alignment: layout.End}.Layout(gtx, children...)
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
		statusKey := strings.ToLower(strings.TrimSpace(item.Status))
		bg := s.theme.Colors.SurfaceContainerLow
		fg := s.theme.Colors.OnSurface
		iconColor := s.theme.Colors.Primary
		icon := uikit.KindInfo
		bodyColor := s.theme.Colors.OnSurfaceVariant
		lowerText := strings.ToLower(strings.TrimSpace(item.Text))
		switch {
		case strings.HasPrefix(lowerText, "prompt failed") || statusKey == "error" || statusKey == "failed":
			bg = uikit.InterpolateColor(s.theme.Colors.SurfaceContainerLow, s.theme.Colors.ErrorContainer, 0.30)
			fg = s.theme.Colors.OnSurface
			iconColor = s.theme.Colors.OnErrorContainer
			bodyColor = s.theme.Colors.OnSurfaceVariant
			icon = uikit.KindWarning
		case statusKey == "warning":
			bg = uikit.InterpolateColor(s.theme.Colors.SurfaceContainerLow, s.theme.Colors.WarningContainer, 0.30)
			fg = s.theme.Colors.OnSurface
			iconColor = s.theme.Colors.OnWarningContainer
			bodyColor = s.theme.Colors.OnSurfaceVariant
			icon = uikit.KindWarning
		case statusKey == "thought":
			bg, fg, iconColor, bodyColor = s.theme.Colors.SurfaceContainerLowest, s.theme.Colors.Tertiary, s.theme.Colors.Tertiary, s.theme.Colors.OnSurfaceVariant
			icon = uikit.KindStar
		case statusKey == "plan" || statusKey == "removed":
			icon = uikit.KindCompose
		case statusKey == "completed":
			iconColor = s.theme.Colors.OnSuccessContainer
			icon = uikit.KindCheck
		case statusKey == "in_progress", statusKey == "running":
			icon = uikit.KindBolt
		case statusKey == "cancelled", statusKey == "canceled":
			icon = uikit.KindClose
		}
		return uikit.Inset{Top: 4, Bottom: 4, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return s.roundedSurface(gtx, shapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
				semantic.DescriptionOp(conversationItemDescription(descriptionItem)).Add(gtx.Ops)
				return uikit.Inset{Top: 8, Bottom: 8, Left: 10, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					title := strings.TrimSpace(item.Title)
					if title == "" && strings.TrimSpace(item.Text) != "" {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.LayoutActionIcon(gtx, icon, 14, iconColor)
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return s.layoutLabel(gtx, item.Text, textBodyMedium, font.Medium, fg, 0)
								})
							}),
						)
					}
					children := []layout.FlexChild{
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.LayoutActionIcon(gtx, icon, 14, iconColor)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutLabel(gtx, title, textLabelMedium, font.SemiBold, fg, 1)
									})
								}),
							)
						}),
					}
					if text := strings.TrimSpace(item.Text); text != "" && text != title {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, text, textBodySmall, font.Normal, bodyColor, 0)
							})
						}))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
				})
			})
		})
	}

	// Assistant message
	key := makeConversationCacheKey(sessionID, index, item)
	parsed := s.parsedThinkingRev(key, item.Text, item.Rev)
	if !item.Streaming && parsed.hasThinking && !parsed.thinkingDone {
		// Stop the infinite Thinking… shimmer if a completed message ended
		// with an unclosed <think> tag, while keeping the text in its
		// collapsible reasoning block.
		parsed.thinkingDone = true
	}
	foreground := s.theme.Colors.OnSurface

	return uikit.Inset{Top: 8, Bottom: 12, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.DescriptionOp(s.conversationDescription(key, descriptionItem)).Add(gtx.Ops)
		children := make([]layout.FlexChild, 0, 3)

		if parsed.hasThinking {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.layoutThinkingBlock(gtx, key, parsed, item)
			}))
		}

		if parsed.responseText != "" {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				topInset := unit.Dp(0)
				if parsed.hasThinking {
					topInset = 2
				}
				return uikit.Inset{Top: topInset}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					if item.Streaming {
						text := strings.ReplaceAll(streamingText(parsed.responseText), "\t", "    ")
						return s.layoutRichResponse(gtx, key, s.responseBlocks(key, text), foreground)
					}
					if len(parsed.responseText) > maxMarkdownRenderBytes {
						return s.layoutLargeMessage(gtx, key, parsed.responseText, foreground)
					}
					return s.layoutRichResponse(gtx, key, s.responseBlocks(key, parsed.responseText), foreground)
				})
			}))
		}

		if !item.Streaming {
			copyContent := parsed.responseText
			if !parsed.hasThinking && copyContent == "" {
				copyContent = item.Text
			}
			if strings.TrimSpace(copyContent) != "" {
				msgKey := conversationButtonKey(sessionID, "asst", index, item)
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return s.layoutMessageCopyButton(gtx, msgKey, copyContent)
							}),
						)
					})
				}))
			}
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
		SurfaceContainerHigh:    s.theme.Colors.SurfaceContainerHighest,
		SurfaceContainerHighest: uikit.InterpolateColor(s.theme.Colors.SurfaceContainerHighest, s.theme.Colors.OnSurfaceVariant, 0.14),
		OutlineVariant:          uikit.InterpolateColor(s.theme.Colors.OutlineVariant, s.theme.Colors.OnSurfaceVariant, 0.30),
		OnSurface:               s.theme.Colors.OnSurface,
		OnSurfaceVariant:        s.theme.Colors.OnSurface,
		Icon: func(gtx layout.Context, tint color.NRGBA) layout.Dimensions {
			return uikit.LayoutActionIcon(gtx, uikit.KindChevronDown, 15, tint)
		},
		BorderSurface: s.roundedBorderSurface,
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

	now := gtx.Now
	if now.IsZero() {
		now = time.Now()
	}
	if btn.Clicked(gtx) {
		gtx.Execute(clipboard.WriteCmd{
			Type: "application/text",
			Data: io.NopCloser(strings.NewReader(text)),
		})
		if s.messageCopiedAt == nil {
			s.messageCopiedAt = make(map[string]time.Time)
		}
		s.messageCopiedAt[keyStr] = now
		gtx.Execute(op.InvalidateCmd{At: now.Add(2 * time.Second)})
	}

	copied := false
	if s.messageCopiedAt != nil {
		if t, ok := s.messageCopiedAt[keyStr]; ok {
			if resetAt := t.Add(2 * time.Second); now.Before(resetAt) {
				copied = true
				gtx.Execute(op.InvalidateCmd{At: resetAt})
			} else {
				delete(s.messageCopiedAt, keyStr)
			}
		}
	}

	icon := uikit.KindCopy
	color := s.theme.Colors.OnSurfaceVariant
	description := "Copy message"
	if copied {
		icon = uikit.KindCheck
		color = s.theme.Colors.OnSuccessContainer
		description = "Copied"
	}
	return s.layoutGhostIconAction(gtx, btn, icon, description, color)
}

func (s *Shell) layoutGhostIconAction(gtx layout.Context, button *widget.Clickable, icon uikit.IconKind, description string, tint color.NRGBA) layout.Dimensions {
	size := gtx.Dp(26)
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(description).Add(gtx.Ops)
	background := color.NRGBA{}
	foreground := tint
	if button.Pressed() {
		background = s.theme.Colors.SurfaceContainerHighest
		foreground = s.theme.Colors.OnSurface
	} else if button.Hovered() {
		background = s.theme.Colors.SurfaceContainerHigh
		foreground = s.theme.Colors.OnSurface
	}
	return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(size, size)
		gtx.Constraints.Max = image.Pt(size, size)
		content := func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return uikit.LayoutActionIcon(gtx, icon, 14, foreground)
			})
		}
		if background.A > 0 {
			return s.roundedSurface(gtx, shapeFull, background, content)
		}
		return content(gtx)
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

	return s.layoutGhostIconAction(gtx, btn, uikit.KindCompose, "Retry prompt", s.theme.Colors.OnSurfaceVariant)
}
