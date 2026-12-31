//go:build desktop_mygo

package mygoui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func makeGradientPNG(t *testing.T, w, h int) (string, int64) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{
				R: uint8(40 + x*180/max(1, w)),
				G: uint8(60 + y*140/max(1, h)),
				B: uint8(190 - x*60/max(1, w)),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "Screenshot 2569-12-27 at 17.24.26.png")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p, int64(buf.Len())
}

func TestStripAttachedMarkerAndFormatBytes(t *testing.T) {
	atts := []model.AttachmentView{{ID: "1", Name: "shot.png"}}
	if got := stripAttachedMarker("[Attached: shot.png]", atts); got != "" {
		t.Fatalf("expected empty after stripping marker-only text, got %q", got)
	}
	if got := stripAttachedMarker("Look at this bug\n[Attached: shot.png]", atts); got != "Look at this bug" {
		t.Fatalf("expected prompt text kept, got %q", got)
	}
	if got := stripAttachedMarker("[Attached: unrelated.txt]", atts); got != "[Attached: unrelated.txt]" {
		t.Fatalf("unrelated marker must be preserved, got %q", got)
	}
	if got := formatBytesShort(512); got != "512 B" {
		t.Fatalf("got %q", got)
	}
	if got := formatBytesShort(2048); got != "2 KB" {
		t.Fatalf("got %q", got)
	}
	if got := formatBytesShort(2 * 1024 * 1024); got != "2.0 MB" {
		t.Fatalf("got %q", got)
	}
}

func TestTimelineUserAttachmentThumbnailAndNoDuplicateMarker(t *testing.T) {
	imgPath, imgSize := makeGradientPNG(t, 640, 400)
	fc := newFakeController(t.TempDir())
	fc.snap.State.Sessions[0].Timeline = []desktopstate.TimelineItem{
		{
			Kind: desktopstate.TimelineUser,
			ID:   "u-img-only",
			Text: "[Attached: Screenshot 2569-12-27 at 17.24.26.png]",
			Attachments: []desktopstate.AttachmentState{
				{
					ID:        "att-shot",
					Name:      "Screenshot 2569-12-27 at 17.24.26.png",
					Path:      imgPath,
					Width:     640,
					Height:    400,
					SizeBytes: imgSize,
					MIME:      "image/png",
				},
			},
		},
		{
			Kind:   desktopstate.TimelineTool,
			ID:     "tool-1",
			Title:  "Edit timeline.go",
			Status: "completed",
			Text:   "--- a/timeline.go\n+++ b/timeline.go\n@@ -1,3 +1,5 @@\n-chip\n+thumbnail\n+caption\n+clean",
		},
		{
			Kind:   desktopstate.TimelineSubagent,
			ID:     "sa-1",
			Title:  "Inspect attachment thumbnail rendering",
			Status: "completed",
			Text:   "Replaced text-only pill with rounded thumbnail preview and removed duplicate marker line.",
		},
		{
			Kind: desktopstate.TimelineAssistant,
			ID:   "a-resp",
			Text: "I see the screenshot clearly. Removed the duplicate `[Attached: ...]` line and switched to a rounded thumbnail preview.",
		},
		{
			Kind:   desktopstate.TimelineStatus,
			ID:     "s-warn",
			Title:  "Warning",
			Text:   "1 image was resized before sending.",
			Status: "warning",
		},
	}
	st := newAppStore(fc, "mocha", nil)
	st.activeView.Set("session")
	st.syncNow()

	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(st.tokens.Get().Surface)).Children(func() {
			renderTimeline(st)
		})
	}, 900, 720)
	tt.SetScale(2)
	tt.Frame()

	if tt.HasText("[Attached: Screenshot 2569-12-27 at 17.24.26.png]") {
		t.Fatal("redundant [Attached: ...] marker must not appear in user bubble")
	}
	if !tt.HasText("Screenshot 2569-12-27 at 17.24.26.png") {
		t.Fatal("expected filename caption under thumbnail")
	}
	if !tt.HasText("640x400") {
		t.Fatal("expected image dimensions metadata under thumbnail")
	}

	if out := os.Getenv("PROTONMAN_CAPTURE_TIMELINE"); out != "" {
		img := tt.Image()
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
