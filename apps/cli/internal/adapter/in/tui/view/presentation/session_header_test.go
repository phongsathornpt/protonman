package presentation

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
)

func TestRenderSessionHeaderFull(t *testing.T) {
	got := ansi.Strip(RenderSessionHeader(SessionHeaderModel{Width: 80, Model: "qwen3.8-27b", LowConcurrency: true, GoalActive: true, Branch: "feat/tui-brand"}))
	want := "   /\\      protonMAN\n" +
		"  /__\\     qwen3.8-27b · low · goal active\n" +
		" <____>\n" +
		" /|__|\\    feat/tui-brand"
	if got != want {
		t.Fatalf("session header mismatch:\n got: %q\nwant: %q", got, want)
	}
}

func TestRenderSessionHeaderMetaUsesSemanticHierarchy(t *testing.T) {
	got := renderSessionHeaderMeta(SessionHeaderModel{
		Model:          "qwen3.8-27b",
		LowConcurrency: true,
		GoalActive:     true,
	}, 80)

	if !strings.Contains(got, tuistyle.SystemStyle.Render("qwen3.8-27b")) {
		t.Fatalf("model does not use system style: %q", got)
	}
	if !strings.Contains(got, tuistyle.MutedStyle.Render("low")) {
		t.Fatalf("low-concurrency flag does not use muted style: %q", got)
	}
	if !strings.Contains(got, tuistyle.FocusStyle.Render("goal active")) {
		t.Fatalf("goal flag does not use focus style: %q", got)
	}
}

func TestRenderSessionHeaderIncludesVisionWhenSupported(t *testing.T) {
	// Default ASCII profile
	got := renderSessionHeaderMeta(SessionHeaderModel{
		Model:  "gpt-4o",
		Vision: true,
	}, 80)

	if !strings.Contains(got, "vision") || !strings.Contains(got, "*") {
		t.Fatalf("expected ASCII vision flag in header: %q", got)
	}

	// Unicode profile
	unicodeGot := renderSessionHeaderMeta(SessionHeaderModel{
		Model:  "gpt-4o",
		Vision: true,
		Icons:  tuistyle.UnicodeIcons,
	}, 80)

	if !strings.Contains(unicodeGot, "vision") || !strings.Contains(unicodeGot, strings.TrimSpace(tuistyle.UnicodeIcons.Vision)) {
		t.Fatalf("expected Unicode vision flag in header: %q", unicodeGot)
	}
	if strings.Contains(unicodeGot, "👁") {
		t.Fatalf("Unicode vision flag retained emoji: %q", unicodeGot)
	}
}

func TestRenderSessionHeaderResponsiveWidth(t *testing.T) {
	for _, width := range []int{8, 20, 24, 39, 40, 60, 80, 120} {
		got := RenderSessionHeader(SessionHeaderModel{Width: width, Model: "provider/a-very-long-model", LowConcurrency: true, GoalActive: true, Branch: "feat/tui-brand"})
		for _, line := range strings.Split(got, "\n") {
			if visual := textview.Width(line); visual > width {
				t.Fatalf("width=%d line width=%d: %q", width, visual, ansi.Strip(line))
			}
		}
	}
}

func TestRenderSessionHeaderMinimal(t *testing.T) {
	gotWide := ansi.Strip(RenderSessionHeader(SessionHeaderModel{Width: 80, Minimal: true}))
	if gotWide != "◆ protonMAN" {
		t.Fatalf("wide minimal header = %q, want '◆ protonMAN'", gotWide)
	}

	gotNarrow := ansi.Strip(RenderSessionHeader(SessionHeaderModel{Width: 5, Minimal: true}))
	if gotNarrow != "proto" {
		t.Fatalf("narrow minimal header = %q, want 'proto'", gotNarrow)
	}

	if gotZero := RenderSessionHeader(SessionHeaderModel{Width: 0, Minimal: true}); gotZero != "" {
		t.Fatalf("zero-width minimal header = %q, want empty", gotZero)
	}
}

func TestRenderSessionHeaderCompactUsesGlyphBrandAndEllipsis(t *testing.T) {
	got := ansi.Strip(RenderSessionHeader(SessionHeaderModel{
		Width:   25,
		Compact: true,
		Model:   "provider/a-very-long-model-name-exceeding-width",
	}))
	lines := strings.Split(got, "\n")
	if len(lines) != 2 {
		t.Fatalf("compact lines = %d, want 2: %q", len(lines), got)
	}
	if lines[0] != "◆ protonMAN" {
		t.Fatalf("compact brand = %q, want '◆ protonMAN'", lines[0])
	}
	if !strings.HasSuffix(lines[1], "…") {
		t.Fatalf("compact meta missing ellipsis: %q", lines[1])
	}
}

func TestRenderSessionHeaderFullTruncatesWithEllipsis(t *testing.T) {
	got := ansi.Strip(RenderSessionHeader(SessionHeaderModel{
		Width:  42,
		Model:  "provider/a-very-long-model-that-must-truncate",
		Branch: "feature/super-long-branch-name-that-truncates",
	}))
	lines := strings.Split(got, "\n")
	if len(lines) != 4 {
		t.Fatalf("lines = %d, want 4: %q", len(lines), got)
	}
	if !strings.HasSuffix(lines[1], "…") {
		t.Fatalf("full header meta line 1 missing ellipsis: %q", lines[1])
	}
	if !strings.HasSuffix(lines[3], "…") {
		t.Fatalf("full header context line 3 missing ellipsis: %q", lines[3])
	}
}

func TestRenderSessionHeaderAllFourRowsPopulated(t *testing.T) {
	got := ansi.Strip(RenderSessionHeader(SessionHeaderModel{
		Width:          80,
		Version:        "0.0.11",
		Profile:        "universal",
		Provider:       "protonman",
		Model:          "claude-sonnet-4",
		LowConcurrency: true,
		Workspace:      "~/projects/proton",
		Branch:         "main",
	}))
	lines := strings.Split(got, "\n")
	if len(lines) != 4 {
		t.Fatalf("lines = %d, want 4: %q", len(lines), got)
	}
	for i, want := range []string{"protonMAN 0.0.11", "universal · claude-sonnet-4", "provider protonman · low concurrency", "~/projects/proton · main"} {
		if !strings.Contains(lines[i], want) {
			t.Fatalf("line %d = %q, want substring %q", i, lines[i], want)
		}
	}
}

func TestRenderSessionHeaderLogoUsesFourLineGradient(t *testing.T) {
	got := RenderSessionHeader(SessionHeaderModel{Width: 80, Model: "claude-sonnet-4"})
	lines := strings.Split(got, "\n")
	if len(lines) != 4 {
		t.Fatalf("lines = %d, want 4", len(lines))
	}
	logo := tuistyle.CompactLogoLines()
	for i, mark := range logo {
		want := tuistyle.BrandLogoLineStyles[i].Render(mark)
		if !strings.HasPrefix(lines[i], want) {
			t.Fatalf("line %d missing expected gradient logo prefix:\n got: %q\nwant prefix: %q", i, lines[i], want)
		}
	}
}
