//go:build desktop || desktop_gio

package shell

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	settingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/settings"
	sidebarcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/sidebar"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

// Shell chrome layout for the new reference set: full-width titlebar,
// 236dp sidebar with Projects/Sessions and Settings-only footer, conversation
// header breadcrumb, and the split editor workspace pane.

const (
	mainTitleBarHeight          = unit.Dp(44)
	mainTitleBarMacOSLeftInset  = unit.Dp(90)
	mainTitleBarMacOSRightInset = unit.Dp(16)
)

func centerRowVertically(gtx layout.Context, w layout.Widget) layout.Dimensions {
	return layout.Stack{Alignment: layout.W}.Layout(gtx, layout.Stacked(w))
}

func (s *Shell) mainTitleBarBackground() color.NRGBA {
	if s.theme.Colors.Surface.R < 0x80 {
		return s.theme.Colors.SurfaceContainerLowest
	}
	return s.theme.Colors.SurfaceDim
}

func (s *Shell) layoutMainTitleBar(gtx layout.Context, snapshot controller.Snapshot, windowWidth unit.Dp) layout.Dimensions {
	height := gtx.Dp(mainTitleBarHeight)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = height
			gtx.Constraints.Max.Y = height
			paint.FillShape(gtx.Ops, s.mainTitleBarBackground(), clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, height)}.Op())
			leftInset := unit.Dp(16)
			rightInset := unit.Dp(10)
			if s.windowChrome == WindowChromeMacOS {
				leftInset = mainTitleBarMacOSLeftInset
				rightInset = mainTitleBarMacOSRightInset
			}
			return uikit.Inset{Left: leftInset, Right: rightInset}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Stack{Alignment: layout.W}.Layout(gtx, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					children := make([]layout.FlexChild, 0, 4)
					children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
						s.layoutWindowDragRegion(gtx, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.Y)})
						session, ok := selectedSession(snapshot.State)
						title, workspace := "Session workspace", "trailhead"
						if ok {
							title = strings.TrimSpace(session.Title)
							if title == "" {
								title = "Session workspace"
							}
							workspace = strings.TrimSpace(session.WorkspaceName)
							if project := projectDisplayName(snapshot.State, session.ProjectID); project != "" {
								workspace = project
							}
							if workspace == "" {
								workspace = strings.TrimSpace(session.Workspace)
							}
							if workspace == "" {
								workspace = "Workspace"
							}
						}
						if s.projectSettingsOpen {
							title = "Project settings"
							if name := projectDisplayName(snapshot.State, s.projectSettingsProjectID); name != "" {
								workspace = name
							}
						}
						if s.sshConnectOpen {
							title = "SSH Connect"
							if name := projectDisplayName(snapshot.State, selectedProjectID(snapshot.State)); name != "" {
								workspace = name
							} else if workspace == "" || workspace == "trailhead" {
								workspace = "Workspace"
							}
						}
						// Stack drops Min.Y=44dp so the breadcrumb text centers vertically
						// on the titlebar midline alongside the traffic lights and status dot.
						return layout.Stack{Alignment: layout.W}.Layout(gtx, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return s.layoutFixedLineLabel(gtx, compactInspectorText(workspace, 28), textLabelMedium, unit.Sp(17), font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutFixedLineLabel(gtx, "/", textLabelMedium, unit.Sp(17), font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
									})
								}),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return s.layoutFixedLineLabel(gtx, title, textLabelMedium, unit.Sp(17), font.Medium, s.theme.Colors.OnSurface, 1)
								}),
							)
						}))
					}))
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						statusRight := unit.Dp(4)
						if s.windowChrome == WindowChromeMacOS && snapshot.AuthState != "unauthenticated" {
							statusRight = 0
						}
						return uikit.Inset{Right: statusRight}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							if session, ok := selectedSession(snapshot.State); ok && controller.SessionBusy(session.Status) {
								return s.layoutWorkingStatus(gtx)
							}
							return s.layoutConnectionPill(gtx, snapshot)
						})
					}))
					if snapshot.AuthState == "unauthenticated" {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 6}.Layout(gtx, s.layoutTopBarSignIn)
						}))
					}
					if s.windowChrome != WindowChromeMacOS {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 6}.Layout(gtx, s.layoutWindowControls)
						}))
					}
					return centerRowVertically(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
					})
				}))
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutHorizontalDivider(gtx)
		}),
	)
}

func (s *Shell) layoutConversationHeader(gtx layout.Context, session desktopstate.SessionState, snapshot controller.Snapshot) layout.Dimensions {
	height := gtx.Dp(unit.Dp(48))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = height
			gtx.Constraints.Max.Y = height
			paint.FillShape(gtx.Ops, s.theme.Colors.Surface, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, height)}.Op())
			return uikit.Inset{Left: 24, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				workspace := strings.TrimSpace(session.WorkspaceName)
				if project := projectDisplayName(snapshot.State, session.ProjectID); project != "" {
					workspace = project
				}
				if workspace == "" {
					workspace = strings.TrimSpace(session.Workspace)
				}
				title := strings.TrimSpace(session.Title)
				if title == "" {
					title = "Untitled conversation"
				}
				children := []layout.FlexChild{
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if workspace == "" {
									return layout.Dimensions{}
								}
								return s.layoutLabel(gtx, compactInspectorText(workspace, 26), textLabelMedium, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if workspace == "" {
									return layout.Dimensions{}
								}
								return uikit.Inset{Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return s.layoutLabel(gtx, "/", textLabelMedium, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
								})
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, title, textLabelMedium, font.Medium, s.theme.Colors.OnSurface, 1)
							}),
						)
					}),
				}
				if controller.SessionBusy(session.Status) {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Right: 6}.Layout(gtx, s.layoutWorkingStatus)
					}))
				}
				if imageCount := timelineImageCount(session.Timeline); imageCount > 0 {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							label := "1 image"
							if imageCount != 1 {
								label = fmt.Sprintf("%d images", imageCount)
							}
							return s.roundedSurface(gtx, shapeFull, s.theme.Colors.SurfaceContainerHigh, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 3, Bottom: 3, Left: 9, Right: 9}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return s.layoutLabel(gtx, label, textLabelSmall, font.Medium, s.theme.Colors.OnSurfaceVariant, 1)
								})
							})
						})
					}))
				}
				children = append(children,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return s.layoutIconActionButton(gtx, &s.conversationLayoutButton, uikit.KindInspector, "Toggle workspace pane", func() {
							s.toggleRightBar(windowWidthDp(gtx))
						})
					}),
				)
				return centerRowVertically(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			divider := max(1, gtx.Dp(1))
			paint.FillShape(gtx.Ops, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.72), clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, divider)}.Op())
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, divider)}
		}),
	)
}

func timelineImageCount(timeline []desktopstate.TimelineItem) int {
	count := 0
	for _, item := range timeline {
		for _, attachment := range item.Attachments {
			if attachment.MIME != "" && !strings.HasPrefix(strings.ToLower(attachment.MIME), "image/") && attachment.Format == "" {
				continue
			}
			count++
		}
	}
	return count
}

func selectedProjectID(state desktopstate.State) string {
	if state.ActiveProjectID != "" {
		return state.ActiveProjectID
	}
	for _, session := range state.Sessions {
		if session.ID == state.ActiveSessionID && session.AgentID == state.ActiveAgentID && session.ProjectID != "" {
			return session.ProjectID
		}
	}
	return ""
}

func (s *Shell) shellProjectButton(id string) *widget.Clickable {
	if s.shellProjectButtons == nil {
		s.shellProjectButtons = make(map[string]*widget.Clickable)
	}
	btn := s.shellProjectButtons[id]
	if btn == nil {
		if len(s.shellProjectButtons) > 256 {
			clear(s.shellProjectButtons)
		}
		btn = new(widget.Clickable)
		s.shellProjectButtons[id] = btn
	}
	return btn
}

func (s *Shell) shellProjectSettingsButton(id string) *widget.Clickable {
	if s.shellProjectSettingsButtons == nil {
		s.shellProjectSettingsButtons = make(map[string]*widget.Clickable)
	}
	btn := s.shellProjectSettingsButtons[id]
	if btn == nil {
		if len(s.shellProjectSettingsButtons) > 256 {
			clear(s.shellProjectSettingsButtons)
		}
		btn = new(widget.Clickable)
		s.shellProjectSettingsButtons[id] = btn
	}
	return btn
}

func (s *Shell) layoutReferenceSidebar(gtx layout.Context, snapshot controller.Snapshot, width unit.Dp) layout.Dimensions {
	if width <= 0 {
		width = 236
	}
	gtx.Constraints.Min.X = gtx.Dp(width)
	gtx.Constraints.Max.X = gtx.Dp(width)
	paint.FillShape(gtx.Ops, s.theme.Colors.SurfaceContainerLow, clip.Rect{Max: image.Pt(gtx.Dp(width), gtx.Constraints.Max.Y)}.Op())
	canCreate := snapshot.Connection == controller.ConnectionConnected && !snapshot.CreatingSession
	return uikit.Inset{Top: 12, Bottom: 8, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		children := make([]layout.FlexChild, 0, 10)
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			btn := s.sidebarData.NewSessionButton()
			if btn.Clicked(gtx) && canCreate {
				s.bind.NewSession()
			}
			gtx.Constraints.Min.Y = gtx.Dp(34)
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			fg := s.theme.Colors.OnSurface
			bg := s.theme.Colors.SurfaceContainer
			if btn.Hovered() || btn.Pressed() {
				bg = s.theme.Colors.SurfaceContainerHigh
			}
			semantic.Button.Add(gtx.Ops)
			semantic.DescriptionOp("New Conversation (⌘N)").Add(gtx.Ops)
			return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.Y = gtx.Dp(34)
				return s.roundedBorderSurface(gtx, shapeMedium, bg, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.9), 1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return centerRowVertically(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.LayoutActionIcon(gtx, uikit.KindAdd, 14, fg)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutLabel(gtx, "New Conversation", textLabelMedium, font.Medium, fg, 1)
									})
								}),
							)
						})
					})
				})
			})
		}))
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Spacer{Height: unit.Dp(10)}.Layout(gtx)
		}))
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutShellNavRow(gtx, &s.shellPluginsButton, uikit.KindBolt, "Plugins", false, func() {
				s.openSettingsModalAt(settingscomponent.MCPTab)
			})
		}))
		if s.sidebarData.SearchExpanded() {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.layoutShellSidebarSearch(gtx)
			}))
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutShellSectionLabel(gtx, "Projects", &s.shellProjectsToggle, s.shellProjectsCollapsed, func() {
				s.shellProjectsCollapsed = !s.shellProjectsCollapsed
			})
		}))
		if !s.shellProjectsCollapsed {
			activeProject := selectedProjectID(snapshot.State)
			projects := snapshot.State.Projects
			if len(projects) > 6 {
				projects = projects[:6]
			}
			for _, project := range projects {
				project := project
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutShellProjectRow(gtx, project, project.ID == activeProject)
				}))
			}
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutShellSectionLabel(gtx, "Sessions", &s.shellSessionsToggle, s.shellSessionsCollapsed, func() {
				s.shellSessionsCollapsed = !s.shellSessionsCollapsed
			})
		}))
		if !s.shellSessionsCollapsed {
			rows := s.sidebarRows(snapshot)
			query := strings.ToLower(strings.TrimSpace(s.sidebarData.SearchQuery()))
			sessions := make([]sidebarRow, 0, len(rows))
			for _, row := range rows {
				switch row.Kind {
				case sidebarcomponent.PinnedHeaderRow:
					if query == "" {
						sessions = append(sessions, row)
					}
				case sidebarcomponent.SessionRow:
					if query != "" && !strings.Contains(strings.ToLower(row.Title), query) {
						continue
					}
					sessions = append(sessions, row)
				}
			}
			children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if len(sessions) == 0 {
					return layout.Dimensions{}
				}
				return s.shellSessionList.Layout(gtx, len(sessions), func(gtx layout.Context, index int) layout.Dimensions {
					row := sessions[index]
					if row.Kind == sidebarcomponent.PinnedHeaderRow {
						return s.layoutShellPinnedLabel(gtx)
					}
					return s.layoutShellSessionRow(gtx, row, snapshot.State)
				})
			}))
		} else {
			children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: gtx.Constraints.Min}
			}))
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutShellSidebarSettings(gtx, snapshot)
		}))
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (s *Shell) layoutShellNavRow(gtx layout.Context, btn *widget.Clickable, icon uikit.IconKind, label string, active bool, action func()) layout.Dimensions {
	if btn.Clicked(gtx) && action != nil {
		action()
	}
	height := gtx.Dp(30)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Max.Y = height
	semantic.Button.Add(gtx.Ops)
	semantic.SelectedOp(active).Add(gtx.Ops)
	semantic.DescriptionOp(label).Add(gtx.Ops)
	bg := color.NRGBA{}
	fg := s.theme.Colors.OnSurfaceVariant
	if btn.Hovered() || btn.Pressed() {
		bg = s.theme.Colors.SurfaceContainerHigh
		fg = s.theme.Colors.OnSurface
	}
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		return s.roundedSurface(gtx, shapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return centerRowVertically(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.LayoutActionIcon(gtx, icon, 15, fg)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, label, textLabelMedium, font.Normal, fg, 1)
							})
						}),
					)
				})
			})
		})
	})
}

func (s *Shell) layoutShellSidebarSearch(gtx layout.Context) layout.Dimensions {
	editor := s.sidebarData.SearchEditor()
	for {
		evt, ok := gtx.Event(key.Filter{Focus: editor, Name: key.NameEscape})
		if !ok {
			break
		}
		if ev, ok := evt.(key.Event); ok && ev.State == key.Press {
			s.sidebarData.CloseSearch()
			gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
		}
	}
	clearBtn := s.sidebarData.SearchClearButton()
	if clearBtn.Clicked(gtx) {
		s.sidebarData.CloseSearch()
		gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
	}
	return uikit.Inset{Top: 6, Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		height := gtx.Dp(30)
		gtx.Constraints.Min.Y = height
		gtx.Constraints.Max.Y = height
		return s.roundedBorderSurface(gtx, shapeSmall, s.theme.Colors.SurfaceContainerLow, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.85), 1, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 8, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return centerRowVertically(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.LayoutActionIcon(gtx, uikit.KindSearch, 13, s.theme.Colors.OnSurfaceVariant)
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 6, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								ed := material.Editor(s.theme.Material, editor, "Search sessions…")
								ed.Font = s.theme.TextFont(font.Normal)
								ed.TextSize = textBodySmall
								ed.Color = s.theme.Colors.OnSurface
								ed.HintColor = s.theme.Colors.OnSurfaceVariant
								return ed.Layout(gtx)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							size := gtx.Dp(20)
							gtx.Constraints.Min = image.Pt(size, size)
							gtx.Constraints.Max = image.Pt(size, size)
							semantic.Button.Add(gtx.Ops)
							semantic.DescriptionOp("Clear and close search").Add(gtx.Ops)
							return clearBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return uikit.LayoutActionIcon(gtx, uikit.KindClose, 11, s.theme.Colors.OnSurfaceVariant)
								})
							})
						}),
					)
				})
			})
		})
	})
}

func (s *Shell) layoutShellPinnedLabel(gtx layout.Context) layout.Dimensions {
	height := gtx.Dp(22)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Max.Y = height
	return uikit.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return centerRowVertically(gtx, func(gtx layout.Context) layout.Dimensions {
			return s.layoutLabel(gtx, "Pinned", textLabelSmall, font.Normal, uikit.WithAlpha(s.theme.Colors.OnSurfaceVariant, 0.8), 1)
		})
	})
}

func (s *Shell) layoutShellSectionLabel(gtx layout.Context, label string, btn *widget.Clickable, collapsed bool, onToggle func()) layout.Dimensions {
	if btn.Clicked(gtx) && onToggle != nil {
		onToggle()
	}
	height := gtx.Dp(28)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Max.Y = height
	chevron := uikit.KindChevronDown
	desc := "Collapse " + label
	if collapsed {
		chevron = uikit.KindChevronRight
		desc = "Expand " + label
	}
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(desc).Add(gtx.Ops)
	fg := s.theme.Colors.OnSurfaceVariant
	bg := color.NRGBA{}
	if btn.Hovered() || btn.Pressed() {
		bg = s.theme.Colors.SurfaceContainerLow
		fg = s.theme.Colors.OnSurface
	}
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		return s.roundedSurface(gtx, shapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
			return centerRowVertically(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return s.layoutLabel(gtx, label, textLabelSmall, font.Normal, fg, 1)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return uikit.LayoutActionIcon(gtx, chevron, 11, fg)
						})
					}),
				)
			})
		})
	})
}

func (s *Shell) layoutShellProjectRow(gtx layout.Context, project desktopstate.ProjectState, active bool) layout.Dimensions {
	btn := s.shellProjectButton(project.ID)
	if btn.Clicked(gtx) && s.bind.SelectProject != nil {
		s.bind.SelectProject(project.ID)
	}
	height := gtx.Dp(28)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Max.Y = height
	name := strings.TrimSpace(project.Name)
	if name == "" {
		name = project.ID
	}
	bg := color.NRGBA{}
	fg := s.theme.Colors.OnSurfaceVariant
	if active {
		bg = s.theme.Colors.SurfaceContainerLow
		fg = s.theme.Colors.OnSurface
	} else if btn.Hovered() || btn.Pressed() {
		bg = s.theme.Colors.SurfaceContainerHigh
		fg = s.theme.Colors.OnSurface
	}
	row := func(gtx layout.Context) layout.Dimensions {
		semantic.Button.Add(gtx.Ops)
		semantic.SelectedOp(active).Add(gtx.Ops)
		semantic.DescriptionOp("Switch project: " + name).Add(gtx.Ops)
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = height
			return s.roundedSurface(gtx, shapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return centerRowVertically(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.LayoutActionIcon(gtx, uikit.KindFolder, 14, fg)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return s.layoutLabel(gtx, name, textBodySmall, font.Normal, fg, 1)
								})
							}),
						)
					})
				})
			})
		})
	}
	if !active {
		return row(gtx)
	}
	settingsBtn := s.shellProjectSettingsButton(project.ID)
	if settingsBtn.Clicked(gtx) {
		s.openProjectSettings(project.ID)
	}
	icon := func(gtx layout.Context) layout.Dimensions {
		size := gtx.Dp(24)
		gtx.Constraints.Min = image.Pt(size, size)
		gtx.Constraints.Max = image.Pt(size, size)
		iconBG := color.NRGBA{}
		iconFG := s.theme.Colors.OnSurfaceVariant
		if settingsBtn.Hovered() || settingsBtn.Pressed() {
			iconBG = s.theme.Colors.SurfaceContainerHigh
			iconFG = s.theme.Colors.OnSurface
		}
		semantic.Button.Add(gtx.Ops)
		semantic.DescriptionOp("Project settings: " + name).Add(gtx.Ops)
		return settingsBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Pt(size, size)
			gtx.Constraints.Max = image.Pt(size, size)
			return s.roundedSurface(gtx, shapeSmall, iconBG, func(gtx layout.Context) layout.Dimensions {
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return uikit.LayoutActionIcon(gtx, uikit.KindSettings, 13, iconFG)
				})
			})
		})
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, row),
		layout.Rigid(icon),
	)
}

func (s *Shell) layoutShellSessionRow(gtx layout.Context, row sidebarRow, state desktopstate.State) layout.Dimensions {
	if s.sidebarData.EditingSessionID() == row.SessionID && s.sidebarData.EditingAgentID() == row.AgentID {
		return s.layoutShellSessionRenameRow(gtx, row)
	}
	widgetKey := row.SessionKey
	if widgetKey == "" {
		widgetKey = sidebarcomponent.SessionWidgetKey(row.SessionID, row.AgentID)
	}
	btn := s.sidebarData.SessionButton(widgetKey)
	if btn.Clicked(gtx) && s.bind.SelectSession != nil {
		s.bind.SelectSession(row.AgentID, row.SessionID)
	}
	selected := state.ActiveSessionID == row.SessionID && (state.ActiveAgentID == "" || state.ActiveAgentID == row.AgentID)
	height := gtx.Dp(32)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Max.Y = height
	bg := color.NRGBA{}
	fg := s.theme.Colors.OnSurfaceVariant
	if selected {
		bg = s.theme.Colors.SurfaceContainerHigh
		fg = s.theme.Colors.OnSurface
	} else if btn.Hovered() || btn.Pressed() {
		bg = s.theme.Colors.SurfaceContainerLow
		fg = s.theme.Colors.OnSurface
	}
	subtitle := sidebarcomponent.SessionSubtitle(row, gtx.Now)
	running := isRunningAgentStatus(row.Status)
	semantic.Button.Add(gtx.Ops)
	semantic.SelectedOp(selected).Add(gtx.Ops)
	semantic.DescriptionOp(row.Title).Add(gtx.Ops)
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		return s.roundedSurface(gtx, shapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 8, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				children := make([]layout.FlexChild, 0, 4)
				if running {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						size := gtx.Dp(6)
						gtx.Constraints.Min = image.Pt(size, size)
						gtx.Constraints.Max = image.Pt(size, size)
						return s.roundedSurface(gtx, shapeFull, s.theme.Colors.Primary, func(gtx layout.Context) layout.Dimensions {
							return layout.Dimensions{Size: image.Pt(size, size)}
						})
					}))
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Spacer{Width: unit.Dp(6)}.Layout(gtx)
					}))
				}
				title := strings.TrimSpace(row.Title)
				if title == "" {
					title = "Untitled conversation"
				}
				children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return s.layoutLabel(gtx, title, textBodySmall, font.Normal, fg, 1)
				}))
				if subtitle != "" {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return s.layoutLabel(gtx, subtitle, textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
						})
					}))
				}
				return centerRowVertically(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
				})
			})
		})
	})
}

func (s *Shell) layoutShellSessionRenameRow(gtx layout.Context, row sidebarRow) layout.Dimensions {
	editor := s.sidebarData.RenameEditor()
	for {
		evt, ok := gtx.Event(
			key.Filter{Focus: editor, Name: key.NameReturn},
			key.Filter{Focus: editor, Name: key.NameEnter},
			key.Filter{Focus: editor, Name: key.NameEscape},
		)
		if !ok {
			break
		}
		ev, ok := evt.(key.Event)
		if !ok || ev.State != key.Press {
			continue
		}
		if ev.Name == key.NameEscape {
			s.sidebarData.ClearRename()
			gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
			break
		}
		newTitle := strings.TrimSpace(editor.Text())
		s.sidebarData.ClearRename()
		if newTitle != "" && s.bind.RenameSession != nil {
			s.bind.RenameSession(row.AgentID, row.SessionID, newTitle)
		}
		gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
		break
	}
	height := gtx.Dp(32)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Max.Y = height
	return s.roundedBorderSurface(gtx, shapeSmall, s.theme.Colors.SurfaceContainerLow, s.theme.Colors.Primary, 1, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return centerRowVertically(gtx, func(gtx layout.Context) layout.Dimensions {
				ed := material.Editor(s.theme.Material, editor, "Session title…")
				ed.Font = s.theme.TextFont(font.Normal)
				ed.TextSize = textBodySmall
				ed.Color = s.theme.Colors.OnSurface
				ed.HintColor = s.theme.Colors.OnSurfaceVariant
				return ed.Layout(gtx)
			})
		})
	})
}

func (s *Shell) layoutShellSidebarSettings(gtx layout.Context, snapshot controller.Snapshot) layout.Dimensions {
	btn := s.sidebarData.SettingsButton()
	if btn.Clicked(gtx) {
		s.openSettingsModal()
	}
	height := gtx.Dp(34)
	bg := color.NRGBA{}
	fg := s.theme.Colors.OnSurfaceVariant
	if btn.Hovered() || btn.Pressed() {
		bg = s.theme.Colors.SurfaceContainerHigh
		fg = s.theme.Colors.OnSurface
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 6, Bottom: 4}.Layout(gtx, s.layoutHorizontalDivider)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = height
			gtx.Constraints.Max.Y = height
			semantic.Button.Add(gtx.Ops)
			semantic.DescriptionOp("Open Settings").Add(gtx.Ops)
			return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.Y = height
				return s.roundedSurface(gtx, shapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return centerRowVertically(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.LayoutActionIcon(gtx, uikit.KindSettings, 15, fg)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 9}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutLabel(gtx, "Settings", textLabelMedium, font.Normal, fg, 1)
									})
								}),
							)
						})
					})
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutShellRemoteConnectionRow(gtx, snapshot)
		}),
	)
}

func (s *Shell) layoutShellRemoteConnectionRow(gtx layout.Context, snapshot controller.Snapshot) layout.Dimensions {
	btn := &s.shellRemoteConnectionButton
	if btn.Clicked(gtx) {
		s.openSSHConnect()
	}
	online := false
	for _, connection := range snapshot.SSHConnections {
		if connection.State == "connected" {
			online = true
			break
		}
	}
	height := gtx.Dp(26)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Max.Y = height
	bg := color.NRGBA{}
	fg := s.theme.Colors.OnSurfaceVariant
	if btn.Hovered() || btn.Pressed() {
		bg = s.theme.Colors.SurfaceContainerHigh
		fg = s.theme.Colors.OnSurface
	}
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp("Remote connection: SSH Connect").Add(gtx.Ops)
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		return s.roundedSurface(gtx, shapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return centerRowVertically(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							tint := uikit.WithAlpha(s.theme.Colors.OnSurfaceVariant, 0.55)
							if online {
								tint = s.theme.Colors.Primary
							}
							dot := gtx.Dp(5)
							gtx.Constraints.Min = image.Pt(dot, dot)
							gtx.Constraints.Max = image.Pt(dot, dot)
							return s.roundedSurface(gtx, shapeFull, tint, func(gtx layout.Context) layout.Dimensions {
								return layout.Dimensions{Size: image.Pt(dot, dot)}
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, "Remote connection", textLabelSmall, font.Normal, fg, 1)
							})
						}),
					)
				})
			})
		})
	})
}
