//go:build desktop || desktop_gio

package runtime

import (
	"strings"
	"testing"
)

func TestFoldContainsRunesMatchesLowercaseContains(t *testing.T) {
	cases := []struct {
		s     string
		query string
	}{
		{"gpt-4o-mini", "GPT"},
		{"GPT-4o", "gpt"},
		{"claude-sonnet-4-5", "SONNET"},
		{"no-match-here", "xyz"},
		{"Äpfel-Kuchen", "äpfel"},
		{"Σigma", "σ"},
		{"Σigma", "ς"},
		{"İstanbul", "i"},
		{"abc", ""},
		{"", "x"},
		{"a", "A"},
	}
	for _, tc := range cases {
		want := strings.Contains(strings.ToLower(tc.s), strings.ToLower(tc.query))
		got := foldContainsRunes(tc.s, []rune(strings.ToLower(tc.query)))
		if got != want {
			t.Errorf("foldContainsRunes(%q, %q) = %v, want %v (lowercase-contains semantics)", tc.s, tc.query, got, want)
		}
	}
}
