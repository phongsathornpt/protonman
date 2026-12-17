//go:build desktop || desktop_gio

package rightbar

import (
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

var inspectorTabLabels = [...]string{"Plan", "Memory", "Skills"}

func (c *Component) layoutInspectorView(gtx layout.Context, input ViewInput) layout.Dimensions {
	chrome := input.Chrome
	tab := max(0, min(c.state.InspectorTab, len(inspectorTabLabels)-1))
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutInspectorHeader(gtx, chrome, tab)
		}),
	}
	if c.inspectorMenuOpen {
		entries := make([]menuEntry, 0, len(inspectorTabLabels))
		for i, label := range inspectorTabLabels {
			i, label := i, label
			entries = append(entries, menuEntry{
				key:      menuButtonKey{kind: menuButtonInspectorTab, target: label},
				label:    label,
				selected: tab == i,
				action: func() {
					c.inspectorMenuOpen = false
					c.state.InspectorTab = i
					c.inspectorList.Position = layout.Position{}
					c.emitChange()
				},
			})
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutMenuPanel(gtx, chrome, "Inspector", entries)
		}))
	}
	children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		if input.RenderInspector == nil {
			return uikit.Inset{Top: 16, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, "Inspector is unavailable.", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 2)
			})
		}
		if tab == InspectorPlan {
			const planPanels = 2
			return c.inspectorList.Layout(gtx, planPanels, func(gtx layout.Context, index int) layout.Dimensions {
				return uikit.Inset{Top: 2, Bottom: 6, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return input.RenderInspector(gtx, tab, index)
				})
			})
		}
		return uikit.Inset{Top: 2, Bottom: 4, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return input.RenderInspector(gtx, tab, 0)
		})
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) layoutInspectorHeader(gtx layout.Context, chrome Chrome, tab int) layout.Dimensions {
	return c.layoutHeaderRow(gtx, chrome,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutOverviewBackButton(gtx, chrome)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutDropdownButton(gtx, chrome, &c.inspectorTabButton, inspectorTabLabels[tab], "Inspector tab", false, func() {
					open := c.inspectorMenuOpen
					c.resetMenus()
					c.inspectorMenuOpen = !open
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

var _ = op.InvalidateCmd{}
