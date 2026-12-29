//go:build desktop_mygo

package mygoui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func renderSettingsAuth(st *appStore) {
	ui.ScrollView().Style(styleFull).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(18, 20), s.Gap(16)).Children(func() {
			vm := st.vm.Get()
			tok := st.tokens.Get()
			auth := vm.Auth

			statusTone := "info"
			dotState := "idle"
			switch auth.State {
			case "authenticated", "signed_in", "connected":
				statusTone = "ok"
				dotState = "connected"
			case "unauthenticated", "auth_required":
				statusTone = "warn"
				dotState = "warn"
			case "error", "failed":
				statusTone = "danger"
				dotState = "error"
			}

			ui.Row().Style(styleRowBetween).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					statusDot(st, dotState, 8)
					badgePill(st, auth.State, statusTone)
				})
				ui.Row().Style(s.Gap(8)).Children(func() {
					actionButton(st, "Refresh", "default", func() {
						if st.ctrl != nil {
							st.ctrl.RefreshAuthStatus()
						}
					})
					if auth.LogoutSupported {
						actionButton(st, "Sign out", "danger", func() {
							if st.ctrl != nil {
								st.ctrl.Logout()
							}
						})
					}
				})
			})

			if auth.Error != "" {
				ui.Text(auth.Error).Style(s.FontSize(12), s.TextColor(tok.Danger), s.Padding(8), s.Background(tok.DangerContainer), s.Radius(radiusSM))
			}
			if auth.Progress != "" {
				ui.Text(auth.Progress).Style(s.FontSize(12), s.TextColor(tok.Info), s.Padding(8), s.Background(tok.InfoContainer), s.Radius(radiusSM))
			}

			if len(auth.Accounts) > 0 {
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					sectionLabel(st, "ACCOUNTS")
					for _, acc := range auth.Accounts {
						ui.Row().Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(radiusMD), s.Background(tok.SurfaceContainer), s.BorderWidth(1), s.BorderColor(tok.BorderSubtle), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
							ui.Column().Style(s.Gap(2)).Children(func() {
								ui.Text(acc.Label).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(tok.FG))
								if acc.Email != "" {
									ui.Text(acc.Email).Style(s.FontSize(11), s.TextColor(tok.Faint))
								}
							})
							if acc.Active {
								badgePill(st, "Active", "ok")
							}
						})
					}
				})
			}

			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				sectionLabel(st, "SIGN-IN METHODS")
				if len(auth.Methods) == 0 {
					ui.Text("No authentication methods advertised by this agent.").Style(s.FontSize(12), s.TextColor(tok.Faint))
				}
				for _, m := range auth.Methods {
					m := m
					ui.Row().Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(radiusMD), s.Background(tok.SurfaceContainer), s.BorderWidth(1), s.BorderColor(tok.BorderSubtle), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(10)).Children(func() {
						ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
							ui.Text(m.Name).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(tok.FG))
							if m.Description != "" {
								ui.Text(m.Description).Style(s.FontSize(11), s.TextColor(tok.Faint))
							}
						})
						actionButton(st, "Sign in", "primary", func() {
							if st.ctrl != nil {
								st.ctrl.Authenticate(m.ID)
							}
						})
					})
				}
			})
		})
	})
}
