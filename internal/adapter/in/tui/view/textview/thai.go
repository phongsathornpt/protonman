package textview

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// WidthMode controls how terminal cell width is selected.
type WidthMode uint8

const (
	// WidthModeAuto starts in wcwidth and switches to grapheme width on DEC mode 2027.
	WidthModeAuto WidthMode = iota
	// WidthModeWcWidth locks cell accounting to legacy wcwidth.
	WidthModeWcWidth
	// WidthModeGrapheme locks cell accounting to Unicode grapheme-cluster width.
	WidthModeGrapheme
)

// ParseWidthMode parses auto, wcwidth, or grapheme (case-insensitive).
func ParseWidthMode(raw string) (WidthMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return WidthModeAuto, nil
	case "wcwidth", "wc":
		return WidthModeWcWidth, nil
	case "grapheme", "unicode", "2027":
		return WidthModeGrapheme, nil
	default:
		return WidthModeAuto, fmt.Errorf("unknown width method %q (want auto, wcwidth, or grapheme)", raw)
	}
}

const (
	runeThaiNikhahit = '\u0e4d' // ํ
	runeThaiSaraAA   = '\u0e32' // า
	runeThaiSaraAm   = '\u0e33' // ำ
	runeZWSP         = '\u200b'
)

// NormalizeThai collapses common decomposed Sara Am sequences (often pasted
// from macOS PDFs/browsers) into canonical U+0E33 so width accounting and glyph
// shaping stay consistent. Strings without U+0E4D return unchanged with zero
// allocation.
func NormalizeThai(text string) string {
	if !strings.ContainsRune(text, runeThaiNikhahit) {
		return text
	}
	runes := []rune(text)
	var out strings.Builder
	out.Grow(len(text))
	changed := false
	for i := 0; i < len(runes); {
		r := runes[i]
		if r == runeThaiNikhahit && i+1 < len(runes) {
			// ํ + า -> ำ
			if runes[i+1] == runeThaiSaraAA {
				out.WriteRune(runeThaiSaraAm)
				i += 2
				changed = true
				continue
			}
			// ํ + tone + า -> tone + ำ
			if i+2 < len(runes) && isThaiToneMark(runes[i+1]) && runes[i+2] == runeThaiSaraAA {
				out.WriteRune(runes[i+1])
				out.WriteRune(runeThaiSaraAm)
				i += 3
				changed = true
				continue
			}
		}
		// tone + ํ + า -> tone + ำ
		if isThaiToneMark(r) && i+2 < len(runes) && runes[i+1] == runeThaiNikhahit && runes[i+2] == runeThaiSaraAA {
			out.WriteRune(r)
			out.WriteRune(runeThaiSaraAm)
			i += 3
			changed = true
			continue
		}
		out.WriteRune(r)
		i++
	}
	if !changed {
		return text
	}
	return out.String()
}

func isThaiRune(r rune) bool {
	return r >= 0x0e00 && r <= 0x0e7f
}

func isThaiToneMark(r rune) bool {
	return r >= 0x0e48 && r <= 0x0e4b
}

func isThaiLeadingVowel(r rune) bool {
	return r >= 0x0e40 && r <= 0x0e44 // เ แ โ ใ ไ
}

func isThaiCombiningMark(r rune) bool {
	return r == 0x0e31 || (r >= 0x0e34 && r <= 0x0e3a) || (r >= 0x0e47 && r <= 0x0e4e)
}

func isThaiNoLineStart(r rune) bool {
	if isThaiCombiningMark(r) {
		return true
	}
	switch r {
	case 0x0e2f, // ฯ
		0x0e30, // ะ
		0x0e32, // า
		0x0e33, // ำ
		0x0e45, // ๅ
		0x0e46: // ๆ
		return true
	default:
		return false
	}
}

func containsThaiOrZWSP(text string) bool {
	for _, r := range text {
		if isThaiRune(r) || r == runeZWSP {
			return true
		}
	}
	return false
}

// findThaiBreakPoint returns a safe byte offset inside cut to wrap Thai text
// when no ASCII space/tab/slash break exists. It returns (offset, trimZWSP, ok).
//
// Priority:
//  1. Right after a U+200B zero-width space (ZWSP is trimmed at EOL).
//  2. Right before a Thai leading vowel (เ แ โ ใ ไ) preceded by Thai text.
//  3. Latest boundary that neither ends with a leading vowel nor starts the
//     next line with a dependent vowel, tone/combining mark, ฯ, or ๆ.
func findThaiBreakPoint(cut string, full string) (offset int, trimZWSP bool, ok bool) {
	if cut == "" || !containsThaiOrZWSP(cut) {
		return 0, false, false
	}

	// 1. Prefer explicit zero-width space break points inside cut.
	if idx := strings.LastIndex(cut, string(runeZWSP)); idx > 0 {
		return idx + utf8.RuneLen(runeZWSP), true, true
	}

	// Peek at the first rune that would land on the next line if we break at len(cut).
	nextAfterCut := rune(0)
	if len(full) > len(cut) {
		nextAfterCut, _ = utf8.DecodeRuneInString(full[len(cut):])
	}

	// Collect rune offsets and values for cut.
	type runePos struct {
		start int
		end   int
		r     rune
	}
	positions := make([]runePos, 0, len(cut)/3)
	for i := 0; i < len(cut); {
		r, size := utf8.DecodeRuneInString(cut[i:])
		if size <= 0 {
			break
		}
		positions = append(positions, runePos{start: i, end: i + size, r: r})
		i += size
	}
	if len(positions) < 2 {
		return 0, false, false
	}

	// Check if breaking right at the end of cut is already Thai-safe.
	endSafe := !isThaiLeadingVowel(positions[len(positions)-1].r) &&
		(nextAfterCut == 0 || !isThaiNoLineStart(nextAfterCut))

	// Limit backward search so we never produce tiny stub lines on wide columns.
	minOffset := len(cut) / 2
	fallback := 0

	for i := len(positions) - 1; i >= 1; i-- {
		pos := positions[i]
		prev := positions[i-1]
		if pos.start < minOffset {
			break
		}
		// Never split after a leading vowel or before a dependent/combining mark.
		if isThaiLeadingVowel(prev.r) || isThaiNoLineStart(pos.r) {
			continue
		}
		// Strong preference: keep a leading vowel together with its syllable on the next line.
		if isThaiLeadingVowel(pos.r) && isThaiRune(prev.r) {
			return pos.start, false, true
		}
		if fallback == 0 {
			fallback = pos.start
		}
	}

	if endSafe {
		return 0, false, false
	}
	if fallback > 0 {
		return fallback, false, true
	}
	return 0, false, false
}
