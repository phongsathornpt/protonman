//go:build desktop || desktop_gio

package shell

import (
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"strings"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/unit"

	conversationcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/conversation"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

// The workspace-aware empty-session landing and loading skeleton.
func (s *Shell) layoutEmptyState(gtx layout.Context, session desktopstate.SessionState, snapshot controller.Snapshot) layout.Dimensions {
	wsName := strings.TrimSpace(session.WorkspaceName)
	if wsName == "" && session.Workspace != "" {
		wsName = filepath.Base(session.Workspace)
	}
	if wsName == "" {
		wsName = "Workspace"
	}
	modelName := strings.TrimSpace(session.Runtime.Model)
	if modelName == "" {
		modelName = "default"
	}
	connected := sessionConnection(snapshot, session.AgentID) == controller.ConnectionConnected
	readiness := "Connecting"
	readinessColor := s.theme.Colors.OnWarningContainer
	if connected {
		readiness = "Connected"
		readinessColor = s.theme.Colors.OnSuccessContainer
	} else if snapshot.Connection != controller.ConnectionConnecting && snapshot.Connection != controller.ConnectionReconnecting {
		readiness = "Offline"
		readinessColor = s.theme.Colors.OnErrorContainer
	}
	if count := len(snapshot.State.Integrations); count > 0 {
		readiness += " · " + fmt.Sprintf("%d MCP", count)
	}

	if gtx.Constraints.Max.X > 0 {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
	}
	return layout.Stack{Alignment: layout.Center}.Layout(gtx, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Point{}
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(uikit.EmptyStateMaxWidth))
		return uikit.Inset{Top: 24, Bottom: 16, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.LayoutActionIcon(gtx, uikit.KindBrandLogo, 18, s.theme.Colors.Primary)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, "Work in Protonman", textHeadlineSmall, font.SemiBold, s.theme.Colors.OnSurface, 1)
							})
						}),
					)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						contextLine := wsName + " · " + modelName
						return s.layoutLabel(gtx, contextLine, textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 8, Bottom: 18}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return s.roundedSurface(gtx, shapeFull, s.theme.Colors.SurfaceContainerLow, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 5, Bottom: 5, Left: 10, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return s.roundedSurface(gtx, shapeFull, readinessColor, func(gtx layout.Context) layout.Dimensions {
											size := gtx.Dp(6)
											gtx.Constraints.Min = image.Pt(size, size)
											gtx.Constraints.Max = image.Pt(size, size)
											return layout.Dimensions{Size: image.Pt(size, size)}
										})
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return s.layoutLabel(gtx, readiness, textLabelSmall, font.Medium, readinessColor, 1)
										})
									}),
								)
							})
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					twoCol := gtx.Constraints.Max.X >= gtx.Dp(460)
					if twoCol {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return s.layoutStarterCard(gtx, 0) }),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Spacer{Width: 10}.Layout(gtx) }),
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return s.layoutStarterCard(gtx, 1) }),
								)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
										layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return s.layoutStarterCard(gtx, 2) }),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Spacer{Width: 10}.Layout(gtx) }),
										layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return s.layoutStarterCard(gtx, 3) }),
									)
								})
							}),
						)
					}
					children := make([]layout.FlexChild, 0, 4)
					for i := 0; i < 4; i++ {
						idx := i
						var topInset unit.Dp
						if idx > 0 {
							topInset = 8
						}
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: topInset}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutStarterCard(gtx, idx)
							})
						}))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 18}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return s.layoutLabel(gtx, "@ mention files  ·  / commands  ·  select model in the composer", textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
					})
				}),
			)
		})
	}))
}

func (s *Shell) layoutSessionSkeleton(gtx layout.Context) layout.Dimensions {
	if gtx.Constraints.Max.X > 0 {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
	}
	return layout.Stack{Alignment: layout.Center}.Layout(gtx, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Point{}
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(uikit.EmptyStateMaxWidth))
		return uikit.Inset{Top: 24, Bottom: 24, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutLabel(gtx, "Loading session history…", textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						rows := []struct {
							widthPercent int
							height       unit.Dp
						}{
							{42, 22}, {86, 12}, {78, 12}, {64, 12}, {80, 22}, {72, 12}, {56, 12},
						}
						children := make([]layout.FlexChild, 0, len(rows))
						for index, row := range rows {
							row := row
							top := unit.Dp(0)
							if index > 0 {
								top = 10
							}
							children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: top}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									width := gtx.Constraints.Max.X * row.widthPercent / 100
									height := gtx.Dp(row.height)
									gtx.Constraints.Min = image.Pt(width, height)
									gtx.Constraints.Max = image.Pt(width, height)
									return s.roundedSurface(gtx, shapeSmall, s.theme.Colors.SurfaceContainerHigh, func(gtx layout.Context) layout.Dimensions {
										return layout.Dimensions{Size: image.Pt(width, height)}
									})
								})
							}))
						}
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
					})
				}),
			)
		})
	}))
}

func (s *Shell) layoutStarterCard(gtx layout.Context, index int) layout.Dimensions {
	return s.conversationUI.LayoutStarterCard(gtx, index, conversationcomponent.StarterChrome{
		SurfaceContainerHigh: s.theme.Colors.SurfaceContainerHigh, SurfaceContainerHighest: s.theme.Colors.SurfaceContainerHighest,
		OutlineVariant: s.theme.Colors.OutlineVariant, Primary: s.theme.Colors.Primary,
		OnSurface: s.theme.Colors.OnSurface, OnSurfaceVariant: s.theme.Colors.OnSurfaceVariant,
		BorderSurface: s.roundedBorderSurface, Label: s.layoutLabel,
		Icon: func(gtx layout.Context, icon conversationcomponent.StarterIcon, size unit.Dp, tint color.NRGBA) layout.Dimensions {
			kind := uikit.KindSearch
			switch icon {
			case conversationcomponent.StarterFolder:
				kind = uikit.KindFolder
			case conversationcomponent.StarterTerminal:
				kind = uikit.KindTerminal
			case conversationcomponent.StarterCompose:
				kind = uikit.KindCompose
			}
			return uikit.LayoutActionIcon(gtx, kind, size, tint)
		},
	}, func(text string) {
		s.setComposerText(text)
		s.conversationUI.Editor().SetCaret(len(text), len(text))
		s.composerError = ""
		s.conversationUI.Timeline().ScrollToEnd = true
		s.conversationUI.Timeline().Position = layout.Position{}
		gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
	})
}
