package strutil

import (
	"strings"
	"unicode/utf8"
)

// TruncateBytesWithMarker truncates value to at most maxBytes (including marker).
// Trailing newlines before marker are trimmed and a newline separates content and marker.
func TruncateBytesWithMarker(value string, maxBytes int, marker string) string {
	value = strings.ToValidUTF8(value, "")
	if maxBytes <= 0 {
		return ""
	}
	if len(value) <= maxBytes {
		return value
	}
	if len(marker) >= maxBytes {
		return trimValidUTF8Prefix(marker, maxBytes)
	}
	prefixLimit := maxBytes - len(marker) - 1
	if prefixLimit <= 0 {
		return marker
	}
	if len(value) > prefixLimit {
		value = value[:prefixLimit]
		for len(value) > 0 && !utf8.ValidString(value) {
			value = value[:len(value)-1]
		}
	}
	return strings.TrimRight(value, "\n") + "\n" + marker
}

// TruncateBytes returns a UTF-8-safe prefix of value of at most maxBytes bytes,
// appending suffix (within maxBytes when suffix fits) only if value was truncated.
func TruncateBytes(value string, maxBytes int, suffix string) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(value) <= maxBytes {
		return value
	}
	if len(suffix) >= maxBytes {
		return trimValidUTF8Prefix(suffix, maxBytes)
	}
	limit := maxBytes - len(suffix)
	cut := limit
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut] + suffix
}

func trimValidUTF8Prefix(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// TruncateRunes truncates value to at most maxRunes unicode code points.
func TruncateRunes(value string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	count := 0
	for i := range value {
		if count == maxRunes {
			return value[:i]
		}
		count++
	}
	return value
}

// TruncateRunesWithEllipsis truncates value to at most maxRunes code points, appending "…" if truncated.
func TruncateRunesWithEllipsis(value string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runeCount := utf8.RuneCountInString(value)
	if runeCount <= maxRunes {
		return value
	}
	if maxRunes == 1 {
		return "…"
	}
	return TruncateRunes(value, maxRunes-1) + "…"
}
