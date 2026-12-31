//go:build desktop_mygo

package desktopview

import (
	"strings"
	"unicode/utf8"
)

// IsUnifiedDiff reports whether text looks like a unified diff payload.
func IsUnifiedDiff(text string) bool {
	return strings.HasPrefix(text, "@@ ") ||
		strings.Contains(text, "\n@@ ") ||
		strings.HasPrefix(text, "diff --git ") ||
		(strings.HasPrefix(text, "--- ") && strings.Contains(text, "\n+++ "))
}

// StripACPHandoffBlocks removes <proton-acp-call ...>...</proton-acp-call>
// protocol blocks (and trailing partial opening tags while streaming) outside
// fenced code blocks so internal mesh delegation tags never leak into chat prose.
func StripACPHandoffBlocks(source string) string {
	if !strings.Contains(source, "<proton-acp-call") {
		return source
	}
	var out strings.Builder
	out.Grow(len(source))
	lines := strings.Split(source, "\n")
	var plainBuf strings.Builder
	flushPlain := func() {
		if plainBuf.Len() == 0 {
			return
		}
		out.WriteString(stripRawHandoffTags(plainBuf.String()))
		plainBuf.Reset()
	}
	fenceChar := byte(0)
	fenceLen := 0
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if fenceChar == 0 {
			if fc, fl := detectMarkdownFence(trimmed); fc != 0 {
				flushPlain()
				fenceChar = fc
				fenceLen = fl
				out.WriteString(line)
				if i+1 < len(lines) {
					out.WriteByte('\n')
				}
				continue
			}
			plainBuf.WriteString(line)
			if i+1 < len(lines) {
				plainBuf.WriteByte('\n')
			}
		} else {
			out.WriteString(line)
			if i+1 < len(lines) {
				out.WriteByte('\n')
			}
			if fc, fl := detectMarkdownFence(trimmed); fc == fenceChar && fl >= fenceLen && strings.TrimSpace(trimmed[fl:]) == "" {
				fenceChar = 0
				fenceLen = 0
			}
		}
	}
	flushPlain()
	return strings.TrimSpace(out.String())
}

func detectMarkdownFence(trimmed string) (byte, int) {
	if len(trimmed) < 3 {
		return 0, 0
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0
	}
	count := 0
	for count < len(trimmed) && trimmed[count] == ch {
		count++
	}
	if count >= 3 {
		return ch, count
	}
	return 0, 0
}

func stripRawHandoffTags(s string) string {
	const openTag = "<proton-acp-call"
	const closeTag = "</proton-acp-call>"
	if !strings.Contains(s, openTag) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	pos := 0
	for pos < len(s) {
		rel := strings.Index(s[pos:], openTag)
		if rel < 0 {
			b.WriteString(s[pos:])
			break
		}
		start := pos + rel
		after := start + len(openTag)
		if after < len(s) {
			nextCh := s[after]
			if nextCh != ' ' && nextCh != '\t' && nextCh != '\n' && nextCh != '\r' && nextCh != '>' {
				b.WriteString(s[pos:after])
				pos = after
				continue
			}
		}
		b.WriteString(s[pos:start])
		closeRel := strings.Index(s[after:], closeTag)
		if closeRel < 0 {
			break
		}
		pos = after + closeRel + len(closeTag)
		if pos < len(s) && s[pos] == '\r' {
			pos++
		}
		if pos < len(s) && s[pos] == '\n' {
			pos++
		}
	}
	return b.String()
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// TruncateDisplayText caps text by line count and UTF-8 byte count without
// splitting runes.
func TruncateDisplayText(s string, maxLines, maxBytes int) string {
	if s == "" {
		return ""
	}
	origLen := len(s)
	truncatedLines := 0
	out := s
	if maxLines > 0 {
		seen := 0
		idx := 0
		for idx < len(out) {
			nl := strings.IndexByte(out[idx:], '\n')
			if nl < 0 {
				break
			}
			seen++
			idx += nl + 1
			if seen >= maxLines {
				if rem := strings.TrimSuffix(out[idx:], "\n"); rem != "" {
					truncatedLines = 1 + strings.Count(rem, "\n")
					out = out[:idx]
				}
				break
			}
		}
	}
	byteCut := false
	if maxBytes > 0 && len(out) > maxBytes {
		out = truncateUTF8Bytes(out, maxBytes)
		byteCut = true
	}
	if len(out) == origLen {
		return s
	}
	if truncatedLines > 0 && !byteCut {
		return strings.TrimRight(out, "\n") + "\n... (" + Itoa(truncatedLines) + " more lines omitted)"
	}
	return out + "\n... (" + Itoa(origLen-len(out)) + " bytes omitted)"
}

// Itoa formats n as a base-10 string without importing strconv.
func Itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		digits[i] = '-'
	}
	return string(digits[i:])
}
