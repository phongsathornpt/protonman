//go:build desktop || desktop_gio

package rightbar

import (
	"image"
	"image/color"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/app"
	"github.com/phongsathornpt/protonman/internal/base/runtimepolicy"
)

const toolCopiedFeedbackDuration = 1200 * time.Millisecond

// setToolsFilter switches the Review filter without treating the resulting
// list-size change as new tool activity that should auto-scroll the list.
func (c *Component) setToolsFilter(filter string) {
	c.toolsFilterMenuOpen = false
	c.state.ToolsFilter = filter
	c.resetToolsFollow()
	c.emitChange()
}

func (c *Component) filteredToolsWithCounts(snapshot Snapshot) ([]ToolItem, toolFilterCounts) {
	filter := c.state.ToolsFilter
	counts := toolFilterCounts{all: len(snapshot.Tools)}
	out := c.toolScratch[:0]
	for _, tool := range snapshot.Tools {
		switch tool.Status {
		case "running":
			counts.running++
		case "failed":
			counts.failed++
		}
		switch filter {
		case FilterRunning:
			if tool.Status != "running" {
				continue
			}
		case FilterFailed:
			if tool.Status != "failed" {
				continue
			}
		}
		out = append(out, tool)
	}
	c.toolScratch = out
	return out, counts
}

func (c *Component) filteredTools(snapshot Snapshot) []ToolItem {
	out, _ := c.filteredToolsWithCounts(snapshot)
	return out
}

func (c *Component) layoutToolsView(gtx layout.Context, input ViewInput) layout.Dimensions {
	chrome := input.Chrome
	snapshot := input.Snapshot
	tools, counts := c.filteredToolsWithCounts(snapshot)
	// Follow the live tool tail when new tools arrive; user scroll still works.
	// The baseline frame (entry, filter change) establishes the count without
	// jumping, including when the view first opened empty.
	if c.toolsFollowSet && len(tools) > c.lastToolCount {
		c.toolsList.ScrollToEnd = true
	}
	c.toolsFollowSet = true
	c.lastToolCount = len(tools)
	children := make([]layout.FlexChild, 0, 4)
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return c.layoutToolsHeader(gtx, chrome, counts)
	}))
	if c.toolsFilterMenuOpen {
		filters := counts.options()
		entries := make([]menuEntry, 0, len(filters))
		for _, filter := range filters {
			filter := filter
			entries = append(entries, menuEntry{
				key:      menuButtonKey{kind: menuButtonToolsFilter, target: filter.value},
				label:    filter.label,
				detail:   filter.count,
				selected: c.state.ToolsFilter == filter.value,
				action: func() {
					c.setToolsFilter(filter.value)
				},
			})
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutMenuPanel(gtx, chrome, "Filter tools", entries)
		}))
	}
	if len(tools) == 0 {
		children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return c.layoutToolsEmpty(gtx, chrome, snapshot)
		}))
	} else {
		children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return c.toolsList.Layout(gtx, len(tools), func(gtx layout.Context, index int) layout.Dimensions {
				return c.layoutToolRow(gtx, chrome, tools[index], true)
			})
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

type toolFilterOption struct {
	value string
	label string
	count string
}

type toolFilterCounts struct {
	all     int
	running int
	failed  int
}

func countToolStatuses(tools []ToolItem) toolFilterCounts {
	counts := toolFilterCounts{all: len(tools)}
	for _, tool := range tools {
		switch tool.Status {
		case "running":
			counts.running++
		case "failed":
			counts.failed++
		}
	}
	return counts
}

func (counts toolFilterCounts) options() [3]toolFilterOption {
	return [3]toolFilterOption{
		{value: FilterAll, label: "All", count: intString(counts.all)},
		{value: FilterRunning, label: "Running", count: intString(counts.running)},
		{value: FilterFailed, label: "Failed", count: intString(counts.failed)},
	}
}

func (counts toolFilterCounts) selected(filter string) toolFilterOption {
	options := counts.options()
	for _, option := range options {
		if option.value == filter {
			return option
		}
	}
	return options[0]
}

func (c *Component) layoutToolsHeader(gtx layout.Context, chrome Chrome, counts toolFilterCounts) layout.Dimensions {
	selected := counts.selected(c.state.ToolsFilter)
	return c.layoutHeaderRow(gtx, chrome,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutOverviewBackButton(gtx, chrome)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, "Tools", uikit.TextLabelSmall, font.SemiBold, chrome.Colors.OnSurface, 1)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutDropdownButton(gtx, chrome, &c.toolsFilterButton, selected.label+" "+selected.count, "Filter tool calls", false, func() {
					open := c.toolsFilterMenuOpen
					c.resetMenus()
					c.toolsFilterMenuOpen = !open
				})
			})
		}),
		layout.Flexed(1, flexSpacer),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutExpandButton(gtx, chrome)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutCloseButton(gtx, chrome)
		}),
	)
}

func (c *Component) layoutToolsEmpty(gtx layout.Context, chrome Chrome, snapshot Snapshot) layout.Dimensions {
	title := "No tools yet"
	detail := "Tool calls for this session will appear here as the agent works."
	if snapshot.Ready && len(snapshot.Tools) > 0 {
		title = "No " + c.state.ToolsFilter + " tools"
		detail = "Switch the filter to All to inspect every tool call in this session."
	}
	return uikit.Inset{Top: 24, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, title, uikit.TextLabelMedium, font.Medium, chrome.Colors.OnSurface, 1)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, detail, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 4)
				})
			}),
		)
	})
}

func (c *Component) layoutToolRow(gtx layout.Context, chrome Chrome, tool ToolItem, showDuration bool) layout.Dimensions {
	key := toolKeyFor(tool)
	id := tool.ID
	if id == "" {
		id = tool.Name + ":" + tool.Target
	}
	btn := buttonFor(&c.toolRowButtons, key)
	if btn.Clicked(gtx) {
		expanded := !c.state.toolExpanded(id)
		c.state = c.state.withToolExpanded(id, expanded)
		c.emitChange()
		gtx.Execute(op.InvalidateCmd{})
	}
	expanded := c.state.toolExpanded(id)
	meta := tool.StatusLabel
	if meta == "" {
		meta = "Unknown"
	}
	if showDuration && tool.Duration != "" {
		meta += " · " + tool.Duration
	}
	statusColor := chrome.Colors.OnSurfaceVariant
	switch tool.Status {
	case "running":
		statusColor = chrome.Colors.OnSecondaryContainer
	case "failed":
		statusColor = chrome.Colors.OnErrorContainer
	case "completed":
		statusColor = chrome.Colors.OnSuccessContainer
	}
	icon := tool.Icon
	if icon == uikit.KindSidebar {
		icon = uikit.KindSettings
	}
	height := gtx.Dp(38)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	row := uikit.Inset{Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			semantic.Button.Add(gtx.Ops)
			semantic.DescriptionOp(tool.Name + " " + tool.Target + ", " + meta).Add(gtx.Ops)
			bg := color.NRGBA{}
			if expanded {
				bg = chrome.Colors.SurfaceContainerLow
			} else if btn.Pressed() {
				bg = chrome.Colors.SurfaceContainerHigh
			} else if btn.Hovered() {
				bg = chrome.Colors.SurfaceContainerLow
			}
			iconColor := chrome.Colors.OnSurfaceVariant
			if expanded || btn.Hovered() || btn.Pressed() {
				iconColor = chrome.Colors.OnSurface
			}
			return chrome.RoundedSurface(gtx, uikit.ShapeMedium, bg, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 3, Bottom: 3, Left: 10, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.LayoutActionIcon(gtx, icon, 15, iconColor)
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 9, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											name := tool.Name
											if name == "" {
												name = "Tool call"
											}
											return chrome.Label(gtx, boundedText(name, 60), uikit.TextLabelSmall, font.Medium, chrome.Colors.OnSurface, 1)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											target := boundedText(tool.Target, 90)
											if target == "" {
												target = "no target"
											}
											return chrome.Label(gtx, target, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
										}),
									)
								})
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return c.statusDot(gtx, chrome, statusColor, 5)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
											return chrome.Label(gtx, meta, uikit.TextLabelSmall, font.Normal, statusColor, 1)
										})
									})
								}),
							)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							chevron := uikit.KindChevronRight
							if expanded {
								chevron = uikit.KindChevronDown
							}
							return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return uikit.LayoutActionIcon(gtx, chevron, 12, iconColor)
							})
						}),
					)
				})
			})
		})
	})
	if !expanded {
		return row
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return row }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutToolDetails(gtx, chrome, tool, key)
		}),
	)
}

func (c *Component) statusDot(gtx layout.Context, chrome Chrome, tint color.NRGBA, sizeDp int) layout.Dimensions {
	size := gtx.Dp(unit.Dp(sizeDp))
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	return chrome.RoundedSurface(gtx, uikit.ShapeFull, tint, func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(size, size)}
	})
}

func (c *Component) layoutToolDetails(gtx layout.Context, chrome Chrome, tool ToolItem, key toolButtonKey) layout.Dimensions {
	output := boundedText(strings.TrimSpace(tool.Output), 2400)
	if output == "" {
		output = "No output captured."
	}
	children := make([]layout.FlexChild, 0, 4)
	if tool.IsDiff && (tool.Additions > 0 || tool.Deletions > 0 || tool.Omitted > 0) {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if tool.Additions <= 0 {
						return layout.Dimensions{}
					}
					return chrome.Label(gtx, "+"+intString(tool.Additions), uikit.TextLabelSmall, font.Medium, chrome.Colors.OnDiffAddedContainer, 1)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if tool.Deletions <= 0 {
						return layout.Dimensions{}
					}
					return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "-"+intString(tool.Deletions), uikit.TextLabelSmall, font.Medium, chrome.Colors.OnDiffDeletedContainer, 1)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "unified diff", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
					})
				}),
			)
		}))
	}
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		pad := uikit.Inset{Top: 6, Bottom: 6, Left: 8, Right: 8}
		return chrome.RoundedSurface(gtx, uikit.ShapeSmall, chrome.Colors.SurfaceContainerLowest, func(gtx layout.Context) layout.Dimensions {
			return pad.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if tool.IsDiff {
					return c.layoutDiffPreview(gtx, chrome, output)
				}
				return c.layoutMonoText(gtx, chrome, output, uikit.TextLabelSmall)
			})
		})
	}))
	if tool.Omitted > 0 {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, "… "+intString(tool.Omitted)+" more diff lines omitted", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
			})
		}))
	}
	copyBtn := buttonFor(&c.toolCopyButtons, key)
	transcriptBtn := buttonFor(&c.toolTranscriptButtons, key)
	copied := false
	if at, ok := c.copiedAt[key]; ok && time.Since(at) < toolCopiedFeedbackDuration {
		copied = true
	}
	if copied {
		gtx.Execute(op.InvalidateCmd{At: c.copiedAt[key].Add(toolCopiedFeedbackDuration)})
	}
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					label := "Copy output"
					if copied {
						label = "Copied"
					}
					return c.layoutInlineAction(gtx, chrome, copyBtn, uikit.KindCopy, label, func() {
						copyToClipboard(gtx, tool.Output)
						c.copiedAt[key] = time.Now()
						gtx.Execute(op.InvalidateCmd{At: c.copiedAt[key].Add(toolCopiedFeedbackDuration)})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return c.layoutInlineAction(gtx, chrome, transcriptBtn, uikit.KindChevronRight, "Show in transcript", func() {
							c.actions.ShowInTranscript(tool.ID)
						})
					})
				}),
			)
		})
	}))
	// Expanded details align with the tool row's text column: outer row inset
	// (6) + inner left inset (10) + icon (15) + text gap (9) = 40dp.
	return uikit.Inset{Top: 2, Bottom: 6, Left: 40, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (c *Component) layoutMonoLabel(gtx layout.Context, chrome Chrome, value string, size unit.Sp, weight font.Weight, tint color.NRGBA, maxLines int) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	paint.ColorOp{Color: tint}.Add(gtx.Ops)
	return widget.Label{MaxLines: maxLines}.Layout(gtx, chrome.Material.Shaper, chrome.MonoFont(weight), size, value, macro.Stop())
}

func (c *Component) layoutMonoText(gtx layout.Context, chrome Chrome, value string, size unit.Sp) layout.Dimensions {
	return c.layoutMonoLabel(gtx, chrome, value, size, font.Normal, chrome.Colors.OnSurfaceVariant, 14)
}

func (c *Component) layoutDiffPreview(gtx layout.Context, chrome Chrome, output string) layout.Dimensions {
	// Walk lines without splitting the whole diff into a fresh slice each frame.
	var childBuf [18]layout.FlexChild
	children := childBuf[:0]
	remaining := output
	for len(children) < cap(childBuf) {
		line := remaining
		hasMore := false
		if idx := strings.IndexByte(remaining, '\n'); idx >= 0 {
			line = remaining[:idx]
			remaining = remaining[idx+1:]
			hasMore = true
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lineColor := chrome.Colors.OnSurfaceVariant
			switch {
			case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
				lineColor = chrome.Colors.OnDiffAddedContainer
			case strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---"):
				lineColor = chrome.Colors.OnDiffDeletedContainer
			}
			return c.layoutMonoLabel(gtx, chrome, line, uikit.TextLabelSmall, font.Normal, lineColor, 1)
		}))
		if !hasMore {
			break
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) layoutInlineAction(gtx layout.Context, chrome Chrome, button *widget.Clickable, icon uikit.IconKind, label string, action func()) layout.Dimensions {
	if button.Clicked(gtx) && action != nil {
		action()
	}
	height := gtx.Dp(26)
	gtx.Constraints.Min.Y = height
	fg := chrome.Colors.OnSurfaceVariant
	bg := color.NRGBA{}
	if button.Pressed() {
		fg = chrome.Colors.OnSurface
		bg = chrome.Colors.SurfaceContainerHigh
	} else if button.Hovered() {
		fg = chrome.Colors.OnSurface
		bg = chrome.Colors.SurfaceContainerLow
	}
	return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.Button.Add(gtx.Ops)
		semantic.DescriptionOp(label).Add(gtx.Ops)
		return chrome.RoundedSurface(gtx, uikit.ShapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 3, Bottom: 3, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.LayoutActionIcon(gtx, icon, 12, fg)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, label, uikit.TextLabelSmall, font.Medium, fg, 1)
							})
						})
					}),
				)
			})
		})
	})
}

// layoutOverviewToolRow renders a recent tool in the compact Overview form:
// type + status dot + duration on the first line, target on the second.
func (c *Component) layoutOverviewToolRow(gtx layout.Context, chrome Chrome, tool ToolItem) layout.Dimensions {
	key := toolKeyFor(tool)
	id := tool.ID
	if id == "" {
		id = tool.Name + ":" + tool.Target
	}
	btn := buttonFor(&c.toolRowButtons, key)
	if btn.Clicked(gtx) {
		expanded := !c.state.toolExpanded(id)
		c.state = c.state.withToolExpanded(id, expanded)
		c.emitChange()
		gtx.Execute(op.InvalidateCmd{})
	}
	expanded := c.state.toolExpanded(id)
	statusColor := chrome.Colors.OnSurfaceVariant
	switch tool.Status {
	case "running":
		statusColor = chrome.Colors.OnPrimaryContainer
	case "failed":
		statusColor = chrome.Colors.OnErrorContainer
	case "completed":
		statusColor = chrome.Colors.OnSuccessContainer
	}
	icon := tool.Icon
	if icon == uikit.KindSidebar {
		icon = uikit.KindSettings
	}
	name := strings.TrimSpace(tool.Name)
	if name == "" {
		name = "Tool call"
	}
	target := boundedText(tool.Target, 90)
	row := uikit.Inset{Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			semantic.Button.Add(gtx.Ops)
			semantic.DescriptionOp(name + " " + target).Add(gtx.Ops)
			bg := color.NRGBA{}
			if expanded {
				bg = chrome.Colors.SurfaceContainerLow
			} else if btn.Hovered() || btn.Pressed() {
				bg = chrome.Colors.SurfaceContainerLow
			}
			iconColor := chrome.Colors.OnSurfaceVariant
			if expanded || btn.Hovered() || btn.Pressed() {
				iconColor = chrome.Colors.OnSurface
			}
			return chrome.RoundedSurface(gtx, uikit.ShapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 7, Bottom: 7, Left: 14, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					children := []layout.FlexChild{
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.LayoutActionIcon(gtx, icon, 13, iconColor)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
											return chrome.Label(gtx, name, uikit.TextLabelSmall, font.Medium, chrome.Colors.OnSurface, 1)
										})
									})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
											return c.statusDot(gtx, chrome, statusColor, 5)
										})
									})
								}),
								layout.Flexed(1, flexSpacer),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if tool.Duration == "" {
										return layout.Dimensions{}
									}
									return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
											return chrome.Label(gtx, tool.Duration, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
										})
									})
								}),
							)
						}),
					}
					if target != "" {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return uikit.Inset{Left: 19}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return chrome.Label(gtx, target, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
										})
									}),
								)
							})
						}))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
				})
			})
		})
	})
	if !expanded {
		return row
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return row }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutToolDetails(gtx, chrome, tool, key)
		}),
	)
}

// layoutOverviewTerminalRow renders the compact Overview terminal line: status
// dot, terminal title, and right-aligned running/exited status.
func (c *Component) layoutOverviewTerminalRow(gtx layout.Context, chrome Chrome, term app.TerminalSnapshot) layout.Dimensions {
	btn := buttonFor(&c.terminalRowButtons, term.ID)
	if btn.Clicked(gtx) {
		c.state.ActiveTerminalID = term.ID
		c.setMode(ModeTerminal)
		c.emitChange()
		gtx.Execute(op.InvalidateCmd{})
	}
	title := strings.TrimSpace(term.Command)
	if title == "" {
		title = app.TerminalDisplayTitle(term, runtimepolicy.TerminalMaxTitleBytes)
	}
	status := "running"
	if !term.Running {
		status = "exited"
		if term.HasExitCode {
			status = "exited " + intString(term.ExitCode)
		}
	}
	dotColor := chrome.Colors.OnSuccessContainer
	if !term.Running {
		dotColor = chrome.Colors.Outline
	}
	return uikit.Inset{Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			semantic.Button.Add(gtx.Ops)
			semantic.DescriptionOp(title + ", " + status).Add(gtx.Ops)
			bg := color.NRGBA{}
			if btn.Hovered() || btn.Pressed() {
				bg = chrome.Colors.SurfaceContainerLow
			}
			return chrome.RoundedSurface(gtx, uikit.ShapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 7, Bottom: 7, Left: 14, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
								return c.statusDot(gtx, chrome, dotColor, 6)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, title, uikit.TextLabelSmall, font.Medium, chrome.Colors.OnSurface, 1)
								})
							})
						}),
						layout.Flexed(1, flexSpacer),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, status, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
							})
						}),
					)
				})
			})
		})
	})
}
