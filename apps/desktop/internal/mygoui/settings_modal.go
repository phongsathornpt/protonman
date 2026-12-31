//go:build desktop_mygo

package mygoui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func renderSettingsModal(st *appStore) {
	tok := st.tokens.Get()
	vm := st.vm.Get()
	tab := st.settingsTab.Get()
	if tab == "profiles" {
		tab = "agents"
	}

	ui.Row().Style(styleFull).Children(func() {
		// Left grouped navigation rail matching Wails SettingsModalNav
		ui.Column().Style(
			s.Width(212),
			s.NoShrink(true),
			s.Height(s.Fill),
			s.Padding(14, 8, 10, 8),
			s.Gap(2),
			s.Background(tok.SurfaceLowest),
			s.BorderWidth(0, 1, 0, 0),
			s.BorderColor(tok.BorderSubtle),
		).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Padding(0, 8, 10, 8), s.NoShrink(true)).Children(func() {
				icon("i-settings", 15, tok.Primary)
				ui.Text("Settings").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(tok.FG))
			})

			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
					for _, group := range model.SettingsNavGroups() {
						if group.Label != "" {
							ui.Text(strings.ToUpper(group.Label)).Style(s.FontSize(10.5), s.FontWeight(s.Semibold), s.LetterSpacing(0.6), s.TextColor(tok.Faint), s.Padding(10, 8, 3, 8))
						}
						for _, tabID := range group.Tabs {
							tabID := tabID
							badge, badgeTone := model.SettingsTabBadge(vm, tabID)
							renderSettingsNavRow(st, tok, tabID, model.SettingsTabIcon(tabID), model.SettingsTabLabel(tabID), badge, badgeTone, tab == tabID, func() {
								st.switchSettingsTab(tabID)
							})
						}
					}

					if len(vm.Host.Projects) > 0 {
						ui.Text("PROJECTS").Style(s.FontSize(10.5), s.FontWeight(s.Semibold), s.LetterSpacing(0.6), s.TextColor(tok.Faint), s.Padding(12, 8, 3, 8))
						for _, proj := range vm.Host.Projects {
							proj := proj
							renderSettingsNavRow(st, tok, "proj-"+proj.ID, "i-folder", proj.DisplayName, "", "", false, func() {
								st.openProjectModal(proj.ID)
							})
						}
					}
				})
			})

			// Bottom-pinned About row after divider
			hDivider(st)
			ui.Box().Style(s.PaddingTop(6)).Children(func() {
				badge, badgeTone := model.SettingsTabBadge(vm, "about")
				renderSettingsNavRow(st, tok, "about", model.SettingsTabIcon("about"), model.SettingsTabLabel("about"), badge, badgeTone, tab == "about", func() {
					st.switchSettingsTab("about")
				})
			})
		})

		// Right content column with unified header + dirty guard + body
		ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0)).Children(func() {
			// Unified pane header with icon, title, description, Esc cap, close button
			ui.Row().Style(styleRowBetween, s.Padding(12, 18), s.BorderWidth(0, 0, 1, 0), s.BorderColor(tok.BorderSubtle), s.NoShrink(true), s.Gap(12)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Box().Style(s.Width(30), s.Height(30), s.Radius(radiusSM), s.Background(tok.SurfaceContainer), s.BorderWidth(1), s.BorderColor(tok.BorderSubtle), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
						icon(model.SettingsTabIcon(tab), 14, tok.Primary)
					})
					ui.Column().Style(s.Gap(1), s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
						ui.Text(model.SettingsTabLabel(tab)).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(tok.FG))
						if desc := model.SettingsTabDesc(tab); desc != "" {
							ui.Text(desc).Style(s.Width(s.Fill), s.FontSize(11.5), s.TextColor(tok.Faint), styleTruncate)
						}
					})
				})
				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
					kbdCap(st, "Esc").Label("Press Escape to close")
					ghostIconBtn(st, "i-close", "Close settings", func() { st.closeModal(false) })
				})
			})

			// Unsaved changes guard bar
			ui.Show(st.settingsDirtyBar, func() {
				ui.Row().Style(styleRowBetween, s.Padding(8, 18), s.Background(tok.WarnContainer), s.BorderWidth(0, 0, 1, 0), s.BorderColor(tok.Warn), s.NoShrink(true)).Children(func() {
					ui.Text("You have unsaved changes. Discard them?").Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tok.Warn))
					ui.Row().Style(s.Gap(8)).Children(func() {
						actionButton(st, "Stay", "default", func() {
							st.settingsDirtyBar.Set(false)
							st.settingsPendingNav.Set("")
						})
						actionButton(st, "Discard", "danger", func() {
							st.discardSettingsAndContinue()
						})
					})
				})
			})

			ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0)).Children(func() {
				switch tab {
				case "agents":
					renderSettingsAgents(st)
				case "auth":
					renderSettingsAuth(st)
				case "providers":
					renderSettingsProviders(st)
				case "mcp":
					renderSettingsMCP(st)
				case "permissions":
					renderSettingsPermissions(st)
				case "about":
					renderSettingsAbout(st)
				default:
					renderSettingsGeneral(st)
				}
			})
		})
	})
}

func renderSettingsNavRow(st *appStore, tok CatppuccinTokens, id, iconID, label, badge, badgeTone string, active bool, onClick func()) {
	bg := s.Transparent
	fg := tok.Muted
	ic := tok.Muted
	if active {
		bg = tok.PrimaryContainer
		fg = tok.OnPrimaryContainer
		ic = tok.Primary
	}
	ui.Row().
		Label(label).
		Role(ui.RoleButton).
		Style(
			s.Width(s.Fill),
			s.Padding(7, 9),
			s.Gap(8),
			s.Radius(radiusSM),
			s.Align(s.Center),
			s.Background(bg),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(tok.SurfaceHigh)),
		).
		OnClick(onClick).
		Children(func() {
			icon(iconID, 13, ic)
			ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
				ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(fg), styleTruncate)
			})
			if badge != "" {
				badgePill(st, badge, badgeTone)
			}
		})
}
