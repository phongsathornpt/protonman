//go:build desktop_mygo

package mygoui

import (
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/display"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/theme"
)

func renderHome(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	vm := st.vm
	layout.ScrollArea(c, layout.ScrollAreaProps{}, func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(32, 24).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(760).Gap(24).Children(func() {
				// Hero header
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
						icon(c, "i-agent-protonman", 26, tok.Primary)
						display.Text(c, "Protonman", display.TextProps{
							Heading:  3,
							FontSize: 22,
							Strong:   true,
						})
					})
					display.Text(c, "Autonomous coding agent running locally over ACP.", display.TextProps{
						Type:     display.TextSecondary,
						FontSize: 13,
					})
					ui.Row(c).Gap(8).Padding(4, 0, 0, 0).Children(func() {
						btn := action.Button(c, "New Conversation", action.ButtonProps{
							Variant: action.Primary,
							Size:    theme.Middle,
						})
						if btn.Clicked() {
							st.newSession()
						}
						setBtn := action.Button(c, "Settings", action.ButtonProps{
							Variant: action.Default,
							Size:    theme.Middle,
						})
						if setBtn.Clicked() {
							st.openSettings("general")
						}
					})
				})

				// Recent sessions (bounded by DefaultHomeRecentCap)
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					sectionLabel(c, tok, "RECENT CONVERSATIONS")
					if len(vm.Recent) == 0 {
						layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).FillWidth().Padding(16).Children(func() {
							display.Empty(c, display.EmptyProps{
								Icon:        iconSVG("i-agent-protonman"),
								Title:       "No conversations yet",
								Description: "Start one above to begin.",
							})
						})
					} else {
						for _, entry := range vm.Recent {
							entry := entry
							card := layout.Block(c, layout.BlockProps{
								Variant:   layout.BlockOutlined,
								Clickable: true,
							}).FillWidth().Padding(10, 14).Row().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(10)
							card.Children(func() {
								ui.Row(c).AlignItems(ui.Center).Gap(8).Grow(1).MinWidth(0).Children(func() {
									icon(c, agentIconID(entry.Session.AgentID), 14, tok.Primary)
									ui.Column(c).Gap(1).MinWidth(0).Children(func() {
										ui.Text(c, entry.Session.Title).FontSize(13).FontWeight(500).TextColor(tok.FG).NoWrap()
										if entry.ProjectName != "" {
											ui.Text(c, entry.ProjectName).FontSize(11).TextColor(tok.Faint).NoWrap()
										}
									})
								})
								ui.Row(c).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
									if entry.Session.Running {
										statusDot(c, tok, "working", 7)
									}
									if entry.Session.Time != "" {
										ui.Text(c, entry.Session.Time).FontSize(11).TextColor(tok.Faint)
									}
								})
							})
							if card.Clicked() {
								st.selectSession(entry.Session.AgentID, entry.Session.ID)
							}
						}
					}
				})

				// Projects overview
				if len(vm.Host.Projects) > 0 {
					ui.Column(c).FillWidth().Gap(8).Children(func() {
						sectionLabel(c, tok, "PROJECTS")
						for _, proj := range vm.Host.Projects {
							proj := proj
							card := layout.Block(c, layout.BlockProps{
								Variant: layout.BlockOutlined,
							}).FillWidth().Padding(10, 14).Row().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(10)
							card.Children(func() {
								ui.Row(c).AlignItems(ui.Center).Gap(8).Grow(1).MinWidth(0).Children(func() {
									icon(c, "i-folder", 14, tok.Muted)
									ui.Column(c).Gap(1).MinWidth(0).Children(func() {
										ui.Text(c, proj.DisplayName).FontSize(13).FontWeight(500).TextColor(tok.FG).NoWrap()
										ui.Text(c, proj.Path).FontSize(11).TextColor(tok.Faint).NoWrap()
									})
								})
								actionButton(c, tok, "New Chat", "default", func() {
									st.newSessionInProject(proj.ID, "")
								})
							})
						}
					})
				}
			})
		})
	}).Grow(1).FillWidth().MinHeight(0)
}
