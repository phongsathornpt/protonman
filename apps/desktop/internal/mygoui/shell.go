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

	// Cmd+K opens the command palette (yielding to focused Ghostty terminal clear screen).
	ui.Shortcut(ui.Cmd, ui.KeyK, func() {
		if st.terminalFocused() {
			return
		}
		st.cmdPalette.Open.Update(func(v bool) bool { return !v })
	})
	// Cmd+N starts a new conversation (unless a modal or focused terminal owns it).
	ui.Shortcut(ui.Cmd, ui.KeyN, func() {
		if st.modalOpen.Peek() || st.terminalFocused() {
			return
		}
		st.newSession()
	})
	// Cmd+, opens Settings (standard macOS shortcut).
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() {
		if st.terminalFocused() {
			return
		}
		st.openSettings("general")
	})
	// Cmd+F owns sidebar search.
	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
		if st.modalOpen.Peek() || st.terminalFocused() {
			return
		}
		st.searchOpen.Set(true)
		st.searchFocusPending.Set(true)
		st.sidebarCollapsed.Set(false)
		st.syncNow()
	})
	ui.Shortcut(ui.Cmd, ui.KeyB, func() {
		st.sidebarCollapsed.Update(func(v bool) bool { return !v })
		st.syncNow()
	})
	ui.Shortcut(ui.Cmd, ui.KeyI, func() {
		st.toggleRightBar()
		if st.rightBarOpen.Peek() && st.rightBarTab.Peek() == "terminal" {
			st.termFocusPending.Set(true)
		} else if !st.rightBarOpen.Peek() {
			st.termFocused.Set(false)
		}
	})
	ui.Shortcut(0, ui.KeyF2, func() {
		if st.modalOpen.Peek() || st.terminalFocused() {
			return
		}
		vm := st.vm.Peek()
		if vm.ActiveSession != nil {
			st.renamingSessionID.Set(vm.ActiveSession.ID)
			st.renamingDraft.Set(vm.ActiveSession.Title)
			st.syncNow()
		}
	})
	ui.Shortcut(0, ui.KeyEscape, func() {
		if st.cmdPalette.Open.Peek() {
			st.cmdPalette.Open.Set(false)
			return
		}
		if st.agentPickerOpen.Peek() {
			st.agentPickerOpen.Set(false)
			return
		}
		if st.modelPickerOpen.Peek() {
			st.modelPickerOpen.Set(false)
			st.modelPickerQuery.Set("")
			return
		}
		if st.composerMenu.Peek() != "" {
			st.composerMenu.Set("")
			return
		}
		if st.modalOpen.Peek() {
			if st.modal.Peek() == "settings" && st.settingsTab.Peek() == "agents" && st.agentsSubTab.Peek() == "runtimes" && st.settingsDetailKind.Peek() != "" {
				if st.settingsDirty.Peek() {
					st.settingsPendingNav.Set("__agent-back__")
					st.settingsDirtyBar.Set(true)
					return
				}
				st.confirmDeleteAgent.Set("")
				st.settingsDetailKind.Set("")
				st.settingsDetailID.Set("")
				st.agentInitKey = ""
				st.agentIDFieldErr.Set("")
				st.agentCmdFieldErr.Set("")
				st.syncNow()
				return
			}
			st.closeModal(false)
			return
		}
		if st.confirmDeleteID.Peek() != "" {
			st.confirmDeleteID.Set("")
			st.syncNow()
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
		// Single-tier 3-pane native ui.Split workspace: window drag/chrome lives
		// directly inside the sidebar rail, main topbar, and rightbar header.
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

		renderModals(st)
		renderCommandPalette(st)
	})
}

func (s *appStore) terminalFocused() bool {
	if !s.rightBarOpen.Peek() || s.rightBarTab.Peek() != "terminal" {
		return false
	}
	return s.termFocused.Peek()
}

func renderMainColumn(st *appStore, bar ui.Reader[ui.TitleBar]) {
	ui.Column().
		Style(s.Dynamic(func() s.Attr {
			return s.Of(
				s.Width(s.Fill), s.Height(s.Fill),
				s.MinWidth(minConversationWidth),
				s.Background(st.tokens.Get().Surface),
			)
		})).
		OnFileDragOver(func(over bool) {
			if st.activeView.Peek() != "session" {
				st.composerDragOver.Set(false)
				return
			}
			st.composerDragOver.Set(over)
		}).
		OnFileDrop(func(files []string) {
			st.composerDragOver.Set(false)
			if st.activeView.Peek() != "session" || st.ctrl == nil {
				return
			}
			targetKey := st.activeDraftKey(st.ctrl.Snapshot())
			st.addDraftAttachmentPathsAsync(targetKey, files)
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
