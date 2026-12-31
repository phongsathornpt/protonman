//go:build desktop_mygo

package mygoui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
)

func renderSettingsProviders(st *appStore) {
	vm := st.vm.Get()
	tok := st.tokens.Get()
	detailID := st.settingsDetailID.Get()
	detailKind := st.settingsDetailKind.Get()

	initName, initType, initBaseURL, initModel := "", "openai", "", ""
	initActivate := false
	prevName := ""

	if detailKind == "provider" && detailID != "" {
		for _, p := range vm.Providers.Items {
			if p.ID == detailID || p.Name == detailID {
				prevName = p.Name
				initName = p.Name
				initType = p.Protocol
				initBaseURL = p.BaseURL
				initModel = p.DefaultModel
				initActivate = p.IsActive
				break
			}
		}
	}
	nameSig := ui.NewSignal(initName)
	typeSig := ui.NewSignal(initType)
	baseURLSig := ui.NewSignal(initBaseURL)
	apiKeySig := ui.NewSignal("")
	showAPIKey := ui.NewSignal(false)
	modelSig := ui.NewSignal(initModel)
	activateSig := ui.NewSignal(initActivate)

	narrow := ui.Current().Size().Get().Width < 820
	editing := detailKind == "provider" || detailKind == "provider-new"

	doSave := func(activate bool) {
		if st.ctrl == nil || st.providerSaving.Peek() {
			return
		}
		st.providerSaving.Set(true)
		st.providerSaved.Set(false)
		st.providerErr.Set("")
		params := controller.ProvidersSaveParams{
			ProviderName: strings.TrimSpace(nameSig.Peek()),
			ProviderType: typeSig.Peek(),
			PreviousName: prevName,
			BaseURL:      strings.TrimSpace(baseURLSig.Peek()),
			APIKey:       apiKeySig.Peek(),
			DefaultModel: strings.TrimSpace(modelSig.Peek()),
			Activate:     activate || activateSig.Peek(),
		}
		st.ctrl.SaveProvider(params, func(err error) {
			st.post(func() {
				st.providerSaving.Set(false)
				if err != nil {
					st.providerErr.Set(err.Error())
					return
				}
				apiKeySig.Set("")
				st.settingsDirty.Set(false)
				st.providerSaved.Set(true)
				st.syncNow()
			})
		})
	}

	ui.Column().Style(styleFull).Children(func() {
		ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			if !narrow || !editing {
				// Left list
				listStyle := s.Of(s.Width(240), s.NoShrink(true), s.Height(s.Fill), s.BorderWidth(0, 1, 0, 0), s.BorderColor(tok.BorderSubtle))
				if narrow {
					listStyle = s.Of(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill))
				}
				ui.Column().Style(listStyle).Children(func() {
					ui.Row().Style(styleRowBetween, s.Padding(12, 14), s.BorderWidth(0, 0, 1, 0), s.BorderColor(tok.BorderSubtle), s.NoShrink(true)).Children(func() {
						ui.Text("Providers").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(tok.FG))
						pillButton(st, "New", false, func() {
							st.settingsDetailKind.Set("provider-new")
							st.settingsDetailID.Set("")
							st.providerSaved.Set(false)
							st.providerErr.Set("")
						})
					})
					ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Padding(8), s.Gap(4)).Children(func() {
							for _, p := range vm.Providers.Items {
								p := p
								active := detailKind == "provider" && (detailID == p.ID || detailID == p.Name)
								bg := s.Transparent
								if active {
									bg = tok.PrimaryContainer
								}
								ui.Row().
									Label(p.Name).
									Role(ui.RoleButton).
									Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(radiusSM), s.Background(bg), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Cursor(s.CursorPointer), s.Hover(s.Background(tok.SurfaceHigh))).
									OnClick(func() {
										st.confirmDeleteProv.Set("")
										st.settingsDetailKind.Set("provider")
										st.settingsDetailID.Set(p.ID)
										st.providerSaved.Set(false)
										st.providerErr.Set("")
									}).
									Children(func() {
										ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
											ui.Text(p.Name).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(tok.FG), styleTruncate)
											ui.Text(p.Protocol).Style(s.FontSize(11), s.TextColor(tok.Faint))
										})
										if p.IsActive {
											statusDot(st, "connected", 6)
										}
									})
							}
						})
					})
				})
			}

			if narrow && !editing {
				return
			}

			// Right editor
			ui.ScrollView().Style(s.Grow(1), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(18, 20), s.Gap(12)).Children(func() {
					if narrow {
						ghostLinkBtn(st, "← Back to providers", func() {
							if st.settingsDirty.Peek() {
								st.settingsDirtyBar.Set(true)
								return
							}
							st.settingsDetailKind.Set("")
							st.settingsDetailID.Set("")
						})
					}
					if !editing {
						ui.Text("Select a provider to edit or create a new one.").Style(s.FontSize(12.5), s.TextColor(tok.Faint))
						return
					}
					if errMsg := st.providerErr.Get(); errMsg != "" {
						alertBanner(st, errMsg, "error")
					}
					if st.providerSaved.Get() {
						alertBanner(st, "Saved", "success")
					}
					formField(st, "Name", func() {
						ui.TextInput(nameSig).Label("Provider name").Style(s.Width(s.Fill)).OnChange(func() { st.settingsDirty.Set(true) })
					})
					formField(st, "Protocol", func() {
						ui.SelectNamed(typeSig, []string{"openai", "anthropic", "openai-responses"}, func(v string) string {
							switch v {
							case "anthropic":
								return "Anthropic"
							case "openai-responses":
								return "OpenAI Responses"
							default:
								return "OpenAI Chat"
							}
						}).Label("Provider protocol").OnChange(func() { st.settingsDirty.Set(true) })
					})
					formField(st, "Base URL", func() {
						ui.TextInput(baseURLSig).Placeholder("https://api.example.com/v1").Label("Base URL").Style(s.Width(s.Fill)).OnChange(func() { st.settingsDirty.Set(true) })
					})
					formField(st, "API Key", func() {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
							ui.TextInput(apiKeySig).
								Password(func() bool { return !showAPIKey.Get() }).
								Placeholder("Leave blank to keep existing key").
								Label("API key").
								Style(s.Grow(1), s.MinWidth(0)).
								OnChange(func() { st.settingsDirty.Set(true) })
							ui.Dynamic(func() {
								toggleLabel := "Show"
								icColor := tok.Muted
								if showAPIKey.Get() {
									toggleLabel = "Hide"
									icColor = tok.Primary
								}
								ui.Row().
									Label(toggleLabel+" API key").
									Role(ui.RoleButton).
									Tooltip(toggleLabel+" API key").
									Style(s.Height(30), s.Padding(0, 9), s.Gap(5), s.Radius(radiusSM), s.Align(s.Center), s.NoShrink(true), s.Cursor(s.CursorPointer), s.Hover(s.Background(tok.SurfaceHigh))).
									OnClick(func() {
										showAPIKey.Update(func(v bool) bool { return !v })
									}).
									Children(func() {
										icon("i-eye", 13, icColor)
										ui.Text(toggleLabel).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(icColor), s.NoWrap(true))
									})
							})
						})
					})
					formField(st, "Default Model", func() {
						ui.TextInput(modelSig).Label("Default model").Style(s.Width(s.Fill)).OnChange(func() { st.settingsDirty.Set(true) })
					})
					if prevName != "" {
						ui.Row().Style(s.Width(s.Fill), s.PaddingTop(4)).Children(func() {
							inlineConfirmDelete(st, st.confirmDeleteProv, prevName, "Delete provider?", "Delete provider", "Confirm delete", func() {
								if st.ctrl == nil {
									return
								}
								st.ctrl.DeleteProvider(prevName, func(err error) {
									st.post(func() {
										st.confirmDeleteProv.Set("")
										if err != nil {
											st.providerErr.Set(err.Error())
											return
										}
										st.settingsDirty.Set(false)
										st.settingsDetailKind.Set("")
										st.settingsDetailID.Set("")
										st.syncNow()
									})
								})
							})
						})
					}
				})
			})
		})

		// Unified sticky bottom dock with Save and Save & Activate
		if editing {
			settingsFooterDock(st, func() {
				ui.Text("Profiles apply immediately to new turns.").Style(s.FontSize(11), s.TextColor(tok.Faint), styleTruncate)
			}, func() {
				ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
					actionButton(st, "Cancel", "ghost", func() {
						st.settingsDirty.Set(false)
						st.settingsDetailKind.Set("")
						st.settingsDetailID.Set("")
					})
					saveLabel := "Save"
					if st.providerSaving.Get() {
						saveLabel = "Saving…"
					}
					actionButton(st, saveLabel, "default", func() { doSave(false) })
					actionButton(st, "Save & Activate", "primary", func() { doSave(true) })
				})
			})
		}
	})
}
