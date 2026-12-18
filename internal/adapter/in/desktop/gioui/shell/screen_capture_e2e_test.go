//go:build desktop || desktop_gio

package shell

import (
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/png"
	"os"
	"path/filepath"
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

// TestE2EScreenCapture renders the full desktop shell through a headless Gio
// window, captures framebuffer pixels, and verifies the frames are stable and
// non-blank. When PROTONMAN_CAPTURE_DIR is set the PNG captures are written
// there for visual review.
func TestE2EScreenCapture(t *testing.T) {
	wide := desktopCaptureSnapshot()
	wide.State.Sessions[0].Timeline = append(wide.State.Sessions[0].Timeline,
		desktopstate.TimelineItem{
			ID:   "a2",
			Kind: desktopstate.TimelineAssistant,
			Text: "```go\nfunc main() {\n\tfmt.Println(\"screen capture\")\n}\n```\n\n" +
				"Captured markdown with **bold**, `inline code`, and a [link](https://example.com).\n",
		},
	)
	streaming := desktopCaptureSnapshot()
	streaming.State.Sessions[0].Timeline = append(streaming.State.Sessions[0].Timeline,
		desktopstate.TimelineItem{
			ID:        "stream-1",
			Kind:      desktopstate.TimelineAssistant,
			Streaming: true,
			Text:      "Streaming **markdown** with `code` and a fenced block:\n\n```go\nfunc stream() {\n\treturn\n}\n```\n",
		},
	)
	var _ = controller.Snapshot{}

	cases := []struct {
		name        string
		snapshot    controller.Snapshot
		width       int
		height      int
		style       WindowChromeStyle
		hideSidebar bool
	}{
		{name: "wide", snapshot: wide, width: 1360, height: 800},
		{name: "compact", snapshot: wide, width: 900, height: 640},
		{name: "streaming", snapshot: streaming, width: 1360, height: 800},
		{name: "macos-wide", snapshot: wide, width: 1360, height: 800, style: WindowChromeMacOS},
		{name: "macos-compact", snapshot: wide, width: 900, height: 640, style: WindowChromeMacOS},
		{name: "macos-nosidebar", snapshot: wide, width: 1360, height: 800, style: WindowChromeMacOS, hideSidebar: true},
	}
	captureDir := os.Getenv("PROTONMAN_CAPTURE_DIR")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			win, err := headless.NewWindow(tc.width, tc.height)
			if err != nil {
				t.Skipf("headless window unavailable: %v", err)
			}
			defer win.Release()

			render := func() image.Image {
				view := New(NewTheme("mocha"), Bindings{})
				view.SetWindowChromeStyle(tc.style)
				if tc.hideSidebar {
					view.sidebarData.SetVisible(false)
				}
				var ops op.Ops
				var router input.Router
				gtx := layout.Context{
					Ops:         &ops,
					Constraints: layout.Exact(image.Pt(tc.width, tc.height)),
					Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
					Now:         time.Unix(1, 0),
					Source:      router.Source(),
				}
				view.Layout(gtx, tc.snapshot)
				if err := win.Frame(gtx.Ops); err != nil {
					t.Fatalf("win.Frame failed: %v", err)
				}
				img := image.NewRGBA(image.Rect(0, 0, tc.width, tc.height))
				if err := win.Screenshot(img); err != nil {
					t.Fatalf("win.Screenshot failed: %v", err)
				}
				return img
			}

			start := time.Now()
			first := render()
			firstDuration := time.Since(start)
			second := render()
			secondDuration := time.Since(start) - firstDuration

			firstHash := screenshotHash(first)
			secondHash := screenshotHash(second)
			if firstHash != secondHash {
				t.Fatalf("headless frames are not deterministic: %s != %s", firstHash, secondHash)
			}
			if !hasVisibleContrast(first) {
				t.Fatal("captured frame is blank")
			}
			t.Logf("%s capture: %dx%d first=%s warm=%s sha256=%s",
				tc.name, tc.width, tc.height, firstDuration.Round(time.Millisecond),
				secondDuration.Round(time.Millisecond), firstHash[:12])

			if captureDir != "" {
				if err := os.MkdirAll(captureDir, 0o755); err != nil {
					t.Fatalf("mkdir capture dir: %v", err)
				}
				path := filepath.Join(captureDir, "desktop-"+tc.name+".png")
				file, err := os.Create(path)
				if err != nil {
					t.Fatalf("create capture: %v", err)
				}
				if err := png.Encode(file, first); err != nil {
					file.Close()
					t.Fatalf("encode capture: %v", err)
				}
				if err := file.Close(); err != nil {
					t.Fatalf("close capture: %v", err)
				}
				t.Logf("saved %s", path)
			}
		})
	}
}

func screenshotHash(img image.Image) string {
	bounds := img.Bounds()
	hash := sha256.New()
	row := make([]byte, 0, bounds.Dx()*4)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		row = row[:0]
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			row = append(row, byte(r>>8), byte(g>>8), byte(b>>8), byte(a>>8))
		}
		_, _ = hash.Write(row)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func hasVisibleContrast(img image.Image) bool {
	bounds := img.Bounds()
	var first uint32
	varied := false
	for y := bounds.Min.Y; y < bounds.Max.Y && !varied; y += 7 {
		for x := bounds.Min.X; x < bounds.Max.X; x += 7 {
			r, g, b, _ := img.At(x, y).RGBA()
			value := (r << 16) | (g << 8) | b
			if first == 0 {
				first = value
				continue
			}
			if value != first {
				varied = true
				break
			}
		}
	}
	return varied
}
