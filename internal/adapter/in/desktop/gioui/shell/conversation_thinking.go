//go:build desktop || desktop_gio

package shell

import (
	"fmt"
	"image/color"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/widget"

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

func (s *Shell) layoutThinkingBlock(gtx layout.Context, key conversationCacheKey, parsed parsedAssistantMessage) layout.Dimensions {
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
	if !parsed.thinkingDone {
		statusLabel = "Thinking in progress…"
	} else if count := strings.Count(parsed.thinkingText, "\n") + 1; count > 1 {
		statusLabel = fmt.Sprintf("Thought process (%d lines)", count)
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
					return uikit.Inset{Top: 4, Bottom: 4, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.LayoutActionIcon(gtx, uikit.KindStar, 12, s.theme.Colors.OnSurfaceVariant)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return s.layoutLabel(gtx, statusLabel, textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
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
			return uikit.Inset{Top: 2, Bottom: 4, Left: 19, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return s.layoutLabel(gtx, thinkingText, textBodySmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 0)
			})
		}),
	)
}

func (s *Shell) layoutActiveThinkingIndicator(gtx layout.Context, session desktopstate.SessionState) layout.Dimensions {
	label := "Protonman is working…"
	if session.Runtime.Reasoning != "" && session.Runtime.Reasoning != "none" {
		label = "Thinking and working (reasoning: " + session.Runtime.Reasoning + ")…"
	}

	return uikit.Inset{Top: 6, Bottom: 8, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.LayoutActionIcon(gtx, uikit.KindStar, 12, s.theme.Colors.Secondary)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutLabel(gtx, label, textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
				})
			}),
		)
	})
}
