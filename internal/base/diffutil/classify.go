package diffutil

import "strings"

// LineKind classifies a single line from a unified diff or patch block.
type LineKind uint8

const (
	LineContext LineKind = iota
	LineMeta
	LineHunk
	LineAdd
	LineDelete
)

// ClassifyLine returns the structural kind of a unified diff line.
func ClassifyLine(line string) LineKind {
	clean := strings.TrimSuffix(line, "\r")
	switch {
	case strings.HasPrefix(clean, "@@"):
		return LineHunk
	case strings.HasPrefix(clean, "diff --git "),
		strings.HasPrefix(clean, "index "),
		strings.HasPrefix(clean, "new file mode "),
		strings.HasPrefix(clean, "deleted file mode "),
		strings.HasPrefix(clean, "old mode "),
		strings.HasPrefix(clean, "new mode "),
		strings.HasPrefix(clean, "similarity index "),
		strings.HasPrefix(clean, "rename from "),
		strings.HasPrefix(clean, "rename to "),
		strings.HasPrefix(clean, "Binary files "),
		strings.HasPrefix(clean, "+++"),
		strings.HasPrefix(clean, "---"),
		strings.HasPrefix(clean, "*** "):
		return LineMeta
	case strings.HasPrefix(clean, "+"):
		return LineAdd
	case strings.HasPrefix(clean, "-"):
		return LineDelete
	default:
		return LineContext
	}
}
