package paneutil

import (
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"
)

type testFilterItem string

func (i testFilterItem) FilterValue() string { return string(i) }

func TestPageStepAndApplyScrollKey(t *testing.T) {
	if got := PageStep(0); got != 1 {
		t.Fatalf("PageStep(0) = %d, want 1", got)
	}
	if got := PageStep(30); got != 10 {
		t.Fatalf("PageStep(30) = %d, want 10", got)
	}
	next, handled := ApplyScrollKey(2, 30, tea.KeyPressMsg{Code: tea.KeyPgUp})
	if !handled || next != 0 {
		t.Fatalf("pgup = (%d, %v), want (0, true)", next, handled)
	}
	next, handled = ApplyScrollKey(2, 30, tea.KeyPressMsg{Code: tea.KeyPgDown})
	if !handled || next != 12 {
		t.Fatalf("pgdown = (%d, %v), want (12, true)", next, handled)
	}
	if next, handled = ApplyScrollKey(5, 30, tea.KeyPressMsg{Text: "x", Code: 'x'}); handled || next != 5 {
		t.Fatalf("non-scroll key = (%d, %v), want (5, false)", next, handled)
	}
}

func TestSanitizeAndAppendPaste(t *testing.T) {
	if got := SanitizeSingleLinePaste("  alpha\r\n\tbeta\x07\x7f  "); got != "alpha   beta" {
		t.Fatalf("SanitizeSingleLinePaste = %q, want %q", got, "alpha   beta")
	}
	dst := "pre:"
	if !AppendSingleLinePaste(&dst, tea.PasteMsg{Content: "one\ntwo"}) || dst != "pre:one two" {
		t.Fatalf("AppendSingleLinePaste dst = %q", dst)
	}
	if AppendSingleLinePaste(&dst, tea.PasteMsg{Content: "\x07\n"}) {
		t.Fatal("expected control-only paste to report false")
	}
}

func TestAppendFilterPasteKeepsFilteringState(t *testing.T) {
	items := []list.Item{testFilterItem("alpha"), testFilterItem("beta"), testFilterItem("alphabet")}
	picker := NewMinimalList(items, NoopDelegate{}, 40, 6)
	picker.SetFilterState(list.Filtering)
	if !AppendFilterPaste(&picker, tea.PasteMsg{Content: "alpha\n"}) {
		t.Fatal("expected AppendFilterPaste to return true")
	}
	if picker.FilterValue() != "alpha" {
		t.Fatalf("FilterValue = %q, want alpha", picker.FilterValue())
	}
	if !picker.SettingFilter() {
		t.Fatal("expected picker to remain in Filtering state after paste")
	}
	if len(picker.VisibleItems()) != 2 {
		t.Fatalf("visible items = %d, want 2", len(picker.VisibleItems()))
	}
}

func TestIsCloseKey(t *testing.T) {
	if !IsCloseKey(tea.KeyPressMsg{Code: tea.KeyEscape}) || !IsCloseKey(tea.KeyPressMsg{Text: "q", Code: 'q'}) {
		t.Fatal("expected esc and q to match close key")
	}
	if IsCloseKey(tea.KeyPressMsg{Text: "j", Code: 'j'}) {
		t.Fatal("unexpected close match for j")
	}
}

func TestWindowIndexMatchesScrolledWindow(t *testing.T) {
	// Window of 4 rows with selected=7 in count=10 is [4, 8).
	if idx, ok := WindowIndex(10, 7, 4, panecommon.LayoutNormal, "1"); !ok || idx != 4 {
		t.Fatalf("digit 1 = (%d, %v), want (4, true)", idx, ok)
	}
	if idx, ok := WindowIndex(10, 7, 4, panecommon.LayoutNormal, "4"); !ok || idx != 7 {
		t.Fatalf("digit 4 = (%d, %v), want (7, true)", idx, ok)
	}
	if _, ok := WindowIndex(10, 7, 4, panecommon.LayoutNormal, "5"); ok {
		t.Fatal("digit beyond window must return false")
	}
	if _, ok := WindowIndex(0, 0, 4, panecommon.LayoutNormal, "1"); ok {
		t.Fatal("empty list must return false")
	}
	if idx, ok := WindowIndex(10, 7, 4, panecommon.LayoutTiny, "1"); !ok || idx != 6 {
		t.Fatalf("tiny digit 1 = (%d, %v), want (6, true)", idx, ok)
	}
}
