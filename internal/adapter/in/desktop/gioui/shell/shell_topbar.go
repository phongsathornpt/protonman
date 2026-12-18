//go:build desktop || desktop_gio

package shell

import (
	"fmt"
	"image"
	"math"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	settingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/settings"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

const (
	topBarHeight          = unit.Dp(44)
	topBarVerticalInset   = unit.Dp(4)
	topBarHorizontalInset = unit.Dp(8)
)

// The unified workspace header spans the conversation and inspector panes.
func (s *Shell) layoutTopBar(gtx layout.Context, snapshot controller.Snapshot, windowWidth unit.Dp) layout.Dimensions {
	leftInset := topBarHorizontalInset
	if s.windowChrome == WindowChromeMacOS && !s.sidebarData.Visible() {
		// When the sidebar is hidden the traffic lights overlay the leading
		// edge of the workspace header, so keep the toggle clear of them.
		leftInset = macOSTrafficLightZone + topBarVerticalInset
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			height := gtx.Dp(topBarHeight)
			gtx.Constraints.Min.Y = height
			gtx.Constraints.Max.Y = height
			paint.FillShape(gtx.Ops, s.theme.Colors.SurfaceDim, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, height)}.Op())
			return uikit.Inset{Top: topBarVerticalInset, Bottom: topBarVerticalInset, Left: leftInset, Right: topBarHorizontalInset}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				// The bar child has an exact 44dp height, so the inset leaves a
				// tight 36dp minimum Y constraint. Stack drops the minimum for
				// the row; otherwise Flex passes 36dp down to every rigid
				// child, forcing labels to that height and drawing their ink
				// at the top instead of centering it with dots and icons.
				return layout.Stack{Alignment: layout.W}.Layout(gtx, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					children := make([]layout.FlexChild, 0, 2)
					if !s.sidebarData.Visible() {
						// The visible sidebar owns the collapse control in its own
						// top chrome; only surface a toggle here when it is hidden.
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutIconActionButton(gtx, s.sidebarData.ToggleButton(), uikit.KindSidebar, "Show sidebar", func() {
									s.sidebarData.ToggleVisible()
								})
							})
						}))
					}
					children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						// With OS decorations disabled, the title block is
						// the window drag handle. Restrict the action area
						// to this non-interactive region so sibling header
						// buttons keep receiving pointer input.
						s.layoutWindowDragRegion(gtx, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.Y)})
						session, ok := selectedSession(snapshot.State)
						title, workspace := "New conversation", "Choose a workspace to get started"
						if ok {
							title = strings.TrimSpace(session.Title)
							if title == "" {
								title = "Untitled conversation"
							}
							workspace = strings.TrimSpace(session.WorkspaceName)
							if workspace == "" {
								workspace = strings.TrimSpace(session.Workspace)
							}
							if project := projectDisplayName(snapshot.State, session.ProjectID); project != "" {
								workspace = project
							}
							if workspace == "" {
								workspace = "Workspace"
							}
						}
						// The reference titlebar uses a single-line breadcrumb:
						// workspace / conversation title, centered with the trailing
						// status and controls. Long names truncate rather than wrap.
						crumbs := make([]layout.FlexChild, 0, 3)
						if workspace != "" && !strings.EqualFold(strings.TrimSpace(workspace), strings.TrimSpace(title)) {
							workspace = compactInspectorText(workspace, 24)
							crumbs = append(crumbs,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return s.layoutFixedLineLabel(gtx, workspace, textLabelMedium, unit.Sp(17), font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutFixedLineLabel(gtx, "/", textLabelMedium, unit.Sp(17), font.Normal, uikit.WithAlpha(s.theme.Colors.OnSurfaceVariant, 0.7), 1)
									})
								}),
							)
						}
						crumbs = append(crumbs, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return s.layoutFixedLineLabel(gtx, title, textLabelMedium, unit.Sp(17), font.Medium, s.theme.Colors.OnSurface, 1)
						}))
						return layout.Stack{Alignment: layout.W}.Layout(gtx, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, crumbs...)
						}))
					}))
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						trailing := make([]layout.FlexChild, 0, 5)
						trailing = append(trailing,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								agentName := compactInspectorText(activeAgentDisplayName(snapshot), 16)
								if strings.EqualFold(agentName, "Protonman") {
									return layout.Dimensions{}
								}
								return uikit.Inset{Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return s.layoutLabel(gtx, agentName, textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									if session, ok := selectedSession(snapshot.State); ok && controller.SessionBusy(session.Status) {
										return s.layoutWorkingStatus(gtx)
									}
									return s.layoutConnectionPill(gtx, snapshot)
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if snapshot.AuthState != "unauthenticated" {
									return layout.Dimensions{}
								}
								return uikit.Inset{Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return s.layoutTopBarSignIn(gtx)
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return s.layoutIconActionButton(gtx, &s.settingsActionButton, uikit.KindSettings, "Open Settings (⌘,)", s.openSettingsModal)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return s.layoutIconActionButton(gtx, &s.inspectorToggle, uikit.KindInspector, "Toggle activity panel", func() {
										s.toggleRightBar(windowWidth)
									})
								})
							}),
						)
						if s.windowChrome != WindowChromeMacOS {
							trailing = append(trailing, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 6}.Layout(gtx, s.layoutWindowControls)
							}))
						}
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, trailing...)
					}))
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
				}))
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutHorizontalDivider(gtx)
		}),
	)
}

func (s *Shell) layoutGoalStrip(gtx layout.Context, snapshot controller.Snapshot) layout.Dimensions {
	session, ok := selectedSession(snapshot.State)
	if !ok {
		return layout.Dimensions{}
	}
	goal := strings.TrimSpace(session.Context.Goal)
	if goal == "" {
		return layout.Dimensions{}
	}
	total := len(session.Context.Todo.Items)
	completed := 0
	for _, item := range session.Context.Todo.Items {
		switch strings.ToLower(strings.TrimSpace(item.Status)) {
		case "completed", "complete", "done":
			completed++
		}
	}
	semantic.DescriptionOp("Active goal: " + goal).Add(gtx.Ops)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 4, Bottom: 4, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.LayoutActionIcon(gtx, uikit.KindStar, 11, s.theme.Colors.Primary)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return s.layoutFixedLineLabel(gtx, "Goal: "+goal, textLabelSmall, unit.Sp(15), font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if total == 0 {
							return layout.Dimensions{}
						}
						width := gtx.Dp(44)
						height := gtx.Dp(3)
						track := s.theme.Colors.SurfaceContainerHigh
						fill := s.theme.Colors.Secondary
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min = image.Pt(width, height)
								gtx.Constraints.Max = image.Pt(width, height)
								dims := s.roundedSurface(gtx, shapeFull, track, func(gtx layout.Context) layout.Dimensions {
									return layout.Dimensions{Size: image.Pt(width, height)}
								})
								fillWidth := width * completed / total
								if fillWidth > 0 {
									gtx.Constraints.Min = image.Pt(fillWidth, height)
									gtx.Constraints.Max = image.Pt(fillWidth, height)
									s.roundedSurface(gtx, shapeFull, fill, func(gtx layout.Context) layout.Dimensions {
										return layout.Dimensions{Size: image.Pt(fillWidth, height)}
									})
								}
								return dims
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return s.layoutLabel(gtx, fmt.Sprintf("%d/%d", completed, total), textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
								})
							}),
						)
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return s.layoutHorizontalDivider(gtx) }),
	)
}

func projectDisplayName(state desktopstate.State, projectID string) string {
	for _, project := range state.Projects {
		if project.ID == projectID {
			return strings.TrimSpace(project.Name)
		}
	}
	return ""
}

func (s *Shell) layoutConnectionPill(gtx layout.Context, snapshot controller.Snapshot) layout.Dimensions {
	dotColor := s.theme.Colors.OnSuccessContainer
	textColor := s.theme.Colors.OnSurfaceVariant
	connected := snapshot.Connection == controller.ConnectionConnected
	if !connected {
		dotColor = s.theme.Colors.OnWarningContainer
	}
	status := strings.ToLower(snapshot.Status)
	// Soft failures keep the last transcript/runtime state visible but must
	// never paint red while the ACP connection itself is healthy. Only true
	// transport drops (connection/start/disconnected) go red.
	softFailure := strings.Contains(status, "permission") ||
		strings.Contains(status, "prompt failed") ||
		strings.Contains(status, "prompt not sent") ||
		strings.Contains(status, "cancel failed") ||
		strings.Contains(status, "history failed") ||
		strings.Contains(status, "session refresh failed") ||
		strings.Contains(status, "session resume failed") ||
		strings.Contains(status, "new session failed") ||
		strings.Contains(status, "runtime update failed") ||
		strings.Contains(status, "runtime not updated") ||
		strings.Contains(status, "runtime update returned") ||
		strings.Contains(status, "saving preferences failed") ||
		strings.Contains(status, "mcp settings save failed")
	transportFailure := strings.Contains(status, "connection failed") ||
		strings.Contains(status, "start failed") ||
		strings.Contains(status, "disconnected")
	if softFailure {
		dotColor = s.theme.Colors.OnWarningContainer
	} else if transportFailure {
		dotColor = s.theme.Colors.OnErrorContainer
		textColor = s.theme.Colors.OnErrorContainer
	} else if !connected {
		if strings.Contains(status, "failed") || (strings.Contains(status, "unavailable") && !strings.Contains(status, "session list unavailable")) {
			dotColor = s.theme.Colors.OnErrorContainer
			textColor = s.theme.Colors.OnErrorContainer
		}
	} else if strings.Contains(status, "failed") || (strings.Contains(status, "unavailable") && !strings.Contains(status, "session list unavailable")) {
		dotColor = s.theme.Colors.OnWarningContainer
	}
	label := connectionStatusLabel(snapshot.Status)
	semantic.DescriptionOp(strings.TrimSpace(snapshot.Status)).Add(gtx.Ops)
	return uikit.Inset{Left: 2, Right: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				size := gtx.Dp(6)
				gtx.Constraints.Min = image.Pt(size, size)
				gtx.Constraints.Max = image.Pt(size, size)
				return s.roundedSurface(gtx, shapeFull, dotColor, func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: image.Pt(size, size)}
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutLabel(gtx, label, textLabelSmall, font.Medium, textColor, 1)
				})
			}),
		)
	})
}

const workingSpinnerPeriod = 900 * time.Millisecond

func (s *Shell) layoutWorkingSpinner(gtx layout.Context, size int) layout.Dimensions {
	if size <= 0 {
		return layout.Dimensions{}
	}
	cx := float32(size) / 2
	cy := float32(size) / 2
	stroke := float32(max(1, gtx.Dp(1.5)))
	radius := cx - stroke/2 - 0.5
	if radius <= 0 {
		return layout.Dimensions{Size: image.Pt(size, size)}
	}
	// Quiet full ring track.
	var track clip.Path
	track.Begin(gtx.Ops)
	track.MoveTo(f32.Pt(cx+radius, cy))
	track.ArcTo(f32.Pt(cx, cy), f32.Pt(cx, cy), 2*math.Pi)
	track.Close()
	paint.FillShape(gtx.Ops, uikit.WithAlpha(s.theme.Colors.Primary, 0.24), clip.Stroke{Path: track.End(), Width: stroke}.Op())

	// Rotating mauve arc.
	phase := s.animPhase(gtx.Now, workingSpinnerPeriod)
	if !gtx.Now.IsZero() {
		s.requestAnimFrame(gtx)
	}
	startAngle := phase * 2 * math.Pi
	sx := cx + radius*float32(math.Cos(startAngle))
	sy := cy + radius*float32(math.Sin(startAngle))
	var arc clip.Path
	arc.Begin(gtx.Ops)
	arc.MoveTo(f32.Pt(sx, sy))
	arc.ArcTo(f32.Pt(cx, cy), f32.Pt(cx, cy), float32(math.Pi*0.62))
	paint.FillShape(gtx.Ops, uikit.WithAlpha(s.theme.Colors.Primary, 0.95), clip.Stroke{Path: arc.End(), Width: stroke}.Op())
	return layout.Dimensions{Size: image.Pt(size, size)}
}

func (s *Shell) layoutWorkingStatus(gtx layout.Context) layout.Dimensions {
	semantic.DescriptionOp("Agent working").Add(gtx.Ops)
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutWorkingSpinner(gtx, gtx.Dp(12))
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return s.layoutLabel(gtx, "Working", textLabelSmall, font.Medium, s.theme.Colors.OnSurfaceVariant, 1)
			})
		}),
	)
}

func connectionStatusLabel(status string) string {
	status = strings.TrimSpace(status)
	const projectSelectedPrefix = "Project selected · "
	if strings.HasPrefix(status, projectSelectedPrefix) {
		return compactInspectorText("Project · "+strings.TrimPrefix(status, projectSelectedPrefix), 30)
	}
	lower := strings.ToLower(status)
	switch {
	case strings.Contains(lower, "session list unavailable"):
		return "Connected"
	case strings.Contains(lower, "mcp settings unavailable"):
		return "MCP unavailable"
	case strings.Contains(lower, "mcp settings save failed"):
		return "MCP save failed"
	case strings.Contains(lower, "prompt not sent"):
		return "Not sent"
	case strings.Contains(lower, "history failed"):
		return "History failed"
	case strings.Contains(lower, "session refresh failed"):
		return "Refresh failed"
	case strings.Contains(lower, "session resume failed"):
		return "Resume failed"
	case strings.Contains(lower, "new session failed"):
		return "New session failed"
	case strings.Contains(lower, "saving preferences failed"):
		return "Save failed"
	case strings.Contains(lower, "prompt failed"):
		return "Prompt failed"
	case strings.Contains(lower, "runtime update failed"):
		return "Runtime failed"
	case strings.Contains(lower, "runtime not updated"):
		return "Not updated"
	case strings.Contains(lower, "runtime update returned"):
		return "Runtime failed"
	case strings.Contains(lower, "runtime updated"):
		return "Runtime updated"
	case strings.Contains(lower, "updating runtime"):
		return "Updating…"
	case strings.Contains(lower, "permission"):
		return "Permission required"
	case strings.Contains(lower, "start failed"):
		return "Start failed"
	case strings.Contains(lower, "unavailable"):
		return "Unavailable"
	case strings.Contains(lower, "cancel failed"):
		return "Cancel failed"
	case strings.Contains(lower, "connection failed"):
		return "Connection failed"
	case strings.Contains(lower, "disconnected"):
		return "Disconnected"
	case strings.Contains(lower, "reconnecting"):
		return "Reconnecting"
	case strings.Contains(lower, "connecting"):
		return "Connecting"
	case strings.Contains(lower, "connected"):
		return "Connected"
	case strings.Contains(lower, "failed") || strings.Contains(lower, "error") || strings.Contains(lower, "invalid"):
		return "Action failed"
	}
	return compactInspectorText(status, 26)
}

func (s *Shell) layoutTopBarSignIn(gtx layout.Context) layout.Dimensions {
	if s.authSignInButton.Clicked(gtx) {
		s.openSettingsModalAt(settingscomponent.AuthenticationTab)
		gtx.Execute(op.InvalidateCmd{})
	}
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp("Sign in required · open Authentication settings").Add(gtx.Ops)
	height := gtx.Dp(28)
	gtx.Constraints.Min.Y = height
	return s.authSignInButton.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		background := s.theme.Colors.WarningContainer
		foreground := s.theme.Colors.OnWarningContainer
		if s.authSignInButton.Hovered() {
			background = uikit.Darken(background, 0.08)
		}
		return s.roundedSurface(gtx, shapeFull, background, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 5, Bottom: 5, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.LayoutActionIcon(gtx, uikit.KindWarning, 13, foreground)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return s.layoutLabel(gtx, "Sign in", textLabelSmall, font.SemiBold, foreground, 1)
						})
					}),
				)
			})
		})
	})
}
