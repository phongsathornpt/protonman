//go:build desktop_mygo

package mygoui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func makeTestPNGBytes(t *testing.T, seed byte) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: seed, G: byte(x * 12), B: byte(y * 12), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeDistinctTestPNG(t *testing.T, name string, seed byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, makeTestPNGBytes(t, seed), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestImageOnlySendAndMentionExpansion(t *testing.T) {
	ws := t.TempDir()
	imgPath := makeDistinctTestPNG(t, "solo.png", 17)
	fc := newFakeController(ws)
	fc.snap.State.QuestionInbox = []desktopstate.QuestionRequest{
		{RequestID: "q-open", SessionID: "sess-1", AgentID: controller.ProtonmanAgentID},
	}
	st := newAppStore(fc, "mocha", nil)
	st.activeView.Set("session")
	st.syncNow()

	st.addDraftAttachmentPaths([]string{imgPath})
	st.composerText.Set("")
	st.sendPrompt()

	fc.mu.Lock()
	sent := append([]controller.ExpandedPrompt(nil), fc.sentPrompts...)
	resolvedQ := append([]desktopstate.QuestionResponse(nil), fc.resolvedQuestions...)
	fc.mu.Unlock()

	if len(sent) != 1 {
		t.Fatalf("expected 1 sent prompt for image-only send, got %d", len(sent))
	}
	if !strings.Contains(sent[0].DisplayText, "[Attached: solo.png]") || len(sent[0].Attachments) != 1 {
		t.Fatalf("unexpected image-only prompt: %+v", sent[0])
	}
	if len(resolvedQ) != 0 {
		t.Fatalf("store.sendPrompt must not prematurely decline questions: %+v", resolvedQ)
	}
	if len(st.vm.Peek().DraftAttachments) != 0 {
		t.Fatalf("expected draft cleared after send")
	}

	// Mention expansion works via sendPrompt.
	st.composerText.Set("@strength check this")
	st.sendPrompt()
	fc.mu.Lock()
	last := fc.sentPrompts[len(fc.sentPrompts)-1]
	fc.mu.Unlock()
	if len(last.MentionedAgents) != 1 || last.MentionedAgents[0] != "strength" {
		t.Fatalf("expected @strength mention expanded, got %+v", last)
	}
}

func TestClipboardTempCleanupDedupAndErrorClear(t *testing.T) {
	ws := t.TempDir()
	fc := newFakeController(ws)
	st := newAppStore(fc, "mocha", nil)
	st.activeView.Set("session")
	st.syncNow()

	raw1 := makeTestPNGBytes(t, 50)
	// Same bytes pasted twice should deduplicate to one temp file.
	st.addDraftAttachmentBytes("clip1.png", raw1, "image/jpeg") // untrusted caller mime ignored
	st.addDraftAttachmentBytes("clip2.png", raw1, "image/png")
	atts := st.vm.Peek().DraftAttachments
	if len(atts) != 1 {
		t.Fatalf("expected duplicate clipboard bytes deduplicated, got %d", len(atts))
	}
	if atts[0].MIME != "image/png" {
		t.Fatalf("expected forced image/png mime, got %q", atts[0].MIME)
	}
	draftAtt, ok := st.findDraftAttachment(atts[0].ID)
	if !ok {
		t.Fatalf("expected draft attachment %s in store", atts[0].ID)
	}
	tmpPath := draftAtt.Path
	if _, err := os.Stat(tmpPath); err != nil {
		t.Fatalf("expected temp PNG to exist before removal: %v", err)
	}

	// Dismissing error clears draftErrorBySession so switching back doesn't resurrect it.
	key := st.activeDraftKey(fc.snap)
	st.mu.Lock()
	st.draftErrorBySession[key] = "Maximum 8 images per prompt."
	st.mu.Unlock()
	st.composerError.Set("Maximum 8 images per prompt.")
	st.clearComposerError()
	st.mu.Lock()
	persisted := st.draftErrorBySession[key]
	st.mu.Unlock()
	if st.composerError.Peek() != "" || persisted != "" {
		t.Fatalf("expected both composerError and draftErrorBySession cleared, got %q / %q", st.composerError.Peek(), persisted)
	}

	// Removing attachment deletes owned clipboard temp file and clears max error.
	st.mu.Lock()
	st.draftErrorBySession[key] = "Maximum 8 images per prompt."
	st.mu.Unlock()
	st.composerError.Set("Maximum 8 images per prompt.")
	st.removeDraftAttachment(atts[0].ID)
	if _, err := os.Stat(tmpPath); !os.IsNotExist(err) {
		t.Fatalf("expected clipboard temp file deleted on remove: %v", err)
	}
	if st.composerError.Peek() != "" {
		t.Fatalf("expected max error cleared on remove, got %q", st.composerError.Peek())
	}

	// cleanupOwnedTempFiles cleans remaining unsent clipboard PNGs on quit.
	st.addDraftAttachmentBytes("clip3.png", makeTestPNGBytes(t, 88), "image/png")
	leftAtt, ok := st.findDraftAttachment(st.vm.Peek().DraftAttachments[0].ID)
	if !ok {
		t.Fatal("expected clip3 draft attachment in store")
	}
	leftPath := leftAtt.Path
	st.cleanupOwnedTempFiles()
	if _, err := os.Stat(leftPath); !os.IsNotExist(err) {
		t.Fatalf("expected cleanupOwnedTempFiles to delete %s: %v", leftPath, err)
	}
}

func TestPickImagesCapturesSessionKeyAcrossSwitch(t *testing.T) {
	ws := t.TempDir()
	imgPath := makeDistinctTestPNG(t, "picked.png", 33)
	fc := newFakeController(ws)
	st := newAppStore(fc, "mocha", nil)
	st.activeView.Set("session")
	st.syncNow()

	origKey := st.activeDraftKey(fc.snap)
	// Simulate commit after user switched to a different session.
	fc.mu.Lock()
	fc.snap.State.ActiveSessionID = "sess-2"
	fc.mu.Unlock()

	shots, errs := prepareDraftSnapshots([]string{imgPath}, maxDraftAttachments)
	if len(errs) != 0 || len(shots) != 1 {
		t.Fatalf("prepareDraftSnapshots failed: shots=%d errs=%v", len(shots), errs)
	}
	st.commitDraftAttachments(origKey, shots, errs)

	st.mu.Lock()
	origCount := len(st.draftAttachmentsBySession[origKey])
	newCount := len(st.draftAttachmentsBySession[st.activeDraftKey(fc.snap)])
	st.mu.Unlock()
	if origCount != 1 || newCount != 0 {
		t.Fatalf("expected attachment on original session (%d) and none on new (%d)", origCount, newCount)
	}
}

func TestSupportsImagesWarningAndViewerSymlinkGuard(t *testing.T) {
	ws := t.TempDir()
	imgPath := makeDistinctTestPNG(t, "warn.png", 66)
	fc := newFakeController(ws)
	ag := controller.CLIAgentSnapshot{
		ID:    controller.ProtonmanAgentID,
		State: "connected",
	}
	ag.Features.SupportsPromptImage = false
	fc.snap.CLIAgents = []controller.CLIAgentSnapshot{ag}
	st := newAppStore(fc, "mocha", nil)
	st.activeView.Set("session")
	st.addDraftAttachmentPaths([]string{imgPath})
	st.syncNow()

	if st.vm.Peek().Runtime.SupportsImages {
		t.Fatal("expected vm.Runtime.SupportsImages to be false when connected agent disables images")
	}

	// Render composer and confirm disabled attach button label + warning banner.
	tt := ui.NewTester(func() { renderComposer(st) }, 1000, 300)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "Images not supported by active agent"); !ok {
		t.Fatal("expected disabled attach button label when images unsupported")
	}

	// Symlink guard in loadViewerBitmap.
	linkPath := filepath.Join(t.TempDir(), "link.png")
	if err := os.Symlink(imgPath, linkPath); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if src, _, _ := loadViewerBitmap(st, "sym-1", linkPath, 0); src != nil {
		t.Fatal("expected loadViewerBitmap to reject symlinked file")
	}
}

func TestComposerOnTextKeySkipsModifiedPaste(t *testing.T) {
	fc := newFakeController(t.TempDir())
	st := newAppStore(fc, "mocha", nil)
	st.activeView.Set("session")
	st.syncNow()
	if handleComposerTextKey(st, ui.TextKey{Key: ui.KeyV, Mods: ui.Cmd | ui.Shift}) {
		t.Fatal("Cmd+Shift+V must not be hijacked by image paste handler")
	}
}
