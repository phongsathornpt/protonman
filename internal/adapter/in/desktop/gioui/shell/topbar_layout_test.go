//go:build desktop || desktop_gio

package shell

import (
	"image"
	"strings"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func TestTopBarLongSessionAndProjectStaySingleRowAtMinimumWidth(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	snapshot := controller.Snapshot{
		Connection:   controller.ConnectionConnected,
		Status:       "Permission required for terminal command",
		HistoryState: controller.HistoryStateLoaded,
		State: desktopstate.State{
			ActiveProjectID: "project",
			ActiveSessionID: "session",
			Projects: []desktopstate.ProjectState{{
				ID: "project", Name: strings.Repeat("โปรเจกต์ที่มีชื่อยาวมาก ", 8),
			}},
			Sessions: []desktopstate.SessionState{{
				ID: "session", ProjectID: "project", AgentID: controller.ProtonmanAgentID,
				Title: strings.Repeat("ตรวจสอบและปรับปรุง topbar ", 8),
			}},
		},
	}
	const mainWidth = 539 // 760dp window with the compact 220dp sidebar and divider.
	gtx, _, _ := layoutTestContext(mainWidth, 180)
	gtx.Constraints.Min.Y = 0
	dims := view.layoutMainTitleBar(gtx, snapshot, 760)
	if dims.Size.X != mainWidth {
		t.Fatalf("topbar width = %d, want %d", dims.Size.X, mainWidth)
	}
	if dims.Size.Y != 45 {
		t.Fatalf("topbar height = %d, want 44dp bar plus 1dp divider", dims.Size.Y)
	}
}

func TestConnectedStatusOpticallyCentersDotAndLabel(t *testing.T) {
	const width, height = 760, 120
	win, err := headless.NewWindow(width, height)
	if err != nil {
		t.Fatalf("headless.NewWindow failed: %v", err)
	}
	defer win.Release()
	view := New(NewTheme("mocha"), Bindings{})
	snapshot := responsiveLayoutSnapshot(false, false)
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(width, height)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	gtx.Constraints.Min.Y = 0
	if dims := view.layoutMainTitleBar(gtx, snapshot, width); dims.Size.Y != 45 {
		t.Fatalf("topbar height = %d, want 45", dims.Size.Y)
	}
	if err := win.Frame(gtx.Ops); err != nil {
		t.Fatalf("win.Frame failed: %v", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	if err := win.Screenshot(img); err != nil {
		t.Fatalf("win.Screenshot failed: %v", err)
	}

	surface := view.theme.Colors.Surface
	dotColor := view.theme.Colors.OnSuccessContainer
	minDotX, maxDotX, minDotY, maxDotY := width, -1, height, -1
	for y := 0; y < 44; y++ {
		for x := width / 2; x < width; x++ {
			c := img.RGBAAt(x, y)
			if absDiff(c.R, dotColor.R) <= 1 && absDiff(c.G, dotColor.G) <= 1 && absDiff(c.B, dotColor.B) <= 1 {
				minDotX = min(minDotX, x)
				maxDotX = max(maxDotX, x)
				minDotY = min(minDotY, y)
				maxDotY = max(maxDotY, y)
			}
		}
	}
	if maxDotX < 0 {
		t.Fatal("connected status dot was not rendered")
	}
	minTextY, maxTextY := height, -1
	for y := 0; y < 44; y++ {
		for x := maxDotX + 4; x < min(width, maxDotX+75); x++ {
			c := img.RGBAAt(x, y)
			if absDiff(c.R, surface.R) > 30 || absDiff(c.G, surface.G) > 30 || absDiff(c.B, surface.B) > 30 {
				minTextY = min(minTextY, y)
				maxTextY = max(maxTextY, y)
			}
		}
	}
	if maxTextY < 0 {
		t.Fatal("connected status label was not rendered")
	}
	dotCenter := (float64(minDotY) + float64(maxDotY)) / 2
	textCenter := (float64(minTextY) + float64(maxTextY)) / 2
	if diff := dotCenter - textCenter; diff < -2 || diff > 2 {
		t.Fatalf("connected dot center %.1f is offset from label center %.1f (rows %d..%d vs %d..%d)", dotCenter, textCenter, minDotY, maxDotY, minTextY, maxTextY)
	}
}

func absDiff(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}
