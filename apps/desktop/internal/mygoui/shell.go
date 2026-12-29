//go:build desktop_mygo

package mygoui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func renderShell(st *appStore) {
	c := ui.Current()
	st.bindContext(c)
	bar := c.TitleBar()

	// Global keyboard shortcuts matching docs/desktop.md
	ui.Shortcut(ui.Cmd, ui.KeyK, func() {
		next := !st.searchOpen.Peek()
		st.searchOpen.Set(next)
		if next {
			st.sidebarCollapsed.Set(false)
		} else {
			st.searchQuery.Set("")
		}
		st.syncNow()
	})
	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
		st.searchOpen.Set(true)
		st.sidebarCollapsed.Set(false)
		st.syncNow()
	})
	ui.Shortcut(ui.Cmd, ui.KeyB, func() {
		st.sidebarCollapsed.Update(func(v bool) bool { return !v })
		st.syncNow()
	})
	ui.Shortcut(ui.Cmd, ui.KeyI, func() {
		st.toggleRightBar()
	})
	ui.Shortcut(0, ui.KeyF2, func() {
		vm := st.vm.Peek()
		if vm.ActiveSession != nil {
			st.renamingSessionID.Set(vm.ActiveSession.ID)
			st.renamingDraft.Set(vm.ActiveSession.Title)
			st.syncNow()
		}
	})
	ui.Shortcut(0, ui.KeyEscape, func() {
		if st.modalOpen.Peek() {
			st.closeModal(false)
			return
		}
		if st.confirmTermAction.Peek() != "" {
			st.confirmTermAction.Set("")
			return
		}
		if st.suggestOpen.Peek() {
			st.suggestOpen.Set(false)
			return
		}
		if st.searchOpen.Peek() {
			st.searchOpen.Set(false)
			st.searchQuery.Set("")
			st.syncNow()
		}
	})

	ui.Column().Style(s.Dynamic(func() s.Attr {
		tok := st.tokens.Get()
		return s.Of(
			s.Width(s.Fill), s.Height(s.Fill),
			s.Background(tok.PageBG),
			s.TextColor(tok.FG),
			s.FontSize(13),
		)
	})).Children(func() {
		// Single-tier 3-pane split workspace: window drag/chrome lives directly
		// inside the sidebar rail, main topbar, and rightbar header (44dp total).
		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Split(st.sidebarWidth, func() {
				renderSidebar(st, bar)
			}, func() {
				ui.Split(st.rightBarWidth, func() {
					renderMainColumn(st, bar)
				}, func() {
					renderRightBar(st, bar)
				}).
					Second().
					Limits(ui.SplitLimits{FirstMin: minConversationWidth, SecondMin: minRightBarWidth, SecondMax: maxRightBarWidth}).
					Collapsed(func() bool { return !st.rightBarOpen.Get() }).
					Reset(defaultRightBarWidth).
					Style(styleFull)
			}).
				Limits(ui.SplitLimits{FirstMin: minSidebarWidth, FirstMax: maxSidebarWidth}).
				Collapsed(st.sidebarCollapsed).
				Reset(defaultSidebarWidth).
				Style(styleFull)
		})

		// Modals & overlays
		renderModals(st)
	})
}

func renderMainColumn(st *appStore, bar ui.Reader[ui.TitleBar]) {
	ui.Column().
		Style(s.Dynamic(func() s.Attr {
			tok := st.tokens.Get()
			bg := tok.Surface
			if st.composerDragOver.Get() {
				bg = tok.PrimaryContainer
			}
			return s.Of(
				s.Width(s.Fill), s.Height(s.Fill),
				s.MinWidth(minConversationWidth),
				s.Background(bg),
			)
		})).
		OnFileDragOver(func(over bool) {
			st.composerDragOver.Set(over)
		}).
		OnFileDrop(func(files []string) {
			st.composerDragOver.Set(false)
			st.addDraftAttachmentPaths(files)
		}).
		Children(func() {
			renderTopbar(st, bar)

			ui.Show(func() bool { return st.activeView.Get() == "home" }, func() {
				renderHome(st)
			}, func() {
				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
					renderTimeline(st)
					renderLiveSubagentsDock(st)
					renderRequests(st)
					renderComposer(st)
				})
			})
		})
}
