//go:build desktop || desktop_gio

package imageviewer

import (
	"image"
	"image/color"
	"strings"
	"testing"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

func testViewerChrome(labels *[]string) uikit.Chrome {
	theme := material.NewTheme()
	return uikit.Chrome{
		Colors:   uikit.ColorsForMode("mocha"),
		Material: theme,
		Label: func(gtx layout.Context, value string, size unit.Sp, weight font.Weight, tint color.NRGBA, maxLines int) layout.Dimensions {
			*labels = append(*labels, value)
			macro := op.Record(gtx.Ops)
			paint.ColorOp{Color: tint}.Add(gtx.Ops)
			return widget.Label{MaxLines: maxLines}.Layout(gtx, theme.Shaper, font.Font{Weight: weight}, size, value, macro.Stop())
		},
		ActionIcon: func(gtx layout.Context, _ uikit.Icon, size unit.Dp, _ color.NRGBA) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(gtx.Dp(size), gtx.Dp(size))}
		},
		RoundedSurface: func(gtx layout.Context, _ unit.Dp, _ color.NRGBA, content layout.Widget) layout.Dimensions {
			return content(gtx)
		},
		BorderSurface: func(gtx layout.Context, _ unit.Dp, _ color.NRGBA, _ color.NRGBA, _ int, content layout.Widget) layout.Dimensions {
			return content(gtx)
		},
		MonoFont: func(weight font.Weight) font.Font { return font.Font{Weight: weight} },
	}
}

func testImageOp() paint.ImageOp {
	img := image.NewRGBA(image.Rect(0, 0, 16, 10))
	img.Set(1, 1, color.NRGBA{R: 240, G: 200, B: 120, A: 255})
	return paint.NewImageOp(img)
}

func viewerTestContext() layout.Context {
	var ops op.Ops
	return layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(1200, 800)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
	}
}

func TestImageViewerRendersMetadataAndDispatchesActions(t *testing.T) {
	comp := New()
	var labels []string
	var closed, next, prev, fit, rotated, selected, opened, copied, removed int
	input := Input{
		Chrome: testViewerChrome(&labels),
		Items: []Item{
			{
				ID: "img-1", Name: "mocha.png", Path: "/tmp/mocha.png",
				Width: 1600, Height: 1000, SizeBytes: 158720, MIME: "image/png", Format: "PNG",
				Source: "Composer attachment", SessionName: "Compare visual diffs",
				Image: testImageOp(), HasImage: true,
			},
			{ID: "img-2", Name: "latte.png", Path: "/tmp/latte.png", Width: 800, Height: 600, Format: "PNG"},
		},
		Index: 0, Zoom: 1, CanRemove: true,
		OnClose:    func() { closed++ },
		OnNext:     func() { next++ },
		OnPrev:     func() { prev++ },
		OnFit:      func() { fit++ },
		OnRotate:   func() { rotated++ },
		OnSelect:   func(index int) { selected = index },
		OnZoomIn:   func() {},
		OnZoomOut:  func() {},
		OnOpen:     func() { opened++ },
		OnCopyPath: func() { copied++ },
		OnRemove:   func() { removed++ },
	}
	layoutOnce := func() layout.Dimensions {
		return comp.Layout(viewerTestContext(), input)
	}
	if dims := layoutOnce(); dims.Size.X != 1200 || dims.Size.Y != 800 {
		t.Fatalf("viewer dims = %v", dims.Size)
	}
	joined := strings.Join(labels, "\n")
	for _, want := range []string{"mocha.png", "Image 1 of 2 · Composer attachment", "1600 × 1000", "155 KB", "PNG", "Compare visual diffs", "100%"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("labels missing %q:\n%s", want, joined)
		}
	}

	comp.nextButton.Click()
	layoutOnce()
	comp.fitButton.Click()
	layoutOnce()
	comp.rotateButton.Click()
	layoutOnce()
	comp.openButton.Click()
	layoutOnce()
	comp.copyPathButton.Click()
	layoutOnce()
	comp.removeButton.Click()
	layoutOnce()
	// Select the second filmstrip item.
	comp.filmButton(1).Click()
	layoutOnce()
	// At index 1, Prev and Close are rendered.
	input.Index = 1
	layoutOnce()
	comp.prevButton.Click()
	layoutOnce()
	comp.closeButton.Click()
	layoutOnce()

	if next != 1 || fit != 1 || rotated != 1 || opened != 1 || copied != 1 || removed != 1 || prev != 1 || closed != 1 || selected != 1 {
		t.Fatalf("actions next=%d fit=%d rotate=%d open=%d copy=%d remove=%d prev=%d close=%d select=%d",
			next, fit, rotated, opened, copied, removed, prev, closed, selected)
	}
}

func TestImageViewerDisablesUnavailableActionsAndSingleItemNavigation(t *testing.T) {
	comp := New()
	var labels []string
	opened, copied, removed := 0, 0, 0
	input := Input{
		Chrome: testViewerChrome(&labels),
		Items:  []Item{{Name: "missing.png", Width: 0, Height: 0, SizeBytes: 0}},
		Index:  0,
		OnOpen: func() { opened++ }, OnCopyPath: func() { copied++ }, OnRemove: func() { removed++ },
	}
	comp.Layout(viewerTestContext(), input)
	comp.openButton.Click()
	comp.copyPathButton.Click()
	comp.removeButton.Click()
	comp.Layout(viewerTestContext(), input)
	if opened != 0 || copied != 0 || removed != 0 {
		t.Fatalf("disabled actions fired open=%d copy=%d remove=%d", opened, copied, removed)
	}
	joined := strings.Join(labels, "\n")
	if !strings.Contains(joined, "—") {
		t.Fatalf("missing metadata did not use placeholder: %s", joined)
	}
}
