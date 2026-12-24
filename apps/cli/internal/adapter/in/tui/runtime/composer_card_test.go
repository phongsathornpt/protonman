package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
)

func TestComposerCardDimensionsAndCorners(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(80, 24)

	view := m.promptView()
	lines := strings.Split(view, "\n")
	if len(lines) < 3 {
		t.Fatalf("composer card has %d lines, want at least 3: %q", len(lines), view)
	}

	top := ansi.Strip(lines[0])
	bottom := ansi.Strip(lines[len(lines)-1])

	if !strings.Contains(top, "universal") || !strings.Contains(top, "─") || strings.Contains(top, "╭") || strings.Contains(top, "╮") {
		t.Fatalf("top rail unexpected format: %q", top)
	}
	if strings.Contains(bottom, "╰") || strings.Contains(bottom, "╯") || strings.Trim(bottom, "─") != "" {
		t.Fatalf("bottom rail should be a plain horizontal rule: %q", bottom)
	}

	for i, line := range lines {
		if got := textview.Width(line); got != 80 {
			t.Fatalf("row %d width = %d, want 80: %q", i, got, line)
		}
		if i > 0 && i < len(lines)-1 {
			stripped := ansi.Strip(line)
			if strings.HasPrefix(stripped, "│ ") || strings.HasSuffix(stripped, " │") {
				t.Fatalf("middle line %d should not have vertical box borders: %q", i, stripped)
			}
		}
	}
}

func TestComposerCardAdaptiveModeStyles(t *testing.T) {
	t.Run("focused agent mode", func(t *testing.T) {
		m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
		m.resize(80, 24)
		view := m.promptView()
		lines := strings.Split(view, "\n")
		top := lines[0]
		expected := m.buildComposerTopRail(80, tuistyle.ComposerBorderFocused, tuistyle.UnicodeIcons)
		if top != expected {
			t.Fatalf("focused agent mode top rail = %q, want %q", top, expected)
		}
		plain := ansi.Strip(top)
		if !strings.Contains(plain, "universal") {
			t.Fatalf("missing profile badge: %q", plain)
		}
		if strings.Contains(plain, "ask") {
			t.Fatalf("top rail should not carry the permission badge: %q", plain)
		}
		if footer := ansi.Strip(m.footerView()); !strings.Contains(footer, "ask") {
			t.Fatalf("external footer should carry the permission metric: %q", footer)
		}
	})

	t.Run("bash mode", func(t *testing.T) {
		m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
		m.resize(80, 24)
		m.setBashMode(true)
		view := m.promptView()
		top := strings.Split(view, "\n")[0]
		expected := m.buildComposerTopRail(80, tuistyle.ComposerBorderBash, tuistyle.UnicodeIcons)
		if top != expected {
			t.Fatalf("bash mode top rail = %q, want %q", top, expected)
		}
		plain := ansi.Strip(top)
		if !strings.Contains(plain, "! bash direct") {
			t.Fatalf("bash mode badge missing: %q", plain)
		}
	})

	t.Run("plan mode", func(t *testing.T) {
		m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
		m.resize(80, 24)
		m.setPlanEnabled(true)
		view := m.promptView()
		top := strings.Split(view, "\n")[0]
		expected := m.buildComposerTopRail(80, tuistyle.ComposerBorderPlan, tuistyle.UnicodeIcons)
		if top != expected {
			t.Fatalf("plan mode top rail = %q, want %q", top, expected)
		}
		plain := ansi.Strip(top)
		if !strings.Contains(plain, "plan · read-only") {
			t.Fatalf("plan mode badge missing: %q", plain)
		}
	})

	t.Run("permission warning", func(t *testing.T) {
		m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
		m.resize(80, 24)
		m.openPermission(permissionRequest{
			Request:  permission.Request{ToolName: "edit", ToolKind: permission.ToolEdit, Detail: "main.go"},
			Response: make(chan permissionResponse, 1),
		})
		view := m.promptView()
		top := strings.Split(view, "\n")[0]
		expected := m.buildComposerTopRail(80, tuistyle.ComposerBorderWarning, tuistyle.UnicodeIcons)
		if top != expected {
			t.Fatalf("permission mode top rail = %q, want %q", top, expected)
		}
	})

	t.Run("deny error", func(t *testing.T) {
		m := newTestBubbleModel(t, permission.ModeDeny, emptyTodoItems())
		m.resize(80, 24)
		view := m.promptView()
		top := strings.Split(view, "\n")[0]
		expected := m.buildComposerTopRail(80, tuistyle.ComposerBorderError, tuistyle.UnicodeIcons)
		if top != expected {
			t.Fatalf("deny mode top rail = %q, want %q", top, expected)
		}
	})
}

func TestComposerCardMultilineExpansion(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(80, 24)

	// 1 line
	view1 := m.promptView()
	lines1 := strings.Split(view1, "\n")
	if len(lines1) != 3 {
		t.Fatalf("1 line prompt card should have 3 lines, got %d", len(lines1))
	}

	// 3 lines
	m.panes.bottom.prompt().SetValue("line 1\nline 2\nline 3")
	m.requestRelayout()
	m.reconcileLayout()

	view3 := m.promptView()
	lines3 := strings.Split(view3, "\n")
	if len(lines3) != 5 { // top + 3 middle + bottom = 5
		t.Fatalf("3 line prompt card should have 5 lines, got %d", len(lines3))
	}
	if strings.Contains(ansi.Strip(lines3[0]), " lines") {
		t.Fatalf("top rail should not carry a line-count badge: %q", lines3[0])
	}

	// 6 lines
	m.panes.bottom.prompt().SetValue("1\n2\n3\n4\n5\n6")
	m.requestRelayout()
	m.reconcileLayout()

	view6 := m.promptView()
	lines6 := strings.Split(view6, "\n")
	if len(lines6) != 8 { // top + 6 prompt rows + bottom = 8
		t.Fatalf("6 line prompt card should show 6 prompt rows, got %d total rows", len(lines6))
	}

	for i, line := range lines6 {
		if got := textview.Width(line); got != 80 {
			t.Fatalf("multiline row %d width = %d, want 80", i, got)
		}
	}
}

func TestComposerCardAttachmentChipStripAndBackspaceRemoval(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(80, 24)

	// Create temp image
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "screenshot.png")
	if err := os.WriteFile(imgPath, []byte("fake png bytes"), 0644); err != nil {
		t.Fatal(err)
	}

	m.panes.bottom.attachImage(imgPath)

	view := m.promptView()
	lines := strings.Split(view, "\n")
	if len(lines) != 4 { // top + attachments + prompt + bottom = 4
		t.Fatalf("card with attachment should have 4 lines, got %d:\n%s", len(lines), view)
	}

	chipsLine := ansi.Strip(lines[1])
	if !strings.Contains(chipsLine, "screenshot.png") || !strings.Contains(chipsLine, "✕") {
		t.Fatalf("attachment chips line missing filename or remove glyph: %q", chipsLine)
	}

	// Backspace in empty prompt removes the attachment
	cmd := m.handlePromptKey(testKey(tea.KeyBackspace))
	if cmd != nil {
		t.Fatalf("expected nil cmd on attachment removal, got %v", cmd)
	}

	if m.panes.bottom.composer.attachments.Len() != 0 {
		t.Fatalf("attachment was not removed on backspace in empty prompt")
	}

	viewAfter := m.promptView()
	linesAfter := strings.Split(viewAfter, "\n")
	if len(linesAfter) != 3 {
		t.Fatalf("card after attachment removal should return to 3 lines, got %d", len(linesAfter))
	}
}

func TestComposerCardResponsiveBreakpoints(t *testing.T) {
	for _, width := range []int{20, 24, 32, 40, 60, 80, 120} {
		m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
		m.resize(width, 24)
		view := m.promptView()

		if got := lipgloss.Width(view); got > width {
			t.Fatalf("prompt view width=%d exceeds terminal width=%d: %q", got, width, view)
		}

		plain := ansi.Strip(view)
		if width < 24 {
			// LayoutTiny: minimal borderless prompt fallback
			if strings.Contains(plain, "╭") || strings.Contains(plain, "╰") {
				t.Fatalf("tiny terminal %d should not have card corners: %q", width, plain)
			}
		} else {
			// Two-rule borderless composer
			if strings.Contains(plain, "╭") || strings.Contains(plain, "╰") {
				t.Fatalf("terminal width %d should not have rounded box corners: %q", width, plain)
			}
			if !strings.Contains(plain, "─") {
				t.Fatalf("terminal width %d missing composer rule: %q", width, plain)
			}
			lines := strings.Split(view, "\n")
			for i, line := range lines {
				if got := textview.Width(line); got != width {
					t.Fatalf("width %d line %d actual width=%d: %q", width, i, got, line)
				}
			}
		}
	}
}

func TestComposerCardContextualPlaceholders(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(80, 24)

	// Agent mode placeholder
	if got, want := m.panes.bottom.prompt().Placeholder, "Message or /command…"; got != want {
		t.Fatalf("agent idle placeholder = %q, want %q", got, want)
	}

	// Bash mode placeholder
	m.setBashMode(true)
	if got, want := m.panes.bottom.prompt().Placeholder, "Run workspace shell command…"; got != want {
		t.Fatalf("bash mode placeholder = %q, want %q", got, want)
	}

	// Return to agent mode
	m.setBashMode(false)
	if got, want := m.panes.bottom.prompt().Placeholder, "Ask universal to build, test, or type / for commands…"; got != want {
		t.Fatalf("agent restored placeholder = %q, want %q", got, want)
	}
}

func TestComposerCardModelBadgeFollowsHeaderVisibility(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(110, 24)
	m.activeModel = "claude-sonnet-4-5"
	label := modelFooterLabel(m.activeModel)
	if label == "" {
		t.Fatal("expected a model footer label")
	}

	top := ansi.Strip(strings.Split(m.promptView(), "\n")[0])
	if strings.Contains(top, label) {
		t.Fatalf("model badge should stay in the session header when visible: %q", top)
	}

	// A short viewport hides the session header; the card then carries the model.
	m.resize(110, 16)
	m.panes.bottom.push(&slashPaneView{})
	top = ansi.Strip(strings.Split(m.promptView(), "\n")[0])
	if !strings.Contains(top, label) {
		t.Fatalf("model badge missing when the session header is hidden: %q", top)
	}
}

func TestComposerCardBottomMetricOwnsPermission(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(80, 24)
	lines := strings.Split(m.promptView(), "\n")
	if footer := ansi.Strip(m.footerView()); !strings.Contains(footer, "ask") {
		t.Fatalf("external footer should carry the permission mode: %q", footer)
	}

	m.setPlanEnabled(true)
	lines = strings.Split(m.promptView(), "\n")
	top := ansi.Strip(lines[0])
	bottom := ansi.Strip(lines[len(lines)-1])
	if !strings.Contains(top, "plan · read-only") {
		t.Fatalf("plan badge missing from the top rail: %q", top)
	}
	if strings.Contains(bottom, "plan") {
		t.Fatalf("bottom rule should stay plain: %q", bottom)
	}
}

func TestComposerCardBadgeMarkersFollowIconSet(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(80, 24)
	m.icons = tuistyle.ASCIIIcons

	m.setBashMode(true)
	top := ansi.Strip(strings.Split(m.promptView(), "\n")[0])
	if !strings.Contains(top, tuistyle.ASCIIBash+"bash direct") {
		t.Fatalf("bash badge should use the ASCII icon marker: %q", top)
	}

	m.setBashMode(false)
	m.setPlanEnabled(true)
	top = ansi.Strip(strings.Split(m.promptView(), "\n")[0])
	if !strings.Contains(top, tuistyle.ASCIIPlan+"plan · read-only") {
		t.Fatalf("plan badge should use the ASCII icon marker: %q", top)
	}
	if strings.Contains(top, tuistyle.UnicodePlan) {
		t.Fatalf("plan badge should not fall back to the Unicode marker: %q", top)
	}
}
