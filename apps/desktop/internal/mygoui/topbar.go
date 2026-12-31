//go:build desktop_mygo

package mygoui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func renderTopbar(st *appStore, bar ui.Reader[ui.TitleBar]) {
	ui.Row().
		DragWindow().
		Style(s.Dynamic(func() s.Attr {
			b := bar.Get()
			tok := st.tokens.Get()
			h := max(b.Height, float32(44))
			left := float32(14)
			if st.sidebarCollapsed.Get() && b.Left > 0 {
				left = b.Left + 10
			}
			right := float32(14)
			if !st.rightBarOpen.Get() && b.Right > 0 {
				right = b.Right + 10
			}
			return s.Of(
				s.Width(s.Fill), s.Height(h), s.NoShrink(true),
				s.Padding(0, right, 0, left),
				s.Align(s.Center), s.Justify(s.SpaceBetween),
				s.Gap(10),
				s.Background(tok.Surface),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(tok.BorderSubtle),
			)
		})).
		Children(func() {
			ui.Dynamic(func() {
				vm := st.vm.Get()
				tok := st.tokens.Get()

				// Left: optional sidebar expand + title / breadcrumb stack
				ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(0)).Children(func() {
					if vm.SidebarCollapsed {
						ghostIconBtn(st, "i-sidebar", "Show sidebar", func() {
							st.sidebarCollapsed.Set(false)
							st.syncNow()
						})
					}
					ui.Column().Style(s.Gap(1), s.MinWidth(0), s.Grow(1)).Children(func() {
						if vm.View == "home" {
							ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
								icon("i-home", 12, tok.Muted)
								ui.Text("Home").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(tok.FG))
							})
							ui.Text(vm.Host.Name+" · overview").Style(s.FontSize(11), s.TextColor(tok.Faint), styleTruncate)
							return
						}
						title := "New Conversation"
						if vm.ActiveSession != nil {
							title = vm.ActiveSession.Title
						}
						ui.Text(title).Tooltip(title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(tok.FG), styleTruncate)
						ui.Row().Style(s.Align(s.Center), s.Gap(5), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
							ui.Text("Home").
								Label("Go Home").
								Role(ui.RoleButton).
								Style(s.FontSize(11), s.TextColor(tok.Faint), s.NoShrink(true), s.Cursor(s.CursorPointer), s.Hover(s.TextColor(tok.FG))).
								OnClick(func() { st.goHome() })
							ui.Text("·").Style(s.FontSize(11), s.TextColor(tok.Faint), s.NoShrink(true))
							if vm.ActiveAgent != nil {
								ui.Row().Style(s.Align(s.Center), s.Gap(4), s.NoShrink(true)).Children(func() {
									icon(agentIconID(vm.ActiveAgent.ID), 11, tok.Muted)
									ui.Text(vm.ActiveAgent.DisplayName).Style(s.FontSize(11), s.TextColor(tok.Muted), styleTruncate)
								})
							} else {
								ui.Text(vm.Host.Name).Style(s.FontSize(11), s.TextColor(tok.Muted), styleTruncate, s.NoShrink(true))
							}
							if vm.ActiveProj != nil {
								ui.Text("·").Style(s.FontSize(11), s.TextColor(tok.Faint), s.NoShrink(true))
								ui.Text(vm.ActiveProj.Name).Tooltip(vm.ActiveProj.Name).Style(s.FontSize(11), s.TextColor(tok.Muted), styleTruncate, s.MinWidth(0), s.Shrink(1))
							}
							if vm.ActiveSession != nil && vm.ActiveSession.WorktreeBranch != "" {
								ui.Text("·").Style(s.FontSize(11), s.TextColor(tok.Faint), s.NoShrink(true))
								ui.Row().Style(s.Align(s.Center), s.Gap(3), s.MinWidth(0), s.Shrink(1), s.Overflow(s.Clip)).Children(func() {
									icon("i-git", 11, tok.Primary)
									ui.Text(vm.ActiveSession.WorktreeBranch).Tooltip(vm.ActiveSession.WorktreeBranch).Style(s.FontSize(11), s.TextColor(tok.Primary), styleTruncate, s.MinWidth(0), s.Shrink(1))
								})
							}
						})
					})
				})

				// Right: status pill + Settings + right bar toggle (hidden when rightbar is open)
				ui.Row().Style(s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
					renderStatusPill(st, tok, vm)
					ghostIconBtn(st, "i-settings", "Settings", func() {
						st.openSettings("general")
					})
					if !st.rightBarOpen.Get() {
						ghostIconBtn(st, "i-panel-right", "Toggle workspace pane", func() {
							st.toggleRightBar()
						})
					}
				})
			})
		})
}

func renderStatusPill(st *appStore, tok CatppuccinTokens, vm model.ViewModel) {
	label := "Connected"
	dotState := vm.Host.State
	bg := tok.SuccessContainer
	fg := tok.Success
	clickable := false
	onClick := func() {}

	if vm.View == "session" && vm.ActiveAgent != nil && !vm.ActiveAgent.IsProtonman {
		switch {
		case vm.SessionBusy:
			label = model.BusyStatusLabel(vm.Status)
			dotState = "working"
			bg = tok.PrimaryContainer
			fg = tok.OnPrimaryContainer
		case vm.ActiveAgent.State == "auth_required":
			label = "Sign in"
			dotState = "warn"
			bg = tok.WarnContainer
			fg = tok.Warn
			clickable = true
			id := vm.ActiveAgent.ID
			onClick = func() {
				st.openAgentDetail(id)
			}
		case vm.ActiveAgent.State == "failed":
			label = vm.ActiveAgent.StateLabel
			dotState = "error"
			bg = tok.DangerContainer
			fg = tok.Danger
			clickable = true
			id := vm.ActiveAgent.ID
			onClick = func() {
				st.openAgentDetail(id)
			}
		default:
			label = vm.ActiveAgent.StateLabel
			dotState = vm.ActiveAgent.State
			if dotState != "online" && dotState != "connected" && dotState != "ready" {
				bg = tok.SurfaceContainer
				fg = tok.Muted
			}
		}
	} else {
		if vm.SessionBusy && vm.View == "session" {
			label = model.BusyStatusLabel(vm.Status)
			dotState = "working"
			bg = tok.PrimaryContainer
			fg = tok.OnPrimaryContainer
		} else if vm.Auth.State == "unauthenticated" {
			label = "Sign in"
			dotState = "warn"
			bg = tok.WarnContainer
			fg = tok.Warn
			clickable = true
			onClick = func() { st.openSettings("auth") }
		} else if vm.Host.State != "online" {
			label = model.NonEmpty(vm.Host.State, "offline")
			bg = tok.SurfaceContainer
			fg = tok.Muted
		}
	}

	pill := ui.Row().
		Style(s.Of(
			s.Padding(3, 9),
			s.Radius(99),
			s.Background(bg),
			s.BorderWidth(1),
			s.BorderColor(tok.BorderSubtle),
			s.Align(s.Center),
			s.Gap(6),
			s.NoShrink(true),
		))
	if clickable {
		pill.Role(ui.RoleButton).Label(label).Style(s.Cursor(s.CursorPointer)).OnClick(onClick)
	}
	pill.Children(func() {
		statusDot(st, dotState, 7)
		ui.Text(label).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(fg), s.NoWrap(true))
	})
}
