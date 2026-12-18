//go:build desktop || desktop_gio

package shell

import (
	"image/color"
	"math"
	"testing"
	"time"
)

func TestConversationPaneCentersWideDropTargets(t *testing.T) {
	snapshot, session := layoutTestSession()
	sh := New(NewTheme("dark"), Bindings{})
	const width, height = 1920, 1080
	gtx, ops, router := layoutTestContext(width, height)
	dims := sh.layoutConversationPane(gtx, session, snapshot)
	if dims.Size.X != width {
		t.Fatalf("conversation pane width = %d, want %d", dims.Size.X, width)
	}
	router.Frame(ops)
	sh.RefreshExternalDropZones(gtx.Source)
	zones := sh.externalDropSnapshot.Load()
	if zones == nil || !zones.hasComposer {
		t.Fatalf("drop snapshot = %#v, want composer zone", zones)
	}
	center := zones.composer.Min.X + zones.composer.Dx()/2
	if absInt(center-width/2) > 2 {
		t.Fatalf("composer center = %d, want %d (wide conversation column must stay centered)", center, width/2)
	}
}

func TestExternalDropOverlayTransitionBounded(t *testing.T) {
	sh := New(NewTheme("dark"), Bindings{})
	gtx, _, _ := layoutTestContext(900, 700)
	start := time.Unix(10, 0)
	gtx.Now = start

	sh.externalDropActive = true
	if got := sh.externalDropOverlayProgress(gtx); got != 0 {
		t.Fatalf("enter start progress = %v, want 0", got)
	}
	gtx.Now = start.Add(externalDropEnterDuration / 2)
	if got := sh.externalDropOverlayProgress(gtx); got <= 0 || got >= 1 {
		t.Fatalf("enter mid progress = %v, want (0,1)", got)
	}
	gtx.Now = start.Add(externalDropEnterDuration)
	if got := sh.externalDropOverlayProgress(gtx); got != 1 {
		t.Fatalf("enter end progress = %v, want 1", got)
	}

	sh.externalDropActive = false
	exitStart := gtx.Now
	if got := sh.externalDropOverlayProgress(gtx); got != 1 {
		t.Fatalf("exit start progress = %v, want 1", got)
	}
	gtx.Now = exitStart.Add(externalDropExitDuration / 2)
	if got := sh.externalDropOverlayProgress(gtx); got <= 0 || got >= 1 {
		t.Fatalf("exit mid progress = %v, want (0,1)", got)
	}
	gtx.Now = exitStart.Add(externalDropExitDuration)
	if got := sh.externalDropOverlayProgress(gtx); got != 0 {
		t.Fatalf("exit end progress = %v, want 0", got)
	}
}

func TestExternalDropOverlayTextContrast(t *testing.T) {
	for _, mode := range []string{"mocha", "latte"} {
		t.Run(mode, func(t *testing.T) {
			sh := New(NewTheme(mode), Bindings{})
			c := sh.theme.Colors
			card := sh.dropCalloutSurface()
			hoverComposer := sh.composerDropSurface()
			pairs := []struct {
				name string
				fg   color.NRGBA
				bg   color.NRGBA
			}{
				{name: "callout title", fg: c.OnSurface, bg: card},
				{name: "callout subtitle", fg: c.OnSurfaceVariant, bg: card},
				{name: "composer hover text", fg: c.OnSurface, bg: hoverComposer},
				{name: "composer hover secondary", fg: c.OnSurfaceVariant, bg: hoverComposer},
			}
			for _, pair := range pairs {
				if ratio := dropTestContrastRatio(pair.fg, pair.bg); ratio < 4.5 {
					t.Fatalf("%s contrast %.2f is below 4.5", pair.name, ratio)
				}
			}
		})
	}
}

func dropTestContrastRatio(foreground, background color.NRGBA) float64 {
	light := math.Max(dropTestLuminance(foreground), dropTestLuminance(background))
	dark := math.Min(dropTestLuminance(foreground), dropTestLuminance(background))
	return (light + 0.05) / (dark + 0.05)
}

func dropTestLuminance(value color.NRGBA) float64 {
	channel := func(v uint8) float64 {
		c := float64(v) / 255
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(value.R) + 0.7152*channel(value.G) + 0.0722*channel(value.B)
}
