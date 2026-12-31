//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

const inheritModelLabel = "Inherit Universal model"

func profileInitKey(prof model.ProfileSettingsView) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%v:%s:%s:%s:%v:%v:%v:%d",
		prof.SubagentsEnabled,
		prof.Profile,
		prof.Runtime,
		prof.ReasoningEffort,
		prof.Loaded,
		prof.Disconnected,
		prof.Unsupported,
		len(prof.Subagents),
	)
	for _, sp := range prof.Subagents {
		fmt.Fprintf(&b, "|%s=%s/%s/%s/%s/%s",
			sp.Profile, sp.Runtime, sp.Provider, sp.Model, sp.ExtModel, sp.ReasoningEffort)
	}
	return b.String()
}

func enabledRuntimeOptions(vm model.ViewModel) []string {
	opts := []string{controller.ProtonmanAgentID}
	for _, ag := range vm.Agents {
		if !ag.IsProtonman && ag.Enabled {
			opts = append(opts, ag.ID)
		}
	}
	return opts
}

func renderSettingsProfilesPane(st *appStore) {
	vm := st.vm.Get()
	tok := st.tokens.Get()
	prof := vm.ProfileSettings
	readOnly := prof.Disconnected || prof.Unsupported
	saving := st.profileSaving.Get() || prof.Saving
	runtimeOpts := enabledRuntimeOptions(vm)
	runtimeLabel := func(id string) string {
		if id == controller.ProtonmanAgentID {
			return "Protonman"
		}
		if ag := model.FindAgent(vm.Agents, id); ag != nil && strings.TrimSpace(ag.DisplayName) != "" {
			return ag.DisplayName
		}
		return id
	}

	initKey := profileInitKey(prof)
	if !st.settingsDirty.Peek() && st.profInitKey != initKey {
		st.profInitKey = initKey
		st.profEnabledDraft.Set(prof.SubagentsEnabled)
		st.profProfileDraft.Set(model.NonEmpty(prof.Profile, "universal"))
		st.profRuntimeDraft.Set(model.NonEmpty(prof.Runtime, controller.ProtonmanAgentID))
		st.profReasoningDraft.Set(model.NonEmpty(prof.ReasoningEffort, "auto"))
		st.profSubRuntimes = make([]*ui.Signal[string], len(prof.Subagents))
		st.profSubModels = make([]*ui.Signal[string], len(prof.Subagents))
		st.profSubReasons = make([]*ui.Signal[string], len(prof.Subagents))
		for i, sp := range prof.Subagents {
			rtVal := model.NonEmpty(sp.Runtime, controller.ProtonmanAgentID)
			modelVal := sp.Model
			if rtVal != controller.ProtonmanAgentID && sp.ExtModel != "" {
				modelVal = sp.ExtModel
			} else if sp.Provider != "" && sp.Model != "" && !strings.Contains(sp.Model, "/") {
				modelVal = sp.Provider + "/" + sp.Model
			}
			effortVal := model.NonEmpty(sp.ReasoningEffort, "auto")
			st.profSubRuntimes[i] = ui.NewSignal(rtVal)
			st.profSubModels[i] = ui.NewSignal(modelVal)
			st.profSubReasons[i] = ui.NewSignal(effortVal)
		}
	}

	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(16, 20), s.Gap(12)).Children(func() {
				if prof.Disconnected {
					alertBanner(st, "Runtime is disconnected. Reconnect Protonman to edit profile settings.", "warn")
				} else if prof.Unsupported {
					alertBanner(st, "This runtime does not support delegated subagent profile configuration.", "info")
				}
				if errMsg := st.profileErr.Get(); errMsg != "" {
					alertBanner(st, errMsg, "error")
				} else if prof.Error != "" {
					alertBanner(st, prof.Error, "error")
				}

				// Root / Global delegation card.
				cardBox(st, func() {
					ui.Column().Style(s.Width(s.Fill), s.Padding(12, 14), s.Gap(10)).Children(func() {
						ui.Row().Style(styleRowBetween, s.Gap(8)).Children(func() {
							ui.Text("Enable delegated subagents").Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tok.FG))
							ui.Switch(st.profEnabledDraft, "").Label("Enable subagents").
								Disabled(readOnly).
								OnChange(func() { st.settingsDirty.Set(true) })
						})
						ui.Row().Style(styleRowBetween, s.Gap(8)).Children(func() {
							ui.Text("Root session profile").Style(s.FontSize(12.5), s.TextColor(tok.Muted))
							ui.SelectNamed(st.profProfileDraft, []string{"universal", "strength", "agility", "intelligence"}, func(v string) string {
								if len(v) > 0 {
									return strings.ToUpper(v[:1]) + v[1:]
								}
								return v
							}).
								Label("Root profile").
								Disabled(readOnly).
								OnChange(func() { st.settingsDirty.Set(true) }).
								Style(s.Width(132), s.NoShrink(true), s.FontSize(12))
						})
						if len(runtimeOpts) > 1 {
							ui.Row().Style(styleRowBetween, s.Gap(8)).Children(func() {
								ui.Text("Root runtime").Style(s.FontSize(12.5), s.TextColor(tok.Muted))
								ui.SelectNamed(st.profRuntimeDraft, runtimeOpts, runtimeLabel).
									Label("Root runtime").
									Disabled(readOnly).
									OnChange(func() { st.settingsDirty.Set(true) }).
									Style(s.Width(132), s.NoShrink(true), s.FontSize(12))
							})
						}
						ui.Row().Style(styleRowBetween, s.Gap(8)).Children(func() {
							ui.Text("Global reasoning effort").Style(s.FontSize(12.5), s.TextColor(tok.Muted))
							ui.SelectNamed(st.profReasoningDraft, []string{"auto", "low", "medium", "high"}, func(v string) string {
								if len(v) > 0 {
									return strings.ToUpper(v[:1]) + v[1:]
								}
								return v
							}).
								Label("Global reasoning").
								Disabled(readOnly).
								OnChange(func() { st.settingsDirty.Set(true) }).
								Style(s.Width(108), s.NoShrink(true), s.FontSize(12))
						})
					})
				})

				for i, sp := range prof.Subagents {
					if i >= len(st.profSubModels) || i >= len(st.profSubReasons) || i >= len(st.profSubRuntimes) {
						continue
					}
					idx := i
					sp := sp
					rtSig := st.profSubRuntimes[idx]
					modelSig := st.profSubModels[idx]
					reasonSig := st.profSubReasons[idx]
					curRT := rtSig.Get()
					modelOptions := prof.AgentModels[curRT]
					modelsLoading := prof.AgentModelsLoading[curRT] || (curRT == controller.ProtonmanAgentID && hasAnyLoading(prof.ProviderModelsLoading))
					modelsErr := prof.AgentModelsError[curRT]

					cardBox(st, func() {
						ui.Column().Key("prof:"+sp.Profile).Style(s.Width(s.Fill), s.Padding(12, 14), s.Gap(7)).Children(func() {
							ui.Row().Style(styleRowBetween, s.Gap(8)).Children(func() {
								ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
									ui.Text(strings.ToUpper(sp.Profile)).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(tok.Primary))
									badgePill(st, sp.ShortLabel, "accent")
								})
								if len(runtimeOpts) > 1 {
									ui.SelectNamed(rtSig, runtimeOpts, runtimeLabel).
										Label(sp.Profile+" runtime").
										Disabled(readOnly).
										OnChange(func() {
											st.settingsDirty.Set(true)
											if st.ctrl != nil {
												st.ctrl.RefreshAgentModelsAsync(rtSig.Peek())
											}
										}).
										Style(s.Width(132), s.NoShrink(true), s.FontSize(11.5))
								}
							})
							desc := sp.Description
							if len(desc) > 0 && desc[0] >= 'a' && desc[0] <= 'z' {
								desc = strings.ToUpper(desc[:1]) + desc[1:]
							}
							ui.Text(desc).Style(s.FontSize(11.5), s.TextColor(tok.Muted), s.Wrap(true))

							ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
									if len(modelOptions) > 0 {
										selectOpts := append([]string{inheritModelLabel}, modelOptions...)
										cur := modelSig.Get()
										displaySig := ui.NewSignal(model.NonEmpty(cur, inheritModelLabel))
										found := false
										for _, opt := range selectOpts {
											if opt == displaySig.Peek() {
												found = true
												break
											}
										}
										if !found {
											selectOpts = append(selectOpts, displaySig.Peek())
										}
										ui.Select(displaySig, selectOpts).
											Label(sp.Profile+" model").
											Disabled(readOnly).
											OnChange(func() {
												v := displaySig.Peek()
												if v == inheritModelLabel {
													v = ""
												}
												modelSig.Set(v)
												st.settingsDirty.Set(true)
											}).
											Style(s.Width(s.Fill), s.FontSize(12))
									} else {
										ui.TextInput(modelSig).
											Placeholder("Inherit Universal model").
											Label(sp.Profile+" model").
											Disabled(readOnly).
											OnChange(func() { st.settingsDirty.Set(true) }).
											Style(s.Width(s.Fill), s.FontSize(12))
									}
								})
								ui.SelectNamed(reasonSig, []string{"auto", "low", "medium", "high"}, func(v string) string {
									if len(v) > 0 {
										return strings.ToUpper(v[:1]) + v[1:]
									}
									return v
								}).
									Label(sp.Profile+" reasoning").
									Disabled(readOnly).
									OnChange(func() { st.settingsDirty.Set(true) }).
									Style(s.Width(108), s.NoShrink(true), s.FontSize(12))
							})

							if modelsLoading {
								ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
									spinner(spinnerSM)
									ui.Text("Loading models…").Style(s.FontSize(11), s.TextColor(tok.Faint))
								})
							} else if modelsErr != "" {
								ui.Text(modelsErr).Style(s.FontSize(11), s.TextColor(tok.Danger), s.Wrap(true))
							}
						})
					})
				}
			})
		})

		// Unified sticky bottom dock with safe truncation, Unsaved pill, and disabled Save while saving.
		settingsFooterDock(st, func() {
			ui.Text("Delegation & overrides apply to future spawns; root profile applies to new sessions.").
				Style(s.Grow(1), s.MinWidth(0), s.FontSize(11), s.TextColor(tok.Faint), styleTruncate)
		}, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
				if st.settingsDirty.Get() {
					badgePill(st, "Unsaved", "warn")
				}
				actionButtonOpts(st, "Refresh", "default", readOnly, false, func() {
					if st.ctrl != nil {
						st.profInitKey = ""
						st.settingsDirty.Set(false)
						st.ctrl.RefreshProfileSettingsAsync()
						st.ctrl.RefreshAllProfileModelsAsync()
					}
				})
				saveLabel := "Save profiles"
				if saving {
					saveLabel = "Saving…"
				}
				actionButtonOpts(st, saveLabel, "primary", readOnly, saving, func() {
					if st.ctrl == nil || saving || readOnly {
						return
					}
					snap := controller.ProfileSettingsSnapshot{
						SubagentsEnabled: st.profEnabledDraft.Peek(),
						Profile:          st.profProfileDraft.Peek(),
						Runtime:          st.profRuntimeDraft.Peek(),
						ReasoningEffort:  st.profReasoningDraft.Peek(),
						Subagents:        make([]controller.SubagentProfileSnapshot, 0, len(prof.Subagents)),
					}
					for i, sp := range prof.Subagents {
						rtVal := sp.Runtime
						if i < len(st.profSubRuntimes) {
							rtVal = st.profSubRuntimes[i].Peek()
						}
						val := ""
						if i < len(st.profSubModels) {
							val = strings.TrimSpace(st.profSubModels[i].Peek())
							if val == inheritModelLabel {
								val = ""
							}
						}
						prov, mod := sp.Provider, val
						if rtVal == controller.ProtonmanAgentID {
							if p, m, ok := strings.Cut(val, "/"); ok {
								prov, mod = p, m
							} else if val == "" {
								prov, mod = "", ""
							}
						} else {
							prov, mod = "", val
						}
						effort := sp.ReasoningEffort
						if i < len(st.profSubReasons) {
							effort = st.profSubReasons[i].Peek()
						}
						snap.Subagents = append(snap.Subagents, controller.SubagentProfileSnapshot{
							Profile:          sp.Profile,
							ShortLabel:       sp.ShortLabel,
							Description:      sp.Description,
							Mutating:         sp.Mutating,
							DefaultReasoning: sp.DefaultReasoning,
							Runtime:          rtVal,
							Provider:         prov,
							Model:            mod,
							ReasoningEffort:  effort,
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
							st.profInitKey = ""
							st.showToast("Saved profiles")
							st.syncNow()
						})
					})
				})
			})
		})
	})
}

func hasAnyLoading(m map[string]bool) bool {
	for _, v := range m {
		if v {
			return true
		}
	}
	return false
}
