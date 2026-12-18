//go:build desktop || desktop_gio

package shell

import (
	"image"
	"math"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	rightbarcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/rightbar"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

func TestResolvePaneLayoutDefaultsAndClamps(t *testing.T) {
	cases := []struct {
		name                         string
		windowWidth                  unit.Dp
		sidebarVisible, show, docked bool
		prefSidebar, prefInspector   unit.Dp
		wantSidebar, wantInspector   unit.Dp
	}{
		{name: "wide defaults", windowWidth: 1360, sidebarVisible: true, show: true, docked: true, wantSidebar: uikit.SidebarWidth, wantInspector: rightbarcomponent.PanelWidth},
		{name: "compact default", windowWidth: 800, sidebarVisible: true, wantSidebar: uikit.SidebarWidthCompact},
		{name: "sidebar max clamp", windowWidth: 1360, sidebarVisible: true, prefSidebar: 500, wantSidebar: uikit.SidebarMaxWidth},
		{name: "sidebar min clamp", windowWidth: 1360, sidebarVisible: true, prefSidebar: 80, wantSidebar: uikit.SidebarMinWidth},
		{name: "inspector max clamp", windowWidth: 1600, sidebarVisible: true, show: true, docked: true, prefInspector: 900, wantSidebar: uikit.SidebarWidth, wantInspector: uikit.InspectorMaxWidth},
		{name: "inspector min clamp", windowWidth: 1360, sidebarVisible: true, show: true, docked: true, prefInspector: 100, wantSidebar: uikit.SidebarWidth, wantInspector: uikit.InspectorMinWidth},
		{name: "narrow docked inspector", windowWidth: 760, show: true, docked: true, prefInspector: 520, wantInspector: 339},
		{name: "takeover has no side inspector width", windowWidth: 900, sidebarVisible: true, show: true, docked: false, prefInspector: 420, wantSidebar: uikit.SidebarWidth, wantInspector: 0},
		{name: "hidden panes", windowWidth: 1180, wantSidebar: 0, wantInspector: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolvePaneLayout(tc.windowWidth, tc.sidebarVisible, tc.show, tc.docked, tc.prefSidebar, tc.prefInspector)
			if got.sidebarWidth != tc.wantSidebar || got.inspectorWidth != tc.wantInspector {
				t.Fatalf("resolved widths = sidebar %v inspector %v, want %v / %v", got.sidebarWidth, got.inspectorWidth, tc.wantSidebar, tc.wantInspector)
			}
		})
	}
}

func TestResolvePaneLayoutPreservesConversationMinimum(t *testing.T) {
	panes := resolvePaneLayout(1024, true, true, true, 360, 480)
	if panes.sidebarWidth < uikit.SidebarMinWidth || panes.inspectorWidth < uikit.InspectorMinWidth {
		t.Fatalf("resolved widths fell below minima: %+v", panes)
	}
	conversation := unit.Dp(1024) - panes.sidebarWidth - panes.inspectorWidth - 2*uikit.InspectorDividerWidth
	if conversation < uikit.ConversationMinWidth-0.01 {
		t.Fatalf("conversation width = %.2f, want at least %.2f", conversation, uikit.ConversationMinWidth)
	}
	if math.Abs(float64(panes.sidebarWidth+panes.inspectorWidth)-602) > 0.01 {
		t.Fatalf("sides should share the 602dp available budget, got %.2f + %.2f", panes.sidebarWidth, panes.inspectorWidth)
	}
}

func TestSidebarAndInspectorHonorExplicitWidths(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	snapshot, session := layoutTestSession()
	gtx, _, _ := layoutTestContext(900, 600)
	if dims := view.layoutSidebar(gtx, snapshot, 320); dims.Size.X != 320 {
		t.Fatalf("sidebar width = %d, want 320", dims.Size.X)
	}
	view.inspectorWidth = 420
	gtx, _, _ = layoutTestContext(900, 600)
	if dims := view.layoutInspector(gtx, session, snapshot, false); dims.Size.X != 420 {
		t.Fatalf("inspector width = %d, want 420", dims.Size.X)
	}
}

func TestDraggingPaneSplittersResizesAndClamps(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	snapshot, _ := layoutTestSession()
	view.sidebarData.SetVisible(true)
	const width, height = 1360, 800
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(width, height)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	render := func() {
		ops.Reset()
		gtx.Ops = &ops
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()
	// Opening a session resets inspector visibility; show it after session
	// activation completes, matching the real interaction sequence.
	view.rightBarComponent.SetOpen(true)
	render()

	// Drag the sidebar splitter right by 60px.
	router.Queue(
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(236, 300)},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Move, Position: f32.Pt(320, 300)},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Release, Position: f32.Pt(320, 300)},
	)
	render()
	if view.sidebarWidth != 320 {
		t.Fatalf("sidebar width after drag = %v, want 320", view.sidebarWidth)
	}
	render() // commit the new splitter position before the next gesture.

	// Sidebar width clamps at its maximum and never squeezes the inspector.
	router.Queue(
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(320, 300)},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Move, Position: f32.Pt(1000, 300)},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Release, Position: f32.Pt(1000, 300)},
	)
	render()
	if view.sidebarWidth != uikit.SidebarMaxWidth {
		t.Fatalf("sidebar width after clamp = %v, want %v", view.sidebarWidth, uikit.SidebarMaxWidth)
	}
	render()

	// The right splitter follows the right bar's left edge: dragging left
	// grows it and clamps at the available maximum.
	inspectorEdge := float32(width - int(rightbarcomponent.PanelWidth))
	router.Queue(
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(inspectorEdge, 300)},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Move, Position: f32.Pt(100, 300)},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Release, Position: f32.Pt(100, 300)},
	)
	render()
	wantMax := min(uikit.InspectorMaxWidth, unit.Dp(width)-2*uikit.InspectorDividerWidth-uikit.ConversationMinWidth-view.sidebarWidth)
	if view.inspectorWidth != wantMax {
		t.Fatalf("inspector width after leftward drag = %v, want %v (startX=%v startWidth=%v)", view.inspectorWidth, wantMax, view.inspectorResizer.startX, view.inspectorResizer.startWidth)
	}
	render()

	// Dragging right shrinks the inspector and clamps at its minimum.
	inspectorEdge = float32(width - gtx.Dp(wantMax))
	router.Queue(
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(inspectorEdge, 300)},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Move, Position: f32.Pt(1300, 300)},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Release, Position: f32.Pt(1300, 300)},
	)
	render()
	if view.inspectorWidth != uikit.InspectorMinWidth {
		t.Fatalf("inspector width after rightward drag = %v, want %v", view.inspectorWidth, uikit.InspectorMinWidth)
	}
}

// The right-bar splitter is scoped to the main pane; its hit target must not
// overlay the top bar at the same x coordinate.
func TestInspectorSplitterDoesNotCaptureTopBar(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	snapshot, _ := layoutTestSession()
	view.rightBarComponent.SetOpen(true)
	const width, height = 1360, 800
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(width, height)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	render := func() {
		ops.Reset()
		gtx.Ops = &ops
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()
	router.Queue(
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(float32(width-int(rightbarcomponent.PanelWidth)), 8)},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Move, Position: f32.Pt(600, 8)},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Release, Position: f32.Pt(600, 8)},
	)
	render()
	if view.inspectorWidth != 0 {
		t.Fatalf("top-bar drag changed inspector width to %v", view.inspectorWidth)
	}
}

func TestDraggingSidebarSplitterAtHiDPI(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	snapshot, _ := layoutTestSession()
	view.sidebarData.SetVisible(true)
	const widthPx, heightPx = 2720, 1600
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(widthPx, heightPx)),
		Metric:      unit.Metric{PxPerDp: 2, PxPerSp: 2},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	render := func() {
		ops.Reset()
		gtx.Ops = &ops
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()
	// The 236dp sidebar is 472px wide at 2x; a 128px drag adds 64dp.
	router.Queue(
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(472, 300)},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Move, Position: f32.Pt(600, 300)},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Release, Position: f32.Pt(600, 300)},
	)
	render()
	if view.sidebarWidth != 300 {
		t.Fatalf("HiDPI sidebar width after drag = %v, want 300dp", view.sidebarWidth)
	}
}
