//go:build desktop_mygo

package mygoui

import (
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/display"
	"github.com/lobehub/lobe-mygo/pkg/theme"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func renderTopbar(c *ui.Context, st *appStore, tok CatppuccinTokens, bar ui.TitleBar, usedSidebar, usedRightBar float32) {
	vm := st.vm
	h := max(bar.Height, float32(44))
	left := float32(14)
	if bar.Left > 0 {
		left = max(float32(14), bar.Left+8-usedSidebar)
	}
	right := float32(14)
	if bar.Right > 0 {
		right = max(float32(14), bar.Right+8-usedRightBar)
	}

	ui.Row(c).
		DragWindow().
		FillWidth().
		Height(h).
		Shrink(0).
		Padding(0, right, 0, left).
		AlignItems(ui.Center).
		Justify(ui.SpaceBetween).
		Gap(10).
		Background(tok.Surface).
		BorderWidth(0, 0, 1, 0).
		BorderColor(tok.BorderSubtle).
		Clip().
		Children(func() {
			// Left: optional sidebar expand + title / breadcrumb stack.
			ui.Row(c).AlignItems(ui.Center).Gap(10).Grow(1).MinWidth(0).Clip().Children(func() {
				if !st.sidebarExpanded {
					ghostIconBtn(c, "i-sidebar", "Show sidebar", func() {
						st.sidebarExpanded = true
						st.syncNow()
					})
				}
				ui.Column(c).Gap(1).Grow(1).MinWidth(0).Clip().Children(func() {
					if vm.View == "home" {
						ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
							icon(c, "i-home", 12, tok.Muted)
							ui.Text(c, "Home").FontSize(13).FontWeight(600).TextColor(tok.FG)
						})
						ui.Text(c, vm.Host.Name+" · overview").FillWidth().MinWidth(0).FontSize(10.5).TextColor(tok.Faint).SingleLine().Ellipsis("…")
						return
					}
					title := "New Conversation"
					if vm.ActiveSession != nil {
						title = vm.ActiveSession.Title
					}
					ui.Text(c, title).FillWidth().MinWidth(0).FontSize(13).FontWeight(600).TextColor(tok.FG).SingleLine().Ellipsis("…")
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(5).MinWidth(0).Clip().Children(func() {
						homeLink := ui.Text(c, "Home").
							Label("Go Home").
							FontSize(10.5).
							TextColor(tok.Faint).
							Cursor(ui.CursorPointer).
							Shrink(0)
						if homeLink.Hovered() {
							homeLink.TextColor(tok.FG)
						}
						if homeLink.Clicked() {
							st.goHome()
						}
						ui.Text(c, "·").FontSize(10.5).TextColor(tok.Faint).Shrink(0)
						if vm.ActiveAgent != nil {
							ui.Row(c).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
								icon(c, agentIconID(vm.ActiveAgent.ID), 11, tok.Muted)
								ui.Text(c, vm.ActiveAgent.DisplayName).FontSize(10.5).TextColor(tok.Muted).SingleLine().Ellipsis("…")
							})
						} else {
							ui.Text(c, vm.Host.Name).FontSize(10.5).TextColor(tok.Muted).SingleLine().Ellipsis("…").Shrink(0)
						}
						if vm.ActiveProj != nil {
							ui.Text(c, "·").FontSize(10.5).TextColor(tok.Faint).Shrink(0)
							ui.Text(c, vm.ActiveProj.Name).FontSize(10.5).TextColor(tok.Muted).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
						}
						if vm.ActiveSession != nil && vm.ActiveSession.WorktreeBranch != "" {
							ui.Text(c, "·").FontSize(10.5).TextColor(tok.Faint).Shrink(0)
							ui.Row(c).AlignItems(ui.Center).Gap(3).MinWidth(0).Shrink(1).Clip().Children(func() {
								icon(c, "i-git", 10.5, tok.Primary).Shrink(0)
								ui.Text(c, vm.ActiveSession.WorktreeBranch).FontSize(10.5).TextColor(tok.Primary).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
							})
						}
					})
				})
			})

			// Right: status pill + Settings + right bar toggle.
			ui.Row(c).AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
				renderStatusPill(c, st, vm)
				ghostIconBtn(c, "i-settings", "Settings", func() {
					st.openSettings("general")
				})
				if !st.rightBarOpen {
					ghostIconBtn(c, "i-panel-right", "Toggle workspace pane", func() {
						st.toggleRightBar()
					})
				}
			})
		})
}

func renderStatusPill(c *ui.Context, st *appStore, vm model.ViewModel) {
	label := "Connected"
	var tagCol display.TagColor = display.TagSuccess
	clickable := false
	onClick := func() {}

	if vm.View == "session" && vm.ActiveAgent != nil && !vm.ActiveAgent.IsProtonman {
		switch {
		case vm.SessionBusy:
			label = model.BusyStatusLabel(vm.Status)
			tagCol = display.TagPurple
		case vm.ActiveAgent.State == "auth_required":
			label = "Sign in"
			tagCol = display.TagWarning
			clickable = true
			id := vm.ActiveAgent.ID
			onClick = func() {
				st.openSettings("agents")
				st.settingsDetailKind = "agent"
				st.settingsDetailID = id
			}
		case vm.ActiveAgent.State == "failed":
			label = vm.ActiveAgent.StateLabel
			tagCol = display.TagError
			clickable = true
			id := vm.ActiveAgent.ID
			onClick = func() {
				st.openSettings("agents")
				st.settingsDetailKind = "agent"
				st.settingsDetailID = id
			}
		default:
			label = vm.ActiveAgent.StateLabel
			st := vm.ActiveAgent.State
			if st != "online" && st != "connected" && st != "ready" {
				tagCol = ""
			}
		}
	} else {
		if vm.SessionBusy && vm.View == "session" {
			label = model.BusyStatusLabel(vm.Status)
			tagCol = display.TagPurple
		} else if vm.Auth.State == "unauthenticated" {
			label = "Sign in"
			tagCol = display.TagWarning
			clickable = true
			onClick = func() { st.openSettings("auth") }
		} else if vm.Host.State != "online" {
			label = model.NonEmpty(vm.Host.State, "offline")
			tagCol = ""
		}
	}

	pill := display.Tag(c, label, display.TagProps{
		Variant: display.TagFilled,
		Color:   tagCol,
		Size:    theme.Small,
		Round:   true,
	}).Shrink(0)
	if clickable {
		pill.Role(ui.RoleButton).Label(label).Cursor(ui.CursorPointer)
		if pill.Clicked() {
			onClick()
		}
	}
}
