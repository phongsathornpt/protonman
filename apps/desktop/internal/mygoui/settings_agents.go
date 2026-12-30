//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
)

func renderSettingsAgents(st *appStore) {
	sub := st.agentsSubTab.Get()
	vm := st.vm.Get()
	tok := st.tokens.Get()
	detailKind := st.settingsDetailKind.Get()
	detailID := st.settingsDetailID.Get()
	editingAgent := sub == "runtimes" && (detailKind == "agent" || detailKind == "agent-new")

	ui.Column().Style(styleFull).Children(func() {
		if editingAgent {
			var existing *model.AgentView
			if detailKind == "agent" && detailID != "" {
				for i := range vm.Agents {
					if vm.Agents[i].ID == detailID {
						existing = &vm.Agents[i]
						break
					}
				}
			}
			ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
				renderAgentEditor(st, tok, existing, detailKind == "agent-new")
			})
			return
		}

		// Sub-tab header: Runtimes / Profiles with dirty guard.
		ui.Row().Style(styleRowBetween, s.Padding(12, 20), s.BorderWidth(0, 0, 1, 0), s.BorderColor(tok.BorderSubtle), s.NoShrink(true), s.Gap(8)).Children(func() {
			subIdx := ui.NewSignal(0)
			if sub == "profiles" {
				subIdx.Set(1)
			}
			ui.Segmented(subIdx, "Runtimes", "Profiles").OnChange(func() {
				next := "runtimes"
				if subIdx.Peek() == 1 {
					next = "profiles"
				}
				st.switchAgentsSubTab(next)
			})
			if sub == "runtimes" {
				ui.Row().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
					pillButton(st, "New agent", detailKind == "agent-new", func() {
						st.settingsDetailKind.Set("agent-new")
						st.settingsDetailID.Set("")
						st.agentInitKey = ""
						st.agentIDFieldErr.Set("")
						st.agentCmdFieldErr.Set("")
						st.modalError.Set("")
						st.modalNotice.Set("")
					})
					actionButton(st, "Recheck", "default", func() {
						if st.ctrl != nil {
							st.ctrl.RecheckAgents()
						}
					})
				})
			}
		})

		if sub == "profiles" {
			renderSettingsProfilesPane(st)
			return
		}

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(16, 20), s.Gap(14)).Children(func() {
				if errMsg := st.modalError.Get(); errMsg != "" {
					alertBanner(st, errMsg, "error")
				}
				if notice := st.modalNotice.Get(); notice != "" {
					alertBanner(st, notice, "success")
				}
				if len(vm.Agents) == 0 {
					emptyState(st, "i-cpu", "No ACP runtimes discovered", "Add a custom agent or click Recheck.")
					return
				}

				// Summary counts bar via model.AgentCounts.
				counts := model.AgentCounts(vm.Agents)
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true)).Children(func() {
					if counts.Connected > 0 {
						badgePill(st, fmt.Sprintf("%d connected", counts.Connected), "ok")
					}
					if counts.Ready > 0 {
						badgePill(st, fmt.Sprintf("%d ready", counts.Ready), "info")
					}
					if counts.Starting > 0 {
						badgePill(st, fmt.Sprintf("%d starting", counts.Starting), "warn")
					}
					if counts.AuthNeeded > 0 {
						badgePill(st, fmt.Sprintf("%d sign-in needed", counts.AuthNeeded), "warn")
					}
					if counts.Failed > 0 {
						badgePill(st, fmt.Sprintf("%d error", counts.Failed), "danger")
					}
					if counts.Missing > 0 {
						badgePill(st, fmt.Sprintf("%d not installed", counts.Missing), "")
					}
				})

				var installed, missing []model.AgentView
				for _, ag := range vm.Agents {
					if ag.Installed {
						installed = append(installed, ag)
					} else {
						missing = append(missing, ag)
					}
				}

				if len(installed) > 0 {
					sectionLabel(st, fmt.Sprintf("INSTALLED · %d", len(installed)))
					for _, ag := range installed {
						renderAgentCard(st, tok, ag)
					}
				}
				if len(missing) > 0 {
					sectionLabel(st, fmt.Sprintf("NOT INSTALLED · %d", len(missing)))
					for _, ag := range missing {
						renderAgentCard(st, tok, ag)
					}
				}
			})
		})
	})
}

func agentStateTone(state string) string {
	switch state {
	case "connected":
		return "ok"
	case "starting", "auth_required":
		return "warn"
	case "failed":
		return "danger"
	case "idle":
		return "info"
	default:
		return ""
	}
}

func renderAgentCard(st *appStore, tok CatppuccinTokens, ag model.AgentView) {
	enabledSig := ui.NewSignal(ag.Enabled)
	starting := ag.State == "starting"
	caps := model.AgentCapabilityLabels(ag.Capabilities)

	cardBox(st, func() {
		ui.Column().Key("ag:"+ag.ID).Style(s.Width(s.Fill), s.Padding(12, 14), s.Gap(8)).Children(func() {
			ui.Row().Style(styleRowBetween, s.Gap(10)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Grow(1), s.MinWidth(0)).Children(func() {
					icon(agentIconID(ag.ID), 16, tok.Primary)
					ui.Column().Style(s.Gap(1), s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
							ui.Text(ag.DisplayName).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(tok.FG))
							if ag.Version != "" {
								ui.Text("v"+strings.TrimPrefix(ag.Version, "v")).Style(s.FontSize(11), s.TextColor(tok.Faint))
							}
							if ag.ProtocolVersion > 0 {
								badgePill(st, fmt.Sprintf("ACP v%d", ag.ProtocolVersion), "")
							}
						})
						meta := ag.TransportLabel
						if ag.ResolvedPath != "" {
							meta += " · " + ag.ResolvedPath
						} else if ag.Command != "" {
							meta += " · " + ag.Command
						}
						ui.Text(meta).Style(s.FontSize(11), s.TextColor(tok.Faint), styleTruncate)
					})
				})
				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
					badgePill(st, ag.StateLabel, agentStateTone(ag.State))
					if !ag.IsProtonman {
						ui.Switch(enabledSig, "").Label("Enable "+ag.DisplayName).OnChange(func() {
							if st.ctrl == nil {
								return
							}
							agentID := ag.ID
							nextVal := enabledSig.Peek()
							st.runAsync(func() error {
								return st.ctrl.SetAgentEnabled(agentID, nextVal)
							}, func(err error) {
								if err != nil {
									enabledSig.Set(!nextVal)
									st.modalError.Set(err.Error())
								}
								st.syncNow()
							})
						})
					}
				})
			})

			if len(caps) > 0 {
				ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
					for _, capLabel := range caps {
						badgePill(st, capLabel, "")
					}
				})
			}

			if !ag.Installed && ag.InstallCmd != "" {
				renderCommandSnippet(st, ag.InstallCmd)
			}
			if ag.Error != "" {
				ui.Text(ag.Error).Style(s.FontSize(11.5), s.TextColor(tok.Danger), s.Wrap(true))
			}

			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				// Built-in Protonman cannot be disconnected; only non-Protonman connected runtimes expose Disconnect.
				if !ag.IsProtonman && ag.State == "connected" {
					actionButton(st, "Disconnect", "default", func() {
						if st.ctrl == nil {
							return
						}
						agentID := ag.ID
						st.runAsync(func() error {
							return st.ctrl.DisconnectAgent(agentID)
						}, func(err error) {
							if err != nil {
								st.modalError.Set(err.Error())
							}
							st.syncNow()
						})
					})
				} else if !ag.IsProtonman && ag.Installed && ag.Enabled {
					label := "Connect"
					if starting {
						label = "Starting…"
					}
					actionButtonOpts(st, label, "default", false, starting, func() {
						if st.ctrl == nil {
							return
						}
						agentID := ag.ID
						st.runAsync(func() error {
							return st.ctrl.ConnectAgent(agentID)
						}, func(err error) {
							if err != nil {
								st.modalError.Set(err.Error())
							}
							st.syncNow()
						})
					})
				}
				if !ag.IsProtonman {
					actionButton(st, "Edit", "default", func() {
						st.settingsDetailKind.Set("agent")
						st.settingsDetailID.Set(ag.ID)
						st.agentInitKey = ""
						st.agentIDFieldErr.Set("")
						st.agentCmdFieldErr.Set("")
						st.modalError.Set("")
						st.modalNotice.Set("")
					})
				}
				if ag.AuthState == "unauthenticated" || ag.State == "auth_required" {
					actionButton(st, "Sign in", "primary", func() {
						st.authAgentID.Set(ag.ID)
						st.openSettings("auth")
						if st.ctrl != nil && !ag.IsProtonman {
							st.ctrl.RefreshAgentAuthStatus(ag.ID)
						}
					})
				}
			})
		})
	})
}

func renderAgentEditor(st *appStore, tok CatppuccinTokens, existing *model.AgentView, isNew bool) {
	key := "new"
	if existing != nil {
		key = existing.ID
	}
	isCustom := isNew
	if existing != nil {
		isCustom = existing.Custom
	}
	if st.agentInitKey != key {
		st.agentInitKey = key
		st.agentIDFieldErr.Set("")
		st.agentCmdFieldErr.Set("")
		if existing != nil {
			st.agentIDDraft.Set(existing.ID)
			st.agentNewName.Set(existing.DisplayName)
			st.agentNewCommand.Set(existing.Command)
			st.agentNewArgs.Set(existing.Args)
			st.agentNewEnv.Set(existing.Env)
			st.agentAuthDraft.Set(existing.PreferredAuthMethod)
			st.agentEnabledDraft.Set(existing.Enabled)
			st.agentAutoStartDraft.Set(existing.AutoStart)
		} else {
			st.agentIDDraft.Set("")
			st.agentNewName.Set("")
			st.agentNewCommand.Set("")
			st.agentNewArgs.Set("")
			st.agentNewEnv.Set("")
			st.agentAuthDraft.Set("")
			st.agentEnabledDraft.Set(true)
			st.agentAutoStartDraft.Set(false)
		}
	}

	title := "Edit agent runtime"
	if isNew {
		title = "New custom ACP agent"
	} else if name := model.NonEmpty(st.agentNewName.Get(), st.agentIDDraft.Get()); name != "" {
		title = "Edit " + name
	}

	goBack := func(checkDirty bool) {
		if checkDirty && st.settingsDirty.Peek() {
			st.settingsPendingNav.Set("__agent-back__")
			st.settingsDirtyBar.Set(true)
			return
		}
		st.confirmDeleteAgent.Set("")
		st.settingsDirty.Set(false)
		st.settingsDetailKind.Set("")
		st.settingsDetailID.Set("")
		st.agentInitKey = ""
		st.agentIDFieldErr.Set("")
		st.agentCmdFieldErr.Set("")
		st.syncNow()
	}

	saveAgent := func() {
		id := strings.TrimSpace(st.agentIDDraft.Peek())
		cmd := strings.TrimSpace(st.agentNewCommand.Peek())
		st.agentIDFieldErr.Set("")
		st.agentCmdFieldErr.Set("")
		hasErr := false
		if id == "" {
			st.agentIDFieldErr.Set("Agent ID is required.")
			hasErr = true
		}
		if cmd == "" {
			st.agentCmdFieldErr.Set("Command executable is required.")
			hasErr = true
		}
		if hasErr {
			st.modalError.Set("Fix the highlighted fields before saving.")
			return
		}
		cfg := preferences.ACPAgentConfig{
			ID:                  id,
			DisplayName:         strings.TrimSpace(st.agentNewName.Peek()),
			Command:             cmd,
			Args:                splitNonEmptyLines(st.agentNewArgs.Peek()),
			Env:                 splitNonEmptyLines(st.agentNewEnv.Peek()),
			Enabled:             st.agentEnabledDraft.Peek(),
			AutoStart:           st.agentAutoStartDraft.Peek(),
			PreferredAuthMethod: strings.TrimSpace(st.agentAuthDraft.Peek()),
			Custom:              isCustom,
		}
		if st.agentSaving.Peek() {
			return
		}
		if st.ctrl == nil {
			st.settingsDirty.Set(false)
			st.modalError.Set("")
			st.modalNotice.Set("Saved agent runtime.")
			st.settingsDetailKind.Set("")
			st.settingsDetailID.Set("")
			st.agentInitKey = ""
			st.syncNow()
			return
		}
		targetKind := st.settingsDetailKind.Peek()
		targetID := st.settingsDetailID.Peek()
		st.agentSaving.Set(true)
		st.runAsync(func() error {
			return st.ctrl.SaveAgentConfig(cfg)
		}, func(err error) {
			st.agentSaving.Set(false)
			if st.settingsDetailKind.Peek() != targetKind || st.settingsDetailID.Peek() != targetID {
				st.syncNow()
				return
			}
			if err != nil {
				st.modalError.Set(err.Error())
				return
			}
			st.settingsDirty.Set(false)
			st.modalError.Set("")
			st.modalNotice.Set("Saved agent runtime.")
			st.settingsDetailKind.Set("")
			st.settingsDetailID.Set("")
			st.agentInitKey = ""
			st.syncNow()
		})
	}

	ui.Column().Style(styleFull).Children(func() {
		// Consistent header: ← Back + title grouped on left; status & Sign in shortcut on right.
		ui.Row().Style(styleRowBetween, s.Padding(12, 20), s.BorderWidth(0, 0, 1, 0), s.BorderColor(tok.BorderSubtle), s.NoShrink(true), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(10), s.MinWidth(0)).Children(func() {
				ghostLinkBtn(st, "← Back to runtimes", func() { goBack(true) })
				ui.Text(title).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(tok.FG), styleTruncate)
			})
			if existing != nil {
				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
					badgePill(st, existing.StateLabel, agentStateTone(existing.State))
					if existing.AuthState == "unauthenticated" || existing.State == "auth_required" {
						actionButton(st, "Sign in", "primary", func() {
							st.authAgentID.Set(existing.ID)
							st.openSettings("auth")
							if st.ctrl != nil && !existing.IsProtonman {
								st.ctrl.RefreshAgentAuthStatus(existing.ID)
							}
						})
					}
				})
			}
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(16, 20), s.Gap(12)).Children(func() {
				if errMsg := st.modalError.Get(); errMsg != "" {
					alertBanner(st, errMsg, "error")
				}
				if existing != nil && (existing.Version != "" || existing.ResolvedPath != "" || existing.ProtocolVersion > 0) {
					cardBox(st, func() {
						ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Gap(4)).Children(func() {
							metaLine := existing.TransportLabel
							if existing.Version != "" {
								metaLine += " · v" + strings.TrimPrefix(existing.Version, "v")
							}
							if existing.ProtocolVersion > 0 {
								metaLine += fmt.Sprintf(" · ACP v%d", existing.ProtocolVersion)
							}
							ui.Text(metaLine).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(tok.FG))
							if existing.ResolvedPath != "" {
								ui.Text(existing.ResolvedPath).Style(s.FontSize(11), s.Font(fontMono), s.TextColor(tok.Faint), styleTruncate)
							}
							if caps := model.AgentCapabilityLabels(existing.Capabilities); len(caps) > 0 {
								ui.Row().Style(s.Gap(4), s.Wrap(true), s.PaddingTop(2)).Children(func() {
									for _, capLabel := range caps {
										badgePill(st, capLabel, "")
									}
								})
							}
						})
					})
				}

				formFieldReq(st, "Agent ID", true, st.agentIDFieldErr.Get(), func() {
					ui.TextInput(st.agentIDDraft).
						Placeholder("my-agent").
						Label("Agent ID").
						Disabled(!isNew).
						OnChange(func() {
							st.agentIDFieldErr.Set("")
							st.settingsDirty.Set(true)
						}).
						Style(s.Width(s.Fill))
				})
				formFieldReq(st, "Display Name", false, "", func() {
					ui.TextInput(st.agentNewName).
						Placeholder("My ACP Agent").
						Label("Agent display name").
						OnChange(func() { st.settingsDirty.Set(true) }).
						Style(s.Width(s.Fill))
				})
				formFieldReq(st, "Command", true, st.agentCmdFieldErr.Get(), func() {
					ui.TextInput(st.agentNewCommand).
						Placeholder("/path/to/agent-acp").
						Label("Agent command").
						OnChange(func() {
							st.agentCmdFieldErr.Set("")
							st.settingsDirty.Set(true)
						}).
						Style(s.Width(s.Fill))
				})
				formFieldReq(st, "Arguments (one per line)", false, "", func() {
					ui.TextArea(st.agentNewArgs).
						Placeholder("acp\n--stdio").
						Label("Agent arguments").
						OnChange(func() { st.settingsDirty.Set(true) }).
						Style(s.Width(s.Fill), s.MinHeight(68))
					ui.Text("Each line is passed as a separate CLI argument without shell quoting.").Style(s.FontSize(11), s.TextColor(tok.Faint))
				})
				formFieldReq(st, "Environment entries (one per line)", false, "", func() {
					ui.TextArea(st.agentNewEnv).
						Placeholder("MY_FLAG=1\nAPI_KEY").
						Label("Agent environment").
						OnChange(func() { st.settingsDirty.Set(true) }).
						Style(s.Width(s.Fill), s.MinHeight(56))
					ui.Text("Use KEY=VAL for overrides or bare KEY to inherit from your shell environment.").Style(s.FontSize(11), s.TextColor(tok.Faint))
				})
				formFieldReq(st, "Preferred auth method (optional)", false, "", func() {
					ui.TextInput(st.agentAuthDraft).
						Placeholder("Leave empty to use default").
						Label("Preferred auth method").
						OnChange(func() { st.settingsDirty.Set(true) }).
						Style(s.Width(s.Fill))
				})
				ui.Checkbox(st.agentEnabledDraft, "Enabled").OnChange(func() { st.settingsDirty.Set(true) })
				ui.Checkbox(st.agentAutoStartDraft, "Auto-start on launch").OnChange(func() { st.settingsDirty.Set(true) })
			})
		})

		// Sticky bottom dock with inline delete/reset confirm + Unsaved indicator + error echo.
		ui.Row().Style(styleRowBetween, s.Padding(12, 20), s.Background(tok.SurfaceLowest), s.BorderWidth(1, 0, 0, 0), s.BorderColor(tok.BorderSubtle), s.NoShrink(true), s.Gap(8)).Children(func() {
			if existing != nil {
				label := "Reset to defaults"
				confirmPrompt := "Reset defaults?"
				confirmBtn := "Confirm reset"
				if isCustom {
					label = "Delete agent"
					confirmPrompt = "Delete agent?"
					confirmBtn = "Confirm delete"
				}
				if st.confirmDeleteAgent.Get() == existing.ID {
					ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text(confirmPrompt).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tok.Danger), s.NoWrap(true))
						actionButton(st, "Keep", "default", func() {
							st.confirmDeleteAgent.Set("")
						})
						actionButton(st, confirmBtn, "danger", func() {
							if st.ctrl == nil {
								return
							}
							existingID := existing.ID
							displayName := existing.DisplayName
							st.runAsync(func() error {
								return st.ctrl.ResetOrDeleteAgent(existingID)
							}, func(err error) {
								if err != nil {
									st.confirmDeleteAgent.Set("")
									st.modalError.Set(err.Error())
									return
								}
								st.confirmDeleteAgent.Set("")
								st.settingsDirty.Set(false)
								st.settingsDetailKind.Set("")
								st.settingsDetailID.Set("")
								st.agentInitKey = ""
								st.modalNotice.Set("Removed custom settings for " + displayName)
								st.syncNow()
							})
						})
					})
				} else {
					actionButton(st, label, "danger", func() {
						st.confirmDeleteAgent.Set(existing.ID)
					})
				}
			} else {
				ui.Box()
			}
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
				if st.settingsDirty.Get() {
					badgePill(st, "Unsaved", "warn")
				}
				actionButton(st, "Cancel", "ghost", func() { goBack(true) })
				saving := st.agentSaving.Get()
				saveLabel := "Save agent"
				if saving {
					saveLabel = "Saving…"
				}
				actionButtonOpts(st, saveLabel, "primary", false, saving, saveAgent)
			})
		})
	})
}

