//go:build desktop || desktop_gio

package shell

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	_ "golang.org/x/image/tiff"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
)

func TestPrepareComposerImagePathBatchCollectsPartialFailures(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.png")
	writeComposerTestPNG(t, good)
	notImage := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(notImage, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing.png")

	result := prepareComposerImagePathBatch([]string{good, notImage, missing, good}, false)
	if len(result.attachments) != 1 || result.attachments[0].Name != "good.png" {
		t.Fatalf("attachments = %#v, want one good.png", result.attachments)
	}
	if len(result.failures) != 2 {
		t.Fatalf("failures = %#v, want 2", result.failures)
	}
	summary := summarizeComposerImageFailures(1, result.failures)
	if !strings.Contains(summary, "attached 1") || !strings.Contains(summary, "unsupported image: notes.txt") {
		t.Fatalf("summary = %q", summary)
	}
}

func TestParseURIListPaths(t *testing.T) {
	payload := "# comment\r\n" +
		"file:///tmp/one%20image.png\r\n" +
		"https://example.com/picture.png\n" +
		"\n" +
		"file://localhost/tmp/two.png\n"
	paths := parseURIListPaths([]byte(payload))
	want := []string{"/tmp/one image.png", "/tmp/two.png"}
	if len(paths) != len(want) {
		t.Fatalf("paths = %#v, want %#v", paths, want)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Fatalf("paths[%d] = %q, want %q", i, paths[i], want[i])
		}
	}
	// GNOME's x-special/gnome-copied-files format prefixes URIs with copy/cut.
	gnome := []byte("copy\nfile:///tmp/gnome%20image.png\n")
	if got := parseURIListPaths(gnome); len(got) != 1 || got[0] != "/tmp/gnome image.png" {
		t.Fatalf("gnome paths = %#v, want /tmp/gnome image.png", got)
	}
}

func TestComposerClipboardClassificationPrecedence(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "file.png")
	rawPath := filepath.Join(dir, "raw.png")
	writeComposerTestPNG(t, filePath)
	writeComposerTestPNG(t, rawPath)
	notImage := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(notImage, []byte("notes"), 0o600); err != nil {
		t.Fatal(err)
	}

	sh := New(NewTheme("light"), Bindings{})
	sh.readClipboardFilePaths = func() ([]string, error) { return []string{filePath}, nil }
	sh.readClipboardImage = func() (string, bool, error) { return rawPath, false, nil }
	sh.readClipboardText = func() string { return "text" }
	if content := sh.defaultReadComposerClipboardContent(); content.kind != composerClipboardFiles || len(content.paths) != 1 {
		t.Fatalf("mixed classification = %#v, want image files", content)
	}

	sh.readClipboardFilePaths = func() ([]string, error) { return []string{notImage}, nil }
	if content := sh.defaultReadComposerClipboardContent(); content.kind != composerClipboardImageTemp || content.tempPath != rawPath {
		t.Fatalf("unsupported file list classification = %#v, want raw image", content)
	}

	sh.readClipboardImage = func() (string, bool, error) { return "", false, nil }
	if content := sh.defaultReadComposerClipboardContent(); content.kind != composerClipboardText || content.text != "text" {
		t.Fatalf("unsupported file list fallback = %#v, want text", content)
	}

	sh.readClipboardFilePaths = func() ([]string, error) { return nil, nil }
	if content := sh.defaultReadComposerClipboardContent(); content.kind != composerClipboardText || content.text != "text" {
		t.Fatalf("plain text classification = %#v, want text", content)
	}
}

func TestComposerImageTaskDiscardsResultAfterSessionSwitch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "temp.png")
	writeComposerTestPNG(t, path)

	sh := New(NewTheme("light"), Bindings{})
	sh.activeSessionID = "session-a"
	sh.activeSessionAgentID = controller.ProtonmanAgentID
	sh.startComposerImageTask(func() composerImageTaskResult {
		return prepareComposerImagePathBatch([]string{path}, true)
	})
	sh.activeSessionID = "session-b"
	waitForComposerImageTask(t, sh)
	if len(sh.composerImages) != 0 {
		t.Fatalf("stale session attachments = %#v, want none", sh.composerImages)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("stale session temp image remains on disk: %v", err)
	}
}

func TestComposerImageJobQueueBound(t *testing.T) {
	sh := New(NewTheme("light"), Bindings{})
	// One job runs immediately; the queue bound applies to waiting jobs.
	for range maxQueuedComposerImageJobs + 2 {
		sh.startComposerImageTask(func() composerImageTaskResult { return composerImageTaskResult{} })
	}
	if sh.composerError != "too many image operations" {
		t.Fatalf("queue overflow error = %q", sh.composerError)
	}
	waitForComposerImageTask(t, sh)
}

func TestComposerExternalDropPolicyAndPayloads(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "dropped.png")
	writeComposerTestPNG(t, filePath)
	var pngData bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 4, 3))
	for y := 0; y < 3; y++ {
		for x := 0; x < 4; x++ {
			img.Set(x, y, color.NRGBA{R: 200, G: 40, B: 80, A: 255})
		}
	}
	if err := png.Encode(&pngData, img); err != nil {
		t.Fatal(err)
	}
	var jpegData bytes.Buffer
	if err := jpeg.Encode(&jpegData, img, nil); err != nil {
		t.Fatal(err)
	}

	snapshot := desktopCaptureSnapshot()
	session := snapshot.State.Sessions[0]
	sh := New(NewTheme("light"), Bindings{})
	sh.activeSessionID = session.ID
	sh.activeSessionAgentID = session.AgentID

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Constraints{Min: image.Pt(700, 0), Max: image.Pt(700, 500)},
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	sh.layoutComposer(gtx, session, snapshot)
	router.Frame(gtx.Ops)
	sh.publishExternalDropZones(gtx.Source)
	snap := sh.externalDropSnapshot.Load()
	if snap == nil || !snap.enabled || !snap.hasComposer {
		t.Fatalf("drop snapshot = %#v, want enabled composer bounds", snap)
	}
	inside := f32.Pt(float32(snap.composer.Min.X+snap.composer.Dx()/2), float32(snap.composer.Min.Y+snap.composer.Dy()/2))
	if got := sh.ExternalDropMIMEType(inside, []string{"image/png", "text/uri-list"}); got != "text/uri-list" {
		t.Fatalf("inside drop MIME = %q, want text/uri-list", got)
	}
	outside := f32.Pt(float32(snap.composer.Max.X+20), float32(snap.composer.Min.Y))
	if got := sh.ExternalDropMIMEType(outside, []string{"text/uri-list"}); got != "" {
		t.Fatalf("outside drop MIME = %q, want rejection", got)
	}
	if got := sh.ExternalDropMIMEType(inside, []string{"application/pdf"}); got != "" {
		t.Fatalf("unsupported drop MIME = %q, want rejection", got)
	}

	fileURL := (&url.URL{Scheme: "file", Path: filePath}).String()
	sh.HandleExternalDrop("text/uri-list", []byte(fileURL), nil)
	waitForComposerImageTask(t, sh)
	if len(sh.composerImages) != 1 || sh.composerImages[0].Name != "dropped.png" || sh.composerImages[0].Temp {
		t.Fatalf("file drop attachments = %#v", sh.composerImages)
	}

	// Dropped raw images are validated and transcoded into a temp PNG.
	sh.HandleExternalDrop("image/jpeg", jpegData.Bytes(), nil)
	waitForComposerImageTask(t, sh)
	if len(sh.composerImages) != 2 || !sh.composerImages[1].Temp {
		t.Fatalf("raw image drop attachments = %#v", sh.composerImages)
	}
	dropTemp := sh.composerImages[1].Path
	if data, err := os.ReadFile(dropTemp); err != nil {
		t.Fatal(err)
	} else if _, format, err := image.DecodeConfig(bytes.NewReader(data)); err != nil || format != "png" {
		t.Fatalf("dropped jpeg temp = format %q err %v, want png", format, err)
	}

	// Unsupported files in a URI list produce a concise partial error.
	notes := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(notes, []byte("notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	sh.HandleExternalDrop("text/uri-list", []byte((&url.URL{Scheme: "file", Path: notes}).String()), nil)
	waitForComposerImageTask(t, sh)
	if !strings.Contains(sh.composerError, "unsupported image: notes.txt") {
		t.Fatalf("unsupported drop error = %q", sh.composerError)
	}
	if len(sh.composerImages) != 2 {
		t.Fatalf("unsupported drop changed attachments = %#v", sh.composerImages)
	}

	sh.HandleExternalDrop("image/png", nil, errors.New("drop read timed out"))
	if sh.composerError != "drop read timed out" {
		t.Fatalf("drop error = %q", sh.composerError)
	}

	sh.SetExternalDropActive(true)
	if !sh.ExternalDropActive() {
		t.Fatal("drop active state not set")
	}
	ops.Reset()
	gtx.Source = router.Source()
	if dims := sh.layoutComposer(gtx, session, snapshot); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("active drop layout dims = %v", dims.Size)
	}
	sh.SetExternalDropActive(false)

	// Clean up the temp attachment created by the raw drop.
	sh.removeComposerImage(1)
	if _, err := os.Stat(dropTemp); !os.IsNotExist(err) {
		t.Fatalf("dropped temp image remains after removal: %v", err)
	}
}

func TestExternalDropZonesCoverTimelineAndComposer(t *testing.T) {
	snapshot, session := layoutTestSession()
	sh := New(NewTheme("light"), Bindings{})
	gtx, ops, router := layoutTestContext(900, 700)
	if dims := sh.layoutConversationPane(gtx, session, snapshot); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("conversation pane dims = %v", dims.Size)
	}
	router.Frame(ops)
	sh.RefreshExternalDropZones(gtx.Source)

	snap := sh.externalDropSnapshot.Load()
	if snap == nil || !snap.enabled || !snap.hasComposer || !snap.hasTimeline {
		t.Fatalf("drop snapshot = %#v, want enabled timeline and composer zones", snap)
	}
	if snap.timeline.Min.Y >= snap.composer.Min.Y {
		t.Fatalf("timeline %v is not above composer %v", snap.timeline, snap.composer)
	}
	composerPoint := f32.Pt(
		float32(snap.composer.Min.X+snap.composer.Dx()/2),
		float32(snap.composer.Min.Y+snap.composer.Dy()/2),
	)
	timelinePoint := f32.Pt(
		float32(snap.timeline.Min.X+snap.timeline.Dx()/2),
		float32(snap.timeline.Min.Y+snap.timeline.Dy()/2),
	)
	if got := sh.ExternalDropMIMEType(timelinePoint, []string{"image/png"}); got != "image/png" {
		t.Fatalf("timeline drop MIME = %q, want image/png", got)
	}
	if got := sh.ExternalDropMIMEType(composerPoint, []string{"image/png", "text/uri-list"}); got != "text/uri-list" {
		t.Fatalf("composer drop MIME = %q, want text/uri-list", got)
	}
	outside := f32.Pt(-10, -10)
	if got := sh.ExternalDropMIMEType(outside, []string{"text/uri-list"}); got != "" {
		t.Fatalf("outside drop MIME = %q, want rejection", got)
	}

	sh.SetExternalDropHover(timelinePoint)
	if !sh.ExternalDropActive() || sh.ExternalDropHoverZone() != externalDropZoneTimeline {
		t.Fatalf("timeline hover = active %t zone %v", sh.ExternalDropActive(), sh.ExternalDropHoverZone())
	}
	if !sh.externalDropHovered(externalDropZoneTimeline) || !sh.externalDropHovered(externalDropZoneComposer) {
		t.Fatal("timeline hover must highlight both timeline and composer overlays")
	}
	sh.SetExternalDropHover(composerPoint)
	if !sh.ExternalDropActive() || sh.ExternalDropHoverZone() != externalDropZoneComposer {
		t.Fatalf("composer hover = active %t zone %v", sh.ExternalDropActive(), sh.ExternalDropHoverZone())
	}
	if !sh.externalDropHovered(externalDropZoneTimeline) || !sh.externalDropHovered(externalDropZoneComposer) {
		t.Fatal("composer hover must highlight both timeline and composer overlays")
	}
	sh.SetExternalDropHover(outside)
	if sh.ExternalDropActive() || sh.ExternalDropHoverZone() != externalDropZoneNone {
		t.Fatalf("outside hover = active %t zone %v, want cleared", sh.ExternalDropActive(), sh.ExternalDropHoverZone())
	}
	if sh.externalDropHovered(externalDropZoneTimeline) || sh.externalDropHovered(externalDropZoneComposer) {
		t.Fatal("outside hover must hide both overlays")
	}
}

func TestExternalDropHoverPreservesConversationLayout(t *testing.T) {
	snapshot, session := layoutTestSession()
	sh := New(NewTheme("light"), Bindings{})

	layoutFrame := func() (layout.Dimensions, *externalDropZoneSnapshot) {
		gtx, ops, router := layoutTestContext(900, 700)
		dims := sh.layoutConversationPane(gtx, session, snapshot)
		router.Frame(ops)
		sh.RefreshExternalDropZones(gtx.Source)
		return dims, sh.externalDropSnapshot.Load()
	}

	baseline, snap := layoutFrame()
	if snap == nil || !snap.hasTimeline || !snap.hasComposer {
		t.Fatalf("baseline snapshot = %#v", snap)
	}
	timelinePoint := f32.Pt(
		float32(snap.timeline.Min.X+snap.timeline.Dx()/2),
		float32(snap.timeline.Min.Y+snap.timeline.Dy()/2),
	)
	composerPoint := f32.Pt(
		float32(snap.composer.Min.X+snap.composer.Dx()/2),
		float32(snap.composer.Min.Y+snap.composer.Dy()/2),
	)
	for _, test := range []struct {
		name string
		zone externalDropZone
		pos  f32.Point
	}{
		{name: "timeline", zone: externalDropZoneTimeline, pos: timelinePoint},
		{name: "composer", zone: externalDropZoneComposer, pos: composerPoint},
	} {
		t.Run(test.name, func(t *testing.T) {
			sh.SetExternalDropHover(test.pos)
			dims, _ := layoutFrame()
			if dims.Size != baseline.Size {
				t.Fatalf("hover layout size = %v, want %v (overlay must not shift layout)", dims.Size, baseline.Size)
			}
			if sh.ExternalDropHoverZone() != test.zone {
				t.Fatalf("hover zone = %v, want %v", sh.ExternalDropHoverZone(), test.zone)
			}
		})
	}
}

func TestExternalDropHoverOverlaysHighlightBothZones(t *testing.T) {
	snapshot, session := layoutTestSession()
	const width, height = 900, 700

	probe := New(NewTheme("dark"), Bindings{})
	gtxProbe, opsProbe, routerProbe := layoutTestContext(width, height)
	probe.layoutConversationPane(gtxProbe, session, snapshot)
	routerProbe.Frame(opsProbe)
	probe.RefreshExternalDropZones(gtxProbe.Source)
	zones := probe.externalDropSnapshot.Load()
	if zones == nil || !zones.hasTimeline || !zones.hasComposer {
		t.Fatalf("drop snapshot = %#v, want both zones", zones)
	}

	render := func(zone externalDropZone) *image.RGBA {
		sh := New(NewTheme("dark"), Bindings{})
		sh.externalDropActive = zone != externalDropZoneNone
		sh.externalDropHoverZone = zone
		win, err := headless.NewWindow(width, height)
		if err != nil {
			t.Fatalf("headless.NewWindow failed: %v", err)
		}
		defer win.Release()
		gtx, ops, router := layoutTestContext(width, height)
		sh.layoutConversationPane(gtx, session, snapshot)
		router.Frame(ops)
		ops.Reset()
		gtx.Now = gtx.Now.Add(externalDropEnterDuration + time.Millisecond)
		sh.layoutConversationPane(gtx, session, snapshot)
		router.Frame(ops)
		if err := win.Frame(gtx.Ops); err != nil {
			t.Fatalf("win.Frame failed: %v", err)
		}
		img := image.NewRGBA(image.Rect(0, 0, width, height))
		if err := win.Screenshot(img); err != nil {
			t.Fatalf("win.Screenshot failed: %v", err)
		}
		return img
	}
	diffPixels := func(a, b *image.RGBA, rect image.Rectangle) int {
		rect = rect.Intersect(a.Bounds())
		count := 0
		for y := rect.Min.Y; y < rect.Max.Y; y++ {
			for x := rect.Min.X; x < rect.Max.X; x++ {
				ca, cb := a.RGBAAt(x, y), b.RGBAAt(x, y)
				dr := absInt(int(ca.R) - int(cb.R))
				dg := absInt(int(ca.G) - int(cb.G))
				db := absInt(int(ca.B) - int(cb.B))
				if dr+dg+db > 12 {
					count++
				}
			}
		}
		return count
	}

	baseline := render(externalDropZoneNone)
	timeline := render(externalDropZoneTimeline)
	composer := render(externalDropZoneComposer)

	for name, frame := range map[string]*image.RGBA{"timeline hover": timeline, "composer hover": composer} {
		if diff := diffPixels(baseline, frame, zones.timeline); diff < 500 {
			t.Fatalf("%s changed only %d timeline pixels, want visible overlay", name, diff)
		}
		if diff := diffPixels(baseline, frame, zones.composer); diff < 100 {
			t.Fatalf("%s changed only %d composer pixels, want visible overlay", name, diff)
		}
	}
	if diff := diffPixels(timeline, composer, image.Rect(0, 0, width, height)); diff != 0 {
		t.Fatalf("hovering timeline vs composer changed %d pixels, want identical dual-zone overlay", diff)
	}
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

func TestComposerPasteShortcutUsesUnifiedTextFallback(t *testing.T) {
	snapshot := desktopCaptureSnapshot()
	session := snapshot.State.Sessions[0]
	sh := New(NewTheme("light"), Bindings{})
	sh.activeSessionID = session.ID
	sh.activeSessionAgentID = session.AgentID
	sh.readClipboardFilePaths = func() ([]string, error) { return []string{"/tmp/notes.txt"}, nil }
	sh.readClipboardImage = func() (string, bool, error) { return "", false, nil }
	sh.readClipboardText = func() string { return "plain clipboard text" }

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Constraints{Min: image.Pt(700, 0), Max: image.Pt(700, 500)},
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	gtx.Execute(key.FocusCmd{Tag: sh.conversationUI.Editor()})
	sh.layoutComposer(gtx, session, snapshot)
	router.Frame(gtx.Ops)
	ops.Reset()
	gtx.Source = router.Source()
	sh.layoutComposer(gtx, session, snapshot)
	router.Frame(gtx.Ops)

	ops.Reset()
	gtx.Source = router.Source()
	router.Queue(key.Event{Name: "V", Modifiers: key.ModShortcut, State: key.Press})
	sh.layoutComposer(gtx, session, snapshot)
	router.Frame(gtx.Ops)

	deadline := time.Now().Add(3 * time.Second)
	for sh.conversationUI.Editor().Text() == "" && time.Now().Before(deadline) {
		waitForComposerImageTask(t, sh)
		gtx.Source = router.Source()
		sh.layoutComposer(gtx, session, snapshot)
		router.Frame(gtx.Ops)
		time.Sleep(2 * time.Millisecond)
	}
	if got := sh.conversationUI.Editor().Text(); got != "plain clipboard text" {
		t.Fatalf("pasted editor text = %q, want plain clipboard text", got)
	}
	if len(sh.composerImages) != 0 {
		t.Fatalf("plain text paste unexpectedly attached images: %#v", sh.composerImages)
	}
}
