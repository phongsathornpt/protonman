package toolview

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

func TestFormatGrepViewFoldsAndHandlesUnicodeCaseFolding(t *testing.T) {
	lines := make([]string, 0, 20)
	for i := 1; i <= 20; i++ {
		lines = append(lines, fmt.Sprintf("a.go:%d: İstanbul Kelvin value %d", i, i))
	}
	out := FormatGrepView(lines, "istanbul|kelvin", 60)
	if len(out) != 5 {
		t.Fatalf("folded lines = %d, want 5 (3 head + fold + 1 tail)", len(out))
	}
	plainFold := ansi.Strip(out[3])
	if !strings.Contains(plainFold, "16 more") {
		t.Fatalf("fold marker = %q, want 16 more", plainFold)
	}
	for i, line := range out {
		if !utf8.ValidString(line) {
			t.Fatalf("line %d has invalid UTF-8: %q", i, line)
		}
	}
	if got := ansi.Strip(out[0]); !strings.Contains(got, "İstanbul") {
		t.Fatalf("first line corrupted UTF-8: %q", got)
	}
	if got := ansi.Strip(highlightGrepTerms("Kelvin", []string{"kelvin"})); got != "Kelvin" {
		t.Fatalf("kelvin highlight corrupted text: %q", got)
	}
	if got := ansi.Strip(highlightGrepTerms("İstanbul", []string{"istanbul"})); got != "İstanbul" {
		t.Fatalf("istanbul highlight corrupted text: %q", got)
	}
}
