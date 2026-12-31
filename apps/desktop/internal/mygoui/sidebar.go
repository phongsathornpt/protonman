//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func renderSidebar(st *appStore, bar ui.Reader[ui.TitleBar]) {
	// Outer ui.Split owns the vertical divider seam; do not draw a duplicate right border.
	ui.Column().Style(s.Dynamic(func() s.Attr {
		return s.Of(
			s.Width(s.Fill), s.Height(s.Fill),
			s.Background(st.tokens.Get().SurfaceLowest),
		)
	})).Children(func() {
		// Integrated 44dp sidebar rail chrome (macOS traffic-light clearance + drag region)
		ui.Row().
			DragWindow().
			Style(s.Dynamic(func() s.Attr {
				b := bar.Get()
				tok := st.tokens.Get()
				h := max(b.Height, float32(44))
				left := float32(10)
				if b.Left > 0 {
					left = b.Left + 8
				}
				return s.Of(
					s.Width(s.Fill), s.Height(h), s.NoShrink(true),
					s.Padding(0, 10, 0, left),
					s.Align(s.Center), s.Justify(s.SpaceBetween),
					s.Gap(6),
					s.BorderWidth(0, 0, 1, 0),
					s.BorderColor(tok.BorderSubtle),
				)
			})).
			Children(func() {
				ghostIconBtn(st, "i-sidebar", "Collapse sidebar", func() {
					st.sidebarCollapsed.Set(true)
					st.syncNow()
				})
				ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
					ghostIconBtn(st, "i-search", "Search sessions", func() {
						next := !st.searchOpen.Peek()
						st.searchOpen.Set(next)
						if next {
							st.searchFocusPending.Set(true)
						} else {
							st.searchQuery.Set("")
						}
						st.syncNow()
					})
				})
			})

		// Top actions: New Conversation + Home side-by-side
		ui.Row().Style(s.Width(s.Fill), s.Padding(10, 10, 8, 10), s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Dynamic(func() {
				vm := st.vm.Get()
				tok := st.tokens.Get()
				newLabel := "New Conversation"
				if vm.CreatingSession {
					newLabel = "Creating…"
				}
				ui.Row().
					Label("New Conversation").
					Role(ui.RoleButton).
					Style(s.Of(
						s.Grow(1), s.MinWidth(0),
						s.Height(32),
						s.Padding(0, 10),
						s.Gap(6),
						s.Radius(radiusSM),
						s.Align(s.Center),
						s.Background(tok.SurfaceContainer),
						s.BorderWidth(1),
						s.BorderColor(tok.OutlineVar),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(tok.SurfaceHigh)),
					)).
					OnClick(func() {
						if !vm.CreatingSession {
							st.newSession()
						}
					}).
					Children(func() {
						if vm.CreatingSession {
							spinner(spinnerMD)
						} else {
							icon("i-plus", 13, tok.FG)
						}
						ui.Text(newLabel).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tok.FG), styleTruncate)
					})

				homeBG := tok.SurfaceContainer
				homeBorder := tok.OutlineVar
				homeIC := tok.Muted
				if vm.View == "home" {
					homeBG = tok.PrimaryContainer
					homeBorder = tok.Primary
					homeIC = tok.Primary
				}
				ui.Row().
					Label("Home").
					Role(ui.RoleButton).
					Tooltip("Home").
					Style(s.Of(
						s.Width(32), s.Height(32), s.NoShrink(true),
						s.Align(s.Center), s.Justify(s.Center),
						s.Radius(radiusSM),
						s.Background(homeBG),
						s.BorderWidth(1),
						s.BorderColor(homeBorder),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(tok.SurfaceHigh)),
					)).
					OnClick(func() { st.goHome() }).
					Children(func() {
						icon("i-home", 14, homeIC)
					})
			})
		})

		// Inline search box + status & multi-agent filter pills
		ui.Show(st.searchOpen, func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, 10, 8, 10), s.Gap(6), s.NoShrink(true)).Children(func() {
				inp := ui.SearchField(st.searchQuery).
					Placeholder("Search conversations…").
					Label("Search sessions").
					OnChange(func() { st.syncNow() }).
					Style(s.Width(s.Fill), s.FontSize(12))
				if st.searchFocusPending.Peek() {
					st.searchFocusPending.Set(false)
					inp.Focus()
				}
				ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
					ui.Dynamic(func() {
						mode := st.filterMode.Get()
						for _, opt := range []struct{ id, label string }{
							{"all", "All"},
							{"pinned", "Pinned"},
							{"running", "Running"},
						} {
							opt := opt
							pillButton(st, opt.label, mode == opt.id, func() {
								st.filterMode.Set(opt.id)
								if st.ctrl != nil {
									st.ctrl.SetFilterMode(opt.id)
								}
								st.syncNow()
							})
						}
					})
				})
				ui.Dynamic(func() {
					vm := st.vm.Get()
					enabled := model.EnabledAgents(vm.Agents)
					curAgent := st.agentFilter.Get()
					curInEnabled := curAgent == ""
					for _, ag := range enabled {
						if ag.ID == curAgent {
							curInEnabled = true
							break
						}
					}
					// Keep filter bar visible whenever an agent filter is stuck active (even if disabled later).
					if len(enabled) <= 1 && curAgent == "" {
						return
					}
					ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Wrap(true)).Children(func() {
						pillButton(st, "All agents", curAgent == "", func() {
							st.agentFilter.Set("")
							st.syncNow()
						})
						for _, ag := range enabled {
							ag := ag
							pillButton(st, ag.DisplayName, curAgent == ag.ID, func() {
								st.agentFilter.Set(ag.ID)
								st.syncNow()
							})
						}
						if curAgent != "" && !curInEnabled {
							label := curAgent
							if found := model.FindAgent(vm.Agents, curAgent); found != nil {
								label = found.DisplayName
							}
							pillButton(st, "Clear: "+label, true, func() {
								st.agentFilter.Set("")
								st.syncNow()
							})
						}
					})
				})
			})
		})

		hDivider(st)

		// Scrollable projects + pinned + sessions tree
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(8, 8, 12, 8), s.Gap(10)).Children(func() {
				ui.Dynamic(func() {
					vm := st.vm.Get()
					tok := st.tokens.Get()
					query := strings.TrimSpace(st.searchQuery.Get())
					filter := st.filterMode.Get()
					agentFilter := st.agentFilter.Get()
					pinnedOpen := !st.pinnedCollapsed.Get()
					projectsOpen := !st.projectsCollapsed.Get()
					renamingID := st.renamingSessionID.Get()
					confirmDelID := st.confirmDeleteID.Get()

					activeID := ""
					if vm.ActiveSession != nil {
						activeID = vm.ActiveSession.ID
					}

					if query != "" || filter != "all" || agentFilter != "" {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
							sectionLabel(st, fmt.Sprintf("RESULTS %d", len(vm.SearchMatches)))
							if agentFilter != "" && !st.searchOpen.Get() {
								label := agentFilter
								if found := model.FindAgent(vm.Agents, agentFilter); found != nil {
									label = found.DisplayName
								}
								pillButton(st, "Clear: "+label, true, func() {
									st.agentFilter.Set("")
									st.syncNow()
								})
							}
						})
						if len(vm.SearchMatches) == 0 {
							ui.Text("No matching conversations").Style(s.FontSize(12), s.TextColor(tok.Faint), s.Padding(4, 8))
							return
						}
						for _, entry := range vm.SearchMatches {
							renderSessionEntryRow(st, tok, entry.Session, entry.ProjectName, activeID, renamingID, confirmDelID)
						}
						return
					}

					pinnedSet := make(map[string]bool, len(vm.PinnedSessions))
					if len(vm.PinnedSessions) > 0 {
						for _, entry := range vm.PinnedSessions {
							pinnedSet[entry.Session.ID] = true
						}
						collapsibleHeader(st, tok, "PINNED", len(vm.PinnedSessions), pinnedOpen, func() {
							st.pinnedCollapsed.Update(func(v bool) bool { return !v })
							st.syncNow()
						})
						if pinnedOpen {
							for _, entry := range vm.PinnedSessions {
								renderSessionEntryRow(st, tok, entry.Session, entry.ProjectName, activeID, renamingID, confirmDelID)
							}
						}
					}

					collapsibleHeader(st, tok, "PROJECTS", len(vm.Host.Projects), projectsOpen, func() {
						st.projectsCollapsed.Update(func(v bool) bool { return !v })
						st.syncNow()
					})
					if projectsOpen {
						if len(vm.Host.Projects) == 0 {
							ui.Text("No projects yet").Style(s.FontSize(12), s.TextColor(tok.Faint), s.Padding(4, 8))
						}
						for _, proj := range vm.Host.Projects {
							renderProjectTreeItem(st, tok, proj, activeID, pinnedSet, renamingID, confirmDelID)
						}
					}
				})
			})
		})

		hDivider(st)

		// Settings footer with update indicator badge
		ui.Row().Style(s.Width(s.Fill), s.Padding(8, 10), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(6), s.NoShrink(true)).Children(func() {
			ui.Row().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				sidebarNavButton(st, "i-settings", "Settings", func() bool { return false }, func() {
					st.openSettings("general")
				})
			})
			ui.Dynamic(func() {
				vm := st.vm.Get()
				if vm.Updates.HasBadge {
					badgePill(st, "Update", "accent")
				}
			})
		})
	})
}

func sidebarNavButton(st *appStore, iconID, label string, activeFn func() bool, onClick func()) {
	row := ui.Row().
		Label(label).
		Role(ui.RoleButton).
		Style(s.Dynamic(func() s.Attr {
			tok := st.tokens.Get()
			bg := s.Transparent
			fg := tok.Muted
			if activeFn() {
				bg = tok.PrimaryContainer
				fg = tok.OnPrimaryContainer
			}
			return s.Of(
				s.Width(s.Fill),
				s.Padding(6, 8),
				s.Gap(8),
				s.Radius(radiusSM),
				s.Align(s.Center),
				s.Background(bg),
				s.TextColor(fg),
				s.FontSize(12.5),
				s.FontWeight(s.Medium),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(tok.SurfaceHigh)),
			)
		})).
		OnClick(onClick)
	row.Children(func() {
		ui.Dynamic(func() {
			tok := st.tokens.Get()
			c := tok.Muted
			if activeFn() {
				c = tok.Primary
			}
			icon(iconID, 14, c)
		})
		ui.Text(label).Style(styleTruncate, s.Grow(1))
	})
}

func collapsibleHeader(st *appStore, tok CatppuccinTokens, title string, count int, open bool, onToggle func()) {
	chev := "i-chev-right"
	if open {
		chev = "i-chev-down"
	}
	ui.Row().
		Label(title).
		Role(ui.RoleButton).
		Style(s.Width(s.Fill), s.Padding(4, 6), s.Gap(5), s.Align(s.Center), s.Cursor(s.CursorPointer)).
		OnClick(onToggle).
		Children(func() {
			icon(chev, 11, tok.Faint)
			sectionLabel(st, title)
			if count > 0 {
				ui.Textf("%d", count).Style(s.FontSize(10.5), s.TextColor(tok.Faint), s.Padding(0, 5), s.Radius(99), s.Background(tok.SurfaceContainer))
			}
		})
}

func renderProjectTreeItem(st *appStore, tok CatppuccinTokens, proj model.ProjectItem, activeSessionID string, pinnedSet map[string]bool, renamingID, confirmDelID string) {
	ui.Column().Key("proj:"+proj.ID).Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		folderIcon := "i-folder"
		if proj.Expanded {
			folderIcon = "i-folder-open"
		}
		ui.Row().
			Style(s.Width(s.Fill), s.Padding(3, 4), s.Gap(2), s.Radius(radiusSM), s.Align(s.Center), s.Hover(s.Background(tok.SurfaceHigh))).
			ContextMenu(func(m *ui.Menu) {
				m.Item("New conversation").OnClick(func() {
					st.newSessionInProject(proj.ID, "")
				})
				m.Item("New conversation in Git worktree").OnClick(func() {
					st.newSessionInWorktree(proj.ID, "")
				})
				m.Item("Project settings…").OnClick(func() {
					st.openProjectModal(proj.ID)
				})
			}).
			Children(func() {
				ui.Row().
					Label("Toggle "+proj.DisplayName).
					Role(ui.RoleButton).
					Style(s.Grow(1), s.MinWidth(0), s.Padding(2, 4), s.Gap(6), s.Align(s.Center), s.Cursor(s.CursorPointer)).
					OnClick(func() { st.toggleProjectExpanded(proj.ID) }).
					Children(func() {
						icon(folderIcon, 13, tok.Muted)
						ui.Text(proj.DisplayName).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(tok.FG), styleTruncate)
						if proj.HasRunning {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(tok.Warn), s.NoShrink(true))
						}
					})
				ui.Row().
					Label("New conversation in "+proj.DisplayName).
					Role(ui.RoleButton).
					Tooltip("New conversation").
					Style(s.Width(22), s.Height(22), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(4), s.Cursor(s.CursorPointer), s.Hover(s.Background(tok.SurfaceHighest))).
					OnClick(func() { st.newSessionInProject(proj.ID, "") }).
					Children(func() {
						icon("i-plus", 11, tok.Faint)
					})
			})
		if proj.Expanded {
			ui.Column().Style(s.Width(s.Fill), s.PaddingLeft(14), s.Gap(2)).Children(func() {
				for _, sess := range proj.Sessions {
					if pinnedSet[sess.ID] {
						continue
					}
					renderSessionEntryRow(st, tok, sess, "", activeSessionID, renamingID, confirmDelID)
				}
				if proj.TotalSessions > len(proj.Sessions) && !proj.ShowAll {
					ui.Row().
						Label(fmt.Sprintf("Show all (%d)", proj.TotalSessions)).
						Role(ui.RoleButton).
						Style(s.Padding(3, 8), s.Radius(radiusSM), s.Cursor(s.CursorPointer), s.Hover(s.Background(tok.SurfaceHigh))).
						OnClick(func() {
							st.mu.Lock()
							st.showAllProjIDs[proj.ID] = true
							st.mu.Unlock()
							st.syncNow()
						}).
						Children(func() {
							ui.Textf("Show all (%d)", proj.TotalSessions).Style(s.FontSize(11), s.TextColor(tok.Faint))
						})
				}
			})
		}
	})
}

func renderSessionEntryRow(st *appStore, tok CatppuccinTokens, sess model.SessionItem, projectBadge, activeSessionID, renamingID, confirmDelID string) {
	isActive := sess.ID != "" && sess.ID == activeSessionID
	if renamingID == sess.ID {
		ui.Row().Key("rename:"+sess.ID).Style(s.Width(s.Fill), s.Padding(3, 6), s.Gap(4), s.Align(s.Center)).Children(func() {
			inp := ui.TextInput(st.renamingDraft).
				OnSubmit(func() {
					title := strings.TrimSpace(st.renamingDraft.Peek())
					st.renamingSessionID.Set("")
					if title != "" && st.ctrl != nil {
						st.ctrl.RenameSession(sess.ID, title, sess.AgentID)
					}
					st.syncNow()
				}).
				OnTextKey(func(ev ui.TextKey) bool {
					if ev.Key == ui.KeyEscape {
						st.renamingSessionID.Set("")
						st.syncNow()
						return true
					}
					return false
				}).
				Label("Rename session").
				Style(s.Grow(1), s.FontSize(12))
			inp.Focus()
		})
		return
	}

	bg := s.Transparent
	fg := tok.Muted
	if isActive {
		bg = tok.SurfaceContainer
		fg = tok.FG
	}
	row := ui.Row().
		Key("sess:" + sess.ID).
		Label(sess.Title).
		Role(ui.RoleButton).
		Tooltip(sess.Title).
		Style(s.Of(
			s.Width(s.Fill),
			s.Padding(5, 8),
			s.Gap(6),
			s.Radius(radiusSM),
			s.Align(s.Center),
			s.Background(bg),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(tok.SurfaceHigh)),
		)).
		OnClick(func() { st.selectSession(sess.AgentID, sess.ID) }).
		ContextMenu(func(m *ui.Menu) {
			pinLabel := "Pin"
			if sess.Pinned {
				pinLabel = "Unpin"
			}
			m.Item(pinLabel).OnClick(func() {
				if st.ctrl != nil {
					st.ctrl.TogglePinSession(sess.ID, sess.AgentID)
				}
				st.syncNow()
			})
			m.Item("Rename (F2)").OnClick(func() {
				st.renamingSessionID.Set(sess.ID)
				st.renamingDraft.Set(sess.Title)
				st.syncNow()
			})
			m.Item("Delete").OnClick(func() {
				st.confirmDeleteID.Set(sess.ID)
				st.syncNow()
			})
		})

	row.Children(func() {
		if sess.Running {
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(tok.Warn), s.NoShrink(true))
		} else if sess.Pinned {
			icon("i-star", 11, tok.Primary)
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip), s.Gap(1)).Children(func() {
			ui.Text(sess.Title).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(fg), styleTruncate)
			if projectBadge != "" {
				ui.Text(projectBadge).Style(s.Width(s.Fill), s.FontSize(11), s.TextColor(tok.Faint), styleTruncate)
			}
		})
		if sess.Time != "" {
			ui.Text(sess.Time).Style(s.FontSize(11), s.TextColor(tok.Faint), s.NoWrap(true), s.NoShrink(true))
		}
	})

	if confirmDelID == sess.ID {
		ui.Row().Style(s.Width(s.Fill), s.Padding(6, 8), s.Gap(6), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Background(tok.DangerContainer), s.Radius(radiusSM)).Children(func() {
			ui.Text("Delete?").Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(tok.Danger), s.NoShrink(true))
			ui.Row().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
				ui.Box().
					Label("Cancel").
					Role(ui.RoleButton).
					Style(s.Padding(4, 10), s.Radius(4), s.Background(tok.SurfaceHigh), s.Cursor(s.CursorPointer), s.Hover(s.Background(tok.SurfaceHighest))).
					OnClick(func() {
						st.confirmDeleteID.Set("")
						st.syncNow()
					}).
					Children(func() {
						ui.Text("No").Style(s.FontSize(11), s.TextColor(tok.FG))
					})
				ui.Box().
					Label("Delete").
					Role(ui.RoleButton).
					Style(s.Padding(4, 10), s.Radius(4), s.Background(tok.Danger), s.Cursor(s.CursorPointer), s.Hover(s.Opacity(0.9))).
					OnClick(func() {
						st.confirmDeleteID.Set("")
						if st.ctrl != nil {
							st.ctrl.DeleteSessionAsync(sess.ID, sess.AgentID)
						}
						st.syncNow()
					}).
					Children(func() {
						ui.Text("Yes").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(tok.OnPrimary))
					})
			})
		})
	}
}
