//go:build desktop || desktop_gio

package conversation

import (
	"image"
	"image/color"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

type TranscriptInput struct {
	Session        desktopstate.SessionState
	HistoryLoading bool
	OverlayOpen    func() bool
	MaxTextWidth   unit.Dp
	Chrome         TranscriptChrome
	Empty          func(layout.Context) layout.Dimensions
	TimelineItem   func(layout.Context, int, desktopstate.TimelineItem) layout.Dimensions
	SubagentItem   func(layout.Context, desktopstate.SubagentState) layout.Dimensions
	RowCount       int
	Row            func(layout.Context, int) layout.Dimensions
	ActiveThinking func(layout.Context, desktopstate.SessionState) layout.Dimensions
	JumpToBottom   func(layout.Context) layout.Dimensions
}

type TranscriptChrome struct {
	Background, SurfaceContainerLow, OnSurfaceVariant color.NRGBA
	Label                                             func(layout.Context, string, unit.Sp, font.Weight, color.NRGBA, int) layout.Dimensions
	RoundedSurface                                    func(layout.Context, unit.Dp, color.NRGBA, layout.Widget) layout.Dimensions
}

// LayoutTranscript owns the transcript viewport, scroll-follow policy, history
// banner placement, and jump-to-bottom slot. Content rows remain shell callbacks
// until their renderer is fully moved into this feature package.
func (c *Component) LayoutTranscript(gtx layout.Context, input TranscriptInput) layout.Dimensions {
	session := input.Session
	showScrollAffordance := func() bool {
		return c.timeline.Position.BeforeEnd && input.JumpToBottom != nil
	}
	return layout.Stack{Alignment: layout.S}.Layout(gtx,
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = 0
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(input.MaxTextWidth))
			children := make([]layout.FlexChild, 0, 3)
			if (input.HistoryLoading && len(session.Timeline) > 0) || session.HistoryTruncated {
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: 8, Bottom: 8, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return c.LayoutHistoryBanner(gtx, session.HistoryTruncated, input.Chrome)
					})
				}))
			}
			children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if len(session.Timeline) == 0 && len(session.Subagents) == 0 {
					if input.Empty == nil {
						return layout.Dimensions{}
					}
					return input.Empty(gtx)
				}
				runningActive := session.Status == desktopstate.TaskRunning
				baseCount := len(session.Timeline) + len(session.Subagents)
				if input.Row != nil {
					baseCount = input.RowCount
				}
				itemCount := baseCount
				if runningActive {
					itemCount++
				}
				itemCount++ // clearance at the end of the transcript

				dims := c.timeline.Layout(gtx, itemCount, func(gtx layout.Context, index int) layout.Dimensions {
					if input.Row != nil {
						if index < input.RowCount {
							return input.Row(gtx, index)
						}
						if runningActive && index == input.RowCount && input.ActiveThinking != nil {
							return input.ActiveThinking(gtx, session)
						}
						return layout.Spacer{Height: 48}.Layout(gtx)
					}
					if index < len(session.Timeline) && input.TimelineItem != nil {
						return input.TimelineItem(gtx, index, session.Timeline[index])
					}
					subagentIndex := index - len(session.Timeline)
					if subagentIndex < len(session.Subagents) && subagentIndex >= 0 && input.SubagentItem != nil {
						return input.SubagentItem(gtx, session.Subagents[subagentIndex])
					}
					if runningActive && index == len(session.Timeline)+len(session.Subagents) && input.ActiveThinking != nil {
						return input.ActiveThinking(gtx, session)
					}
					return layout.Spacer{Height: 48}.Layout(gtx)
				})
				overlayOpen := input.OverlayOpen != nil && input.OverlayOpen()
				pos := c.timeline.Position
				shortContent := pos.First == 0 && pos.Count == itemCount && !pos.BeforeEnd && pos.OffsetLast > 0
				if shortContent {
					// Gio's ScrollToEnd pins even short lists to the bottom edge.
					// Keep short conversations top-aligned like the reference shell.
					if c.timeline.ScrollToEnd || pos.Offset != 0 {
						c.timeline.ScrollToEnd = false
						c.timeline.Position.Offset = 0
						gtx.Execute(op.InvalidateCmd{})
					}
				} else if c.timeline.Position.BeforeEnd || overlayOpen {
					c.timeline.ScrollToEnd = false
				} else {
					c.timeline.ScrollToEnd = true
				}
				return dims
			}))
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			if !showScrollAffordance() {
				return layout.Dimensions{}
			}
			width := gtx.Constraints.Max.X
			height := gtx.Dp(46)
			if width <= 0 || height <= 0 {
				return layout.Dimensions{}
			}
			rect := image.Rect(0, 0, width, height)
			clipRect := clip.Rect(rect).Push(gtx.Ops)
			background := input.Chrome.Background
			transparent := color.NRGBA{R: background.R, G: background.G, B: background.B, A: 0}
			paint.LinearGradientOp{
				Color1: background,
				Color2: transparent,
				Stop1:  f32.Pt(0, float32(height)),
				Stop2:  f32.Pt(0, 0),
			}.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			clipRect.Pop()
			return layout.Dimensions{Size: image.Pt(width, height)}
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			if !showScrollAffordance() {
				return layout.Dimensions{}
			}
			return layout.Inset{Bottom: 14}.Layout(gtx, input.JumpToBottom)
		}),
	)
}

func (c *Component) LayoutHistoryBanner(gtx layout.Context, truncated bool, chrome TranscriptChrome) layout.Dimensions {
	gtx.Constraints.Min.Y = gtx.Dp(32)
	return chrome.RoundedSurface(gtx, unit.Dp(8), chrome.SurfaceContainerLow, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: 7, Bottom: 7, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			message := "Loading session history…"
			if truncated {
				message = "Showing recent history; older entries were trimmed to keep the session responsive."
			}
			return chrome.Label(gtx, message, unit.Sp(12), font.Normal, chrome.OnSurfaceVariant, 2)
		})
	})
}
