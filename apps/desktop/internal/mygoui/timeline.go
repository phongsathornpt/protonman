//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

// Shared chat timeline motion tokens (GPU-composited paint/pose, reduced-motion safe).
var (
	timelineFollowAnim = ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut}
	timelineHoverAnim  = &ui.Transition{
		Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut},
		Colors:    true,
	}
	timelineChevronAnim = &ui.Transition{
		Animation: ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut},
		Pose:      true,
	}
	timelineFoldAnim = &ui.Transition{
		Animation:    ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut},
		ExitDuration: 110 * time.Millisecond,
		ExitEase:     ui.EaseIn,
		Opacity:      true,
		Pose:         true,
	}
	timelineWorkingAnim = &ui.Transition{
		Animation:    ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut},
		ExitDuration: 120 * time.Millisecond,
		ExitEase:     ui.EaseIn,
		Opacity:      true,
		Pose:         true,
	}
	timelinePillAnim = &ui.Transition{
		Animation:    ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut},
		ExitDuration: 120 * time.Millisecond,
		ExitEase:     ui.EaseIn,
		Opacity:      true,
		Pose:         true,
		Colors:       true,
	}
)

func disclosureChevron(open bool, size float32, color s.Color) {
	deg := float32(0)
	if open {
		deg = 90
	}
	ui.Box().
		Style(s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Rotate(deg), ui.Animate(timelineChevronAnim)).
		Children(func() {
			icon("i-chev-right", size, color)
		})
}

func statusGlyph(st *appStore, tok CatppuccinTokens, status string, size float32) {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "completed", "done", "ok", "success":
		icon("i-check-circle", size, tok.Success)
	case "failed", "error", "denied", "cancelled":
		icon("i-x-circle", size, tok.Danger)
	case "running", "in_progress", "working":
		spinner(size)
	case "pending", "queued":
		icon("i-clock", size, tok.Faint)
	default:
		statusDot(st, status, max(6, size-4))
	}
}

func renderTimeline(st *appStore) {
	scroller := ui.NewScrollState()
	hasItems := ui.NewMemo(func() bool {
		return len(st.vm.Get().Timeline) > 0
	})
	items := ui.NewMemoFunc(func() []model.TimelineEntry {
		vm := st.vm.Get()
		tl := vm.Timeline
		if vm.SessionBusy && len(tl) > 0 && vm.NewerTimelineItems == 0 {
			last := tl[len(tl)-1]
			streamingNow := last.Streaming || (last.Kind == "thinking" && last.ThinkActive)
			if !streamingNow {
				out := make([]model.TimelineEntry, len(tl)+1)
				copy(out, tl)
				out[len(tl)] = model.TimelineEntry{ID: "__working__", Kind: "working"}
				return out
			}
		}
		return tl
	}, nil)

	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		// Non-overlapping "Load earlier" strip shown when older retained history exists.
		ui.Show(func() bool {
			return st.vm.Get().HiddenTimelineItems > 0
		}, func() {
			ui.Row().
				Style(s.Width(s.Fill), s.Padding(6, 20), s.Justify(s.Center), s.NoShrink(true)).
				Children(func() {
					ui.Dynamic(func() {
						vm := st.vm.Get()
						hiddenCount := vm.HiddenTimelineItems
						if hiddenCount <= 0 {
							return
						}
						pillButton(st, fmt.Sprintf("Load earlier (%d hidden)", hiddenCount), false, func() {
							curLimit := st.timelineLimit.Peek()
							if curLimit < desktopview.MaxTimelinePageSize {
								next := curLimit + desktopview.DefaultTimelinePageSize
								if next > desktopview.MaxTimelinePageSize {
									next = desktopview.MaxTimelinePageSize
								}
								st.timelineLimit.Set(next)
							} else {
								maxOffset := max(0, vm.TotalTimelineItems-curLimit)
								nextOff := st.timelineOffset.Peek() + desktopview.DefaultTimelinePageSize
								if nextOff > maxOffset {
									nextOff = maxOffset
								}
								st.timelineOffset.Set(nextOff)
								st.timelineFollow.Set(false)
								scroller.ScrollTo(0, 0)
							}
							st.syncNow()
						})
					})
				})
		})

		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Show(hasItems, func() {
				// Retained virtualized list stays mounted across streaming tokens.
				listEl := ui.List(items, func(e model.TimelineEntry) string {
					if e.ID != "" {
						return e.ID
					}
					return fmt.Sprintf("idx:%d:%s:%s", e.AbsIndex, e.Kind, desktopview.FirstLinePreview(e.Text, 24))
				}, func(e model.TimelineEntry, _ ui.ListRow) {
					ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(4, 20)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.MaxWidth(820)).Children(func() {
							ui.Dynamic(func() {
								tok := st.tokens.Get()
								vm := st.vm.Get()
								renderTimelineEntry(st, tok, vm.Subagents, e)
							})
						})
					})
				}).
					FollowEnd().
					FollowAnimation(timelineFollowAnim)
				listEl.TrackScroll(scroller).Style(s.Width(s.Fill), s.Height(s.Fill))
				st.mu.Lock()
				st.holdTimeline = func() {
					listEl.HoldPlace()
				}
				st.mu.Unlock()

				// Floating jump/load-newer strip when paged into history or scrolled up.
				ui.Show(func() bool {
					return st.vm.Get().NewerTimelineItems > 0 || (scroller.MaxY() > 0 && scroller.Y()+48 < scroller.MaxY())
				}, func() {
					ui.Row().
						Style(
							s.Position(s.Absolute), s.Bottom(12), s.Left(0), s.Right(0), s.Justify(s.Center), s.Gap(8),
							s.Enter(s.Opacity(0), s.Translate(0, 8)),
							s.Exit(s.Opacity(0), s.Translate(0, 6)),
							ui.Animate(timelinePillAnim),
						).
						Children(func() {
							ui.Dynamic(func() {
								tok := st.tokens.Get()
								newer := st.vm.Get().NewerTimelineItems
								floatingBtn := func(label, iconID string, onClick func()) {
									ui.Row().
										Label(label).
										Role(ui.RoleButton).
										Style(s.Padding(6, 12), s.Radius(radiusXL), s.Background(tok.SurfaceHighest), s.BorderWidth(1), s.BorderColor(tok.Outline), s.Align(s.Center), s.Gap(5), s.Cursor(s.CursorPointer), s.Hover(s.Background(tok.PrimaryContainer)), ui.Animate(timelineHoverAnim)).
										OnClick(onClick).
										Children(func() {
											if iconID != "" {
												icon(iconID, 12, tok.FG)
											}
											ui.Text(label).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(tok.FG), s.NoWrap(true))
										})
								}
								if newer > 0 {
									floatingBtn(fmt.Sprintf("Load newer (%d)", newer), "i-chev-down", func() {
										nextOff := st.timelineOffset.Peek() - desktopview.DefaultTimelinePageSize
										if nextOff <= 0 {
											nextOff = 0
											st.timelineFollow.Set(true)
										}
										st.timelineOffset.Set(nextOff)
										st.syncNow()
									})
									floatingBtn("Jump to latest", "i-chev-down", func() {
										st.timelineOffset.Set(0)
										st.timelineFollow.Set(true)
										st.syncNow()
										scroller.ScrollTo(0, scroller.MaxY())
										st.scrollBottomTick.Update(func(n int) int { return n + 1 })
									})
									return
								}
								floatingBtn("Jump to bottom", "i-chev-down", func() {
									st.timelineFollow.Set(true)
									scroller.ScrollTo(0, scroller.MaxY())
									st.scrollBottomTick.Update(func(n int) int { return n + 1 })
								})
							})
						})
				})
			}, func() {
				ui.Dynamic(func() {
					vm := st.vm.Get()
					tok := st.tokens.Get()
					if vm.HistoryLoading || vm.CreatingSession {
						msg := "Loading conversation…"
						if vm.CreatingSession {
							msg = "Creating conversation…"
						}
						ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(28, 24)).Children(func() {
							ui.Column().Style(s.Width(s.Fill), s.MaxWidth(640), s.Gap(14)).Children(func() {
								ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
									spinner(spinnerLG)
									ui.Text(msg).Style(s.FontSize(12.5), s.TextColor(tok.Muted))
								})
								for _, w := range []float32{220, 420, 340, 260} {
									ui.Box().Style(s.Width(w), s.MaxWidth(s.Fill), s.Height(12), s.Radius(6), s.Background(tok.SurfaceHigh))
								}
							})
						})
						return
					}
					heroIcon := "i-agent-protonman"
					heroName := "Protonman"
					if vm.ActiveAgent != nil {
						heroIcon = agentIconID(vm.ActiveAgent.ID)
						heroName = model.NonEmpty(vm.ActiveAgent.DisplayName, heroName)
					}
					ui.Column().Style(styleFull, s.Align(s.Center), s.Justify(s.Center), s.Gap(12), s.Padding(24)).Children(func() {
						icon(heroIcon, 30, tok.Primary)
						ui.Text("Start a conversation").Style(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(tok.FG))
						ui.Text("Ask "+heroName+" to inspect code, make edits, run tests, or delegate to specialist agents.").
							Style(s.FontSize(12.5), s.TextColor(tok.Muted), s.TextAlign(s.Center))
						ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.Center), s.PaddingTop(6)).Children(func() {
							for _, prompt := range []string{
								"Explain this repository structure",
								"Find potential bugs in recent changes",
								"Write unit tests for the active package",
							} {
								prompt := prompt
								pillButton(st, prompt, false, func() {
									st.composerText.Set(prompt)
									st.composerFocusPending.Set(true)
								})
							}
						})
					})
				})
			})
		})
	})
}

func renderLiveSubagentsDock(st *appStore) {
	ui.Dynamic(func() {
		vm := st.vm.Get()
		tok := st.tokens.Get()
		activeSAs := model.ActiveSubagents(vm.Subagents)
		if vm.View != "session" || len(activeSAs) == 0 {
			return
		}
		_ = st.toolRev.Get()
		open := st.isToolOpen("live-subagents-dock", true)
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(0, 20, 6, 20), s.NoShrink(true)).Children(func() {
			ui.Column().Style(
				s.Width(s.Fill), s.MaxWidth(820),
				s.Radius(radiusMD),
				s.Background(tok.SurfaceLow),
				s.BorderWidth(1), s.BorderColor(tok.OutlineVar),
				s.Overflow(s.Clip),
			).Children(func() {
				ui.Row().
					Label("Toggle running subagents").
					Role(ui.RoleButton).
					Style(s.Width(s.Fill), s.Padding(6, 10), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Cursor(s.CursorPointer), s.Hover(s.Background(tok.SurfaceHigh)), ui.Animate(timelineHoverAnim)).
					OnClick(func() { st.toggleToolOpen("live-subagents-dock", open) }).
					Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(7)).Children(func() {
							disclosureChevron(open, 11, tok.Faint)
							spinner(spinnerMD)
							ui.Textf("%s running", model.Plural(len(activeSAs), "subagent", "subagents")).
								Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(tok.FG))
						})
						badgePill(st, "live", "warn")
					})
				if open {
					ui.Column().Style(
						s.Width(s.Fill), s.Padding(4, 10, 8, 10), s.Gap(4), s.BorderWidth(1, 0, 0, 0), s.BorderColor(tok.BorderSubtle),
						s.Enter(s.Opacity(0), s.Translate(0, -4)),
						s.Exit(s.Opacity(0), s.Translate(0, -2)),
						ui.Animate(timelineFoldAnim),
					).Children(func() {
						for _, sa := range activeSAs {
							detail := sa.Summary
							if len(sa.Steps) > 0 {
								detail = sa.Steps[len(sa.Steps)-1].Title
							}
							if detail == "" {
								detail = sa.Status
							}
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(2, 0)).Children(func() {
								badgePill(st, model.SubagentProfileCode(sa.Profile), "accent")
								ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
									ui.Text(model.NonEmpty(sa.Task, sa.ID)).Style(s.FontSize(11.5), s.TextColor(tok.FG), styleTruncate)
								})
								ui.Box().Style(s.NoShrink(true), s.MaxWidth(220), s.Overflow(s.Clip)).Children(func() {
									ui.Text(detail).Style(s.FontSize(11), s.TextColor(tok.Faint), styleTruncate)
								})
							})
						}
					})
				}
			})
		})
	})
}

func resolveSubagentProfile(e model.TimelineEntry, subagents []model.SubagentView) string {
	for _, sa := range subagents {
		if sa.ID != "" && sa.ID == e.ID {
			return sa.Profile
		}
		if sa.Task != "" && e.Title != "" && strings.Contains(strings.ToLower(sa.Task), strings.ToLower(e.Title)) {
			return sa.Profile
		}
	}
	return ""
}

func renderTimelineEntry(st *appStore, tok CatppuccinTokens, subagents []model.SubagentView, e model.TimelineEntry) {
	switch e.Kind {
	case "working":
		agentName := "Protonman"
		if vm := st.vm.Peek(); vm.ActiveAgent != nil && strings.TrimSpace(vm.ActiveAgent.DisplayName) != "" {
			agentName = vm.ActiveAgent.DisplayName
		}
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(10, 2), s.Align(s.Center), s.Gap(8),
			s.Enter(s.Opacity(0), s.Translate(0, 6)),
			s.Exit(s.Opacity(0)),
			ui.Animate(timelineWorkingAnim),
		).Children(func() {
			spinner(spinnerMD)
			ui.Text(agentName+" is thinking…").Style(s.FontSize(12), s.TextColor(tok.Muted))
		})
	case "user":
		renderUserEntry(st, tok, e)
	case "assistant":
		renderAssistantEntry(st, tok, e)
	case "activity-group":
		renderActivityGroup(st, tok, subagents, e)
	case "thinking":
		renderThinkingDisclosure(st, tok, e.ID, e.Thinking, e.ThinkActive, e.Duration)
	case "tool", "tool-group":
		if len(e.GroupTools) > 0 {
			for i, step := range e.GroupTools {
				renderToolStepCard(st, tok, fmt.Sprintf("%s-%d", e.ID, i), step, e.Streaming)
			}
		} else {
			renderToolStepCard(st, tok, e.ID, model.ToolStepView{
				Title:  e.Title,
				Verb:   e.Title,
				Status: e.Status,
				Text:   e.Text,
			}, e.Streaming)
		}
	case "historical_tool":
		renderHistoricalToolRow(st, tok, e)
	case "plan":
		renderPlanCard(st, tok, e)
	case "compaction":
		renderStatusBanner(tok, model.TimelineEntry{
			Title:  model.NonEmpty(e.Title, "Context compaction"),
			Text:   model.NonEmpty(e.Text, "Earlier messages were compacted to stay within context limits."),
			Status: "info",
		})
	case "subagent":
		renderSubagentCard(st, tok, model.SubagentView{
			ID:      e.ID,
			Profile: resolveSubagentProfile(e, subagents),
			Task:    e.Title,
			Summary: e.Text,
			Status:  e.Status,
		}, e.ID)
	case "status":
		renderStatusBanner(tok, e)
	default:
		if strings.TrimSpace(e.Text) != "" {
			ui.Text(e.Text).Style(s.FontSize(12.5), s.TextColor(tok.Muted), s.Padding(4, 0))
		}
	}
}

func renderPlanCard(st *appStore, tok CatppuccinTokens, e model.TimelineEntry) {
	done := 0
	for _, td := range e.TodoItems {
		if td.Status == "completed" {
			done++
		}
	}
	pct := 0
	if len(e.TodoItems) > 0 {
		pct = done * 100 / len(e.TodoItems)
	}
	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(12, 14),
		s.Radius(radiusLG),
		s.Background(tok.SurfaceContainer),
		s.BorderWidth(1),
		s.BorderColor(tok.OutlineVar),
		s.Gap(8),
	).Children(func() {
		ui.Row().Style(styleRowBetween).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				icon("i-checks", 13, tok.Primary)
				ui.Text(model.NonEmpty(e.Title, "Plan")).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(tok.FG))
			})
			if len(e.TodoItems) > 0 {
				badgePill(st, fmt.Sprintf("%d/%d done", done, len(e.TodoItems)), "accent")
			}
		})
		if len(e.TodoItems) > 0 {
			ui.Box().Style(s.Width(s.Fill), s.Height(4), s.Radius(2), s.Background(tok.SurfaceHigh), s.Overflow(s.Clip)).Children(func() {
				if pct > 0 {
					ui.Box().Style(s.Width(s.Percent(float32(pct))), s.Height(4), s.Radius(2), s.Background(tok.Primary))
				}
			})
		}
		ui.Column().Style(s.Gap(5)).Children(func() {
			for _, td := range e.TodoItems {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					statusGlyph(st, tok, td.Status, 12)
					fg := tok.Muted
					if td.Status == "completed" {
						fg = tok.Faint
					} else if td.Status == "in_progress" {
						fg = tok.FG
					}
					ui.Text(td.Text).Style(s.FontSize(12), s.TextColor(fg), s.LineHeight(1.4))
				})
			}
		})
	})
}

func renderUserEntry(st *appStore, tok CatppuccinTokens, e model.TimelineEntry) {
	displayText := stripAttachedMarker(e.Text, e.Attachments)
	hasText := strings.TrimSpace(displayText) != ""
	hasAtts := len(e.Attachments) > 0
	if !hasText && !hasAtts {
		return
	}
	padV, padH := float32(10), float32(14)
	bg := tok.SurfaceHigh
	if !hasText && hasAtts {
		padV, padH = 8, 8
		bg = tok.SurfaceLow
	}
	bubbleStyle := []s.Attr{
		s.MaxWidth(640),
		s.Padding(padV, padH),
		s.Radius(radiusXL),
		s.Background(bg),
		s.BorderWidth(1),
		s.BorderColor(tok.OutlineVar),
		s.Gap(8),
	}
	if !hasText && len(e.Attachments) == 1 {
		w, _ := singleThumbSize(e.Attachments[0])
		bubbleStyle = append(bubbleStyle, s.Width(w+padH*2+2))
	}
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Padding(8, 0)).Children(func() {
		ui.Column().Style(s.Align(s.End), s.Gap(4)).Children(func() {
			bubble := ui.Column().Style(bubbleStyle...)
			if hasText {
				bubble = bubble.ContextMenu(func(m *ui.Menu) {
					m.Item("Copy message").OnClick(func() {
						st.copyText(displayText, "message")
					})
				})
			}
			bubble.Children(func() {
				if hasAtts {
					renderUserAttachmentGrid(st, tok, e.Attachments)
				}
				if hasText {
					ui.Text(displayText).Style(s.FontSize(13), s.TextColor(tok.FG), s.LineHeight(1.5)).Selectable()
				}
			})
			if hasText {
				ui.Row().
					Label("Copy message").
					Role(ui.RoleButton).
					Style(s.Padding(2, 6), s.Radius(radiusSM), s.Align(s.Center), s.Gap(4), s.Cursor(s.CursorPointer), s.Hover(s.Background(tok.SurfaceHigh))).
					OnClick(func() { st.copyText(displayText, "message") }).
					Children(func() {
						icon("i-copy", 11, tok.Faint)
						ui.Text("Copy").Style(s.FontSize(11), s.TextColor(tok.Faint))
					})
			}
		})
	})
}

func renderAssistantEntry(st *appStore, tok CatppuccinTokens, e model.TimelineEntry) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(8, 2), s.Gap(8)).Children(func() {
		if strings.TrimSpace(e.Thinking) != "" {
			renderThinkingDisclosure(st, tok, e.ID+":think", e.Thinking, e.ThinkActive, e.Duration)
		}
		if e.Streaming && strings.TrimSpace(e.Text) == "" && strings.TrimSpace(e.Thinking) == "" {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Padding(4, 0)).Children(func() {
				spinner(spinnerMD)
				ui.Text("Working…").Style(s.FontSize(12.5), s.TextColor(tok.Muted))
			})
		}
		if strings.TrimSpace(e.Text) != "" {
			opts := buildMarkdownOptions(st, tok)
			md := ui.Column().
				Style(s.Width(s.Fill)).
				ContextMenu(func(m *ui.Menu) {
					m.Item("Copy message").OnClick(func() {
						st.copyText(e.Text, "message")
					})
				}).
				Selectable()
			md.Children(func() {
				if e.Streaming {
					markdown.Stream(e.Text, false, opts)
				} else {
					markdown.View(e.Text, opts)
				}
			})
		}
		if !e.Streaming && strings.TrimSpace(e.Text) != "" {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Row().
					Label("Copy response").
					Role(ui.RoleButton).
					Style(s.Padding(3, 7), s.Radius(radiusSM), s.Align(s.Center), s.Gap(4), s.Cursor(s.CursorPointer), s.Hover(s.Background(tok.SurfaceHigh))).
					OnClick(func() { st.copyText(e.Text, "response") }).
					Children(func() {
						icon("i-copy", 11, tok.Faint)
						ui.Text("Copy").Style(s.FontSize(11), s.TextColor(tok.Faint))
					})
				if e.Duration != "" {
					ui.Row().Tooltip("Turn duration: "+e.Duration).Style(s.Align(s.Center), s.Gap(4)).Children(func() {
						icon("i-clock", 11, tok.Faint)
						ui.Text(e.Duration).Style(s.FontSize(11), s.Font(fontMono), s.TextColor(tok.Faint))
					})
				}
			})
		}
	})
}

func redundantToolTarget(verb, target string) bool {
	t := strings.TrimSpace(target)
	if t == "" {
		return true
	}
	if strings.EqualFold(t, strings.TrimSpace(verb)) {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(verb)) {
	case "list":
		return strings.EqualFold(t, "ls")
	case "read":
		return strings.EqualFold(t, "read")
	case "subagent":
		return strings.EqualFold(t, "subagent")
	case "grep", "searched":
		return strings.EqualFold(t, "grep")
	case "find":
		return strings.EqualFold(t, "find")
	case "git":
		return strings.EqualFold(t, "git")
	default:
		return false
	}
}

func toolStepIconColor(tok CatppuccinTokens, step model.ToolStepView) s.Color {
	switch strings.ToLower(strings.TrimSpace(step.Status)) {
	case "failed", "error", "denied":
		return tok.Danger
	}
	if step.DiffAdd > 0 || step.DiffDel > 0 {
		return tok.Success
	}
	switch step.Verb {
	case "Edited", "Write", "Patch", "Restore":
		return tok.Success
	default:
		return tok.Muted
	}
}

func cleanToolOutputPreview(raw string) string {
	if !strings.Contains(raw, "<background-result") {
		return raw
	}
	lines := strings.Split(raw, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "The subagent is working in the background") {
			if idx := strings.Index(trim, "<background-result"); idx >= 0 {
				trim = strings.TrimSpace(trim[:idx])
				if trim != "" {
					kept = append(kept, trim)
				}
				continue
			}
		}
		if strings.HasPrefix(trim, "<background-result") || strings.HasPrefix(trim, "</background-result") {
			continue
		}
		if strings.HasPrefix(trim, "DO NOT sleep, poll, proactively check") {
			continue
		}
		kept = append(kept, line)
	}
	cleaned := strings.TrimSpace(strings.Join(kept, "\n"))
	if cleaned == "" {
		return raw
	}
	return cleaned
}

func renderActivityGroup(st *appStore, tok CatppuccinTokens, subagents []model.SubagentView, e model.TimelineEntry) {
	summary := e.GroupSummary
	if summary == "" {
		summary = fmt.Sprintf("%d steps", len(e.GroupSteps))
	}
	defaultOpen := e.GroupActive || e.GroupFailed > 0
	ui.Dynamic(func() {
		_ = st.toolRev.Get()
		open := st.isToolOpen(e.ID, defaultOpen)
		headerColor := tok.Muted
		if e.GroupActive {
			headerColor = tok.Primary
		} else if e.GroupFailed > 0 {
			headerColor = tok.Danger
		}
		ui.Column().Style(s.Width(s.Fill), s.Margin(2, 0), s.Gap(2)).Children(func() {
			ui.Row().
				Label("Toggle activity group: "+summary).
				Role(ui.RoleButton).
				Style(
					s.Width(s.Fill),
					s.Padding(3, 6),
					s.Margin(0, -6),
					s.Radius(radiusSM),
					s.Align(s.Center),
					s.Gap(7),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(tok.SurfaceLow)),
					ui.Animate(timelineHoverAnim),
				).
				OnClick(func() { st.toggleToolOpen(e.ID, open) }).
				Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(7), s.Grow(1), s.MinWidth(0)).Children(func() {
						if e.GroupActive {
							spinner(spinnerSM)
						} else if e.GroupFailed > 0 {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(tok.Danger), s.NoShrink(true))
						} else {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(tok.Success), s.NoShrink(true))
						}
						ui.Box().Style(s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
							ui.Text(summary).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(headerColor), styleTruncate)
						})
						if e.GroupDiffAdd > 0 || e.GroupDiffDel > 0 {
							ui.Row().Style(s.Gap(4), s.NoShrink(true)).Children(func() {
								if e.GroupDiffAdd > 0 {
									ui.Textf("+%d", e.GroupDiffAdd).Style(s.FontSize(11), s.Font(fontMono), s.FontWeight(s.Semibold), s.TextColor(tok.Success), s.NoWrap(true))
								}
								if e.GroupDiffDel > 0 {
									ui.Textf("-%d", e.GroupDiffDel).Style(s.FontSize(11), s.Font(fontMono), s.FontWeight(s.Semibold), s.TextColor(tok.Danger), s.NoWrap(true))
								}
							})
						}
						if e.GroupFailed > 0 {
							badgePill(st, fmt.Sprintf("%d failed", e.GroupFailed), "danger")
						}
						if !open && e.GroupActive && e.GroupLive != "" {
							ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
								ui.Text("· "+e.GroupLive).Style(s.FontSize(11.5), s.TextColor(tok.Primary), styleTruncate)
							})
						} else if e.GroupMeta != "" {
							ui.Text("· "+e.GroupMeta).Style(s.FontSize(11), s.TextColor(tok.Faint), s.NoWrap(true), s.NoShrink(true))
						}
					})
					ui.Row().Style(s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
						if e.Duration != "" {
							ui.Text("("+e.Duration+")").Style(s.FontSize(11), s.Font(fontMono), s.TextColor(tok.Faint), s.NoWrap(true))
						}
						disclosureChevron(open, 11, tok.Faint)
					})
				})
			if open {
				ui.Column().Style(
					s.Width(s.Fill),
					s.MarginLeft(3),
					s.Padding(2, 0, 2, 14),
					s.BorderWidth(0, 0, 0, 1),
					s.BorderColor(tok.OutlineVar),
					s.Gap(2),
					s.Enter(s.Opacity(0), s.Translate(0, -4)),
					s.Exit(s.Opacity(0), s.Translate(0, -2)),
					ui.Animate(timelineFoldAnim),
				).Children(func() {
					for _, child := range e.GroupSteps {
						renderTimelineEntry(st, tok, subagents, child)
					}
				})
			}
		})
	})
}

func renderThinkingDisclosure(st *appStore, tok CatppuccinTokens, id, text string, active bool, duration string) {
	label := "Thought"
	if active {
		label = "Thinking…"
	}
	ui.Dynamic(func() {
		_ = st.toolRev.Get()
		open := st.isToolOpen(id, active)
		ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
			ui.Row().
				Label("Toggle "+label).
				Role(ui.RoleButton).
				Style(
					s.Width(s.Fill),
					s.Padding(3, 6),
					s.Margin(0, -6),
					s.Radius(radiusSM),
					s.Gap(7),
					s.Align(s.Center),
					s.Justify(s.SpaceBetween),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(tok.SurfaceLow)),
					ui.Animate(timelineHoverAnim),
				).
				OnClick(func() { st.toggleToolOpen(id, open) }).
				Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(7), s.Grow(1), s.MinWidth(0)).Children(func() {
						if active {
							spinner(spinnerSM)
						} else {
							icon("i-spark", 11, tok.Primary)
						}
						ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tok.Muted), s.NoWrap(true))
						if !open && strings.TrimSpace(text) != "" {
							preview := desktopview.FirstLinePreview(text, 72)
							ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
								ui.Text(preview).Style(s.FontSize(11.5), s.TextColor(tok.Faint), styleTruncate)
							})
						}
					})
					ui.Row().Style(s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
						if duration != "" {
							ui.Text(duration).Style(s.FontSize(11), s.Font(fontMono), s.TextColor(tok.Faint), s.NoWrap(true))
						}
						disclosureChevron(open, 10, tok.Faint)
					})
				})
			if open {
				ui.Box().Style(
					s.Width(s.Fill),
					s.MarginLeft(5),
					s.Padding(2, 4, 4, 12),
					s.BorderWidth(0, 0, 0, 1),
					s.BorderColor(tok.OutlineVar),
					s.Enter(s.Opacity(0), s.Translate(0, -4)),
					s.Exit(s.Opacity(0), s.Translate(0, -2)),
					ui.Animate(timelineFoldAnim),
				).Children(func() {
					ui.Text(text).Style(s.FontSize(12), s.TextColor(tok.Muted), s.LineHeight(1.52)).Selectable()
				})
			}
		})
	})
}

func renderToolStepCard(st *appStore, tok CatppuccinTokens, id string, step model.ToolStepView, streaming bool) {
	ui.Dynamic(func() {
		_ = st.toolRev.Get()
		failed := strings.EqualFold(step.Status, "failed") || strings.EqualFold(step.Status, "error") || (step.HasExitCode && step.ExitCode != 0)
		open := st.isToolOpen(id, failed)
		argsOpen := st.isToolOpen(id+":args", false)
		active := streaming || step.Status == "running" || step.Status == "in_progress"
		verb := model.NonEmpty(step.Verb, step.Title)
		showTarget := !redundantToolTarget(verb, step.Target)
		hasDetails := step.Command != "" || strings.TrimSpace(step.RawInput) != "" || step.Text != "" || len(step.TodoItems) > 0
		ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
			row := ui.Row().
				Label("Toggle tool step: "+verb).
				Role(ui.RoleButton).
				Style(
					s.Width(s.Fill),
					s.Padding(3, 6),
					s.Margin(0, -6),
					s.Radius(radiusSM),
					s.Align(s.Center),
					s.Justify(s.SpaceBetween),
					s.Gap(8),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(tok.SurfaceLow)),
					ui.Animate(timelineHoverAnim),
				).
				OnClick(func() {
					if hasDetails {
						st.toggleToolOpen(id, open)
					}
				})
			row.Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(7), s.Grow(1), s.MinWidth(0)).Children(func() {
					if active {
						spinner(spinnerSM)
					} else if failed {
						icon("i-x-circle", 11.5, tok.Danger)
					} else {
						icon(model.NonEmpty(step.Icon, "i-file"), 11.5, toolStepIconColor(tok, step))
					}
					ui.Text(verb).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tok.FG), s.NoWrap(true), s.NoShrink(true))
					if step.Badge != "" {
						badgePill(st, step.Badge, step.BadgeTone)
					}
					if showTarget {
						ui.Box().Tooltip(step.Target).Style(s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
							ui.Text(step.Target).Style(s.FontSize(11.5), s.TextColor(tok.Muted), styleTruncate)
						})
					}
					if step.Meta != "" {
						ui.Text(step.Meta).Style(s.FontSize(11), s.Font(fontMono), s.TextColor(tok.Faint), s.NoWrap(true), s.NoShrink(true))
					}
					if step.DiffAdd > 0 || step.DiffDel > 0 {
						ui.Row().Style(s.Gap(4), s.NoShrink(true)).Children(func() {
							if step.DiffAdd > 0 {
								ui.Textf("+%d", step.DiffAdd).Style(s.FontSize(11), s.Font(fontMono), s.FontWeight(s.Semibold), s.TextColor(tok.Success), s.NoWrap(true))
							}
							if step.DiffDel > 0 {
								ui.Textf("-%d", step.DiffDel).Style(s.FontSize(11), s.Font(fontMono), s.FontWeight(s.Semibold), s.TextColor(tok.Danger), s.NoWrap(true))
							}
						})
					}
				})
				ui.Row().Style(s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
					if step.HasExitCode && step.ExitCode != 0 {
						badgePill(st, fmt.Sprintf("exit %d", step.ExitCode), "danger")
					}
					if active {
						ui.Text("running").Style(s.FontSize(11), s.TextColor(tok.Primary), s.NoWrap(true))
					} else if step.Duration != "" {
						ui.Text(step.Duration).Style(s.FontSize(11), s.Font(fontMono), s.TextColor(tok.Faint), s.NoWrap(true))
					}
					if hasDetails {
						disclosureChevron(open, 10, tok.Faint)
					} else {
						ui.Box().Style(s.Width(10), s.NoShrink(true))
					}
				})
			})
			if open && hasDetails {
				ui.Column().Style(
					s.Width(s.Fill),
					s.MarginLeft(5),
					s.Padding(4, 0, 6, 12),
					s.BorderWidth(0, 0, 0, 1),
					s.BorderColor(tok.OutlineVar),
					s.Gap(6),
					s.Enter(s.Opacity(0), s.Translate(0, -4)),
					s.Exit(s.Opacity(0), s.Translate(0, -2)),
					ui.Animate(timelineFoldAnim),
				).Children(func() {
					if step.Command != "" {
						ui.Row().Style(
							s.Width(s.Fill),
							s.Padding(5, 8),
							s.Radius(radiusSM),
							s.Background(tok.SurfaceLowest),
							s.BorderWidth(1),
							s.BorderColor(tok.BorderSubtle),
							s.Align(s.Start),
							s.Justify(s.SpaceBetween),
							s.Gap(8),
						).Children(func() {
							ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
								ui.Text("$ "+step.Command).Style(s.Width(s.Fill), s.FontSize(11.5), s.Font(fontMono), s.TextColor(tok.FG), s.LineHeight(1.4)).Selectable()
							})
							copyButton(st, step.Command, "Copy command")
						})
					}
					if strings.TrimSpace(step.RawInput) != "" {
						ui.Row().
							Label("Tool arguments").
							Role(ui.RoleButton).
							Style(s.Gap(5), s.Padding(2, 4), s.Margin(0, -4), s.Radius(radiusSM), s.Align(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(tok.SurfaceLow)), ui.Animate(timelineHoverAnim)).
							OnClick(func() { st.toggleToolOpen(id+":args", argsOpen) }).
							Children(func() {
								disclosureChevron(argsOpen, 10, tok.Faint)
								ui.Text("Arguments").Style(s.FontSize(11), s.TextColor(tok.Faint))
							})
						if argsOpen {
							ui.Box().Style(s.Width(s.Fill), s.Enter(s.Opacity(0), s.Translate(0, -4)), s.Exit(s.Opacity(0)), ui.Animate(timelineFoldAnim)).Children(func() {
								renderToolOutputBox(st, tok, "Arguments", step.RawInput)
							})
						}
					}
					if step.Text != "" {
						if desktopview.IsUnifiedDiff(step.Text) {
							renderUnifiedDiffBlock(st, tok, step.Text)
						} else {
							renderToolOutputBox(st, tok, verb+" output", cleanToolOutputPreview(step.Text))
						}
					}
					if len(step.TodoItems) > 0 {
						ui.Column().Style(s.Gap(3)).Children(func() {
							for _, td := range step.TodoItems {
								ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
									statusGlyph(st, tok, td.Status, 10)
									ui.Text(td.Text).Style(s.FontSize(11.5), s.TextColor(tok.Muted))
								})
							}
						})
					}
				})
			}
		})
	})
}

func renderHistoricalToolRow(st *appStore, tok CatppuccinTokens, e model.TimelineEntry) {
	title := model.NonEmpty(e.Title, "Historical tool")
	preview := desktopview.FirstLinePreview(e.Text, 80)
	ui.Dynamic(func() {
		_ = st.toolRev.Get()
		open := st.isToolOpen(e.ID, false)
		ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.Overflow(s.Clip)).Children(func() {
			ui.Row().
				Label("Toggle historical tool: "+title).
				Role(ui.RoleButton).
				Style(
					s.Width(s.Fill),
					s.Padding(3, 6),
					s.Margin(0, -6),
					s.Radius(radiusSM),
					s.Gap(7),
					s.Align(s.Center),
					s.Justify(s.SpaceBetween),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(tok.SurfaceLow)),
					ui.Animate(timelineHoverAnim),
				).
				OnClick(func() { st.toggleToolOpen(e.ID, open) }).
				Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(7), s.Grow(1), s.MinWidth(0)).Children(func() {
						icon("i-history", 11, tok.Faint)
						ui.Text(title).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(tok.Muted), s.NoWrap(true), s.NoShrink(true))
						if preview != "" {
							ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
								ui.Text(preview).Style(s.Width(s.Fill), s.FontSize(11), s.TextColor(tok.Faint), styleTruncate)
							})
						}
					})
					if e.Text != "" {
						disclosureChevron(open, 10, tok.Faint)
					}
				})
			if open && e.Text != "" {
				ui.Box().Style(
					s.Width(s.Fill),
					s.MarginLeft(5),
					s.Padding(2, 0, 4, 12),
					s.BorderWidth(0, 0, 0, 1),
					s.BorderColor(tok.OutlineVar),
					s.Enter(s.Opacity(0), s.Translate(0, -4)),
					s.Exit(s.Opacity(0)),
					ui.Animate(timelineFoldAnim),
				).Children(func() {
					renderToolOutputBox(st, tok, title, e.Text)
				})
			}
		})
	})
}

func renderSubagentCard(st *appStore, tok CatppuccinTokens, sa model.SubagentView, id string) {
	profileLabel := model.SubagentProfileCode(sa.Profile)
	if profileLabel == "" {
		profileLabel = strings.ToUpper(model.NonEmpty(sa.Profile, "SUB"))
	}
	statusLabel, statusTone, running := subagentStatusMeta(sa.Status)
	task := model.NonEmpty(strings.TrimSpace(sa.Task), model.NonEmpty(strings.TrimSpace(sa.Profile), sa.ID))
	summary := strings.TrimSpace(sa.Summary)
	showSummary := summary != "" && !strings.EqualFold(summary, task)
	doneSteps, failedSteps, activeStepIdx := subagentStepProgress(sa.Steps)
	totalSteps := len(sa.Steps)
	hasRunningStep := false
	if activeStepIdx >= 0 && activeStepIdx < totalSteps {
		sLow := strings.ToLower(strings.TrimSpace(sa.Steps[activeStepIdx].Status))
		hasRunningStep = sLow == "running" || sLow == "in_progress" || sLow == "starting"
	}
	ui.Dynamic(func() {
		_ = st.toolRev.Get()
		open := st.isToolOpen(id, running || failedSteps > 0)
		hasBody := showSummary || totalSteps > 0
		ui.Column().Style(s.Width(s.Fill), s.Margin(2, 0), s.Gap(2)).Children(func() {
			ui.Row().
				Label("Toggle subagent: "+task).
				Role(ui.RoleButton).
				Tooltip(task).
				Style(
					s.Width(s.Fill),
					s.Padding(3, 6),
					s.Margin(0, -6),
					s.Radius(radiusSM),
					s.Align(s.Center),
					s.Justify(s.SpaceBetween),
					s.Gap(7),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(tok.SurfaceLow)),
					ui.Animate(timelineHoverAnim),
				).
				OnClick(func() {
					if hasBody {
						st.toggleToolOpen(id, open)
					}
				}).
				Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(7), s.Grow(1), s.MinWidth(0)).Children(func() {
						if open && running && hasRunningStep {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(tok.Primary), s.NoShrink(true))
						} else {
							statusGlyph(st, tok, sa.Status, 11)
						}
						badgePill(st, profileLabel, "")
						ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
							ui.Text(task).Style(s.Width(s.Fill), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tok.FG), styleTruncate)
						})
					})
					ui.Row().Style(s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
						if totalSteps > 0 {
							ui.Textf("%d/%d", doneSteps+failedSteps, totalSteps).Style(s.FontSize(11), s.Font(fontMono), s.TextColor(tok.Faint), s.NoWrap(true))
						}
						badgePill(st, statusLabel, statusTone)
						if hasBody {
							disclosureChevron(open, 10, tok.Faint)
						}
					})
				})
			if open && hasBody {
				ui.Column().Style(
					s.Width(s.Fill),
					s.MarginLeft(5),
					s.Padding(3, 0, 4, 12),
					s.BorderWidth(0, 0, 0, 1),
					s.BorderColor(tok.OutlineVar),
					s.Gap(4),
					s.Enter(s.Opacity(0), s.Translate(0, -4)),
					s.Exit(s.Opacity(0), s.Translate(0, -2)),
					ui.Animate(timelineFoldAnim),
				).Children(func() {
					if showSummary {
						ui.Text(summary).Style(s.FontSize(11.5), s.TextColor(tok.Muted), s.LineHeight(1.4))
					}
					if totalSteps > 0 {
						for _, step := range sa.Steps {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
								statusGlyph(st, tok, step.Status, 10)
								ui.Box().Tooltip(step.Title).Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
									ui.Text(step.Title).Style(s.Width(s.Fill), s.FontSize(11), s.TextColor(tok.Muted), styleTruncate)
								})
							})
						}
					}
				})
			}
		})
	})
}

func renderStatusBanner(tok CatppuccinTokens, e model.TimelineEntry) {
	fg := tok.Muted
	bg := tok.SurfaceLow
	border := tok.OutlineVar
	iconID := "i-info"
	switch model.StatusTone(e.Status, e.Title) {
	case "danger":
		fg = tok.Danger
		bg = tok.DangerContainer
		border = tok.Danger
		iconID = "i-alert-circle"
	case "warn":
		fg = tok.Warn
		bg = tok.WarnContainer
		border = tok.Warn
		iconID = "i-warn"
	case "ok":
		fg = tok.Success
		bg = tok.SuccessContainer
		border = tok.Success
		iconID = "i-check-circle"
	}
	ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12), s.Radius(radiusMD), s.Background(bg), s.BorderWidth(0, 0, 0, 3), s.BorderColor(border), s.Align(s.Center), s.Gap(8)).Children(func() {
		icon(iconID, 14, fg)
		ui.Text(model.NonEmpty(e.Text, e.Title)).Style(s.FontSize(12), s.TextColor(fg), s.LineHeight(1.4), s.Grow(1))
	})
}
