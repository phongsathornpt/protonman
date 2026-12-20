//go:build desktop || desktop_gio

package shell

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/x/richtext"

	conversationcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/conversation"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

// Assistant thinking blocks: parsing the streamed reasoning channel out of the
// response text and rendering it behind a disclosure.
type parsedAssistantMessage struct {
	hasThinking  bool
	thinkingDone bool
	thinkingText string
	responseText string
}

func parseAssistantThinking(text string) parsedAssistantMessage {
	parsed := conversationcomponent.ParseAssistantThinking(text)
	return parsedAssistantMessage{
		hasThinking:  parsed.HasThinking,
		thinkingDone: parsed.ThinkingDone,
		thinkingText: parsed.ThinkingText,
		responseText: parsed.ResponseText,
	}
}

func (s *Shell) parsedThinking(key conversationCacheKey, text string) parsedAssistantMessage {
	return s.parsedThinkingRev(key, text, 0)
}

// parsedThinkingRev is parsedThinking with a TimelineItem revision: a
// matching non-zero revision proves the text is unchanged without comparing
// the (potentially megabyte-sized) source string per frame.
func (s *Shell) parsedThinkingRev(key conversationCacheKey, text string, rev uint64) parsedAssistantMessage {
	if cached, ok := s.conversationThinkingCache.Get(key); ok &&
		((rev != 0 && cached.rev == rev) || (rev == 0 && cached.source == text)) {
		return cached.parsed
	}
	parsed := parseAssistantThinking(text)
	retained := text
	if rev != 0 {
		// Rev-keyed hits never read source; don't pin the full text.
		retained = ""
	}
	s.conversationThinkingCache.Put(key, thinkingParseCacheEntry{source: retained, rev: rev, parsed: parsed})
	return parsed
}

func (s *Shell) layoutThinkingBlock(gtx layout.Context, key conversationCacheKey, parsed parsedAssistantMessage, item desktopstate.TimelineItem) layout.Dimensions {
	if s.conversationThinkingButtons == nil {
		s.conversationThinkingButtons = make(map[conversationCacheKey]*widget.Clickable)
	}
	btn := s.conversationThinkingButtons[key]
	if btn == nil {
		pruneButtonMap(s.conversationThinkingButtons)
		btn = new(widget.Clickable)
		s.conversationThinkingButtons[key] = btn
	}
	if btn.Clicked(gtx) {
		pruneButtonMap(s.conversationThinkingExpanded)
		s.conversationThinkingExpanded[key] = !s.conversationThinkingExpanded[key]
	}

	expanded, hasExplicit := s.conversationThinkingExpanded[key]
	if !hasExplicit {
		expanded = !parsed.thinkingDone
	}

	// An in-progress thinking block auto-expands, so it would shape its full
	// reasoning text on every frame; cap the live view to the streaming tail.
	// Once thinking completes the block starts collapsed, so the full text
	// only shapes when the user explicitly expands it.
	thinkingText := parsed.thinkingText
	if !parsed.thinkingDone {
		thinkingText = streamingText(parsed.thinkingText)
	}

	statusLabel := "Thought process"
	statusColor := s.theme.Colors.OnSurfaceVariant
	if !parsed.thinkingDone {
		statusLabel = "Thinking…"
		statusColor = s.theme.Colors.OnSurface
		if elapsed := formatThinkingElapsed(gtx.Now, item); elapsed != "" {
			statusLabel += " " + elapsed
		}
	} else if elapsed := formatThoughtDuration(item); elapsed != "" {
		statusLabel = "Thought for " + elapsed
	} else if count := strings.Count(parsed.thinkingText, "\n") + 1; count > 1 {
		statusLabel = "Thought process"
	}

	chevron := uikit.KindChevronRight
	if expanded {
		chevron = uikit.KindChevronDown
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				hoverBg := color.NRGBA{}
				if btn.Hovered() {
					hoverBg = s.theme.Colors.SurfaceContainerLow
				}
				return s.roundedSurface(gtx, uikit.ShapeSmall, hoverBg, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 4, Bottom: 4, Left: 2, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.LayoutActionIcon(gtx, uikit.KindStar, 12, s.theme.Colors.OnSurfaceVariant)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									if !parsed.thinkingDone {
										return s.layoutShimmerLabel(gtx, statusLabel, textLabelSmall, font.Normal, 1)
									}
									return s.layoutLabel(gtx, statusLabel, textLabelSmall, font.Normal, statusColor, 1)
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return uikit.LayoutActionIcon(gtx, chevron, 11, s.theme.Colors.OnSurfaceVariant)
								})
							}),
						)
					})
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !expanded || strings.TrimSpace(parsed.thinkingText) == "" {
				return layout.Dimensions{}
			}
			return uikit.Inset{Top: 2, Bottom: 4, Left: 2, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return s.layoutLeftBorderBlock(gtx, 14, func(gtx layout.Context) layout.Dimensions {
					return s.layoutLabel(gtx, thinkingText, textBodySmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 0)
				})
			})
		}),
	)
}

const (
	shimmerPeriod        = 1600 * time.Millisecond
	shimmerFrameInterval = 33 * time.Millisecond
)

// animPhase returns a monotonic, wrap-safe phase in [0, 1) for periodic UI
// animations. Anchoring to animEpoch avoids wall-clock modulo jumps and
// negative remainders on pre-1970 timestamps.
func (s *Shell) animPhase(now time.Time, period time.Duration) float64 {
	if now.IsZero() || period <= 0 {
		return 0
	}
	if s.animEpoch.IsZero() {
		s.animEpoch = now
	}
	elapsed := now.Sub(s.animEpoch) % period
	if elapsed < 0 {
		elapsed += period
	}
	return float64(elapsed) / float64(period)
}

// requestAnimFrame schedules at most one animation repaint per frame timestamp
// even when multiple spinners and shimmer labels are visible simultaneously.
func (s *Shell) requestAnimFrame(gtx layout.Context) {
	if gtx.Now.IsZero() || s.animFrameScheduledFor.Equal(gtx.Now) {
		return
	}
	s.animFrameScheduledFor = gtx.Now
	gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(shimmerFrameInterval)})
}

// shimmerPhase returns a 0..1 sweep position for the moving gradient.
func (s *Shell) shimmerPhase(now time.Time) float64 {
	if now.IsZero() {
		return 0.5
	}
	return s.animPhase(now, shimmerPeriod)
}

// shimmerColor returns the highlight color at a normalized string position.
// The reference uses a moving CSS gradient clipped to glyphs; Gio shapes
// individual spans, so per-rune span colors reproduce the same sweeping
// highlight without a shader pass.
func (s *Shell) shimmerColor(now time.Time, position float64) color.NRGBA {
	base := uikit.WithAlpha(s.theme.Colors.OnSurfaceVariant, 0.55)
	highlight := s.theme.Colors.OnSurface
	center := -0.25 + s.shimmerPhase(now)*1.5
	dist := math.Abs(position - center)
	if dist >= 0.30 {
		return base
	}
	t := 1 - dist/0.30
	weight := t * t * (3 - 2*t)
	return uikit.InterpolateColor(base, highlight, float32(weight))
}

func (s *Shell) requestShimmerFrame(gtx layout.Context) {
	s.requestAnimFrame(gtx)
}

func (s *Shell) shimmerSpans(now time.Time, value string, size unit.Sp, weight font.Weight) []richtext.SpanStyle {
	runes := []rune(value)
	if len(runes) > 72 {
		runes = append(runes[:71], '…')
	}
	spans := make([]richtext.SpanStyle, 0, len(runes))
	fontFace := s.theme.TextFont(weight)
	count := len(runes)
	for index, r := range runes {
		position := 0.0
		if count > 1 {
			position = float64(index) / float64(count-1)
		}
		spans = append(spans, richtext.SpanStyle{
			Font:    fontFace,
			Size:    size,
			Color:   s.shimmerColor(now, position),
			Content: string(r),
		})
	}
	return spans
}

func (s *Shell) layoutShimmerLabel(gtx layout.Context, value string, size unit.Sp, weight font.Weight, maxLines int) layout.Dimensions {
	s.requestShimmerFrame(gtx)
	lineHeight := unit.Sp(float32(size) * 1.4)
	if maxLines == 1 && gtx.Constraints.Max.X > 0 {
		// Prevent long animated labels from wrapping onto multiple lines on narrow panes.
		maxRunes := max(8, int(float32(gtx.Constraints.Max.X)/(float32(gtx.Sp(size))*0.56)))
		runes := []rune(value)
		if len(runes) > maxRunes {
			value = string(runes[:maxRunes-1]) + "…"
		}
	}
	rich := richtext.Text(nil, s.theme.Material.Shaper, s.shimmerSpans(gtx.Now, value, size, weight)...)
	rich.LineHeight = lineHeight
	rich.LineHeightScale = 1
	if maxLines == 1 {
		maxH := gtx.Sp(lineHeight)
		macro := op.Record(gtx.Ops)
		dims := rich.Layout(gtx)
		call := macro.Stop()
		if maxH > 0 && dims.Size.Y > maxH {
			dims.Size.Y = maxH
		}
		clipStack := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
		call.Add(gtx.Ops)
		clipStack.Pop()
		return dims
	}
	return rich.Layout(gtx)
}

// layoutLeftBorderBlock renders a quiet 1dp vertical rule beside the given
// content, used by expanded thinking blocks, nested tool output, and subagent
// details.
func (s *Shell) layoutLeftBorderBlock(gtx layout.Context, indent unit.Dp, content layout.Widget) layout.Dimensions {
	left := gtx.Dp(indent)
	innerGtx := gtx
	if innerGtx.Constraints.Max.X > left {
		innerGtx.Constraints.Max.X -= left
	} else {
		innerGtx.Constraints.Max.X = 0
	}
	if innerGtx.Constraints.Min.X > innerGtx.Constraints.Max.X {
		innerGtx.Constraints.Min.X = innerGtx.Constraints.Max.X
	}
	innerGtx.Constraints.Min.Y = 0
	macro := op.Record(gtx.Ops)
	dims := content(innerGtx)
	call := macro.Stop()
	if dims.Size.Y > 0 {
		width := max(1, gtx.Dp(1))
		paint.FillShape(gtx.Ops, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.8), clip.Rect{
			Min: image.Pt(0, 0),
			Max: image.Pt(width, dims.Size.Y),
		}.Op())
	}
	trans := op.Offset(image.Pt(left, 0)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	trans.Pop()
	dims.Size.X = min(gtx.Constraints.Max.X, dims.Size.X+left)
	return dims
}

func formatThoughtDuration(item desktopstate.TimelineItem) string {
	if item.StartedAt.IsZero() || item.FinishedAt.IsZero() || item.FinishedAt.Before(item.StartedAt) {
		return ""
	}
	seconds := int(item.FinishedAt.Sub(item.StartedAt).Round(time.Second) / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	return fmt.Sprintf("%ds", seconds)
}

func formatThinkingElapsed(now time.Time, item desktopstate.TimelineItem) string {
	if item.StartedAt.IsZero() || now.IsZero() || now.Before(item.StartedAt) {
		return ""
	}
	seconds := int(now.Sub(item.StartedAt) / time.Second)
	if seconds < 0 {
		seconds = 0
	}
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

func (s *Shell) layoutActiveThinkingIndicator(gtx layout.Context, session desktopstate.SessionState) layout.Dimensions {
	label := "Working…"
	return uikit.Inset{Top: 6, Bottom: 8, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.layoutWorkingSpinner(gtx, gtx.Dp(13))
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutShimmerLabel(gtx, label, textLabelSmall, font.Normal, 1)
				})
			}),
		)
	})
}
