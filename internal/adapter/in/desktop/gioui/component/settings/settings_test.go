//go:build desktop || desktop_gio

package settings

import (
	"image"
	"image/color"
	"testing"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

func TestTabSelectionAndModalLifecycle(t *testing.T) {
	component := New()
	if component.IsOpen() {
		t.Fatal("settings modal should start closed")
	}
	component.SetActiveTab(MCPTab)
	component.Show()
	if !component.IsOpen() || component.ActiveTab() != MCPTab {
		t.Fatalf("modal state = open:%v tab:%d, want open on MCP", component.IsOpen(), component.ActiveTab())
	}
	component.SetActiveTab(99)
	if component.ActiveTab() != AboutTab {
		t.Fatalf("out-of-range tab = %d, want clamped to %d", component.ActiveTab(), AboutTab)
	}
	component.Close()
	if component.IsOpen() {
		t.Fatal("Close should hide the settings modal")
	}
}

func TestGeneralThemeChoiceCallsShellCallback(t *testing.T) {
	component := New()
	var selected string
	chrome := Chrome{
		Label: func(layout.Context, string, unit.Sp, font.Weight, color.NRGBA, int) layout.Dimensions {
			return layout.Dimensions{}
		},
		RoundedSurface: func(gtx layout.Context, _ unit.Dp, _ color.NRGBA, child layout.Widget) layout.Dimensions {
			return child(gtx)
		},
		BorderSurface: func(gtx layout.Context, _ unit.Dp, _, _ color.NRGBA, _ int, child layout.Widget) layout.Dimensions {
			return child(gtx)
		},
		Inset: func(gtx layout.Context, inset layout.Inset, child layout.Widget) layout.Dimensions {
			return inset.Layout(gtx, child)
		},
		Divider: func(layout.Context) layout.Dimensions { return layout.Dimensions{} },
	}
	gtx := layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(600, 700)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Now: time.Unix(1, 0)}
	input := GeneralInput{Theme: "dark", Chrome: chrome, OnSetTheme: func(theme string) { selected = theme }}
	component.LayoutGeneral(gtx, input)
	button := component.themeButtons["mocha"]
	if button == nil {
		t.Fatal("theme choice button was not initialized")
	}
	button.Click()
	gtx.Ops = new(op.Ops)
	component.LayoutGeneral(gtx, input)
	if selected != "mocha" {
		t.Fatalf("selected theme = %q, want mocha", selected)
	}
}

func TestSettingsScrimColorCompensatesLinearLightBlending(t *testing.T) {
	darkScrim := settingsScrimColor(color.NRGBA{R: 30, G: 30, B: 46, A: 255})
	if darkScrim.R != 8 || darkScrim.G != 8 || darkScrim.B != 16 {
		t.Fatalf("dark scrim RGB = (%d,%d,%d), want (8,8,16)", darkScrim.R, darkScrim.G, darkScrim.B)
	}
	if darkScrim.A < 185 || darkScrim.A > 195 {
		t.Fatalf("dark scrim linear alpha = %d, want ~190 for sRGB 0.46", darkScrim.A)
	}
	lightScrim := settingsScrimColor(color.NRGBA{R: 239, G: 241, B: 245, A: 255})
	if lightScrim.A < 112 || lightScrim.A > 122 {
		t.Fatalf("light scrim linear alpha = %d, want ~118 for sRGB 0.24", lightScrim.A)
	}
}

func TestRemoteTabNavEscapeAndUnifiedGuard(t *testing.T) {
	component := New()
	if RemoteTab <= PermissionsTab || RemoteTab >= AboutTab {
		t.Fatalf("RemoteTab=%d should sit between PermissionsTab=%d and AboutTab=%d", RemoteTab, PermissionsTab, AboutTab)
	}
	if got := tabLabels[RemoteTab]; got != "Remote" {
		t.Fatalf("Remote tab label = %q, want Remote", got)
	}
	if title, _ := pageHeader(RemoteTab); title != "Remote" {
		t.Fatalf("Remote page title = %q, want Remote", title)
	}

	dirty := false
	inDetail := true
	discarded := 0
	backedToList := 0
	escapedInner := true
	closed := 0

	component.SetRemoteHooks(RemoteHooks{
		Dirty:   func() bool { return dirty },
		Discard: func() { dirty = false; discarded++ },
		OnEscape: func() bool {
			if escapedInner {
				escapedInner = false
				return true
			}
			return false
		},
		InDetail: func() bool { return inDetail },
		BackToList: func() {
			inDetail = false
			backedToList++
		},
		InlineGuard: true,
	})
	component.Show()
	component.SetActiveTab(RemoteTab)

	// 1. Inner transient confirmation consumes Escape first.
	component.HandleEscape(func() { closed++ })
	if !inDetail || closed != 0 || component.GuardActive() {
		t.Fatalf("first Escape should consume inner state only: inDetail=%v closed=%d guard=%v", inDetail, closed, component.GuardActive())
	}

	// 2. Dirty Detail Escape arms the unified guard instead of closing Settings.
	dirty = true
	component.HandleEscape(func() { closed++ })
	if !component.GuardActive() || !inDetail || closed != 0 {
		t.Fatalf("dirty Detail Escape should arm guard: guard=%v inDetail=%v closed=%d", component.GuardActive(), inDetail, closed)
	}

	// 3. Confirming Discard discards edits and steps back to List (still open).
	component.ConfirmDiscard()
	if discarded != 1 || backedToList != 1 || inDetail || !component.IsOpen() || closed != 0 {
		t.Fatalf("ConfirmDiscard state: discarded=%d backed=%d inDetail=%v open=%v closed=%d", discarded, backedToList, inDetail, component.IsOpen(), closed)
	}

	// 4. Clean List Escape closes Settings.
	component.HandleEscape(func() { closed++ })
	if component.IsOpen() || closed != 1 {
		t.Fatalf("clean List Escape should close Settings: open=%v closed=%d", component.IsOpen(), closed)
	}
}

func TestRemoteTabRendersOnlineDotAndInlineGuardSlot(t *testing.T) {
	component := New()
	component.Show()
	component.SetActiveTab(RemoteTab)
	var inlineCalled bool
	component.SetRemoteHooks(RemoteHooks{
		Dirty:       func() bool { return true },
		Discard:     func() {},
		InlineGuard: true,
	})
	chrome := Chrome{
		Label: func(layout.Context, string, unit.Sp, font.Weight, color.NRGBA, int) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(40, 14)}
		},
		RoundedSurface: func(gtx layout.Context, _ unit.Dp, _ color.NRGBA, child layout.Widget) layout.Dimensions {
			return child(gtx)
		},
		BorderSurface: func(gtx layout.Context, _ unit.Dp, _, _ color.NRGBA, _ int, child layout.Widget) layout.Dimensions {
			return child(gtx)
		},
		Inset: func(gtx layout.Context, inset layout.Inset, child layout.Widget) layout.Dimensions {
			return inset.Layout(gtx, child)
		},
		Divider: func(layout.Context) layout.Dimensions { return layout.Dimensions{Size: image.Pt(100, 1)} },
	}
	component.RequestClose(nil)
	if !component.GuardActive() {
		t.Fatal("expected guard to arm on dirty Remote tab")
	}
	gtx := layout.Context{Ops: new(op.Ops), Constraints: layout.Exact(image.Pt(1024, 760)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Now: time.Unix(1, 0)}
	component.Layout(gtx, ViewInput{
		Chrome:       chrome,
		RemoteOnline: true,
		Content: func(gtx layout.Context, tab int, _ bool) layout.Dimensions {
			if tab != RemoteTab {
				t.Fatalf("unexpected tab %d", tab)
			}
			inlineCalled = component.LayoutGuardBar(gtx, chrome).Size.Y > 0
			return layout.Dimensions{Size: image.Pt(400, 200)}
		},
	})
	if !inlineCalled {
		t.Fatal("expected LayoutGuardBar to render inline guard bar when active")
	}
}
