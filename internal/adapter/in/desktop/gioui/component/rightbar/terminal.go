//go:build desktop || desktop_gio

package rightbar

import (
	"fmt"
	"image"
	"image/color"
	"io"
	"runtime"
	"strings"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/app"
	"github.com/phongsathornpt/protonman/internal/base/runtimepolicy"
)

type terminalState struct {
	focusTag struct{}
	pasteTag struct{}

	focused bool
	scrollY int
	viewID  string

	cellSize    unit.Sp
	cellKey     *material.Theme
	cellW       int
	cellH       int
	resizeID    string
	resizeCols  int
	resizeRows  int
	cursorBlink int64
	keyFilters  []event.Filter
}

func (c *Component) initTerminalState() { c.terminal = terminalState{} }

func (c *Component) effectiveActiveTerminalID(snapshot Snapshot) string {
	if len(snapshot.Terminals) == 0 {
		return ""
	}
	if id := strings.TrimSpace(c.state.ActiveTerminalID); id != "" {
		for _, term := range snapshot.Terminals {
			if term.ID == id {
				return id
			}
		}
	}
	if id := strings.TrimSpace(snapshot.ActiveTerminalID); id != "" {
		for _, term := range snapshot.Terminals {
			if term.ID == id {
				return id
			}
		}
	}
	return snapshot.Terminals[0].ID
}

func (c *Component) activeTerminal(snapshot Snapshot) (app.TerminalSnapshot, bool) {
	id := c.effectiveActiveTerminalID(snapshot)
	if id == "" {
		return app.TerminalSnapshot{}, false
	}
	for _, term := range snapshot.Terminals {
		if term.ID == id {
			return term, true
		}
	}
	return app.TerminalSnapshot{}, false
}

func (c *Component) layoutTerminalView(gtx layout.Context, input ViewInput) layout.Dimensions {
	chrome := input.Chrome
	snapshot := input.Snapshot
	term, hasTerm := c.activeTerminal(snapshot)
	activeID := c.effectiveActiveTerminalID(snapshot)
	if len(snapshot.Terminals) == 0 {
		c.terminalSelectorOpen = false
	}
	if !hasTerm {
		c.terminalActionsOpen = false
	}
	if activeID != c.terminal.viewID {
		c.terminal.viewID = activeID
		c.terminal.scrollY = 0
		c.terminal.focused = false
		c.terminal.resizeID = ""
	}
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutTerminalHeader(gtx, chrome, snapshot, term, activeID, hasTerm)
		}),
	}
	if c.terminalSelectorOpen && len(snapshot.Terminals) > 0 {
		entries := make([]menuEntry, 0, len(snapshot.Terminals))
		for _, candidate := range snapshot.Terminals {
			candidate := candidate
			title := app.TerminalDisplayTitle(candidate, runtimepolicy.TerminalMaxTitleBytes)
			if title == "" {
				title = candidate.Title
			}
			detail := "Running"
			if !candidate.Running {
				detail = "Exited"
				if candidate.HasExitCode {
					detail = "Exited " + intString(candidate.ExitCode)
				}
			}
			entries = append(entries, menuEntry{
				key:      menuButtonKey{kind: menuButtonTerminalSelect, target: candidate.ID},
				label:    title,
				detail:   detail,
				selected: candidate.ID == activeID,
				action: func() {
					c.terminalSelectorOpen = false
					c.state.ActiveTerminalID = candidate.ID
					c.terminal.focused = false
					c.terminal.scrollY = 0
					c.emitChange()
				},
			})
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutMenuPanel(gtx, chrome, "Terminals", entries)
		}))
	}
	if c.terminalActionsOpen && hasTerm {
		entries := []menuEntry{
			{
				key:    menuButtonKey{kind: menuButtonTerminalAction, target: term.ID, action: "restart"},
				label:  "Restart",
				detail: "new shell",
				action: func() {
					c.terminalActionsOpen = false
					c.actions.CloseTerminal(term.ID)
					c.actions.StartTerminal()
				},
			},
			{
				key:    menuButtonKey{kind: menuButtonTerminalAction, target: term.ID, action: "clear"},
				label:  "Clear",
				detail: "scrollback",
				action: func() {
					c.terminalActionsOpen = false
					c.actions.ClearTerminal(term.ID)
				},
			},
			{
				key:      menuButtonKey{kind: menuButtonTerminalAction, target: term.ID, action: "kill"},
				label:    "Kill",
				disabled: !term.Running,
				action: func() {
					c.terminalActionsOpen = false
					if term.Running {
						c.actions.KillTerminal(term.ID)
					}
				},
			},
			{
				key:   menuButtonKey{kind: menuButtonTerminalAction, target: term.ID, action: "close"},
				label: "Close terminal",
				action: func() {
					c.terminalActionsOpen = false
					c.actions.CloseTerminal(term.ID)
				},
			},
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutMenuPanel(gtx, chrome, "", entries)
		}))
	}
	children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		// A header action can switch modes or close the panel during this
		// frame's header layout; do not rebuild the viewport or restore focus
		// after that transition.
		if !c.state.Open || c.state.ViewMode != ModeTerminal {
			c.terminal.focused = false
			return layout.Dimensions{}
		}
		if snapshot.TerminalError != "" && !hasTerm {
			return uikit.Inset{Top: 22, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "Terminal unavailable", uikit.TextLabelMedium, font.Medium, chrome.Colors.OnErrorContainer, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, snapshot.TerminalError, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 4)
						})
					}),
				)
			})
		}
		if !hasTerm {
			return c.layoutTerminalEmpty(gtx, chrome, snapshot)
		}
		return c.layoutTerminalViewport(gtx, input, term)
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) layoutTerminalHeader(gtx layout.Context, chrome Chrome, snapshot Snapshot, term app.TerminalSnapshot, activeID string, hasTerm bool) layout.Dimensions {
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutOverviewBackButton(gtx, chrome)
		}),
	}
	if len(snapshot.Terminals) > 0 {
		children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 6, Right: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutTerminalSelectorButton(gtx, chrome, term, hasTerm)
			})
		}))
	} else {
		children = append(children, layout.Flexed(1, flexSpacer))
	}
	children = append(children,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			btn := buttonFor(&c.terminalButtons, "header-new")
			if c.compactHeader() {
				return c.layoutIconButton(gtx, chrome, btn, uikit.KindAdd, "New terminal", func() {
					c.actions.StartTerminal()
				})
			}
			return c.layoutSmallTextButton(gtx, chrome, btn, "New", uikit.KindAdd, func() {
				c.actions.StartTerminal()
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !hasTerm {
				return layout.Dimensions{}
			}
			return uikit.Inset{Left: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutIconButton(gtx, chrome, &c.terminalActionsButton, uikit.KindKebab, "Terminal actions", func() {
					open := c.terminalActionsOpen
					c.resetMenus()
					c.terminalActionsOpen = !open
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutExpandButton(gtx, chrome)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutCloseButton(gtx, chrome)
		}),
	)
	return c.layoutHeaderRow(gtx, chrome, children...)
}

func (c *Component) layoutTerminalSelectorButton(gtx layout.Context, chrome Chrome, term app.TerminalSnapshot, hasTerm bool) layout.Dimensions {
	if c.terminalSelectorButton.Clicked(gtx) {
		open := c.terminalSelectorOpen
		c.resetMenus()
		c.terminalSelectorOpen = !open
		gtx.Execute(op.InvalidateCmd{})
	}
	height := gtx.Dp(26)
	gtx.Constraints.Min.Y = height
	fg := chrome.Colors.OnSurface
	bg := chrome.Colors.SurfaceContainerLow
	if c.terminalSelectorButton.Pressed() {
		bg = chrome.Colors.SurfaceContainerHigh
	} else if c.terminalSelectorButton.Hovered() {
		bg = chrome.Colors.SurfaceContainerHigh
	}
	title := app.TerminalDisplayTitle(term, runtimepolicy.TerminalMaxTitleBytes)
	if title == "" {
		title = term.Title
	}
	if !hasTerm {
		title = "No terminal"
	}
	title = boundedText(title, 22)
	dotColor := chrome.Colors.OnSurfaceVariant
	if hasTerm && term.Running {
		dotColor = chrome.Colors.OnSuccessContainer
	}
	return c.terminalSelectorButton.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.Button.Add(gtx.Ops)
		semantic.DescriptionOp("Select terminal: " + title).Add(gtx.Ops)
		return chrome.RoundedSurface(gtx, uikit.ShapeMedium, bg, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 4, Bottom: 4, Left: 8, Right: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return c.statusDot(gtx, chrome, dotColor, 5)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, title, uikit.TextLabelSmall, font.Medium, fg, 1)
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return uikit.LayoutActionIcon(gtx, uikit.KindChevronDown, 10, chrome.Colors.OnSurfaceVariant)
						})
					}),
				)
			})
		})
	})
}

func (c *Component) layoutTerminalEmpty(gtx layout.Context, chrome Chrome, snapshot Snapshot) layout.Dimensions {
	return uikit.Inset{Top: 26, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, "No terminal open", uikit.TextLabelMedium, font.Medium, chrome.Colors.OnSurface, 1)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, "Start a local interactive shell in this session's workspace. Terminals stay scoped to the session and close when the app exits.", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 4)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if snapshot.TerminalError == "" {
					return layout.Dimensions{}
				}
				return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, snapshot.TerminalError, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnErrorContainer, 3)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					btn := buttonFor(&c.terminalButtons, "empty-new")
					return c.layoutSmallPrimaryButton(gtx, chrome, btn, "New terminal", func() {
						c.actions.StartTerminal()
					})
				})
			}),
		)
	})
}

func (c *Component) layoutSmallTextButton(gtx layout.Context, chrome Chrome, button *widget.Clickable, label string, icon uikit.IconKind, action func()) layout.Dimensions {
	if button.Clicked(gtx) && action != nil {
		action()
		gtx.Execute(op.InvalidateCmd{})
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
			return uikit.Inset{Top: 3, Bottom: 3, Left: 5, Right: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.LayoutActionIcon(gtx, icon, 11, fg)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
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

func (c *Component) layoutSmallPrimaryButton(gtx layout.Context, chrome Chrome, button *widget.Clickable, label string, action func()) layout.Dimensions {
	if button.Clicked(gtx) && action != nil {
		action()
	}
	height := gtx.Dp(34)
	gtx.Constraints.Min.Y = height
	return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.Button.Add(gtx.Ops)
		semantic.DescriptionOp(label).Add(gtx.Ops)
		bg := chrome.Colors.PrimaryContainer
		fg := chrome.Colors.OnPrimaryContainer
		if button.Hovered() {
			bg = chrome.Colors.SurfaceContainerHigh
		}
		return chrome.RoundedSurface(gtx, uikit.ShapeMedium, bg, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 7, Bottom: 7, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, label, uikit.TextLabelSmall, font.Medium, fg, 1)
				})
			})
		})
	})
}

func (c *Component) layoutTerminalViewport(gtx layout.Context, input ViewInput, term app.TerminalSnapshot) layout.Dimensions {
	chrome := input.Chrome
	return uikit.Inset{Top: 0, Bottom: 2, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		borderColor := chrome.Colors.OutlineVariant
		borderWidth := 1
		if gtx.Focused(&c.terminal.focusTag) {
			borderColor = uikit.WithAlpha(chrome.Colors.Secondary, 0.75)
		}
		return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.SurfaceContainerLowest, borderColor, borderWidth, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 6, Bottom: 6, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
				viewportDims := gtx.Constraints.Max
				if viewportDims.X <= 0 || viewportDims.Y <= 0 {
					return layout.Dimensions{Size: viewportDims}
				}
				// Scope the focus/paste tags to the viewport and keep them
				// pointer pass-through. Registering them at the panel root
				// without a clip creates a non-pass hit region covering the
				// window and swallows clicks outside the terminal.
				viewportClip := clip.Rect{Max: viewportDims}.Push(gtx.Ops)
				pass := pointer.PassOp{}.Push(gtx.Ops)
				event.Op(gtx.Ops, &c.terminal.focusTag)
				event.Op(gtx.Ops, &c.terminal.pasteTag)
				pass.Pop()
				// Process focused clipboard/keyboard events before drawing.
				c.handleTerminalInput(gtx, input, term)
				// Focus on click and draw the terminal grid.
				if c.terminalClick.Clicked(gtx) {
					gtx.Execute(key.FocusCmd{Tag: &c.terminal.focusTag})
					c.terminal.focused = true
				}
				clickDims := c.terminalClick.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					c.drawTerminal(gtx, input, term, viewportDims)
					return layout.Dimensions{Size: viewportDims}
				})
				viewportClip.Pop()
				if clickDims.Size.X <= 0 || clickDims.Size.Y <= 0 {
					return layout.Dimensions{Size: viewportDims}
				}
				return clickDims
			})
		})
	})
}

func (c *Component) measureCell(gtx layout.Context, chrome Chrome) (int, int) {
	const fontSize = unit.Sp(12)
	if c.terminal.cellKey == chrome.Material && c.terminal.cellW > 0 && c.terminal.cellSize == fontSize {
		return c.terminal.cellW, c.terminal.cellH
	}
	var tmpOps op.Ops
	tmp := gtx
	tmp.Ops = &tmpOps
	tmp.Constraints = layout.Constraints{Max: image.Pt(1000, 200)}
	macro := op.Record(&tmpOps)
	paint.ColorOp{Color: chrome.Colors.OnSurface}.Add(&tmpOps)
	dims := widget.Label{MaxLines: 1}.Layout(tmp, chrome.Material.Shaper, chrome.MonoFont(font.Normal), fontSize, "MMMMMMMMMM", macro.Stop())
	cellW := max(4, dims.Size.X/10)
	lineMacro := op.Record(&tmpOps)
	paint.ColorOp{Color: chrome.Colors.OnSurface}.Add(&tmpOps)
	lineDims := widget.Label{MaxLines: 1}.Layout(tmp, chrome.Material.Shaper, chrome.MonoFont(font.Normal), fontSize, "M", lineMacro.Stop())
	cellH := max(cellW+4, lineDims.Size.Y+3)
	c.terminal.cellKey = chrome.Material
	c.terminal.cellW = cellW
	c.terminal.cellH = cellH
	c.terminal.cellSize = fontSize
	return cellW, cellH
}

func (c *Component) drawTerminal(gtx layout.Context, input ViewInput, term app.TerminalSnapshot, viewport image.Point) {
	chrome := input.Chrome
	cellW, cellH := c.measureCell(gtx, chrome)
	cols := clampInt(viewport.X/cellW, runtimepolicy.TerminalMinCols, runtimepolicy.TerminalMaxCols)
	rows := clampInt(viewport.Y/cellH, runtimepolicy.TerminalMinRows, runtimepolicy.TerminalMaxRows)
	if term.ID != c.terminal.resizeID || cols != c.terminal.resizeCols || rows != c.terminal.resizeRows {
		c.terminal.resizeID = term.ID
		c.terminal.resizeCols = cols
		c.terminal.resizeRows = rows
		if cols != term.Cols || rows != term.Rows {
			c.actions.ResizeTerminal(term.ID, cols, rows)
		}
	}
	screen := term.Screen
	scrollback := screen.Scrollback
	viewportRows := screen.Viewport
	total := len(scrollback) + len(viewportRows)
	if total == 0 {
		return
	}
	if c.terminal.scrollY > max(0, total-rows) {
		c.terminal.scrollY = max(0, total-rows)
	}
	if c.terminal.scrollY < 0 {
		c.terminal.scrollY = 0
	}
	start := max(0, total-rows-c.terminal.scrollY)
	cursorLine := len(scrollback) + screen.CursorY
	focused := c.state.Open && c.state.ViewMode == ModeTerminal &&
		(gtx.Focused(&c.terminal.focusTag) || c.terminal.focused)
	c.terminal.focused = focused

	// Clip all drawing to the viewport.
	clipStack := clip.Rect{Max: viewport}.Push(gtx.Ops)
	defer clipStack.Pop()
	// Draw cell backgrounds first, then text, so backgrounds never cover
	// glyphs from adjacent runs.
	for row := 0; row < rows; row++ {
		lineIdx := start + row
		if lineIdx < 0 || lineIdx >= total {
			continue
		}
		cells := rowCells(scrollback, viewportRows, lineIdx)
		y := row * cellH
		for col := 0; col < cols; col++ {
			cell := cellAt(cells, col)
			_, bg := resolveTerminalColors(chrome, cell.Style)
			if bg.A > 0 {
				paint.FillShape(gtx.Ops, bg, clip.Rect{Min: image.Pt(col*cellW, y), Max: image.Pt((col+1)*cellW, y+cellH)}.Op())
			}
		}
		if focused && screen.CursorVisible && lineIdx == cursorLine && screen.CursorX >= 0 && screen.CursorX < cols && !screen.Alternate {
			cursorColor := uikit.WithAlpha(chrome.Colors.Secondary, 0.42)
			cx := screen.CursorX * cellW
			paint.FillShape(gtx.Ops, cursorColor, clip.Rect{Min: image.Pt(cx, y), Max: image.Pt(cx+cellW, y+cellH)}.Op())
		}
	}
	// Text runs grouped by style. Each run is positioned at its absolute cell
	// column so columns stay aligned despite per-run shaping.
	for row := 0; row < rows; row++ {
		lineIdx := start + row
		if lineIdx < 0 || lineIdx >= total {
			continue
		}
		cells := rowCells(scrollback, viewportRows, lineIdx)
		y := row * cellH
		for col := 0; col < cols; {
			cell := cellAt(cells, col)
			style := cell.Style
			if cell.Wide == 2 {
				col++
				continue
			}
			startCol := col
			var b strings.Builder
			for col < cols {
				next := cellAt(cells, col)
				if next.Style != style || next.Wide == 2 {
					break
				}
				text := next.Text
				if text == "" {
					text = " "
				}
				b.WriteString(text)
				col++
			}
			fg, _ := resolveTerminalColors(chrome, style)
			text := strings.TrimRight(b.String(), " ")
			if style.Underline && col > startCol {
				uleft, uright := startCol*cellW, col*cellW
				uy := y + cellH - 2
				paint.FillShape(gtx.Ops, fg, clip.Rect{Min: image.Pt(uleft, uy), Max: image.Pt(uright, uy+1)}.Op())
			}
			if text == "" {
				continue
			}
			base := gtx
			base.Constraints = layout.Constraints{Max: image.Pt(max(cellW, viewport.X-startCol*cellW), viewport.Y-y)}
			off := op.Offset(image.Pt(startCol*cellW, y)).Push(gtx.Ops)
			macro := op.Record(gtx.Ops)
			paint.ColorOp{Color: fg}.Add(gtx.Ops)
			weight := font.Normal
			if style.Bold {
				weight = font.Bold
			}
			label := widget.Label{MaxLines: 1}
			label.Layout(base, chrome.Material.Shaper, chrome.MonoFont(weight), unit.Sp(12), text, macro.Stop())
			off.Pop()
		}
	}
	// Scrollback position indicator keeps older output discoverable.
	if c.terminal.scrollY > 0 {
		hint := fmt.Sprintf("↑ %d lines · Shift+PgDn to return", c.terminal.scrollY)
		base := gtx
		base.Constraints = layout.Constraints{Max: image.Pt(viewport.X, cellH)}
		off := op.Offset(image.Pt(6, 4)).Push(gtx.Ops)
		macro := op.Record(gtx.Ops)
		paint.ColorOp{Color: chrome.Colors.OnSurfaceVariant}.Add(gtx.Ops)
		widget.Label{MaxLines: 1}.Layout(base, chrome.Material.Shaper, chrome.MonoFont(font.Normal), unit.Sp(10), hint, macro.Stop())
		off.Pop()
	}
}

func rowCells(scrollback, viewport [][]app.TerminalCell, index int) []app.TerminalCell {
	if index < len(scrollback) {
		return scrollback[index]
	}
	index -= len(scrollback)
	if index >= 0 && index < len(viewport) {
		return viewport[index]
	}
	return nil
}

func cellAt(cells []app.TerminalCell, col int) app.TerminalCell {
	if col >= 0 && col < len(cells) {
		return cells[col]
	}
	return app.TerminalCell{Text: " "}
}

var darkANSI = [16]color.NRGBA{
	{R: 0x45, G: 0x47, B: 0x5a, A: 0xff},
	{R: 0xf3, G: 0x8b, B: 0xa8, A: 0xff},
	{R: 0xa6, G: 0xe3, B: 0xa1, A: 0xff},
	{R: 0xf9, G: 0xe2, B: 0xaf, A: 0xff},
	{R: 0x89, G: 0xb4, B: 0xfa, A: 0xff},
	{R: 0xf5, G: 0xc2, B: 0xe7, A: 0xff},
	{R: 0x94, G: 0xe2, B: 0xd5, A: 0xff},
	{R: 0xba, G: 0xc2, B: 0xde, A: 0xff},
	{R: 0x58, G: 0x5b, B: 0x70, A: 0xff},
	{R: 0xf3, G: 0x8b, B: 0xa8, A: 0xff},
	{R: 0xa6, G: 0xe3, B: 0xa1, A: 0xff},
	{R: 0xf9, G: 0xe2, B: 0xaf, A: 0xff},
	{R: 0x89, G: 0xb4, B: 0xfa, A: 0xff},
	{R: 0xf5, G: 0xc2, B: 0xe7, A: 0xff},
	{R: 0x94, G: 0xe2, B: 0xd5, A: 0xff},
	{R: 0xcd, G: 0xd6, B: 0xf4, A: 0xff},
}

var lightANSI = [16]color.NRGBA{
	{R: 0x5c, G: 0x5f, B: 0x77, A: 0xff},
	{R: 0xd2, G: 0x0f, B: 0x39, A: 0xff},
	{R: 0x40, G: 0xa0, B: 0x2b, A: 0xff},
	{R: 0xdf, G: 0x8e, B: 0x1d, A: 0xff},
	{R: 0x1e, G: 0x66, B: 0xf5, A: 0xff},
	{R: 0xea, G: 0x76, B: 0xcb, A: 0xff},
	{R: 0x17, G: 0x92, B: 0x99, A: 0xff},
	{R: 0xac, G: 0xb0, B: 0xbe, A: 0xff},
	{R: 0x6c, G: 0x6f, B: 0x85, A: 0xff},
	{R: 0xd2, G: 0x0f, B: 0x39, A: 0xff},
	{R: 0x40, G: 0xa0, B: 0x2b, A: 0xff},
	{R: 0xdf, G: 0x8e, B: 0x1d, A: 0xff},
	{R: 0x1e, G: 0x66, B: 0xf5, A: 0xff},
	{R: 0xea, G: 0x76, B: 0xcb, A: 0xff},
	{R: 0x17, G: 0x92, B: 0x99, A: 0xff},
	{R: 0x4c, G: 0x4f, B: 0x69, A: 0xff},
}

func isLightTheme(chrome Chrome) bool {
	s := chrome.Colors.Surface
	lum := 0.299*float32(s.R) + 0.587*float32(s.G) + 0.114*float32(s.B)
	return lum > 150
}

func resolveTerminalColors(chrome Chrome, style app.TerminalStyle) (fg, bg color.NRGBA) {
	fg = chrome.Colors.OnSurface
	if style.Dim {
		fg = uikit.WithAlpha(fg, 0.7)
	}
	if style.FG.Kind != app.TerminalColorDefault {
		fg = resolveTerminalColor(chrome, style.FG)
	}
	if style.BG.Kind != app.TerminalColorDefault {
		bg = resolveTerminalColor(chrome, style.BG)
	}
	if style.Reverse {
		fg, bg = bg, fg
		if fg.A == 0 {
			fg = chrome.Colors.Surface
		}
		if bg.A == 0 {
			bg = chrome.Colors.OnSurface
		}
	}
	return fg, bg
}

func resolveTerminalColor(chrome Chrome, c app.TerminalColor) color.NRGBA {
	switch c.Kind {
	case app.TerminalColorRGB:
		return color.NRGBA{R: c.R, G: c.G, B: c.B, A: 0xff}
	case app.TerminalColorIndex:
		palette := &darkANSI
		if isLightTheme(chrome) {
			palette = &lightANSI
		}
		if c.Index < 16 {
			return palette[c.Index]
		}
		if c.Index < 232 {
			v := c.Index - 16
			r, g, b := v/36, (v/6)%6, v%6
			scale := func(n uint8) uint8 {
				if n == 0 {
					return 0
				}
				return 55 + n*40
			}
			return color.NRGBA{R: scale(r), G: scale(g), B: scale(b), A: 0xff}
		}
		gray := uint8(8 + (c.Index-232)*10)
		return color.NRGBA{R: gray, G: gray, B: gray, A: 0xff}
	default:
		return chrome.Colors.OnSurface
	}
}

func clampInt(value, lo, hi int) int {
	if value < lo {
		return lo
	}
	if value > hi {
		return hi
	}
	return value
}

func (c *Component) handleTerminalInput(gtx layout.Context, input ViewInput, term app.TerminalSnapshot) {
	// Focus and text edit events (IME/caps-aware printable input).
	for {
		evt, ok := gtx.Event(key.FocusFilter{Target: &c.terminal.focusTag})
		if !ok {
			break
		}
		switch ev := evt.(type) {
		case key.FocusEvent:
			c.terminal.focused = ev.Focus
		case key.EditEvent:
			if c.terminal.focused && ev.Text != "" {
				c.writeTerminalInput(input, term.ID, []byte(ev.Text))
			}
		}
	}
	// Clipboard paste data.
	for {
		evt, ok := gtx.Event(transfer.TargetFilter{Target: &c.terminal.pasteTag, Type: "application/text"})
		if !ok {
			break
		}
		if data, ok := evt.(transfer.DataEvent); ok && data.Open != nil {
			reader := data.Open()
			content, err := io.ReadAll(io.LimitReader(reader, runtimepolicy.TerminalPasteMaxBytes+1))
			_ = reader.Close()
			if err == nil && len(content) > 0 {
				if len(content) > runtimepolicy.TerminalPasteMaxBytes {
					content = content[:runtimepolicy.TerminalPasteMaxBytes]
				}
				text := strings.ReplaceAll(string(content), "\r\n", "\r")
				text = strings.ReplaceAll(text, "\n", "\r")
				c.writeTerminalInput(input, term.ID, []byte(text))
			}
		}
	}
	if !c.terminal.focused && !gtx.Focused(&c.terminal.focusTag) {
		return
	}
	filters := c.terminalKeyFilters()
	for {
		evt, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		ke, ok := evt.(key.Event)
		if !ok || ke.State != key.Press {
			continue
		}
		cmd := ke.Modifiers.Contain(key.ModCommand)
		// App-level copy/paste: Cmd+C/V on macOS, Ctrl+Shift+C/V elsewhere.
		if runtime.GOOS == "darwin" && cmd {
			switch ke.Name {
			case "C":
				copyTerminalText(gtx, term.Screen)
				continue
			case "V":
				gtx.Execute(clipboard.ReadCmd{Tag: &c.terminal.pasteTag})
				continue
			default:
				// Leave other Cmd shortcuts on macOS to the shell/global actions.
				continue
			}
		}
		if runtime.GOOS != "darwin" && ke.Modifiers.Contain(key.ModCtrl) && ke.Modifiers.Contain(key.ModShift) {
			switch ke.Name {
			case "C":
				copyTerminalText(gtx, term.Screen)
				continue
			case "V":
				gtx.Execute(clipboard.ReadCmd{Tag: &c.terminal.pasteTag})
				continue
			}
		}
		if data, scroll, ok := terminalKeyBytes(ke); ok {
			if scroll != 0 {
				c.scrollTerminal(term, scroll)
			} else {
				c.writeTerminalInput(input, term.ID, data)
			}
		}
	}
}

func (c *Component) scrollTerminal(term app.TerminalSnapshot, delta int) {
	total := len(term.Screen.Scrollback) + len(term.Screen.Viewport)
	c.terminal.scrollY = clampInt(c.terminal.scrollY+delta, 0, max(0, total-4))
}

func (c *Component) writeTerminalInput(input ViewInput, id string, data []byte) {
	if len(data) == 0 {
		return
	}
	c.terminal.scrollY = 0
	input.Actions.WriteTerminal(id, data)
}

func (c *Component) terminalKeyFilters() []event.Filter {
	if c.terminal.keyFilters != nil {
		return c.terminal.keyFilters
	}
	tag := &c.terminal.focusTag
	all := key.ModCtrl | key.ModCommand | key.ModShift | key.ModAlt | key.ModSuper
	names := []key.Name{
		key.NameTab, key.NameReturn, key.NameEnter, key.NameEscape,
		key.NameDeleteBackward, key.NameDeleteForward,
		key.NameLeftArrow, key.NameRightArrow, key.NameUpArrow, key.NameDownArrow,
		key.NameHome, key.NameEnd, key.NamePageUp, key.NamePageDown,
		key.NameF1, key.NameF2, key.NameF3, key.NameF4, key.NameF5, key.NameF6,
		key.NameF7, key.NameF8, key.NameF9, key.NameF10, key.NameF11, key.NameF12,
		key.NameSpace,
	}
	filters := make([]event.Filter, 0, len(names)+1)
	for _, name := range names {
		filters = append(filters, key.Filter{Focus: tag, Name: name, Optional: all})
	}
	filters = append(filters, key.Filter{Focus: tag, Optional: all})
	c.terminal.keyFilters = filters
	return filters
}

func terminalKeyBytes(ev key.Event) (data []byte, scroll int, ok bool) {
	mods := ev.Modifiers
	ctrl := mods.Contain(key.ModCtrl)
	alt := mods.Contain(key.ModAlt)
	shift := mods.Contain(key.ModShift)
	// On macOS Control+letter still sends the control byte.
	switch ev.Name {
	case key.NameReturn, key.NameEnter:
		return []byte("\r"), 0, true
	case key.NameTab:
		if shift {
			return []byte("\x1b[Z"), 0, true
		}
		return []byte("\t"), 0, true
	case key.NameEscape:
		return []byte("\x1b"), 0, true
	case key.NameDeleteBackward:
		if alt || ctrl {
			return []byte("\x17"), 0, true
		}
		return []byte("\x7f"), 0, true
	case key.NameDeleteForward:
		return []byte("\x1b[3~"), 0, true
	case key.NameLeftArrow:
		return []byte("\x1b[D"), 0, true
	case key.NameRightArrow:
		return []byte("\x1b[C"), 0, true
	case key.NameUpArrow:
		return []byte("\x1b[A"), 0, true
	case key.NameDownArrow:
		return []byte("\x1b[B"), 0, true
	case key.NameHome:
		return []byte("\x1b[H"), 0, true
	case key.NameEnd:
		return []byte("\x1b[F"), 0, true
	case key.NamePageUp:
		if shift {
			return nil, 12, true
		}
		return []byte("\x1b[5~"), 0, true
	case key.NamePageDown:
		if shift {
			return nil, -12, true
		}
		return []byte("\x1b[6~"), 0, true
	case key.NameSpace:
		if ctrl {
			return []byte{0}, 0, true
		}
		if alt {
			return []byte{' ', 0x1b}, 0, true
		}
		return []byte{' '}, 0, true
	case key.NameF1:
		return []byte("\x1bOP"), 0, true
	case key.NameF2:
		return []byte("\x1bOQ"), 0, true
	case key.NameF3:
		return []byte("\x1bOR"), 0, true
	case key.NameF4:
		return []byte("\x1bOS"), 0, true
	case key.NameF5:
		return []byte("\x1b[15~"), 0, true
	case key.NameF6:
		return []byte("\x1b[17~"), 0, true
	case key.NameF7:
		return []byte("\x1b[18~"), 0, true
	case key.NameF8:
		return []byte("\x1b[19~"), 0, true
	case key.NameF9:
		return []byte("\x1b[20~"), 0, true
	case key.NameF10:
		return []byte("\x1b[21~"), 0, true
	case key.NameF11:
		return []byte("\x1b[23~"), 0, true
	case key.NameF12:
		return []byte("\x1b[24~"), 0, true
	}
	if ev.Name == "" {
		return nil, 0, false
	}
	name := string(ev.Name)
	r, size := utf8.DecodeRuneInString(name)
	if size != len(name) || r == utf8.RuneError {
		return nil, 0, false
	}
	if ctrl {
		switch {
		case r >= 'A' && r <= 'Z':
			return []byte{byte(r - 'A' + 1)}, 0, true
		case r >= 'a' && r <= 'z':
			return []byte{byte(r - 'a' + 1)}, 0, true
		case r == '@':
			return []byte{0}, 0, true
		case r == '[':
			return []byte{27}, 0, true
		case r == '\\':
			return []byte{28}, 0, true
		case r == ']':
			return []byte{29}, 0, true
		case r == '^':
			return []byte{30}, 0, true
		case r == '_':
			return []byte{31}, 0, true
		}
		return nil, 0, false
	}
	if alt {
		text := string(r)
		if r >= 'A' && r <= 'Z' {
			text = string(r - 'A' + 'a')
			if shift {
				text = string(r)
			}
		}
		return []byte("\x1b" + text), 0, true
	}
	// Printable keys arrive as EditEvent; ignore key events to avoid double
	// input when both streams are generated by the platform backend.
	return nil, 0, false
}

func copyTerminalText(gtx layout.Context, screen app.TerminalScreen) {
	lines := make([]string, 0, len(screen.Scrollback)+len(screen.Viewport))
	appendRow := func(cells []app.TerminalCell) {
		var b strings.Builder
		for _, cell := range cells {
			if cell.Wide == 2 {
				continue
			}
			text := cell.Text
			if text == "" {
				text = " "
			}
			b.WriteString(text)
		}
		lines = append(lines, strings.TrimRight(b.String(), " "))
	}
	for _, row := range screen.Scrollback {
		appendRow(row)
	}
	for _, row := range screen.Viewport {
		appendRow(row)
	}
	copyToClipboard(gtx, strings.Join(lines, "\n"))
}

var _ = color.NRGBA{}
var _ = runtime.GOOS
