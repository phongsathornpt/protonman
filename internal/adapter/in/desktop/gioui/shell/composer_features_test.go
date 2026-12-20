//go:build desktop || desktop_gio

package shell

import (
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func writeComposerTestPNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 6))
	for y := 0; y < 6; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.NRGBA{R: 20, G: 140, B: 220, A: 255})
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, img); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func composerFeatureContext(width, height int) layout.Context {
	var ops op.Ops
	var router input.Router
	return layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(width, height)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
}

func waitForComposerImageTask(t *testing.T, sh *Shell) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for sh.imageTaskPending && time.Now().Before(deadline) {
		sh.pollComposerImageTasks(composerFeatureContext(700, 500))
		time.Sleep(2 * time.Millisecond)
	}
	if sh.imageTaskPending {
		t.Fatal("image task did not complete")
	}
}

func TestExpandPromptAppendsAttachedImagesAndDedupes(t *testing.T) {
	dir := t.TempDir()
	imagePath := filepath.Join(dir, "shot.png")
	writeComposerTestPNG(t, imagePath)

	expanded, err := controller.ExpandPrompt("describe this", dir, []string{imagePath, imagePath})
	if err != nil {
		t.Fatalf("ExpandPrompt error: %v", err)
	}
	if len(expanded.ImagePaths) != 1 || expanded.ImagePaths[0] != imagePath {
		t.Fatalf("ImagePaths = %#v, want single %q", expanded.ImagePaths, imagePath)
	}
	if !strings.Contains(expanded.DisplayText, "[Attached: shot.png]") {
		t.Fatalf("DisplayText = %q, want attachment marker", expanded.DisplayText)
	}
	if !strings.Contains(expanded.TurnPrompt, "[Attached: shot.png]") {
		t.Fatalf("TurnPrompt = %q, want attachment marker", expanded.TurnPrompt)
	}

	imageOnly, err := controller.ExpandPrompt("", dir, []string{imagePath})
	if err != nil {
		t.Fatalf("image-only ExpandPrompt error: %v", err)
	}
	if imageOnly.DisplayText != "[Attached: shot.png]" {
		t.Fatalf("image-only DisplayText = %q", imageOnly.DisplayText)
	}

	if _, err := controller.ExpandPrompt("x", dir, []string{filepath.Join(dir, "missing.png")}); err == nil {
		t.Fatal("missing image should error")
	}
	badPath := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(badPath, []byte("not an image"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := controller.ExpandPrompt("x", dir, []string{badPath}); err == nil {
		t.Fatal("unsupported image extension should error")
	}
}

func TestExpandPromptMentionRejectsOutsideWorkspace(t *testing.T) {
	parent := t.TempDir()
	workspaceDir := filepath.Join(parent, "ws")
	if err := os.MkdirAll(workspaceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(parent, "secret.txt")
	if err := os.WriteFile(secret, []byte("top-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := controller.ExpandPrompt("read @../secret.txt", workspaceDir, nil); err == nil {
		t.Fatal("expected @mention outside workspace to be rejected")
	}
	if _, err := controller.ExpandPrompt("read @"+secret, workspaceDir, nil); err == nil {
		t.Fatal("expected absolute @mention outside workspace to be rejected")
	}
}

func TestPrepareAndAddComposerImages(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shot.png")
	writeComposerTestPNG(t, path)

	attachment, err := prepareComposerImage(path, false)
	if err != nil {
		t.Fatalf("prepareComposerImage: %v", err)
	}
	if attachment.Name != "shot.png" || attachment.Width != 8 || attachment.Height != 6 || attachment.Thumb == nil {
		t.Fatalf("attachment = %+v, want 8x6 with thumbnail", attachment)
	}
	if size := attachment.ThumbOp.Size(); size.X <= 0 || size.Y <= 0 {
		t.Fatalf("attachment ThumbOp size = %v, want cached thumbnail op", size)
	}

	badPath := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(badPath, []byte("no"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareComposerImage(badPath, false); err == nil {
		t.Fatal("unsupported extension should fail preparation")
	}

	sh := New(NewTheme("light"), Bindings{})
	for i := 0; i < maxComposerImages; i++ {
		if err := sh.addComposerImages([]composerImageAttachment{{Path: filepath.Join(dir, "fake-"+string(rune('a'+i))+".png"), Name: "fake"}}); err != nil {
			t.Fatalf("add %d: %v", i, err)
		}
	}
	if len(sh.composerImages) != maxComposerImages {
		t.Fatalf("attachments = %d, want %d", len(sh.composerImages), maxComposerImages)
	}
	overflowPath := filepath.Join(dir, "overflow.png")
	writeComposerTestPNG(t, overflowPath)
	if err := sh.addComposerImages([]composerImageAttachment{{Path: overflowPath}}); err == nil {
		t.Fatal("adding a fifth image should fail")
	}
	if len(sh.composerImages) != maxComposerImages {
		t.Fatalf("overflow changed attachment count to %d", len(sh.composerImages))
	}
}

func TestComposerImageChipsAndTempCleanup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "clip.png")
	writeComposerTestPNG(t, path)
	attachment, err := prepareComposerImage(path, true)
	if err != nil {
		t.Fatal(err)
	}
	sh := New(NewTheme("light"), Bindings{})
	if err := sh.addComposerImages([]composerImageAttachment{attachment}); err != nil {
		t.Fatal(err)
	}
	if dims := sh.layoutComposerImageChips(composerFeatureContext(700, 60), true, false); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("image chip dims = %v, want positive", dims.Size)
	}

	// Removing a temp clipboard attachment via its chip button must delete the
	// temp file we created.
	sh.imageRemoveButtons[0].Click()
	sh.layoutComposerImageChips(composerFeatureContext(700, 60), true, false)
	if len(sh.composerImages) != 0 {
		t.Fatalf("attachments remain after remove: %#v", sh.composerImages)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("temp clipboard image still exists after remove: %v", err)
	}
}

func TestComposerPasteTextAndImageShortcut(t *testing.T) {
	snapshot := desktopCaptureSnapshot()
	session := snapshot.State.Sessions[0]
	clipPath := filepath.Join(t.TempDir(), "clip.png")
	writeComposerTestPNG(t, clipPath)
	sh := New(NewTheme("light"), Bindings{})
	sh.readClipboardImage = func() (string, bool, error) { return clipPath, true, nil }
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
	gtx.Execute(key.FocusCmd{Tag: sh.conversationUI.Editor()})
	sh.layoutComposer(gtx, session, snapshot)
	router.Frame(gtx.Ops)

	// Register focus/filters for another frame.
	ops.Reset()
	gtx.Source = router.Source()
	sh.layoutComposer(gtx, session, snapshot)
	router.Frame(gtx.Ops)

	// Cmd+V is intercepted by the composer so it can probe for clipboard images.
	ops.Reset()
	gtx.Source = router.Source()
	router.Queue(key.Event{Name: "V", Modifiers: key.ModShortcut, State: key.Press})
	sh.layoutComposer(gtx, session, snapshot)
	router.Frame(gtx.Ops)

	// Clipboard text arrives as a transfer event for the composer paste tag.
	ops.Reset()
	gtx.Source = router.Source()
	router.Queue(transfer.DataEvent{
		Type: "application/text",
		Open: func() io.ReadCloser { return io.NopCloser(strings.NewReader("pasted text")) },
	})
	sh.layoutComposer(gtx, session, snapshot)
	router.Frame(gtx.Ops)

	if got := sh.conversationUI.Editor().Text(); got != "pasted text" {
		t.Fatalf("pasted editor text = %q, want pasted text", got)
	}
	waitForComposerImageTask(t, sh)
	if len(sh.composerImages) != 1 || !sh.composerImages[0].Temp {
		t.Fatalf("clipboard image paste = %#v, want one temp attachment", sh.composerImages)
	}
}

func TestRemoveAgentMentionsWithCaret(t *testing.T) {
	text := "ask @strength to fix @agility please"
	updated, caret := controller.RemoveAgentMentionsWithCaret(text, "strength", len([]rune(text)))
	want := "ask to fix @agility please"
	if updated != want {
		t.Fatalf("updated = %q, want %q", updated, want)
	}
	if caret != len([]rune(want)) {
		t.Fatalf("caret = %d, want %d", caret, len([]rune(want)))
	}
}

func TestComposerImagePickerAndClipboardTasks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "picked.png")
	writeComposerTestPNG(t, path)

	sh := New(NewTheme("light"), Bindings{})
	sh.activeSessionID = "session-a"
	sh.activeSessionAgentID = controller.ProtonmanAgentID
	sh.pickImageFiles = func() ([]string, error) { return []string{path}, nil }
	sh.startComposerImagePicker()
	waitForComposerImageTask(t, sh)
	if sh.composerError != "" {
		t.Fatalf("picker error = %q", sh.composerError)
	}
	if len(sh.composerImages) != 1 || sh.composerImages[0].Name != "picked.png" {
		t.Fatalf("picked images = %#v, want picked.png", sh.composerImages)
	}

	failing := New(NewTheme("light"), Bindings{})
	failing.activeSessionID = "session-a"
	failing.activeSessionAgentID = controller.ProtonmanAgentID
	failing.pickImageFiles = func() ([]string, error) { return nil, os.ErrPermission }
	failing.startComposerImagePicker()
	waitForComposerImageTask(t, failing)
	if !strings.Contains(failing.composerError, "permission") {
		t.Fatalf("picker fallback error = %q, want permission error", failing.composerError)
	}
	if len(failing.composerImages) != 0 {
		t.Fatalf("failed picker added images: %#v", failing.composerImages)
	}

	clipPath := filepath.Join(dir, "clipboard.png")
	writeComposerTestPNG(t, clipPath)
	sh.readClipboardImage = func() (string, bool, error) { return clipPath, true, nil }
	sh.startComposerClipboardImagePaste()
	waitForComposerImageTask(t, sh)
	if len(sh.composerImages) != 2 || !sh.composerImages[1].Temp {
		t.Fatalf("clipboard images = %#v, want temp attachment appended", sh.composerImages)
	}
}

func TestComposerImageDraftsPerSession(t *testing.T) {
	sh := New(NewTheme("light"), Bindings{})
	keyA := controller.SessionRefStorageKey(desktopstate.SessionRef{AgentID: "protonman", SessionID: "a"})
	keyB := controller.SessionRefStorageKey(desktopstate.SessionRef{AgentID: "protonman", SessionID: "b"})
	images := []composerImageAttachment{{Path: "/tmp/a.png", Name: "a.png"}}
	sh.rememberComposerImageDraft(keyA, images)
	if got := sh.takeComposerImageDraft(keyB); len(got) != 0 {
		t.Fatalf("session b images = %#v, want none", got)
	}
	got := sh.takeComposerImageDraft(keyA)
	if len(got) != 1 || got[0].Name != "a.png" {
		t.Fatalf("session a images = %#v, want a.png", got)
	}
	if again := sh.takeComposerImageDraft(keyA); len(again) != 0 {
		t.Fatalf("draft was not consumed: %#v", again)
	}
}

func TestSubmitComposerSupportsImageOnlyPrompt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "only.png")
	writeComposerTestPNG(t, path)
	attachment, err := prepareComposerImage(path, false)
	if err != nil {
		t.Fatal(err)
	}
	var sent controller.ExpandedPrompt
	sh := New(NewTheme("light"), Bindings{SendPrompt: func(p controller.ExpandedPrompt) string { sent = p; return "" }})
	sh.activeSessionID = "session-a"
	sh.activeSessionAgentID = controller.ProtonmanAgentID
	sh.composerImages = []composerImageAttachment{attachment}
	sh.submitComposer("")
	if len(sent.ImagePaths) != 1 || sent.ImagePaths[0] != path {
		t.Fatalf("sent images = %#v, want [%s]", sent.ImagePaths, path)
	}
	if !strings.Contains(sent.DisplayText, "[Attached: only.png]") {
		t.Fatalf("sent display = %q, want attachment marker", sent.DisplayText)
	}
	if len(sh.composerImages) != 0 {
		t.Fatalf("composer images not cleared after send: %#v", sh.composerImages)
	}

	blocked := New(NewTheme("light"), Bindings{SendPrompt: func(controller.ExpandedPrompt) string { return "busy" }})
	blocked.activeSessionID = "session-a"
	blocked.activeSessionAgentID = controller.ProtonmanAgentID
	blocked.composerImages = []composerImageAttachment{attachment}
	blocked.submitComposer("")
	if len(blocked.composerImages) != 1 {
		t.Fatalf("blocked send dropped images: %#v", blocked.composerImages)
	}
}

func TestComposerSkillPopoverTogglesSkill(t *testing.T) {
	var toggledSession, toggledSkill string
	sh := New(NewTheme("light"), Bindings{ToggleSkill: func(sessionID, skillName string) {
		toggledSession, toggledSkill = sessionID, skillName
	}})
	session := desktopstate.SessionState{
		ID: "session-a",
		Skills: []desktopstate.SkillState{
			{Name: "golang-pro", Description: "Go guidelines", Scope: "user", Active: false},
			{Name: "caveman", Description: "Terse output", Scope: "project", Active: true},
		},
	}
	gtx := composerFeatureContext(700, 400)
	sh.skillToggleButton("golang-pro").Click()
	sh.layoutSkillsPopover(gtx, session, true)
	if toggledSession != "session-a" || toggledSkill != "golang-pro" {
		t.Fatalf("ToggleSkill called with (%q,%q)", toggledSession, toggledSkill)
	}

	sh.skillChipButton.Click()
	sh.layoutComposerSkillChip(composerFeatureContext(400, 80), session, true)
	if !sh.skillPopoverVisible {
		t.Fatal("skill chip click should open skills popover")
	}
	sh.skillChipButton.Click()
	sh.layoutComposerSkillChip(composerFeatureContext(400, 80), session, true)
	if sh.skillPopoverVisible {
		t.Fatal("second skill chip click should close skills popover")
	}
}

func TestComposerAgentChipRemovesMentionToken(t *testing.T) {
	sh := New(NewTheme("light"), Bindings{})
	sh.setComposerText("@strength fix this @agility inspect")
	gtx := composerFeatureContext(800, 400)
	sh.layoutComposerAgentChipRow(gtx, true)

	sh.agentChipButtons[0].Click()
	sh.layoutComposerAgentChipRow(composerFeatureContext(800, 400), true)
	if got := sh.conversationUI.Editor().Text(); got != "fix this @agility inspect" {
		t.Fatalf("editor text after removing strength chip = %q", got)
	}
}

// The paste transfer target covers the editor. It must stay pointer
// pass-through, otherwise clicking the editor never focuses it and the
// keyboard shortcuts that depend on editor focus silently do nothing.
func TestComposerPointerClickFocusesEditorAndEnterSends(t *testing.T) {
	var sent []string
	sh := New(NewTheme("mocha"), Bindings{SendPrompt: func(prompt controller.ExpandedPrompt) string {
		sent = append(sent, prompt.TurnPrompt)
		return ""
	}})
	snapshot := desktopCaptureSnapshot()
	snapshot.State.Sessions[0].Status = desktopstate.TaskIdle
	session := snapshot.State.Sessions[0]
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Constraints{Max: image.Pt(960, 300)},
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(2, 0),
		Source:      router.Source(),
	}
	render := func() {
		ops.Reset()
		gtx.Ops = &ops
		sh.layoutComposer(gtx, session, snapshot)
		router.Frame(gtx.Ops)
	}
	render()
	render()
	if gtx.Focused(sh.conversationUI.Editor()) {
		t.Fatal("editor should not be focused before a click")
	}
	router.Queue(
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(400, 34)},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Release, Position: f32.Pt(400, 34)},
	)
	render()
	render()
	if !gtx.Focused(sh.conversationUI.Editor()) {
		t.Fatal("clicking the composer editor did not focus it")
	}

	sh.setComposerText("ship it")
	if start, end := sh.conversationUI.Editor().Selection(); start != len("ship it") || end != start {
		t.Fatalf("caret after setComposerText = (%d,%d), want end of text", start, end)
	}
	render()

	// Shift+Enter inserts a line break instead of sending; Enter then sends.
	router.Queue(key.Event{Name: key.NameReturn, Modifiers: key.ModShift, State: key.Press})
	render()
	if got := sh.conversationUI.Editor().Text(); got != "ship it\n" {
		t.Fatalf("Shift+Enter text = %q, want newline appended", got)
	}
	if len(sent) != 0 {
		t.Fatalf("Shift+Enter sent %v, want no send", sent)
	}
	router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	render()
	if len(sent) != 1 || sent[0] != "ship it" {
		t.Fatalf("Enter sent %v, want [ship it]", sent)
	}
	if got := sh.conversationUI.Editor().Text(); got != "" {
		t.Fatalf("editor text after send = %q, want empty", got)
	}
}

func TestComposerPointerClickBelowFirstLineFocusesEditor(t *testing.T) {
	sh := New(NewTheme("mocha"), Bindings{})
	snapshot := desktopCaptureSnapshot()
	snapshot.State.Sessions[0].Status = desktopstate.TaskIdle
	session := snapshot.State.Sessions[0]
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Constraints{Max: image.Pt(960, 300)},
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(2, 0),
		Source:      router.Source(),
	}
	render := func() {
		ops.Reset()
		gtx.Ops = &ops
		sh.layoutComposer(gtx, session, snapshot)
		router.Frame(gtx.Ops)
	}
	render()
	render()
	// y=46 is inside the 44dp editor box below the first text line.
	router.Queue(
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(400, 46)},
		pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Release, Position: f32.Pt(400, 46)},
	)
	render()
	render()
	if !gtx.Focused(sh.conversationUI.Editor()) {
		t.Fatal("clicking the lower editor area did not focus the composer")
	}
}

func TestShellAutoFocusesComposerAndShortcutsWork(t *testing.T) {
	sh := New(NewTheme("mocha"), Bindings{})
	snapshot := desktopCaptureSnapshot()
	snapshot.State.Sessions[0].Status = desktopstate.TaskIdle
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(1360, 900)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(2, 0),
		Source:      router.Source(),
	}
	render := func() {
		ops.Reset()
		gtx.Ops = &ops
		sh.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()
	render()
	if !gtx.Focused(sh.conversationUI.Editor()) {
		t.Fatal("composer was not focused on startup")
	}
	widgets := sh.runtimeComponent.Widgets()
	for _, test := range []struct {
		name string
		key  key.Name
		open func() bool
	}{
		{name: "model", key: "M", open: func() bool { return widgets.ModelPopoverVisible }},
		{name: "reasoning", key: "R", open: func() bool { return widgets.ReasoningPopoverVisible }},
		{name: "permission mode", key: "P", open: func() bool { return widgets.PermissionModePopoverVisible }},
	} {
		router.Queue(key.Event{Name: test.key, Modifiers: key.ModAlt, State: key.Press})
		render()
		if !test.open() {
			t.Fatalf("Alt+%s did not open the %s popover while the composer was focused", test.key, test.name)
		}
		router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
		render()
		if test.open() {
			t.Fatalf("Escape did not close the %s popover", test.name)
		}
	}
}

func TestComposerLoadingAllowsDraftingWithoutSending(t *testing.T) {
	var sent int
	sh := New(NewTheme("mocha"), Bindings{SendPrompt: func(controller.ExpandedPrompt) string {
		sent++
		return ""
	}})
	snapshot := desktopCaptureSnapshot()
	snapshot.State.Sessions[0].Status = desktopstate.TaskIdle
	snapshot.HistoryState = controller.HistoryStateLoading
	session := snapshot.State.Sessions[0]
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Constraints{Max: image.Pt(960, 300)},
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(2, 0),
		Source:      router.Source(),
	}
	render := func() {
		ops.Reset()
		gtx.Ops = &ops
		sh.layoutComposer(gtx, session, snapshot)
		router.Frame(gtx.Ops)
	}
	render()
	render()
	if sh.conversationUI.Editor().ReadOnly {
		t.Fatal("composer editor should remain editable while session history loads")
	}
	sh.setComposerText("draft while loading")
	render()
	router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	render()
	if sent != 0 {
		t.Fatalf("Enter during history loading sent %d prompts, want 0", sent)
	}
	if got := sh.conversationUI.Editor().Text(); got != "draft while loading" {
		t.Fatalf("draft after loading Enter = %q, want preserved", got)
	}
}
