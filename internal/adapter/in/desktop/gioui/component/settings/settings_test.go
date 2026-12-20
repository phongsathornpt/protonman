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
