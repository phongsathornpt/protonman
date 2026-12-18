package textview

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

func TestTerminalCellWidthUnicode(t *testing.T) {
	for _, tc := range []struct {
		text string
		want int
	}{
		{"กำลัง", 4},
		{"น้ำ", 2},
		{"กั", 1},
		{"你好", 4},
		{"👨‍💻", 4},
	} {
		if got := Width(tc.text); got != tc.want {
			t.Errorf("Width(%q)=%d want=%d", tc.text, got, tc.want)
		}
	}
}

func TestTruncateEllipsisPreservesGraphemeClusters(t *testing.T) {
	for _, tc := range []struct {
		text  string
		width int
		want  string
	}{
		{"กัขค", 2, "กั…"},
		{"กำลัง", 3, "กำ…"},
		{"น้ำใจ", 3, "น้ำ…"},
		{"👨‍💻abc", 5, "👨‍💻…"},
		{"你好世界", 5, "你好…"},
	} {
		got := TruncateEllipsis(tc.text, tc.width)
		if got != tc.want {
			t.Errorf("TruncateEllipsis(%q,%d)=%q want=%q", tc.text, tc.width, got, tc.want)
		}
		if !utf8.ValidString(got) || Width(got) > tc.width {
			t.Errorf("invalid terminal truncation %q width=%d", got, Width(got))
		}
	}
}

func TestPadRightUsesTerminalCells(t *testing.T) {
	got := PadRight("กั", 4)
	if Width(got) != 4 || !strings.HasPrefix(got, "กั") {
		t.Fatalf("PadRight=%q width=%d", got, Width(got))
	}
}

func TestWrapLinesKeepsThaiGraphemeClustersIntact(t *testing.T) {
	got := WrapLines("กัขค", 1)
	want := []string{"กั", "ข", "ค"}
	if len(got) != len(want) {
		t.Fatalf("WrapLines=%q want=%q", got, want)
	}
	for i := range want {
		if got[i] != want[i] || !utf8.ValidString(got[i]) || Width(got[i]) > 1 {
			t.Fatalf("WrapLines[%d]=%q want=%q width=%d", i, got[i], want[i], Width(got[i]))
		}
	}
}

func TestWrapLinesPreservesANSISequencesAcrossNarrowWrap(t *testing.T) {
	styled := "\x1b[90m/workspace/project/internal/\x1b[m\x1b[1;36ma-very-long-file-name.go\x1b[m\x1b[90m …\x1b[m"
	lines := WrapLines(styled, 24)
	plain := ansi.Strip(strings.Join(lines, ""))
	if plain != "/workspace/project/internal/a-very-long-file-name.go …" {
		t.Fatalf("wrapped ANSI text corrupted visible content: %q", plain)
	}
	for _, line := range lines {
		if width := Width(line); width > 24 {
			t.Fatalf("wrapped ANSI line width=%d want <=24: %q", width, line)
		}
	}
}

func TestTruncateLeftEllipsisPreservesUsefulSuffix(t *testing.T) {
	got := TruncateLeftEllipsis("/workspace/project/file.go", 12)
	if got != "…ect/file.go" {
		t.Fatalf("left truncation = %q", got)
	}
	if Width(got) > 12 {
		t.Fatalf("left truncation width=%d", Width(got))
	}
}

func TestTruncateUsesWcWidthAndPreservesANSISequences(t *testing.T) {
	styled := "\x1b[31mน้ำใจ\x1b[0m"
	got := Truncate(styled, 2)
	if Width(got) > 2 {
		t.Fatalf("Truncate width=%d want <=2: %q", Width(got), got)
	}
	if plain := ansi.Strip(got); plain != "น้ำ" {
		t.Fatalf("Truncate plain=%q want %q", plain, "น้ำ")
	}
	if !strings.HasSuffix(got, "\x1b[0m") {
		t.Fatalf("Truncate dropped closing ANSI sequence: %q", got)
	}
}

func TestCutUsesWcWidthAndPreservesGraphemes(t *testing.T) {
	styled := "\x1b[31mน้ำใจ\x1b[0m"
	for _, tc := range []struct {
		left, right int
		want        string
	}{
		{0, 2, "น้ำ"},
		{2, 4, "ใจ"},
		{1, 3, "ใ"},
	} {
		got := Cut(styled, tc.left, tc.right)
		if plain := ansi.Strip(got); plain != tc.want {
			t.Fatalf("Cut(%d,%d)=%q want %q", tc.left, tc.right, plain, tc.want)
		}
		if Width(got) > tc.right-tc.left {
			t.Fatalf("Cut(%d,%d) width=%d exceeds interval", tc.left, tc.right, Width(got))
		}
	}
}

func TestHardWrapLinesUsesWcWidthAndPreservesContent(t *testing.T) {
	text := "ช่วยทำน้ำและกำลังทดสอบภาษาไทยให้ยาวขึ้นเรื่อยๆ"
	lines := HardWrapLines(text, 10)
	if len(lines) < 2 {
		t.Fatalf("HardWrapLines returned %d line(s), want wrapping: %q", len(lines), lines)
	}
	for i, line := range lines {
		if got := Width(line); got > 10 {
			t.Fatalf("line %d width=%d want <=10: %q", i, got, line)
		}
	}
	if got := strings.Join(lines, ""); got != text {
		t.Fatalf("HardWrapLines changed content: got %q want %q", got, text)
	}
}

func TestFitLinesPadsAndClampsThaiRows(t *testing.T) {
	got := strings.Split(FitLines("น้ำใจ\nสวัสดีครับ", 8), "\n")
	if len(got) != 2 {
		t.Fatalf("FitLines returned %d lines, want 2: %q", len(got), got)
	}
	for i, line := range got {
		if width := Width(line); width != 8 {
			t.Fatalf("line %d width=%d want 8: %q", i, width, line)
		}
	}
	if plain := strings.TrimRight(ansi.Strip(got[0]), " "); plain != "น้ำใจ" {
		t.Fatalf("short Thai row altered: %q", plain)
	}
}

func TestFitLineGridPadsToHeightAndClampsWidth(t *testing.T) {
	if got := FitLineGrid([]string{"x"}, 0, 4); got != "" {
		t.Fatalf("zero width grid = %q, want empty", got)
	}
	if got := FitLineGrid([]string{"x"}, 4, 0); got != "" {
		t.Fatalf("zero height grid = %q, want empty", got)
	}
	rows := strings.Split(FitLineGrid([]string{"น้ำใจ", "too long line here", "mid"}, 8, 5), "\n")
	if len(rows) != 5 {
		t.Fatalf("FitLineGrid returned %d rows, want 5: %q", len(rows), rows)
	}
	for i, row := range rows {
		if width := Width(row); width != 8 {
			t.Fatalf("row %d width=%d want 8: %q", i, width, row)
		}
	}
	if plain := strings.TrimRight(ansi.Strip(rows[0]), " "); plain != "น้ำใจ" {
		t.Fatalf("short Thai row altered: %q", plain)
	}
	if rows[2] != "mid     " {
		t.Fatalf("padded row = %q, want %q", rows[2], "mid     ")
	}
	for i := 3; i < len(rows); i++ {
		if rows[i] != "        " {
			t.Fatalf("blank row %d = %q, want 8 spaces", i, rows[i])
		}
	}
}

func useWidthMethod(t *testing.T, method ansi.Method) {
	t.Helper()
	previous := ActiveWidthMethod()
	SetWidthMethod(method)
	t.Cleanup(func() { SetWidthMethod(previous) })
}

func TestWidthFollowsActiveMethod(t *testing.T) {
	cases := []struct {
		name   string
		method ansi.Method
		text   string
		want   int
	}{
		{"wc_thai_cluster", ansi.WcWidth, "น้ำ", 2},
		{"wc_thai_word", ansi.WcWidth, "น้ำใจ", 4},
		{"wc_thai_spacing", ansi.WcWidth, "กำลัง", 4},
		{"wc_zwj_emoji", ansi.WcWidth, "👨‍💻", 4},
		{"grapheme_thai_cluster", ansi.GraphemeWidth, "น้ำ", 1},
		{"grapheme_thai_word", ansi.GraphemeWidth, "น้ำใจ", 3},
		{"grapheme_thai_spacing", ansi.GraphemeWidth, "กำลัง", 3},
		{"grapheme_zwj_emoji", ansi.GraphemeWidth, "👨‍💻", 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useWidthMethod(t, tc.method)
			if got := Width(tc.text); got != tc.want {
				t.Errorf("method=%v Width(%q)=%d want=%d", tc.method, tc.text, got, tc.want)
			}
		})
	}
}

func TestTruncateAndCutFollowActiveMethod(t *testing.T) {
	styled := "\x1b[31mน้ำใจ\x1b[0m"

	useWidthMethod(t, ansi.WcWidth)
	if got := ansi.Strip(Truncate(styled, 2)); got != "น้ำ" {
		t.Fatalf("wcwidth Truncate plain=%q want %q", got, "น้ำ")
	}
	if got := ansi.Strip(Cut(styled, 1, 3)); got != "ใ" {
		t.Fatalf("wcwidth Cut plain=%q want %q", got, "ใ")
	}

	useWidthMethod(t, ansi.GraphemeWidth)
	got := Truncate(styled, 2)
	if Width(got) > 2 || ansi.Strip(got) != "น้ำใ" {
		t.Fatalf("grapheme Truncate=%q plain=%q width=%d", got, ansi.Strip(got), Width(got))
	}
	if !strings.HasSuffix(got, "\x1b[0m") {
		t.Fatalf("grapheme Truncate dropped closing ANSI sequence: %q", got)
	}
	if plain := ansi.Strip(Cut(styled, 1, 3)); plain != "ใจ" {
		t.Fatalf("grapheme Cut plain=%q want %q", plain, "ใจ")
	}
}

func TestHardWrapLinesAndANSIWrapFollowActiveMethod(t *testing.T) {
	t.Run("wcwidth", func(t *testing.T) {
		useWidthMethod(t, ansi.WcWidth)
		if lines := HardWrapLines("น้ำใจ", 2); strings.Join(lines, "|") != "น้ำ|ใจ" {
			t.Fatalf("wcwidth HardWrapLines=%q want [น้ำ ใจ]", lines)
		}
	})
	t.Run("grapheme", func(t *testing.T) {
		useWidthMethod(t, ansi.GraphemeWidth)
		if lines := HardWrapLines("น้ำใจ", 2); strings.Join(lines, "|") != "น้ำใ|จ" {
			t.Fatalf("grapheme HardWrapLines=%q want [น้ำใ จ]", lines)
		}
	})
	for _, tc := range []struct {
		name   string
		method ansi.Method
	}{
		{"wcwidth_ansi", ansi.WcWidth},
		{"grapheme_ansi", ansi.GraphemeWidth},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useWidthMethod(t, tc.method)
			styled := "\x1b[31mน้ำใจ\x1b[0m"
			lines := WrapLines(styled, 2)
			for i, line := range lines {
				if width := Width(line); width > 2 {
					t.Fatalf("ANSI wrap line %d width=%d want <=2: %q", i, width, line)
				}
			}
			if plain := ansi.Strip(strings.Join(lines, "")); plain != "น้ำใจ" {
				t.Fatalf("ANSI wrap plain=%q want %q", plain, "น้ำใจ")
			}
		})
	}
}

func TestSanitizeNeutralizesProgressControlSequences(t *testing.T) {
	input := "10%\r20%\r\x1b[2K100%"
	got := Sanitize(input)
	if strings.ContainsAny(got, "\r\x1b") {
		t.Fatalf("sanitized progress retained terminal control bytes: %q", got)
	}
	for _, want := range []string{"10%", "20%", "100%"} {
		if !strings.Contains(got, want) {
			t.Fatalf("sanitized progress lost %q: %q", want, got)
		}
	}
	if !utf8.ValidString(got) {
		t.Fatalf("sanitized progress is invalid UTF-8: %q", got)
	}
}
