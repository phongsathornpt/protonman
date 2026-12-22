package runtime

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/packages/shared/envconfig"
)

const thaiPromptSample = "ช่วยทำน้ำและกำลังทดสอบภาษาไทยให้ยาวขึ้นเรื่อยๆ เพื่อดูว่าบรรทัดซ้อนหรือไม่"

func TestNormalizePromptLinesWrapsThaiByTerminalCells(t *testing.T) {
	const width = 12
	lines := normalizePromptLines(thaiPromptSample, width)
	if len(lines) < 2 {
		t.Fatalf("normalizePromptLines returned %d line(s), want wrapping: %q", len(lines), lines)
	}
	for i, line := range lines {
		if got := textview.Width(line); got > width {
			t.Fatalf("line %d width=%d want <=%d: %q", i, got, width, line)
		}
	}
	if got := strings.Join(lines, ""); got != thaiPromptSample {
		t.Fatalf("normalizePromptLines dropped or duplicated text: got %q want %q", got, thaiPromptSample)
	}
}

func TestTypedThaiComposerStaysWithinTerminalWidth(t *testing.T) {
	for _, method := range []struct {
		name   string
		method ansi.Method
	}{
		{"wcwidth", ansi.WcWidth},
		{"grapheme", ansi.GraphemeWidth},
	} {
		for _, width := range []int{20, 40, 80} {
			t.Run(fmt.Sprintf("%s_width_%d", method.name, width), func(t *testing.T) {
				previous := textview.ActiveWidthMethod()
				t.Cleanup(func() { textview.SetWidthMethod(previous) })
				m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
				textview.SetWidthMethod(method.method)
				m.resize(width, 24)
				for _, r := range thaiPromptSample {
					updated, _ := m.Update(testText(string(r)))
					m = updated.(*bubbleModel)
				}
				m.requestRelayout()
				m.reconcileLayout()

				if got := m.panes.bottom.prompt().Value(); got != thaiPromptSample {
					t.Fatalf("composer value = %q, want %q", got, thaiPromptSample)
				}
				lines := strings.Split(m.promptView(), "\n")
				if len(lines) < 1 {
					t.Fatal("promptView returned no lines")
				}
				for i, line := range lines {
					if got := textview.Width(line); got > width {
						t.Fatalf("composer row %d width=%d exceeds terminal width=%d: %q", i, got, width, line)
					}
				}

				view := m.View().Content
				if got := lipgloss.Height(view); got > 24 {
					t.Fatalf("view height=%d exceeds terminal height 24", got)
				}
				for i, line := range strings.Split(view, "\n") {
					if got := textview.Width(line); got > width {
						t.Fatalf("view row %d width=%d exceeds terminal width=%d: %q", i, got, width, line)
					}
				}
			})
		}
	}
}

func TestUnicodeCoreModeReportSwitchesWidthMethod(t *testing.T) {
	previous := textview.ActiveWidthMethod()
	t.Cleanup(func() { textview.SetWidthMethod(previous) })

	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(20, 24)

	for _, value := range []ansi.ModeSetting{ansi.ModeNotRecognized, ansi.ModePermanentlyReset} {
		textview.SetWidthMethod(ansi.WcWidth)
		updated, _ := m.Update(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: value})
		m = updated.(*bubbleModel)
		if got := textview.ActiveWidthMethod(); got != ansi.WcWidth {
			t.Fatalf("report value=%v switched width method to %v, want WcWidth", value, got)
		}
	}

	textview.SetWidthMethod(ansi.WcWidth)
	updated, _ := m.Update(tea.ModeReportMsg{Mode: ansi.ModeSynchronizedOutput, Value: ansi.ModeSet})
	m = updated.(*bubbleModel)
	if got := textview.ActiveWidthMethod(); got != ansi.WcWidth {
		t.Fatalf("non-Unicode mode switched width method to %v, want WcWidth", got)
	}

	for _, value := range []ansi.ModeSetting{ansi.ModeReset, ansi.ModeSet, ansi.ModePermanentlySet} {
		textview.SetWidthMethod(ansi.WcWidth)
		updated, _ := m.Update(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: value})
		m = updated.(*bubbleModel)
		if got := textview.ActiveWidthMethod(); got != ansi.GraphemeWidth {
			t.Fatalf("report value=%v width method=%v, want GraphemeWidth", value, got)
		}
	}
}

func TestUnicodeCoreModeReportInvalidatesCachedThaiLayout(t *testing.T) {
	previous := textview.ActiveWidthMethod()
	t.Cleanup(func() { textview.SetWidthMethod(previous) })

	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(20, 24)
	m.appendUser(strings.Repeat(thaiPromptSample, 2))
	m.appendAssistant(strings.Repeat(thaiPromptSample, 2))
	m.refreshViewport()
	linesBefore := len(m.historyState.RenderLines())

	updated, _ := m.Update(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeSet})
	m = updated.(*bubbleModel)
	linesAfter := len(m.historyState.RenderLines())
	if linesAfter >= linesBefore {
		t.Fatalf("transcript lines after mode 2027=%d, before=%d; cached wcwidth layout was not rebuilt", linesAfter, linesBefore)
	}
	for i, line := range strings.Split(m.View().Content, "\n") {
		if width := textview.Width(line); width > 20 {
			t.Fatalf("view row %d width=%d exceeds terminal width 20 after mode switch: %q", i, width, line)
		}
	}
}

func TestThaiTranscriptRowsStayWithinTerminalWidth(t *testing.T) {
	for _, width := range []int{40, 80} {
		m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
		m.resize(width, 24)
		m.appendUser(thaiPromptSample)
		m.appendAssistant("ได้ครับ กำลังทำน้ำและทดสอบภาษาไทย" + thaiPromptSample)
		m.refreshViewport()

		view := m.View().Content
		if got := lipgloss.Height(view); got > 24 {
			t.Fatalf("width %d: view height=%d exceeds terminal height 24", width, got)
		}
		for i, line := range strings.Split(view, "\n") {
			if got := textview.Width(line); got > width {
				t.Fatalf("width %d: view row %d width=%d exceeds terminal width: %q", width, i, got, line)
			}
		}
	}
}

func TestWidthMethodEnvOverrideBlocksModeReport(t *testing.T) {
	previous := textview.ActiveWidthMethod()
	t.Cleanup(func() { textview.SetWidthMethod(previous) })

	t.Run("wcwidth pinned ignores mode 2027", func(t *testing.T) {
		t.Setenv(envconfig.WidthMethod, "wcwidth")
		m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
		updated, _ := m.Update(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeSet})
		_ = updated.(*bubbleModel)
		if got := textview.ActiveWidthMethod(); got != ansi.WcWidth {
			t.Fatalf("width method=%v, want pinned WcWidth", got)
		}
	})

	t.Run("grapheme pinned starts in grapheme mode", func(t *testing.T) {
		t.Setenv(envconfig.WidthMethod, "grapheme")
		_ = newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
		if got := textview.ActiveWidthMethod(); got != ansi.GraphemeWidth {
			t.Fatalf("width method=%v, want pinned GraphemeWidth", got)
		}
	})
}
