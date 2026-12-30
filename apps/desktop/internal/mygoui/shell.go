//go:build desktop_mygo

package mygoui

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/motion"
)

var sidebarSlide = ui.Animation{Duration: 220 * time.Millisecond, Ease: motion.EaseOut}

func renderShell(c *ui.Context, st *appStore) {
	st.bindFrame(c)
	tok := st.tokens(c)
	bar := c.TitleBar()

	// Drain any queued toasts from background callbacks.
	st.drainToasts(c)

	// Global keyboard shortcuts matching docs/desktop.md.
	c.OnShortcut(ui.Cmd, ui.KeyK, func() {
		// Let embedded Ghostty terminal handle Cmd+K (clear screen) when focused.
		if st.terminalFocused && !st.modalOpen {
			return
		}
		next := !st.searchOpen
		st.searchOpen = next
		if next {
			st.sidebarExpanded = true
			st.searchFocusPending = true
		} else {
			st.searchQuery = ""
			st.searchFocusPending = false
		}
		st.syncNow()
	})
	c.OnShortcut(ui.Cmd, ui.KeyF, func() {
		st.searchOpen = true
		st.sidebarExpanded = true
		st.searchFocusPending = true
		st.syncNow()
	})
	c.OnShortcut(ui.Cmd, ui.KeyB, func() {
		st.sidebarExpanded = !st.sidebarExpanded
		st.syncNow()
	})
	c.OnShortcut(ui.Cmd, ui.KeyI, func() {
		st.toggleRightBar()
		if st.rightBarOpen && st.rightBarTab == "terminal" {
			st.termFocusPending = true
		}
	})
	c.OnShortcut(0, ui.KeyF2, func() {
		if st.modalOpen {
			return
		}
		if st.vm.ActiveSession != nil {
			st.sidebarExpanded = true
			if st.vm.ActiveProj != nil && st.vm.ActiveProj.ID != "" {
				st.mu.Lock()
				st.expandedProjIDs[st.vm.ActiveProj.ID] = true
				st.mu.Unlock()
			}
			st.renamingSessionID = st.vm.ActiveSession.ID
			st.renamingDraft = st.vm.ActiveSession.Title
			st.editingSessionFlag = true
			st.syncNow()
		}
	})
	// Single priority-ordered Escape handler prevents double-firing across modals,
	// terminal confirms, composer suggest, search, and request cards.
	c.OnShortcut(0, ui.KeyEscape, func() {
		if st.modalOpen {
			st.closeModal(false)
			return
		}
		if st.confirmTermAction != "" {
			st.confirmTermAction = ""
			return
		}
		if st.suggestOpen {
			st.suggestOpen = false
			return
		}
		if st.renamingSessionID != "" {
			st.renamingSessionID = ""
			st.syncNow()
			return
		}
		if st.searchOpen && !st.terminalFocused {
			st.searchOpen = false
			st.searchQuery = ""
			st.searchFocusPending = false
			st.syncNow()
			return
		}
		if st.terminalFocused || c.FocusTakesText() {
			return
		}
		if len(st.vm.Permissions) > 0 {
			p := st.vm.Permissions[0]
			for _, opt := range p.Options {
				low := opt.Kind
				if low == "reject_once" || low == "reject_always" {
					if st.ctrl != nil {
						st.ctrl.ResolvePermission(p.RequestID, opt.ID)
					}
					st.syncNow()
					return
				}
			}
			return
		}
		if len(st.vm.Questions) > 0 {
			skipQuestionRequest(st, st.vm.Questions[0].RequestID)
		}
	})

	root := ui.Row(c).
		Fill().
		Background(tok.PageBG).
		TextColor(tok.FG).
		FontSize(13)

	root.Children(func() {
		winW, _ := c.Size()
		usedSidebar := float32(0)
		// Left sidebar: animated width wrapper collapses DraggableSideNav cleanly to 0dp
		// while preserving slide open/close motion.
		if st.sidebarWidth < minSidebarWidth {
			st.sidebarWidth = defaultSidebarWidth
		}
		if st.sidebarWidth > maxSidebarWidth {
			st.sidebarWidth = maxSidebarWidth
		}
		sbTarget := float32(0)
		if st.sidebarExpanded {
			sbTarget = st.sidebarWidth
		}
		sbSlot := ui.Box(c.Key("sidebar-slot")).Shrink(0).FillHeight().Clip().IgnoreInput(!st.sidebarExpanded)
		sbCurrent := sbSlot.AnimateTo("sbw", sbTarget, sidebarSlide)
		sbSlot.Width(sbCurrent)
		usedSidebar = sbCurrent
		if st.sidebarExpanded || sbCurrent > 1 {
			sbSlot.Children(func() {
				layout.DraggableSideNav(c, &st.sidebarWidth, &st.sidebarExpanded, layout.DraggableSideNavProps{
					MinWidth:        minSidebarWidth,
					MaxWidth:        maxSidebarWidth,
					NoExpand:        true,
					NoHandle:        true,
					NoBorder:        false,
					HighlightHandle: true,
					Background:      tok.SurfaceLowest,
					Header: func(_ layout.SideNavState) {
						renderSidebarHeader(c, st, tok, bar)
					},
					Footer: func(_ layout.SideNavState) {
						renderSidebarFooter(c, st, tok)
					},
				}, func(_ layout.SideNavState) {
					renderSidebarBody(c, st, tok)
				}).Width(st.sidebarWidth).FillHeight()
			})
		}

		// Center conversation/home column.
		usedRightBar := float32(0)
		if st.rightBarOpen || st.rightBarWasVisible {
			usedRightBar = st.rightBarUsedWidth
		}
		renderMainColumn(c, st, tok, bar, usedSidebar, usedRightBar)

		// Right inspector / terminal panel stays mounted so lobe-mygo DraggablePanel
		// plays its native 250ms slide animation on Cmd+I / Close.
		effectiveMinRB := minRightBarWidth
		if bar.Right > 0 {
			effectiveMinRB = max(minRightBarWidth, bar.Right+210)
		}
		maxAllowed := maxRightBarWidth
		if winW > 0 {
			fit := winW - usedSidebar - minConversationWidth
			if fit < effectiveMinRB {
				effectiveMinRB = max(minRightBarWidth, fit)
			}
			if fit < minRightBarWidth {
				fit = minRightBarWidth
			}
			if fit < maxAllowed {
				maxAllowed = fit
			}
		}
		if effectiveMinRB > maxAllowed {
			effectiveMinRB = maxAllowed
		}
		if st.rightBarWidth < effectiveMinRB {
			st.rightBarWidth = max(defaultRightBarWidth, effectiveMinRB)
		}
		if st.rightBarWidth > maxAllowed {
			st.rightBarWidth = maxAllowed
		}
		if st.rightBarExpanded && st.rightBarWidth <= defaultRightBarWidth+60 {
			st.rightBarExpanded = false
		}
		wasOpen := st.rightBarOpen
		panel := layout.DraggablePanel(c.Key("rightbar-panel"), &st.rightBarWidth, &st.rightBarOpen, layout.DraggablePanelProps{
			Placement:         layout.Right,
			MinSize:           effectiveMinRB,
			MaxSize:           maxAllowed,
			CollapseThreshold: 180,
			NoToggle:          true,
			NoBorder:          true,
		}, func() {
			if st.rightBarOpen || st.rightBarWasVisible {
				renderRightBar(c, st, tok, bar, usedSidebar)
			}
		}).FillHeight().IgnoreInput(!st.rightBarOpen)
		st.rightBarUsedWidth = panel.Bounds().W
		st.rightBarWasVisible = st.rightBarUsedWidth > 1
		if wasOpen && !st.rightBarOpen {
			st.recordRightBarClosed()
		}
		if !st.rightBarOpen {
			st.terminalFocused = false
		}
	})

	// Modals & toast host rendered at root level.
	renderModals(c, st, tok)
	feedback.ToastHost(c, feedback.ToastHostProps{})
}

func renderMainColumn(c *ui.Context, st *appStore, tok CatppuccinTokens, bar ui.TitleBar, usedSidebar, usedRightBar float32) {
	bg := tok.Surface
	if st.composerDragOver {
		bg = tok.PrimaryContainer
	}
	col := ui.Column(c).
		Grow(1).
		MinWidth(minConversationWidth).
		FillHeight().
		Background(bg)

	if col.FileDragOver() {
		st.composerDragOver = true
	} else if st.composerDragOver {
		st.composerDragOver = false
	}
	if files := col.DroppedFiles(); len(files) > 0 {
		st.composerDragOver = false
		st.addDraftAttachmentPaths(files)
	}

	col.Children(func() {
		renderTopbar(c, st, tok, bar, usedSidebar, usedRightBar)

		if st.activeView == "home" {
			renderHome(c, st, tok)
		} else {
			ui.Column(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
				renderTimeline(c, st, tok)
				renderLiveSubagentsDock(c, st, tok)
				renderRequests(c, st, tok)
				renderComposer(c, st, tok)
			})
		}
	})
}
