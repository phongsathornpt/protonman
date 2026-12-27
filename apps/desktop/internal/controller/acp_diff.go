//go:build desktop_wails

package controller

import (
	"fmt"
	"strings"
)

const (
	maxACPDiffLines = 240
	maxACPDiffCtx   = 3
	maxACPLCSCells  = 250_000
)

type diffOpKind uint8

const (
	diffOpEqual diffOpKind = iota
	diffOpDelete
	diffOpInsert
)

type diffOp struct {
	kind    diffOpKind
	oldLine int
	newLine int
	text    string
}

type diffHunk struct {
	oldStart int
	newStart int
	ops      []diffOp
}

// formatACPUnifiedDiff builds a bounded multi-hunk unified diff from ACP content
// diff blocks ({type: "diff", path, oldText, newText}) with accurate hunk headers
// and an explicit truncation marker when hitting maxACPDiffLines.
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
	ops := computeBoundedDiffOps(oldLines, newLines)
	hunks := groupDiffHunks(ops, maxACPDiffCtx)
	if len(hunks) == 0 {
		return ""
	}

	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\n", display, display)
	if oldText == "" {
		b.WriteString("--- /dev/null\n")
	} else {
		fmt.Fprintf(&b, "--- a/%s\n", display)
	}
	fmt.Fprintf(&b, "+++ b/%s\n", display)

	emitted := 0
	truncated := false
	for _, h := range hunks {
		if emitted >= maxACPDiffLines {
			truncated = true
			break
		}
		limit := min(len(h.ops), maxACPDiffLines-emitted)
		if limit < len(h.ops) {
			truncated = true
		}
		slice := h.ops[:limit]
		oldCount, newCount := 0, 0
		for _, op := range slice {
			switch op.kind {
			case diffOpEqual:
				oldCount++
				newCount++
			case diffOpDelete:
				oldCount++
			case diffOpInsert:
				newCount++
			}
		}
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", h.oldStart, oldCount, h.newStart, newCount)
		for _, op := range slice {
			switch op.kind {
			case diffOpEqual:
				b.WriteByte(' ')
			case diffOpDelete:
				b.WriteByte('-')
			case diffOpInsert:
				b.WriteByte('+')
			}
			b.WriteString(op.text)
			b.WriteByte('\n')
			emitted++
		}
	}
	if truncated {
		fmt.Fprintf(&b, "... (diff truncated at %d lines)\n", maxACPDiffLines)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func computeBoundedDiffOps(oldLines, newLines []string) []diffOp {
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
	if oldEnd == prefix && newEnd == prefix {
		return nil
	}

	ops := make([]diffOp, 0, len(oldLines)+len(newLines))
	for i := range prefix {
		ops = append(ops, diffOp{kind: diffOpEqual, oldLine: i + 1, newLine: i + 1, text: oldLines[i]})
	}

	midOld := oldLines[prefix:oldEnd]
	midNew := newLines[prefix:newEnd]
	if len(midOld)*len(midNew) > maxACPLCSCells {
		for i, line := range midOld {
			ops = append(ops, diffOp{kind: diffOpDelete, oldLine: prefix + i + 1, newLine: prefix + 1, text: line})
		}
		for i, line := range midNew {
			ops = append(ops, diffOp{kind: diffOpInsert, oldLine: oldEnd, newLine: prefix + i + 1, text: line})
		}
	} else {
		ops = append(ops, computeLCSOps(midOld, midNew, prefix, prefix)...)
	}

	suffixLen := len(oldLines) - oldEnd
	for i := range suffixLen {
		ops = append(ops, diffOp{kind: diffOpEqual, oldLine: oldEnd + i + 1, newLine: newEnd + i + 1, text: oldLines[oldEnd+i]})
	}
	return ops
}

func computeLCSOps(a, b []string, oldOffset, newOffset int) []diffOp {
	n, m := len(a), len(b)
	dp := make([]int, (n+1)*(m+1))
	width := m + 1
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i*width+j] = dp[(i+1)*width+j+1] + 1
			} else if dp[(i+1)*width+j] >= dp[i*width+j+1] {
				dp[i*width+j] = dp[(i+1)*width+j]
			} else {
				dp[i*width+j] = dp[i*width+j+1]
			}
		}
	}
	ops := make([]diffOp, 0, n+m)
	i, j := 0, 0
	for i < n && j < m {
		if a[i] == b[j] {
			ops = append(ops, diffOp{kind: diffOpEqual, oldLine: oldOffset + i + 1, newLine: newOffset + j + 1, text: a[i]})
			i++
			j++
		} else if dp[(i+1)*width+j] >= dp[i*width+j+1] {
			ops = append(ops, diffOp{kind: diffOpDelete, oldLine: oldOffset + i + 1, newLine: newOffset + j + 1, text: a[i]})
			i++
		} else {
			ops = append(ops, diffOp{kind: diffOpInsert, oldLine: oldOffset + i + 1, newLine: newOffset + j + 1, text: b[j]})
			j++
		}
	}
	for i < n {
		ops = append(ops, diffOp{kind: diffOpDelete, oldLine: oldOffset + i + 1, newLine: newOffset + j + 1, text: a[i]})
		i++
	}
	for j < m {
		ops = append(ops, diffOp{kind: diffOpInsert, oldLine: oldOffset + i + 1, newLine: newOffset + j + 1, text: b[j]})
		j++
	}
	return ops
}

func groupDiffHunks(ops []diffOp, ctx int) []diffHunk {
	var hunks []diffHunk
	i := 0
	for i < len(ops) {
		if ops[i].kind == diffOpEqual {
			i++
			continue
		}
		start := max(0, i-ctx)
		end := i
		for end < len(ops) {
			if ops[end].kind != diffOpEqual {
				end++
				continue
			}
			// Look ahead for another non-equal op within 2*ctx equal lines.
			next := end
			for next < len(ops) && ops[next].kind == diffOpEqual && next-end <= 2*ctx {
				next++
			}
			if next < len(ops) && ops[next].kind != diffOpEqual {
				end = next
				continue
			}
			break
		}
		hunkEnd := min(len(ops), end+ctx)
		first := ops[start]
		hunks = append(hunks, diffHunk{
			oldStart: max(1, first.oldLine),
			newStart: max(1, first.newLine),
			ops:      ops[start:hunkEnd],
		})
		i = hunkEnd
	}
	return hunks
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
