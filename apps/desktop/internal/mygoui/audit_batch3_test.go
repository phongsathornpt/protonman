//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func TestLoadEarlierPagesPastMaxTimelinePageSize(t *testing.T) {
	fc := newFakeController(t.TempDir())
	items := make([]desktopstate.TimelineItem, 180)
	for i := range items {
		items[i] = desktopstate.TimelineItem{
			Kind: desktopstate.TimelineAssistant,
			ID:   fmt.Sprintf("msg-%03d", i),
			Text: fmt.Sprintf("Message %03d", i),
		}
	}
	fc.snap.State.Sessions[0].Timeline = items
	st := newAppStore(fc, "mocha", nil)
	st.activeView.Set("session")
	st.syncNow()

	tt := ui.NewTester(func() { renderTimeline(st) }, 900, 600)
	tt.Frame()

	// Click "Load earlier" repeatedly until the oldest item (msg-000) is reachable.
	for i := 0; i < 4; i++ {
		vm := st.vm.Peek()
		if vm.HiddenTimelineItems == 0 {
			break
		}
		if err := tt.Click(fmt.Sprintf("Load earlier (%d hidden)", vm.HiddenTimelineItems)); err != nil {
			t.Fatalf("click Load earlier #%d: %v", i+1, err)
		}
		tt.Frame()
	}

	vm := st.vm.Peek()
	if vm.HiddenTimelineItems != 0 {
		t.Fatalf("expected oldest item reachable with HiddenTimelineItems=0, got %d (limit=%d offset=%d)",
			vm.HiddenTimelineItems, st.timelineLimit.Peek(), st.timelineOffset.Peek())
	}
	if len(vm.Timeline) > desktopview.MaxTimelinePageSize {
		t.Fatalf("visible window must stay bounded at %d, got %d", desktopview.MaxTimelinePageSize, len(vm.Timeline))
	}
	if vm.Timeline[0].ID != "msg-000" {
		t.Fatalf("expected msg-000 at start of visible window, got %q", vm.Timeline[0].ID)
	}
	if vm.NewerTimelineItems != 30 {
		t.Fatalf("expected 30 newer items hidden while viewing oldest page, got %d", vm.NewerTimelineItems)
	}

	// Jump to latest restores the tail window.
	if err := tt.Click("Jump to latest"); err != nil {
		t.Fatalf("click Jump to latest: %v", err)
	}
	tt.Frame()
	vm = st.vm.Peek()
	if vm.NewerTimelineItems != 0 || vm.Timeline[len(vm.Timeline)-1].ID != "msg-179" {
		t.Fatalf("expected Jump to latest to return to msg-179, newer=%d last=%q", vm.NewerTimelineItems, vm.Timeline[len(vm.Timeline)-1].ID)
	}
}

func TestSpacedFileMentionSuggestAndSend(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "release notes.md"), []byte("notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	fc := newFakeController(ws)
	st := newAppStore(fc, "mocha", nil)
	st.activeView.Set("session")
	st.syncNow()

	st.composerText.Set(`@"release no`)
	updateSuggestState(st, st.composerText.Peek())
	if !st.suggestOpen.Peek() || st.suggestMode.Peek() != "@" {
		t.Fatalf("expected @ suggest open for quoted query with space, open=%v mode=%q", st.suggestOpen.Peek(), st.suggestMode.Peek())
	}
	items := currentSuggestions(st)
	if len(items) == 0 {
		t.Fatal("expected release notes.md suggestion")
	}
	applySuggestion(st, items[0])
	if got := st.composerText.Peek(); got != `@"release notes.md" ` {
		t.Fatalf("expected quoted suggestion inserted, got %q", got)
	}
	st.sendPrompt()
	fc.mu.Lock()
	defer fc.mu.Unlock()
	if len(fc.sentPrompts) != 1 || len(fc.sentPrompts[0].MentionedFiles) != 1 {
		t.Fatalf("expected spaced mention resolved cleanly, err=%q sent=%+v", st.composerError.Peek(), fc.sentPrompts)
	}
	_ = controller.FormatMentionToken
}

func TestThumbnailCacheLRUEvictionPreservesRecentEntries(t *testing.T) {
	st := newAppStore(newFakeController(t.TempDir()), "mocha", nil)
	st.mu.Lock()
	for i := 0; i < maxThumbCacheSize; i++ {
		st.putThumbCacheLocked(fmt.Sprintf("k-%d", i), cachedBitmap{})
	}
	// Touch k-0 so k-1 becomes the least recently used entry.
	st.touchThumbOrderLocked("k-0")
	st.putThumbCacheLocked("k-new", cachedBitmap{})
	_, hasK0 := st.thumbCache["k-0"]
	_, hasK1 := st.thumbCache["k-1"]
	_, hasNew := st.thumbCache["k-new"]
	size := len(st.thumbCache)
	st.mu.Unlock()

	if size != maxThumbCacheSize {
		t.Fatalf("expected cache size bounded at %d, got %d", maxThumbCacheSize, size)
	}
	if !hasK0 || !hasNew || hasK1 {
		t.Fatalf("expected LRU eviction of k-1 only: hasK0=%v hasK1=%v hasNew=%v", hasK0, hasK1, hasNew)
	}
}
