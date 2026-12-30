//go:build desktop_mygo

package mygoui

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/theme"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
)

func renderSettingsProviders(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	vm := st.vm
	detailID := st.settingsDetailID
	detailKind := st.settingsDetailKind
	winW, _ := c.Size()
	narrow := winW < 820
	editing := detailKind == "provider" || detailKind == "provider-new"

	initKey := detailKind + ":" + detailID
	if editing && st.provInitKey != initKey {
		st.provInitKey = initKey
		st.provPrevName = ""
		st.provName = ""
		st.provProtocol = "openai"
		st.provBaseURL = ""
		st.provAPIKey = ""
		st.provModelID = ""
		st.provActivate = false
		if detailKind == "provider" && detailID != "" {
			for _, p := range vm.Providers.Items {
				if p.ID == detailID || p.Name == detailID {
					st.provPrevName = p.Name
					st.provName = p.Name
					st.provProtocol = p.Protocol
					st.provBaseURL = p.BaseURL
					st.provModelID = p.DefaultModel
					st.provActivate = p.IsActive
					break
				}
			}
		}
	}

	doSave := func(activate bool) {
		if st.ctrl == nil || st.providerSaving {
			return
		}
		st.providerSaving = true
		st.providerSaved = false
		st.providerErr = ""
		params := controller.ProvidersSaveParams{
			ProviderName: strings.TrimSpace(st.provName),
			ProviderType: st.provProtocol,
			PreviousName: st.provPrevName,
			BaseURL:      strings.TrimSpace(st.provBaseURL),
			APIKey:       st.provAPIKey,
			DefaultModel: strings.TrimSpace(st.provModelID),
			Activate:     activate || st.provActivate,
		}
		st.ctrl.SaveProvider(params, func(err error) {
			st.post(func() {
				st.providerSaving = false
				if err != nil {
					st.providerErr = err.Error()
					st.requestInvalidate()
					return
				}
				st.provAPIKey = ""
				st.settingsDirty = false
				st.providerSaved = true
				st.syncNow()
			})
		})
	}

	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
			if !narrow || !editing {
				listCol := ui.Column(c).FillHeight()
				if narrow {
					listCol.Grow(1).FillWidth()
				} else {
					listCol.Width(240).Shrink(0).BorderWidth(0, 1, 0, 0).BorderColor(tok.BorderSubtle)
				}
				listCol.Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(12, 14).BorderWidth(0, 0, 1, 0).BorderColor(tok.BorderSubtle).Shrink(0).Children(func() {
						ui.Text(c, "Providers").FontSize(13).FontWeight(600).TextColor(tok.FG)
						pillButton(c, tok, "New", false, func() {
							st.settingsDetailKind = "provider-new"
							st.settingsDetailID = ""
							st.provInitKey = ""
							st.providerSaved = false
							st.providerErr = ""
						})
					})
					layout.ScrollArea(c, layout.ScrollAreaProps{}, func() {
						ui.Column(c).FillWidth().Padding(8).Gap(4).Children(func() {
							for _, p := range vm.Providers.Items {
								p := p
								active := detailKind == "provider" && (detailID == p.ID || detailID == p.Name)
								bg := ui.Transparent
								if active {
									bg = tok.PrimaryContainer
								}
								row := ui.Row(c).
									FillWidth().Padding(8, 10).Radius(radiusSM).Background(bg).
									AlignItems(ui.Center).Justify(ui.SpaceBetween).Cursor(ui.CursorPointer)
								if row.Hovered() && !active {
									row.Background(tok.SurfaceHigh)
								}
								row.Children(func() {
									ui.Column(c).Grow(1).MinWidth(0).Children(func() {
										ui.Text(c, p.Name).FontSize(12.5).FontWeight(500).TextColor(tok.FG).NoWrap()
										ui.Text(c, p.Protocol).FontSize(10.5).TextColor(tok.Faint)
									})
									if p.IsActive {
										statusDot(c, tok, "connected", 6)
									}
								})
								if row.Clicked() {
									st.settingsDetailKind = "provider"
									st.settingsDetailID = p.ID
									st.provInitKey = ""
									st.providerSaved = false
									st.providerErr = ""
								}
							}
						})
					}).Grow(1).FillWidth().MinHeight(0)
				})
			}

			if narrow && !editing {
				return
			}

			// Right editor.
			layout.ScrollArea(c, layout.ScrollAreaProps{}, func() {
				ui.Column(c).FillWidth().Padding(18, 20).Gap(12).Children(func() {
					if narrow {
						ghostLinkBtn(c, "← Back to providers", func() {
							if st.settingsDirty {
								st.settingsDirtyBar = true
								return
							}
							st.settingsDetailKind = ""
							st.settingsDetailID = ""
							st.provInitKey = ""
						})
					}
					if !editing {
						ui.Text(c, "Select a provider to edit or create a new one.").FontSize(12.5).TextColor(tok.Faint)
						return
					}
					if st.providerErr != "" {
						feedback.Alert(c, st.providerErr, feedback.AlertProps{Type: feedback.Error, Variant: feedback.Soft}).FillWidth()
					}
					if st.providerSaved {
						feedback.Alert(c, "Saved", feedback.AlertProps{Type: feedback.Success, Variant: feedback.Soft}).FillWidth()
					}
					formField(c, tok, "Name", func() {
						ui.Box(c).FillWidth().Children(func() {
							if field.Input(c, &st.provName, field.InputProps{}).Label("Provider name").Changed() {
								st.settingsDirty = true
							}
						})
					})
					formField(c, tok, "Protocol", func() {
						prevProto := st.provProtocol
						field.Select(c, &st.provProtocol, field.SelectProps{
							Options: []field.SelectOption{
								{Value: "openai", Label: "openai"},
								{Value: "anthropic", Label: "anthropic"},
								{Value: "openai-responses", Label: "openai-responses"},
							},
							Size: theme.Middle,
						}).Label("Provider protocol")
						if st.provProtocol != prevProto {
							st.settingsDirty = true
						}
					})
					formField(c, tok, "Base URL", func() {
						ui.Box(c).FillWidth().Children(func() {
							if field.Input(c, &st.provBaseURL, field.InputProps{Placeholder: "https://api.example.com/v1"}).Label("Base URL").Changed() {
								st.settingsDirty = true
							}
						})
					})
					formField(c, tok, "API Key", func() {
						ui.Box(c).FillWidth().Children(func() {
							if field.InputPassword(c, &st.provAPIKey, field.InputProps{Placeholder: "Leave blank to keep existing key"}).Label("API key").Changed() {
								st.settingsDirty = true
							}
						})
					})
					formField(c, tok, "Default Model", func() {
						ui.Box(c).FillWidth().Children(func() {
							if field.Input(c, &st.provModelID, field.InputProps{}).Label("Default model").Changed() {
								st.settingsDirty = true
							}
						})
					})
					if st.provPrevName != "" {
						ui.Row(c).FillWidth().Padding(4, 0, 0, 0).Gap(8).AlignItems(ui.Center).Children(func() {
							if st.confirmDeleteProvider == st.provPrevName {
								ui.Text(c, "Delete provider?").FontSize(12).FontWeight(500).TextColor(tok.Danger).NoWrap()
								actionButton(c, tok, "Keep", "default", func() {
									st.confirmDeleteProvider = ""
								})
								actionButton(c, tok, "Confirm delete", "danger", func() {
									if st.ctrl == nil {
										return
									}
									st.ctrl.DeleteProvider(st.provPrevName, func(err error) {
										st.post(func() {
											st.confirmDeleteProvider = ""
											if err != nil {
												st.providerErr = err.Error()
												st.requestInvalidate()
												return
											}
											st.settingsDirty = false
											st.settingsDetailKind = ""
											st.settingsDetailID = ""
											st.provInitKey = ""
											st.syncNow()
										})
									})
								})
							} else {
								actionButton(c, tok, "Delete provider", "danger", func() {
									st.confirmDeleteProvider = st.provPrevName
								})
							}
						})
					}
				})
			}).Grow(1).FillHeight().MinHeight(0)
		})

		// Unified sticky bottom dock with Save and Save & Activate.
		if editing {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(10, 20).Background(tok.SurfaceLowest).BorderWidth(1, 0, 0, 0).BorderColor(tok.BorderSubtle).Shrink(0).Gap(8).Children(func() {
				ui.Text(c, "Profiles apply immediately to new turns.").FontSize(11).TextColor(tok.Faint).NoWrap()
				ui.Row(c).Gap(8).Shrink(0).Children(func() {
					actionButton(c, tok, "Cancel", "ghost", func() {
						st.settingsDirty = false
						st.settingsDetailKind = ""
						st.settingsDetailID = ""
						st.provInitKey = ""
					})
					saveLabel := "Save"
					if st.providerSaving {
						saveLabel = "Saving…"
					}
					actionButton(c, tok, saveLabel, "default", func() { doSave(false) })
					actionButton(c, tok, "Save & Activate", "primary", func() { doSave(true) })
				})
			})
		}
	})
}

func formField(c *ui.Context, tok CatppuccinTokens, label string, content func()) {
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(tok.Muted)
		content()
	})
}
