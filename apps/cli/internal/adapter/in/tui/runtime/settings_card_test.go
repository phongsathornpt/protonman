package runtime

import (
	"image/color"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/paneutil"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
)

func TestSettingsCardCentersAndWrapsRows(t *testing.T) {
	ctx := paneRenderContext{width: 108, height: 34}
	rows := []string{
		tuistyle.SettingsHeaderStyle.Render("Providers"),
		strings.Repeat("long provider row ", 8),
		"",
		"footer",
	}
	rendered := ansi.Strip(paneutil.RenderSettingsCard(ctx.width, ctx.height, color.RGBA{}, rows))
	lines := strings.Split(rendered, "\n")
	if len(lines) < 4 {
		t.Fatalf("rendered lines = %d, want card and content", len(lines))
	}
	if i := strings.Index(lines[0], "Providers"); i <= 0 {
		t.Fatalf("panel is not centered: %q", lines[0])
	}
	if strings.Contains(rendered, "╭") || strings.Contains(rendered, "╰") {
		t.Fatalf("settings panel should be borderless: %q", rendered)
	}
	for i, line := range lines {
		if got := textview.Width(line); got > ctx.width {
			t.Fatalf("line %d width = %d > %d: %q", i, got, ctx.width, line)
		}
	}
}

func TestSettingsCardTinyFallbackHasNoBorderOverflow(t *testing.T) {
	ctx := paneRenderContext{width: 24, height: 12}
	rendered := ansi.Strip(paneutil.RenderSettingsCard(ctx.width, ctx.height, color.RGBA{}, []string{
		"Providers",
		strings.Repeat("long row ", 6),
	}))
	if strings.Contains(rendered, "╭") {
		t.Fatalf("tiny terminal should use borderless fallback: %q", rendered)
	}
	for i, line := range strings.Split(rendered, "\n") {
		if got := textview.Width(line); got > ctx.width {
			t.Fatalf("tiny line %d width = %d > %d: %q", i, got, ctx.width, line)
		}
	}
}

func TestProviderRowDisplayLabelDoesNotDuplicateNeedsKey(t *testing.T) {
	item := providerSelectItem{displayName: "OpenCode Go", needsKey: true}
	label := providerRowDisplayLabel(item)
	if strings.Contains(label, "needs key") {
		t.Fatalf("row label duplicates marker: %q", label)
	}
	free := providerSelectItem{displayName: "OpenCode (Free)", isFree: true}
	if got := providerRowDisplayLabel(free); strings.Contains(got, "FREE") {
		t.Fatalf("free label duplicated Free marker: %q", got)
	}
	bareFree := providerSelectItem{displayName: "DeepSeek", isFree: true}
	if got := providerRowDisplayLabel(bareFree); !strings.Contains(got, "FREE") {
		t.Fatalf("free label = %q, want FREE badge", got)
	}
}

func TestWideSettingsCardMatchesTerminalWidthWithoutClipping(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 36}} {
		ctx := paneRenderContext{width: size[0], height: size[1]}
		rendered := ansi.Strip(renderWideSettingsCard(ctx, color.RGBA{}, []string{
			"Providers",
			strings.Repeat("provider row ", 10),
		}))
		lines := strings.Split(rendered, "\n")
		if len(lines) < 2 {
			t.Fatalf("wide panel rendered too few lines at %dx%d: %q", size[0], size[1], rendered)
		}
		for i, line := range lines {
			if got := textview.Width(line); got != size[0] {
				t.Fatalf("wide panel line %d width = %d, want %d: %q", i, got, size[0], line)
			}
		}
		if strings.Contains(rendered, "╭") || strings.Contains(rendered, "╮") || strings.Contains(rendered, "╰") || strings.Contains(rendered, "╯") {
			t.Fatalf("wide panel should be borderless at %dx%d: %q", size[0], size[1], rendered)
		}
	}
}

func TestBlockingSettingsCardCentersVertically(t *testing.T) {
	ctx := paneRenderContext{width: 120, height: 36}
	rendered := ansi.Strip(paneutil.RenderBlockingSettingsCard(ctx.width, ctx.height, color.RGBA{}, []string{
		"Add provider", "Provider name", "Endpoint (base URL)", "API key",
	}))
	cardHeight := 0
	for _, line := range strings.Split(rendered, "\n") {
		if strings.TrimSpace(line) != "" {
			cardHeight++
		}
	}
	renderedHeight := strings.Count(rendered, "\n") + 1
	if trailing := renderedHeight - cardHeight; trailing < 4 {
		t.Fatalf("blocking card not vertically centered: card=%d total=%d rendered=%q", cardHeight, renderedHeight, rendered)
	}
	if renderedHeight > ctx.height {
		t.Fatalf("blocking card height = %d exceeds terminal height %d", renderedHeight, ctx.height)
	}
}

func TestSettingsActionFooterKeepsPrimaryActionOnNarrowWidths(t *testing.T) {
	actions := []settingsActionItem{
		{key: "esc", label: "Go Back"},
		{key: "enter", label: "Connect", primary: true},
	}
	if got := ansi.Strip(settingsActionFooter(70, "tab fields", actions...)); !strings.Contains(got, "tab fields") || !strings.HasSuffix(got, "Connect enter") {
		t.Fatalf("wide action footer = %q", got)
	}
	narrow := ansi.Strip(settingsActionFooter(18, "tab fields", actions...))
	if !strings.Contains(narrow, "Connect") || textview.Width(narrow) > 18 {
		t.Fatalf("narrow action footer lost primary action or overflowed: %q", narrow)
	}
}

func TestBelowComposerSettingsPaneHasGapAndMatchesComposerWidth(t *testing.T) {
	m := newTestSkillsModel(t, 1)
	m.resize(120, 36)
	m.executeCommand("/provider")
	plain := strings.Split(ansi.Strip(m.View().Content), "\n")
	composerBottom := -1
	for i, line := range plain {
		if strings.Trim(line, "─") == "" && textview.Width(line) == 120 {
			composerBottom = i
		}
	}
	if composerBottom < 0 {
		t.Fatalf("composer bottom rail missing from view: %q", strings.Join(plain, "\n"))
	}
	if composerBottom+2 >= len(plain) || strings.TrimSpace(plain[composerBottom+1]) != "" {
		t.Fatalf("expected one blank gap after composer, got:\n%s", strings.Join(plain[composerBottom:], "\n"))
	}
	cardTop := plain[composerBottom+2]
	if !strings.Contains(cardTop, "Providers") || strings.Contains(cardTop, "╭") {
		t.Fatalf("expected borderless settings header after gap, got %q", cardTop)
	}
	if got := textview.Width(cardTop); got != 120 {
		t.Fatalf("settings card width = %d, want composer width 120: %q", got, cardTop)
	}
	if strings.Contains(strings.Join(plain, "\n"), "current ·") {
		t.Fatalf("below-composer providers pane repeated selected status: %q", strings.Join(plain, "\n"))
	}
}

func TestSettingsRowsScaleDownForShortTerminals(t *testing.T) {
	if got := modelSetupVisibleRows(36); got != 6 {
		t.Fatalf("model rows at 36 rows = %d, want 6", got)
	}
	if got := modelSetupVisibleRows(24); got != 4 {
		t.Fatalf("model rows at 24 rows = %d, want 4", got)
	}
	if got := modelSetupVisibleRows(18); got != 3 {
		t.Fatalf("model rows at 18 rows = %d, want 3", got)
	}
	if got := modelSetupVisibleRows(12); got != 2 {
		t.Fatalf("model rows at 12 rows = %d, want 2", got)
	}
	if got := providerSelectVisibleRows(24); got != 4 {
		t.Fatalf("provider rows at 24 rows = %d, want 4", got)
	}
}

func TestProviderEditorUsesCenteredCardAndActionFooter(t *testing.T) {
	m := newTestSkillsModel(t, 1)
	m.resize(120, 36)
	m.executeCommand("/provider add")
	plain := ansi.Strip(m.View().Content)
	for _, want := range []string{
		"Add provider", "Protocol: openai-compatible · Step 1 of 2 · Connection",
		"Provider name", "Endpoint (base URL)", "API key (optional)",
		"tab fields", "Go Back esc", "Connect enter",
	} {
		if !strings.Contains(plain, want) {
			t.Fatalf("provider editor missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "╭") || strings.Contains(plain, "╰") {
		t.Fatalf("provider editor should be borderless:\n%s", plain)
	}
	lines := strings.Split(plain, "\n")
	bottom := -1
	for i, line := range lines {
		if strings.Contains(line, "Connect enter") {
			bottom = i
		}
	}
	if bottom < 0 {
		t.Fatalf("provider editor footer missing:\n%s", plain)
	}
	if bottom != len(lines)-1 {
		t.Fatalf("provider editor footer row=%d, want pinned to bottom row=%d:\n%s", bottom, len(lines)-1, plain)
	}
	for _, line := range lines {
		if strings.Contains(line, "Add provider") {
			if indent := len(line) - len(strings.TrimLeft(line, " ")); indent > 4 {
				t.Fatalf("provider editor should be left-aligned, got indent=%d:\n%s", indent, plain)
			}
			break
		}
	}
}
