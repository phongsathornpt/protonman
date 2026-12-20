// Package textview contains terminal-safe text normalization and rendering primitives.
package textview

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

func WrapWords(text string, width int) string {
	return strings.Join(WrapLines(text, width), "\n")
}

// wrapLines wraps text without dropping the tail of long tokens. The old
// implementation truncated a single long path/URL/command, which is unsafe in
// permission prompts and made tool output impossible to inspect completely.
func WrapLines(text string, width int) []string {
	method := ActiveWidthMethod()
	if width <= 0 {
		return []string{text}
	}
	if strings.ContainsRune(text, '\x1b') {
		wrapped := method.Wrap(strings.ReplaceAll(text, "\r\n", "\n"), width, " \t")
		return strings.Split(wrapped, "\n")
	}
	if isSingleLinePrintableASCII(text) {
		return wrapASCIILine(text, width)
	}
	lines := make([]string, 0, strings.Count(text, "\n")+1)
	for _, source := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if source == "" {
			lines = append(lines, "")
			continue
		}
		remaining := source
		firstChunk := true
		for remaining != "" {
			if !firstChunk {
				remaining = strings.TrimLeft(remaining, " \t")
				if remaining == "" {
					break
				}
			}
			firstChunk = false
			cut, truncated := cutPrefixWidth(method, remaining, width)
			if !truncated {
				lines = append(lines, remaining)
				break
			}
			if cut == "" {
				// A zero-width escape sequence or grapheme should never make the
				// loop spin forever.
				cut = firstGrapheme(method, remaining)
			}
			breakAt := strings.LastIndexAny(cut, " \t")
			if breakAt > 0 {
				candidate := strings.TrimRight(cut[:breakAt], " \t")
				if candidate != "" {
					lines = append(lines, candidate)
					remaining = strings.TrimLeft(remaining[breakAt:], " \t")
					continue
				}
			}
			if breakAtSlash := strings.LastIndexAny(cut, "/\\"); breakAtSlash > 0 {
				candidate := cut[:breakAtSlash+1]
				lines = append(lines, candidate)
				remaining = remaining[len(candidate):]
				continue
			}
			if thaiBreak, trimZWSP, ok := findThaiBreakPoint(cut, remaining); ok {
				candidate := cut[:thaiBreak]
				if trimZWSP {
					candidate = strings.TrimRight(candidate, string(runeZWSP))
				}
				lines = append(lines, candidate)
				remaining = remaining[thaiBreak:]
				continue
			}
			lines = append(lines, cut)
			remaining = remaining[len(cut):]
		}
	}
	return lines
}

// SafeWrappedLines sanitizes and wraps multiline untrusted terminal text.
func SafeWrappedLines(text string, width int) []string {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if text == "" {
		return nil
	}
	lines := make([]string, 0, strings.Count(text, "\n")+1)
	for _, line := range strings.Split(text, "\n") {
		lines = append(lines, WrapLines(Sanitize(line), width)...)
	}
	return lines
}

// cutPrefixWidth measures and slices the longest prefix of text that fits in
// width cells in a single forward pass. It reports whether the prefix was
// truncated (that is, text is wider than width).
func cutPrefixWidth(method ansi.Method, text string, width int) (string, bool) {
	if width <= 0 {
		return "", text != ""
	}
	if isPrintableASCII(text) {
		if len(text) <= width {
			return text, false
		}
		return text[:width], true
	}
	used := 0
	keepEnd := 0
	scanTerminalTokens(method, text, func(token string, tokenWidth int, end int) bool {
		if tokenWidth > 0 && used+tokenWidth > width {
			return false
		}
		used += tokenWidth
		keepEnd = end
		return true
	})
	if keepEnd >= len(text) {
		return text, false
	}
	return text[:keepEnd], true
}

func firstGrapheme(method ansi.Method, text string) string {
	cluster, _ := ansi.FirstGraphemeCluster(text, method)
	if cluster != "" {
		return cluster
	}
	_, size := utf8.DecodeRuneInString(text)
	if size <= 0 {
		return ""
	}
	return text[:size]
}

func isSingleLinePrintableASCII(text string) bool {
	for index := 0; index < len(text); index++ {
		value := text[index]
		if value < 0x20 || value >= 0x7f {
			return false
		}
	}
	return true
}

func wrapASCIILine(text string, width int) []string {
	if text == "" {
		return []string{""}
	}
	if len(text) <= width {
		return []string{text}
	}
	lines := make([]string, 0, (len(text)+width-1)/width)
	remaining := text
	firstChunk := true
	for remaining != "" {
		if !firstChunk {
			remaining = strings.TrimLeft(remaining, " \t")
			if remaining == "" {
				break
			}
		}
		firstChunk = false
		if len(remaining) <= width {
			lines = append(lines, remaining)
			break
		}
		cut := remaining[:width]
		if breakAt := strings.LastIndexAny(cut, " \t"); breakAt > 0 {
			candidate := strings.TrimRight(cut[:breakAt], " \t")
			if candidate != "" {
				lines = append(lines, candidate)
				remaining = remaining[breakAt:]
				continue
			}
		}
		if breakAtSlash := strings.LastIndexAny(cut, "/\\"); breakAtSlash > 0 {
			candidate := cut[:breakAtSlash+1]
			lines = append(lines, candidate)
			remaining = remaining[breakAtSlash+1:]
			continue
		}
		lines = append(lines, cut)
		remaining = remaining[width:]
	}
	return lines
}

func Sanitize(text string) string {
	clean := true
	nonASCII := false
	for index := 0; index < len(text); index++ {
		value := text[index]
		if value == '\x1b' || value < 0x20 || value == 0x7f {
			clean = false
			break
		}
		if value >= utf8.RuneSelf {
			nonASCII = true
		}
	}
	if clean && (!nonASCII || utf8.ValidString(text)) {
		return text
	}

	var builder strings.Builder
	if len(text) > 0 {
		builder.Grow(len(text))
	}
	for index := 0; index < len(text); {
		if text[index] == '\x1b' {
			index++
			if index < len(text) && text[index] == '[' {
				index++
				for index < len(text) {
					value := text[index]
					index++
					if value >= '@' && value <= '~' {
						break
					}
				}
			}
			continue
		}
		value, size := utf8.DecodeRuneInString(text[index:])
		index += size
		if value < 0x20 || value == 0x7f {
			builder.WriteByte(' ')
			continue
		}
		builder.WriteRune(value)
	}
	return builder.String()
}

// HardWrapLines hard-wraps text at width terminal cells using the active
// renderer width accounting. Unlike WrapLines it does not prefer word
// boundaries, so prompt rows fill each row to the cell limit without splitting
// grapheme clusters or ANSI escape sequences.
func HardWrapLines(text string, width int) []string {
	if width <= 0 {
		return []string{text}
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	wrapped := ActiveWidthMethod().Hardwrap(text, width, true)
	return strings.Split(wrapped, "\n")
}
