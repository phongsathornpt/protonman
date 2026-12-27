//go:build desktop_wails

package controller

import (
	"fmt"
	"strings"
)

const (
	maxACPDiffLines = 240
	maxACPDiffCtx   = 3
)

// formatACPUnifiedDiff builds a bounded unified diff from ACP content diff
// blocks ({type: "diff", path, oldText, newText}) using prefix/suffix trimming
// so desktop renders full unified diffs with accurate +/- stats and zero O(N*M)
// memory blow-up.
func formatACPUnifiedDiff(path, oldText, newText string) string {
	display := strings.TrimSpace(path)
	if trimmed := strings.TrimLeft(display, "/"); trimmed != "" {
		display = trimmed
	}
	if display == "" {
		display = "file"
	}
	oldLines := splitDiffLines(oldText)
	newLines := splitDiffLines(newText)
	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	oldEnd := len(oldLines)
	newEnd := len(newLines)
	for oldEnd > prefix && newEnd > prefix && oldLines[oldEnd-1] == newLines[newEnd-1] {
		oldEnd--
		newEnd--
	}
	if oldEnd == prefix && newEnd == prefix && oldText != "" {
		return ""
	}
	ctxStart := max(0, prefix-maxACPDiffCtx)
	ctxOldEnd := min(len(oldLines), oldEnd+maxACPDiffCtx)
	ctxNewEnd := min(len(newLines), newEnd+maxACPDiffCtx)

	oldCount := ctxOldEnd - ctxStart
	newCount := ctxNewEnd - ctxStart
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\n", display, display)
	if oldText == "" {
		b.WriteString("--- /dev/null\n")
	} else {
		fmt.Fprintf(&b, "--- a/%s\n", display)
	}
	fmt.Fprintf(&b, "+++ b/%s\n", display)
	fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", ctxStart+1, oldCount, ctxStart+1, newCount)

	emitted := 0
	writeLine := func(pfx, line string) bool {
		if emitted >= maxACPDiffLines {
			return false
		}
		b.WriteString(pfx)
		b.WriteString(line)
		b.WriteByte('\n')
		emitted++
		return true
	}
	for i := ctxStart; i < prefix; i++ {
		if !writeLine(" ", oldLines[i]) {
			break
		}
	}
	for i := prefix; i < oldEnd; i++ {
		if !writeLine("-", oldLines[i]) {
			break
		}
	}
	for i := prefix; i < newEnd; i++ {
		if !writeLine("+", newLines[i]) {
			break
		}
	}
	for i := oldEnd; i < ctxOldEnd; i++ {
		if !writeLine(" ", oldLines[i]) {
			break
		}
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func splitDiffLines(text string) []string {
	if text == "" {
		return nil
	}
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
