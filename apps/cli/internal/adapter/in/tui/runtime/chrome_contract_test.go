package runtime

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
)

func TestChromeContractResponsiveHierarchy(t *testing.T) {
	tests := []struct {
		name            string
		width           int
		height          int
		wantHeaderLines int
	}{
		{name: "wide", width: 80, height: 24, wantHeaderLines: 5},
		{name: "compact", width: 32, height: 24, wantHeaderLines: 3},
		{name: "tiny", width: 20, height: 12, wantHeaderLines: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
			m.runner = fakeConversation{}
			m.panes.bottom.setHasRunner(true)
			m.activeModel = "qwen3.8-27b"
			m.resize(tt.width, tt.height)

			frame := m.layout.frame
			if frame.header == "" {
				t.Fatal("responsive chrome unexpectedly hid the session header")
			}
			if got := strings.Count(frame.header, "\n") + 1; got != tt.wantHeaderLines {
				t.Fatalf("header rows = %d, want %d: %q", got, tt.wantHeaderLines, ansi.Strip(frame.header))
			}
			if frame.status != "" {
				t.Fatalf("idle chrome rendered a status row: %q", ansi.Strip(frame.status))
			}
			if frame.composer == "" {
				t.Fatal("idle chrome lost the composer")
			}
			footer := ansi.Strip(frame.footer)
			if !strings.Contains(footer, "?") || !strings.Contains(footer, "ask") {
				t.Fatalf("idle footer lost primary context: %q", footer)
			}
			assertRenderedFrameFits(t, m.View().Content, tt.width, tt.height)
		})
	}
}

func TestChromeContractBusyStatusUsesStableRegion(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.runner = fakeConversation{}
	m.panes.bottom.setHasRunner(true)
	m.activeModel = "qwen3.8-27b"
	m.reducedMotion = true
	m.resize(80, 24)

	idleViewportHeight := m.viewport.Height()
	m.busy = true
	m.activity = "running tests"
	m.requestRelayout()
	m.reconcileLayout()

	status := ansi.Strip(m.layout.frame.status)
	if status != "◌ running tests" {
		t.Fatalf("busy status = %q, want %q", status, "◌ running tests")
	}
	if got := m.viewport.Height(); got != idleViewportHeight-1 {
		t.Fatalf("busy viewport height = %d, want idle %d minus one status row", got, idleViewportHeight)
	}
	if got := m.layout.frame.footer; !strings.Contains(ansi.Strip(got), "ctrl+c cancel turn") || !strings.Contains(ansi.Strip(got), "ask") {
		t.Fatalf("busy chrome footer = %q, want cancel hint and ask mode", ansi.Strip(got))
	}
	assertRenderedFrameFits(t, m.View().Content, 80, 24)
}

func TestChromeContractOrdersIdentityWorkStatusInputContext(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.runner = fakeConversation{}
	m.panes.bottom.setHasRunner(true)
	m.activeModel = "qwen3.8-27b"
	m.reducedMotion = true
	m.resize(80, 24)
	m.appendLine("WORK_SENTINEL")
	m.refreshViewport()
	m.busy = true
	m.activity = "STATUS_SENTINEL"
	m.requestRelayout()
	m.reconcileLayout()

	view := ansi.Strip(m.View().Content)
	identity := strings.Index(view, "protonMAN")
	work := strings.Index(view, "WORK_SENTINEL")
	status := strings.Index(view, "STATUS_SENTINEL")
	composer := strings.Index(view, "> ")
	footer := strings.Index(view, "ctrl+c cancel turn")
	positions := []struct {
		name string
		pos  int
	}{{"identity", identity}, {"work", work}, {"status", status}, {"composer", composer}, {"footer", footer}}
	for _, item := range positions {
		if item.pos < 0 {
			t.Fatalf("%s marker missing from composed view: %q", item.name, view)
		}
	}
	if !(identity < work && work < status && status < composer && composer < footer) {
		t.Fatalf("chrome hierarchy changed: identity=%d work=%d status=%d composer=%d footer=%d", identity, work, status, composer, footer)
	}
}

func TestChromeContractComposerAppearsExactlyOnce(t *testing.T) {
	for _, size := range [][2]int{{60, 16}, {72, 20}, {80, 24}, {120, 32}} {
		m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
		m.runner = fakeConversation{}
		m.panes.bottom.setHasRunner(true)
		m.resize(size[0], size[1])
		view := ansi.Strip(m.View().Content)
		if got := strings.Count(view, "> "); got != 1 {
			t.Fatalf("composer count at %dx%d = %d, want 1", size[0], size[1], got)
		}
	}
}

func TestViewSetsWindowTitle(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.workDir = "/Users/you/projects/proton"
	m.resize(80, 24)
	if got := m.View().WindowTitle; got != "protonman — /Users/you/projects/proton" {
		t.Fatalf("WindowTitle = %q, want %q", got, "protonman — /Users/you/projects/proton")
	}

	m.workDir = ""
	m.sessionHeaderCache.rWorkspace = ""
	if got := m.View().WindowTitle; got != "protonman" {
		t.Fatalf("WindowTitle without workspace = %q, want %q", got, "protonman")
	}

	m.layout.width = 0
	m.layout.height = 0
	m.sessionHeaderCache.rWorkspace = "~/projects/proton"
	if got := m.View().WindowTitle; got != "protonman — ~/projects/proton" {
		t.Fatalf("startup WindowTitle = %q, want %q", got, "protonman — ~/projects/proton")
	}
}

func TestIdleContextFooterIsReadOnlyUntilPrimed(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(120, 36)
	m.idleFooterValid = false
	m.idleFooterVal = ""
	m.idleFooterKey = idleFooterCacheKey{}

	got := m.idleContextFooter()
	if got == "" {
		t.Fatal("idleContextFooter returned empty string")
	}
	if m.idleFooterValid || m.idleFooterVal != "" {
		t.Fatalf("idleContextFooter mutated cache during read-only call: valid=%v val=%q", m.idleFooterValid, m.idleFooterVal)
	}

	m.primeViewCaches()
	if !m.idleFooterValid || m.idleFooterVal != got {
		t.Fatalf("primeViewCaches did not populate idle footer cache: valid=%v val=%q", m.idleFooterValid, m.idleFooterVal)
	}
}

func TestBashModeReplacesEmptyWelcomeLines(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(120, 36)
	m.setBashMode(true)
	m.primeViewCaches()

	got := ansi.Strip(m.View().Content)
	if !strings.Contains(got, "! toggles workspace shell mode.") {
		t.Fatalf("bash mode empty viewport missing shell hint:\n%s", got)
	}
	if strings.Contains(got, "Quick start") {
		t.Fatalf("bash mode empty viewport should not show Quick start:\n%s", got)
	}
}

func TestProviderEditorInputsHaveNoDuplicatePrompt(t *testing.T) {
	pv := newProviderPaneViewWithPreset("")
	if pv.nameInput.Prompt != "" || pv.endpointInput.Prompt != "" || pv.apiKeyInput.Prompt != "" {
		t.Fatalf("expected empty textinput prompts to avoid duplicate '>', got name=%q endpoint=%q key=%q",
			pv.nameInput.Prompt, pv.endpointInput.Prompt, pv.apiKeyInput.Prompt)
	}
}
