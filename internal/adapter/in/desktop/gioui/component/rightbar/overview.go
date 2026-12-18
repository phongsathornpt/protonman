//go:build desktop || desktop_gio

package rightbar

import (
	"image/color"
	"strings"

	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/app"
	"github.com/phongsathornpt/protonman/internal/base/runtimepolicy"
)

type overviewBlockKind uint8

const (
	blockSectionHeader overviewBlockKind = iota
	blockMuted
	blockTool
	blockTerminal
	blockAction
	blockPreview
)

type overviewBlock struct {
	kind    overviewBlockKind
	section int
	index   int
	title   string
	detail  string
	icon    uikit.IconKind
	action  string
	tab     int
	tool    ToolItem
	term    app.TerminalSnapshot
}

func (c *Component) layoutOverview(gtx layout.Context, input ViewInput) layout.Dimensions {
	chrome := input.Chrome
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutQuickActions(gtx, chrome, input.Snapshot)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 4, Bottom: 2, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Divider(gtx)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			blocks := c.overviewBlocks(input.Snapshot)
			return c.overviewList.Layout(gtx, len(blocks), func(gtx layout.Context, index int) layout.Dimensions {
				return c.layoutOverviewBlock(gtx, input, blocks[index])
			})
		}),
	)
}

func (c *Component) layoutQuickActions(gtx layout.Context, chrome Chrome, snapshot Snapshot) layout.Dimensions {
	type quickAction struct {
		label  string
		detail string
		icon   uikit.IconKind
		run    func()
	}
	reviewDetail := ""
	additions, deletions := 0, 0
	reviewFilter := FilterAll
	for _, tool := range snapshot.Tools {
		if tool.IsDiff {
			additions += tool.Additions
			deletions += tool.Deletions
		}
		switch tool.Status {
		case "failed":
			reviewFilter = FilterFailed
		case "running":
			if reviewFilter != FilterFailed {
				reviewFilter = FilterRunning
			}
		}
	}
	if additions+deletions > 0 {
		reviewDetail = "+" + intString(additions) + " -" + intString(deletions)
	}
	actions := []quickAction{
		{label: "Review", detail: reviewDetail, icon: uikit.KindCheck, run: func() {
			c.state.ToolsFilter = reviewFilter
			c.setMode(ModeTools)
		}},
		{label: "Terminal", icon: uikit.KindTerminal, run: func() {
			if len(snapshot.Terminals) == 0 {
				c.actions.StartTerminal()
			}
			c.setMode(ModeTerminal)
		}},
		{label: "Plugins", detail: "MCP Integrations", icon: uikit.KindBolt, run: func() {
			if c.actions.OpenPlugins != nil {
				c.actions.OpenPlugins()
			}
		}},
	}
	children := make([]layout.FlexChild, 0, len(actions))
	for i, action := range actions {
		i, action := i, action
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			btn := &c.quickButtons[i]
			if btn.Clicked(gtx) {
				action.run()
				gtx.Execute(op.InvalidateCmd{})
			}
			return c.layoutFlatActionRow(gtx, chrome, btn, action.icon, action.label, action.detail, false, 36)
		}))
	}
	return uikit.Inset{Top: 2, Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (c *Component) layoutFlatActionRow(gtx layout.Context, chrome Chrome, button *widget.Clickable, icon uikit.IconKind, label, detail string, showChevron bool, heightDp int) layout.Dimensions {
	height := gtx.Dp(unit.Dp(heightDp))
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return uikit.Inset{Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			semantic.Button.Add(gtx.Ops)
			if detail != "" {
				semantic.DescriptionOp(label + ": " + detail).Add(gtx.Ops)
			} else {
				semantic.DescriptionOp(label).Add(gtx.Ops)
			}
			bg := color.NRGBA{}
			fg := chrome.Colors.OnSurface
			if button.Pressed() {
				bg = chrome.Colors.SurfaceContainerHigh
			} else if button.Hovered() {
				bg = chrome.Colors.SurfaceContainerLow
			}
			return chrome.RoundedSurface(gtx, uikit.ShapeMedium, bg, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 4, Bottom: 4, Left: 10, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					iconColor := chrome.Colors.OnSurfaceVariant
					if button.Hovered() || button.Pressed() {
						iconColor = chrome.Colors.OnSurface
					}
					children := []layout.FlexChild{
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
								return uikit.LayoutActionIcon(gtx, icon, 15, iconColor)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, label, uikit.TextLabelMedium, font.Normal, fg, 1)
								})
							})
						}),
						layout.Flexed(1, flexSpacer),
					}
					if detail != "" {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, detail, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
								})
							})
						}))
					}
					if showChevron {
						chevronColor := chrome.Colors.OnSurfaceVariant
						if button.Hovered() || button.Pressed() {
							chevronColor = chrome.Colors.OnSurface
						}
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
									return uikit.LayoutActionIcon(gtx, uikit.KindChevronRight, 12, chevronColor)
								})
							})
						}))
					}
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
				})
			})
		})
	})
}

func (c *Component) overviewBlocks(snapshot Snapshot) []overviewBlock {
	// Reuse the frame scratch buffer; callers consume the returned slice
	// synchronously before the next snapshot is projected.
	blocks := c.overviewScratch[:0]
	// Recent tools render directly under the quick actions without a separate
	// "Tools" section heading; the Tools view carries that title on its header
	// row instead. Up to four recent items are shown and See all expands the
	// remainder when there are more.
	if !c.state.ToolsHidden && len(snapshot.Tools) > 0 {
		start := max(0, len(snapshot.Tools)-4)
		for i := start; i < len(snapshot.Tools); i++ {
			blocks = append(blocks, overviewBlock{kind: blockTool, index: i, tool: snapshot.Tools[i]})
		}
		if len(snapshot.Tools) > 4 {
			blocks = append(blocks, overviewBlock{kind: blockAction, section: SectionTools, action: "see-all-tools", title: "See all", detail: pluralCount(len(snapshot.Tools), "tool")})
		}
	}
	// Terminal section lists live/exited session shells.
	if !c.state.TerminalHidden && (len(snapshot.Terminals) > 0 || snapshot.TerminalError != "") {
		blocks = append(blocks, overviewBlock{kind: blockSectionHeader, section: SectionTerminal})
		if !c.state.TerminalCollapsed {
			if snapshot.TerminalError != "" {
				blocks = append(blocks, overviewBlock{kind: blockMuted, title: snapshot.TerminalError})
			}
			for i := 0; i < len(snapshot.Terminals) && i < 4; i++ {
				blocks = append(blocks, overviewBlock{kind: blockTerminal, index: i, term: snapshot.Terminals[i]})
			}
			if len(snapshot.Terminals) > 4 {
				blocks = append(blocks, overviewBlock{kind: blockAction, section: SectionTerminal, action: "see-all-terminals", title: "See all", detail: pluralCount(len(snapshot.Terminals), "terminal")})
			}
		}
	}
	// Inspector section surfaces the conversation's goal, task plan, memory,
	// and skills; each row opens the matching Inspector tab.
	inspector := snapshot.Inspector
	hasInspector := strings.TrimSpace(inspector.Goal) != "" || inspector.TodoTotal > 0 ||
		inspector.MemoryWorkspace+inspector.MemoryGlobal > 0 || inspector.SkillsTotal > 0
	if !c.state.InspectorHidden && hasInspector {
		blocks = append(blocks, overviewBlock{kind: blockSectionHeader, section: SectionInspector})
		if !c.state.InspectorCollapsed {
			if goal := strings.TrimSpace(inspector.Goal); goal != "" {
				blocks = append(blocks, overviewBlock{kind: blockPreview, title: "Goal", detail: boundedText(goal, 160), icon: uikit.KindStar, action: "open-inspector", tab: InspectorPlan})
			}
			if inspector.TodoTotal > 0 {
				blocks = append(blocks, overviewBlock{kind: blockPreview, title: "Task plan", detail: progressLabel(inspector.TodoCompleted, inspector.TodoTotal), icon: uikit.KindCheck, action: "open-inspector", tab: InspectorPlan})
			}
			if inspector.MemoryWorkspace+inspector.MemoryGlobal > 0 || inspector.SkillsTotal > 0 {
				var partBuf [2]string
				parts := 0
				if memory := inspector.MemoryWorkspace + inspector.MemoryGlobal; memory > 0 {
					partBuf[parts] = pluralCount(memory, "memory")
					parts++
				}
				if inspector.SkillsTotal > 0 {
					partBuf[parts] = pluralCount(inspector.SkillsActive, "skill")
					parts++
				}
				detail := partBuf[0]
				if parts == 2 {
					detail = partBuf[0] + " · " + partBuf[1]
				}
				blocks = append(blocks, overviewBlock{kind: blockPreview, title: "Memory · Skills", detail: detail, icon: uikit.KindInspector, action: "open-inspector", tab: InspectorMemory})
			}
		}
	}
	c.overviewScratch = blocks
	return blocks
}

func progressLabel(done, total int) string {
	if total <= 0 {
		return ""
	}
	return pluralCount(done, "task") + " completed of " + pluralCount(total, "task")
}

func pluralCount(count int, noun string) string {
	if count == 1 {
		return "1 " + noun
	}
	if noun == "memory" {
		return intString(count) + " memories"
	}
	return strings.TrimSpace(strings.Join([]string{intString(count), noun + "s"}, " "))
}

func intString(value int) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	var buf [20]byte
	i := len(buf)
	for value > 0 {
		i--
		buf[i] = byte('0' + value%10)
		value /= 10
	}
	if negative {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func (c *Component) sectionBadge(snapshot Snapshot, section int) string {
	switch section {
	case SectionTools:
		if len(snapshot.Tools) > 0 {
			return intString(len(snapshot.Tools))
		}
	case SectionTerminal:
		if len(snapshot.Terminals) > 0 {
			return intString(len(snapshot.Terminals))
		}
	case SectionInspector:
		if snapshot.Inspector.TodoTotal > 0 {
			return progressShort(snapshot.Inspector.TodoCompleted, snapshot.Inspector.TodoTotal)
		}
	}
	return ""
}

func progressShort(done, total int) string {
	return intString(done) + "/" + intString(total)
}

func (c *Component) layoutSectionHeader(gtx layout.Context, chrome Chrome, snapshot Snapshot, section int) layout.Dimensions {
	title := "Tools"
	switch section {
	case SectionTerminal:
		title = "Terminal"
	case SectionInspector:
		title = "Inspector"
	}
	btn := &c.sectionButtons[section]
	if btn.Clicked(gtx) {
		collapsed := !c.state.sectionCollapsed(section)
		c.state = c.state.withSectionCollapsed(section, collapsed)
		c.emitChange()
		gtx.Execute(op.InvalidateCmd{})
	}
	collapsed := c.state.sectionCollapsed(section)
	height := gtx.Dp(30)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return uikit.Inset{Top: 4, Bottom: 2, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			semantic.Button.Add(gtx.Ops)
			desc := title + " section"
			if collapsed {
				desc += ", collapsed"
			} else {
				desc += ", expanded"
			}
			semantic.DescriptionOp(desc).Add(gtx.Ops)
			fg := chrome.Colors.OnSurfaceVariant
			if btn.Hovered() || btn.Pressed() {
				fg = chrome.Colors.OnSurface
			}
			bg := color.NRGBA{}
			if btn.Pressed() {
				bg = chrome.Colors.SurfaceContainerHigh
			} else if btn.Hovered() {
				bg = chrome.Colors.SurfaceContainerLow
			}
			return chrome.RoundedSurface(gtx, uikit.ShapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 3, Bottom: 3, Left: 8, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					children := []layout.FlexChild{
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							chevron := uikit.KindChevronDown
							if collapsed {
								chevron = uikit.KindChevronRight
							}
							return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
								return uikit.LayoutActionIcon(gtx, chevron, 11, fg)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, title, uikit.TextLabelSmall, font.Medium, fg, 1)
								})
							})
						}),
						layout.Flexed(1, flexSpacer),
					}
					if badge := c.sectionBadge(snapshot, section); badge != "" {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return chrome.RoundedSurface(gtx, uikit.ShapeFull, chrome.Colors.SurfaceContainerHigh, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 1, Bottom: 1, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
										return chrome.Label(gtx, badge, uikit.TextLabelSmall, font.Medium, chrome.Colors.OnSurfaceVariant, 1)
									})
								})
							})
						}))
					}
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
				})
			})
		})
	})
}

func (c *Component) layoutOverviewBlock(gtx layout.Context, input ViewInput, block overviewBlock) layout.Dimensions {
	chrome := input.Chrome
	switch block.kind {
	case blockSectionHeader:
		return c.layoutSectionHeader(gtx, chrome, input.Snapshot, block.section)
	case blockMuted:
		return uikit.Inset{Top: 2, Bottom: 4, Left: 22, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return chrome.Label(gtx, block.title, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 2)
		})
	case blockTool:
		return c.layoutOverviewToolRow(gtx, chrome, block.tool)
	case blockTerminal:
		return c.layoutOverviewTerminalRow(gtx, chrome, block.term)
	case blockAction:
		btn := buttonFor(&c.actionButtons, overviewButtonKey{kind: overviewButtonAction, action: block.action, section: block.section, tab: block.tab, title: block.title})
		if btn.Clicked(gtx) {
			switch block.action {
			case "see-all-tools":
				c.setMode(ModeTools)
			case "see-all-terminals":
				c.setMode(ModeTerminal)
			case "new-terminal":
				c.actions.StartTerminal()
				c.setMode(ModeTerminal)
			case "open-inspector":
				c.state.InspectorTab = max(0, min(block.tab, 2))
				c.setMode(ModeInspector)
			}
			gtx.Execute(op.InvalidateCmd{})
		}
		icon := block.icon
		switch block.action {
		case "see-all-tools":
			icon = uikit.KindCheck
		case "see-all-terminals":
			icon = uikit.KindTerminal
		case "open-inspector":
			icon = uikit.KindInspector
		}
		return c.layoutFlatActionRow(gtx, chrome, btn, icon, block.title, block.detail, block.action != "new-terminal", 30)
	case blockPreview:
		return c.layoutPreviewRow(gtx, chrome, block)
	}
	return layout.Dimensions{}
}

func (c *Component) layoutPreviewRow(gtx layout.Context, chrome Chrome, block overviewBlock) layout.Dimensions {
	btn := buttonFor(&c.actionButtons, overviewButtonKey{kind: overviewButtonPreview, title: block.title, tab: block.tab})
	if btn.Clicked(gtx) {
		c.state.InspectorTab = max(0, min(block.tab, 2))
		c.setMode(ModeInspector)
		gtx.Execute(op.InvalidateCmd{})
	}
	height := gtx.Dp(40)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return uikit.Inset{Top: 1, Bottom: 1, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			semantic.Button.Add(gtx.Ops)
			semantic.DescriptionOp(block.title + ": " + block.detail).Add(gtx.Ops)
			bg := color.NRGBA{}
			if btn.Pressed() {
				bg = chrome.Colors.SurfaceContainerHigh
			} else if btn.Hovered() {
				bg = chrome.Colors.SurfaceContainerLow
			}
			icon := block.icon
			if icon == 0 {
				icon = uikit.KindInspector
			}
			interactive := btn.Hovered() || btn.Pressed()
			iconColor := chrome.Colors.OnSurfaceVariant
			if interactive {
				iconColor = chrome.Colors.OnSurface
			}
			return chrome.RoundedSurface(gtx, uikit.ShapeMedium, bg, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 4, Bottom: 4, Left: 10, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.LayoutActionIcon(gtx, icon, 15, iconColor)
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 9}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return chrome.Label(gtx, block.title, uikit.TextLabelSmall, font.Medium, chrome.Colors.OnSurface, 1)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return chrome.Label(gtx, block.detail, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 2)
									}),
								)
							})
						}),
					)
				})
			})
		})
	})
}

func (c *Component) layoutTerminalRow(gtx layout.Context, chrome Chrome, term app.TerminalSnapshot, inTerminalView bool) layout.Dimensions {
	btn := buttonFor(&c.terminalRowButtons, term.ID)
	if btn.Clicked(gtx) {
		prevID := c.state.ActiveTerminalID
		prevMode := c.state.ViewMode
		c.state.ActiveTerminalID = term.ID
		if !inTerminalView {
			c.setMode(ModeTerminal)
		}
		if prevMode == c.state.ViewMode && prevID != term.ID {
			c.emitChange()
		}
		gtx.Execute(op.InvalidateCmd{})
	}
	title := app.TerminalDisplayTitle(term, runtimepolicy.TerminalMaxTitleBytes)
	status := "Running"
	if !term.Running {
		status = "Exited"
		if term.HasExitCode {
			status = "Exited " + intString(term.ExitCode)
		}
	}
	active := c.effectiveActiveTerminalID(c.snapshot) == term.ID && inTerminalView
	return c.layoutListRow(gtx, chrome, btn, uikit.KindTerminal, title, status, term.Running, active, 38)
}

func (c *Component) layoutListRow(gtx layout.Context, chrome Chrome, button *widget.Clickable, icon uikit.IconKind, title, meta string, running, active bool, heightDp int) layout.Dimensions {
	height := gtx.Dp(unit.Dp(heightDp))
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return uikit.Inset{Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			semantic.Button.Add(gtx.Ops)
			if meta != "" {
				semantic.DescriptionOp(title + ", " + meta).Add(gtx.Ops)
			} else {
				semantic.DescriptionOp(title).Add(gtx.Ops)
			}
			bg := color.NRGBA{}
			if active {
				bg = chrome.Colors.SurfaceContainerLow
			} else if button.Pressed() {
				bg = chrome.Colors.SurfaceContainerHigh
			} else if button.Hovered() {
				bg = chrome.Colors.SurfaceContainerLow
			}
			iconColor := chrome.Colors.OnSurfaceVariant
			if active {
				iconColor = chrome.Colors.OnSecondaryContainer
			}
			if button.Hovered() || button.Pressed() {
				if !active {
					iconColor = chrome.Colors.OnSurface
				}
			}
			metaColor := chrome.Colors.OnSurfaceVariant
			if running {
				metaColor = chrome.Colors.OnSecondaryContainer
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
									return chrome.Label(gtx, title, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurface, 1)
								})
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if meta == "" {
								return layout.Dimensions{}
							}
							return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, meta, uikit.TextLabelSmall, font.Normal, metaColor, 1)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return uikit.LayoutActionIcon(gtx, uikit.KindChevronRight, 12, iconColor)
							})
						}),
					)
				})
			})
		})
	})
}
