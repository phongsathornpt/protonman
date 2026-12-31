//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func renderRightBar(st *appStore, bar ui.Reader[ui.TitleBar]) {
	ui.Column().Style(s.Dynamic(func() s.Attr {
		tok := st.tokens.Get()
		return s.Of(
			s.Width(s.Fill), s.Height(s.Fill),
			s.Background(tok.SurfaceLow),
		)
	})).Children(func() {
		// Header: 44dp drag region with macOS/CSD right clearance, segmented tabs, Expand + Close
		ui.Row().
			DragWindow().
			Style(s.Dynamic(func() s.Attr {
				b := bar.Get()
				tok := st.tokens.Get()
				h := max(b.Height, float32(44))
				right := float32(10)
				if b.Right > 0 {
					right = b.Right + 8
				}
				return s.Of(
					s.Width(s.Fill), s.Height(h), s.NoShrink(true),
					s.Padding(0, right, 0, 12),
					s.Align(s.Center), s.Justify(s.SpaceBetween),
					s.BorderWidth(0, 0, 1, 0),
					s.BorderColor(tok.BorderSubtle),
				)
			})).
			Children(func() {
				ui.Dynamic(func() {
					vm := st.vm.Get()
					tok := st.tokens.Get()
					tab := st.rightBarTab.Get()
					expanded := st.rightBarExpanded.Get()
					runningTerms := 0
					for _, t := range vm.Terminals {
						if t.Running {
							runningTerms++
						}
					}

					ui.Row().Style(s.Padding(3), s.Radius(radiusSM), s.Background(tok.SurfaceLowest), s.BorderWidth(1), s.BorderColor(tok.BorderSubtle), s.Gap(2), s.Align(s.Center)).Children(func() {
						rbHeaderTab(st, tok, "Overview", tab == "overview", false, 0, func() {
							st.confirmTermAction.Set("")
							st.termFocused.Set(false)
							st.rightBarTab.Set("overview")
							st.syncNow()
						})
						rbHeaderTab(st, tok, "Terminal", tab == "terminal", runningTerms > 0, len(vm.Terminals), func() {
							st.rightBarTab.Set("terminal")
							st.termFocusPending.Set(true)
							st.syncNow()
						})
					})

					ui.Row().Style(s.Gap(2), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						expIcon := "i-expand"
						expLabel := "Expand panel"
						if expanded {
							expIcon = "i-collapse"
							expLabel = "Collapse panel"
						}
						ghostIconBtn(st, expIcon, expLabel, func() {
							next := !st.rightBarExpanded.Peek()
							st.rightBarExpanded.Set(next)
							if next {
								st.rightBarWidth.Set(600)
							} else {
								st.rightBarWidth.Set(defaultRightBarWidth)
							}
						})
						ghostIconBtn(st, "i-panel-right", "Close workspace pane", func() {
							st.confirmTermAction.Set("")
							st.termFocused.Set(false)
							st.toggleRightBar()
						})
					})
				})
			})

		ui.Show(func() bool { return st.rightBarTab.Get() == "terminal" }, func() {
			renderRightBarTerminal(st)
		}, func() {
			renderRightBarOverview(st)
		})
	})
}

func rbHeaderTab(st *appStore, tok CatppuccinTokens, label string, active, dot bool, count int, onClick func()) {
	bg := s.Transparent
	fg := tok.Muted
	if active {
		bg = tok.SurfaceContainer
		fg = tok.FG
	}
	ui.Row().
		Label(label).
		Role(ui.RoleTab).
		Style(
			s.Padding(4, 10),
			s.Radius(radiusSM-1),
			s.Background(bg),
			s.Align(s.Center),
			s.Gap(5),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(tok.SurfaceHigh)),
		).
		OnClick(onClick).
		Children(func() {
			if dot {
				statusDot(st, "online", 6)
			}
			ui.Text(label).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(fg), s.NoWrap(true))
			if count > 1 {
				ui.Textf("%d", count).Style(s.FontSize(10.5), s.TextColor(tok.Faint))
			}
		})
}

func rbSection(st *appStore, tok CatppuccinTokens, id, title, badge string, defaultOpen bool, body func()) {
	_ = st.toolRev.Get()
	open := st.isToolOpen("rb-sec:"+id, defaultOpen)
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		chev := "i-chev-right"
		if open {
			chev = "i-chev-down"
		}
		ui.Row().
			Label(title).
			Role(ui.RoleButton).
			Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Cursor(s.CursorPointer), s.Padding(2, 0)).
			OnClick(func() { st.toggleToolOpen("rb-sec:"+id, open) }).
			Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
					icon(chev, 10, tok.Faint)
					sectionLabel(st, title)
				})
				if badge != "" {
					ui.Text(badge).Style(s.FontSize(11), s.TextColor(tok.Faint), s.NoWrap(true))
				}
			})
		if open {
			body()
		}
	})
}

func renderRightBarOverview(st *appStore) {
	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(12, 12, 18, 12), s.Gap(14)).Children(func() {
			ui.Dynamic(func() {
				vm := st.vm.Get()
				tok := st.tokens.Get()

				// Active session / runtime telemetry card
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
					ui.Column().Style(s.Width(s.Fill), s.Padding(11, 12), s.Radius(radiusMD), s.Background(tok.SurfaceContainer), s.BorderWidth(1), s.BorderColor(tok.OutlineVar), s.Gap(8)).Children(func() {
						ui.Row().Style(styleRowBetween, s.Gap(8)).Children(func() {
							ui.Row().Style(s.Align(s.Center), s.Gap(7), s.Grow(1), s.MinWidth(0)).Children(func() {
								icon(agentIconID(vm.ActiveAgent.ID), 15, tok.Primary)
								ui.Text(vm.ActiveAgent.DisplayName).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(tok.FG), styleTruncate)
							})
							badgePill(st, stateLabel, stateTone)
						})

						if vm.Runtime.Model != "" || vm.Runtime.Reasoning != "" || vm.Runtime.PermissionMode != "" {
							ui.Row().Style(s.Width(s.Fill), s.Gap(5), s.Align(s.Center), s.Wrap(true)).Children(func() {
								if vm.Runtime.Model != "" {
									shortModel := vm.Runtime.Model
									if _, m, ok := strings.Cut(shortModel, "/"); ok {
										shortModel = m
									}
									ui.Text(shortModel).Style(s.FontSize(11), s.TextColor(tok.Muted), styleTruncate)
								}
								if vm.Runtime.Reasoning != "" && vm.Runtime.Reasoning != "auto" {
									rLabel := vm.Runtime.Reasoning
									if len(rLabel) > 0 {
										rLabel = strings.ToUpper(rLabel[:1]) + rLabel[1:]
									}
									badgePill(st, rLabel, "info")
								}
								if vm.Runtime.PermissionMode != "" {
									modeTone := ""
									modeLabel := vm.Runtime.PermissionMode
									switch vm.Runtime.PermissionMode {
									case "always-approve":
										modeTone = "warn"
										modeLabel = "Auto-approve"
									case "plan":
										modeTone = "accent"
										modeLabel = "Plan"
									case "ask":
										modeLabel = "Ask"
									case "default":
										modeLabel = "Default"
									}
									badgePill(st, modeLabel, modeTone)
								}
							})
						}

						if vm.Inspector.ContextLimit > 0 {
							pct := min(100, int((vm.Inspector.ContextUsed*100)/max(1, vm.Inspector.ContextLimit)))
							fill := tok.Primary
							if pct >= 92 {
								fill = tok.Danger
							} else if pct >= 80 {
								fill = tok.Warn
							}
							ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
								ui.Row().Style(styleRowBetween).Children(func() {
									ui.Text("Context window").Style(s.FontSize(11), s.TextColor(tok.Faint))
									ui.Textf("%s / %s (%d%%)", formatCompactTokens(vm.Inspector.ContextUsed), formatCompactTokens(vm.Inspector.ContextLimit), pct).
										Style(s.FontSize(11), s.Font(fontMono), s.TextColor(tok.Muted))
								})
								ui.Box().Style(s.Width(s.Fill), s.Height(4), s.Radius(2), s.Background(tok.SurfaceHigh), s.Overflow(s.Clip)).Children(func() {
									frac := float32(pct) / 100.0
									if frac < 0.02 && pct > 0 {
										frac = 0.02
									}
									ui.Box().Style(s.Width(s.Percent(frac*100)), s.Height(4), s.Background(fill))
								})
							})
						}
					})
				}

				// Balanced Diff summary + Terminal launcher
				ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					ui.Row().Style(s.Grow(1), s.Padding(8, 10), s.Radius(radiusSM), s.Background(tok.SurfaceContainer), s.BorderWidth(1), s.BorderColor(tok.BorderSubtle), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
							icon("i-diff", 12, tok.Muted)
							ui.Text("Changes").Style(s.FontSize(11.5), s.TextColor(tok.Muted))
						})
						ui.Row().Style(s.Align(s.Center), s.Gap(5), s.NoShrink(true)).Children(func() {
							ui.Textf("+%d", vm.Inspector.DiffAdd).Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(tok.Success))
							ui.Textf("-%d", vm.Inspector.DiffDel).Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(tok.Danger))
						})
					})
					termBtnLabel := "Terminal"
					if len(vm.Terminals) > 0 {
						termBtnLabel = fmt.Sprintf("Term (%d)", len(vm.Terminals))
					}
					ui.Row().
						Label("Open Terminal tab").
						Role(ui.RoleButton).
						Style(s.Padding(8, 11), s.Radius(radiusSM), s.Background(tok.SurfaceHigh), s.BorderWidth(1), s.BorderColor(tok.OutlineVar), s.Align(s.Center), s.Gap(5), s.NoShrink(true), s.Cursor(s.CursorPointer), s.Hover(s.Background(tok.SurfaceHighest))).
						OnClick(func() {
							if len(vm.Terminals) == 0 && st.ctrl != nil {
								st.ctrl.StartTerminal()
							}
							st.rightBarTab.Set("terminal")
							st.syncNow()
						}).
						Children(func() {
							icon("i-terminal", 12, tok.FG)
							ui.Text(termBtnLabel).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(tok.FG), s.NoWrap(true))
						})
				})

				// Cohesive Goal & Plan card with progress bar
				goalBadge := ""
				if vm.Inspector.TodoCount > 0 {
					goalBadge = fmt.Sprintf("%d/%d done", vm.Inspector.TodoDone, vm.Inspector.TodoCount)
				}
				rbSection(st, tok, "goal", "GOAL & PLAN", goalBadge, true, func() {
					ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(radiusMD), s.Background(tok.SurfaceContainer), s.BorderWidth(1), s.BorderColor(tok.BorderSubtle), s.Gap(8)).Children(func() {
						if vm.Inspector.Goal != "" {
							ui.Text(vm.Inspector.Goal).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tok.FG), s.LineHeight(1.4))
						}
						if vm.Inspector.TodoCount > 0 {
							pct := float32(vm.Inspector.TodoDone*100) / float32(max(1, vm.Inspector.TodoCount))
							ui.Box().Style(s.Width(s.Fill), s.Height(3), s.Radius(2), s.Background(tok.SurfaceHigh), s.Overflow(s.Clip)).Children(func() {
								ui.Box().Style(s.Width(s.Percent(pct)), s.Height(3), s.Background(tok.Success))
							})
						}
						if len(vm.Inspector.TodoItems) == 0 {
							if vm.Inspector.Goal == "" {
								ui.Text("No active goal or tasks").Style(s.FontSize(11.5), s.TextColor(tok.Faint))
							} else {
								ui.Text("No tasks tracked yet").Style(s.FontSize(11), s.TextColor(tok.Faint))
							}
						} else {
							ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
								for _, td := range vm.Inspector.TodoItems {
									ui.Row().Style(s.Width(s.Fill), s.Gap(7), s.Align(s.Center)).Children(func() {
										if td.Status == "in_progress" {
											spinner(spinnerSM)
										} else {
											statusDot(st, td.Status, 6)
										}
										fg := tok.Muted
										if td.Status == "completed" {
											fg = tok.Faint
										} else if td.Status == "in_progress" {
											fg = tok.FG
										}
										ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
											ui.Text(td.Text).Style(s.FontSize(11.5), s.TextColor(fg), styleTruncate)
										})
									})
								}
							})
						}
					})
				})

				// Subagents (active-first, expandable progress cards)
				if len(vm.Subagents) > 0 {
					ordered := orderedSubagents(vm.Subagents)
					activeCount := len(model.ActiveSubagents(ordered))
					saBadge := fmt.Sprintf("%d", len(ordered))
					if activeCount > 0 {
						if activeCount == len(ordered) {
							saBadge = fmt.Sprintf("%d active", activeCount)
						} else {
							saBadge = fmt.Sprintf("%d/%d active", activeCount, len(ordered))
						}
					}
					rbSection(st, tok, "subagents", "SUBAGENTS", saBadge, true, func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							for _, sa := range ordered {
								renderRightBarSubagentCard(st, tok, sa)
							}
						})
					})
				}

				// Recent tools with basename-focused labels and colored diff stats
				if len(vm.Inspector.RecentTools) > 0 {
					rbSection(st, tok, "tools", "RECENT TOOLS", fmt.Sprintf("%d", len(vm.Inspector.RecentTools)), true, func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
							for _, rt := range vm.Inspector.RecentTools {
								verb, target, verbIcon := formatRecentToolSummary(rt)
								ui.Row().Style(s.Width(s.Fill), s.Padding(6, 8), s.Radius(radiusSM), s.Background(tok.SurfaceContainer), s.BorderWidth(1), s.BorderColor(tok.BorderSubtle), s.Align(s.Center), s.Gap(7)).Children(func() {
									statusDot(st, rt.Status, 5)
									icon(verbIcon, 11, tok.Muted)
									if verb != "" {
										ui.Text(verb).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(tok.Muted), s.NoShrink(true))
									}
									ui.Box().Tooltip(target).Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
										ui.Text(target).Style(s.Width(s.Fill), s.FontSize(11.5), s.TextColor(tok.FG), styleTruncate)
									})
									if rt.Subtitle != "" {
										renderToolSubtitle(tok, rt.Subtitle)
									}
								})
							}
						})
					})
				}

				// Clickable Skills toggles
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
				rbSection(st, tok, "skills", "SKILLS", skillsBadge, true, func() {
					if len(vm.Inspector.Skills) == 0 {
						ui.Text("No skills discovered").Style(s.FontSize(11.5), s.TextColor(tok.Faint))
						return
					}
					ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						for _, sk := range vm.Inspector.Skills {
							sk := sk
							bg := tok.SurfaceContainer
							border := tok.BorderSubtle
							if sk.Active {
								bg = tok.PrimaryContainer
								border = tok.Primary
							}
							desc := strings.Join(strings.Fields(sk.Description), " ")
							ui.Row().
								Label(sk.Name).
								Role(ui.RoleButton).
								Tooltip(model.NonEmpty(desc, sk.Name)).
								Style(s.Width(s.Fill), s.Padding(7, 9), s.Radius(radiusSM), s.Background(bg), s.BorderWidth(1), s.BorderColor(border), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8), s.Cursor(s.CursorPointer), s.Hover(s.Background(tok.SurfaceHigh))).
								OnClick(func() {
									if st.ctrl != nil && vm.ActiveSession != nil {
										st.ctrl.ToggleSkill(vm.ActiveSession.ID, sk.Name)
									}
									st.syncNow()
								}).
								Children(func() {
									ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip), s.Gap(1)).Children(func() {
										ui.Text(sk.Name).Style(s.Width(s.Fill), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tok.FG), styleTruncate)
										if desc != "" {
											ui.Text(desc).Style(s.Width(s.Fill), s.FontSize(11), s.TextColor(tok.Muted), styleTruncate)
										}
									})
									if sk.Active {
										badgePill(st, "Active", "ok")
									}
								})
						}
					})
				})

				// Structured Key-Value Memory entries (projected in store.syncNow)
				wsMem := st.wsMemory.Get()
				glMem := st.glMemory.Get()
				memTotal := len(wsMem) + len(glMem)
				memBadge := ""
				if memTotal > 0 {
					memBadge = fmt.Sprintf("%d", memTotal)
				}
				rbSection(st, tok, "memory", "MEMORY", memBadge, memTotal > 0, func() {
					if memTotal == 0 {
						ui.Text("No saved memory entries").Style(s.FontSize(11.5), s.TextColor(tok.Faint))
						return
					}
					ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						for _, m := range wsMem {
							renderMemoryRow(st, tok, m.k, m.v, "ws")
						}
						for _, m := range glMem {
							renderMemoryRow(st, tok, m.k, m.v, "global")
						}
					})
				})
			})
		})
	})
}

const maxVisibleSubagentSteps = 6

func subagentStatusMeta(status string) (label, tone string, running bool) {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "running", "in_progress":
		return "Working", "accent", true
	case "starting":
		return "Starting", "accent", true
	case "pending", "queued":
		return "Queued", "warn", false
	case "requires_action":
		return "Action", "warn", false
	case "completed", "done", "ok", "success":
		return "Done", "ok", false
	case "failed", "error", "denied":
		return "Failed", "danger", false
	case "cancelled", "canceled", "interrupted":
		return "Stopped", "", false
	default:
		return model.NonEmpty(strings.TrimSpace(status), "Idle"), "", false
	}
}

func orderedSubagents(items []model.SubagentView) []model.SubagentView {
	if len(items) <= 1 {
		return items
	}
	out := make([]model.SubagentView, 0, len(items))
	for _, sa := range items {
		if sa.IsActive() {
			out = append(out, sa)
		}
	}
	for _, sa := range items {
		if !sa.IsActive() {
			out = append(out, sa)
		}
	}
	return out
}

func subagentStepProgress(steps []model.SubagentStepView) (done, failed, activeIdx int) {
	activeIdx = -1
	for i, step := range steps {
		switch strings.ToLower(strings.TrimSpace(step.Status)) {
		case "completed", "done", "ok", "success":
			done++
		case "failed", "error", "denied":
			failed++
		case "running", "in_progress", "starting":
			activeIdx = i
		}
	}
	if activeIdx < 0 && len(steps) > 0 {
		activeIdx = len(steps) - 1
	}
	return done, failed, activeIdx
}

func renderRightBarSubagentCard(st *appStore, tok CatppuccinTokens, sa model.SubagentView) {
	id := "rb-sa-" + sa.ID
	_ = st.toolRev.Get()
	open := st.isToolOpen(id, true)
	profileLabel := model.SubagentProfileCode(sa.Profile)
	if profileLabel == "" {
		profileLabel = "SUB"
	}
	statusLabel, statusTone, running := subagentStatusMeta(sa.Status)
	task := model.NonEmpty(strings.TrimSpace(sa.Task), model.NonEmpty(strings.TrimSpace(sa.Profile), sa.ID))
	summary := strings.TrimSpace(sa.Summary)
	showSummary := summary != "" && !strings.EqualFold(summary, task)
	runtimeHint := strings.TrimSpace(sa.RuntimeName)
	if strings.EqualFold(runtimeHint, "protonman") || strings.EqualFold(runtimeHint, sa.Profile) || strings.EqualFold(runtimeHint, profileLabel) {
		runtimeHint = ""
	}
	doneSteps, failedSteps, activeStepIdx := subagentStepProgress(sa.Steps)
	totalSteps := len(sa.Steps)
	hasRunningStep := false
	if activeStepIdx >= 0 && activeStepIdx < totalSteps {
		sLow := strings.ToLower(strings.TrimSpace(sa.Steps[activeStepIdx].Status))
		hasRunningStep = sLow == "running" || sLow == "in_progress" || sLow == "starting"
	}

	cardBG := tok.SurfaceContainer
	cardBorder := tok.BorderSubtle
	if running {
		cardBG = colorMix(tok.SurfaceContainer, tok.Primary, 0.06)
		cardBorder = colorMix(tok.OutlineVar, tok.Primary, 0.45)
	}

	ui.Column().Style(
		s.Width(s.Fill),
		s.Radius(radiusMD),
		s.Background(cardBG),
		s.BorderWidth(1),
		s.BorderColor(cardBorder),
		s.Overflow(s.Clip),
	).Children(func() {
		// Entire header (meta row + task title) acts as one generous toggle target.
		ui.Column().
			Label(task).
			Role(ui.RoleButton).
			Tooltip(task).
			Style(
				s.Width(s.Fill),
				s.Padding(9, 10),
				s.Gap(6),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(tok.SurfaceHigh)),
				ui.Animate(timelineHoverAnim),
			).
			OnClick(func() { st.toggleToolOpen(id, open) }).
			Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(6)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(5), s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
						disclosureChevron(open, 10, tok.Faint)
						if open && running && hasRunningStep {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(tok.Primary), s.NoShrink(true))
						} else {
							statusGlyph(st, tok, sa.Status, 11)
						}
						badgePill(st, profileLabel, "")
						if runtimeHint != "" {
							ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
								ui.Text(runtimeHint).Style(s.Width(s.Fill), s.FontSize(10.5), s.TextColor(tok.Faint), styleTruncate)
							})
						}
					})
					badgePill(st, statusLabel, statusTone)
				})
				ui.Box().Style(s.Width(s.Fill), s.Overflow(s.Clip)).Children(func() {
					ui.Text(task).Style(s.Width(s.Fill), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tok.FG), s.LineHeight(1.35))
				})
				if !open && running && activeStepIdx >= 0 && activeStepIdx < totalSteps {
					cur := sa.Steps[activeStepIdx]
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(4, 7),
						s.Radius(radiusSM),
						s.Background(tok.SurfaceLow),
						s.Align(s.Center),
						s.Gap(6),
						s.Overflow(s.Clip),
					).Children(func() {
						if running && hasRunningStep {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(tok.Primary), s.NoShrink(true))
						} else {
							statusGlyph(st, tok, cur.Status, 10)
						}
						ui.Box().Tooltip(cur.Title).Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
							ui.Text(cur.Title).Style(s.Width(s.Fill), s.FontSize(11), s.TextColor(tok.Muted), styleTruncate)
						})
						ui.Textf("%d/%d", doneSteps, totalSteps).Style(s.FontSize(10.5), s.Font(fontMono), s.TextColor(tok.Faint), s.NoWrap(true), s.NoShrink(true))
					})
				}
			})

		if open && (showSummary || totalSteps > 0) {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(7, 10, 9, 10),
				s.Gap(7),
				s.BorderWidth(1, 0, 0, 0),
				s.BorderColor(tok.BorderSubtle),
				s.Enter(s.Opacity(0), s.Translate(0, -4)),
				s.Exit(s.Opacity(0), s.Translate(0, -2)),
				ui.Animate(timelineFoldAnim),
			).Children(func() {
				if showSummary {
					ui.Box().Style(s.Width(s.Fill), s.Overflow(s.Clip)).Children(func() {
						ui.Text(summary).Style(s.Width(s.Fill), s.FontSize(11), s.TextColor(tok.Muted), s.LineHeight(1.38))
					})
				}
				if totalSteps > 0 {
					progressPct := float32((doneSteps+failedSteps)*100) / float32(max(1, totalSteps))
					if running && progressPct < 8 {
						progressPct = 8
					}
					barColor := tok.Primary
					if !running && failedSteps > 0 {
						barColor = tok.Danger
					} else if !running && doneSteps == totalSteps {
						barColor = tok.Success
					}
					ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
						ui.Row().Style(styleRowBetween, s.Gap(6)).Children(func() {
							ui.Text("Steps").Style(s.FontSize(10.5), s.FontWeight(s.Semibold), s.TextColor(tok.Faint))
							ui.Textf("%d/%d", doneSteps+failedSteps, totalSteps).Style(s.FontSize(10.5), s.Font(fontMono), s.TextColor(tok.Muted), s.NoWrap(true))
						})
						ui.Box().Style(s.Width(s.Fill), s.Height(3), s.Radius(2), s.Background(tok.SurfaceLowest), s.Overflow(s.Clip)).Children(func() {
							ui.Box().Style(s.Width(s.Percent(progressPct)), s.Height(3), s.Background(barColor))
						})
						start := max(0, totalSteps-maxVisibleSubagentSteps)
						if start > 0 {
							ui.Textf("+%s", model.Plural(start, "earlier step", "earlier steps")).Style(s.FontSize(10.5), s.TextColor(tok.Faint), s.PaddingLeft(2))
						}
						ui.Column().Style(s.Width(s.Fill), s.PaddingLeft(9), s.BorderWidth(0, 0, 0, 2), s.BorderColor(tok.BorderSubtle), s.Gap(4)).Children(func() {
							for _, step := range sa.Steps[start:] {
								stLow := strings.ToLower(strings.TrimSpace(step.Status))
								textColor := tok.Muted
								weight := s.Regular
								switch stLow {
								case "running", "in_progress", "starting":
									textColor = tok.FG
									weight = s.Medium
								case "completed", "done", "ok", "success":
									textColor = tok.Faint
								case "failed", "error", "denied":
									textColor = tok.Danger
								}
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
									statusGlyph(st, tok, step.Status, 10)
									ui.Box().Tooltip(step.Title).Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
										ui.Text(step.Title).Style(s.Width(s.Fill), s.FontSize(11), s.FontWeight(weight), s.TextColor(textColor), styleTruncate)
									})
								})
							}
						})
					})
				}
			})
		}
	})
}

func renderMemoryRow(st *appStore, tok CatppuccinTokens, key, val, scope string) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(6, 9), s.Radius(radiusSM), s.Background(tok.SurfaceContainer), s.BorderWidth(1), s.BorderColor(tok.BorderSubtle), s.Gap(2)).Children(func() {
		ui.Row().Style(styleRowBetween, s.Gap(6)).Children(func() {
			if key != "" {
				ui.Text(key).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(tok.FG), styleTruncate)
			} else {
				ui.Text("memory").Style(s.FontSize(10.5), s.TextColor(tok.Faint))
			}
			scopeTone := "info"
			if scope == "global" {
				scopeTone = ""
			}
			badgePill(st, scope, scopeTone)
		})
		if val != "" {
			ui.Text(val).Style(s.FontSize(11), s.TextColor(tok.Muted), s.LineHeight(1.35))
		}
	})
}

func formatToolSubtitleLabel(sub string) string {
	trimmed := strings.TrimSpace(sub)
	if strings.HasPrefix(strings.ToLower(trimmed), "the subagent is working in the background") {
		return "Background"
	}
	return sub
}

func renderToolSubtitle(tok CatppuccinTokens, sub string) {
	if strings.HasPrefix(sub, "+") {
		if addPart, delPart, ok := strings.Cut(sub, " -"); ok {
			ui.Row().Style(s.Gap(4), s.NoShrink(true)).Children(func() {
				ui.Text(addPart).Style(s.FontSize(11), s.Font(fontMono), s.FontWeight(s.Semibold), s.TextColor(tok.Success), s.NoWrap(true))
				ui.Text("-"+delPart).Style(s.FontSize(11), s.Font(fontMono), s.FontWeight(s.Semibold), s.TextColor(tok.Danger), s.NoWrap(true))
			})
			return
		}
	}
	label := formatToolSubtitleLabel(sub)
	ui.Box().Tooltip(sub).Style(s.NoShrink(true), s.MaxWidth(120), s.Overflow(s.Clip)).Children(func() {
		ui.Text(label).Style(s.Width(s.Fill), s.FontSize(11), s.TextColor(tok.Faint), styleTruncate)
	})
}

func formatRecentToolSummary(rt model.ToolSummary) (verb, target, ic string) {
	if rt.Verb != "" || rt.Icon != "" {
		v := rt.Verb
		ic = model.NonEmpty(rt.Icon, "i-file")
		clean := strings.TrimSpace(rt.Target)
		if clean == "" {
			clean = strings.TrimSpace(rt.Title)
		}
		if strings.EqualFold(v, "Subagent") && strings.EqualFold(clean, "subagent") {
			return "", "Subagent", ic
		}
		if strings.Contains(clean, "/") && !strings.HasPrefix(clean, "http") && v != "Ran" {
			clean = filepath.Base(clean)
		}
		return v, clean, ic
	}
	return formatRecentTool(rt.Title)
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

func renderRightBarTerminal(st *appStore) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Dynamic(func() {
			vm := st.vm.Get()
			tok := st.tokens.Get()
			confirm := st.confirmTermAction.Get()
			active := model.ActiveTerminal(vm)

			if len(vm.Terminals) > 0 {
				ui.Row().Style(
					s.Width(s.Fill), s.Padding(6, 10), s.Gap(6), s.NoShrink(true),
					s.Align(s.Center), s.Justify(s.SpaceBetween),
					s.BorderWidth(0, 0, 1, 0), s.BorderColor(tok.BorderSubtle),
				).Children(func() {
					ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Grow(1), s.MinWidth(0), s.Overflow(s.ScrollX)).Children(func() {
						for i, term := range vm.Terminals {
							term := term
							label := fmt.Sprintf("Term %d", i+1)
							if term.Title != "" {
								label = term.Title
							}
							isAct := active != nil && active.ID == term.ID
							bg := tok.SurfaceContainer
							border := tok.BorderSubtle
							fg := tok.Muted
							if isAct {
								bg = tok.PrimaryContainer
								border = tok.Primary
								fg = tok.OnPrimaryContainer
							}
							dotState := "idle"
							if term.Running {
								dotState = "online"
							}
							ui.Row().
								Label(label).
								Role(ui.RoleTab).
								Style(s.Padding(4, 9), s.Radius(radiusSM), s.Background(bg), s.BorderWidth(1), s.BorderColor(border), s.Align(s.Center), s.Gap(5), s.NoShrink(true), s.Cursor(s.CursorPointer), s.Hover(s.Background(tok.SurfaceHigh))).
								OnClick(func() {
									st.confirmTermAction.Set("")
									st.activeTerminalID.Set(term.ID)
									st.syncNow()
								}).
								Children(func() {
									statusDot(st, dotState, 6)
									ui.Text(label).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(fg), s.NoWrap(true))
								})
						}
					})
					ui.Row().Style(s.Gap(2), s.NoShrink(true)).Children(func() {
						ghostIconBtn(st, "i-plus", "New terminal", func() {
							st.confirmTermAction.Set("")
							if st.ctrl != nil {
								st.ctrl.StartTerminal()
							}
							st.syncNow()
						})
						if active != nil {
							ghostIconBtn(st, "i-refresh", "Clear terminal", func() {
								st.confirmTermAction.Set("")
								if st.termHost != nil {
									st.termHost.clear(active.ID)
								}
								if st.ctrl != nil {
									st.ctrl.ClearTerminal(active.ID)
								}
							})
							ghostIconBtn(st, "i-stop", "Kill terminal", func() {
								st.confirmTermAction.Set("kill:" + active.ID)
							})
							ghostIconBtn(st, "i-close", "Close terminal", func() {
								st.confirmTermAction.Set("close:" + active.ID)
							})
						}
					})
				})
			}

			// Inline confirmation bar for destructive terminal actions
			if active != nil && (confirm == "kill:"+active.ID || confirm == "close:"+active.ID) {
				isKill := confirm == "kill:"+active.ID
				msg := "Close terminal?"
				btnLabel := "Close"
				if isKill {
					msg = "Kill terminal process?"
					btnLabel = "Kill"
				}
				ui.Row().Style(styleRowBetween, s.Padding(6, 10), s.Background(tok.DangerContainer), s.BorderWidth(0, 0, 1, 0), s.BorderColor(tok.Danger), s.NoShrink(true)).Children(func() {
					ui.Text(msg).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(tok.Danger))
					ui.Row().Style(s.Gap(6)).Children(func() {
						actionButton(st, "Cancel", "ghost", func() { st.confirmTermAction.Set("") })
						actionButton(st, btnLabel, "danger", func() {
							st.confirmTermAction.Set("")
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
				ui.Text(vm.TerminalError).Style(s.FontSize(12), s.TextColor(tok.Danger), s.Padding(12))
			}
			if active == nil {
				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Padding(20)).Children(func() {
					icon("i-terminal", 26, tok.Faint)
					ui.Text("No terminal running").Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tok.FG))
					ui.Text("Starts your local shell in this workspace.").Style(s.FontSize(11.5), s.TextColor(tok.Faint))
					ui.Box().Style(s.PaddingTop(4)).Children(func() {
						actionButton(st, "Open terminal", "primary", func() {
							if st.ctrl != nil {
								st.ctrl.StartTerminal()
							}
							st.syncNow()
						})
					})
				})
				return
			}
			if st.termHost == nil {
				return
			}
			term, errMsg := st.termHost.getOrCreate(active.ID, tok)
			if errMsg != "" {
				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Padding(14), s.Gap(6)).Children(func() {
					ui.Text("Ghostty terminal library unavailable").Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(tok.Warn))
					ui.Text(strings.TrimSpace(errMsg)).Style(s.FontSize(11.5), s.TextColor(tok.Muted))
				})
				return
			}
			tv := terminal.View(term).
				Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).
				OnFocus(func(focused bool) {
					st.termFocused.Set(focused)
				})
			if st.termFocusPending.Peek() {
				st.termFocusPending.Set(false)
				tv.Focus()
			}
		})
	})
}
