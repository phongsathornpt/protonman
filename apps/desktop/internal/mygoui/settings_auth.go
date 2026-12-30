//go:build desktop_mygo

package mygoui

import (
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func formatAuthStateLabel(state string) string {
	switch state {
	case "authenticated":
		return "Authenticated"
	case "signed_in":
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

func renderSettingsAuth(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	vm := st.vm
	auth := vm.Auth

	layout.ScrollArea(c, layout.ScrollAreaProps{}, func() {
		ui.Column(c).FillWidth().Padding(18, 20).Gap(16).Children(func() {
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

			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					statusDot(c, tok, dotState, 8)
					badgePill(c, formatAuthStateLabel(auth.State), statusTone)
				})
				ui.Row(c).Gap(8).Children(func() {
					actionButton(c, tok, "Refresh", "default", func() {
						if st.ctrl != nil {
							st.ctrl.RefreshAuthStatus()
						}
					})
					if auth.LogoutSupported {
						actionButton(c, tok, "Sign out", "danger", func() {
							if st.ctrl != nil {
								st.ctrl.Logout()
							}
						})
					}
				})
			})
			if badge, _ := model.SettingsTabBadge(vm, "auth"); badge != "" && statusTone == "ok" {
				ui.Text(c, "Another runtime needs sign-in — open Agents to manage it.").FontSize(11.5).TextColor(tok.Faint)
			}

			if auth.Error != "" {
				feedback.Alert(c, auth.Error, feedback.AlertProps{Type: feedback.Error, Variant: feedback.Soft}).FillWidth()
			}
			if auth.Progress != "" {
				feedback.Alert(c, auth.Progress, feedback.AlertProps{Type: feedback.Info, Variant: feedback.Soft}).FillWidth()
			}

			if len(auth.Accounts) > 0 {
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					sectionLabel(c, tok, "ACCOUNTS")
					for _, acc := range auth.Accounts {
						layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
							FillWidth().Padding(10, 12).Row().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
							ui.Column(c).Gap(2).Children(func() {
								ui.Text(c, acc.Label).FontSize(12.5).FontWeight(500).TextColor(tok.FG)
								if acc.Email != "" {
									ui.Text(c, acc.Email).FontSize(11).TextColor(tok.Faint)
								}
							})
							if acc.Active {
								badgePill(c, "Active", "ok")
							}
						})
					}
				})
			}

			ui.Column(c).FillWidth().Gap(8).Children(func() {
				sectionLabel(c, tok, "SIGN-IN METHODS")
				if len(auth.Methods) == 0 {
					ui.Text(c, "No authentication methods advertised by this agent.").FontSize(12).TextColor(tok.Faint)
				}
				for _, m := range auth.Methods {
					m := m
					layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
						FillWidth().Padding(10, 12).Row().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(10).Children(func() {
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							ui.Text(c, m.Name).FontSize(12.5).FontWeight(500).TextColor(tok.FG)
							if m.Description != "" {
								ui.Text(c, m.Description).FontSize(11).TextColor(tok.Faint)
							}
						})
						actionButton(c, tok, "Sign in", "primary", func() {
							if st.ctrl != nil {
								st.ctrl.Authenticate(m.ID)
							}
						})
					})
				}
			})
		})
	}).Fill()
}
