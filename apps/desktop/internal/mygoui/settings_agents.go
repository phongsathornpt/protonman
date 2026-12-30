//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/choice"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/theme"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
)

func renderSettingsAgents(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	sub := st.agentsSubTab
	vm := st.vm
	detailKind := st.settingsDetailKind
	detailID := st.settingsDetailID
	winW, _ := c.Size()
	narrow := winW < 820
	editingAgent := sub == "runtimes" && (detailKind == "agent" || detailKind == "agent-new")

	ui.Column(c).Fill().Children(func() {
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
			ui.Box(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
				renderAgentEditor(c, st, tok, existing, detailKind == "agent-new", narrow)
			})
			return
		}

		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(12, 20).BorderWidth(0, 0, 1, 0).BorderColor(tok.BorderSubtle).Shrink(0).Children(func() {
			subIdx := 0
			if sub == "profiles" {
				subIdx = 1
			}
			prevIdx := subIdx
			action.Segmented(c, &subIdx, []string{"Runtimes", "Profiles"}, action.SegmentedProps{
				Variant: action.SegmentedFilled,
				Size:    theme.Small,
			})
			if subIdx != prevIdx {
				st.settingsDetailKind = ""
				st.settingsDetailID = ""
				if subIdx == 1 {
					st.agentsSubTab = "profiles"
					st.profInitKey = ""
					if st.ctrl != nil {
						st.ctrl.RefreshProfileSettingsAsync()
						st.ctrl.RefreshAllProfileModelsAsync()
					}
				} else {
					st.agentsSubTab = "runtimes"
				}
			}
			if sub == "runtimes" {
				ui.Row(c).Gap(6).Children(func() {
					pillButton(c, tok, "New agent", detailKind == "agent-new", func() {
						st.settingsDetailKind = "agent-new"
						st.settingsDetailID = ""
						st.agentInitKey = ""
						st.modalError = ""
						st.modalNotice = ""
					})
					actionButton(c, tok, "Recheck", "default", func() {
						if st.ctrl != nil {
							st.ctrl.RecheckAgents()
						}
					})
				})
			}
		})

		if sub == "profiles" {
			renderSettingsProfilesPane(c, st, tok)
			return
		}

		layout.ScrollArea(c, layout.ScrollAreaProps{}, func() {
			ui.Column(c).FillWidth().Padding(18, 20).Gap(12).Children(func() {
				if st.modalError != "" {
					feedback.Alert(c, st.modalError, feedback.AlertProps{Type: feedback.Error, Variant: feedback.Soft}).FillWidth()
				}
				if st.modalNotice != "" {
					feedback.Alert(c, st.modalNotice, feedback.AlertProps{Type: feedback.Success, Variant: feedback.Soft}).FillWidth()
				}
				if len(vm.Agents) == 0 {
					ui.Text(c, "No ACP runtimes discovered.").FontSize(12.5).TextColor(tok.Faint)
					return
				}
				for _, ag := range vm.Agents {
					ag := ag
					enabled := ag.Enabled
					layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
						FillWidth().Padding(12, 14).Gap(8).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
							ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
								icon(c, agentIconID(ag.ID), 16, tok.Primary)
								ui.Column(c).Gap(1).Children(func() {
									ui.Text(c, ag.DisplayName).FontSize(13).FontWeight(600).TextColor(tok.FG)
									ui.Text(c, ag.TransportLabel+" · "+ag.StateLabel).FontSize(11).TextColor(tok.Faint)
								})
							})
							ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
								statusDot(c, tok, ag.State, 7)
								if !ag.IsProtonman {
									sw := choice.Switch(c, &enabled, choice.SwitchProps{Size: theme.Small}).Label("Enable " + ag.DisplayName)
									if sw.Changed() && st.ctrl != nil {
										if err := st.ctrl.SetAgentEnabled(ag.ID, enabled); err != nil {
											st.modalError = err.Error()
										}
										st.syncNow()
									}
								}
							})
						})
						if ag.Error != "" {
							ui.Text(c, ag.Error).FontSize(11.5).TextColor(tok.Danger)
						}
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							if ag.State == "connected" || ag.State == "ready" {
								actionButton(c, tok, "Disconnect", "default", func() {
									if st.ctrl != nil {
										_ = st.ctrl.DisconnectAgent(ag.ID)
									}
									st.syncNow()
								})
							} else if ag.Installed && ag.Enabled {
								actionButton(c, tok, "Connect", "default", func() {
									if st.ctrl != nil {
										_ = st.ctrl.ConnectAgent(ag.ID)
									}
									st.syncNow()
								})
							}
							if !ag.IsProtonman {
								actionButton(c, tok, "Edit", "default", func() {
									st.settingsDetailKind = "agent"
									st.settingsDetailID = ag.ID
									st.agentInitKey = ""
									st.modalError = ""
									st.modalNotice = ""
								})
							}
							if ag.AuthState == "unauthenticated" || ag.State == "auth_required" {
								actionButton(c, tok, "Sign in", "primary", func() {
									st.authAgentID = ag.ID
									st.openSettings("auth")
								})
							}
						})
					})
				}
			})
		}).Grow(1).FillWidth().MinHeight(0)
	})
}

func renderAgentEditor(c *ui.Context, st *appStore, tok CatppuccinTokens, existing *model.AgentView, isNew bool, narrow bool) {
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
		if existing != nil {
			st.agentIDDraft = existing.ID
			st.agentNewName = existing.DisplayName
			st.agentNewCommand = existing.Command
			st.agentNewArgs = existing.Args
			st.agentNewEnv = existing.Env
			st.agentAuthDraft = existing.PreferredAuthMethod
			st.agentEnabledDraft = existing.Enabled
			st.agentAutoStartDraft = existing.AutoStart
		} else {
			st.agentIDDraft = ""
			st.agentNewName = ""
			st.agentNewCommand = ""
			st.agentNewArgs = ""
			st.agentNewEnv = ""
			st.agentAuthDraft = ""
			st.agentEnabledDraft = true
			st.agentAutoStartDraft = false
		}
	}

	title := "Edit agent runtime"
	if isNew {
		title = "New custom ACP agent"
	} else if narrow {
		title = "Edit " + model.NonEmpty(st.agentNewName, st.agentIDDraft)
	}
	saveAgent := func() {
		id := strings.TrimSpace(st.agentIDDraft)
		if id == "" {
			st.modalError = "Agent ID is required."
			return
		}
		cfg := preferences.ACPAgentConfig{
			ID:                  id,
			DisplayName:         strings.TrimSpace(st.agentNewName),
			Command:             strings.TrimSpace(st.agentNewCommand),
			Args:                splitNonEmptyLines(st.agentNewArgs),
			Env:                 splitNonEmptyLines(st.agentNewEnv),
			Enabled:             st.agentEnabledDraft,
			AutoStart:           st.agentAutoStartDraft,
			PreferredAuthMethod: strings.TrimSpace(st.agentAuthDraft),
			Custom:              isCustom,
		}
		if st.ctrl != nil {
			if err := st.ctrl.SaveAgentConfig(cfg); err != nil {
				st.modalError = err.Error()
				return
			}
		}
		st.settingsDirty = false
		st.modalError = ""
		st.modalNotice = "Saved agent runtime."
		st.settingsDetailKind = ""
		st.settingsDetailID = ""
		st.agentInitKey = ""
		st.syncNow()
	}

	ui.Column(c).Fill().Children(func() {
		layout.ScrollArea(c, layout.ScrollAreaProps{}, func() {
			ui.Column(c).FillWidth().Padding(18, 20).Gap(12).Children(func() {
				if st.modalError != "" {
					feedback.Alert(c, st.modalError, feedback.AlertProps{Type: feedback.Error, Variant: feedback.Soft}).FillWidth()
				}
				ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					ghostLinkBtn(c, "← Back to runtimes", func() {
						if st.settingsDirty {
							st.settingsDirtyBar = true
							return
						}
						st.confirmDeleteAgent = ""
						st.settingsDetailKind = ""
						st.settingsDetailID = ""
						st.agentInitKey = ""
					})
					ui.Text(c, title).FontSize(13.5).FontWeight(600).TextColor(tok.FG)
				})
				formField(c, tok, "Agent ID", func() {
					ui.Box(c).FillWidth().Children(func() {
						inp := field.Input(c, &st.agentIDDraft, field.InputProps{Placeholder: "my-agent"}).Label("Agent ID").Disabled(!isNew)
						if inp.Changed() {
							st.settingsDirty = true
						}
					})
				})
				formField(c, tok, "Display Name", func() {
					ui.Box(c).FillWidth().Children(func() {
						inp := field.Input(c, &st.agentNewName, field.InputProps{Placeholder: "My ACP Agent"}).Label("Agent display name")
						if inp.Changed() {
							st.settingsDirty = true
						}
					})
				})
				formField(c, tok, "Command", func() {
					ui.Box(c).FillWidth().Children(func() {
						inp := field.Input(c, &st.agentNewCommand, field.InputProps{Placeholder: "/path/to/agent-acp"}).Label("Agent command")
						if inp.Changed() {
							st.settingsDirty = true
						}
					})
				})
				formField(c, tok, "Arguments (one per line)", func() {
					ui.Box(c).FillWidth().Children(func() {
						inp := field.TextArea(c, &st.agentNewArgs, field.TextAreaProps{MinRows: 3, MaxRows: 8}).Label("Agent arguments")
						if inp.Changed() {
							st.settingsDirty = true
						}
					})
				})
				formField(c, tok, "Environment entries (one per line)", func() {
					ui.Box(c).FillWidth().Children(func() {
						inp := field.TextArea(c, &st.agentNewEnv, field.TextAreaProps{MinRows: 2, MaxRows: 8}).Label("Agent environment")
						if inp.Changed() {
							st.settingsDirty = true
						}
					})
					ui.Text(c, "Use KEY=VAL for overrides or bare KEY to inherit from your shell environment.").FontSize(11).TextColor(tok.Faint)
				})
				formField(c, tok, "Preferred auth method (optional)", func() {
					ui.Box(c).FillWidth().Children(func() {
						inp := field.Input(c, &st.agentAuthDraft, field.InputProps{}).Label("Preferred auth method")
						if inp.Changed() {
							st.settingsDirty = true
						}
					})
				})
				if choice.Checkbox(c, &st.agentEnabledDraft, "Enabled", choice.CheckboxProps{}).Changed() {
					st.settingsDirty = true
				}
				if choice.Checkbox(c, &st.agentAutoStartDraft, "Auto-start on launch", choice.CheckboxProps{}).Changed() {
					st.settingsDirty = true
				}
			})
		}).Grow(1).FillWidth().MinHeight(0)

		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(12, 20).Background(tok.SurfaceLowest).BorderWidth(1, 0, 0, 0).BorderColor(tok.BorderSubtle).Shrink(0).Gap(8).Children(func() {
			if existing != nil {
				label := "Reset to defaults"
				confirmPrompt := "Reset defaults?"
				confirmBtn := "Confirm reset"
				if isCustom {
					label = "Delete agent"
					confirmPrompt = "Delete agent?"
					confirmBtn = "Confirm delete"
				}
				if st.confirmDeleteAgent == existing.ID {
					ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, confirmPrompt).FontSize(12).FontWeight(500).TextColor(tok.Danger).NoWrap()
						actionButton(c, tok, "Keep", "default", func() {
							st.confirmDeleteAgent = ""
						})
						actionButton(c, tok, confirmBtn, "danger", func() {
							if st.ctrl == nil {
								return
							}
							if err := st.ctrl.ResetOrDeleteAgent(existing.ID); err != nil {
								st.confirmDeleteAgent = ""
								st.modalError = err.Error()
								return
							}
							st.confirmDeleteAgent = ""
							st.settingsDirty = false
							st.settingsDetailKind = ""
							st.settingsDetailID = ""
							st.agentInitKey = ""
							st.modalNotice = "Removed custom settings for " + existing.DisplayName
							st.syncNow()
						})
					})
				} else {
					actionButton(c, tok, label, "danger", func() {
						st.confirmDeleteAgent = existing.ID
					})
				}
			} else {
				ui.Box(c)
			}
			ui.Row(c).Gap(8).Children(func() {
				actionButton(c, tok, "Cancel", "ghost", func() {
					st.confirmDeleteAgent = ""
					st.settingsDirty = false
					st.settingsDetailKind = ""
					st.settingsDetailID = ""
					st.agentInitKey = ""
				})
				actionButton(c, tok, "Save agent", "primary", saveAgent)
			})
		})
	})
}

func renderSettingsProfilesPane(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	vm := st.vm
	prof := vm.ProfileSettings
	initKey := fmt.Sprintf("%v:%s:%d", prof.SubagentsEnabled, prof.ReasoningEffort, len(prof.Subagents))
	if !st.settingsDirty && st.profInitKey != initKey {
		st.profInitKey = initKey
		st.profEnabledDraft = prof.SubagentsEnabled
		st.profReasoningDraft = model.NonEmpty(prof.ReasoningEffort, "auto")
		st.profSubModels = make([]string, len(prof.Subagents))
		st.profSubReasons = make([]string, len(prof.Subagents))
		for i, sp := range prof.Subagents {
			modelVal := sp.Model
			if sp.Provider != "" && sp.Model != "" && !strings.Contains(sp.Model, "/") {
				modelVal = sp.Provider + "/" + sp.Model
			}
			effortVal := sp.ReasoningEffort
			if effortVal == "" {
				effortVal = "auto"
			}
			st.profSubModels[i] = modelVal
			st.profSubReasons[i] = effortVal
		}
	}

	ui.Column(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
		layout.ScrollArea(c, layout.ScrollAreaProps{}, func() {
			ui.Column(c).FillWidth().Padding(18, 20).Gap(12).Children(func() {
				if st.profileErr != "" {
					feedback.Alert(c, st.profileErr, feedback.AlertProps{Type: feedback.Error, Variant: feedback.Soft}).FillWidth()
				}
				layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
					FillWidth().Padding(12, 14).Gap(10).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
						ui.Text(c, "Enable delegated subagents").FontSize(13).FontWeight(500).TextColor(tok.FG)
						sw := choice.Switch(c, &st.profEnabledDraft, choice.SwitchProps{Size: theme.Small}).Label("Enable subagents")
						if sw.Changed() {
							st.settingsDirty = true
						}
					})
					ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
						ui.Text(c, "Global reasoning effort").FontSize(12.5).TextColor(tok.Muted)
						prevR := st.profReasoningDraft
						field.Select(c, &st.profReasoningDraft, field.SelectProps{
							Options: []field.SelectOption{
								{Value: "auto", Label: "auto"},
								{Value: "low", Label: "low"},
								{Value: "medium", Label: "medium"},
								{Value: "high", Label: "high"},
							},
							Size: theme.Small,
						}).Label("Global reasoning")
						if st.profReasoningDraft != prevR {
							st.settingsDirty = true
						}
					})
				})

				for i, sp := range prof.Subagents {
					if i >= len(st.profSubModels) || i >= len(st.profSubReasons) {
						continue
					}
					layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
						FillWidth().Padding(12, 14).Gap(6).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
							ui.Text(c, strings.ToUpper(sp.Profile)).FontSize(12).FontWeight(700).TextColor(tok.Primary)
							badgePill(c, sp.ShortLabel, "accent")
						})
						desc := sp.Description
						if len(desc) > 0 && desc[0] >= 'a' && desc[0] <= 'z' {
							desc = strings.ToUpper(desc[:1]) + desc[1:]
						}
						ui.Text(c, desc).FontSize(11.5).TextColor(tok.Muted)
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Box(c).Grow(1).MinWidth(0).Children(func() {
								inp := field.Input(c, &st.profSubModels[i], field.InputProps{
									Placeholder: "Inherit Universal model",
									Size:        theme.Small,
								}).Label(sp.Profile + " model")
								if inp.Changed() {
									st.settingsDirty = true
								}
							})
							ui.Box(c).Width(108).Shrink(0).Children(func() {
								prevEffort := st.profSubReasons[i]
								field.Select(c, &st.profSubReasons[i], field.SelectProps{
									Options: []field.SelectOption{
										{Value: "auto", Label: "auto"},
										{Value: "low", Label: "low"},
										{Value: "medium", Label: "medium"},
										{Value: "high", Label: "high"},
									},
									Size: theme.Small,
								}).Label(sp.Profile + " reasoning")
								if st.profSubReasons[i] != prevEffort {
									st.settingsDirty = true
								}
							})
						})
					})
				}
			})
		}).Grow(1).FillWidth().MinHeight(0)

		// Unified sticky bottom dock (no Recheck on Profiles).
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(10, 20).Background(tok.SurfaceLowest).BorderWidth(1, 0, 0, 0).BorderColor(tok.BorderSubtle).Shrink(0).Gap(10).Children(func() {
			ui.Text(c, "Delegation & overrides apply to future spawns; root profile applies to new sessions.").FontSize(11).TextColor(tok.Faint).NoWrap().Grow(1)
			ui.Row(c).Gap(8).Shrink(0).Children(func() {
				actionButton(c, tok, "Refresh", "default", func() {
					if st.ctrl != nil {
						st.profInitKey = ""
						st.ctrl.RefreshProfileSettingsAsync()
						st.ctrl.RefreshAllProfileModelsAsync()
					}
				})
				actionButton(c, tok, "Save profiles", "primary", func() {
					if st.ctrl == nil {
						return
					}
					snap := controller.ProfileSettingsSnapshot{
						SubagentsEnabled: st.profEnabledDraft,
						Profile:          prof.Profile,
						Runtime:          prof.Runtime,
						ReasoningEffort:  st.profReasoningDraft,
						Subagents:        make([]controller.SubagentProfileSnapshot, 0, len(prof.Subagents)),
					}
					for i, sp := range prof.Subagents {
						val := strings.TrimSpace(st.profSubModels[i])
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
							ReasoningEffort:  st.profSubReasons[i],
						})
					}
					st.profileSaving = true
					st.profileErr = ""
					st.ctrl.SaveProfileSettingsAsync(snap, func(err error) {
						st.post(func() {
							st.profileSaving = false
							if err != nil {
								st.profileErr = err.Error()
								st.requestInvalidate()
								return
							}
							st.settingsDirty = false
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
