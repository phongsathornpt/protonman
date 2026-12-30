//go:build desktop_mygo

package mygoui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func formatAuthStateLabel(state string) string {
	switch state {
	case "authenticated", "signed_in":
		return "Signed in"
	case "connected":
		return "Connected"
	case "unauthenticated":
		return "Unauthenticated"
	case "auth_required":
		return "Sign in required"
	case "error", "failed":
		return "Error"
	default:
		return model.NonEmpty(state, "Unknown")
	}
}

func renderSettingsAuth(st *appStore) {
	vm := st.vm.Get()
	tok := st.tokens.Get()
	auth := vm.Auth
	targetID := model.NonEmpty(vm.AuthAgentID, controller.ProtonmanAgentID)
	targetAgent := model.FindAgent(vm.Agents, targetID)
	isProtonman := targetAgent == nil || targetAgent.IsProtonman

	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(18, 20), s.Gap(16)).Children(func() {
			// Runtime switcher pills so the user always sees and controls WHICH agent is being authenticated.
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8), s.Wrap(true)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
					for _, ag := range vm.Agents {
						if !ag.IsProtonman && !ag.Enabled {
							continue
						}
						ag := ag
						label := ag.DisplayName
						if ag.State == "auth_required" {
							label += " (!)"
						}
						pillButton(st, label, targetID == ag.ID, func() {
							st.authAgentID.Set(ag.ID)
							if st.ctrl != nil {
								if ag.IsProtonman {
									st.ctrl.RefreshAuthStatus()
								} else {
									st.ctrl.RefreshAgentAuthStatus(ag.ID)
								}
							}
							st.syncNow()
						})
					}
				})
				if !isProtonman {
					ghostLinkBtn(st, "← Open in Agents", func() {
						st.openAgentDetail(targetID)
					})
				}
			})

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

			ui.Row().Style(styleRowBetween, s.Gap(8)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					if targetAgent != nil {
						icon(agentIconID(targetAgent.ID), 16, tok.Primary)
						ui.Text(targetAgent.DisplayName).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(tok.FG))
					}
					statusDot(st, dotState, 8)
					badgePill(st, formatAuthStateLabel(auth.State), statusTone)
				})
				ui.Row().Style(s.Gap(8)).Children(func() {
					actionButtonOpts(st, "Refresh", "default", false, auth.Busy, func() {
						if st.ctrl == nil {
							return
						}
						if isProtonman {
							st.ctrl.RefreshAuthStatus()
						} else {
							st.ctrl.RefreshAgentAuthStatus(targetID)
						}
					})
					if auth.LogoutSupported {
						actionButtonOpts(st, "Sign out", "danger", auth.Busy, false, func() {
							if st.ctrl == nil {
								return
							}
							if isProtonman {
								st.ctrl.Logout()
							} else {
								st.ctrl.LogoutAgent(targetID)
							}
						})
					}
				})
			})

			// Only hint about another runtime when another non-selected runtime needs sign-in.
			for _, ag := range vm.Agents {
				if ag.Enabled && ag.State == "auth_required" && ag.ID != targetID {
					other := ag
					ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12), s.Radius(radiusSM), s.Background(tok.WarnContainer), s.BorderWidth(1), s.BorderColor(tok.Warn), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
						ui.Text(other.DisplayName+" also needs sign-in.").Style(s.FontSize(12), s.TextColor(tok.Warn))
						actionButton(st, "Manage "+other.DisplayName, "default", func() {
							st.authAgentID.Set(other.ID)
							if st.ctrl != nil {
								st.ctrl.RefreshAgentAuthStatus(other.ID)
							}
							st.syncNow()
						})
					})
					break
				}
			}

			if auth.Error != "" {
				alertBanner(st, auth.Error, "error")
			}
			if auth.Progress != "" {
				alertBanner(st, auth.Progress, "info")
			}

			if len(auth.Accounts) > 0 {
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					sectionLabel(st, "ACCOUNTS")
					for _, acc := range auth.Accounts {
						cardBox(st, func() {
							ui.Row().Style(styleRowBetween, s.Padding(10, 12), s.Gap(8)).Children(func() {
								ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
									ui.Text(acc.Label).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(tok.FG), styleTruncate)
									if acc.Email != "" {
										ui.Text(acc.Email).Style(s.FontSize(11), s.TextColor(tok.Faint), styleTruncate)
									}
								})
								if acc.Active {
									badgePill(st, "Active", "ok")
								}
							})
						})
					}
				})
			}

			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				sectionLabel(st, "SIGN-IN METHODS")
				if len(auth.Methods) == 0 {
					msg := "No authentication methods advertised by this agent."
					if !isProtonman && targetAgent != nil && targetAgent.State == "idle" {
						msg = "Connect " + targetAgent.DisplayName + " in Agents to load its authentication methods."
					}
					ui.Text(msg).Style(s.FontSize(12), s.TextColor(tok.Faint))
				}
				for _, m := range auth.Methods {
					m := m
					busyThis := auth.Busy && (auth.BusyMethodID == "" || auth.BusyMethodID == m.ID)
					cardBox(st, func() {
						ui.Row().Key("auth-m:"+m.ID).Style(styleRowBetween, s.Padding(10, 12), s.Gap(10)).Children(func() {
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
								ui.Text(m.Name).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(tok.FG))
								if m.Description != "" {
									ui.Text(m.Description).Style(s.FontSize(11), s.TextColor(tok.Faint), s.Wrap(true))
								}
							})
							actionButtonOpts(st, "Sign in", "primary", auth.Busy && !busyThis, busyThis, func() {
								if st.ctrl == nil {
									return
								}
								if isProtonman {
									st.ctrl.Authenticate(m.ID)
								} else {
									st.ctrl.AuthenticateAgent(targetID, m.ID, true)
								}
							})
						})
					})
				}
			})
		})
	})
}
