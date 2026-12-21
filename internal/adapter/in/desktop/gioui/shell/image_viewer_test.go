//go:build desktop || desktop_gio

package shell

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/op/paint"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func TestComposerImageChipOpensViewerAndRemovesFromPrompt(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "mocha.png")
	second := filepath.Join(dir, "latte.png")
	writeComposerTestPNG(t, first)
	writeComposerTestPNG(t, second)
	view := New(NewTheme("mocha"), Bindings{})
	view.activeSessionTitle = "Compare visual diffs"
	view.composerImages = []composerImageAttachment{
		{Path: first, Name: "mocha.png", Width: 8, Height: 6, SizeBytes: 100, MIME: "image/png", Format: "PNG"},
		{Path: second, Name: "latte.png", Width: 8, Height: 6, SizeBytes: 100, MIME: "image/png", Format: "PNG"},
	}
	gtx, _, _ := layoutTestContext(700, 120)
	view.layoutComposerImageChip(gtx, 0, 168, true)
	view.composerImageOpenButtons[0].Click()
	gtx2, _, _ := layoutTestContext(700, 120)
	view.layoutComposerImageChip(gtx2, 0, 168, true)
	if !view.imageViewerOpen || view.imageViewerOwner != "composer" {
		t.Fatalf("composer chip click did not open viewer: open=%v owner=%q", view.imageViewerOpen, view.imageViewerOwner)
	}
	if len(view.imageViewerItems) != 2 || view.imageViewerItems[0].Name != "mocha.png" || !view.imageViewerItems[0].HasImage {
		t.Fatalf("viewer items = %#v", view.imageViewerItems)
	}
	if view.imageViewerItems[0].Width != 8 || view.imageViewerItems[0].Height != 6 || view.imageViewerItems[0].Format != "PNG" {
		t.Fatalf("viewer item metadata = %#v", view.imageViewerItems[0])
	}

	// Zoom/fit/rotate state updates through viewer callbacks.
	view.zoomImageViewer(0.25)
	if view.imageViewerZoom < 1.24 || view.imageViewerZoom > 1.26 {
		t.Fatalf("zoom after zoom in = %v", view.imageViewerZoom)
	}
	view.imageViewerFit = true
	view.zoomImageViewer(-0.25)
	if view.imageViewerFit {
		t.Fatal("manual zoom should leave Fit mode")
	}

	// Remove the currently visible composer attachment from the prompt.
	gtx3, _, _ := layoutTestContext(700, 120)
	view.removeViewerPromptImage(gtx3)
	if len(view.composerImages) != 1 || view.composerImages[0].Name != "latte.png" {
		t.Fatalf("composer images after remove = %#v", view.composerImages)
	}
	if !view.imageViewerOpen || len(view.imageViewerItems) != 1 || view.imageViewerIndex != 0 {
		t.Fatalf("viewer after remove = open:%v items:%d index:%d", view.imageViewerOpen, len(view.imageViewerItems), view.imageViewerIndex)
	}
	view.removeViewerPromptImage(gtx3)
	if len(view.composerImages) != 0 || view.imageViewerOpen {
		t.Fatalf("viewer should close after last composer image: images=%d open=%v", len(view.composerImages), view.imageViewerOpen)
	}
}

func TestImageViewerKeyboardNavigationAndTimelineAttachmentStrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mocha.png")
	writeComposerTestPNG(t, path)
	snapshot := projectSettingsTestSnapshot(t)
	snapshot.State.Sessions[0].Timeline = []desktopstate.TimelineItem{{
		ID: "u1", Kind: desktopstate.TimelineUser, Text: "Compare these screenshots",
		Attachments: []desktopstate.AttachmentState{{
			ID: "att-1", Name: "mocha.png", Path: path, Width: 8, Height: 6, SizeBytes: 100,
			MIME: "image/png", Format: "PNG", Source: "Composer attachment", SessionID: "session-1",
		}},
	}}
	view := New(NewTheme("mocha"), Bindings{})
	gtx, ops, router := layoutTestContext(1360, 820)
	render := func() {
		ops.Reset()
		gtx.Ops = ops
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()

	btn := view.viewerAttachmentButton("session-1:u1:0")
	btn.Click()
	render()
	if !view.imageViewerOpen || view.imageViewerOwner != "timeline" || len(view.imageViewerItems) != 1 {
		t.Fatalf("timeline attachment click did not open viewer: open=%v owner=%q items=%d", view.imageViewerOpen, view.imageViewerOwner, len(view.imageViewerItems))
	}
	if view.imageViewerItems[0].Name != "mocha.png" || !view.imageViewerItems[0].HasImage {
		t.Fatalf("timeline viewer item = %#v", view.imageViewerItems[0])
	}
	if view.imageViewerOwner != "timeline" {
		t.Fatalf("timeline owner = %q", view.imageViewerOwner)
	}
	// Close via Escape, reopen, then verify arrow-key navigation on composer items.
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	render()
	if view.imageViewerOpen {
		t.Fatal("Escape did not close image viewer")
	}

	first := filepath.Join(dir, "first.png")
	second := filepath.Join(dir, "second.png")
	writeComposerTestPNG(t, first)
	writeComposerTestPNG(t, second)
	view.composerImages = []composerImageAttachment{
		{Path: first, Name: "first.png", Width: 8, Height: 6},
		{Path: second, Name: "second.png", Width: 8, Height: 6},
	}
	view.openComposerImageViewer(0)
	render()
	router.Queue(key.Event{Name: key.NameRightArrow, State: key.Press})
	render()
	if view.imageViewerIndex != 1 {
		t.Fatalf("RightArrow index = %d, want 1", view.imageViewerIndex)
	}
	router.Queue(key.Event{Name: key.NameLeftArrow, State: key.Press})
	render()
	if view.imageViewerIndex != 0 {
		t.Fatalf("LeftArrow index = %d, want 0", view.imageViewerIndex)
	}
	_ = controller.Snapshot{}
}

func TestImageViewerClosedOnSessionSwitch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mocha.png")
	writeComposerTestPNG(t, path)
	view := New(NewTheme("mocha"), Bindings{})
	view.syncConversation(desktopstate.State{
		ActiveSessionID: "session-1", ActiveAgentID: controller.ProtonmanAgentID,
		Sessions: []desktopstate.SessionState{{ID: "session-1", AgentID: controller.ProtonmanAgentID, Title: "One"}},
	})
	view.composerImages = []composerImageAttachment{{Path: path, Name: "mocha.png", Width: 8, Height: 6}}
	view.openComposerImageViewer(0)
	if !view.imageViewerOpen {
		t.Fatal("viewer failed to open")
	}
	view.syncConversation(desktopstate.State{
		ActiveSessionID: "session-2", ActiveAgentID: controller.ProtonmanAgentID,
		Sessions: []desktopstate.SessionState{{ID: "session-2", AgentID: controller.ProtonmanAgentID, Title: "Two"}},
	})
	if view.imageViewerOpen {
		t.Fatal("session switch must close image viewer")
	}
}

func TestRememberViewerImageUpdatesExistingKeyWithoutEvicting(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	now := time.Now()
	for i := 0; i < maxViewerImageCacheEntries; i++ {
		view.rememberViewerImage(fmt.Sprintf("/img/%d.png", i), now, 10, 1024, paint.ImageOp{}, true)
	}
	view.rememberViewerImage("/img/0.png", now.Add(time.Second), 20, 2048, paint.ImageOp{}, true)
	if len(view.imageViewerImageCache) != maxViewerImageCacheEntries {
		t.Fatalf("cache len = %d, want %d", len(view.imageViewerImageCache), maxViewerImageCacheEntries)
	}
	if view.imageViewerImageOrder[len(view.imageViewerImageOrder)-1] != "/img/0.png" {
		t.Fatalf("updated key was not moved to MRU back: last=%q", view.imageViewerImageOrder[len(view.imageViewerImageOrder)-1])
	}
	view.rememberViewerImage("/img/new.png", now, 10, 1024, paint.ImageOp{}, true)
	if _, ok := view.imageViewerImageCache["/img/1.png"]; ok {
		t.Fatal("LRU entry /img/1.png should have been evicted")
	}
	if _, ok := view.imageViewerImageCache["/img/0.png"]; !ok {
		t.Fatal("recently updated /img/0.png should have been kept")
	}
	// Byte budget evicts older entries while retaining the newly inserted image.
	bigBytes := int64(maxViewerImageCacheBytes) - 512
	view.rememberViewerImage("/img/big.png", now, 10, bigBytes, paint.ImageOp{}, true)
	if view.imageViewerImageCacheBytes > maxViewerImageCacheBytes {
		t.Fatalf("cache bytes = %d exceeds budget %d", view.imageViewerImageCacheBytes, maxViewerImageCacheBytes)
	}
	if _, ok := view.imageViewerImageCache["/img/big.png"]; !ok {
		t.Fatal("newly inserted large image should be retained")
	}
	if isAllowedViewerImageExtension("/tmp/evil.sh") || isAllowedViewerImageExtension("/tmp/page.html") {
		t.Fatal("non-image extension must not be allowed for external open")
	}
	if !isAllowedViewerImageExtension("/tmp/shot.PNG") || !isAllowedViewerImageExtension("/tmp/shot.webp") {
		t.Fatal("valid image extensions should be allowed")
	}
}
