//go:build desktop_mygo

package mygoui

import (
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func renderSettingsModal(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	vm := st.vm
	tab := st.settingsTab
	if tab == "profiles" {
		tab = "agents"
	}

	ui.Row(c).Fill().Children(func() {
		// Left grouped navigation rail.
		ui.Column(c).
			Width(212).
			Shrink(0).
			FillHeight().
			Padding(14, 8, 10, 8).
			Gap(2).
			Background(tok.SurfaceLowest).
			BorderWidth(0, 1, 0, 0).
			BorderColor(tok.BorderSubtle).
			Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Padding(0, 8, 10, 8).Shrink(0).Children(func() {
					icon(c, "i-settings", 15, tok.Primary)
					ui.Text(c, "Settings").FontSize(14).FontWeight(600).TextColor(tok.FG)
				})

				layout.ScrollArea(c, layout.ScrollAreaProps{}, func() {
					ui.Column(c).FillWidth().Gap(2).Children(func() {
						for _, group := range model.SettingsNavGroups() {
							if group.Label != "" {
								ui.Text(c, group.Label).FontSize(10.5).FontWeight(600).LetterSpacing(0.6).TextColor(tok.Faint).Padding(10, 8, 3, 8)
							}
							for _, tabID := range group.Tabs {
								tabID := tabID
								badge, badgeTone := model.SettingsTabBadge(vm, tabID)
								renderSettingsNavRow(c, tok, model.SettingsTabIcon(tabID), model.SettingsTabLabel(tabID), badge, badgeTone, tab == tabID, func() {
									st.switchSettingsTab(tabID)
								})
							}
						}

						if len(vm.Host.Projects) > 0 {
							ui.Text(c, "PROJECTS").FontSize(10.5).FontWeight(600).LetterSpacing(0.6).TextColor(tok.Faint).Padding(12, 8, 3, 8)
							for _, proj := range vm.Host.Projects {
								proj := proj
								renderSettingsNavRow(c, tok, "i-folder", proj.DisplayName, "", "", false, func() {
									st.openProjectModal(proj.ID)
								})
							}
						}
					})
				}).Grow(1).FillWidth().MinHeight(0)

				// Bottom-pinned About row after divider.
				hDivider(c)
				ui.Box(c).Padding(6, 0, 0, 0).Children(func() {
					badge, badgeTone := model.SettingsTabBadge(vm, "about")
					renderSettingsNavRow(c, tok, model.SettingsTabIcon("about"), model.SettingsTabLabel("about"), badge, badgeTone, tab == "about", func() {
						st.switchSettingsTab("about")
					})
				})
			})

		// Right content column with unified header + dirty guard + body.
		ui.Column(c).Grow(1).FillHeight().MinWidth(0).MinHeight(0).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(12, 18).BorderWidth(0, 0, 1, 0).BorderColor(tok.BorderSubtle).Shrink(0).Gap(12).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(10).Grow(1).MinWidth(0).Children(func() {
					ui.Box(c).Size(30, 30).Radius(radiusSM).Background(tok.SurfaceContainer).Border(1, tok.BorderSubtle).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
						icon(c, model.SettingsTabIcon(tab), 14, tok.Primary)
					})
					ui.Column(c).Gap(1).Grow(1).MinWidth(0).Clip().Children(func() {
						ui.Text(c, model.SettingsTabLabel(tab)).FontSize(14).FontWeight(600).TextColor(tok.FG)
						if desc := model.SettingsTabDesc(tab); desc != "" {
							ui.Text(c, desc).FillWidth().MinWidth(0).FontSize(11.5).TextColor(tok.Faint).SingleLine().Ellipsis("…")
						}
					})
				})
				ui.Row(c).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
					if st.settingsDetailKind == "" {
						kbdCap(c, "Esc")
					}
					ghostIconBtn(c, "i-close", "Close settings", func() { st.closeModal(false) })
				})
			})

			// Unsaved changes guard bar.
			if st.settingsDirtyBar {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(8, 18).Background(tok.WarnContainer).BorderWidth(0, 0, 1, 0).BorderColor(tok.Warn).Shrink(0).Children(func() {
					ui.Text(c, "You have unsaved changes. Discard them?").FontSize(12).FontWeight(500).TextColor(tok.Warn)
					ui.Row(c).Gap(8).Children(func() {
						actionButton(c, tok, "Stay", "default", func() {
							st.settingsDirtyBar = false
							st.settingsPendingNav = ""
						})
						actionButton(c, tok, "Discard", "danger", func() {
							st.discardSettingsAndContinue()
						})
					})
				})
			}

			ui.Box(c).Grow(1).FillWidth().MinWidth(0).MinHeight(0).Children(func() {
				switch tab {
				case "agents":
					renderSettingsAgents(c, st, tok)
				case "auth":
					renderSettingsAuth(c, st, tok)
				case "providers":
					renderSettingsProviders(c, st, tok)
				case "mcp":
					renderSettingsMCP(c, st, tok)
				case "permissions":
					renderSettingsPermissions(c, st, tok)
				case "about":
					renderSettingsAbout(c, st, tok)
				default:
					renderSettingsGeneral(c, st, tok)
				}
			})
		})
	})
}

func renderSettingsNavRow(c *ui.Context, tok CatppuccinTokens, iconID, label, badge, badgeTone string, active bool, onClick func()) {
	bg := ui.Transparent
	fg := tok.Muted
	ic := tok.Muted
	if active {
		bg = tok.PrimaryContainer
		fg = tok.OnPrimaryContainer
		ic = tok.Primary
	}
	row := ui.Row(c).
		Label(label).
		FillWidth().
		Padding(7, 9).
		Gap(8).
		Radius(radiusSM).
		AlignItems(ui.Center).
		Background(bg).
		Cursor(ui.CursorPointer)
	if row.Hovered() && !active {
		row.Background(tok.SurfaceHigh)
	}
	row.Children(func() {
		icon(c, iconID, 13, ic)
		ui.Text(c, label).Grow(1).MinWidth(0).FontSize(12.5).FontWeight(500).TextColor(fg).NoWrap()
		if badge != "" {
			badgePill(c, badge, badgeTone)
		}
	})
	if row.Clicked() && onClick != nil {
		onClick()
	}
}
