//go:build desktop || desktop_gio

package shell

import (
	"image"
	"testing"

	"gioui.org/layout"
	"gioui.org/unit"
)

func TestClampCornerRadiusPxBoundsFullRadius(t *testing.T) {
	gtx := layout.Context{Metric: unit.Metric{PxPerDp: 2, PxPerSp: 2}}
	if got := clampCornerRadiusPx(gtx, 9999, image.Pt(28, 28)); got != 14 {
		t.Fatalf("clampCornerRadiusPx full radius on 28px box = %d, want 14", got)
	}
	if got := clampCornerRadiusPx(gtx, 9999, image.Pt(80, 8)); got != 4 {
		t.Fatalf("clampCornerRadiusPx full radius on pill = %d, want 4", got)
	}
	if got := clampCornerRadiusPx(gtx, 8, image.Pt(80, 80)); got != 16 {
		t.Fatalf("clampCornerRadiusPx fixed radius = %d, want 16", got)
	}
	if got := clampCornerRadiusPx(gtx, 9999, image.Point{}); got != 0 {
		t.Fatalf("clampCornerRadiusPx empty size = %d, want 0", got)
	}
	if got := cornerRadiusDp(gtx, 9999, image.Pt(28, 28)); got != unit.Dp(7) {
		t.Fatalf("cornerRadiusDp full radius at 2 px/dp = %v, want 7dp", got)
	}
}
