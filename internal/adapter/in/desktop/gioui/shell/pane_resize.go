//go:build desktop || desktop_gio

package shell

import (
	"image"

	"gioui.org/gesture"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	inspectorcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/inspector"
	rightbarcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/rightbar"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

// paneLayoutState is the resolved horizontal pane geometry for one frame.
// SidebarWidth is zero when hidden; InspectorWidth is zero unless the
// inspector is docked beside the conversation.
type paneLayoutState struct {
	sidebarVisible  bool
	showInspector   bool
	inspectorDocked bool
	sidebarWidth    unit.Dp
	inspectorWidth  unit.Dp
}

// paneResizer tracks one draggable splitter. Widths are committed in dp so
// HiDPI scaling never drifts from layout constraints.
type paneResizer struct {
	drag       gesture.Drag
	startX     float32
	startWidth unit.Dp
}

func defaultSidebarWidth(windowWidth unit.Dp) unit.Dp {
	if windowWidth > 0 && windowWidth < uikit.SidebarCompactBreakpoint {
		return uikit.SidebarWidthCompact
	}
	return uikit.SidebarWidth
}

func clampPaneWidth(value, minWidth, maxWidth unit.Dp) unit.Dp {
	if maxWidth < minWidth {
		maxWidth = minWidth
	}
	if value < minWidth {
		value = minWidth
	}
	if value > maxWidth {
		value = maxWidth
	}
	return value
}

// resolvePaneLayout clamps preferred sidebar/inspector widths against the
// window and the minimum usable conversation width. Preferred widths can be
// zero to request the responsive defaults.
func resolvePaneLayout(windowWidth unit.Dp, sidebarVisible, showInspector, inspectorDocked bool, preferredSidebar, preferredInspector unit.Dp) paneLayoutState {
	panes := paneLayoutState{
		sidebarVisible:  sidebarVisible,
		showInspector:   showInspector,
		inspectorDocked: inspectorDocked,
	}
	if windowWidth <= 0 {
		return panes
	}
	sidebar := preferredSidebar
	if sidebar <= 0 {
		sidebar = defaultSidebarWidth(windowWidth)
	}
	sidebar = clampPaneWidth(sidebar, uikit.SidebarMinWidth, uikit.SidebarMaxWidth)
	inspector := preferredInspector
	if inspector <= 0 {
		inspector = rightbarcomponent.PanelWidth
	}
	inspector = clampPaneWidth(inspector, uikit.InspectorMinWidth, uikit.InspectorMaxWidth)
	if !sidebarVisible {
		sidebar = 0
	}
	if !(showInspector && inspectorDocked) {
		inspector = 0
	}
	dividers := unit.Dp(0)
	if sidebarVisible {
		dividers += uikit.InspectorDividerWidth
	}
	if showInspector && inspectorDocked {
		dividers += uikit.InspectorDividerWidth
	}
	available := windowWidth - uikit.ConversationMinWidth - dividers
	if available < 0 {
		available = 0
	}
	if sidebar+inspector > available {
		minSidebar := unit.Dp(0)
		if sidebarVisible {
			minSidebar = uikit.SidebarMinWidth
		}
		minInspector := unit.Dp(0)
		if showInspector && inspectorDocked {
			minInspector = uikit.InspectorMinWidth
		}
		slackSidebar := max(unit.Dp(0), sidebar-minSidebar)
		slackInspector := max(unit.Dp(0), inspector-minInspector)
		excess := sidebar + inspector - available
		totalSlack := slackSidebar + slackInspector
		switch {
		case totalSlack <= 0 || excess >= totalSlack:
			sidebar, inspector = minSidebar, minInspector
		default:
			reduceSidebar := excess * slackSidebar / totalSlack
			sidebar -= reduceSidebar
			inspector -= excess - reduceSidebar
		}
	}
	panes.sidebarWidth = sidebar
	panes.inspectorWidth = inspector
	return panes
}

func (s *Shell) resolvePanes(windowWidth unit.Dp) paneLayoutState {
	sidebarVisible := s.sidebarData.Visible()
	showInspector := s.rightBarComponent.Open()
	docked := showInspector && !s.rightBarComponent.Expanded() && inspectorcomponent.Docked(windowWidth, sidebarVisible)
	panes := resolvePaneLayout(windowWidth, sidebarVisible, showInspector, docked, s.sidebarWidth, s.inspectorWidth)
	return panes
}

func (r *paneResizer) handleDrag(gtx layout.Context, current unit.Dp, invert bool, apply func(unit.Dp)) {
	pxPerDp := gtx.Metric.PxPerDp
	if pxPerDp <= 0 {
		pxPerDp = 1
	}
	for {
		evt, ok := r.drag.Update(gtx.Metric, gtx.Source, gesture.Horizontal)
		if !ok {
			return
		}
		switch evt.Kind {
		case pointer.Press:
			r.startX = evt.Position.X
			r.startWidth = current
		case pointer.Drag:
			delta := unit.Dp((evt.Position.X - r.startX) / pxPerDp)
			// Left panes grow when dragging right; the right pane's divider
			// sits on its left edge, so dragging left grows it.
			if invert {
				delta = -delta
			}
			apply(r.startWidth + delta)
		}
	}
}

func (s *Shell) layoutPaneResizeHandle(gtx layout.Context, resizer *paneResizer, centerX, topY, height int, current unit.Dp, invert bool, apply func(unit.Dp)) {
	resizer.handleDrag(gtx, current, invert, apply)
	if height <= topY {
		return
	}
	hit := max(gtx.Dp(uikit.PaneResizerHitWidth), 8)
	x0 := centerX - hit/2
	area := clip.Rect{Min: image.Pt(x0, topY), Max: image.Pt(x0+hit, height)}.Push(gtx.Ops)
	pointer.CursorColResize.Add(gtx.Ops)
	resizer.drag.Add(gtx.Ops)
	area.Pop()
	if resizer.drag.Dragging() {
		lineWidth := max(2, gtx.Dp(2))
		lineX := centerX - lineWidth/2
		paint.FillShape(gtx.Ops, uikit.WithAlpha(s.theme.Colors.Primary, 0.9), clip.Rect{
			Min: image.Pt(lineX, topY),
			Max: image.Pt(lineX+lineWidth, height),
		}.Op())
	}
}

// layoutSidebarResizer overlays the invisible sidebar splitter hit target and
// drag feedback on the layout divider without changing the 1dp geometry.
func (s *Shell) layoutSidebarResizer(gtx layout.Context, panes paneLayoutState, windowWidth unit.Dp, height int) {
	if !panes.sidebarVisible {
		return
	}
	if height <= 0 {
		height = gtx.Constraints.Max.Y
	}
	dividerPx := max(1, gtx.Dp(uikit.InspectorDividerWidth))
	dividers := uikit.InspectorDividerWidth
	if panes.inspectorDocked {
		dividers += uikit.InspectorDividerWidth
	}
	sidebarPx := gtx.Dp(panes.sidebarWidth)
	centerX := sidebarPx + dividerPx/2
	topY := gtx.Dp(mainTitleBarHeight) + dividerPx
	s.layoutPaneResizeHandle(gtx, &s.sidebarResizer, centerX, topY, height, panes.sidebarWidth, false, func(target unit.Dp) {
		other := unit.Dp(0)
		if panes.inspectorDocked {
			other = panes.inspectorWidth
		}
		maxWidth := min(uikit.SidebarMaxWidth, windowWidth-dividers-uikit.ConversationMinWidth-other)
		target = clampPaneWidth(target, uikit.SidebarMinWidth, maxWidth)
		if target == s.sidebarWidth && target == panes.sidebarWidth {
			return
		}
		// Freeze the other pane at its resolved width so window clamping does
		// not rebalance it unexpectedly while this splitter is dragged.
		if panes.inspectorDocked && s.inspectorWidth != panes.inspectorWidth {
			s.inspectorWidth = panes.inspectorWidth
			s.queueRightBarWidth()
		}
		if target != s.sidebarWidth {
			s.sidebarWidth = target
		}
		gtx.Execute(op.InvalidateCmd{})
	})
}

// layoutInspectorResizer overlays the right-bar splitter inside the main pane
// so its hit target and drag feedback never extend into the top bar.
func (s *Shell) layoutInspectorResizer(gtx layout.Context, panes paneLayoutState, windowWidth unit.Dp, height int) {
	if !panes.inspectorDocked {
		return
	}
	if height <= 0 {
		height = gtx.Constraints.Max.Y
	}
	dividerPx := max(1, gtx.Dp(uikit.InspectorDividerWidth))
	totalPx := gtx.Constraints.Max.X
	if totalPx <= 0 {
		totalPx = gtx.Dp(windowWidth)
	}
	dividers := uikit.InspectorDividerWidth
	if panes.sidebarVisible {
		dividers += uikit.InspectorDividerWidth
	}
	inspectorPx := gtx.Dp(panes.inspectorWidth)
	centerX := totalPx - inspectorPx - dividerPx/2
	s.layoutPaneResizeHandle(gtx, &s.inspectorResizer, centerX, 0, height, panes.inspectorWidth, true, func(target unit.Dp) {
		other := unit.Dp(0)
		if panes.sidebarVisible {
			other = panes.sidebarWidth
		}
		maxWidth := min(uikit.InspectorMaxWidth, windowWidth-dividers-uikit.ConversationMinWidth-other)
		target = clampPaneWidth(target, uikit.InspectorMinWidth, maxWidth)
		if target == s.inspectorWidth && target == panes.inspectorWidth {
			return
		}
		// Freeze the sidebar at its resolved width so constrained layouts do
		// not rebalance it into the dragged inspector's space.
		if panes.sidebarVisible && s.sidebarWidth != panes.sidebarWidth {
			s.sidebarWidth = panes.sidebarWidth
		}
		if target != s.inspectorWidth {
			s.inspectorWidth = target
			s.queueRightBarWidth()
		}
		gtx.Execute(op.InvalidateCmd{})
	})
}
