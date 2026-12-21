//go:build desktop || desktop_gio

package uikit

import (
	"image"
	"image/color"
	"math"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
)

// iconStrokeWidthDp keeps glyph stroke weight proportional across sizes while
// staying legible at small action sizes. All glyphs are drawn on a 24-unit grid.
const (
	iconStrokeWidthDp = 1.6
	iconGridUnits     = 24.0
)

// iconCallCache replays recorded icon ops instead of rebuilding the vector
// path (MoveTo/LineTo/ArcTo subdivision) on every call — icons render several
// times per visible item per frame. Keyed by every input the recorded ops
// depend on: kind, pixel size, stroke width, and color. Confined to the Gio
// layout goroutine like the shell's other caches; cleared wholesale if the
// key space ever grows past the cap.
type iconCallKey struct {
	kind  IconKind
	px    int
	width float32
	color color.NRGBA
}

type iconCall struct {
	ops  op.Ops
	call op.CallOp
}

var iconCallCache = make(map[iconCallKey]*iconCall)

func LayoutActionIcon(gtx layout.Context, kind IconKind, size unit.Dp, color color.NRGBA) layout.Dimensions {
	px := gtx.Dp(size)
	gtx.Constraints.Min = image.Pt(px, px)
	gtx.Constraints.Max = image.Pt(px, px)
	width := float32(gtx.Dp(iconStrokeWidthDp))
	if px > 0 {
		minWidth := float32(px) * 0.0625
		if width < minWidth {
			width = minWidth
		}
		if width < 1 {
			width = 1
		}
	}
	key := iconCallKey{kind: kind, px: px, width: width, color: color}
	entry, ok := iconCallCache[key]
	if !ok {
		if len(iconCallCache) >= 1024 {
			clear(iconCallCache)
		}
		entry = &iconCall{}
		record := op.Record(&entry.ops)
		path := desktopIconPath(&entry.ops, kind, float32(px))
		if kind == KindKebab {
			paint.FillShape(&entry.ops, color, clip.Outline{Path: path}.Op())
		} else {
			paint.FillShape(&entry.ops, color, clip.Stroke{Path: path, Width: width}.Op())
		}
		entry.call = record.Stop()
		iconCallCache[key] = entry
	}
	entry.call.Add(gtx.Ops)
	return layout.Dimensions{Size: image.Pt(px, px)}
}

type iconPainter struct {
	path *clip.Path
	unit float32
}

func (g iconPainter) pt(x, y float32) f32.Point {
	return f32.Pt(x*g.unit, y*g.unit)
}

func (g iconPainter) move(x, y float32) {
	g.path.MoveTo(g.pt(x, y))
}

func (g iconPainter) lineTo(x, y float32) {
	g.path.LineTo(g.pt(x, y))
}

func (g iconPainter) line(x1, y1, x2, y2 float32) {
	g.move(x1, y1)
	g.lineTo(x2, y2)
}

func (g iconPainter) quadTo(cx, cy, x, y float32) {
	g.path.QuadTo(g.pt(cx, cy), g.pt(x, y))
}

func (g iconPainter) close() {
	g.path.Close()
}

func (g iconPainter) circle(cx, cy, radius float32) {
	center := g.pt(cx, cy)
	g.path.MoveTo(g.pt(cx+radius, cy))
	g.path.ArcTo(center, center, 6.283185)
	g.close()
}

func (g iconPainter) arc(cx, cy, radius, startAngle, sweep float32) {
	startX := cx + radius*float32(math.Cos(float64(startAngle)))
	startY := cy + radius*float32(math.Sin(float64(startAngle)))
	g.path.MoveTo(g.pt(startX, startY))
	center := g.pt(cx, cy)
	g.path.ArcTo(center, center, sweep)
}

func (g iconPainter) roundedRect(x1, y1, x2, y2, radius float32) {
	g.move(x1+radius, y1)
	g.lineTo(x2-radius, y1)
	g.quadTo(x2, y1, x2, y1+radius)
	g.lineTo(x2, y2-radius)
	g.quadTo(x2, y2, x2-radius, y2)
	g.lineTo(x1+radius, y2)
	g.quadTo(x1, y2, x1, y2-radius)
	g.lineTo(x1, y1+radius)
	g.quadTo(x1, y1, x1+radius, y1)
	g.close()
}

func desktopIconPath(ops *op.Ops, kind IconKind, size float32) clip.PathSpec {
	var path clip.Path
	path.Begin(ops)
	g := iconPainter{path: &path, unit: size / iconGridUnits}

	switch kind {
	case KindSidebar, KindInspector:
		g.roundedRect(3.5, 4.5, 20.5, 19.5, 2.4)
		divider := float32(9.5)
		if kind == KindInspector {
			divider = 14.5
		}
		g.line(divider, 4.5, divider, 19.5)
	case KindSearch:
		g.circle(10.5, 10.5, 6.5)
		g.line(15.1, 15.1, 20.5, 20.5)
	case KindFilter:
		g.line(3, 8.6, 21, 8.6)
		g.line(7, 14.1, 17, 14.1)
		g.line(10, 17.9, 14, 17.9)
	case KindImage:
		g.roundedRect(3.5, 4.5, 20.5, 19.5, 2.4)
		g.line(4.8, 16.2, 9.4, 11.4)
		g.line(9.4, 11.4, 13, 14.8)
		g.line(13, 14.8, 16.2, 11.6)
		g.line(16.2, 11.6, 19.8, 15.4)
		g.circle(8.4, 9, 1.5)
	case KindAdd:
		g.line(12, 5, 12, 19)
		g.line(5, 12, 19, 12)
	case KindSend:
		g.move(4, 11.4)
		g.lineTo(20, 4.2)
		g.lineTo(17.2, 19.8)
		g.lineTo(12.6, 14.4)
		g.close()
		g.line(12.6, 14.4, 20, 4.2)
	case KindStop:
		g.roundedRect(6.5, 6.5, 17.5, 17.5, 2)
	case KindClose:
		g.line(6.5, 6.5, 17.5, 17.5)
		g.line(17.5, 6.5, 6.5, 17.5)
	case KindChevronDown:
		g.move(6, 9)
		g.lineTo(12, 15)
		g.lineTo(18, 9)
	case KindChevronLeft:
		g.move(15, 6)
		g.lineTo(9, 12)
		g.lineTo(15, 18)
	case KindChevronRight:
		g.move(9, 6)
		g.lineTo(15, 12)
		g.lineTo(9, 18)
	case KindChevronUp:
		g.move(6, 15)
		g.lineTo(12, 9)
		g.lineTo(18, 15)
	case KindMaximize:
		// Diagonal arrows expanding toward the top-right and bottom-left corners.
		g.move(13.5, 10.5)
		g.lineTo(20, 4)
		g.move(15, 4.5)
		g.lineTo(20, 4.5)
		g.lineTo(20, 9.5)
		g.move(10.5, 13.5)
		g.lineTo(4, 20)
		g.move(9, 19.5)
		g.lineTo(4, 19.5)
		g.lineTo(4, 14.5)
	case KindRestore:
		// Diagonal arrows collapsing back toward the panel center.
		g.move(4.5, 19.5)
		g.lineTo(9.5, 14.5)
		g.move(4.5, 14.5)
		g.lineTo(9.5, 14.5)
		g.lineTo(9.5, 19.5)
		g.move(19.5, 4.5)
		g.lineTo(14.5, 9.5)
		g.move(19.5, 9.5)
		g.lineTo(14.5, 9.5)
		g.lineTo(14.5, 4.5)
	case KindKebab:
		g.circle(12, 6.5, 1.6)
		g.circle(12, 12, 1.6)
		g.circle(12, 17.5, 1.6)
	case KindStar:
		g.move(12, 3.6)
		g.lineTo(14.4, 9.2)
		g.lineTo(20.1, 9.8)
		g.lineTo(15.8, 13.8)
		g.lineTo(17.1, 19.8)
		g.lineTo(12, 16.7)
		g.lineTo(6.9, 19.8)
		g.lineTo(8.2, 13.8)
		g.lineTo(3.9, 9.8)
		g.lineTo(9.6, 9.2)
		g.close()
	case KindSettings:
		g.line(3.5, 7.5, 6.6, 7.5)
		g.circle(9, 7.5, 2.4)
		g.line(11.4, 7.5, 20.5, 7.5)
		g.line(3.5, 16.5, 12.6, 16.5)
		g.circle(15, 16.5, 2.4)
		g.line(17.4, 16.5, 20.5, 16.5)
	case KindCompose:
		g.move(12, 4.5)
		g.lineTo(6.5, 4.5)
		g.quadTo(4.5, 4.5, 4.5, 6.5)
		g.lineTo(4.5, 17.5)
		g.quadTo(4.5, 19.5, 6.5, 19.5)
		g.lineTo(17.5, 19.5)
		g.quadTo(19.5, 19.5, 19.5, 17.5)
		g.lineTo(19.5, 12)
		g.move(10.2, 16.8)
		g.lineTo(10.8, 14.2)
		g.lineTo(17.2, 7.8)
		g.lineTo(19.2, 9.8)
		g.lineTo(12.8, 16.2)
		g.close()
		g.line(15.8, 9.2, 17.8, 11.2)
	case KindEdit:
		g.move(4, 20)
		g.lineTo(4.8, 15.6)
		g.lineTo(15.4, 5)
		g.lineTo(19, 8.6)
		g.lineTo(8.4, 19.2)
		g.close()
		g.line(13.8, 6.6, 17.4, 10.2)
	case KindFolder:
		g.move(3.5, 6)
		g.lineTo(9.2, 6)
		g.lineTo(11.2, 8.8)
		g.lineTo(20.5, 8.8)
		g.lineTo(20.5, 19.5)
		g.lineTo(3.5, 19.5)
		g.close()
	case KindArchive:
		g.roundedRect(3.5, 4.5, 20.5, 9.5, 1.6)
		g.move(5.5, 9.5)
		g.lineTo(5.5, 17.5)
		g.quadTo(5.5, 19.5, 7.5, 19.5)
		g.lineTo(16.5, 19.5)
		g.quadTo(18.5, 19.5, 18.5, 17.5)
		g.lineTo(18.5, 9.5)
		g.line(9.5, 13.8, 14.5, 13.8)
	case KindDiscord:
		g.move(5.5, 7.5)
		g.lineTo(18.5, 7.5)
		g.lineTo(20, 16)
		g.lineTo(16.8, 14.4)
		g.lineTo(14.5, 16.5)
		g.lineTo(12.8, 14.8)
		g.lineTo(11.2, 14.8)
		g.lineTo(9.5, 16.5)
		g.lineTo(7.2, 14.4)
		g.lineTo(4, 16)
		g.close()
		g.line(9, 10.6, 9, 12)
		g.line(15, 10.6, 15, 12)
	case KindBrandLogo:
		g.move(5.5, 18.5)
		g.lineTo(5.5, 5.5)
		g.lineTo(15.5, 5.5)
		g.lineTo(15.5, 12)
		g.lineTo(5.5, 12)
		g.close()
		g.line(9, 8.8, 12.5, 8.8)
		g.line(9, 14.8, 13.5, 14.8)
		g.line(9, 16.8, 12.5, 16.8)
	case KindTerminal:
		g.move(4.5, 6.5)
		g.lineTo(10.5, 12)
		g.lineTo(4.5, 17.5)
		g.line(12.8, 17.5, 20, 17.5)
	case KindCheck:
		g.move(4.5, 12.5)
		g.lineTo(9.5, 17.5)
		g.lineTo(19.5, 6.5)
	case KindCopy:
		g.roundedRect(9, 3.5, 20.5, 15, 2.3)
		g.move(15, 20.5)
		g.lineTo(6.5, 20.5)
		g.quadTo(4.2, 20.5, 4.2, 18.2)
		g.lineTo(4.2, 8.5)
	case KindTrash:
		g.line(4, 6.5, 20, 6.5)
		g.move(9, 6.5)
		g.lineTo(9, 4.5)
		g.lineTo(15, 4.5)
		g.lineTo(15, 6.5)
		g.move(6, 6.5)
		g.lineTo(7, 19.5)
		g.lineTo(17, 19.5)
		g.lineTo(18, 6.5)
		g.line(10.2, 10.5, 10.7, 16.5)
		g.line(13.8, 10.5, 13.3, 16.5)
	case KindInfo:
		g.circle(12, 12, 8.5)
		g.circle(12, 7.5, 0.9)
		g.line(12, 11, 12, 16.5)
	case KindQuestion:
		// Broken circular agent prompt ring with a question mark, matching the
		// Antigravity question card glyph (the host overlays the accent dot).
		g.arc(12, 12, 8.4, -0.75, 5.6)
		g.move(9.5, 9.6)
		g.quadTo(9.8, 7.2, 12.0, 7.2)
		g.quadTo(14.6, 7.2, 14.6, 9.4)
		g.quadTo(14.6, 10.8, 13.2, 11.8)
		g.quadTo(12.1, 12.5, 12.1, 14.1)
		g.lineTo(12.1, 14.7)
		g.circle(12.1, 17.2, 0.85)
	case KindBolt:
		g.move(13.5, 3)
		g.lineTo(5.5, 13.5)
		g.lineTo(11, 13.5)
		g.lineTo(10.5, 21)
		g.lineTo(18.5, 10.5)
		g.lineTo(13, 10.5)
		g.close()
	case KindWarning:
		g.move(12, 4.2)
		g.lineTo(21, 19.5)
		g.lineTo(3, 19.5)
		g.close()
		g.line(12, 9.5, 12, 14)
		g.circle(12, 17, 0.9)
	case KindEye:
		g.move(3, 12)
		g.quadTo(12, 2.5, 21, 12)
		g.quadTo(12, 21.5, 3, 12)
		g.close()
		g.circle(12, 12, 3)
	case KindEyeOff:
		g.move(3, 12)
		g.quadTo(7.2, 7.2, 12, 6.8)
		g.quadTo(16.8, 7.2, 21, 12)
		g.quadTo(16.8, 16.8, 12, 17.2)
		g.quadTo(7.2, 16.8, 3, 12)
		g.close()
		g.circle(12, 12, 3)
		g.line(4, 4, 20, 20)
	case KindMinimize:
		g.line(6, 16.5, 18, 16.5)
	case KindWindowMaximize:
		g.roundedRect(6, 6, 18, 18, 1.5)
	case KindWindowRestore:
		g.roundedRect(7, 9, 18, 20, 1.5)
		g.move(10, 9)
		g.lineTo(10, 6)
		g.lineTo(21, 6)
		g.lineTo(21, 17)
		g.lineTo(18, 17)
	case KindHome:
		g.move(3.5, 11.2)
		g.lineTo(12, 4.2)
		g.lineTo(20.5, 11.2)
		g.move(5.8, 9.4)
		g.lineTo(5.8, 19.5)
		g.lineTo(18.2, 19.5)
		g.lineTo(18.2, 9.4)
		g.move(9.8, 19.5)
		g.lineTo(9.8, 14.2)
		g.lineTo(14.2, 14.2)
		g.lineTo(14.2, 19.5)
	case KindClock:
		g.circle(12, 12, 8.5)
		g.line(12, 7.2, 12, 12)
		g.line(12, 12, 15.4, 14.2)
	case KindServer:
		g.roundedRect(3, 4, 21, 10, 1.8)
		g.roundedRect(3, 14, 21, 20, 1.8)
		g.circle(7, 7, 0.8)
		g.circle(7, 17, 0.8)
	case KindFolderOpen:
		g.move(3, 17.5)
		g.lineTo(3, 7)
		g.quadTo(3, 5.2, 4.8, 5.2)
		g.lineTo(9.2, 5.2)
		g.lineTo(11.2, 7.5)
		g.lineTo(19, 7.5)
		g.quadTo(20.5, 7.5, 20.5, 9)
		g.lineTo(20.5, 10.5)
		g.move(3, 17.5)
		g.lineTo(5.2, 11.2)
		g.lineTo(21, 11.2)
		g.lineTo(19, 18.2)
		g.quadTo(18.6, 19.2, 17.4, 19.2)
		g.lineTo(4.6, 19.2)
		g.quadTo(3, 19.2, 3, 17.5)
	case KindFolderPlus:
		g.move(3, 7.2)
		g.quadTo(3, 5.2, 5, 5.2)
		g.lineTo(9.5, 5.2)
		g.lineTo(11.5, 7.4)
		g.lineTo(19, 7.4)
		g.quadTo(21, 7.4, 21, 9.4)
		g.lineTo(21, 17.2)
		g.quadTo(21, 19.2, 19, 19.2)
		g.lineTo(5, 19.2)
		g.quadTo(3, 19.2, 3, 17.2)
		g.close()
		g.line(12, 10.6, 12, 16)
		g.line(9.3, 13.3, 14.7, 13.3)
	case KindLock:
		g.roundedRect(5, 11, 19, 20.5, 2)
		g.arc(12, 10.5, 3.8, 3.14159, 6.28318)
	case KindSliders:
		g.line(4, 6.5, 13, 6.5)
		g.line(17, 6.5, 20, 6.5)
		g.line(15, 4.5, 15, 8.5)
		g.line(4, 12, 8, 12)
		g.line(12, 12, 20, 12)
		g.line(10, 10, 10, 14)
		g.line(4, 17.5, 14, 17.5)
		g.line(18, 17.5, 20, 17.5)
		g.line(16, 15.5, 16, 19.5)
	}
	return path.End()
}
