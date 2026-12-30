//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/display"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/overlay"
	"github.com/lobehub/lobe-mygo/pkg/theme"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func renderSidebarHeader(c *ui.Context, st *appStore, tok CatppuccinTokens, bar ui.TitleBar) {
	vm := st.vm
	h := max(bar.Height, float32(44))
	left := float32(10)
	if bar.Left > 0 {
		left = bar.Left + 8
	}

	ui.Column(c).
		FillWidth().
		Background(tok.SurfaceLowest).
		BorderWidth(0, 1, 0, 0).
		BorderColor(tok.BorderSubtle).
		Children(func() {
			// Single-tier 44dp sidebar rail chrome (macOS traffic-light clearance + drag region).
			ui.Row(c).
				DragWindow().
				FillWidth().
				Height(h).
				Shrink(0).
				Padding(0, 10, 0, left).
				AlignItems(ui.Center).
				Justify(ui.SpaceBetween).
				Gap(6).
				BorderWidth(0, 0, 1, 0).
				BorderColor(tok.BorderSubtle).
				Children(func() {
					ghostIconBtn(c, "i-sidebar", "Collapse sidebar", func() {
						st.sidebarExpanded = false
						st.syncNow()
					})
					ghostIconBtn(c, "i-search", "Search sessions", func() {
						st.searchOpen = !st.searchOpen
						if st.searchOpen {
							st.searchFocusPending = true
						} else {
							st.searchQuery = ""
							st.searchFocusPending = false
						}
						st.syncNow()
					})
				})

			// Top actions: New Conversation + Home side-by-side.
			ui.Row(c).FillWidth().Padding(10, 10, 8, 10).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
				newLabel := "New Conversation"
				if vm.CreatingSession {
					newLabel = "Creating…"
				}
				newBtn := action.Button(c, newLabel, action.ButtonProps{
					Variant: action.Filled,
					Size:    theme.Middle,
				}).Grow(1).MinWidth(0).Justify(ui.Start)
				if newBtn.Clicked() && !vm.CreatingSession {
					st.newSession()
				}

				homeBtn := action.ActionIcon(c, iconSVG("i-home"), action.ActionIconProps{
					Variant:   action.ActionIconOutlined,
					BlockSize: 32,
					GlyphSize: 15,
					Active:    vm.View == "home",
					Title:     "Home",
				})
				if vm.View == "home" {
					homeBtn.Background(tok.PrimaryContainer).Border(1, tok.Primary).TextColor(tok.Primary)
				}
				if homeBtn.Clicked() {
					st.goHome()
				}
			})

			// Inline search box + status & multi-agent filter pills.
			if st.searchOpen {
				ui.Column(c).FillWidth().Padding(0, 8, 8, 8).Gap(6).Shrink(0).Children(func() {
					// Omit SearchBar.ShortKey so shell.go owns Cmd/Ctrl+K without duplicate handlers.
					sb := field.SearchBar(c, &st.searchQuery, field.SearchBarProps{
						Placeholder: "Search conversations…",
						Variant:     field.InputFilled,
						Size:        theme.Small,
						OnSearch: func(_ string) {
							st.syncNow()
						},
					}).FillWidth().Label("Search conversations")
					if st.searchFocusPending {
						sb.Focus()
						st.searchFocusPending = false
					}
					if sb.Changed() {
						st.syncNow()
					}

					switch st.filterMode {
					case "pinned":
						st.sidebarFilterIdx = 1
					case "running":
						st.sidebarFilterIdx = 2
					default:
						st.sidebarFilterIdx = 0
					}
					prevIdx := st.sidebarFilterIdx
					action.Segmented(c, &st.sidebarFilterIdx, []string{"All", "Pinned", "Running"}, action.SegmentedProps{
						Variant: action.SegmentedFilled,
						Size:    theme.Small,
						Block:   true,
					})
					if st.sidebarFilterIdx != prevIdx {
						modes := []string{"all", "pinned", "running"}
						st.filterMode = modes[st.sidebarFilterIdx]
						if st.ctrl != nil {
							st.ctrl.SetFilterMode(st.filterMode)
						}
						st.syncNow()
					}

					enabled := model.EnabledAgents(vm.Agents)
					if len(enabled) > 1 {
						ui.Row(c).FillWidth().Gap(4).Wrap().Children(func() {
							allBtn := pillButton(c, tok, "All agents", st.agentFilter == "", func() {
								st.agentFilter = ""
								st.syncNow()
							})
							if st.agentFilter != "" {
								allBtn.Border(1, tok.OutlineVar)
							}
							for _, ag := range enabled {
								ag := ag
								active := st.agentFilter == ag.ID
								btn := pillButton(c, tok, ag.DisplayName, active, func() {
									st.agentFilter = ag.ID
									st.syncNow()
								})
								if !active {
									btn.Border(1, tok.OutlineVar)
								}
							}
						})
					}
				})
			}

			hDivider(c)
		})
}

func renderSidebarBody(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	vm := st.vm
	ui.Column(c).
		FillWidth().
		Padding(8, 8, 12, 8).
		Gap(10).
		Background(tok.SurfaceLowest).
		BorderWidth(0, 1, 0, 0).
		BorderColor(tok.BorderSubtle).
		Children(func() {
			query := strings.TrimSpace(st.searchQuery)
			activeID := ""
			if vm.ActiveSession != nil {
				activeID = vm.ActiveSession.ID
			}

			if query != "" || st.filterMode != "all" || st.agentFilter != "" {
				sectionLabel(c, tok, fmt.Sprintf("RESULTS %d", len(vm.SearchMatches)))
				if len(vm.SearchMatches) == 0 {
					display.Empty(c, display.EmptyProps{
						Icon:        iconSVG("i-search"),
						Description: "No matching conversations",
					})
					return
				}
				for _, entry := range vm.SearchMatches {
					renderSessionEntryRow(c, st, tok, entry.Session, entry.ProjectName, activeID)
				}
				return
			}

			// Global Pinned section + dedupe set so pinned rows aren't duplicated under Projects.
			pinnedSet := make(map[string]bool, len(vm.PinnedSessions))
			if len(vm.PinnedSessions) > 0 {
				for _, entry := range vm.PinnedSessions {
					pinnedSet[entry.Session.ID] = true
				}
				collapsibleHeader(c, tok, "PINNED", len(vm.PinnedSessions), !st.pinnedCollapsed, func() {
					st.pinnedCollapsed = !st.pinnedCollapsed
					st.syncNow()
				})
				if !st.pinnedCollapsed {
					for _, entry := range vm.PinnedSessions {
						renderSessionEntryRow(c, st, tok, entry.Session, entry.ProjectName, activeID)
					}
				}
			}

			// Projects tree.
			collapsibleHeader(c, tok, "PROJECTS", len(vm.Host.Projects), !st.projectsCollapsed, func() {
				st.projectsCollapsed = !st.projectsCollapsed
				st.syncNow()
			})
			if !st.projectsCollapsed {
				if len(vm.Host.Projects) == 0 {
					display.Text(c, "No projects yet", display.TextProps{
						Type:     display.TextSecondary,
						FontSize: 12,
					}).Padding(4, 8)
				}
				for _, proj := range vm.Host.Projects {
					renderProjectTreeItem(c, st, tok, proj, activeID, pinnedSet)
				}
			}
		})
}

func renderSidebarFooter(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	vm := st.vm
	ui.Column(c).
		FillWidth().
		Background(tok.SurfaceLowest).
		BorderWidth(0, 1, 0, 0).
		BorderColor(tok.BorderSubtle).
		Children(func() {
			hDivider(c)
			ui.Row(c).FillWidth().Padding(8, 10).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(6).Shrink(0).Children(func() {
				settingsBtn := action.Button(c, "Settings", action.ButtonProps{
					Variant: action.Text,
					Size:    theme.Middle,
				}).Grow(1).Justify(ui.Start)
				if settingsBtn.Clicked() {
					st.openSettings("general")
				}
				if vm.Updates.HasBadge {
					badgePill(c, "Update", "accent")
				}
			})
		})
}

func collapsibleHeader(c *ui.Context, tok CatppuccinTokens, title string, count int, open bool, onToggle func()) {
	chev := "i-chev-right"
	if open {
		chev = "i-chev-down"
	}
	row := ui.Row(c).
		Label(title).
		FillWidth().
		Padding(4, 6).
		Gap(5).
		AlignItems(ui.Center).
		Cursor(ui.CursorPointer)
	row.Children(func() {
		icon(c, chev, 11, tok.Faint)
		sectionLabel(c, tok, title)
		if count > 0 {
			display.Tag(c, fmt.Sprintf("%d", count), display.TagProps{
				Variant: display.TagFilled,
				Size:    theme.Small,
				Round:   true,
			})
		}
	})
	if row.Clicked() && onToggle != nil {
		onToggle()
	}
}

func renderProjectTreeItem(c *ui.Context, st *appStore, tok CatppuccinTokens, proj model.ProjectItem, activeSessionID string, pinnedSet map[string]bool) {
	c.Key("proj:" + proj.ID)
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		folderIcon := "i-folder"
		if proj.Expanded {
			folderIcon = "i-folder-open"
		}
		// Keep "+" as a sibling outside the toggle click target so clicks never bubble.
		header := ui.Row(c).
			FillWidth().
			Padding(3, 4).
			Gap(2).
			Radius(radiusSM).
			AlignItems(ui.Center)
		if header.Hovered() {
			header.Background(tok.SurfaceHigh)
		}
		header.Children(func() {
			toggle := ui.Row(c).
				Label("Toggle "+proj.DisplayName).
				Grow(1).MinWidth(0).
				Padding(2, 4).Gap(6).
				AlignItems(ui.Center).
				Cursor(ui.CursorPointer)
			toggle.Children(func() {
				icon(c, folderIcon, 13, tok.Muted)
				ui.Text(c, proj.DisplayName).Grow(1).FontSize(12.5).FontWeight(500).TextColor(tok.FG).NoWrap()
				if proj.HasRunning {
					feedback.Badge(c, feedback.BadgeProps{Dot: true, Status: feedback.BadgeWarning}, func() {})
				}
			})
			if toggle.Clicked() {
				st.toggleProjectExpanded(proj.ID)
			}

			addBtn := action.ActionIcon(c, iconSVG("i-plus"), action.ActionIconProps{
				Variant:   action.ActionIconBorderless,
				BlockSize: 22,
				GlyphSize: 12,
				Title:     "New conversation in " + proj.DisplayName,
			})
			if addBtn.Clicked() {
				st.newSessionInProject(proj.ID, "")
			}
		})

		choice := overlay.ContextMenu(c, header, overlay.DropdownMenuProps{
			Items: []overlay.MenuItem{
				{Key: "new", Label: "New conversation", Icon: iconSVG("i-plus")},
				{Key: "wt", Label: "New conversation in Git worktree", Icon: iconSVG("i-git")},
				{Divider: true},
				{Key: "settings", Label: "Project settings…", Icon: iconSVG("i-settings")},
			},
		})
		switch choice {
		case "new":
			st.newSessionInProject(proj.ID, "")
		case "wt":
			st.newSessionInWorktree(proj.ID, "")
		case "settings":
			st.openProjectModal(proj.ID)
		}

		if proj.Expanded {
			ui.Column(c).FillWidth().PaddingStart(14).Gap(2).Children(func() {
				for _, sess := range proj.Sessions {
					if pinnedSet[sess.ID] {
						continue
					}
					renderSessionEntryRow(c, st, tok, sess, "", activeSessionID)
				}
				if proj.TotalSessions > len(proj.Sessions) && !proj.ShowAll {
					more := action.Button(c, fmt.Sprintf("Show all (%d)", proj.TotalSessions), action.ButtonProps{
						Variant: action.Text,
						Size:    theme.Small,
					}).Justify(ui.Start)
					if more.Clicked() {
						st.mu.Lock()
						st.showAllProjIDs[proj.ID] = true
						st.mu.Unlock()
						st.syncNow()
					}
				}
			})
		}
	})
}

func renderSessionEntryRow(c *ui.Context, st *appStore, tok CatppuccinTokens, sess model.SessionItem, projectBadge, activeSessionID string) {
	isActive := sess.ID != "" && sess.ID == activeSessionID
	if st.renamingSessionID == sess.ID {
		editing := true
		st.editingSessionFlag = false
		ui.Row(c).FillWidth().Padding(3, 6).Gap(4).AlignItems(ui.Center).Children(func() {
			field.EditableText(c, &st.renamingDraft, &editing, field.EditableTextProps{
				NoEditIcon: true,
				Variant:    field.InputOutlined,
				Size:       theme.Small,
				OnChangeEnd: func(text string) {
					title := strings.TrimSpace(text)
					st.renamingSessionID = ""
					if title != "" && st.ctrl != nil {
						st.ctrl.RenameSession(sess.ID, title, sess.AgentID)
					}
					st.syncNow()
				},
			}).Grow(1)
			if !editing {
				st.renamingSessionID = ""
				st.syncNow()
			}
		})
		return
	}

	bg := ui.Transparent
	fg := tok.Muted
	if isActive {
		bg = tok.SurfaceContainer
		fg = tok.FG
	}
	row := ui.Row(c).
		FillWidth().
		Padding(5, 8).
		Gap(6).
		Radius(radiusSM).
		AlignItems(ui.Center).
		Background(bg).
		Cursor(ui.CursorPointer)
	if row.Hovered() && !isActive {
		row.Background(tok.SurfaceHigh)
	}
	row.Children(func() {
		if sess.Running {
			statusDot(c, tok, "working", 6)
		} else if sess.Pinned {
			icon(c, "i-star", 11, tok.Primary)
		}
		ui.Column(c).Grow(1).MinWidth(0).Clip().Gap(1).Children(func() {
			ui.Text(c, sess.Title).FillWidth().FontSize(12).TextColor(fg).SingleLine().Ellipsis("…")
			if projectBadge != "" {
				ui.Text(c, projectBadge).FillWidth().FontSize(10.5).TextColor(tok.Faint).SingleLine().Ellipsis("…")
			}
		})
		if sess.Time != "" {
			ui.Text(c, sess.Time).FontSize(10.5).TextColor(tok.Faint).Shrink(0)
		}
	})
	if row.Clicked() {
		st.selectSession(sess.AgentID, sess.ID)
	}

	pinLabel := "Pin"
	if sess.Pinned {
		pinLabel = "Unpin"
	}
	choice := overlay.ContextMenu(c, row, overlay.DropdownMenuProps{
		Items: []overlay.MenuItem{
			{Key: "pin", Label: pinLabel, Icon: iconSVG("i-star")},
			{Key: "rename", Label: "Rename", Icon: iconSVG("i-file"), Hotkey: "f2"},
			{Divider: true},
			{Key: "delete", Label: "Delete", Icon: iconSVG("i-trash"), Danger: true},
		},
	})
	switch choice {
	case "pin":
		if st.ctrl != nil {
			st.ctrl.TogglePinSession(sess.ID, sess.AgentID)
		}
		st.syncNow()
	case "rename":
		st.renamingSessionID = sess.ID
		st.renamingDraft = sess.Title
		st.editingSessionFlag = true
		st.syncNow()
	case "delete":
		st.confirmDeleteID = sess.ID
		st.syncNow()
	}

	if st.confirmDeleteID == sess.ID {
		ui.Row(c).
			FillWidth().
			Padding(4, 6).
			Gap(4).
			AlignItems(ui.Center).
			Justify(ui.SpaceBetween).
			Background(tok.DangerContainer).
			Radius(radiusSM).
			Children(func() {
				ui.Text(c, "Delete?").FontSize(11).FontWeight(500).TextColor(tok.Danger).Shrink(0)
				ui.Row(c).Gap(4).Shrink(0).Children(func() {
					actionButton(c, tok, "No", "default", func() {
						st.confirmDeleteID = ""
						st.syncNow()
					})
					actionButton(c, tok, "Yes", "danger", func() {
						st.confirmDeleteID = ""
						if st.ctrl != nil {
							st.ctrl.DeleteSessionAsync(sess.ID, sess.AgentID)
						}
						st.syncNow()
					})
				})
			})
	}
}
