//go:build desktop_mygo

package mygoui

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/choice"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/theme"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
)

func renderSettingsAbout(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	vm := st.vm
	u := vm.Updates
	initKey := fmt.Sprintf("%s:%v:%v:%s", u.CurrentVersion, u.AutoCheck, u.AutoDownload, u.Channel)
	if st.aboutInitKey != initKey {
		st.aboutInitKey = initKey
		st.aboutAutoCheck = u.AutoCheck
		st.aboutAutoDownload = u.AutoDownload
		st.aboutChannel = u.Channel
	}

	layout.ScrollArea(c, layout.ScrollAreaProps{}, func() {
		ui.Column(c).FillWidth().Padding(20).Gap(16).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Column(c).Gap(2).Children(func() {
					ui.Text(c, "Protonman Desktop").FontSize(14).FontWeight(600).TextColor(tok.FG)
					ui.Textf(c, "Version %s · %s · MyGo Native UI", u.CurrentVersion, u.InstallLabel).FontSize(12).TextColor(tok.Muted)
				})
				if u.CanCheck {
					actionButton(c, tok, "Check for updates", "default", func() {
						if st.ctrl != nil {
							st.ctrl.CheckForUpdates()
						}
						st.syncNow()
					})
				}
			})

			if u.UnsupportedReason != "" {
				feedback.Alert(c, u.UnsupportedReason, feedback.AlertProps{Type: feedback.Info, Variant: feedback.Soft}).FillWidth()
			}
			if u.Error != "" {
				feedback.Alert(c, u.Error, feedback.AlertProps{Type: feedback.Error, Variant: feedback.Soft}).FillWidth()
			}
			if u.HasAvailable {
				layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
					FillWidth().Padding(14).Border(1, tok.Primary).Gap(8).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
						ui.Text(c, "Update available: "+u.AvailableVersion).FontSize(13).FontWeight(600).TextColor(tok.FG)
						if u.AvailableSize != "" {
							ui.Text(c, u.AvailableSize).FontSize(11).TextColor(tok.Faint)
						}
					})
					if u.ProgressText != "" {
						ui.Text(c, u.ProgressText).FontSize(11.5).TextColor(tok.Info)
					}
					if u.State == "downloading" {
						feedback.Progress(c, float32(u.ProgressPercent), feedback.ProgressProps{
							Status:   feedback.ProgressActive,
							ShowInfo: true,
							Size:     theme.Small,
						}).FillWidth()
					}
					if u.ConfirmStopBusy {
						feedback.Alert(c, fmt.Sprintf("%d active session(s) and %d terminal(s) will stop on restart.", u.BusySessions, u.BusyTerminals), feedback.AlertProps{
							Type:    feedback.Warning,
							Variant: feedback.Soft,
						}).FillWidth()
					}
					ui.Row(c).Gap(8).Children(func() {
						switch u.State {
						case "downloading":
							actionButton(c, tok, "Cancel download", "ghost", func() {
								if st.ctrl != nil {
									st.ctrl.CancelUpdateDownload()
								}
							})
						case "ready":
							label := "Restart to update"
							if u.ConfirmStopBusy {
								label = "Stop & restart"
							}
							actionButton(c, tok, label, "primary", func() {
								if st.ctrl == nil {
									return
								}
								confirm := u.ConfirmStopBusy
								if err := st.ctrl.ApplyUpdate(confirm); err != nil {
									if sCnt, tCnt, ok := desktopview.ParseBusyUpdateError(err); ok {
										st.confirmUpdateBusy = true
										st.updateBusySessions = sCnt
										st.updateBusyTerms = tCnt
									} else {
										st.modalError = err.Error()
									}
								}
								st.syncNow()
							})
						default:
							if u.CanUpdate {
								actionButton(c, tok, "Download update", "primary", func() {
									if st.ctrl != nil {
										st.ctrl.DownloadUpdate()
									}
								})
							}
							actionButton(c, tok, "Skip version", "ghost", func() {
								if st.ctrl != nil {
									st.ctrl.SkipUpdateVersion(u.AvailableVersion)
								}
							})
						}
					})
				})
			}

			savePrefs := func() {
				if st.ctrl != nil {
					_ = st.ctrl.SetUpdatePreferences(st.aboutAutoCheck, st.aboutAutoDownload, st.aboutChannel)
				}
			}
			layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
				FillWidth().Padding(14).Gap(10).Children(func() {
				sectionLabel(c, tok, "UPDATE PREFERENCES")
				cb1 := choice.Checkbox(c, &st.aboutAutoCheck, "Automatically check for updates", choice.CheckboxProps{})
				if cb1.Changed() {
					savePrefs()
				}
				cb2 := choice.Checkbox(c, &st.aboutAutoDownload, "Automatically download updates", choice.CheckboxProps{})
				if cb2.Changed() {
					savePrefs()
				}
				ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					ui.Text(c, "Release channel").FontSize(12.5).TextColor(tok.Muted)
					prevCh := st.aboutChannel
					field.Select(c, &st.aboutChannel, field.SelectProps{
						Options: []field.SelectOption{
							{Value: "stable", Label: "stable"},
							{Value: "prerelease", Label: "prerelease"},
						},
						Size: theme.Small,
					}).Label("Release channel")
					if st.aboutChannel != prevCh {
						savePrefs()
					}
				})
			})
		})
	}).Fill()
}
