//go:build desktop || desktop_gio

package sidebar

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

const (
	sidebarSessionRowMinHeight   = 34
	RowGlyphSize                 = 14
	sidebarPinnedHeaderHeight    = 28
	sidebarProjectMenuItemHeight = 46
	sidebarRowActionSlotWidth    = 72
	sidebarToolbarButtonSize     = 28
	sidebarFilterMenuRowHeight   = 30
	sidebarActionMenuRowHeight   = 32
)

func (c *Component) Layout(gtx layout.Context, input ViewInput) layout.Dimensions {
	input.Actions = withDefaultActions(input.Actions)
	c.view = input
	return c.layoutSidebar(gtx, input.Snapshot)
}

func (c *Component) LayoutDeleteModal(gtx layout.Context, input ViewInput) layout.Dimensions {
	input.Actions = withDefaultActions(input.Actions)
	c.view = input
	return c.layoutDeleteModal(gtx)
}

func (c *Component) FocusSearch(gtx layout.Context) {
	c.searchExpanded = true
	c.projectMenuOpen = false
	c.filterMenuOpen = false
	gtx.Execute(key.FocusCmd{Tag: &c.searchEditor})
}

func (c *Component) layoutSidebar(gtx layout.Context, snapshot Snapshot) layout.Dimensions {
	width := uikit.SidebarWidth
	if gtx.Constraints.Max.X < gtx.Dp(uikit.SidebarCompactBreakpoint) {
		width = uikit.SidebarWidthCompact
	}
	gtx.Constraints.Min.X = gtx.Dp(width)
	gtx.Constraints.Max.X = gtx.Dp(width)
	paint.FillShape(gtx.Ops, c.view.Chrome.Colors.SurfaceDim, clip.Rect{
		Max: image.Pt(gtx.Dp(width), gtx.Constraints.Max.Y),
	}.Op())

	nextMinute := gtx.Now.Truncate(time.Minute).Add(time.Minute)
	if !nextMinute.After(gtx.Now) {
		nextMinute = gtx.Now.Add(time.Minute)
	}
	gtx.Execute(op.InvalidateCmd{At: nextMinute})

	projectID := activeProjectID(snapshot.State)
	allRows := c.Rows(Model{State: snapshot.State, Pinned: snapshot.PinnedSessions, CustomTitles: snapshot.CustomTitles, Revision: snapshot.Revision})
	rows := c.DisplayRows(allRows, c.searchEditor.Text(), snapshot.FilterMode, projectID, snapshot.Revision)
	if snapshot.State.ActiveSessionID != "" && snapshot.State.ActiveSessionID != c.lastEnsuredSessionID {
		c.lastEnsuredSessionID = snapshot.State.ActiveSessionID
	}

	headerHeight := 0
	main := func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims := c.layoutSidebarHeader(gtx, snapshot, rows)
				headerHeight = dims.Size.Y
				return dims
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if len(rows) == 0 {
					return c.layoutEmptyState(gtx, snapshot, projectID)
				}
				return (&c.list).Layout(gtx, len(rows), func(gtx layout.Context, index int) layout.Dimensions {
					return c.layoutSidebarRow(gtx, rows[index], snapshot.State, rowNavContext{rows: rows, index: index})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return c.view.Chrome.Divider(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return c.layoutSidebarFooter(gtx, snapshot)
			}),
		)
	}

	if c.HasActionMenu() {
		return layout.Stack{Alignment: layout.NW}.Layout(gtx,
			layout.Stacked(func(gtx layout.Context) layout.Dimensions { return main(gtx) }),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				c.actionMenuTop = c.computeActionMenuTop(gtx, rows, headerHeight)
				return c.layoutActionMenu(gtx)
			}),
		)
	}
	return main(gtx)
}

func (c *Component) layoutEmptyState(gtx layout.Context, snapshot Snapshot, projectID string) layout.Dimensions {
	query := strings.TrimSpace(c.searchEditor.Text())
	filterMode := normalizeFilterMode(snapshot.FilterMode)
	emptyText := "No conversations yet. Start one from an existing workspace."
	hasFilter := false
	switch {
	case query != "":
		emptyText = "No conversations matching \"" + query + "\""
		hasFilter = true
	case filterMode == "running":
		emptyText = "No running conversations."
		hasFilter = true
	case filterMode == "pinned":
		emptyText = "No pinned conversations. Hover a session and press the star to pin it."
		hasFilter = true
	case projectID == "":
		emptyText = "No workspace project is available yet."
	}

	if c.ClearFilterButton().Clicked(gtx) {
		c.searchEditor.SetText("")
		c.searchExpanded = false
		if c.view.Actions.SetFilterMode != nil {
			c.view.Actions.SetFilterMode("all")
		}
	}
	canCreate := snapshot.Connection == "connected" && !snapshot.CreatingSession
	if !hasFilter && c.emptyNewSessionButton.Clicked(gtx) && canCreate {
		if c.view.Actions.NewSession != nil {
			c.view.Actions.NewSession()
		}
	}

	return uikit.Inset{Top: 24, Bottom: 24, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return c.view.Chrome.Label(gtx, emptyText, uikit.TextBodySmall, font.Normal, c.view.Chrome.Colors.OnSurfaceVariant, 3)
			}),
		}
		if hasFilter {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.view.Chrome.Button(gtx, c.ClearFilterButton(), "Clear filter", true, nil)
				})
			}))
		} else {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.view.Chrome.Button(gtx, &c.emptyNewSessionButton, "New conversation", canCreate, func() {
						if canCreate && c.view.Actions.NewSession != nil {
							c.view.Actions.NewSession()
						}
					})
				})
			}))
		}
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Start}.Layout(gtx, children...)
	})
}

func (c *Component) layoutSidebarFooter(gtx layout.Context, snapshot Snapshot) layout.Dimensions {
	statusColor := c.view.Chrome.Colors.OnSuccessContainer
	statusLabel := "Connected"
	switch snapshot.Connection {
	case "connected":
		statusColor = c.view.Chrome.Colors.OnSuccessContainer
		statusLabel = "Connected"
	case "connecting", "reconnecting":
		statusColor = c.view.Chrome.Colors.OnWarningContainer
		statusLabel = "Connecting"
	default:
		statusColor = c.view.Chrome.Colors.OnErrorContainer
		statusLabel = "Offline"
	}
	status := strings.ToLower(snapshot.Status)
	if strings.Contains(status, "failed") || (strings.Contains(status, "unavailable") && !strings.Contains(status, "session list unavailable")) || strings.Contains(status, "disconnected") {
		statusColor = c.view.Chrome.Colors.OnErrorContainer
		statusLabel = "Offline"
	}

	return uikit.Inset{Top: 8, Bottom: 8, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return c.view.Chrome.RoundedSurface(gtx, uikit.ShapeFull, statusColor, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min = image.Pt(gtx.Dp(6), gtx.Dp(6))
					gtx.Constraints.Max = image.Pt(gtx.Dp(6), gtx.Dp(6))
					return layout.Dimensions{Size: gtx.Constraints.Min}
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.view.Chrome.Label(gtx, statusLabel, uikit.TextLabelSmall, font.Normal, c.view.Chrome.Colors.OnSurfaceVariant, 1)
				})
			}),
		)
	})
}

func (c *Component) layoutSidebarHeader(gtx layout.Context, snapshot Snapshot, rows []Row) layout.Dimensions {
	canCreate := snapshot.Connection == "connected" && !snapshot.CreatingSession
	filterMode := normalizeFilterMode(snapshot.FilterMode)
	filterActive := filterMode != "all" || c.filterMenuOpen
	filterTip := "Filter conversations"
	switch filterMode {
	case "pinned":
		filterTip = "Filter: Pinned"
	case "running":
		filterTip = "Filter: Running"
	}

	return uikit.Inset{Top: 10, Bottom: 6, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		items := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 8, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return c.view.Chrome.ActionIcon(gtx, uikit.IconBrandLogo, 16, c.view.Chrome.Colors.Primary)
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return c.view.Chrome.Label(gtx, "Protonman", uikit.TextLabelMedium, font.SemiBold, c.view.Chrome.Colors.OnSurface, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return c.layoutToolbarIconButton(gtx, c.NewSessionButton(), uikit.IconCompose, false, canCreate,
								"New conversation (⌘N)", func() {
									if canCreate && c.view.Actions.NewSession != nil {
										c.view.Actions.NewSession()
									}
								})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return c.layoutToolbarIconButton(gtx, c.SearchToggleButton(), uikit.IconSearch, c.searchExpanded, true,
								"Search conversations (⌘K)", func() {
									c.searchExpanded = !c.searchExpanded
									c.projectMenuOpen = false
									c.filterMenuOpen = false
									if c.searchExpanded {
										gtx.Execute(key.FocusCmd{Tag: &c.searchEditor})
									} else {
										c.searchEditor.SetText("")
										gtx.Execute(key.FocusCmd{Tag: nil})
									}
								})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return c.layoutToolbarIconButton(gtx, c.FilterButton(), uikit.IconFilter, filterActive, true,
								filterTip, func() {
									c.filterMenuOpen = !c.filterMenuOpen
									c.projectMenuOpen = false
								})
						})
					}),
				)
			}),
		}
		if c.searchExpanded {
			items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.layoutSidebarSearch(gtx, rows)
				})
			}))
		}
		if c.filterMenuOpen {
			items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.layoutFilterMenu(gtx, filterMode)
				})
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, items...)
	})
}

func (c *Component) layoutProjectSwitcher(gtx layout.Context, snapshot Snapshot) layout.Dimensions {
	btn := c.ProjectSwitcherButton()
	if btn.Clicked(gtx) {
		c.projectMenuOpen = !c.projectMenuOpen
		c.filterMenuOpen = false
	}
	projectID := activeProjectID(snapshot.State)
	project, ok := projectByID(snapshot.State, projectID)
	label := "No workspace"
	monogram := ""
	pathTip := ""
	if ok {
		label = strings.TrimSpace(project.Name)
		if label == "" {
			label = project.ID
		}
		monogram = projectMonogram(label)
		pathTip = projectWorkspacePath(project)
	}
	enabled := len(snapshot.State.Projects) > 0
	btnGtx := gtx
	if !enabled {
		btnGtx = btnGtx.Disabled()
	}
	btnGtx.Constraints.Min.Y = btnGtx.Dp(sidebarToolbarButtonSize)

	bg := color.NRGBA{}
	fg := c.view.Chrome.Colors.OnSurface
	if c.projectMenuOpen {
		bg = c.view.Chrome.Colors.SurfaceContainerHigh
	} else if enabled && btn.Hovered() {
		bg = c.view.Chrome.Colors.SurfaceContainerHigh
	} else if enabled && btn.Pressed() {
		bg = c.view.Chrome.Colors.SurfaceContainerHighest
	}
	if !enabled {
		fg = c.view.Chrome.Colors.OutlineVariant
	}
	desc := "Switch project: " + label
	if pathTip != "" {
		desc += " (" + pathTip + ")"
	}
	semantic.Button.Add(btnGtx.Ops)
	semantic.EnabledOp(enabled).Add(btnGtx.Ops)
	semantic.DescriptionOp(desc).Add(btnGtx.Ops)
	return btn.Layout(btnGtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = gtx.Dp(sidebarToolbarButtonSize)
		return c.view.Chrome.RoundedSurface(gtx, uikit.ShapeMedium, bg, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 8, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if monogram == "" {
							return layout.Dimensions{}
						}
						return uikit.Inset{Right: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							activeT := float32(0)
							if enabled {
								activeT = 1
							}
							return c.layoutProjectMonogram(gtx, monogram, activeT)
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return c.view.Chrome.Label(gtx, label, uikit.TextLabelSmall, font.SemiBold, fg, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return c.view.Chrome.ActionIcon(gtx, uikit.IconChevronDown, 11, c.view.Chrome.Colors.OnSurfaceVariant)
						})
					}),
				)
			})
		})
	})
}

func (c *Component) layoutProjectMenu(gtx layout.Context) layout.Dimensions {
	snapshot := c.view.Snapshot
	if len(snapshot.State.Projects) == 0 {
		return layout.Dimensions{}
	}
	activeID := activeProjectID(snapshot.State)
	height := min(len(snapshot.State.Projects)*int(gtx.Dp(sidebarProjectMenuItemHeight))+gtx.Dp(8), gtx.Dp(260))
	if height < gtx.Dp(sidebarProjectMenuItemHeight) {
		height = gtx.Dp(sidebarProjectMenuItemHeight)
	}
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Max.Y = height
	return c.view.Chrome.BorderSurface(gtx, uikit.ShapeMedium, c.view.Chrome.Colors.SurfaceContainerHigh, c.view.Chrome.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		gtx.Constraints.Max.Y = height
		return uikit.Inset{Top: 4, Bottom: 4, Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return (&c.projectMenuList).Layout(gtx, len(snapshot.State.Projects), func(gtx layout.Context, index int) layout.Dimensions {
				project := snapshot.State.Projects[index]
				return c.layoutProjectMenuRow(gtx, project, project.ID == activeID)
			})
		})
	})
}

func (c *Component) layoutProjectMenuRow(gtx layout.Context, project desktopstate.ProjectState, active bool) layout.Dimensions {
	button := c.ProjectMenuButton(project.ID)
	if button.Clicked(gtx) {
		if c.view.Actions.SelectProject != nil {
			c.view.Actions.SelectProject(project.ID)
		}
		c.projectMenuOpen = false
		c.searchExpanded = false
		c.searchEditor.SetText("")
	}
	bg := color.NRGBA{}
	if active {
		bg = c.view.Chrome.Colors.PrimaryContainer
	} else if button.Hovered() {
		bg = c.view.Chrome.Colors.SurfaceContainerHighest
	}
	gtx.Constraints.Min.Y = gtx.Dp(sidebarProjectMenuItemHeight)
	name := strings.TrimSpace(project.Name)
	if name == "" {
		name = project.ID
	}
	count := projectSessionCount(c.view.Snapshot.State, project.ID)
	desc := fmt.Sprintf("Select project %s, %d conversations", name, count)
	semantic.Button.Add(gtx.Ops)
	semantic.SelectedOp(active).Add(gtx.Ops)
	semantic.DescriptionOp(desc).Add(gtx.Ops)
	return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = gtx.Dp(sidebarProjectMenuItemHeight)
		return c.view.Chrome.RoundedSurface(gtx, uikit.ShapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 6, Bottom: 6, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						activeT := float32(0)
						if active {
							activeT = 1
						}
						return uikit.Inset{Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return c.layoutProjectMonogram(gtx, projectMonogram(name), activeT)
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						nameColor := c.view.Chrome.Colors.OnSurface
						pathColor := c.view.Chrome.Colors.OnSurfaceVariant
						if active {
							nameColor = c.view.Chrome.Colors.OnPrimaryContainer
							pathColor = c.view.Chrome.Colors.OnPrimaryContainer
						}
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return c.view.Chrome.Label(gtx, name, uikit.TextLabelSmall, font.SemiBold, nameColor, 1)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return c.view.Chrome.Label(gtx, projectWorkspacePath(project), uikit.TextLabelSmall, font.Normal, pathColor, 1)
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						countColor := c.view.Chrome.Colors.OnSurfaceVariant
						if active {
							countColor = c.view.Chrome.Colors.OnPrimaryContainer
						}
						return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return c.view.Chrome.Label(gtx, fmt.Sprintf("%d", count), uikit.TextLabelSmall, font.Normal, countColor, 1)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if !active {
										return layout.Dimensions{}
									}
									return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return c.view.Chrome.ActionIcon(gtx, uikit.IconCheck, 12, c.view.Chrome.Colors.OnPrimaryContainer)
									})
								}),
							)
						})
					}),
				)
			})
		})
	})
}

func (c *Component) layoutToolbarIconButton(gtx layout.Context, btn *widget.Clickable, icon uikit.Icon, active, enabled bool, description string, action func()) layout.Dimensions {
	if enabled && btn.Clicked(gtx) && action != nil {
		action()
	}
	btnGtx := gtx
	if !enabled {
		btnGtx = btnGtx.Disabled()
	}
	size := btnGtx.Dp(sidebarToolbarButtonSize)
	btnGtx.Constraints.Min = image.Pt(size, size)
	btnGtx.Constraints.Max = image.Pt(size, size)
	bg := color.NRGBA{}
	fg := c.view.Chrome.Colors.OnSurfaceVariant
	if !enabled {
		fg = c.view.Chrome.Colors.OutlineVariant
	} else if active {
		bg = c.view.Chrome.Colors.PrimaryContainer
		fg = c.view.Chrome.Colors.OnPrimaryContainer
	} else if btn.Pressed() {
		bg = c.view.Chrome.Colors.SurfaceContainerHighest
		fg = c.view.Chrome.Colors.OnSurface
	} else if btn.Hovered() {
		bg = c.view.Chrome.Colors.SurfaceContainerHigh
		fg = c.view.Chrome.Colors.OnSurface
	}
	semantic.Button.Add(btnGtx.Ops)
	semantic.EnabledOp(enabled).Add(btnGtx.Ops)
	semantic.DescriptionOp(description).Add(btnGtx.Ops)
	dims := btn.Layout(btnGtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(size, size)
		gtx.Constraints.Max = image.Pt(size, size)
		return c.view.Chrome.RoundedSurface(gtx, uikit.ShapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.view.Chrome.ActionIcon(gtx, icon, 15, fg)
			})
		})
	})
	if enabled && btnGtx.Focused(btn) {
		widget.Border{Color: c.view.Chrome.Colors.Primary, CornerRadius: uikit.ShapeSmall, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: dims.Size}
		})
	}
	return dims
}

func (c *Component) layoutFilterMenu(gtx layout.Context, current string) layout.Dimensions {
	options := []struct {
		mode  string
		label string
	}{
		{"all", "All conversations"},
		{"pinned", "Pinned"},
		{"running", "Running"},
	}
	for _, option := range options {
		btn := c.FilterOptionButton(option.mode)
		if btn.Clicked(gtx) {
			if c.view.Actions.SetFilterMode != nil {
				c.view.Actions.SetFilterMode(option.mode)
			}
			c.filterMenuOpen = false
		}
	}
	return c.view.Chrome.BorderSurface(gtx, uikit.ShapeMedium, c.view.Chrome.Colors.SurfaceContainerHigh, c.view.Chrome.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 4, Bottom: 4, Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			children := make([]layout.FlexChild, 0, len(options))
			for _, option := range options {
				option := option
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					btn := c.FilterOptionButton(option.mode)
					active := option.mode == current
					return c.layoutMenuRow(gtx, btn, option.label, active, false, sidebarFilterMenuRowHeight, "Filter conversations: "+option.label)
				}))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
	})
}

func (c *Component) layoutSidebarSearch(gtx layout.Context, rows []Row) layout.Dimensions {
	for {
		evt, ok := gtx.Event(key.Filter{Focus: (&c.searchEditor), Name: key.NameEscape})
		if !ok {
			break
		}
		if e, ok := evt.(key.Event); ok && e.State == key.Press {
			c.searchEditor.SetText("")
			c.searchExpanded = false
			gtx.Execute(key.FocusCmd{Tag: nil})
		}
	}
	for {
		evt, ok := gtx.Event(key.Filter{Focus: (&c.searchEditor), Name: key.NameReturn})
		if !ok {
			break
		}
		if e, ok := evt.(key.Event); ok && e.State == key.Press {
			for _, r := range rows {
				if r.Kind == SessionRow {
					c.view.Actions.SelectSession(r.AgentID, r.SessionID)
					c.searchEditor.SetText("")
					c.searchExpanded = false
					gtx.Execute(key.FocusCmd{Tag: nil})
					break
				}
			}
		}
	}
	for {
		evt, ok := gtx.Event(key.Filter{Focus: (&c.searchEditor), Name: key.NameDownArrow})
		if !ok {
			break
		}
		if e, ok := evt.(key.Event); ok && e.State == key.Press {
			for _, r := range rows {
				if r.Kind == SessionRow {
					widgetKey := r.SessionKey
					if widgetKey == "" {
						widgetKey = SessionWidgetKey(r.SessionID, r.AgentID)
					}
					btn := c.SessionButton(widgetKey)
					gtx.Execute(key.FocusCmd{Tag: btn})
					break
				}
			}
		}
	}
	if c.SearchClearButton().Clicked(gtx) {
		c.searchEditor.SetText("")
	}

	gtx.Constraints.Min.Y = gtx.Dp(28)
	isFocused := gtx.Focused(&c.searchEditor)
	borderColor := color.NRGBA{}
	borderWidth := 0
	iconColor := c.view.Chrome.Colors.OnSurfaceVariant
	if isFocused {
		borderColor = c.view.Chrome.Colors.Primary
		borderWidth = 1
		iconColor = c.view.Chrome.Colors.Primary
	}

	return c.view.Chrome.BorderSurface(gtx, uikit.ShapeMedium, c.view.Chrome.Colors.SurfaceContainerHigh, borderColor, borderWidth, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 4, Bottom: 4, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return c.view.Chrome.ActionIcon(gtx, uikit.IconSearch, 14, iconColor)
					})
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					ed := material.Editor(c.view.Chrome.Material, &c.searchEditor, "Search all conversations…")
					ed.TextSize = uikit.TextBodySmall
					ed.Color = c.view.Chrome.Colors.OnSurface
					ed.HintColor = c.view.Chrome.Colors.OnSurfaceVariant
					return ed.Layout(gtx)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if c.searchEditor.Text() != "" {
						return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							semantic.Button.Add(gtx.Ops)
							semantic.DescriptionOp("Clear conversation search").Add(gtx.Ops)
							return c.layoutMiniIconButton(gtx, c.SearchClearButton(), "×", c.view.Chrome.Colors.OnSurfaceVariant)
						})
					}
					return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return c.view.Chrome.Label(gtx, "Esc", uikit.TextLabelSmall, font.Normal, c.view.Chrome.Colors.Outline, 1)
					})
				}),
			)
		})
	})
}

type rowNavContext struct {
	rows  []Row
	index int
}

func (c *Component) layoutPinnedHeaderRow(gtx layout.Context, row Row) layout.Dimensions {
	button := c.PinnedButton()
	if button.Clicked(gtx) {
		c.TogglePinned()
	}
	chevronKind := uikit.IconChevronDown
	if c.PinnedCollapsed() {
		chevronKind = uikit.IconChevronRight
	}
	return uikit.Inset{Top: 4, Bottom: 2, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = gtx.Dp(sidebarPinnedHeaderHeight)
			background := color.NRGBA{}
			foreground := c.view.Chrome.Colors.OnSurfaceVariant
			if button.Hovered() {
				background = c.view.Chrome.Colors.SurfaceContainerHigh
				foreground = c.view.Chrome.Colors.OnSurface
			}
			return c.view.Chrome.RoundedSurface(gtx, uikit.ShapeSmall, background, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 4, Bottom: 4, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return c.view.Chrome.ActionIcon(gtx, chevronKind, RowGlyphSize, c.view.Chrome.Colors.OnSurfaceVariant)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return c.view.Chrome.ActionIcon(gtx, uikit.IconStar, RowGlyphSize, c.view.Chrome.Colors.Primary)
							})
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return c.view.Chrome.Label(gtx, "Pinned", uikit.TextLabelSmall, font.SemiBold, foreground, 1)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if row.SessionCount > 0 {
								return c.layoutCountPill(gtx, row.SessionCount)
							}
							return layout.Dimensions{}
						}),
					)
				})
			})
		})
	})
}

func (c *Component) layoutProjectHeaderRow(gtx layout.Context, row Row, activeProjectID string) layout.Dimensions {
	button := c.ProjectHeaderButton(row.ProjectID)
	if button.Clicked(gtx) {
		c.ToggleProject(row.ProjectID)
		c.filterMenuOpen = false
		c.projectMenuOpen = false
	}
	expanded := c.ProjectExpanded(row.ProjectID)
	chevron := uikit.IconChevronRight
	if expanded {
		chevron = uikit.IconChevronDown
	}
	background := color.NRGBA{}
	foreground := c.view.Chrome.Colors.OnSurfaceVariant
	if row.ProjectID == activeProjectID {
		foreground = c.view.Chrome.Colors.OnSurface
	}
	if button.Hovered() || button.Pressed() {
		background = c.view.Chrome.Colors.SurfaceContainerHigh
		foreground = c.view.Chrome.Colors.OnSurface
	}
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(fmt.Sprintf("Toggle project %s, %d conversations", row.ProjectName, row.SessionCount)).Add(gtx.Ops)
	return uikit.Inset{Top: 4, Bottom: 2, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = gtx.Dp(28)
			return c.view.Chrome.RoundedSurface(gtx, uikit.ShapeSmall, background, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 4, Bottom: 4, Left: 6, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return c.view.Chrome.ActionIcon(gtx, chevron, 12, c.view.Chrome.Colors.OnSurfaceVariant)
							})
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return c.view.Chrome.Label(gtx, row.ProjectName, uikit.TextLabelSmall, font.SemiBold, foreground, 1)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return c.layoutCountPill(gtx, row.SessionCount)
						}),
					)
				})
			})
		})
	})
}

func (c *Component) layoutSidebarRow(gtx layout.Context, row Row, state desktopstate.State, nav ...rowNavContext) layout.Dimensions {
	if row.Kind == PinnedHeaderRow {
		return c.layoutPinnedHeaderRow(gtx, row)
	}
	if row.Kind == ProjectHeaderRow {
		return c.layoutProjectHeaderRow(gtx, row, activeProjectID(state))
	}

	widgetKey := row.SessionKey
	if widgetKey == "" {
		widgetKey = SessionWidgetKey(row.SessionID, row.AgentID)
	}
	button := c.SessionButton(widgetKey)
	pinBtn := c.PinButton(widgetKey)
	menuBtn := c.MenuButton(widgetKey)
	selected := state.ActiveSessionID == row.SessionID && (state.ActiveAgentID == "" || state.ActiveAgentID == row.AgentID)
	isRenaming := c.interaction.EditingSessionID == row.SessionID && c.interaction.EditingAgentID == row.AgentID

	if pinBtn.Clicked(gtx) {
		c.view.Actions.TogglePin(row.AgentID, row.SessionID)
	} else if menuBtn.Clicked(gtx) {
		c.interaction.MenuSessionID = row.SessionID
		c.interaction.MenuAgentID = row.AgentID
		c.interaction.MenuSessionTitle = row.Title
		c.projectMenuOpen = false
		c.filterMenuOpen = false
	} else if button.Clicked(gtx) {
		c.lastEnsuredSessionID = row.SessionID
		c.view.Actions.SelectSession(row.AgentID, row.SessionID)
	}

	for {
		evt, ok := gtx.Event(key.Filter{Focus: button, Name: key.NameDeleteBackward})
		if !ok {
			break
		}
		if e, ok := evt.(key.Event); ok && e.State == key.Press {
			c.interaction.DeletingSessionID = row.SessionID
			c.interaction.DeletingAgentID = row.AgentID
			c.interaction.DeletingSessionTitle = row.Title
		}
	}
	if len(nav) > 0 {
		allRows := nav[0].rows
		currentIndex := nav[0].index
		for {
			evt, ok := gtx.Event(key.Filter{Focus: button, Name: key.NameDownArrow})
			if !ok {
				break
			}
			if e, ok := evt.(key.Event); ok && e.State == key.Press {
				for i := currentIndex + 1; i < len(allRows); i++ {
					if allRows[i].Kind == SessionRow {
						targetKey := allRows[i].SessionKey
						if targetKey == "" {
							targetKey = SessionWidgetKey(allRows[i].SessionID, allRows[i].AgentID)
						}
						gtx.Execute(key.FocusCmd{Tag: c.SessionButton(targetKey)})
						break
					}
				}
			}
		}
		for {
			evt, ok := gtx.Event(key.Filter{Focus: button, Name: key.NameUpArrow})
			if !ok {
				break
			}
			if e, ok := evt.(key.Event); ok && e.State == key.Press {
				foundPrev := false
				for i := currentIndex - 1; i >= 0; i-- {
					if allRows[i].Kind == SessionRow {
						targetKey := allRows[i].SessionKey
						if targetKey == "" {
							targetKey = SessionWidgetKey(allRows[i].SessionID, allRows[i].AgentID)
						}
						gtx.Execute(key.FocusCmd{Tag: c.SessionButton(targetKey)})
						foundPrev = true
						break
					}
				}
				if !foundPrev {
					c.searchExpanded = true
					gtx.Execute(key.FocusCmd{Tag: &c.searchEditor})
				}
			}
		}
	}

	if isRenaming {
		for {
			evt, ok := gtx.Event(key.Filter{Focus: c.RenameEditor(), Name: key.NameReturn})
			if !ok {
				break
			}
			if e, ok := evt.(key.Event); ok && e.State == key.Press {
				newTitle := strings.TrimSpace(c.RenameEditor().Text())
				c.interaction.EditingSessionID = ""
				c.view.Actions.RenameSession(row.AgentID, row.SessionID, newTitle)
			}
		}
		for {
			evt, ok := gtx.Event(key.Filter{Focus: c.RenameEditor(), Name: key.NameEscape})
			if !ok {
				break
			}
			if e, ok := evt.(key.Event); ok && e.State == key.Press {
				c.interaction.EditingSessionID = ""
			}
		}
		if c.RenameConfirmButton().Clicked(gtx) {
			newTitle := strings.TrimSpace(c.RenameEditor().Text())
			c.interaction.EditingSessionID = ""
			c.view.Actions.RenameSession(row.AgentID, row.SessionID, newTitle)
		}
		if c.RenameCancelButton().Clicked(gtx) {
			c.interaction.EditingSessionID = ""
		}
	}

	subtitle := SessionSubtitle(row, gtx.Now)
	statusLabel := StatusLabel(row.Status)
	isFocused := gtx.Focused(button)

	return uikit.Inset{Top: 1, Bottom: 1, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		dims := button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = gtx.Dp(sidebarSessionRowMinHeight - 2)
			semantic.Button.Add(gtx.Ops)
			semantic.SelectedOp(selected).Add(gtx.Ops)
			description := row.Title
			if subtitle != "" {
				description += ", " + subtitle
			}
			if statusLabel != "" {
				description += ", " + statusLabel
			}
			semantic.DescriptionOp(description).Add(gtx.Ops)
			isActionHovered := pinBtn.Hovered() || menuBtn.Hovered()
			targetHover := float32(0)
			if button.Hovered() || isFocused || isActionHovered {
				targetHover = 1
			}
			hoverT := c.Transition(gtx, "hover:"+widgetKey, targetHover, 160*time.Millisecond)

			targetActive := float32(0)
			if selected {
				targetActive = 1
			}
			activeT := c.Transition(gtx, "active:"+widgetKey, targetActive, 160*time.Millisecond)

			var background color.NRGBA
			if activeT > 0 && hoverT > 0 {
				baseActive := uikit.WithAlpha(c.view.Chrome.Colors.SurfaceContainerHigh, activeT)
				background = uikit.InterpolateColor(baseActive, c.view.Chrome.Colors.SurfaceContainerHighest, hoverT*activeT)
			} else if activeT > 0 {
				background = uikit.WithAlpha(c.view.Chrome.Colors.SurfaceContainerHigh, activeT)
			} else if hoverT > 0 {
				background = uikit.WithAlpha(c.view.Chrome.Colors.SurfaceContainerHigh, hoverT)
			}
			if button.Pressed() {
				background = c.view.Chrome.Colors.SurfaceContainerHighest
			}

			foreground := c.view.Chrome.Colors.OnSurface
			metaColor := c.view.Chrome.Colors.OnSurfaceVariant
			return c.view.Chrome.RoundedSurface(gtx, uikit.ShapeMedium, background, func(gtx layout.Context) layout.Dimensions {
				innerInset := uikit.Inset{Top: 4, Bottom: 4, Left: 8, Right: 2}
				if row.Nested {
					innerInset.Left = 16
				}
				if isRenaming {
					dims := innerInset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								ed := material.Editor(c.view.Chrome.Material, c.RenameEditor(), "Session title…")
								ed.TextSize = uikit.TextBodySmall
								ed.Color = foreground
								ed.HintColor = metaColor
								return ed.Layout(gtx)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return c.layoutMiniIconButton(gtx, c.RenameConfirmButton(), "✓", c.view.Chrome.Colors.Primary)
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return c.layoutMiniIconButton(gtx, c.RenameCancelButton(), "✕", c.view.Chrome.Colors.OnSurfaceVariant)
								})
							}),
						)
					})
					return dims
				}

				weight := font.Normal
				if selected || activeT >= 0.5 {
					weight = font.SemiBold
				}
				dims := innerInset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return c.layoutStatusDot(gtx, row.Status)
							})
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return c.view.Chrome.Label(gtx, row.Title, uikit.TextBodySmall, weight, foreground, 1)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							badge := agentBadgeLabel(row)
							if badge == "" {
								return layout.Dimensions{}
							}
							return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return c.layoutAgentBadge(gtx, badge)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if !row.ShowProject || strings.TrimSpace(row.ProjectName) == "" {
								return layout.Dimensions{}
							}
							return uikit.Inset{Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return c.view.Chrome.Label(gtx, row.ProjectName, uikit.TextLabelSmall, font.Normal, metaColor, 1)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							slotWidth := gtx.Dp(sidebarRowActionSlotWidth)
							slotHeight := gtx.Dp(24)
							gtx.Constraints.Min.X = slotWidth
							gtx.Constraints.Max.X = slotWidth
							if hoverT <= 0 && !row.Pinned && subtitle == "" {
								return layout.Dimensions{Size: image.Pt(slotWidth, slotHeight)}
							}
							pinTint := c.view.Chrome.Colors.OnSurfaceVariant
							pinDesc := "Pin conversation"
							if row.Pinned {
								pinTint = c.view.Chrome.Colors.Primary
								pinDesc = "Unpin conversation"
							}
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.End}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if hoverT > 0 || subtitle == "" || row.Pinned {
										return layout.Dimensions{}
									}
									return uikit.Inset{Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return c.view.Chrome.Label(gtx, subtitle, uikit.TextLabelSmall, font.Normal, metaColor, 1)
									})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if row.Pinned {
										return c.layoutRowAction(gtx, pinBtn, uikit.IconStar, pinTint, pinDesc)
									}
									if hoverT <= 0 {
										return layout.Dimensions{}
									}
									stack := paint.PushOpacity(gtx.Ops, hoverT)
									dims := c.layoutRowAction(gtx, pinBtn, uikit.IconStar, pinTint, pinDesc)
									stack.Pop()
									return dims
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if hoverT <= 0 {
										return layout.Dimensions{}
									}
									stack := paint.PushOpacity(gtx.Ops, hoverT)
									dims := c.layoutRowAction(gtx, menuBtn, uikit.IconKebab, c.view.Chrome.Colors.OnSurfaceVariant, "Conversation actions")
									stack.Pop()
									return dims
								}),
							)
						}),
					)
				})

				if activeT > 0 {
					barWidth := gtx.Dp(3)
					barInsetY := gtx.Dp(4)
					fullHeight := dims.Size.Y - (barInsetY * 2)
					curHeight := int(float32(fullHeight)*activeT + 0.5)
					if curHeight > 0 {
						radius := barWidth / 2
						if radius < 1 {
							radius = 1
						}
						centerY := barInsetY + fullHeight/2
						topY := centerY - curHeight/2
						bottomY := topY + curHeight
						barRect := image.Rect(gtx.Dp(2), topY, gtx.Dp(2)+barWidth, bottomY)
						stack := clip.RRect{
							Rect: barRect,
							SE:   radius,
							SW:   radius,
							NW:   radius,
							NE:   radius,
						}.Push(gtx.Ops)
						paint.Fill(gtx.Ops, uikit.WithAlpha(c.view.Chrome.Colors.Primary, activeT))
						stack.Pop()
					}
				}
				return dims
			})
		})
		if isFocused {
			widget.Border{Color: c.view.Chrome.Colors.Primary, CornerRadius: uikit.ShapeMedium, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: dims.Size}
			})
		}
		return dims
	})
}

func (c *Component) layoutStatusDot(gtx layout.Context, status string) layout.Dimensions {
	dot := c.statusDotColor(status)
	return c.view.Chrome.RoundedSurface(gtx, uikit.ShapeFull, dot, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(gtx.Dp(6), gtx.Dp(6))
		gtx.Constraints.Max = image.Pt(gtx.Dp(6), gtx.Dp(6))
		return layout.Dimensions{Size: gtx.Constraints.Min}
	})
}

func (c *Component) statusDotColor(status string) color.NRGBA {
	switch desktopstate.TaskStatus(status) {
	case desktopstate.TaskRunning:
		return c.view.Chrome.Colors.Primary
	case desktopstate.TaskWaitingPermission, desktopstate.TaskWaitingUser:
		return c.view.Chrome.Colors.OnWarningContainer
	case desktopstate.TaskCompleted:
		return c.view.Chrome.Colors.OnSuccessContainer
	case desktopstate.TaskFailed:
		return c.view.Chrome.Colors.OnErrorContainer
	default:
		return c.view.Chrome.Colors.Outline
	}
}

// computeActionMenuTop anchors the action menu just below its session row,
// clamped inside the sidebar body so it never spills into the footer.
func (c *Component) computeActionMenuTop(gtx layout.Context, rows []Row, headerHeight int) int {
	if headerHeight <= 0 {
		headerHeight = gtx.Dp(56)
	}
	rowHeight := gtx.Dp(sidebarSessionRowMinHeight)
	top := headerHeight + gtx.Dp(8)
	index := -1
	for i, row := range rows {
		if row.Kind != SessionRow || row.SessionID != c.interaction.MenuSessionID {
			continue
		}
		if c.interaction.MenuAgentID == "" || row.AgentID == c.interaction.MenuAgentID {
			index = i
			break
		}
	}
	if index >= 0 {
		offset := 0
		for i := 0; i <= index && i < len(rows); i++ {
			height := rowHeight
			if rows[i].Kind != SessionRow {
				height = gtx.Dp(32)
			}
			if i < c.list.Position.First {
				continue
			}
			offset += height
		}
		top = headerHeight + offset - c.list.Position.Offset + gtx.Dp(4)
	}
	panelHeight := gtx.Dp(118)
	minTop := headerHeight + gtx.Dp(4)
	maxTop := gtx.Constraints.Max.Y - panelHeight - gtx.Dp(44)
	if top > maxTop {
		top = maxTop
	}
	if top < minTop {
		top = minTop
	}
	return top
}

func (c *Component) layoutActionMenu(gtx layout.Context) layout.Dimensions {
	if c.ActionMenuScrim().Clicked(gtx) {
		c.closeActionMenu()
	}
	for {
		evt, ok := gtx.Event(key.Filter{Name: key.NameEscape})
		if !ok {
			break
		}
		if e, ok := evt.(key.Event); ok && e.State == key.Press {
			c.closeActionMenu()
		}
	}
	if c.ActionMenuRenameButton().Clicked(gtx) {
		id, agentID := c.interaction.MenuSessionID, c.interaction.MenuAgentID
		title := c.interaction.MenuSessionTitle
		c.closeActionMenu()
		c.interaction.EditingSessionID = id
		c.interaction.EditingAgentID = agentID
		c.RenameEditor().SetText(title)
		c.RenameEditor().SetCaret(len(title), len(title))
		gtx.Execute(key.FocusCmd{Tag: c.RenameEditor()})
	}
	if c.ActionMenuDeleteButton().Clicked(gtx) {
		id, agentID := c.interaction.MenuSessionID, c.interaction.MenuAgentID
		title := c.interaction.MenuSessionTitle
		c.closeActionMenu()
		c.interaction.DeletingSessionID = id
		c.interaction.DeletingAgentID = agentID
		c.interaction.DeletingSessionTitle = title
	}
	if !c.HasActionMenu() {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}

	return layout.Stack{Alignment: layout.NW}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, color.NRGBA{A: 90}, clip.Rect{Max: gtx.Constraints.Max}.Op())
			return c.ActionMenuScrim().Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: gtx.Constraints.Max}
			})
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			top := c.actionMenuTop
			if top <= 0 {
				top = gtx.Dp(64)
			}
			return uikit.Inset{Top: gtx.Metric.PxToDp(top), Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if gtx.Constraints.Max.X > 0 {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
				}
				return c.view.Chrome.BorderSurface(gtx, uikit.ShapeMedium, c.view.Chrome.Colors.SurfaceContainerHigh, c.view.Chrome.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 8, Bottom: 8, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Bottom: 6, Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return c.view.Chrome.Label(gtx, c.interaction.MenuSessionTitle, uikit.TextLabelSmall, font.SemiBold, c.view.Chrome.Colors.OnSurfaceVariant, 1)
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return c.layoutMenuRow(gtx, c.ActionMenuRenameButton(), "Rename", false, false, sidebarActionMenuRowHeight, "Rename conversation")
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return c.layoutMenuRow(gtx, c.ActionMenuDeleteButton(), "Delete", false, true, sidebarActionMenuRowHeight, "Delete conversation")
							}),
						)
					})
				})
			})
		}),
	)
}

func (c *Component) layoutMenuRow(gtx layout.Context, button *widget.Clickable, label string, active, danger bool, height unit.Dp, description string) layout.Dimensions {
	gtx.Constraints.Min.Y = gtx.Dp(height)
	background := color.NRGBA{}
	foreground := c.view.Chrome.Colors.OnSurface
	if danger {
		foreground = c.view.Chrome.Colors.OnErrorContainer
	}
	if active {
		background = c.view.Chrome.Colors.PrimaryContainer
		foreground = c.view.Chrome.Colors.OnPrimaryContainer
	} else if button.Pressed() {
		background = c.view.Chrome.Colors.SurfaceContainerHighest
	} else if button.Hovered() {
		background = c.view.Chrome.Colors.SurfaceContainerHighest
	}
	semantic.Button.Add(gtx.Ops)
	semantic.SelectedOp(active).Add(gtx.Ops)
	semantic.DescriptionOp(description).Add(gtx.Ops)
	return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = gtx.Dp(height)
		return c.view.Chrome.RoundedSurface(gtx, uikit.ShapeSmall, background, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						weight := font.Medium
						if active {
							weight = font.SemiBold
						}
						return c.view.Chrome.Label(gtx, label, uikit.TextLabelSmall, weight, foreground, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !active {
							return layout.Dimensions{}
						}
						return c.view.Chrome.ActionIcon(gtx, uikit.IconCheck, 12, foreground)
					}),
				)
			})
		})
	})
}

func (c *Component) closeActionMenu() {
	c.interaction.MenuSessionID = ""
	c.interaction.MenuAgentID = ""
	c.interaction.MenuSessionTitle = ""
}

// layoutRowAction renders one hover-revealed session action as a compact icon
// button. The tint is kept on hover so destructive and pinned states stay
// legible instead of collapsing to a generic surface color.
func (c *Component) layoutRowAction(gtx layout.Context, button *widget.Clickable, icon uikit.Icon, tint color.NRGBA, description string) layout.Dimensions {
	background := color.NRGBA{}
	if button.Hovered() {
		background = c.view.Chrome.Colors.SurfaceContainerHighest
	}
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(description).Add(gtx.Ops)
	return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(gtx.Dp(24), gtx.Dp(24))
		gtx.Constraints.Max = image.Pt(gtx.Dp(24), gtx.Dp(24))
		return c.view.Chrome.RoundedSurface(gtx, uikit.ShapeSmall, background, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.view.Chrome.ActionIcon(gtx, icon, 12, tint)
			})
		})
	})
}

// agentBadgeLabel returns the compact agent identity badge for a session row.
// The default agent has no badge so rows stay quiet unless ownership matters.
func agentBadgeLabel(row Row) string {
	agentID := strings.TrimSpace(row.AgentID)
	if agentID == "" || agentID == "protonman" || agentID == "universal" {
		return ""
	}
	switch strings.ToLower(agentID) {
	case "strength":
		return "STR"
	case "agility":
		return "AGI"
	case "intelligence":
		return "INT"
	}
	name := strings.TrimSpace(row.Subtitle)
	if name == "" {
		name = agentID
	}
	switch strings.ToLower(name) {
	case "strength", "strength agent":
		return "STR"
	case "agility", "agility agent":
		return "AGI"
	case "intelligence", "intelligence agent":
		return "INT"
	case "protonman", "universal":
		return ""
	}
	const maxBadgeLen = 14
	runes := []rune(name)
	if len(runes) > maxBadgeLen {
		return string(runes[:maxBadgeLen-1]) + "…"
	}
	return name
}

func (c *Component) layoutAgentBadge(gtx layout.Context, label string) layout.Dimensions {
	bg := c.view.Chrome.Colors.SecondaryContainer
	fg := c.view.Chrome.Colors.OnSecondaryContainer
	switch label {
	case "STR":
		bg = c.view.Chrome.Colors.StrengthContainer
		fg = c.view.Chrome.Colors.OnStrengthContainer
	case "AGI":
		bg = c.view.Chrome.Colors.AgilityContainer
		fg = c.view.Chrome.Colors.OnAgilityContainer
	case "INT":
		bg = c.view.Chrome.Colors.IntelligenceContainer
		fg = c.view.Chrome.Colors.OnIntelligenceContainer
	}
	return c.view.Chrome.RoundedSurface(gtx, uikit.ShapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 1, Bottom: 1, Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return c.view.Chrome.Label(gtx, label, uikit.TextLabelSmall, font.Medium, fg, 1)
		})
	})
}

func (c *Component) layoutMiniIconButton(gtx layout.Context, button *widget.Clickable, label string, normalColor color.NRGBA) layout.Dimensions {
	background := color.NRGBA{}
	foreground := normalColor
	if button.Hovered() {
		background = c.view.Chrome.Colors.SurfaceContainerHighest
		foreground = c.view.Chrome.Colors.OnSurface
	}
	dims := button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(gtx.Dp(24), gtx.Dp(24))
		gtx.Constraints.Max = image.Pt(gtx.Dp(24), gtx.Dp(24))
		return c.view.Chrome.RoundedSurface(gtx, uikit.ShapeSmall, background, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if label == "✕" || label == "×" {
					return c.view.Chrome.ActionIcon(gtx, uikit.IconClose, 12, foreground)
				}
				if label == "✓" {
					return c.view.Chrome.ActionIcon(gtx, uikit.IconCheck, 12, foreground)
				}
				return c.view.Chrome.Label(gtx, label, uikit.TextLabelSmall, font.Bold, foreground, 1)
			})
		})
	})
	return dims
}

func projectMonogram(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return "PR"
	}
	tokens := strings.FieldsFunc(title, func(r rune) bool {
		return r == '-' || r == '_' || r == '.' || r == ' ' || r == '/'
	})
	if len(tokens) >= 2 {
		first := []rune(tokens[0])
		last := []rune(tokens[len(tokens)-1])
		if len(first) > 0 && len(last) > 0 {
			return strings.ToUpper(string(first[0]) + string(last[0]))
		}
	}
	runes := []rune(title)
	if len(runes) == 1 {
		return strings.ToUpper(string(runes[0]) + string(runes[0]))
	}
	if len(runes) >= 2 {
		return strings.ToUpper(string(runes[:2]))
	}
	return strings.ToUpper(title)
}

func (c *Component) layoutProjectMonogram(gtx layout.Context, monogram string, activeT float32) layout.Dimensions {
	bg := uikit.InterpolateColor(c.view.Chrome.Colors.SurfaceContainerHigh, c.view.Chrome.Colors.PrimaryContainer, activeT)
	fg := uikit.InterpolateColor(c.view.Chrome.Colors.OnSurfaceVariant, c.view.Chrome.Colors.OnPrimaryContainer, activeT)
	return c.view.Chrome.RoundedSurface(gtx, uikit.ShapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(gtx.Dp(18), gtx.Dp(18))
		gtx.Constraints.Max = image.Pt(gtx.Dp(18), gtx.Dp(18))
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return c.view.Chrome.Label(gtx, monogram, uikit.TextLabelSmall, font.Bold, fg, 1)
		})
	})
}

func (c *Component) layoutCountPill(gtx layout.Context, count int) layout.Dimensions {
	return uikit.Inset{Right: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return c.view.Chrome.Label(gtx, fmt.Sprintf("%d", count), uikit.TextLabelSmall, font.Normal, c.view.Chrome.Colors.OnSurfaceVariant, 1)
	})
}

func (c *Component) clearDeleteTarget() {
	c.interaction.DeletingSessionID = ""
	c.interaction.DeletingAgentID = ""
	c.interaction.DeletingSessionTitle = ""
}

func (c *Component) layoutDeleteModal(gtx layout.Context) layout.Dimensions {
	if c.DeleteCancelButton().Clicked(gtx) || c.DeleteScrim().Clicked(gtx) {
		c.clearDeleteTarget()
	}

	for {
		evt, ok := gtx.Event(key.Filter{Name: key.NameEscape})
		if !ok {
			break
		}
		if e, ok := evt.(key.Event); ok && e.State == key.Press {
			c.clearDeleteTarget()
		}
	}
	for {
		evt, ok := gtx.Event(key.Filter{Name: key.NameReturn})
		if !ok {
			break
		}
		if e, ok := evt.(key.Event); ok && e.State == key.Press {
			id := c.interaction.DeletingSessionID
			agentID := c.interaction.DeletingAgentID
			c.clearDeleteTarget()
			if c.view.Actions.DeleteSession != nil && id != "" {
				c.view.Actions.DeleteSession(agentID, id)
			}
		}
	}

	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, color.NRGBA{R: 0, G: 0, B: 0, A: 160}, clip.Rect{Max: gtx.Constraints.Max}.Op())
			return c.DeleteScrim().Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: gtx.Constraints.Max}
			})
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Dp(380)
			gtx.Constraints.Max.X = gtx.Dp(440)
			return c.view.Chrome.BorderSurface(gtx, uikit.ShapeExtraLarge, c.view.Chrome.Colors.SurfaceContainerHigh, c.view.Chrome.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 20, Bottom: 20, Left: 20, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return c.view.Chrome.Label(gtx, "Delete Session", uikit.TextTitleMedium, font.Bold, c.view.Chrome.Colors.OnSurface, 1)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 8, Bottom: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								msg := fmt.Sprintf("Are you sure you want to delete %q? This will delete all conversation turns and cannot be undone.", c.interaction.DeletingSessionTitle)
								return c.view.Chrome.Label(gtx, msg, uikit.TextBodyMedium, font.Normal, c.view.Chrome.Colors.OnSurfaceVariant, 3)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceEnd}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return c.view.Chrome.Button(gtx, c.DeleteCancelButton(), "Cancel", true, func() {
											c.clearDeleteTarget()
										})
									})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return c.view.Chrome.DangerButton(gtx, c.DeleteConfirmButton(), "Delete", true, func() {
										id := c.interaction.DeletingSessionID
										agentID := c.interaction.DeletingAgentID
										c.clearDeleteTarget()
										if c.view.Actions.DeleteSession != nil && id != "" {
											c.view.Actions.DeleteSession(agentID, id)
										}
									})
								}),
							)
						}),
					)
				})
			})
		}),
	)
}
