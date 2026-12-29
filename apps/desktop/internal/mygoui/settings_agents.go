//go:build desktop_mygo

package mygoui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
)

func renderSettingsAgents(st *appStore) {
	tok := st.tokens.Get()
	sub := st.agentsSubTab.Get()
	vm := st.vm.Get()
	detailKind := st.settingsDetailKind.Get()
	detailID := st.settingsDetailID.Get()
	narrow := ui.Current().Size().Get().Width < 820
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
				renderAgentEditor(st, tok, existing, detailKind == "agent-new", narrow)
			})
			return
		}

		ui.Row().Style(styleRowBetween, s.Padding(12, 20), s.BorderWidth(0, 0, 1, 0), s.BorderColor(tok.BorderSubtle), s.NoShrink(true)).Children(func() {
			ui.Row().Style(s.Gap(6)).Children(func() {
				pillButton(st, "Runtimes", sub == "runtimes", func() {
					st.agentsSubTab.Set("runtimes")
					st.settingsDetailKind.Set("")
					st.settingsDetailID.Set("")
				})
				pillButton(st, "Profiles", sub == "profiles", func() {
					st.agentsSubTab.Set("profiles")
					st.settingsDetailKind.Set("")
					st.settingsDetailID.Set("")
					if st.ctrl != nil {
						st.ctrl.RefreshProfileSettingsAsync()
						st.ctrl.RefreshAllProfileModelsAsync()
					}
				})
			})
			if sub == "runtimes" {
				ui.Row().Style(s.Gap(6)).Children(func() {
					pillButton(st, "New agent", detailKind == "agent-new", func() {
						st.settingsDetailKind.Set("agent-new")
						st.settingsDetailID.Set("")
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
			renderSettingsProfilesPane(st, tok)
			return
		}

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(18, 20), s.Gap(12)).Children(func() {
				if msg := st.modalError.Get(); msg != "" {
					ui.Text(msg).Style(s.FontSize(12), s.TextColor(tok.Danger), s.Padding(8), s.Background(tok.DangerContainer), s.Radius(radiusSM))
				}
				if msg := st.modalNotice.Get(); msg != "" {
					ui.Text(msg).Style(s.FontSize(12), s.TextColor(tok.Success), s.Padding(8), s.Background(tok.SuccessContainer), s.Radius(radiusSM))
				}
				if len(vm.Agents) == 0 {
					ui.Text("No ACP runtimes discovered.").Style(s.FontSize(12.5), s.TextColor(tok.Faint))
					return
				}
				for _, ag := range vm.Agents {
					ag := ag
					enabled := ui.NewSignal(ag.Enabled)
					ui.Column().Style(s.Width(s.Fill), s.Padding(12, 14), s.Radius(radiusMD), s.Background(tok.SurfaceContainer), s.BorderWidth(1), s.BorderColor(tok.BorderSubtle), s.Gap(8)).Children(func() {
						ui.Row().Style(styleRowBetween).Children(func() {
							ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
								icon(agentIconID(ag.ID), 16, tok.Primary)
								ui.Column().Style(s.Gap(1)).Children(func() {
									ui.Text(ag.DisplayName).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(tok.FG))
									ui.Text(ag.TransportLabel+" · "+ag.StateLabel).Style(s.FontSize(11), s.TextColor(tok.Faint))
								})
							})
							ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
								statusDot(st, ag.State, 7)
								if !ag.IsProtonman {
									ui.Switch(enabled, "").Label("Enable " + ag.DisplayName).OnChange(func() {
										if st.ctrl != nil {
											if err := st.ctrl.SetAgentEnabled(ag.ID, enabled.Peek()); err != nil {
												st.modalError.Set(err.Error())
											}
										}
										st.syncNow()
									})
								}
							})
						})
						if ag.Error != "" {
							ui.Text(ag.Error).Style(s.FontSize(11.5), s.TextColor(tok.Danger))
						}
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							if ag.State == "connected" || ag.State == "ready" {
								ghostLinkBtn(st, "Disconnect", func() {
									if st.ctrl != nil {
										_ = st.ctrl.DisconnectAgent(ag.ID)
									}
									st.syncNow()
								})
							} else if ag.Installed && ag.Enabled {
								actionButton(st, "Connect", "default", func() {
									if st.ctrl != nil {
										_ = st.ctrl.ConnectAgent(ag.ID)
									}
									st.syncNow()
								})
							}
							if !ag.IsProtonman {
								if ag.State == "connected" || ag.State == "ready" || (ag.Installed && ag.Enabled) {
									actionButton(st, "Edit", "ghost", func() {
										st.settingsDetailKind.Set("agent")
										st.settingsDetailID.Set(ag.ID)
										st.modalError.Set("")
										st.modalNotice.Set("")
									})
								} else {
									ghostLinkBtn(st, "Edit", func() {
										st.settingsDetailKind.Set("agent")
										st.settingsDetailID.Set(ag.ID)
										st.modalError.Set("")
										st.modalNotice.Set("")
									})
								}
							}
							if ag.AuthState == "unauthenticated" || ag.State == "auth_required" {
								actionButton(st, "Sign in", "primary", func() {
									st.authAgentID.Set(ag.ID)
									st.openSettings("auth")
								})
							}
						})
					})
				}
			})
		})
	})
}

func renderAgentEditor(st *appStore, tok CatppuccinTokens, existing *model.AgentView, isNew bool, narrow bool) {
	initID, initName, initCmd, initArgs, initEnv, initAuth := "", "", "", "", "", ""
	initEnabled, initAutoStart, isCustom := true, false, isNew
	if existing != nil {
		initID = existing.ID
		initName = existing.DisplayName
		initCmd = existing.Command
		initArgs = existing.Args
		initEnv = existing.Env
		initAuth = existing.PreferredAuthMethod
		initEnabled = existing.Enabled
		initAutoStart = existing.AutoStart
		isCustom = existing.Custom
	}
	idSig := ui.NewSignal(initID)
	nameSig := ui.NewSignal(initName)
	cmdSig := ui.NewSignal(initCmd)
	argsSig := ui.NewSignal(initArgs)
	envSig := ui.NewSignal(initEnv)
	authSig := ui.NewSignal(initAuth)
	enabledSig := ui.NewSignal(initEnabled)
	autoStartSig := ui.NewSignal(initAutoStart)

	title := "Edit agent runtime"
	if isNew {
		title = "New custom ACP agent"
	} else if narrow {
		title = "Edit " + model.NonEmpty(initName, initID)
	}
	saveAgent := func() {
		id := strings.TrimSpace(idSig.Peek())
		if id == "" {
			st.modalError.Set("Agent ID is required.")
			return
		}
		cfg := preferences.ACPAgentConfig{
			ID:                  id,
			DisplayName:         strings.TrimSpace(nameSig.Peek()),
			Command:             strings.TrimSpace(cmdSig.Peek()),
			Args:                splitNonEmptyLines(argsSig.Peek()),
			Env:                 splitNonEmptyLines(envSig.Peek()),
			Enabled:             enabledSig.Peek(),
			AutoStart:           autoStartSig.Peek(),
			PreferredAuthMethod: strings.TrimSpace(authSig.Peek()),
			Custom:              isCustom,
		}
		if st.ctrl != nil {
			if err := st.ctrl.SaveAgentConfig(cfg); err != nil {
				st.modalError.Set(err.Error())
				return
			}
		}
		st.settingsDirty.Set(false)
		st.modalError.Set("")
		st.modalNotice.Set("Saved agent runtime.")
		st.settingsDetailKind.Set("")
		st.settingsDetailID.Set("")
		st.syncNow()
	}
	ui.Column().Style(styleFull).Children(func() {
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(18, 20), s.Gap(12)).Children(func() {
				if msg := st.modalError.Get(); msg != "" {
					ui.Text(msg).Style(s.FontSize(12), s.TextColor(tok.Danger), s.Padding(8), s.Background(tok.DangerContainer), s.Radius(radiusSM))
				}
				ui.Row().Style(styleRowBetween).Children(func() {
					ghostLinkBtn(st, "← Back to runtimes", func() {
						if st.settingsDirty.Peek() {
							st.settingsDirtyBar.Set(true)
							return
						}
						st.settingsDetailKind.Set("")
						st.settingsDetailID.Set("")
					})
					ui.Text(title).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(tok.FG))
				})
				formField(tok, "Agent ID", func() {
					ui.TextInput(idSig).Placeholder("my-agent").Label("Agent ID").Style(s.Width(s.Fill)).Disabled(!isNew).OnChange(func() { st.settingsDirty.Set(true) })
				})
				formField(tok, "Display Name", func() {
					ui.TextInput(nameSig).Placeholder("My ACP Agent").Label("Agent display name").Style(s.Width(s.Fill)).OnChange(func() { st.settingsDirty.Set(true) })
				})
				formField(tok, "Command", func() {
					ui.TextInput(cmdSig).Placeholder("/path/to/agent-acp").Label("Agent command").Style(s.Width(s.Fill)).OnChange(func() { st.settingsDirty.Set(true) })
				})
				formField(tok, "Arguments (one per line)", func() {
					ui.TextArea(argsSig).Label("Agent arguments").Style(s.Width(s.Fill), s.MinHeight(72)).OnChange(func() { st.settingsDirty.Set(true) })
				})
				formField(tok, "Environment entries (one per line)", func() {
					ui.TextArea(envSig).Label("Agent environment").Style(s.Width(s.Fill), s.MinHeight(64)).OnChange(func() { st.settingsDirty.Set(true) })
					ui.Text("Use KEY=VAL for overrides or bare KEY to inherit from your shell environment.").Style(s.FontSize(11), s.TextColor(tok.Faint))
				})
				formField(tok, "Preferred auth method (optional)", func() {
					ui.TextInput(authSig).Label("Preferred auth method").Style(s.Width(s.Fill)).OnChange(func() { st.settingsDirty.Set(true) })
				})
				ui.Checkbox(enabledSig, "Enabled").OnChange(func() { st.settingsDirty.Set(true) })
				ui.Checkbox(autoStartSig, "Auto-start on launch").OnChange(func() { st.settingsDirty.Set(true) })
			})
		})

		ui.Row().Style(styleRowBetween, s.Padding(12, 20), s.Background(tok.SurfaceLowest), s.BorderWidth(1, 0, 0, 0), s.BorderColor(tok.BorderSubtle), s.NoShrink(true)).Children(func() {
			if existing != nil {
				label := "Reset to defaults"
				if isCustom {
					label = "Delete agent"
				}
				actionButton(st, label, "danger", func() {
					if st.ctrl == nil {
						return
					}
					if err := st.ctrl.ResetOrDeleteAgent(existing.ID); err != nil {
						st.modalError.Set(err.Error())
						return
					}
					st.settingsDirty.Set(false)
					st.settingsDetailKind.Set("")
					st.settingsDetailID.Set("")
					st.modalNotice.Set("Removed custom settings for " + existing.DisplayName)
					st.syncNow()
				})
			} else {
				ui.Box()
			}
			ui.Row().Style(s.Gap(8)).Children(func() {
				actionButton(st, "Cancel", "ghost", func() {
					st.settingsDirty.Set(false)
					st.settingsDetailKind.Set("")
					st.settingsDetailID.Set("")
				})
				actionButton(st, "Save agent", "primary", saveAgent)
			})
		})
	})
}

func renderSettingsProfilesPane(st *appStore, tok CatppuccinTokens) {
	vm := st.vm.Get()
	prof := vm.ProfileSettings
	subEnabled := ui.NewSignal(prof.SubagentsEnabled)
	reasoningSig := ui.NewSignal(prof.ReasoningEffort)
	subSigs := make([]*ui.Signal[string], len(prof.Subagents))
	reasonSigs := make([]*ui.Signal[string], len(prof.Subagents))
	for i, sp := range prof.Subagents {
		modelVal := sp.Model
		if sp.Provider != "" && sp.Model != "" && !strings.Contains(sp.Model, "/") {
			modelVal = sp.Provider + "/" + sp.Model
		}
		effortVal := sp.ReasoningEffort
		if effortVal == "" {
			effortVal = "auto"
		}
		subSigs[i] = ui.NewSignal(modelVal)
		reasonSigs[i] = ui.NewSignal(effortVal)
	}

	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(18, 20), s.Gap(12)).Children(func() {
				if errMsg := st.profileErr.Get(); errMsg != "" {
					ui.Text(errMsg).Style(s.FontSize(12), s.TextColor(tok.Danger), s.Padding(8), s.Background(tok.DangerContainer), s.Radius(radiusSM))
				}
				ui.Column().Style(s.Width(s.Fill), s.Padding(12, 14), s.Radius(radiusMD), s.Background(tok.SurfaceContainer), s.BorderWidth(1), s.BorderColor(tok.BorderSubtle), s.Gap(10)).Children(func() {
					ui.Row().Style(styleRowBetween).Children(func() {
						ui.Text("Enable delegated subagents").Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tok.FG))
						ui.Switch(subEnabled, "").Label("Enable subagents").OnChange(func() { st.settingsDirty.Set(true) })
					})
					ui.Row().Style(styleRowBetween).Children(func() {
						ui.Text("Global reasoning effort").Style(s.FontSize(12.5), s.TextColor(tok.Muted))
						ui.Select(reasoningSig, []string{"auto", "low", "medium", "high"}).Label("Global reasoning").OnChange(func() { st.settingsDirty.Set(true) })
					})
				})

				for i, sp := range prof.Subagents {
					mSig := subSigs[i]
					rSig := reasonSigs[i]
					ui.Column().Style(s.Width(s.Fill), s.Padding(12, 14), s.Radius(radiusMD), s.Background(tok.SurfaceContainer), s.BorderWidth(1), s.BorderColor(tok.BorderSubtle), s.Gap(6)).Children(func() {
						ui.Row().Style(styleRowBetween).Children(func() {
							ui.Text(strings.ToUpper(sp.Profile)).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(tok.Primary))
							badgePill(st, sp.ShortLabel, "accent")
						})
						ui.Text(sp.Description).Style(s.FontSize(11.5), s.TextColor(tok.Muted))
						ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.TextInput(mSig).Placeholder("Inherit Universal model").Label(sp.Profile+" model").Style(s.Grow(1), s.FontSize(12)).OnChange(func() { st.settingsDirty.Set(true) })
							ui.Select(rSig, []string{"auto", "low", "medium", "high"}).Label(sp.Profile + " reasoning").OnChange(func() { st.settingsDirty.Set(true) })
						})
					})
				}
			})
		})

		// Unified sticky bottom dock matching Wails
		ui.Row().Style(styleRowBetween, s.Padding(10, 20), s.Background(tok.SurfaceLowest), s.BorderWidth(1, 0, 0, 0), s.BorderColor(tok.BorderSubtle), s.NoShrink(true), s.Gap(10)).Children(func() {
			ui.Text("Delegation & overrides apply to future spawns; root profile applies to new sessions.").Style(s.FontSize(11), s.TextColor(tok.Faint), styleTruncate, s.Grow(1))
			ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
				actionButton(st, "Refresh", "default", func() {
					if st.ctrl != nil {
						st.ctrl.RefreshProfileSettingsAsync()
						st.ctrl.RefreshAllProfileModelsAsync()
					}
				})
				actionButton(st, "Save profiles", "primary", func() {
					if st.ctrl == nil {
						return
					}
					snap := controller.ProfileSettingsSnapshot{
						SubagentsEnabled: subEnabled.Peek(),
						Profile:          prof.Profile,
						Runtime:          prof.Runtime,
						ReasoningEffort:  reasoningSig.Peek(),
						Subagents:        make([]controller.SubagentProfileSnapshot, 0, len(prof.Subagents)),
					}
					for i, sp := range prof.Subagents {
						val := strings.TrimSpace(subSigs[i].Peek())
						prov, mod := sp.Provider, val
						if p, m, ok := strings.Cut(val, "/"); ok {
							prov, mod = p, m
						}
						snap.Subagents = append(snap.Subagents, controller.SubagentProfileSnapshot{
							Profile:          sp.Profile,
							ShortLabel:       sp.ShortLabel,
							Description:      sp.Description,
							Mutating:         sp.Mutating,
							DefaultReasoning: sp.DefaultReasoning,
							Runtime:          sp.Runtime,
							Provider:         prov,
							Model:            mod,
							ReasoningEffort:  reasonSigs[i].Peek(),
						})
					}
					st.profileSaving.Set(true)
					st.profileErr.Set("")
					st.ctrl.SaveProfileSettingsAsync(snap, func(err error) {
						st.post(func() {
							st.profileSaving.Set(false)
							if err != nil {
								st.profileErr.Set(err.Error())
								return
							}
							st.settingsDirty.Set(false)
							st.showToast("Saved profiles")
							st.syncNow()
						})
					})
				})
			})
		})
	})
}
