package strutil

import (
	"fmt"
	"strings"
	"time"
)

// ExpandTabs replaces tab characters with spaces aligned to tabWidth columns
// (defaulting to 8 when tabWidth <= 0).
func ExpandTabs(text string, tabWidth int) string {
	if tabWidth <= 0 {
		tabWidth = 8
	}
	if !strings.ContainsRune(text, '\t') {
		return text
	}
	var out strings.Builder
	out.Grow(len(text) + 16)
	col := 0
	for _, r := range text {
		switch r {
		case '\n':
			out.WriteRune(r)
			col = 0
		case '\t':
			spaces := tabWidth - (col % tabWidth)
			out.WriteString(strings.Repeat(" ", spaces))
			col += spaces
		default:
			out.WriteRune(r)
			if r != '\r' {
				col++
			}
		}
	}
	return out.String()
}

// FuzzyContains reports whether all runes of query appear in target in order
// (case-insensitive).
func FuzzyContains(target, query string) bool {
	return FuzzyContainsLower(strings.ToLower(target), strings.ToLower(query))
}

// FuzzyContainsLower reports whether all runes of queryLower appear in
// targetLower in order without re-lowercasing per candidate.
func FuzzyContainsLower(targetLower, queryLower string) bool {
	if queryLower == "" {
		return true
	}
	tRunes := []rune(targetLower)
	qRunes := []rune(queryLower)
	qi := 0
	for _, tr := range tRunes {
		if tr == qRunes[qi] {
			qi++
			if qi == len(qRunes) {
				return true
			}
		}
	}
	return false
}

// ShortHash trims a hex digest to 12 characters for compact display.
func ShortHash(hash string) string {
	if len(hash) <= 12 {
		return hash
	}
	return hash[:12]
}

// FormatDurationCompact renders compact execution durations for terminal presentation.
func FormatDurationCompact(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Round(time.Millisecond)/time.Millisecond)
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	minutes := int(d / time.Minute)
	seconds := int((d % time.Minute) / time.Second)
	return fmt.Sprintf("%dm %02ds", minutes, seconds)
}

// FormatByteSize formats a byte count as B, KB, or MB.
func FormatByteSize(size int64) string {
	if size < 0 {
		size = 0
	}
	switch {
	case size < 1024:
		return fmt.Sprintf("%d B", size)
	case size < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(size)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(size)/(1024*1024))
	}
}
