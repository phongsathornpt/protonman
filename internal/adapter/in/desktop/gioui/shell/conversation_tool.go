//go:build desktop || desktop_gio

package shell

import (
	"fmt"
	"image"
	"image/color"
	"strconv"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	conversationcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/conversation"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/base/diffutil"
	"github.com/phongsathornpt/protonman/internal/base/strutil"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

// Tool-call rendering: bounded streaming text, tool-output paging, diff
// detection, and the subagent activity item.
func streamingText(source string) string {
	return conversationcomponent.StreamingText(source)
}

func toolCategoryIcon(title string) uikit.IconKind {
	switch conversationcomponent.ToolCategoryIcon(title) {
	case "terminal":
		return uikit.KindTerminal
	case "folder":
		return uikit.KindFolder
	case "search":
		return uikit.KindSearch
	case "compose":
		return uikit.KindCompose
	default:
		return uikit.KindSettings
	}
}

func (s *Shell) toolDiffInfo(toolKey, text string) toolDiffCacheEntry {
	return s.toolDiffInfoRev(toolKey, text, 0)
}

// toolDiffInfoRev is toolDiffInfo with a TimelineItem revision: a matching
// non-zero revision proves the text unchanged without a full comparison.
func (s *Shell) toolDiffInfoRev(toolKey, text string, rev uint64) toolDiffCacheEntry {
	if cached, ok := s.toolDiffCache.Get(toolKey); ok &&
		((rev != 0 && cached.rev == rev) || (rev == 0 && cached.source == text)) {
		return cached
	}
	res := conversationcomponent.ToolDiffInfo(nil, toolKey, text)
	retained := res.Source
	if rev != 0 {
		// Rev-keyed hits never read source; don't pin the full tool output.
		retained = ""
	}
	entry := toolDiffCacheEntry{
		source:    retained,
		rev:       rev,
		isDiff:    res.IsDiff,
		filename:  res.Filename,
		additions: res.Additions,
		deletions: res.Deletions,
		preview:   res.Preview,
		omitted:   res.Omitted,
	}
	s.toolDiffCache.Put(toolKey, entry)
	return entry
}

func (s *Shell) layoutToolItem(gtx layout.Context, sessionID string, index int, item desktopstate.TimelineItem, foreground color.NRGBA, embedded ...bool) layout.Dimensions {
	nested := len(embedded) > 0 && embedded[0]
	itemInset := uikit.Inset{Top: 4, Bottom: 4, Left: 16, Right: 16}
	if nested {
		itemInset = uikit.Inset{Top: 2, Bottom: 2, Left: 6, Right: 6}
	}
	toolKey := item.ID
	if toolKey == "" {
		toolKey = fmt.Sprintf("%s:tool:%d", sessionID, index)
	}
	cacheKey := makeConversationCacheKey(sessionID, index, item)

	if s.toolExpandButtons == nil {
		s.toolExpandButtons = make(map[string]*widget.Clickable)
	}
	btn, ok := s.toolExpandButtons[toolKey]
	if !ok {
		pruneButtonMap(s.toolExpandButtons)
		btn = new(widget.Clickable)
		s.toolExpandButtons[toolKey] = btn
	}

	if s.toolExpanded == nil {
		s.toolExpanded = make(map[string]bool)
	}
	if btn.Clicked(gtx) {
		pruneButtonMap(s.toolExpanded)
		s.toolExpanded[toolKey] = !s.toolExpanded[toolKey]
	}

	status := strings.TrimSpace(item.Status)
	statusColor := s.theme.Colors.OnSurfaceVariant
	statusLabel := "Unknown"
	isFailed := false
	isRunning := false
	if status != "" {
		statusLabel = humanToolStatus(status)
		switch strings.ToLower(status) {
		case "completed", "success", "ok":
			statusColor = s.theme.Colors.OnSuccessContainer
		case "running", "in_progress":
			statusColor = s.theme.Colors.Primary
			isRunning = true
		case "failed", "error":
			statusColor = s.theme.Colors.OnErrorContainer
			isFailed = true
		case "canceled", "cancelled":
			statusColor = s.theme.Colors.OnSurfaceVariant
		}
	}

	// Diff classification is skipped while output streams: the text changes
	// every flush, so the cache would miss and re-analyze anyway, and the
	// plain running layout is correct until the tool completes.
	if !item.Streaming {
		if diff := s.toolDiffInfoRev(toolKey, item.Text, item.Rev); diff.isDiff {
			return s.layoutDiffToolItem(gtx, cacheKey, toolKey, item, diff, statusLabel, statusColor, isFailed, nested)
		}
	}

	if item.Historical && !nested {
		return s.layoutHistoricalToolItem(gtx, sessionID, index, item, cacheKey, toolKey, btn, statusLabel, statusColor, isFailed)
	}

	displayTitle := item.Title
	if displayTitle == "" {
		displayTitle = "Tool call"
	}

	expanded, hasExplicit := s.toolExpanded[toolKey]
	if !hasExplicit {
		expanded = isRunning || isFailed
	}

	chevron := uikit.KindChevronRight
	if expanded {
		chevron = uikit.KindChevronDown
	}

	icon := toolCategoryIcon(item.Title)
	if nested {
		return s.layoutEmbeddedToolItem(gtx, cacheKey, toolKey, item, btn, statusLabel, statusColor, isFailed, expanded)
	}

	headerBg := s.theme.Colors.SurfaceContainerHigh
	headerBorder := s.theme.Colors.OutlineVariant
	borderWidth := 1
	radius := shapeMedium
	if btn.Hovered() {
		headerBg = s.theme.Colors.SurfaceContainerHighest
		headerBorder = s.theme.Colors.Primary
	}

	return itemInset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims := btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.Y = gtx.Dp(36)
					semantic.Button.Add(gtx.Ops)
					return s.roundedBorderSurface(gtx, radius, headerBg, headerBorder, borderWidth, func(gtx layout.Context) layout.Dimensions {
						semantic.DescriptionOp(s.conversationDescription(cacheKey, item)).Add(gtx.Ops)
						return uikit.Inset{Top: 5, Bottom: 5, Left: 10, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							titleSize := textBodyMedium
							titleWeight := font.Medium
							titleColor := s.theme.Colors.OnSurface
							if nested {
								titleSize = textBodySmall
								titleWeight = font.Normal
								titleColor = s.theme.Colors.OnSurfaceVariant
							}
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									iconColor := s.theme.Colors.Primary
									iconSize := unit.Dp(15)
									if nested {
										iconColor = s.theme.Colors.OnSurfaceVariant
										iconSize = 13
									}
									return uikit.LayoutActionIcon(gtx, icon, iconSize, iconColor)
								}),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutLabel(gtx, displayTitle, titleSize, titleWeight, titleColor, 1)
									})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return s.statusDot(gtx, statusColor, 6)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return s.layoutLabel(gtx, statusLabel, textLabelSmall, font.Medium, statusColor, 1)
											})
										}),
									)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return uikit.LayoutActionIcon(gtx, chevron, 12, s.theme.Colors.OnSurfaceVariant)
									})
								}),
							)
						})
					})
				})
				if gtx.Focused(btn) {
					widget.Border{Color: s.theme.Colors.Primary, CornerRadius: shapeMedium, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return dims
					})
				}
				return dims
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !expanded {
					return layout.Dimensions{}
				}
				return s.layoutToolOutputBody(gtx, cacheKey, toolKey, item)
			}),
		)
	})
}

func historicalToolPreview(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	preview := strings.Join(strings.Fields(expandToolTabs(line, 8)), " ")
	if preview == "" {
		return "No output"
	}
	return preview
}

func (s *Shell) historicalButtonSurface(gtx layout.Context, btn *widget.Clickable, content layout.Widget) layout.Dimensions {
	background := color.NRGBA{}
	if btn.Pressed() {
		background = s.theme.Colors.SurfaceContainerHigh
	} else if btn.Hovered() {
		background = s.theme.Colors.SurfaceContainerLow
	}
	if background.A == 0 {
		return content(gtx)
	}
	return s.roundedSurface(gtx, shapeSmall, background, content)
}

func (s *Shell) layoutHistoricalToolHeader(gtx layout.Context, displayTitle string, icon uikit.IconKind, statusLabel string, statusColor color.NRGBA, isFailed bool, chevron uikit.IconKind) layout.Dimensions {
	statusTextColor := s.theme.Colors.OnSurfaceVariant
	if isFailed {
		statusTextColor = statusColor
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.LayoutActionIcon(gtx, icon, 12, s.theme.Colors.OnSurfaceVariant)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return s.layoutLabel(gtx, displayTitle, textLabelSmall, font.Medium, s.theme.Colors.OnSurface, 1)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 9}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return s.statusDot(gtx, statusColor, 5)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return s.layoutLabel(gtx, statusLabel, textLabelSmall, font.Normal, statusTextColor, 1)
						})
					}),
				)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return uikit.LayoutActionIcon(gtx, chevron, 12, s.theme.Colors.OnSurfaceVariant)
			})
		}),
	)
}

// layoutHistoricalToolItem renders a replayed historical tool result as a
// compact disclosure row: a quiet header plus a one-line mono preview when
// collapsed, expanding inline to the full tab-aligned output without nested
// card borders.
func (s *Shell) layoutHistoricalToolItem(gtx layout.Context, sessionID string, index int, item desktopstate.TimelineItem, cacheKey conversationCacheKey, toolKey string, btn *widget.Clickable, statusLabel string, statusColor color.NRGBA, isFailed bool) layout.Dimensions {
	displayTitle := item.Title
	if displayTitle == "" {
		displayTitle = "Tool call"
	}
	icon := toolCategoryIcon(item.Title)
	expanded := s.toolExpanded[toolKey]
	chevron := uikit.KindChevronRight
	if expanded {
		chevron = uikit.KindChevronDown
	}
	padded := func(content layout.Widget) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 4, Bottom: 4, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return content(gtx)
			})
		}
	}
	headerButton := func(gtx layout.Context, includePreview bool) layout.Dimensions {
		if includePreview {
			gtx.Constraints.Min.Y = gtx.Dp(28)
		} else {
			gtx.Constraints.Min.Y = gtx.Dp(26)
		}
		dims := btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			semantic.Button.Add(gtx.Ops)
			semantic.DescriptionOp(s.conversationDescription(cacheKey, item)).Add(gtx.Ops)
			content := func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 3, Bottom: 3, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					children := []layout.FlexChild{
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return s.layoutHistoricalToolHeader(gtx, displayTitle, icon, statusLabel, statusColor, isFailed, chevron)
						}),
					}
					if includePreview {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 5, Left: 18, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutMonoLabel(gtx, historicalToolPreview(item.Text), textBodySmall, font.Normal,
									uikit.WithAlpha(s.theme.Colors.OnSurfaceVariant, 0.78), 1)
							})
						}))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
				})
			}
			return s.historicalButtonSurface(gtx, btn, content)
		})
		if gtx.Focused(btn) {
			widget.Border{Color: s.theme.Colors.Primary, CornerRadius: shapeSmall, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return dims
			})
		}
		return dims
	}

	return padded(func(gtx layout.Context) layout.Dimensions {
		if !expanded {
			return headerButton(gtx, true)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return headerButton(gtx, false)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return s.layoutMessageCopyButton(gtx, conversationButtonKey(sessionID, "historical-copy", index, item), item.Text)
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 6, Left: 24, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					if strings.TrimSpace(item.Text) == "" {
						return s.layoutLabel(gtx, "No output", textBodySmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
					}
					return s.layoutToolText(gtx, cacheKey, item.Text, item.Rev, 0)
				})
			}),
		)
	})(gtx)
}

type toolOutputPageButtons struct {
	previous widget.Clickable
	next     widget.Clickable
	collapse widget.Clickable
}

func (s *Shell) toolOutputPageState(key conversationCacheKey) *toolOutputPageButtons {
	if s.toolOutputPages == nil {
		s.toolOutputPages = make(map[conversationCacheKey]*toolOutputPageButtons)
	}
	pages := s.toolOutputPages[key]
	if pages == nil {
		s.admitExpansionKey(key)
		pages = new(toolOutputPageButtons)
		s.toolOutputPages[key] = pages
	}
	return pages
}

func toolOutputWindow(source string, page int) (text string, pageCount, current int) {
	return conversationcomponent.ToolOutputWindow(source, page)
}

// numberedLine is one parsed line of numbered tool output (the read
// tool's `%6d\t` line-number prefix). Number is the unpadded digits;
// text is the content after the tab.
type numberedLine struct {
	number string
	text   string
}

// parseNumberedLines splits text and reports whether it looks like
// line-numbered output: at least three numbered lines and at least half of
// the non-empty lines numbered (a "Historical tool … result:" header line
// before the numbered body still qualifies). Number width is normalized by
// left-padding to the widest number so the gutter aligns in monospace.
func parseNumberedLines(text string) (lines []numberedLine, numbered bool) {
	rawLines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	lines = make([]numberedLine, 0, len(rawLines))
	numberedCount, nonEmpty := 0, 0
	maxDigits := 0
	for _, raw := range rawLines {
		line := strings.TrimSuffix(raw, "\r")
		if strings.TrimSpace(line) != "" {
			nonEmpty++
		}
		num, rest, ok := splitNumberedLine(line)
		if ok {
			numberedCount++
			if len(num) > maxDigits {
				maxDigits = len(num)
			}
		}
		lines = append(lines, numberedLine{number: num, text: restOrLine(num, rest, ok, line)})
	}
	if numberedCount < 3 || nonEmpty == 0 || numberedCount*2 < nonEmpty {
		return lines, false
	}
	for i := range lines {
		if lines[i].number != "" {
			lines[i].number = strings.Repeat(" ", maxDigits-len(lines[i].number)) + lines[i].number
		}
		lines[i].text = expandToolTabs(lines[i].text, 8)
	}
	return lines, true
}

func restOrLine(num, rest string, ok bool, line string) string {
	if ok {
		return rest
	}
	return line
}

// splitNumberedLine parses a leading `%6d\t`-style prefix: optional spaces,
// digits, then a tab. ok is false for unnumbered lines.
func splitNumberedLine(line string) (num, rest string, ok bool) {
	i := 0
	for i < len(line) && line[i] == ' ' {
		i++
	}
	start := i
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	if i == start || i >= len(line) || line[i] != '\t' {
		return "", line, false
	}
	return line[start:i], line[i+1:], true
}

// layoutNumberedText renders line-numbered tool output with a right-aligned
// number gutter (dimmed) and the content beside it, so wrapped continuations
// align under the content instead of under the numbers. Unnumbered lines
// (headers) span the content column under a spacer matching the gutter.
func (s *Shell) layoutNumberedText(gtx layout.Context, lines []numberedLine) layout.Dimensions {
	children := make([]layout.FlexChild, 0, len(lines))
	// Precompute the gutter width from the first numbered line (all numbers
	// are padded to the same rune count, and the face is monospace) so a
	// leading unnumbered header line aligns with the content column instead
	// of measuring width 0 before the first numbered row lays out.
	gutterWidth := 0
	for _, line := range lines {
		if line.number == "" {
			continue
		}
		var scratch op.Ops
		mgtx := gtx
		mgtx.Ops = &scratch
		gutterWidth = s.layoutMonoLabel(mgtx, line.number, textBodySmall, font.Normal, s.theme.Colors.Outline, 1).Size.X
		break
	}
	for _, line := range lines {
		line := line
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if line.number == "" {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Spacer{Width: gtx.Metric.PxToDp(gutterWidth)}.Layout(gtx)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return s.layoutMonoLabel(gtx, breakOpportunities(line.text), textBodySmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 0)
					}),
				)
			}
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutMonoLabel(gtx, line.number, textBodySmall, font.Normal, s.theme.Colors.Outline, 1)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return s.layoutLabel(gtx, "│", textBodySmall, font.Normal, s.theme.Colors.Outline, 1)
					})
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return s.layoutMonoLabel(gtx, breakOpportunities(line.text), textBodySmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 0)
					})
				}),
			)
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

// toolTextCacheEntry memoizes parsed numbered lines (and the
// break-opportunity-transformed plain text) per item revision, so expanded
// tool bodies don't re-split/rebuild their representation every frame.
type toolTextCacheEntry struct {
	rev      uint64
	numbered bool
	lines    []numberedLine
	plain    string
}

// layoutToolText renders tool body text, using the number-gutter layout when
// the text is line-numbered output (read results) and plain mono otherwise.
// Parsed lines are cached by item revision when rev is non-zero.
func (s *Shell) layoutToolText(gtx layout.Context, key conversationCacheKey, text string, rev uint64, maxLines int) layout.Dimensions {
	if rev != 0 {
		if cached, ok := s.numberedTextCache.Get(key); ok && cached.rev == rev {
			return s.renderToolText(gtx, cached, maxLines)
		}
	}
	lines, numbered := parseNumberedLines(text)
	entry := toolTextCacheEntry{rev: rev, numbered: numbered, lines: lines, plain: breakOpportunities(expandToolTabs(text, 8))}
	if rev != 0 {
		s.numberedTextCache.Put(key, entry)
	}
	return s.renderToolText(gtx, entry, maxLines)
}

func (s *Shell) renderToolText(gtx layout.Context, entry toolTextCacheEntry, maxLines int) layout.Dimensions {
	if entry.numbered {
		lines := entry.lines
		if maxLines > 0 && len(lines) > maxLines {
			lines = lines[:maxLines]
		}
		return s.layoutNumberedText(gtx, lines)
	}
	return s.layoutMonoLabel(gtx, entry.plain, textBodySmall, font.Normal, s.theme.Colors.OnSurfaceVariant, maxLines)
}

// expandToolTabs converts terminal tabs to deterministic monospace columns.
// Gio's shaper drops tab glyphs, which collapses column-separated output such
// as `du -sh` directory sizes into unreadable adjacent text.
func expandToolTabs(text string, tabWidth int) string {
	return strutil.ExpandTabs(text, tabWidth)
}

// breakOpportunities inserts zero-width spaces after slashes in long text so
// the wrapper can break path-like tokens at separators instead of splitting
// mid-name. Display-only; copy actions use the original text.
func breakOpportunities(text string) string {
	if len(text) <= 100 || !strings.Contains(text, "/") {
		return text
	}
	return strings.ReplaceAll(text, "/", "/\u200b")
}

// layoutToolOutputBody wraps tool output in a subtle container so dense
// terminal/file output reads as one scannable block distinct from prose.
func (s *Shell) layoutToolOutputBody(gtx layout.Context, key conversationCacheKey, toolKey string, item desktopstate.TimelineItem) layout.Dimensions {
	return s.roundedBorderSurface(gtx, shapeSmall, s.theme.Colors.SurfaceContainerLowest, s.theme.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 8, Bottom: 8, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return s.layoutToolOutputBodyContent(gtx, key, toolKey, item)
		})
	})
}

func (s *Shell) layoutToolOutputBodyContent(gtx layout.Context, key conversationCacheKey, toolKey string, item desktopstate.TimelineItem) layout.Dimensions {
	text := item.Text
	if strings.TrimSpace(text) == "" {
		return s.layoutLabel(gtx, "No output yet", textBodySmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
	}
	if len(text) <= maxToolOutputUnpagedBytes {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Spacer{}.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return s.layoutMessageCopyButton(gtx, toolKey+":copy", text)
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutToolText(gtx, key, text, item.Rev, 0)
				})
			}),
		)
	}

	pages := s.toolOutputPageState(key)
	expanded := s.conversationExpanded[key]
	if !expanded {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Spacer{}.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return s.layoutMessageCopyButton(gtx, toolKey+":copy", text)
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				previewKey := key
				previewKey.itemID += ":preview"
				return s.layoutToolText(gtx, previewKey, largeMessagePreview(text), item.Rev, largeMessagePreviewLines)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.layoutButton(gtx, &pages.collapse, "Show full output", true, func() {
					s.conversationExpanded[key] = true
				})
			}),
		)
	}

	page := 0
	if stored, ok := s.conversationPage[key]; ok {
		page = stored
	}
	pageText, pageCount, current := toolOutputWindow(text, page)
	s.conversationPage[key] = current
	copyText := text
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Spacer{}.Layout(gtx)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutMessageCopyButton(gtx, toolKey+":copy", copyText)
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			pageKey := key
			pageKey.itemID += ":page" + strconv.Itoa(current)
			return s.layoutToolText(gtx, pageKey, pageText, item.Rev, 0)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			label := "Part " + strconv.Itoa(current+1) + " of " + strconv.Itoa(pageCount)
			return s.layoutLabel(gtx, label, textLabelMedium, font.Medium, s.theme.Colors.OnSurfaceVariant, 1)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutButton(gtx, &pages.previous, "Previous part", current > 0, func() {
						if page, ok := s.conversationPage[key]; ok && page > 0 {
							s.conversationPage[key] = page - 1
						}
					})
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Spacer{}.Layout(gtx)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutButton(gtx, &pages.next, "Next part", current < pageCount-1, func() {
						s.conversationPage[key] = current + 1
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return s.layoutButton(gtx, &pages.collapse, "Show less", true, func() {
							s.conversationExpanded[key] = false
							s.conversationPage[key] = 0
						})
					})
				}),
			)
		}),
	)
}

func (s *Shell) layoutDiffToolItem(gtx layout.Context, cacheKey conversationCacheKey, toolKey string, item desktopstate.TimelineItem, diff toolDiffCacheEntry, statusLabel string, statusColor color.NRGBA, isFailed bool, embedded bool) layout.Dimensions {
	itemInset := uikit.Inset{Top: 4, Bottom: 4, Left: 16, Right: 16}
	if embedded {
		itemInset = uikit.Inset{Top: 2, Bottom: 2, Left: 6, Right: 6}
	}
	adds, dels := diff.additions, diff.deletions
	displayTitle := item.Title
	if diff.filename != "" {
		displayTitle = diff.filename
	}
	if displayTitle == "" {
		displayTitle = "Tool call"
	}

	btn, ok := s.toolExpandButtons[toolKey]
	if !ok {
		pruneButtonMap(s.toolExpandButtons)
		btn = new(widget.Clickable)
		s.toolExpandButtons[toolKey] = btn
	}
	if btn.Clicked(gtx) {
		pruneButtonMap(s.toolExpanded)
		s.toolExpanded[toolKey] = !s.toolExpanded[toolKey]
	}

	expanded, hasExplicit := s.toolExpanded[toolKey]
	if !hasExplicit {
		// Diffs default collapsed like plain tool items: expanded previews
		// re-render their line list on every frame while scrolling through
		// history, which dominated frame cost in diff-heavy sessions.
		// Failed edits default expanded (like plain tools) so the failure
		// output is visible without hunting for the chevron. Historical
		// results stay expanded because they are replayed evidence.
		expanded = isFailed || item.Historical || (embedded && isRunningToolStatus(item.Status))
	}

	if embedded {
		return s.layoutEmbeddedDiffToolItem(gtx, cacheKey, toolKey, item, diff, btn, expanded, isFailed)
	}
	chevron := uikit.KindChevronRight
	if expanded {
		chevron = uikit.KindChevronDown
	}

	headerBg := s.theme.Colors.SurfaceContainerHigh
	headerBorder := s.theme.Colors.OutlineVariant
	borderWidth := 1
	radius := shapeMedium
	if btn.Hovered() {
		headerBg = s.theme.Colors.SurfaceContainerHighest
		headerBorder = s.theme.Colors.Primary
	}

	previewLines, omitted := diff.preview, diff.omitted

	return itemInset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims := btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.Y = gtx.Dp(36)
					semantic.Button.Add(gtx.Ops)
					return s.roundedBorderSurface(gtx, radius, headerBg, headerBorder, borderWidth, func(gtx layout.Context) layout.Dimensions {
						semantic.DescriptionOp(s.conversationDescription(cacheKey, item)).Add(gtx.Ops)
						return uikit.Inset{Top: 6, Bottom: 6, Left: 10, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							children := []layout.FlexChild{
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.LayoutActionIcon(gtx, uikit.KindEdit, 15, s.theme.Colors.Primary)
								}),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutLabel(gtx, displayTitle, textBodyMedium, font.Medium, s.theme.Colors.OnSurface, 1)
									})
								}),
							}
							if diff.filename != "" && adds == 0 && dels == 0 {
								children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutLabel(gtx, "renamed", textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
									})
								}))
							}
							if adds > 0 {
								children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutLabel(gtx, fmt.Sprintf("+%d", adds), textLabelSmall, font.Medium, s.theme.Colors.DiffAdded, 1)
									})
								}))
							}
							if dels > 0 {
								children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutLabel(gtx, fmt.Sprintf("-%d", dels), textLabelSmall, font.Medium, s.theme.Colors.DiffDeleted, 1)
									})
								}))
							}
							children = append(children,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions { return s.statusDot(gtx, statusColor, 6) }),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return s.layoutLabel(gtx, statusLabel, textLabelSmall, font.Medium, statusColor, 1)
											})
										}),
									)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return uikit.LayoutActionIcon(gtx, chevron, 12, s.theme.Colors.OnSurfaceVariant)
									})
								}),
							)
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
						})
					})
				})
				if gtx.Focused(btn) {
					widget.Border{Color: s.theme.Colors.Primary, CornerRadius: radius, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return dims
					})
				}
				return dims
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !expanded || len(previewLines) == 0 {
					return layout.Dimensions{}
				}
				return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.roundedBorderSurface(gtx, shapeSmall, s.theme.Colors.SurfaceContainerLowest, s.theme.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 8, Bottom: 8, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lineChildren := make([]layout.FlexChild, 0, len(previewLines)+2)
							lineChildren = append(lineChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										return layout.Spacer{}.Layout(gtx)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return s.layoutMessageCopyButton(gtx, toolKey+":diffcopy", item.Text)
									}),
								)
							}))
							for _, line := range previewLines {
								lineStr := line
								lineChildren = append(lineChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return s.layoutDiffLine(gtx, lineStr)
								}))
							}
							if omitted > 0 {
								lineChildren = append(lineChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutLabel(gtx, fmt.Sprintf("… %d more lines omitted", omitted), textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
									})
								}))
							}
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx, lineChildren...)
						})
					})
				})
			}),
		)
	})
}

func (s *Shell) layoutDiffLine(gtx layout.Context, line string) layout.Dimensions {
	lineColor := s.theme.Colors.OnSurfaceVariant
	lineBg := color.NRGBA{}

	switch diffutil.ClassifyLine(line) {
	case diffutil.LineAdd:
		lineColor = s.theme.Colors.DiffAdded
		lineBg = s.theme.Colors.DiffAddedContainer
	case diffutil.LineDelete:
		lineColor = s.theme.Colors.DiffDeleted
		lineBg = s.theme.Colors.DiffDeletedContainer
	case diffutil.LineHunk:
		lineColor = s.theme.Colors.Tertiary
	}

	displayLine := expandToolTabs(line, 8)
	content := func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		return uikit.Inset{Top: 2, Bottom: 2, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return s.layoutMonoLabel(gtx, displayLine, textBodySmall, font.Normal, lineColor, 1)
		})
	}

	if lineBg.A > 0 {
		return s.roundedSurface(gtx, shapeSmall, lineBg, content)
	}
	return content(gtx)
}

// layoutEmbeddedDiffLine renders diff lines inside an activity group using the
// reference's quiet text-only style (no solid background strips) and 8-column
// tab expansion matching layoutToolText.
func (s *Shell) layoutEmbeddedDiffLine(gtx layout.Context, line string) layout.Dimensions {
	lineColor := s.theme.Colors.OnSurfaceVariant
	switch diffutil.ClassifyLine(line) {
	case diffutil.LineAdd:
		lineColor = s.theme.Colors.DiffAdded
	case diffutil.LineDelete:
		lineColor = s.theme.Colors.DiffDeleted
	case diffutil.LineHunk:
		lineColor = uikit.WithAlpha(s.theme.Colors.OnSurfaceVariant, 0.72)
	}
	return uikit.Inset{Top: 1, Bottom: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return s.layoutMonoLabel(gtx, expandToolTabs(line, 8), textBodySmall, font.Normal, lineColor, 1)
	})
}

func (s *Shell) statusDot(gtx layout.Context, tint color.NRGBA, sizeDp int) layout.Dimensions {
	if sizeDp <= 0 {
		sizeDp = 6
	}
	size := gtx.Dp(unit.Dp(sizeDp))
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	return s.roundedSurface(gtx, shapeFull, tint, func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(size, size)}
	})
}

func subagentStatusPresentation(status string, theme *Theme) (label string, tint color.NRGBA) {
	tint = theme.Colors.OnSurfaceVariant
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "completed", "integrated":
		label, tint = "Completed", theme.Colors.OnSuccessContainer
	case "running", "farming", "roaming":
		label, tint = "Running", theme.Colors.Primary
	case "sticking":
		label, tint = "Result ready", theme.Colors.Primary
	case "failed", "b", "care":
		label, tint = "Failed", theme.Colors.OnErrorContainer
	case "canceled", "cancelled":
		label, tint = "Canceled", theme.Colors.OnSurfaceVariant
	case "queued":
		label, tint = "Queued", theme.Colors.OnSurfaceVariant
	case "", "pending":
		label, tint = "Pending", theme.Colors.OnSurfaceVariant
	default:
		label = humanToolStatus(status)
	}
	return label, tint
}

func (s *Shell) layoutSubagentItem(gtx layout.Context, sessionID string, subagent desktopstate.SubagentState, embedded ...bool) layout.Dimensions {
	nested := len(embedded) > 0 && embedded[0]
	itemInset := uikit.Inset{Top: 5, Bottom: 5, Left: 16, Right: 16}
	if nested {
		itemInset = uikit.Inset{Top: 4, Bottom: 4, Left: 6, Right: 6}
	}
	profile := strings.ToLower(strings.TrimSpace(subagent.Profile))
	title := "Subagent"
	switch profile {
	case "strength", "str":
		title = "Strength"
	case "agility", "agi":
		title = "Agility"
	case "intelligence", "int":
		title = "Intelligence"
	default:
		if profile != "" {
			title = strings.ToUpper(profile[:1]) + profile[1:]
		}
	}
	steps := subagentStepViews(subagent)
	key := sessionID + ":subagent:" + strings.TrimSpace(subagent.ID)
	if strings.TrimSpace(subagent.ID) == "" {
		key = sessionID + ":subagent:" + profile + ":" + strings.TrimSpace(subagent.Task)
	}
	if s.subagentExpanded == nil {
		s.subagentExpanded = make(map[string]bool)
	}
	if s.subagentButtons == nil {
		s.subagentButtons = make(map[string]*widget.Clickable)
	}
	btn := s.subagentButtons[key]
	if btn == nil {
		pruneButtonMap(s.subagentButtons)
		btn = new(widget.Clickable)
		s.subagentButtons[key] = btn
	}
	expanded := isRunningAgentStatus(subagent.Status)
	if value, ok := s.subagentExpanded[key]; ok {
		expanded = value
	}
	if btn.Clicked(gtx) {
		expanded = !expanded
		pruneButtonMap(s.subagentExpanded)
		s.subagentExpanded[key] = expanded
	}
	chevron := uikit.KindChevronDown
	if !expanded {
		chevron = uikit.KindChevronRight
	}

	stepCountLabel := fmt.Sprintf("%d step%s", len(steps), pluralSuffix(len(steps)))
	return itemInset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.Y = gtx.Dp(26)
					semantic.Button.Add(gtx.Ops)
					semantic.SelectedOp(expanded).Add(gtx.Ops)
					semantic.DescriptionOp("Delegated agent " + subagent.Profile + ", " + subagent.Status + ", " + subagent.Task + ", " + stepCountLabel).Add(gtx.Ops)
					bg := color.NRGBA{}
					if btn.Hovered() || btn.Pressed() {
						bg = s.theme.Colors.SurfaceContainerLow
					}
					return s.roundedSurface(gtx, shapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 2, Bottom: 2, Left: 2, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							taskTitle := strings.TrimSpace(subagent.Task)
							if taskTitle == "" {
								taskTitle = title
							}
							running := isRunningAgentStatus(subagent.Status)
							failed := isTerminalFailureStatus(subagent.Status)
							return centerRowVertically(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										if running {
											return s.statusDot(gtx, s.theme.Colors.Primary, 6)
										}
										if failed {
											return uikit.LayoutActionIcon(gtx, uikit.KindClose, 12, s.theme.Colors.OnErrorContainer)
										}
										return uikit.LayoutActionIcon(gtx, uikit.KindCheck, 12, s.theme.Colors.OnSurfaceVariant)
									}),
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										return uikit.Inset{Left: 7, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											// Keep "subagent" directly after short titles while reserving
											// space so long titles truncate without hiding the tag.
											tagReserve := gtx.Dp(64)
											titleMax := max(0, gtx.Constraints.Max.X-tagReserve)
											return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
												layout.Rigid(func(gtx layout.Context) layout.Dimensions {
													if titleMax > 0 && gtx.Constraints.Max.X > titleMax {
														gtx.Constraints.Max.X = titleMax
													}
													return s.layoutLabel(gtx, taskTitle, textLabelSmall, font.Medium, s.theme.Colors.OnSurface, 1)
												}),
												layout.Rigid(func(gtx layout.Context) layout.Dimensions {
													return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
														return s.layoutLabel(gtx, "subagent", textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
													})
												}),
												layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
													return layout.Spacer{}.Layout(gtx)
												}),
											)
										})
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return s.layoutLabel(gtx, stepCountLabel, textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return uikit.LayoutActionIcon(gtx, chevron, 12, s.theme.Colors.OnSurfaceVariant)
										})
									}),
								)
							})
						})
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !expanded || len(steps) == 0 {
					return layout.Dimensions{}
				}
				return uikit.Inset{Top: 2, Bottom: 2, Left: 4, Right: 0}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutLeftBorderBlock(gtx, 14, func(gtx layout.Context) layout.Dimensions {
						rows := make([]layout.FlexChild, 0, len(steps))
						for _, step := range steps {
							step := step
							rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return s.layoutSubagentStepRow(gtx, step)
							}))
						}
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
					})
				})
			}),
		)
	})
}

type subagentStepView struct {
	Verb    string
	Detail  string
	Status  string
	Running bool
	Failed  bool
}

func subagentStepViews(subagent desktopstate.SubagentState) []subagentStepView {
	if len(subagent.Steps) > 0 {
		out := make([]subagentStepView, 0, len(subagent.Steps))
		for _, step := range subagent.Steps {
			title := strings.TrimSpace(step.Title)
			if title == "" {
				continue
			}
			verb, detail := splitSubagentStepTitle(title)
			out = append(out, newSubagentStepView(verb, detail, step.Status))
		}
		return out
	}
	out := make([]subagentStepView, 0, 3)
	if task := strings.TrimSpace(subagent.Task); task != "" {
		verb, detail := splitSubagentStepTitle(task)
		status := subagent.Status
		if !isRunningAgentStatus(status) && !isTerminalFailureStatus(status) {
			status = "completed"
		}
		out = append(out, newSubagentStepView(verb, detail, status))
	}
	summary := strings.TrimSpace(subagent.Summary)
	if summary != "" {
		lines := strings.Split(strings.ReplaceAll(summary, "\r\n", "\n"), "\n")
		filtered := make([]string, 0, len(lines))
		for _, line := range lines {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				filtered = append(filtered, trimmed)
			}
		}
		for index, line := range filtered {
			status := "completed"
			if index == len(filtered)-1 && isRunningAgentStatus(subagent.Status) {
				status = subagent.Status
			}
			if index == len(filtered)-1 && isTerminalFailureStatus(subagent.Status) {
				status = subagent.Status
			}
			verb, detail := splitSubagentStepTitle(line)
			out = append(out, newSubagentStepView(verb, detail, status))
		}
	}
	if len(out) == 0 {
		out = append(out, newSubagentStepView("Working", titleOrProfile(subagent), subagent.Status))
	}
	return out
}

func titleOrProfile(subagent desktopstate.SubagentState) string {
	for _, candidate := range []string{subagent.Task, subagent.Profile, subagent.ID} {
		if strings.TrimSpace(candidate) != "" {
			return strings.TrimSpace(candidate)
		}
	}
	return "task"
}

func isTerminalFailureStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "failed", "error", "canceled", "cancelled", "b":
		return true
	}
	return false
}

func splitSubagentStepTitle(title string) (verb, detail string) {
	title = strings.TrimSpace(title)
	if head, rest, ok := strings.Cut(title, " "); ok {
		return strings.TrimSpace(head), strings.TrimSpace(rest)
	}
	return title, ""
}

func newSubagentStepView(verb, detail, status string) subagentStepView {
	normalized := strings.ToLower(strings.TrimSpace(status))
	running := isRunningAgentStatus(normalized)
	failed := isTerminalFailureStatus(normalized)
	if normalized == "" {
		normalized = "completed"
	}
	return subagentStepView{Verb: verb, Detail: detail, Status: normalized, Running: running, Failed: failed}
}

func (s *Shell) layoutSubagentStepRow(gtx layout.Context, step subagentStepView) layout.Dimensions {
	gtx.Constraints.Min.Y = gtx.Dp(23)
	statusText := ""
	statusColor := s.theme.Colors.OnSurfaceVariant
	iconKind := toolCategoryIcon(step.Verb)
	iconColor := s.theme.Colors.OnSurfaceVariant
	if step.Running {
		statusText = "working"
		statusColor = s.theme.Colors.OnSurfaceVariant
	} else if step.Failed {
		statusText = "failed"
		statusColor = s.theme.Colors.OnErrorContainer
		iconKind = uikit.KindClose
		iconColor = s.theme.Colors.OnErrorContainer
	}
	return centerRowVertically(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if step.Running {
					return s.layoutWorkingSpinner(gtx, gtx.Dp(12))
				}
				return uikit.LayoutActionIcon(gtx, iconKind, 12, iconColor)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutLabel(gtx, step.Verb, textBodySmall, font.Medium, s.theme.Colors.OnSurface, 1)
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if step.Detail == "" {
					return layout.Spacer{}.Layout(gtx)
				}
				rightPad := unit.Dp(0)
				if statusText != "" {
					rightPad = 10
				}
				return uikit.Inset{Left: 5, Right: rightPad}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutLabel(gtx, step.Detail, textBodySmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if statusText == "" {
					return layout.Dimensions{}
				}
				return s.layoutLabel(gtx, statusText, textLabelSmall, font.Normal, statusColor, 1)
			}),
		)
	})
}

func humanToolStatus(status string) string {
	trimmed := strings.TrimSpace(status)
	if trimmed == "" {
		return "Unknown"
	}
	switch strings.ToLower(trimmed) {
	case "in_progress", "running":
		return "Running"
	case "completed", "success", "ok":
		return "Completed"
	case "failed", "error":
		return "Failed"
	case "canceled", "cancelled":
		return "Canceled"
	case "queued", "pending":
		return "Queued"
	}
	runes := []rune(strings.ReplaceAll(strings.ReplaceAll(trimmed, "_", " "), "-", " "))
	if len(runes) > 0 {
		runes[0] = []rune(strings.ToUpper(string(runes[0])))[0]
	}
	return string(runes)
}

// splitToolAction converts raw tool titles such as "bash: go test" into a
// compact action verb plus target for the step-row presentation.
func splitToolAction(title string) (verb, target string) {
	title = strings.TrimSpace(title)
	if head, rest, ok := strings.Cut(title, ":"); ok {
		title = strings.TrimSpace(head)
		target = strings.TrimSpace(rest)
	}
	switch strings.ToLower(title) {
	case "read":
		return "Read", target
	case "edit", "patch":
		return "Edited", target
	case "write":
		return "Wrote", target
	case "bash", "shell", "terminal", "git":
		return "Ran", target
	case "grep", "find", "ls", "search":
		return "Searched", target
	case "web":
		return "Fetched", target
	}
	if title == "" {
		title = "Tool"
	}
	return title, target
}

func formatTimelineDuration(item desktopstate.TimelineItem) string {
	if item.StartedAt.IsZero() || item.FinishedAt.IsZero() || item.FinishedAt.Before(item.StartedAt) {
		return ""
	}
	duration := item.FinishedAt.Sub(item.StartedAt)
	if duration < time.Second {
		return "<1s"
	}
	if duration < time.Minute {
		return fmt.Sprintf("%ds", int(duration/time.Second))
	}
	seconds := int(duration / time.Second)
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

func (s *Shell) layoutEmbeddedToolItem(gtx layout.Context, cacheKey conversationCacheKey, toolKey string, item desktopstate.TimelineItem, btn *widget.Clickable, statusLabel string, statusColor color.NRGBA, isFailed, expanded bool) layout.Dimensions {
	verb, target := splitToolAction(item.Title)
	if target == "" && item.Historical {
		target = compactInspectorText(historicalToolPreview(item.Text), 96)
	}
	icon := toolCategoryIcon(item.Title)
	timeLabel := ""
	if isRunningToolStatus(item.Status) {
		timeLabel = "working"
	} else if duration := formatTimelineDuration(item); duration != "" {
		timeLabel = duration
	} else if isFailed {
		timeLabel = strings.ToLower(statusLabel)
	}
	_ = statusColor
	headerWidget := func(gtx layout.Context) layout.Dimensions {
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = gtx.Dp(25)
			semantic.Button.Add(gtx.Ops)
			semantic.DescriptionOp(s.conversationDescription(cacheKey, item)).Add(gtx.Ops)
			bg := color.NRGBA{}
			if btn.Hovered() || btn.Pressed() {
				bg = s.theme.Colors.SurfaceContainerLow
			}
			return s.roundedSurface(gtx, shapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 2, Bottom: 2, Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					children := []layout.FlexChild{
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if isRunningToolStatus(item.Status) {
								return s.layoutWorkingSpinner(gtx, gtx.Dp(13))
							}
							return uikit.LayoutActionIcon(gtx, icon, 13, s.theme.Colors.OnSurfaceVariant)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, verb, textBodySmall, font.Medium, s.theme.Colors.OnSurface, 1)
							})
						}),
					}
					if target != "" {
						children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, target, textBodySmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
							})
						}))
					} else {
						children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Spacer{}.Layout(gtx)
						}))
					}
					if timeLabel != "" {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								color := s.theme.Colors.OnSurfaceVariant
								if isFailed {
									color = s.theme.Colors.OnErrorContainer
								}
								return s.layoutLabel(gtx, timeLabel, textLabelSmall, font.Normal, color, 1)
							})
						}))
					}
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
				})
			})
		})
	}
	bodyWidget := func(gtx layout.Context) layout.Dimensions {
		if !expanded || strings.TrimSpace(item.Text) == "" {
			return layout.Dimensions{}
		}
		return uikit.Inset{Top: 2, Bottom: 4, Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return s.layoutLeftBorderBlock(gtx, 14, func(gtx layout.Context) layout.Dimensions {
				return s.layoutNestedToolOutputContent(gtx, cacheKey, toolKey, item)
			})
		})
	}
	return uikit.Inset{Top: 1, Bottom: 1, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(headerWidget),
			layout.Rigid(bodyWidget),
		)
	})
}

func (s *Shell) layoutNestedToolOutputContent(gtx layout.Context, cacheKey conversationCacheKey, toolKey string, item desktopstate.TimelineItem) layout.Dimensions {
	text := item.Text
	if strings.TrimSpace(text) == "" {
		return layout.Dimensions{}
	}
	if len(text) > maxToolOutputUnpagedBytes {
		return s.layoutToolOutputBodyContent(gtx, cacheKey, toolKey, item)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutToolText(gtx, cacheKey, text, item.Rev, 0)
		}),
	)
}

func (s *Shell) layoutEmbeddedDiffToolItem(gtx layout.Context, cacheKey conversationCacheKey, toolKey string, item desktopstate.TimelineItem, diff toolDiffCacheEntry, btn *widget.Clickable, expanded, isFailed bool) layout.Dimensions {
	verb, target := splitToolAction(item.Title)
	if diff.filename != "" {
		target = diff.filename
	}
	if target == "" {
		target = strings.TrimSpace(item.Title)
	}
	if verb != "Edited" && verb != "Wrote" {
		verb = "Edited"
	}
	isRunning := isRunningToolStatus(item.Status)
	timeLabel := ""
	if isRunning {
		timeLabel = "working"
	} else if duration := formatTimelineDuration(item); duration != "" {
		timeLabel = duration
	} else if isFailed {
		timeLabel = "failed"
	}
	headerWidget := func(gtx layout.Context) layout.Dimensions {
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = gtx.Dp(25)
			semantic.Button.Add(gtx.Ops)
			semantic.DescriptionOp(s.conversationDescription(cacheKey, item)).Add(gtx.Ops)
			bg := color.NRGBA{}
			if btn.Hovered() || btn.Pressed() {
				bg = s.theme.Colors.SurfaceContainerLow
			}
			return s.roundedSurface(gtx, shapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 2, Bottom: 2, Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					children := []layout.FlexChild{
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if isRunning {
								return s.layoutWorkingSpinner(gtx, gtx.Dp(13))
							}
							return uikit.LayoutActionIcon(gtx, uikit.KindEdit, 13, s.theme.Colors.OnSurfaceVariant)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, verb, textBodySmall, font.Medium, s.theme.Colors.OnSurface, 1)
							})
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, target, textBodySmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
							})
						}),
					}
					if diff.filename != "" && diff.additions == 0 && diff.deletions == 0 {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, "renamed", textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
							})
						}))
					}
					if diff.additions > 0 {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, fmt.Sprintf("· +%d", diff.additions), textLabelSmall, font.Medium, s.theme.Colors.DiffAdded, 1)
							})
						}))
					}
					if diff.deletions > 0 {
						left := unit.Dp(4)
						if diff.additions == 0 {
							left = 6
						}
						label := fmt.Sprintf("−%d", diff.deletions)
						if diff.additions == 0 {
							label = "· " + label
						}
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: left}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, label, textLabelSmall, font.Medium, s.theme.Colors.DiffDeleted, 1)
							})
						}))
					}
					if timeLabel != "" {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								color := s.theme.Colors.OnSurfaceVariant
								if isFailed {
									color = s.theme.Colors.OnErrorContainer
								}
								return s.layoutLabel(gtx, timeLabel, textLabelSmall, font.Normal, color, 1)
							})
						}))
					}
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
				})
			})
		})
	}
	bodyWidget := func(gtx layout.Context) layout.Dimensions {
		if !expanded || len(diff.preview) == 0 {
			return layout.Dimensions{}
		}
		return uikit.Inset{Top: 2, Bottom: 4, Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return s.layoutLeftBorderBlock(gtx, 14, func(gtx layout.Context) layout.Dimensions {
				lineChildren := make([]layout.FlexChild, 0, len(diff.preview)+1)
				for _, line := range diff.preview {
					lineStr := line
					lineChildren = append(lineChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return s.layoutEmbeddedDiffLine(gtx, lineStr)
					}))
				}
				if diff.omitted > 0 {
					lineChildren = append(lineChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return s.layoutLabel(gtx, fmt.Sprintf("… %d more lines omitted", diff.omitted), textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
						})
					}))
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, lineChildren...)
			})
		})
	}
	return uikit.Inset{Top: 1, Bottom: 1, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(headerWidget),
			layout.Rigid(bodyWidget),
		)
	})
}
