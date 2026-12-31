//go:build desktop_mygo

package mygoui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func buildComposerAgentOptions(agents []model.AgentView, activeAgentID string) (selectable, unavailable []model.AgentView) {
	activeAgentID = strings.TrimSpace(activeAgentID)
	for _, ag := range agents {
		// Remote SSH hosts are scoped to remote projects, not local ACP switching.
		if strings.HasPrefix(ag.ID, "ssh:") {
			continue
		}
		if ag.Enabled || (ag.ID != "" && ag.ID == activeAgentID) {
			selectable = append(selectable, ag)
		} else {
			unavailable = append(unavailable, ag)
		}
	}
	return selectable, unavailable
}

func agentSwitchStateDot(state string) string {
	switch state {
	case "connected":
		return "online"
	case "starting":
		return "working"
	case "auth_required":
		return "warn"
	case "failed", "missing":
		return "error"
	default:
		return "idle"
	}
}

func switchComposerAgent(st *appStore, target model.AgentView) {
	st.agentPickerOpen.Set(false)
	if st.ctrl == nil {
		return
	}
	vm := st.vm.Peek()
	snap := st.ctrl.Snapshot()
	activeAgentID := controller.ProtonmanAgentID
	if vm.ActiveAgent != nil && strings.TrimSpace(vm.ActiveAgent.ID) != "" {
		activeAgentID = strings.TrimSpace(vm.ActiveAgent.ID)
	} else if strings.TrimSpace(snap.State.ActiveAgentID) != "" {
		activeAgentID = strings.TrimSpace(snap.State.ActiveAgentID)
	}
	if target.ID == activeAgentID {
		st.clearPendingAgentSwitch()
		return
	}
	if !target.Enabled || target.State == "missing" {
		st.clearPendingAgentSwitch()
		st.openAgentDetail(target.ID)
		return
	}
	if target.State == "auth_required" {
		st.clearPendingAgentSwitch()
		st.showToast("Sign in required for " + target.DisplayName)
		st.openAgentDetail(target.ID)
		return
	}
	if strings.HasPrefix(activeAgentID, "ssh:") || vm.Host.Remote {
		st.clearPendingAgentSwitch()
		st.showToast("Remote SSH sessions stay on their host")
		return
	}

	fromKey := st.activeDraftKey(snap)
	projID := strings.TrimSpace(snap.State.ActiveProjectID)

	st.mu.Lock()
	st.pendingDraftCarry = &composerDraftCarry{
		fromKey:       fromKey,
		targetAgentID: target.ID,
	}
	if target.State == "connected" {
		st.pendingSwitchAgentID = ""
		st.pendingSwitchProjID = ""
	} else {
		st.pendingSwitchAgentID = target.ID
		st.pendingSwitchProjID = projID
	}
	st.mu.Unlock()

	if target.State == "connected" {
		st.pendingAgentSwitchSig.Set("")
		st.ctrl.SetSelectedAgent(target.ID)
		st.newSessionInProject(projID, target.ID)
		return
	}

	st.pendingAgentSwitchSig.Set(target.ID)
	st.ctrl.SetSelectedAgent(target.ID)

	// Re-read in case the agent connected immediately after SetSelectedAgent.
	snap2 := st.ctrl.Snapshot()
	nowState := target.State
	for i := range snap2.CLIAgents {
		if snap2.CLIAgents[i].ID == target.ID {
			nowState = snap2.CLIAgents[i].State
			break
		}
	}
	if nowState == "connected" {
		st.mu.Lock()
		st.pendingSwitchAgentID = ""
		st.pendingSwitchProjID = ""
		st.mu.Unlock()
		st.pendingAgentSwitchSig.Set("")
		st.newSessionInProject(projID, target.ID)
		return
	}
	if target.State == "failed" && nowState == "failed" {
		targetID := target.ID
		st.showToast("Starting " + target.DisplayName + "…")
		st.runAsync(func() error {
			return st.ctrl.ConnectAgent(targetID)
		}, func(err error) {
			if err != nil {
				st.clearPendingAgentSwitch()
				st.showToast(err.Error())
			}
		})
		return
	}
	st.showToast("Starting " + target.DisplayName + "…")
}

func renderComposerAgentPicker(st *appStore, tok CatppuccinTokens, vm model.ViewModel, popoverAnchor ui.Element) {
	if len(vm.Agents) == 0 && vm.ActiveAgent == nil {
		return
	}
	activeID := controller.ProtonmanAgentID
	activeName := "Protonman"
	activeState := "connected"
	if vm.ActiveAgent != nil {
		activeID = model.NonEmpty(vm.ActiveAgent.ID, controller.ProtonmanAgentID)
		activeName = model.NonEmpty(vm.ActiveAgent.DisplayName, activeID)
		activeState = model.NonEmpty(vm.ActiveAgent.State, "connected")
	}

	isRemote := strings.HasPrefix(activeID, "ssh:") || vm.Host.Remote
	pendingID := st.pendingAgentSwitchSig.Get()
	pendingName := pendingID
	if pendingID != "" {
		if ag := model.FindAgent(vm.Agents, pendingID); ag != nil {
			pendingName = model.NonEmpty(ag.DisplayName, pendingID)
		}
	}
	isOpen := st.agentPickerOpen.Get()
	bg := tok.SurfaceLow
	border := tok.OutlineVar
	if isOpen || pendingID != "" {
		bg = tok.SurfaceHigh
		border = tok.Primary
	}

	triggerText := activeName
	triggerTip := "Switch ACP agent (starts a new session in this project)"
	if pendingID != "" {
		triggerText = "Starting " + pendingName + "…"
		triggerTip = "Connecting to " + pendingName + "…"
	} else if isRemote {
		triggerTip = "Remote SSH sessions stay on their host"
	}

	anchor := ui.Row().
		Label("Agent: " + activeName).
		Role(ui.RoleButton).
		Tooltip(triggerTip).
		Style(s.Of(
			s.Height(28),
			s.MaxWidth(156),
			s.Padding(0, 8),
			s.Gap(5),
			s.Radius(radiusSM),
			s.Background(bg),
			s.BorderWidth(1),
			s.BorderColor(border),
			s.Align(s.Center),
			s.Overflow(s.Clip),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(tok.SurfaceHigh)),
		))

	if isRemote && pendingID == "" {
		anchor.Disabled(true).Style(s.Opacity(0.65), s.Cursor(s.CursorDefault))
	} else {
		anchor.OnClick(func() {
			next := !st.agentPickerOpen.Peek()
			if next {
				st.modelPickerOpen.Set(false)
				st.composerMenu.Set("")
				sel, unavail := buildComposerAgentOptions(vm.Agents, activeID)
				all := append(append([]model.AgentView(nil), sel...), unavail...)
				idx := 0
				for i, ag := range all {
					if ag.ID == activeID {
						idx = i
						break
					}
				}
				st.agentPickerIndex.Set(idx)
			}
			st.agentPickerOpen.Set(next)
		})
	}

	anchor.Children(func() {
		if pendingID != "" {
			spinner(spinnerMD)
		} else {
			icon(agentIconID(activeID), 13, tok.Primary)
		}
		ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
			ui.Text(triggerText).Style(s.Width(s.Fill), s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(tok.FG), styleTruncate)
		})
		if pendingID == "" && !isRemote && activeState != "connected" && activeState != "idle" {
			statusDot(st, agentSwitchStateDot(activeState), 6)
		}
		if !isRemote {
			icon("i-chev-down", 11, tok.Faint)
		}
	})

	if isRemote {
		return
	}

	selectable, unavailable := buildComposerAgentOptions(vm.Agents, activeID)
	allAgents := append(append([]model.AgentView(nil), selectable...), unavailable...)
	ui.PopoverBase(popoverAnchor, st.agentPickerOpen, func(panel ui.Element) {
		panel.
			Focusable().
			Label("Select ACP agent").
			OnKey(func(ev ui.KeyEvent) bool {
				switch ev.Key {
				case ui.KeyDown:
					if len(allAgents) > 0 {
						st.agentPickerIndex.Update(func(i int) int { return (i + 1) % len(allAgents) })
					}
					return true
				case ui.KeyUp:
					if len(allAgents) > 0 {
						st.agentPickerIndex.Update(func(i int) int { return (i - 1 + len(allAgents)) % len(allAgents) })
					}
					return true
				case ui.KeyEnter:
					if len(allAgents) > 0 {
						idx := st.agentPickerIndex.Peek()
						if idx < 0 || idx >= len(allAgents) {
							idx = 0
						}
						switchComposerAgent(st, allAgents[idx])
					}
					return true
				case ui.KeyEscape:
					st.agentPickerOpen.Set(false)
					return true
				}
				return false
			}).
			Style(
				s.Width(284),
				s.MaxHeight(340),
				s.Radius(radiusLG),
				s.Background(tok.SurfaceContainer),
				s.BorderWidth(1),
				s.BorderColor(tok.Outline),
				s.Overflow(s.Clip),
			)
		panel.Focus()

		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			// Header
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(8, 12),
				s.Gap(2),
				s.Background(tok.SurfaceLow),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(tok.BorderSubtle),
				s.NoShrink(true),
			).Children(func() {
				ui.Text("ACP AGENT").Style(s.FontSize(10.5), s.FontWeight(s.Bold), s.TextColor(tok.Faint))
				ui.Text("Starts a new session and keeps your draft").Style(s.FontSize(11), s.TextColor(tok.Muted))
			})

			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(248)).Children(func() {
				ui.Dynamic(func() {
					hi := st.agentPickerIndex.Get()
					flatIdx := 0
					ui.Column().Style(s.Width(s.Fill), s.Padding(6), s.Gap(2)).Children(func() {
						for _, ag := range selectable {
							ag := ag
							idx := flatIdx
							flatIdx++
							isActive := ag.ID == activeID
							isPending := ag.ID == pendingID
							textCol := tok.FG
							weight := s.Regular
							if isActive {
								textCol = tok.OnPrimaryContainer
								weight = s.Semibold
							}
							subLabel := model.NonEmpty(ag.StateLabel, "Ready")
							if ag.State == "connected" {
								subLabel = "Connected"
							}
							pickerRow(tok, ag.DisplayName, isActive, isPending || idx == hi, func() {
								switchComposerAgent(st, ag)
							}, func() {
								ui.Row().Style(s.Align(s.Center), s.Gap(7), s.Grow(1), s.MinWidth(0)).Children(func() {
									icon(agentIconID(ag.ID), 14, tok.Primary)
									ui.Text(ag.DisplayName).Style(s.FontSize(12), s.FontWeight(weight), s.TextColor(textCol), s.Grow(1), s.MinWidth(0), styleTruncate)
								})
								if isActive {
									icon("i-check", 13, tok.Primary)
								} else if isPending {
									spinner(spinnerMD)
								} else {
									ui.Row().Style(s.Align(s.Center), s.Gap(5), s.NoShrink(true)).Children(func() {
										statusDot(st, agentSwitchStateDot(ag.State), 6)
										ui.Text(subLabel).Style(s.FontSize(11), s.TextColor(tok.Muted), s.NoWrap(true))
									})
								}
							})
						}

						if len(unavailable) > 0 {
							ui.Row().Style(s.Width(s.Fill), s.Padding(8, 8, 3, 8)).Children(func() {
								ui.Text("OTHER AGENTS").Style(s.FontSize(10.5), s.FontWeight(s.Bold), s.TextColor(tok.Faint))
							})
							for _, ag := range unavailable {
								ag := ag
								idx := flatIdx
								flatIdx++
								statusText := "Disabled"
								if !ag.Installed || ag.State == "missing" {
									statusText = "Not installed"
								}
								pickerRow(tok, ag.DisplayName+" ("+statusText+")", false, idx == hi, func() {
									switchComposerAgent(st, ag)
								}, func() {
									ui.Row().Style(s.Align(s.Center), s.Gap(7), s.Grow(1), s.MinWidth(0)).Children(func() {
										icon(agentIconID(ag.ID), 14, tok.Faint)
										ui.Text(ag.DisplayName).Style(s.FontSize(12), s.TextColor(tok.Muted), s.Grow(1), s.MinWidth(0), styleTruncate)
									})
									ui.Text(statusText).Style(s.FontSize(11), s.TextColor(tok.Faint), s.NoShrink(true))
								})
							}
						}
					})
				})
			})

			// Footer link to Settings -> Agents + keyboard hint
			pickerFooter(tok, func() {
				st.agentPickerOpen.Set(false)
				st.agentsSubTab.Set("runtimes")
				st.openSettings("agents")
			}, func() {
				ui.Text("Manage agents…").Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(tok.Muted))
				ui.Text("↑↓ · ⏎ · esc").Style(s.FontSize(11), s.TextColor(tok.Faint))
			}).Label("Manage agents…")
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: 8, EdgeMargin: 8})
}
