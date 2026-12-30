//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/display"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/theme"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func renderRightBar(c *ui.Context, st *appStore, tok CatppuccinTokens, bar ui.TitleBar, usedSidebar float32) {
	vm := st.vm
	h := max(bar.Height, float32(44))
	right := float32(10)
	if bar.Right > 0 {
		right = bar.Right + 8
	}

	ui.Column(c).
		Fill().
		Background(tok.SurfaceLow).
		BorderWidth(0, 0, 0, 1).
		BorderColor(tok.BorderSubtle).
		Children(func() {
			// Header: 44dp drag region, segmented tabs, Expand + Close.
			ui.Row(c).
				DragWindow().
				FillWidth().
				Height(h).
				Shrink(0).
				Padding(0, right, 0, 12).
				AlignItems(ui.Center).
				Justify(ui.SpaceBetween).
				Gap(6).
				BorderWidth(0, 0, 1, 0).
				BorderColor(tok.BorderSubtle).
				Clip().
				Children(func() {
					termLabel := "Terminal"
					if len(vm.Terminals) > 0 {
						termLabel = fmt.Sprintf("Terminal (%d)", len(vm.Terminals))
					}
					if st.rightBarTab == "terminal" {
						st.rightBarTabIdx = 1
					} else {
						st.rightBarTabIdx = 0
					}
					prevIdx := st.rightBarTabIdx
					action.Segmented(c, &st.rightBarTabIdx, []string{"Overview", termLabel}, action.SegmentedProps{
						Variant: action.SegmentedFilled,
						Size:    theme.Small,
					})
					if st.rightBarTabIdx != prevIdx {
						st.confirmTermAction = ""
						if st.rightBarTabIdx == 1 {
							st.rightBarTab = "terminal"
							st.termFocusPending = true
						} else {
							st.rightBarTab = "overview"
							st.terminalFocused = false
						}
						st.syncNow()
					}

					ui.Row(c).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
						maxExpand := float32(600)
						if winW, _ := c.Size(); winW > 0 {
							if fit := winW - usedSidebar - minConversationWidth; fit < maxExpand {
								maxExpand = max(minRightBarWidth, fit)
							}
						}
						canExpand := maxExpand > st.rightBarWidth+4
						expIcon := "i-expand"
						expLabel := "Expand panel"
						if st.rightBarExpanded {
							expIcon = "i-collapse"
							expLabel = "Collapse panel"
						}
						expBtn := ghostIconBtn(c, expIcon, expLabel, func() {
							if st.rightBarExpanded {
								st.rightBarExpanded = false
								st.rightBarWidth = defaultRightBarWidth
								return
							}
							if !canExpand {
								return
							}
							st.rightBarExpanded = true
							st.rightBarWidth = maxExpand
						})
						if !st.rightBarExpanded && !canExpand {
							expBtn.Disabled(true)
						}
						ghostIconBtn(c, "i-panel-right", "Close workspace pane", func() {
							st.confirmTermAction = ""
							st.toggleRightBar()
						})
					})
				})

			if st.rightBarTab == "terminal" {
				renderRightBarTerminal(c, st, tok)
			} else {
				st.terminalFocused = false
				renderRightBarOverview(c, st, tok)
			}
		})
}

func rbSection(c *ui.Context, st *appStore, id, title, badge string, defaultOpen bool, body func()) {
	open := st.isToolOpen("rb-sec:"+id, defaultOpen)
	label := title
	if badge != "" {
		label += " · " + badge
	}
	openMap := map[string]bool{id: open}
	display.Accordion(c, openMap, display.AccordionProps{
		Variant:   display.AccordionBorderless,
		Indicator: display.AccordionIndicatorStart,
		Items:     []display.AccordionItem{{Key: id, Title: label}},
	}, func(_ string) {
		body()
	})
	st.mu.Lock()
	st.openToolIDs["rb-sec:"+id] = openMap[id]
	st.mu.Unlock()
}

func renderRightBarOverview(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	vm := st.vm
	layout.ScrollArea(c, layout.ScrollAreaProps{}, func() {
		ui.Column(c).FillWidth().Padding(12, 12, 18, 12).Gap(12).Children(func() {
			// Active session / runtime telemetry card.
			if vm.ActiveAgent != nil {
				stateTone := "ok"
				stateLabel := model.NonEmpty(vm.ActiveAgent.StateLabel, "Ready")
				switch vm.ActiveAgent.State {
				case "failed", "error":
					stateTone = "danger"
				case "auth_required", "starting", "working", "running":
					stateTone = "warn"
				}
				if vm.SessionBusy {
					stateTone = "accent"
					stateLabel = "Working"
				}
				layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
					FillWidth().
					Padding(11, 12).
					Gap(8).
					Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
							ui.Row(c).AlignItems(ui.Center).Gap(7).Grow(1).MinWidth(0).Clip().Children(func() {
								icon(c, agentIconID(vm.ActiveAgent.ID), 15, tok.Primary).Shrink(0)
								ui.Text(c, vm.ActiveAgent.DisplayName).Grow(1).MinWidth(0).FontSize(12.5).FontWeight(600).TextColor(tok.FG).SingleLine().Ellipsis("…")
							})
							badgePill(c, stateLabel, stateTone)
						})

						if vm.Runtime.Model != "" || vm.Runtime.Reasoning != "" || vm.Runtime.PermissionMode != "" {
							ui.Row(c).FillWidth().MinWidth(0).Gap(5).AlignItems(ui.Center).Wrap().Clip().Children(func() {
								if vm.Runtime.Model != "" {
									shortModel := vm.Runtime.Model
									if _, m, ok := strings.Cut(shortModel, "/"); ok {
										shortModel = m
									}
									ui.Text(c, shortModel).MaxWidthPercent(100).MinWidth(0).FontSize(11).TextColor(tok.Muted).SingleLine().Ellipsis("…")
								}
								if vm.Runtime.Reasoning != "" && vm.Runtime.Reasoning != "auto" {
									badgePill(c, vm.Runtime.Reasoning, "info")
								}
								if vm.Runtime.PermissionMode != "" {
									modeTone := ""
									if vm.Runtime.PermissionMode == "always-approve" {
										modeTone = "warn"
									} else if vm.Runtime.PermissionMode == "plan" {
										modeTone = "accent"
									}
									badgePill(c, vm.Runtime.PermissionMode, modeTone)
								}
							})
						}

						if vm.Inspector.ContextLimit > 0 {
							pct := float32(min(100, int((vm.Inspector.ContextUsed*100)/max(1, vm.Inspector.ContextLimit))))
							fill := tok.Primary
							if pct >= 92 {
								fill = tok.Danger
							} else if pct >= 80 {
								fill = tok.Warn
							}
							ui.Column(c).FillWidth().Gap(6).Padding(4, 0, 0, 0).Children(func() {
								ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
									ui.Text(c, fmt.Sprintf("Context window · %s / %s", formatCompactTokens(vm.Inspector.ContextUsed), formatCompactTokens(vm.Inspector.ContextLimit))).
										FontSize(10.5).TextColor(tok.Faint)
									ui.Textf(c, "%d%%", int(pct)).FontSize(10.5).TextColor(tok.Muted)
								})
								feedback.Progress(c, pct, feedback.ProgressProps{
									Size:  theme.Middle,
									Color: fill,
								}).FillWidth()
							})
						}
					})
			}

			// Balanced Diff summary + Terminal launcher.
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
					Grow(1).
					Padding(8, 10).
					Row().
					AlignItems(ui.Center).
					Justify(ui.SpaceBetween).
					Children(func() {
						ui.Text(c, "Changes").FontSize(11.5).TextColor(tok.Muted)
						ui.Row(c).AlignItems(ui.Center).Gap(5).Shrink(0).Children(func() {
							ui.Textf(c, "+%d", vm.Inspector.DiffAdd).FontSize(11.5).FontWeight(600).TextColor(tok.Success)
							ui.Textf(c, "-%d", vm.Inspector.DiffDel).FontSize(11.5).FontWeight(600).TextColor(tok.Danger)
						})
					})
				termBtnLabel := "Terminal"
				if len(vm.Terminals) > 0 {
					termBtnLabel = fmt.Sprintf("Term (%d)", len(vm.Terminals))
				}
				actionButton(c, tok, termBtnLabel, "filled", func() {
					if len(vm.Terminals) == 0 && st.ctrl != nil {
						st.ctrl.StartTerminal()
					}
					st.rightBarTab = "terminal"
					st.rightBarTabIdx = 1
					st.termFocusPending = true
					st.syncNow()
				}).Height(36)
			})

			// Cohesive Goal & Plan card with progress bar.
			goalBadge := ""
			if vm.Inspector.TodoCount > 0 {
				goalBadge = fmt.Sprintf("%d/%d done", vm.Inspector.TodoDone, vm.Inspector.TodoCount)
			}
			rbSection(c, st, "goal", "GOAL & PLAN", goalBadge, true, func() {
				layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
					FillWidth().
					Padding(10, 12).
					Gap(8).
					Children(func() {
						if vm.Inspector.Goal != "" {
							ui.Text(c, vm.Inspector.Goal).FontSize(12).FontWeight(500).TextColor(tok.FG).LineHeight(1.4)
						}
						if vm.Inspector.TodoCount > 0 {
							pct := float32(vm.Inspector.TodoDone*100) / float32(max(1, vm.Inspector.TodoCount))
							ui.Box(c).FillWidth().Padding(6, 0, 2, 0).Children(func() {
								feedback.Progress(c, pct, feedback.ProgressProps{
									Size:  theme.Middle,
									Color: tok.Success,
								}).FillWidth()
							})
						}
						if len(vm.Inspector.TodoItems) == 0 {
							if vm.Inspector.Goal == "" {
								ui.Text(c, "No active goal or tasks").FontSize(11.5).TextColor(tok.Faint)
							} else {
								ui.Text(c, "No tasks tracked yet").FontSize(11).TextColor(tok.Faint)
							}
						} else {
							ui.Column(c).FillWidth().Gap(5).Children(func() {
								for _, td := range vm.Inspector.TodoItems {
									ui.Row(c).FillWidth().MinWidth(0).Clip().Gap(7).AlignItems(ui.Center).Children(func() {
										if td.Status == "in_progress" {
											feedback.Spin(c, feedback.SpinProps{CustomSize: 9}, nil).AlignSelf(ui.Center)
										} else {
											statusDot(c, tok, td.Status, 6)
										}
										fg := tok.Muted
										if td.Status == "completed" {
											fg = tok.Faint
										} else if td.Status == "in_progress" {
											fg = tok.FG
										}
										ui.Text(c, td.Text).Grow(1).MinWidth(0).FontSize(11.5).TextColor(fg).SingleLine().Ellipsis("…")
									})
								}
							})
						}
					})
			})

			// Subagents (two-line card layout eliminates status/title clipping).
			if len(vm.Subagents) > 0 {
				rbSection(c, st, "subagents", "SUBAGENTS", fmt.Sprintf("%d", len(vm.Subagents)), true, func() {
					ui.Column(c).FillWidth().Gap(6).Children(func() {
						for _, sa := range vm.Subagents {
							renderRightBarSubagentCard(c, st, tok, sa)
						}
					})
				})
			}

			// Recent tools with basename-focused labels and colored diff stats.
			if len(vm.Inspector.RecentTools) > 0 {
				rbSection(c, st, "tools", "RECENT TOOLS", fmt.Sprintf("%d", len(vm.Inspector.RecentTools)), true, func() {
					ui.Column(c).FillWidth().Gap(4).Children(func() {
						for _, rt := range vm.Inspector.RecentTools {
							verb, target, verbIcon := formatRecentTool(rt.Title)
							layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
								FillWidth().
								MinWidth(0).
								Clip().
								Padding(6, 8).
								Row().
								AlignItems(ui.Center).
								Gap(7).
								Children(func() {
									statusDot(c, tok, rt.Status, 5)
									icon(c, verbIcon, 11, tok.Muted).Shrink(0)
									if verb != "" {
										ui.Text(c, verb).FontSize(11).FontWeight(500).TextColor(tok.Muted).Shrink(0)
									}
									ui.Text(c, target).Grow(1).MinWidth(0).FontSize(11.5).TextColor(tok.FG).SingleLine().Ellipsis("…")
									if rt.Subtitle != "" {
										renderToolSubtitle(c, tok, rt.Subtitle)
									}
								})
						}
					})
				})
			}

			// Clickable Skills toggles.
			activeSkills := 0
			for _, sk := range vm.Inspector.Skills {
				if sk.Active {
					activeSkills++
				}
			}
			skillsBadge := ""
			if activeSkills > 0 {
				skillsBadge = fmt.Sprintf("%d active", activeSkills)
			}
			rbSection(c, st, "skills", "SKILLS", skillsBadge, true, func() {
				if len(vm.Inspector.Skills) == 0 {
					ui.Text(c, "No skills discovered").FontSize(11.5).TextColor(tok.Faint)
					return
				}
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					for _, sk := range vm.Inspector.Skills {
						sk := sk
						card := layout.Block(c, layout.BlockProps{
							Variant:   layout.BlockOutlined,
							Clickable: true,
						}).FillWidth().MinWidth(0).Clip().Padding(7, 9).Row().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8)
						if sk.Active {
							card.Background(tok.PrimaryContainer).Border(1, tok.Primary)
						}
						card.Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).Clip().Children(func() {
								ui.Text(c, sk.Name).FillWidth().MinWidth(0).FontSize(12).FontWeight(500).TextColor(tok.FG).SingleLine().Ellipsis("…")
								if sk.Description != "" {
									ui.Text(c, sk.Description).FillWidth().MinWidth(0).FontSize(10.5).TextColor(tok.Muted).SingleLine().Ellipsis("…")
								}
							})
							if sk.Active {
								badgePill(c, "Active", "ok")
							}
						})
						if card.Clicked() {
							if st.ctrl != nil && vm.ActiveSession != nil {
								st.ctrl.ToggleSkill(vm.ActiveSession.ID, sk.Name)
							}
							st.syncNow()
						}
					}
				})
			})

			// Structured Key-Value Memory entries (Workspace vs Global), projected during syncNow.
			wsMem, glMem := st.wsMemory, st.glMemory
			memTotal := len(wsMem) + len(glMem)
			memBadge := ""
			if memTotal > 0 {
				memBadge = fmt.Sprintf("%d", memTotal)
			}
			rbSection(c, st, "memory", "MEMORY", memBadge, memTotal > 0, func() {
				if memTotal == 0 {
					ui.Text(c, "No saved memory entries").FontSize(11.5).TextColor(tok.Faint)
					return
				}
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					for _, m := range wsMem {
						renderMemoryRow(c, tok, m.k, m.v, "ws")
					}
					for _, m := range glMem {
						renderMemoryRow(c, tok, m.k, m.v, "global")
					}
				})
			})
		})
	}).Grow(1).FillWidth().MinHeight(0)
}

func renderRightBarSubagentCard(c *ui.Context, st *appStore, tok CatppuccinTokens, sa model.SubagentView) {
	id := "rb-sa-" + sa.ID
	open := st.isToolOpen(id, true)
	profileLabel := model.SubagentProfileCode(sa.Profile)
	if profileLabel == "" {
		profileLabel = "SUB"
	}
	tone := ""
	running := sa.Status == "running" || sa.Status == "in_progress"
	switch strings.ToLower(sa.Status) {
	case "completed", "done":
		tone = "ok"
	case "running", "in_progress", "pending", "queued":
		tone = "warn"
	case "failed", "error":
		tone = "danger"
	}
	layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
		FillWidth().
		MinWidth(0).
		Clip().
		Padding(9, 10).
		Gap(5).
		Children(func() {
			chev := "i-chev-right"
			if open {
				chev = "i-chev-down"
			}
			header := ui.Row(c).
				Role(ui.RoleButton).
				Label(fmt.Sprintf("%s subagent %s", profileLabel, model.NonEmpty(sa.Status, "idle"))).
				FillWidth().
				Padding(2, 4).
				Margin(-2, -4, 0, -4).
				Radius(radiusSM).
				AlignItems(ui.Center).
				Justify(ui.SpaceBetween).
				Gap(6).
				Cursor(ui.CursorPointer)
			if header.Hovered() {
				header.Background(tok.SurfaceHigh)
			}
			header.Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
					icon(c, chev, 11, tok.Faint).Shrink(0)
					if running {
						feedback.Spin(c, feedback.SpinProps{CustomSize: 10}, nil).AlignSelf(ui.Center)
					} else {
						statusDot(c, tok, sa.Status, 6)
					}
					badgePill(c, profileLabel, "accent")
					if len(sa.Steps) > 0 {
						ui.Textf(c, "%d steps", len(sa.Steps)).FontSize(10.5).TextColor(tok.Faint)
					}
				})
				badgePill(c, model.NonEmpty(sa.Status, "idle"), tone)
			})
			if header.Clicked() {
				st.toggleToolOpen(id, open)
			}
			ui.Text(c, model.NonEmpty(sa.Task, sa.Profile)).FontSize(12).FontWeight(500).TextColor(tok.FG).LineHeight(1.35)
			if open {
				if sa.Summary != "" {
					ui.Text(c, sa.Summary).FontSize(11).TextColor(tok.Muted).LineHeight(1.35)
				}
				if len(sa.Steps) > 0 {
					ui.Column(c).FillWidth().MinWidth(0).PaddingStart(10).BorderWidth(0, 0, 0, 2).BorderColor(tok.BorderSubtle).Gap(3).Children(func() {
						for _, step := range sa.Steps {
							ui.Row(c).FillWidth().MinWidth(0).Clip().AlignItems(ui.Center).Gap(6).Children(func() {
								statusDot(c, tok, step.Status, 5)
								ui.Text(c, step.Title).Grow(1).MinWidth(0).FontSize(11).TextColor(tok.Muted).SingleLine().Ellipsis("…")
							})
						}
					})
				}
			}
		})
}

func renderMemoryRow(c *ui.Context, tok CatppuccinTokens, key, val, scope string) {
	layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
		FillWidth().
		MinWidth(0).
		Clip().
		Padding(6, 9).
		Gap(2).
		Children(func() {
			ui.Row(c).FillWidth().MinWidth(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(6).Children(func() {
				if key != "" {
					ui.Text(c, key).Grow(1).MinWidth(0).FontSize(11).FontWeight(600).TextColor(tok.FG).SingleLine().Ellipsis("…")
				} else {
					ui.Text(c, "memory").FontSize(10.5).TextColor(tok.Faint)
				}
				scopeTone := "info"
				if scope == "global" {
					scopeTone = ""
				}
				badgePill(c, scope, scopeTone)
			})
			if val != "" {
				ui.Text(c, val).FontSize(11).TextColor(tok.Muted).LineHeight(1.35)
			}
		})
}

func renderToolSubtitle(c *ui.Context, tok CatppuccinTokens, sub string) {
	if strings.HasPrefix(sub, "+") {
		if addPart, delPart, ok := strings.Cut(sub, " -"); ok {
			ui.Row(c).Gap(4).Shrink(0).Children(func() {
				ui.Text(c, addPart).FontSize(10.5).FontWeight(600).TextColor(tok.Success).NoWrap()
				ui.Text(c, "-"+delPart).FontSize(10.5).FontWeight(600).TextColor(tok.Danger).NoWrap()
			})
			return
		}
	}
	ui.Text(c, sub).MaxWidth(84).FontSize(10.5).TextColor(tok.Faint).SingleLine().Ellipsis("…").Shrink(0)
}

func formatRecentTool(title string) (verb, target, ic string) {
	v, server, tgt, ic, _ := desktopview.ClassifyToolDetail(title, "")
	if server != "" && tgt != "" {
		return v, server + "·" + tgt, ic
	}
	clean := strings.TrimSpace(tgt)
	if clean == "" {
		clean = strings.TrimSpace(title)
	}
	if strings.Contains(clean, "/") && !strings.HasPrefix(clean, "http") && v != "Ran" {
		clean = filepath.Base(clean)
	}
	return v, clean, ic
}

func formatCompactTokens(n uint64) string {
	if n >= 1000000 {
		return fmt.Sprintf("%.1fM", float64(n)/1000000.0)
	}
	if n >= 1000 {
		return fmt.Sprintf("%dk", n/1000)
	}
	return fmt.Sprintf("%d", n)
}

func renderRightBarTerminal(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	vm := st.vm
	confirm := st.confirmTermAction
	active := model.ActiveTerminal(vm)

	ui.Column(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
		if len(vm.Terminals) > 0 {
			ui.Row(c).
				FillWidth().Padding(6, 10).Gap(6).Shrink(0).
				AlignItems(ui.Center).Justify(ui.SpaceBetween).
				BorderWidth(0, 0, 1, 0).BorderColor(tok.BorderSubtle).
				Children(func() {
					ui.ScrollHorizontal(c).Grow(1).MinWidth(0).Children(func() {
						ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
							for i, term := range vm.Terminals {
								term := term
								label := fmt.Sprintf("Term %d", i+1)
								if term.Title != "" {
									label = term.Title
								}
								isAct := active != nil && active.ID == term.ID
								dotState := "idle"
								if term.Running {
									dotState = "online"
								}
								tab := ui.Row(c).
									Label(label).
									Padding(4, 9).
									Radius(radiusSM).
									AlignItems(ui.Center).
									Gap(5).
									Shrink(0).
									Cursor(ui.CursorPointer)
								if isAct {
									tab.Background(tok.PrimaryContainer).Border(1, tok.Primary)
								} else {
									tab.Background(tok.SurfaceContainer).Border(1, tok.BorderSubtle)
								}
								tab.Children(func() {
									statusDot(c, tok, dotState, 6)
									fg := tok.Muted
									if isAct {
										fg = tok.OnPrimaryContainer
									}
									ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(fg).NoWrap()
								})
								if tab.Clicked() {
									st.confirmTermAction = ""
									st.activeTerminalID = term.ID
									st.syncNow()
								}
							}
						})
					})
					ui.Row(c).Gap(2).Shrink(0).Children(func() {
						ghostIconBtn(c, "i-plus", "New terminal", func() {
							st.confirmTermAction = ""
							if st.ctrl != nil {
								st.ctrl.StartTerminal()
							}
							st.syncNow()
						})
						if active != nil {
							ghostIconBtn(c, "i-refresh", "Clear terminal", func() {
								st.confirmTermAction = ""
								if st.termHost != nil {
									st.termHost.clear(active.ID)
								}
								if st.ctrl != nil {
									st.ctrl.ClearTerminal(active.ID)
								}
							})
							ghostIconBtn(c, "i-stop", "Kill terminal", func() {
								st.confirmTermAction = "kill:" + active.ID
							})
							ghostIconBtn(c, "i-close", "Close terminal", func() {
								st.confirmTermAction = "close:" + active.ID
							})
						}
					})
				})
		}

		// Inline confirmation bar for destructive terminal actions.
		if active != nil && (confirm == "kill:"+active.ID || confirm == "close:"+active.ID) {
			isKill := confirm == "kill:"+active.ID
			msg := "Close terminal?"
			btnLabel := "Close"
			if isKill {
				msg = "Kill terminal process?"
				btnLabel = "Kill"
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(6, 10).Background(tok.DangerContainer).BorderWidth(0, 0, 1, 0).BorderColor(tok.Danger).Shrink(0).Children(func() {
				ui.Text(c, msg).FontSize(11.5).FontWeight(500).TextColor(tok.Danger)
				ui.Row(c).Gap(6).Children(func() {
					actionButton(c, tok, "Cancel", "ghost", func() { st.confirmTermAction = "" })
					actionButton(c, tok, btnLabel, "danger", func() {
						st.confirmTermAction = ""
						if isKill {
							if st.ctrl != nil {
								st.ctrl.KillTerminal(active.ID)
							}
						} else {
							if st.termHost != nil {
								st.termHost.closeID(active.ID)
							}
							if st.ctrl != nil {
								st.ctrl.CloseTerminal(active.ID)
							}
						}
						st.syncNow()
					})
				})
			})
		}

		if vm.TerminalError != "" {
			feedback.Alert(c, vm.TerminalError, feedback.AlertProps{Type: feedback.Error, Variant: feedback.Soft}).Margin(8)
		}
		if active == nil {
			ui.Column(c).Grow(1).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Padding(20).Children(func() {
				display.Empty(c, display.EmptyProps{
					Icon:        iconSVG("i-terminal"),
					Title:       "No terminal running",
					Description: "Starts your local shell in this workspace.",
					Action: func() {
						actionButton(c, tok, "Open terminal", "primary", func() {
							if st.ctrl != nil {
								st.ctrl.StartTerminal()
							}
							st.syncNow()
						})
					},
				})
			})
			return
		}
		if st.termHost == nil {
			return
		}
		term, errMsg := st.termHost.getOrCreate(active.ID, tok)
		if errMsg != "" {
			ui.Column(c).Grow(1).FillWidth().Padding(14).Gap(6).Children(func() {
				feedback.Alert(c, "Ghostty terminal library unavailable", feedback.AlertProps{
					Type:        feedback.Warning,
					Variant:     feedback.Soft,
					Description: strings.TrimSpace(errMsg),
				})
			})
			return
		}
		termEl := terminal.View(c, term).Grow(1).FillWidth().MinHeight(0)
		if st.termFocusPending {
			termEl.Focus()
			st.termFocusPending = false
		}
		st.terminalFocused = termEl.Focused()
	})
}
