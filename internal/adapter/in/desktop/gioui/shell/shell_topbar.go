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
	description := strings.TrimSpace(snapshot.Status)
	if connectionID, ok := activeRemoteConnection(snapshot); ok {
		label = connectionID
		for _, conn := range snapshot.SSHConnections {
			if strings.TrimSpace(conn.Profile.ID) == connectionID {
				if name := strings.TrimSpace(conn.Profile.Name); name != "" {
					label = name
				}
				break
			}
		}
		description = "Remote session · " + label
		if s.remoteConnectionOnline(snapshot, connectionID) {
			dotColor = s.theme.Colors.OnSuccessContainer
			textColor = s.theme.Colors.OnSurfaceVariant
		} else {
			dotColor = s.theme.Colors.OnWarningContainer
			textColor = s.theme.Colors.OnSurfaceVariant
		}
	}
	semantic.DescriptionOp(description).Add(gtx.Ops)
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
	stroke := max(float32(1), float32(1.4)*gtx.Metric.PxPerDp)
	radius := cx - stroke/2 - 0.5
	if radius <= 0 {
		return layout.Dimensions{Size: image.Pt(size, size)}
	}
	// Pre-blend the quiet ring track in sRGB so Gio's linear-light alpha
	// blending does not amplify it to nearly match the active arc on dark themes.
	trackColor := uikit.InterpolateColor(s.theme.Colors.Surface, s.theme.Colors.Primary, 0.16)
	var track clip.Path
	track.Begin(gtx.Ops)
	track.MoveTo(f32.Pt(cx+radius, cy))
	track.ArcTo(f32.Pt(cx, cy), f32.Pt(cx, cy), 2*math.Pi)
	track.Close()
	paint.FillShape(gtx.Ops, trackColor, clip.Stroke{Path: track.End(), Width: stroke}.Op())

	// Rotating primary arc.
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
	arc.ArcTo(f32.Pt(cx, cy), f32.Pt(cx, cy), float32(math.Pi*0.72))
	paint.FillShape(gtx.Ops, s.theme.Colors.Primary, clip.Stroke{Path: arc.End(), Width: stroke}.Op())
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
