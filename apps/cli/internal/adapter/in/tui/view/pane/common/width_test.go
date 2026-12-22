package common

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
)

func TestPaneContentWidth(t *testing.T) {
	tests := []struct {
		name  string
		width int
		want  int
	}{
		{name: "zero clamps to one", width: 0, want: 1},
		{name: "below inset clamps to one", width: 7, want: 1},
		{name: "equal to inset clamps to one", width: 8, want: 1},
		{name: "one past inset", width: 9, want: 1},
		{name: "two past inset", width: 10, want: 2},
		{name: "three past inset", width: 11, want: 3},
		{name: "typical pane", width: 80, want: 72},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PaneContentWidth(tt.width); got != tt.want {
				t.Fatalf("PaneContentWidth(%d) = %d, want %d", tt.width, got, tt.want)
			}
		})
	}
}

func TestPaneHelpWidth(t *testing.T) {
	tests := []struct {
		name  string
		width int
		want  int
	}{
		{name: "zero clamps to one", width: 0, want: 1},
		{name: "below inset clamps to one", width: 5, want: 1},
		{name: "equal to inset clamps to one", width: 6, want: 1},
		{name: "one past inset", width: 7, want: 1},
		{name: "two past inset", width: 8, want: 2},
		{name: "three past inset", width: 9, want: 3},
		{name: "four past inset", width: 10, want: 4},
		{name: "typical pane", width: 80, want: 74},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PaneHelpWidth(tt.width); got != tt.want {
				t.Fatalf("PaneHelpWidth(%d) = %d, want %d", tt.width, got, tt.want)
			}
		})
	}
}

func TestWideContentWidth(t *testing.T) {
	if got := WideContentWidth(0); got != 1 {
		t.Fatalf("WideContentWidth(0) = %d, want 1", got)
	}
	if got := WideContentWidth(4); got != 1 {
		t.Fatalf("WideContentWidth(4) = %d, want 1", got)
	}
	if got := WideContentWidth(80); got != 76 {
		t.Fatalf("WideContentWidth(80) = %d, want 76", got)
	}
}

func TestJoinLeftRight(t *testing.T) {
	t.Run("empty right truncates left", func(t *testing.T) {
		got := JoinLeftRight("abcdef", "", 4)
		if textview.Width(got) > 4 {
			t.Fatalf("width(%q) = %d, want <= 4", got, textview.Width(got))
		}
	})
	t.Run("aligns with at least two spaces", func(t *testing.T) {
		got := JoinLeftRight("Title", "meta", 16)
		if got != "Title       meta" {
			t.Fatalf("got %q", got)
		}
	})
	t.Run("drops right when gap is under two", func(t *testing.T) {
		got := JoinLeftRight("Title", "meta", 10)
		if got != "Title" {
			t.Fatalf("got %q, want Title", got)
		}
	})
	t.Run("measures ANSI and wide CJK glyphs by visual width", func(t *testing.T) {
		left := "\x1b[32m日本語\x1b[0m"
		got := JoinLeftRight(left, "ok", 12)
		if w := ansi.StringWidth(got); w != 12 {
			t.Fatalf("visual width of %q = %d, want 12", got, w)
		}
	})
}
