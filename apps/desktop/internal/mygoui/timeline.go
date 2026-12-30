//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"os"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/display"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/overlay"
	"github.com/lobehub/lobe-mygo/pkg/theme"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func renderTimeline(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	vm := st.vm
	ui.Column(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
		// Non-overlapping "Load earlier" strip shown ONLY when raw history was truncated.
		if vm.HiddenTimelineItems > 0 {
			ui.Row(c).FillWidth().Padding(6, 20).Justify(ui.Center).Shrink(0).Children(func() {
				pillButton(c, tok, fmt.Sprintf("Load earlier (%d hidden)", vm.HiddenTimelineItems), false, func() {
					st.timelineLimit += desktopview.DefaultTimelinePageSize
					if st.timelineLimit > desktopview.MaxTimelinePageSize {
						st.timelineLimit = desktopview.MaxTimelinePageSize
					}
					st.syncNow()
				})
			})
		}

		ui.Box(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
			if len(vm.Timeline) > 0 {
				st.timelineList.FollowEnd = st.timelineFollow
				ui.List(c, &st.timelineList, len(vm.Timeline), func(i int) {
					if i < 0 || i >= len(vm.Timeline) {
						return
					}
					e := vm.Timeline[i]
					ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(4, 20).Children(func() {
						ui.Column(c).FillWidth().MaxWidth(820).Children(func() {
							renderTimelineEntry(c, st, tok, vm.Subagents, e)
						})
					})
				}).Fill()

				// Floating jump-to-bottom control when scrolled away from the end.
				if len(vm.Timeline) > 0 && !st.timelineList.AtEnd() {
					ui.Row(c).
						Padding(0, 0, 12, 0).
						Bottom(0).Left(0).Right(0).
						Justify(ui.Center).
						Children(func() {
							btn := action.Button(c, "Jump to bottom", action.ButtonProps{
								Variant: action.Default,
								Size:    theme.Small,
							}).Radius(99)
							if btn.Clicked() {
								st.timelineFollow = true
								st.timelineList.FollowEnd = true
								st.timelineList.ScrollToEnd()
							}
						})
				}
				return
			}

			if vm.HistoryLoading {
				ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(28, 24).Children(func() {
					ui.Column(c).FillWidth().MaxWidth(640).Gap(14).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
							feedback.Spin(c, feedback.SpinProps{Size: theme.Small}, nil).AlignSelf(ui.Center)
							display.Text(c, "Loading conversation…", display.TextProps{
								Type:     display.TextSecondary,
								FontSize: 12.5,
							})
						})
						for _, w := range []float32{220, 420, 340, 260} {
							display.Skeleton(c, display.SkeletonProps{Width: w, Height: 12})
						}
					})
				})
				return
			}

			ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Gap(12).Padding(24).Children(func() {
				ui.Column(c).MaxWidth(540).AlignItems(ui.Center).Children(func() {
					display.Empty(c, display.EmptyProps{
						Icon:        iconSVG("i-agent-protonman"),
						Title:       "Start a conversation",
						Description: "Ask Protonman to inspect code, edit files, run tests, or delegate.",
						Action: func() {
							ui.Row(c).Gap(8).Wrap().Justify(ui.Center).Padding(6, 0, 0, 0).Children(func() {
								for _, prompt := range []string{
									"Explain this repository structure",
									"Find potential bugs in recent changes",
									"Write unit tests for the active package",
								} {
									prompt := prompt
									pillButton(c, tok, prompt, false, func() {
										st.composerText = prompt
									})
								}
							})
						},
					})
				})
			})
		})
	})
}

func renderLiveSubagentsDock(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	vm := st.vm
	activeSAs := model.ActiveSubagents(vm.Subagents)
	if vm.View != "session" || len(activeSAs) == 0 {
		return
	}
	openMap := map[string]bool{"live": st.isToolOpen("live-subagents-dock", true)}
	ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(0, 20, 6, 20).Shrink(0).Children(func() {
		ui.Box(c).FillWidth().MaxWidth(820).Children(func() {
			display.Accordion(c, openMap, display.AccordionProps{
				Variant:   display.AccordionOutlined,
				Indicator: display.AccordionIndicatorStart,
				Items: []display.AccordionItem{
					{
						Key:   "live",
						Title: fmt.Sprintf("%s running", model.Plural(len(activeSAs), "subagent", "subagents")),
					},
				},
			}, func(_ string) {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					for _, sa := range activeSAs {
						detail := sa.Summary
						if len(sa.Steps) > 0 {
							detail = sa.Steps[len(sa.Steps)-1].Title
						}
						if detail == "" {
							detail = sa.Status
						}
						ui.Row(c).FillWidth().MinWidth(0).Clip().AlignItems(ui.Center).Gap(8).Padding(2, 0).Children(func() {
							badgePill(c, model.SubagentProfileCode(sa.Profile), "accent")
							ui.Text(c, model.NonEmpty(sa.Task, sa.ID)).Grow(1).MinWidth(0).FontSize(11.5).TextColor(tok.FG).SingleLine().Ellipsis("…")
							ui.Text(c, detail).MaxWidth(200).MinWidth(0).FontSize(11).TextColor(tok.Faint).SingleLine().Ellipsis("…").Shrink(1)
						})
					}
				})
			})
		})
	})
	st.mu.Lock()
	st.openToolIDs["live-subagents-dock"] = openMap["live"]
	st.mu.Unlock()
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

func renderTimelineEntry(c *ui.Context, st *appStore, tok CatppuccinTokens, subagents []model.SubagentView, e model.TimelineEntry) {
	c.Key("tl:" + e.ID)
	switch e.Kind {
	case "user":
		renderUserEntry(c, st, tok, e)
	case "assistant":
		renderAssistantEntry(c, st, tok, e)
	case "activity-group":
		renderActivityGroup(c, st, tok, subagents, e)
	case "thinking":
		renderThinkingDisclosure(c, st, tok, e.ID, e.Thinking, e.ThinkActive, e.Duration)
	case "tool", "tool-group":
		if len(e.GroupTools) > 0 {
			for i, step := range e.GroupTools {
				renderToolStepCard(c, st, tok, fmt.Sprintf("%s-%d", e.ID, i), step, e.Streaming)
			}
		} else {
			renderToolStepCard(c, st, tok, e.ID, model.ToolStepView{
				Title:  e.Title,
				Verb:   e.Title,
				Status: e.Status,
				Text:   e.Text,
			}, e.Streaming)
		}
	case "historical_tool":
		renderHistoricalToolRow(c, st, tok, e)
	case "plan":
		renderPlanCard(c, st, tok, e)
	case "compaction":
		renderStatusBanner(c, tok, model.TimelineEntry{
			Title:  model.NonEmpty(e.Title, "Context compaction"),
			Text:   model.NonEmpty(e.Text, "Earlier messages were compacted to stay within context limits."),
			Status: "info",
		})
	case "subagent":
		renderSubagentCard(c, st, tok, model.SubagentView{
			ID:      e.ID,
			Profile: resolveSubagentProfile(e, subagents),
			Task:    e.Title,
			Summary: e.Text,
			Status:  e.Status,
		}, e.ID)
	case "status":
		renderStatusBanner(c, tok, e)
	default:
		if strings.TrimSpace(e.Text) != "" {
			display.Text(c, e.Text, display.TextProps{
				Type:     display.TextSecondary,
				FontSize: 12.5,
			}).Padding(4, 0)
		}
	}
}

func renderPlanCard(c *ui.Context, st *appStore, tok CatppuccinTokens, e model.TimelineEntry) {
	done := 0
	for _, td := range e.TodoItems {
		if td.Status == "completed" {
			done++
		}
	}
	layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
		FillWidth().
		Padding(10, 12).
		Gap(6).
		Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Text(c, model.NonEmpty(e.Title, "Plan")).FontSize(12).FontWeight(600).TextColor(tok.FG)
				if len(e.TodoItems) > 0 {
					badgePill(c, fmt.Sprintf("%d/%d done", done, len(e.TodoItems)), "accent")
				}
			})
			for _, td := range e.TodoItems {
				ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
					statusDot(c, tok, td.Status, 6)
					fg := tok.Muted
					if td.Status == "completed" {
						fg = tok.Faint
					} else if td.Status == "in_progress" {
						fg = tok.FG
					}
					ui.Text(c, td.Text).FontSize(12).TextColor(fg)
				})
			}
		})
}

func renderUserEntry(c *ui.Context, st *appStore, tok CatppuccinTokens, e model.TimelineEntry) {
	ui.Row(c).FillWidth().Justify(ui.End).Padding(6, 0).Children(func() {
		ui.Column(c).
			MaxWidth(640).
			Padding(10, 14).
			Radius(radiusLG).
			Background(tok.SurfaceHigh).
			Border(1, tok.OutlineVar).
			Gap(8).
			Children(func() {
				if len(e.Attachments) > 0 {
					display.ImageGroup(c, func(g *display.ImageGallery) {
						ui.Row(c).Gap(6).Wrap().Children(func() {
							for _, att := range e.Attachments {
								att := att
								var src ui.ImageSource
								if st.ctrl != nil {
									if full, ok := desktopview.FindAttachmentInSnapshot(st.ctrl.Snapshot(), att.ID); ok {
										src = loadInlineImageSource(st, att.ID, full.Path)
									}
								}
								if src != nil {
									display.Image(c, src, display.ImageProps{
										Width:   120,
										Height:  80,
										Contain: true,
										Alt:     att.Name,
										Gallery: g,
									})
								} else {
									pillButton(c, tok, att.Name, false, func() {
										st.openImageViewer(att.ID)
									})
								}
							}
						})
					})
				}
				if strings.TrimSpace(e.Text) != "" {
					ui.Text(c, e.Text).FontSize(13).TextColor(tok.FG).LineHeight(1.48).Selectable()
				}
			})
	})
}

func loadInlineImageSource(st *appStore, id, path string) ui.ImageSource {
	if id == "" || path == "" {
		return nil
	}
	st.mu.Lock()
	if cached, ok := st.imageCache[id+":0"]; ok {
		st.mu.Unlock()
		return cached.src
	}
	st.mu.Unlock()
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return nil
	}
	src, err := ui.DecodeImage(raw)
	if err != nil {
		return nil
	}
	st.mu.Lock()
	if len(st.imageCache) > 24 {
		clear(st.imageCache)
	}
	st.imageCache[id+":0"] = cachedBitmap{src: src}
	st.mu.Unlock()
	return src
}

func renderAssistantEntry(c *ui.Context, st *appStore, tok CatppuccinTokens, e model.TimelineEntry) {
	ui.Column(c).FillWidth().Padding(6, 0).Gap(6).Children(func() {
		if strings.TrimSpace(e.Thinking) != "" {
			renderThinkingDisclosure(c, st, tok, e.ID+":think", e.Thinking, e.ThinkActive, e.Duration)
		}
		if strings.TrimSpace(e.Text) != "" {
			md := ui.Column(c).FillWidth().Selectable()
			md.Children(func() {
				renderMarkdown(c, st, tok, e.ID, e.Text, e.Streaming)
			})
			if choice := overlay.ContextMenu(c, md, overlay.DropdownMenuProps{
				Items: []overlay.MenuItem{
					{Key: "copy", Label: "Copy message", Icon: iconSVG("i-copy")},
				},
			}); choice == "copy" {
				st.copyText(c, e.Text, "message")
			}
		}
		if !e.Streaming && strings.TrimSpace(e.Text) != "" {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				action.CopyButton(c, e.Text, action.CopyButtonProps{
					Size: theme.Small,
				})
				if e.Duration != "" {
					ui.Text(c, e.Duration).FontSize(10.5).TextColor(tok.Faint)
				}
			})
		}
	})
}

func renderActivityGroup(c *ui.Context, st *appStore, tok CatppuccinTokens, subagents []model.SubagentView, e model.TimelineEntry) {
	summary := e.GroupSummary
	if summary == "" {
		summary = fmt.Sprintf("%d steps", len(e.GroupSteps))
	}
	if e.Duration != "" {
		summary += " · " + e.Duration
	}
	openMap := map[string]bool{e.ID: st.isToolOpen(e.ID, true)}
	display.Accordion(c, openMap, display.AccordionProps{
		Variant:   display.AccordionOutlined,
		Indicator: display.AccordionIndicatorStart,
		Items:     []display.AccordionItem{{Key: e.ID, Title: summary}},
	}, func(_ string) {
		ui.Column(c).
			FillWidth().
			PaddingStart(12).
			BorderWidth(0, 0, 0, 2).
			BorderColor(tok.BorderSubtle).
			Gap(6).
			Children(func() {
				for _, child := range e.GroupSteps {
					renderTimelineEntry(c, st, tok, subagents, child)
				}
			})
	})
	st.mu.Lock()
	st.openToolIDs[e.ID] = openMap[e.ID]
	st.mu.Unlock()
}

func renderThinkingDisclosure(c *ui.Context, st *appStore, tok CatppuccinTokens, id, text string, active bool, duration string) {
	label := "Thought process"
	if active {
		label = "Thinking…"
	}
	if duration != "" {
		label += " · " + duration
	}
	openMap := map[string]bool{id: st.isToolOpen(id, active)}
	display.Accordion(c, openMap, display.AccordionProps{
		Variant:   display.AccordionFilled,
		Indicator: display.AccordionIndicatorStart,
		Items:     []display.AccordionItem{{Key: id, Title: label}},
	}, func(_ string) {
		ui.Text(c, text).FontSize(11.5).TextColor(tok.Faint).LineHeight(1.45).Selectable()
	})
	st.mu.Lock()
	st.openToolIDs[id] = openMap[id]
	st.mu.Unlock()
}

func renderToolStepCard(c *ui.Context, st *appStore, tok CatppuccinTokens, id string, step model.ToolStepView, streaming bool) {
	open := st.isToolOpen(id, false)
	argsOpen := st.isToolOpen(id+":args", false)
	active := step.Status == "running" || step.Status == "in_progress" || (streaming && step.Status == "")

	card := ui.Column(c).
		FillWidth().
		Radius(radiusSM).
		Background(tok.SurfaceContainer).
		Border(1, tok.BorderSubtle)
	card.Children(func() {
		header := ui.Row(c).
			FillWidth().
			Padding(5, 8).
			AlignItems(ui.Center).
			Justify(ui.SpaceBetween).
			Gap(6).
			Cursor(ui.CursorPointer)
		if header.Hovered() {
			header.Background(tok.SurfaceHigh)
		}
		header.Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Grow(1).MinWidth(0).Children(func() {
				if active {
					feedback.Spin(c, feedback.SpinProps{CustomSize: 10}, nil).AlignSelf(ui.Center)
				} else {
					statusDot(c, tok, step.Status, 6)
				}
				verb := model.NonEmpty(step.Verb, step.Title)
				ui.Text(c, verb).FontSize(12).FontWeight(500).TextColor(tok.FG).NoWrap()
				if step.Badge != "" {
					badgePill(c, step.Badge, step.BadgeTone)
				}
				if step.Target != "" && step.Target != verb {
					ui.Text(c, step.Target).Grow(1).MinWidth(0).FontSize(11.5).TextColor(tok.Muted).NoWrap()
				}
				if step.DiffAdd > 0 || step.DiffDel > 0 {
					ui.Textf(c, "+%d", step.DiffAdd).FontSize(11).TextColor(tok.Success).NoWrap().Shrink(0)
					ui.Textf(c, "-%d", step.DiffDel).FontSize(11).TextColor(tok.Danger).NoWrap().Shrink(0)
				}
			})
			ui.Row(c).AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
				if step.HasExitCode && step.ExitCode != 0 {
					badgePill(c, fmt.Sprintf("exit %d", step.ExitCode), "danger")
				}
				if active {
					ui.Text(c, "running").FontSize(10.5).TextColor(tok.Warn)
				} else if step.Duration != "" {
					ui.Text(c, step.Duration).FontSize(10.5).TextColor(tok.Faint)
				}
			})
		})
		if header.Clicked() {
			st.toggleToolOpen(id, open)
		}

		if open {
			ui.Column(c).FillWidth().Padding(6, 8, 8, 8).Gap(6).BorderWidth(1, 0, 0, 0).BorderColor(tok.BorderSubtle).Children(func() {
				if step.Command != "" {
					renderCommandSnippet(c, step.Command)
				}
				if strings.TrimSpace(step.RawInput) != "" {
					argsMap := map[string]bool{"args": argsOpen}
					display.Accordion(c, argsMap, display.AccordionProps{
						Variant:   display.AccordionBorderless,
						Indicator: display.AccordionIndicatorStart,
						Items:     []display.AccordionItem{{Key: "args", Title: "Arguments"}},
					}, func(_ string) {
						renderToolTextOutput(c, tok, step.RawInput)
					})
					st.mu.Lock()
					st.openToolIDs[id+":args"] = argsMap["args"]
					st.mu.Unlock()
				}
				if step.Text != "" {
					if desktopview.IsUnifiedDiff(step.Text) {
						renderUnifiedDiffBlock(c, st, tok, id, step.Text)
					} else {
						renderToolTextOutput(c, tok, step.Text)
					}
				}
				if len(step.TodoItems) > 0 {
					ui.Column(c).Gap(3).Children(func() {
						for _, td := range step.TodoItems {
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								statusDot(c, tok, td.Status, 6)
								ui.Text(c, td.Text).FontSize(11.5).TextColor(tok.Muted)
							})
						}
					})
				}
			})
		}
	})
}

func renderHistoricalToolRow(c *ui.Context, st *appStore, tok CatppuccinTokens, e model.TimelineEntry) {
	preview := desktopview.FirstLinePreview(e.Text, 80)
	title := model.NonEmpty(e.Title, "Historical tool")
	if preview != "" {
		title += " · " + preview
	}
	openMap := map[string]bool{e.ID: st.isToolOpen(e.ID, false)}
	display.Accordion(c, openMap, display.AccordionProps{
		Variant:   display.AccordionFilled,
		Indicator: display.AccordionIndicatorStart,
		Items:     []display.AccordionItem{{Key: e.ID, Title: title}},
	}, func(_ string) {
		if e.Text != "" {
			renderToolTextOutput(c, tok, e.Text)
		}
	})
	st.mu.Lock()
	st.openToolIDs[e.ID] = openMap[e.ID]
	st.mu.Unlock()
}

func renderSubagentCard(c *ui.Context, st *appStore, tok CatppuccinTokens, sa model.SubagentView, id string) {
	profileLabel := model.SubagentProfileCode(sa.Profile)
	if profileLabel == "" {
		profileLabel = strings.ToUpper(model.NonEmpty(sa.Profile, "SUB"))
	}
	open := st.isToolOpen(id, true)
	layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
		FillWidth().
		Padding(8, 10).
		Gap(6).
		Children(func() {
			header := ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(6).Cursor(ui.CursorPointer)
			header.Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(6).Grow(1).MinWidth(0).Children(func() {
					if sa.Status == "running" || sa.Status == "in_progress" {
						feedback.Spin(c, feedback.SpinProps{CustomSize: 10}, nil).AlignSelf(ui.Center)
					} else {
						statusDot(c, tok, sa.Status, 7)
					}
					badgePill(c, profileLabel, "accent")
					ui.Text(c, model.NonEmpty(sa.Task, sa.Profile)).Grow(1).MinWidth(0).FontSize(12).TextColor(tok.FG).NoWrap()
				})
				ui.Text(c, sa.Status).FontSize(10.5).TextColor(tok.Faint).Shrink(0)
			})
			if header.Clicked() {
				st.toggleToolOpen(id, open)
			}
			if open {
				if sa.Summary != "" {
					ui.Text(c, sa.Summary).FontSize(12).TextColor(tok.Muted)
				}
				if len(sa.Steps) > 0 {
					ui.Column(c).PaddingStart(12).BorderWidth(0, 0, 0, 2).BorderColor(tok.BorderSubtle).Gap(3).Children(func() {
						for _, step := range sa.Steps {
							ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
								statusDot(c, tok, step.Status, 5)
								ui.Text(c, step.Title).FontSize(11).TextColor(tok.Muted).NoWrap()
							})
						}
					})
				}
			}
		})
}

func renderStatusBanner(c *ui.Context, tok CatppuccinTokens, e model.TimelineEntry) {
	t := feedback.Info
	switch model.StatusTone(e.Status, e.Title) {
	case "danger":
		t = feedback.Error
	case "warn":
		t = feedback.Warning
	case "ok":
		t = feedback.Success
	}
	_ = tok
	feedback.Alert(c, model.NonEmpty(e.Text, e.Title), feedback.AlertProps{
		Type:    t,
		Variant: feedback.Soft,
	}).FillWidth()
}
