//go:build desktop_mygo

package mygoui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
)

func renderSettingsAbout(st *appStore) {
	ui.ScrollView().Style(styleFull).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(20), s.Gap(16)).Children(func() {
			vm := st.vm.Get()
			tok := st.tokens.Get()
			u := vm.Updates

			ui.Row().Style(styleRowBetween).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text("Protonman Desktop").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(tok.FG))
					ui.Textf("Version %s · %s · MyGo Native UI", u.CurrentVersion, u.InstallLabel).Style(s.FontSize(12), s.TextColor(tok.Muted))
				})
				if u.CanCheck {
					actionButton(st, "Check for updates", "default", func() {
						if st.ctrl != nil {
							st.ctrl.CheckForUpdates()
						}
						st.syncNow()
					})
				}
			})

			if errMsg := st.modalError.Get(); errMsg != "" {
				alertBanner(st, errMsg, "error")
			}
			if u.UnsupportedReason != "" {
				ui.Text(u.UnsupportedReason).Style(s.FontSize(12), s.TextColor(tok.Muted), s.Padding(10), s.Radius(radiusSM), s.Background(tok.SurfaceContainer))
			}
			if u.Error != "" {
				ui.Text(u.Error).Style(s.FontSize(12), s.TextColor(tok.Danger), s.Padding(10), s.Radius(radiusSM), s.Background(tok.DangerContainer))
			}
			if u.HasAvailable {
				ui.Column().Style(s.Width(s.Fill), s.Padding(14), s.Radius(radiusMD), s.Background(tok.SurfaceContainer), s.BorderWidth(1), s.BorderColor(tok.Primary), s.Gap(8)).Children(func() {
					ui.Row().Style(styleRowBetween).Children(func() {
						ui.Text("Update available: "+u.AvailableVersion).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(tok.FG))
						if u.AvailableSize != "" {
							ui.Text(u.AvailableSize).Style(s.FontSize(11), s.TextColor(tok.Faint))
						}
					})
					if u.ProgressText != "" {
						ui.Text(u.ProgressText).Style(s.FontSize(11.5), s.TextColor(tok.Info))
					}
					if u.ConfirmStopBusy {
						ui.Text(fmt.Sprintf("%d active session(s) and %d terminal(s) will stop on restart.", u.BusySessions, u.BusyTerminals)).
							Style(s.FontSize(11.5), s.TextColor(tok.Warn))
					}
					ui.Row().Style(s.Gap(8)).Children(func() {
						switch u.State {
						case "downloading":
							actionButton(st, "Cancel download", "ghost", func() {
								if st.ctrl != nil {
									st.ctrl.CancelUpdateDownload()
								}
							})
						case "ready":
							label := "Restart to update"
							if u.ConfirmStopBusy {
								label = "Stop & restart"
							}
							actionButton(st, label, "primary", func() {
								if st.ctrl == nil {
									return
								}
								confirm := u.ConfirmStopBusy
								if err := st.ctrl.ApplyUpdate(confirm); err != nil {
									if sCnt, tCnt, ok := desktopview.ParseBusyUpdateError(err); ok {
										st.confirmUpdateBusy.Set(true)
										st.updateBusySessions.Set(sCnt)
										st.updateBusyTerms.Set(tCnt)
									} else {
										st.modalError.Set(err.Error())
									}
								}
								st.syncNow()
							})
						default:
							if u.CanUpdate {
								actionButton(st, "Download update", "primary", func() {
									if st.ctrl != nil {
										st.ctrl.DownloadUpdate()
									}
								})
							}
							actionButton(st, "Skip version", "ghost", func() {
								if st.ctrl != nil {
									st.ctrl.SkipUpdateVersion(u.AvailableVersion)
								}
							})
						}
					})
				})
			}

			autoCheck := ui.NewSignal(u.AutoCheck)
			autoDownload := ui.NewSignal(u.AutoDownload)
			channelSig := ui.NewSignal(u.Channel)
			savePrefs := func() {
				if st.ctrl == nil {
					return
				}
				if err := st.ctrl.SetUpdatePreferences(autoCheck.Peek(), autoDownload.Peek(), channelSig.Peek()); err != nil {
					autoCheck.Set(u.AutoCheck)
					autoDownload.Set(u.AutoDownload)
					channelSig.Set(u.Channel)
					st.modalError.Set(err.Error())
					return
				}
				st.modalError.Set("")
			}
			ui.Column().Style(s.Width(s.Fill), s.Padding(14), s.Radius(radiusMD), s.Background(tok.SurfaceContainer), s.BorderWidth(1), s.BorderColor(tok.BorderSubtle), s.Gap(10)).Children(func() {
				sectionLabel(st, "UPDATE PREFERENCES")
				ui.Checkbox(autoCheck, "Automatically check for updates").OnChange(func() { savePrefs() })
				ui.Checkbox(autoDownload, "Automatically download updates").OnChange(func() { savePrefs() })
				ui.Row().Style(styleRowBetween).Children(func() {
					ui.Text("Release channel").Style(s.FontSize(12.5), s.TextColor(tok.Muted))
					ui.Select(channelSig, []string{"stable", "prerelease"}).Label("Release channel").OnChange(func() { savePrefs() })
				})
			})
		})
	})
}
