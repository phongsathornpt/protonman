//go:build desktop || desktop_gio

package shell

import (
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/system"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
)

func TestTopBarWindowControlsInvokeBindings(t *testing.T) {
	minimized, toggled, closed := 0, 0, 0
	lastMaximized := true
	view := New(NewTheme("dark"), Bindings{
		Window: WindowBindings{
			Minimize:       func() { minimized++ },
			ToggleMaximize: func(maximized bool) { toggled++; lastMaximized = maximized },
			Close:          func() { closed++ },
		},
	})
	view.windowMinimizeButton.Click()
	view.windowMaximizeButton.Click()
	view.windowCloseButton.Click()

	gtx, _, _ := layoutTestContext(760, 180)
	gtx.Constraints.Min.Y = 0
	view.layoutMainTitleBar(gtx, controller.Snapshot{}, 760)

	if minimized != 1 || toggled != 1 || closed != 1 {
		t.Fatalf("window control bindings called minimize=%d toggle=%d close=%d, want 1 each", minimized, toggled, closed)
	}
	if lastMaximized {
		t.Fatal("maximize toggle received maximized=true, want false")
	}

	if !view.SetMaximized(true) {
		t.Fatal("SetMaximized(true) should report a change")
	}
	if view.SetMaximized(true) {
		t.Fatal("SetMaximized(true) repeated should be a no-op")
	}
	view.windowMaximizeButton.Click()
	gtx2, _, _ := layoutTestContext(760, 180)
	gtx2.Constraints.Min.Y = 0
	view.layoutMainTitleBar(gtx2, controller.Snapshot{}, 760)
	if toggled != 2 || !lastMaximized {
		t.Fatalf("maximize toggle state = (called %d, maximized %t), want (2, true)", toggled, lastMaximized)
	}
}

func TestTopBarDefaultDragRegionExcludesWindowControls(t *testing.T) {
	view := New(NewTheme("dark"), Bindings{})
	gtx, ops, router := layoutTestContext(760, 180)
	gtx.Constraints.Min.Y = 0
	view.layoutMainTitleBar(gtx, controller.Snapshot{}, 760)
	router.Frame(ops)

	if action, ok := router.ActionAt(f32.Pt(300, 22)); !ok || action != system.ActionMove {
		t.Fatalf("ActionAt(title region) = (%v, %t), want ActionMove", action, ok)
	}
	if action, ok := router.ActionAt(f32.Pt(738, 22)); ok {
		t.Fatalf("window close control unexpectedly covered by system action %v", action)
	}
}

func TestMacOSChromeTrafficLightsAndDragRegions(t *testing.T) {
	view := New(NewTheme("dark"), Bindings{})
	view.SetWindowChromeStyle(WindowChromeMacOS)
	snapshot := desktopCaptureSnapshot()

	gtx, ops, router := layoutTestContext(1360, 800)
	view.Layout(gtx, snapshot)
	router.Frame(ops)

	if action, ok := router.ActionAt(f32.Pt(14, 14)); ok {
		t.Fatalf("close traffic light unexpectedly covered by system action %v", action)
	}
	if action, ok := router.ActionAt(f32.Pt(54, 14)); ok {
		t.Fatalf("zoom traffic light unexpectedly covered by system action %v", action)
	}
	if action, ok := router.ActionAt(f32.Pt(120, 12)); !ok || action != system.ActionMove {
		t.Fatalf("ActionAt(sidebar drag strip) = (%v, %t), want ActionMove", action, ok)
	}
	if action, ok := router.ActionAt(f32.Pt(600, 22)); !ok || action != system.ActionMove {
		t.Fatalf("ActionAt(title drag region) = (%v, %t), want ActionMove", action, ok)
	}
	if action, ok := router.ActionAt(f32.Pt(1340, 22)); ok {
		t.Fatalf("macOS title bar should not expose trailing window controls, found action %v", action)
	}
	if action, ok := router.ActionAt(f32.Pt(238, 14)); !ok || action != system.ActionMove {
		t.Fatalf("ActionAt(titlebar above sidebar seam) = (%v, %t), want ActionMove", action, ok)
	}
}

func TestMacOSSidebarCollapseControlHidesSidebar(t *testing.T) {
	view := New(NewTheme("dark"), Bindings{})
	view.SetWindowChromeStyle(WindowChromeMacOS)
	snapshot := desktopCaptureSnapshot()

	gtx, ops, router := layoutTestContext(1360, 800)
	render := func() {
		ops.Reset()
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()
	if !view.sidebarData.Visible() {
		t.Fatal("sidebar should start visible")
	}

	router.Queue(key.Event{Name: "B", Modifiers: key.ModShortcut, State: key.Press})
	render()
	if view.sidebarData.Visible() {
		t.Fatal("the sidebar shortcut should hide the sidebar")
	}
}

func TestMacOSChromeTrafficLightBindings(t *testing.T) {
	minimized, closed := 0, 0
	var toggled []bool
	view := New(NewTheme("dark"), Bindings{
		Window: WindowBindings{
			Minimize:       func() { minimized++ },
			ToggleMaximize: func(maximized bool) { toggled = append(toggled, maximized) },
			Close:          func() { closed++ },
		},
	})
	view.SetWindowChromeStyle(WindowChromeMacOS)
	snapshot := desktopCaptureSnapshot()

	layout := func() {
		gtx, _, _ := layoutTestContext(1360, 800)
		view.Layout(gtx, snapshot)
	}

	view.windowMinimizeButton.Click()
	layout()
	view.windowCloseButton.Click()
	layout()
	view.windowMaximizeButton.Click()
	layout()
	view.SetMaximized(true)
	view.windowMaximizeButton.Click()
	layout()

	if minimized != 1 || closed != 1 {
		t.Fatalf("traffic light bindings called minimize=%d close=%d, want 1 each", minimized, closed)
	}
	if len(toggled) != 2 || toggled[0] || !toggled[1] {
		t.Fatalf("zoom toggles = %v, want [false true]", toggled)
	}
}

func TestMacOSHiddenSidebarClearsTrafficLights(t *testing.T) {
	closed := 0
	view := New(NewTheme("dark"), Bindings{
		Window: WindowBindings{Close: func() { closed++ }},
	})
	view.SetWindowChromeStyle(WindowChromeMacOS)
	view.sidebarData.SetVisible(false)
	snapshot := desktopCaptureSnapshot()

	gtx, ops, router := layoutTestContext(1360, 800)
	render := func() {
		ops.Reset()
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()

	// The old un-offset toggle position overlaps the close traffic light.
	router.Queue(
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(14, 14), Time: 100 * time.Millisecond},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Release, Position: f32.Pt(14, 14), Time: 120 * time.Millisecond},
	)
	render()
	if closed != 1 {
		t.Fatalf("close traffic light clicks = %d, want 1", closed)
	}
	if view.sidebarData.Visible() {
		t.Fatal("close traffic light click toggled the hidden sidebar")
	}

	router.Queue(key.Event{Name: "B", Modifiers: key.ModShortcut, State: key.Press})
	render()
	if !view.sidebarData.Visible() {
		t.Fatal("the sidebar shortcut should show the sidebar again")
	}
}

func TestMacOSDoubleClickTitleTogglesMaximize(t *testing.T) {
	var toggles []bool
	view := New(NewTheme("dark"), Bindings{
		Window: WindowBindings{ToggleMaximize: func(maximized bool) { toggles = append(toggles, maximized) }},
	})
	view.SetWindowChromeStyle(WindowChromeMacOS)
	snapshot := desktopCaptureSnapshot()

	gtx, ops, router := layoutTestContext(1360, 800)
	render := func() {
		ops.Reset()
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()

	queueDoubleClick := func(x, y float32, start time.Duration) {
		router.Queue(
			pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(x, y), Time: start},
			pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Release, Position: f32.Pt(x, y), Time: start + 20*time.Millisecond},
			pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(x, y), Time: start + 50*time.Millisecond},
			pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Release, Position: f32.Pt(x, y), Time: start + 70*time.Millisecond},
		)
		render()
	}

	queueDoubleClick(120, 12, 100*time.Millisecond) // sidebar drag strip
	queueDoubleClick(600, 22, 400*time.Millisecond) // workspace title drag region

	if len(toggles) != 2 {
		t.Fatalf("double-click toggles = %v, want 2 calls", toggles)
	}
	if toggles[0] || toggles[1] {
		t.Fatalf("double-click toggles = %v, want false state for both", toggles)
	}
}

func TestCtrlCmdFTogglesFullscreen(t *testing.T) {
	var toggles []bool
	view := New(NewTheme("dark"), Bindings{
		Window: WindowBindings{ToggleMaximize: func(maximized bool) { toggles = append(toggles, maximized) }},
	})
	view.SetWindowChromeStyle(WindowChromeMacOS)
	snapshot := desktopCaptureSnapshot()
	gtx, ops, router := layoutTestContext(1360, 800)
	render := func() {
		ops.Reset()
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()

	router.Queue(key.Event{Name: "F", Modifiers: key.ModShortcut | key.ModCtrl, State: key.Press})
	render()
	view.SetMaximized(true)
	router.Queue(key.Event{Name: "F", Modifiers: key.ModShortcut | key.ModCtrl, State: key.Press})
	render()
	if len(toggles) != 2 || toggles[0] || !toggles[1] {
		t.Fatalf("Ctrl+Cmd+F toggles = %v, want [false true]", toggles)
	}
	if view.sidebarData.SearchExpanded() {
		t.Fatal("Ctrl+Cmd+F must not open sidebar search")
	}
}
