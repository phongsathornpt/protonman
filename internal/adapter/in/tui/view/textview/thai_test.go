package textview

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

func TestParseWidthMode(t *testing.T) {
	cases := map[string]WidthMode{
		"":         WidthModeAuto,
		"auto":     WidthModeAuto,
		"AUTO":     WidthModeAuto,
		"wcwidth":  WidthModeWcWidth,
		"wc":       WidthModeWcWidth,
		"grapheme": WidthModeGrapheme,
		"unicode":  WidthModeGrapheme,
		"2027":     WidthModeGrapheme,
	}
	for raw, want := range cases {
		got, err := ParseWidthMode(raw)
		if err != nil || got != want {
			t.Fatalf("ParseWidthMode(%q) = (%v, %v), want (%v, nil)", raw, got, err, want)
		}
	}
	if _, err := ParseWidthMode("invalid"); err == nil {
		t.Fatal("expected error for invalid width mode")
	}
}

func TestNormalizeThai(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"plain_ascii_passthrough", "hello world", "hello world"},
		{"canonical_sara_am", "น้ำใจ", "น้ำใจ"},
		{"nikhahit_sara_aa", "ก\u0e4d\u0e32ลัง", "กำลัง"},
		{"tone_nikhahit_sara_aa", "น\u0e49\u0e4d\u0e32ใจ", "น้ำใจ"},
		{"nikhahit_tone_sara_aa", "น\u0e4d\u0e49\u0e32ใจ", "น้ำใจ"},
		{"standalone_nikhahit_kept", "a\u0e4db", "a\u0e4db"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeThai(tc.in); got != tc.want {
				t.Fatalf("NormalizeThai(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestWrapLinesThaiZWSP(t *testing.T) {
	text := "ทดสอบ\u200bการตัด\u200bบรรทัด\u200bภาษาไทย"
	lines := WrapLines(text, 12)
	if len(lines) < 2 {
		t.Fatalf("expected ZWSP wrapping, got %#v", lines)
	}
	for i, line := range lines {
		if strings.HasSuffix(line, "\u200b") {
			t.Fatalf("line %d kept trailing ZWSP: %q", i, line)
		}
		if Width(line) > 12 {
			t.Fatalf("line %d width=%d exceeds 12: %q", i, Width(line), line)
		}
		if !utf8.ValidString(line) {
			t.Fatalf("line %d invalid UTF-8: %q", i, line)
		}
	}
}

func TestWrapLinesThaiPreventsOrphanLeadingVowel(t *testing.T) {
	// Break falls right after leading vowel เ if naive wrapping is used.
	text := "ทดสอบภาษาไทยเพื่อดูการตัดบรรทัด"
	for _, method := range []ansi.Method{ansi.WcWidth, ansi.GraphemeWidth} {
		useWidthMethod(t, method)
		for _, width := range []int{10, 12, 14, 16} {
			lines := WrapLines(text, width)
			for i := 0; i < len(lines)-1; i++ {
				runes := []rune(lines[i])
				if len(runes) == 0 {
					continue
				}
				last := runes[len(runes)-1]
				if isThaiLeadingVowel(last) {
					t.Errorf("method=%v width=%d line %d ends with orphan leading vowel %q: %#v", method, width, i, last, lines)
				}
				nextRunes := []rune(lines[i+1])
				if len(nextRunes) > 0 && isThaiNoLineStart(nextRunes[0]) {
					t.Errorf("method=%v width=%d line %d starts with dependent mark %q: %#v", method, width, i+1, nextRunes[0], lines)
				}
			}
		}
	}
}

func TestThaiStackedMarksWidthAndValidity(t *testing.T) {
	samples := []string{"น้ำ", "กู้", "ปี้", "ฟื้น", "ฎุ", "ฏู", "ฐิ", "ญู", "ผู้ใช้งานญี่ปุ่น"}
	for _, method := range []ansi.Method{ansi.WcWidth, ansi.GraphemeWidth} {
		useWidthMethod(t, method)
		for _, s := range samples {
			wrapped := WrapLines(s, 4)
			joined := strings.Join(wrapped, "")
			if joined != s {
				t.Fatalf("method=%v WrapLines(%q) altered content: %q", method, s, joined)
			}
			for _, line := range wrapped {
				if !utf8.ValidString(line) {
					t.Fatalf("invalid utf8 in %q", line)
				}
			}
		}
	}
}

func TestMarkdownThaiWrapBeforeStyleKeepsBoldAndLinkAcrossLines(t *testing.T) {
	input := "**ข้อความภาษาไทยยาวมากๆเพื่อทดสอบตัวหนาข้ามบรรทัด**"
	lines := RenderMarkdownBodyWrapped(input, 16)
	if len(lines) < 2 {
		t.Fatalf("expected bold Thai text to wrap, got %#v", lines)
	}
	for i, line := range lines {
		plain := ansi.Strip(line)
		if strings.Contains(plain, "**") {
			t.Fatalf("line %d leaked raw markdown delimiter **: %q", i, plain)
		}
		if Width(line) > 16 {
			t.Fatalf("line %d width=%d exceeds 16: %q", i, Width(line), plain)
		}
	}

	linkLine := "ดู [เอกสาร](https://example.com/very/long/path/that/must/not/inflate/line/width) ได้เลย"
	linkWrapped := RenderMarkdownBodyWrapped(linkLine, 30)
	if len(linkWrapped) != 1 {
		t.Fatalf("URL inflated visible wrap width: %#v", linkWrapped)
	}
	if got := ansi.Strip(linkWrapped[0]); got != "ดู เอกสาร ได้เลย" {
		t.Fatalf("link render = %q, want %q", got, "ดู เอกสาร ได้เลย")
	}
}

func TestMarkdownFenceDoesNotNormalizeThai(t *testing.T) {
	decomposed := "const s = \"น\u0e49\u0e4d\u0e32\""
	state := MarkdownState{}
	_ = RenderMarkdownLine("```go", 80, &state)
	lines := RenderMarkdownLine(decomposed, 80, &state)
	if len(lines) != 1 || !strings.Contains(ansi.Strip(lines[0]), "\u0e4d\u0e32") {
		t.Fatalf("fenced code block altered decomposed Thai bytes: %#v", lines)
	}
	_ = RenderMarkdownLine("```", 80, &state)
	prose := RenderMarkdownLine("น\u0e49\u0e4d\u0e32", 80, &state)
	if len(prose) != 1 || !strings.Contains(ansi.Strip(prose[0]), "น้ำ") {
		t.Fatalf("prose line did not normalize decomposed Sara Am: %#v", prose)
	}
}
