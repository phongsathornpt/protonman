//go:build desktop_mygo

package mygoui

import (
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/display"
	"github.com/lobehub/lobe-mygo/pkg/theme"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func renderTopbar(c *ui.Context, st *appStore, tok CatppuccinTokens, bar ui.TitleBar) {
	vm := st.vm
	h := max(bar.Height, float32(44))
	left := float32(14)
	if !st.sidebarExpanded && bar.Left > 0 {
		left = bar.Left + 10
	}
	right := float32(14)
	if !st.rightBarOpen && bar.Right > 0 {
		right = bar.Right + 10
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
		Children(func() {
			// Left: optional sidebar expand + title / breadcrumb stack.
			ui.Row(c).AlignItems(ui.Center).Gap(10).Grow(1).MinWidth(0).Children(func() {
				if !st.sidebarExpanded {
					ghostIconBtn(c, "i-sidebar", "Show sidebar", func() {
						st.sidebarExpanded = true
						st.syncNow()
					})
				}
				ui.Column(c).Gap(1).MinWidth(0).Children(func() {
					if vm.View == "home" {
						ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
							icon(c, "i-home", 12, tok.Muted)
							ui.Text(c, "Home").FontSize(13).FontWeight(600).TextColor(tok.FG)
						})
						ui.Text(c, vm.Host.Name+" · overview").FontSize(10.5).TextColor(tok.Faint).NoWrap()
						return
					}
					title := "New Conversation"
					if vm.ActiveSession != nil {
						title = vm.ActiveSession.Title
					}
					ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(tok.FG).NoWrap()
					ui.Row(c).AlignItems(ui.Center).Gap(5).MinWidth(0).Children(func() {
						homeLink := ui.Text(c, "Home").
							Label("Go Home").
							FontSize(10.5).
							TextColor(tok.Faint).
							Cursor(ui.CursorPointer)
						if homeLink.Hovered() {
							homeLink.TextColor(tok.FG)
						}
						if homeLink.Clicked() {
							st.goHome()
						}
						ui.Text(c, "·").FontSize(10.5).TextColor(tok.Faint)
						if vm.ActiveAgent != nil {
							ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
								icon(c, agentIconID(vm.ActiveAgent.ID), 11, tok.Muted)
								ui.Text(c, vm.ActiveAgent.DisplayName).FontSize(10.5).TextColor(tok.Muted).NoWrap()
							})
						} else {
							ui.Text(c, vm.Host.Name).FontSize(10.5).TextColor(tok.Muted).NoWrap()
						}
						if vm.ActiveProj != nil {
							ui.Text(c, "·").FontSize(10.5).TextColor(tok.Faint)
							ui.Text(c, vm.ActiveProj.Name).FontSize(10.5).TextColor(tok.Muted).NoWrap()
						}
						if vm.ActiveSession != nil && vm.ActiveSession.WorktreeBranch != "" {
							ui.Text(c, "·").FontSize(10.5).TextColor(tok.Faint)
							ui.Row(c).AlignItems(ui.Center).Gap(3).Children(func() {
								icon(c, "i-git", 10.5, tok.Primary)
								ui.Text(c, vm.ActiveSession.WorktreeBranch).FontSize(10.5).TextColor(tok.Primary).NoWrap()
							})
						}
					})
				})
			})

			// Right: status pill + Settings + right bar toggle.
			ui.Row(c).AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
				renderStatusPill(c, st, tok, vm)
				ghostIconBtn(c, "i-settings", "Settings", func() {
					st.openSettings("general")
				})
				ghostIconBtn(c, "i-panel-right", "Toggle workspace pane", func() {
					st.toggleRightBar()
				})
			})
		})
}

func renderStatusPill(c *ui.Context, st *appStore, tok CatppuccinTokens, vm model.ViewModel) {
	label := "Connected"
	dotState := vm.Host.State
	var tagCol display.TagColor = display.TagSuccess
	clickable := false
	onClick := func() {}

	if vm.View == "session" && vm.ActiveAgent != nil && !vm.ActiveAgent.IsProtonman {
		switch {
		case vm.SessionBusy:
			label = model.BusyStatusLabel(vm.Status)
			dotState = "working"
			tagCol = display.TagPurple
		case vm.ActiveAgent.State == "auth_required":
			label = "Sign in"
			dotState = "warn"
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
			dotState = "error"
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
			dotState = vm.ActiveAgent.State
			if dotState != "online" && dotState != "connected" && dotState != "ready" {
				tagCol = ""
			}
		}
	} else {
		if vm.SessionBusy && vm.View == "session" {
			label = model.BusyStatusLabel(vm.Status)
			dotState = "working"
			tagCol = display.TagPurple
		} else if vm.Auth.State == "unauthenticated" {
			label = "Sign in"
			dotState = "warn"
			tagCol = display.TagWarning
			clickable = true
			onClick = func() { st.openSettings("auth") }
		} else if vm.Host.State != "online" {
			label = model.NonEmpty(vm.Host.State, "offline")
			tagCol = ""
		}
	}

	_ = dotState
	pill := display.Tag(c, label, display.TagProps{
		Variant: display.TagFilled,
		Color:   tagCol,
		Size:    theme.Middle,
		Round:   true,
	}).Shrink(0)
	if clickable {
		pill.Cursor(ui.CursorPointer)
		if pill.Clicked() {
			onClick()
		}
	}
}
