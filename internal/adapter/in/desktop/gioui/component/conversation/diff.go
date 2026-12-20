//go:build desktop || desktop_gio

package conversation

import (
	"strings"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

type ToolDiffCacheEntry struct {
	Source    string
	IsDiff    bool
	Filename  string
	Additions int
	Deletions int
	Preview   []string
	Omitted   int
}

// scanDiffLines invokes fn per line without materializing a []string split:
// lines are substrings split on '\n' with a trailing '\r' removed, matching
// the semantics the previous Split-based helpers relied on (a trailing empty
// line after a final newline is not reported; consumers drop it anyway).
func scanDiffLines(text string, fn func(line string)) {
	for len(text) > 0 {
		line, rest, _ := strings.Cut(text, "\n")
		fn(strings.TrimSuffix(line, "\r"))
		if rest == "" {
			return
		}
		text = rest
	}
}

func IsDiffText(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	return analyzeToolDiff(text).IsDiff
}

func ExtractDiffFilename(text string) string {
	return analyzeToolDiff(text).Filename
}

// analyzeToolDiff computes classification, filename, stats, and preview in a
// single pass. It replaces four separate full-text splits (IsDiffText,
// ExtractDiffFilename, DiffStats, ExtractPreview) that ran per cache miss —
// i.e. per frame for a streaming tool's growing output.
func analyzeToolDiff(text string) ToolDiffCacheEntry {
	entry := ToolDiffCacheEntry{Source: text}
	var lines []string
	hasHunk, hasAddDel, sawGitHeader := false, false, false
	startIdx := -1
	lineNo := 0
	filename := ""
	scanDiffLines(text, func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if filename == "" {
			switch {
			case strings.HasPrefix(trimmed, "diff --git "):
				if parts := strings.Fields(trimmed); len(parts) >= 4 {
					filename = strings.TrimPrefix(parts[3], "b/")
				}
			case strings.HasPrefix(trimmed, "+++ b/"):
				filename = strings.TrimPrefix(trimmed, "+++ b/")
			}
		}
		if strings.HasPrefix(trimmed, "diff --git ") {
			sawGitHeader = true
		}
		if strings.HasPrefix(trimmed, "@@") && strings.Contains(trimmed[2:], "@@") {
			hasHunk = true
			if startIdx < 0 {
				startIdx = lineNo
			}
		}
		switch {
		case strings.HasPrefix(raw, "+") && !strings.HasPrefix(raw, "+++"):
			entry.Additions++
			hasAddDel = true
		case strings.HasPrefix(raw, "-") && !strings.HasPrefix(raw, "---"):
			entry.Deletions++
			hasAddDel = true
		}
		lines = append(lines, raw)
		lineNo++
	})
	entry.Filename = filename
	if !sawGitHeader && !(hasHunk && hasAddDel) {
		return entry
	}
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	entry.IsDiff = true
	content := lines
	if startIdx >= 0 {
		content = lines[startIdx:]
	}
	if len(content) > 32 {
		entry.Preview = content[:32]
		entry.Omitted = len(content) - 32
	} else {
		entry.Preview = content
	}
	// Clone retained strings: preview lines and filename are substrings of
	// the source, so caching the entry would otherwise pin the entire diff
	// text for every cached entry.
	entry.Filename = strings.Clone(entry.Filename)
	for i := range entry.Preview {
		entry.Preview[i] = strings.Clone(entry.Preview[i])
	}
	return entry
}

func ToolDiffInfo(cache *uikit.BoundedCache[string, ToolDiffCacheEntry], toolKey, text string) ToolDiffCacheEntry {
	if cache != nil {
		if cached, ok := cache.Get(toolKey); ok && cached.Source == text {
			return cached
		}
	}
	entry := analyzeToolDiff(text)
	if !entry.IsDiff {
		// Preserve the previous contract: classification fields are only
		// populated for actual diffs (ExtractDiffFilename still reports a
		// filename for arbitrary text via analyzeToolDiff above).
		entry.Filename = ""
		entry.Additions, entry.Deletions = 0, 0
	}
	if cache != nil {
		cache.Put(toolKey, entry)
	}
	return entry
}

func ToolCategoryIcon(title string) string {
	lower := strings.ToLower(title)
	switch {
	case strings.Contains(lower, "bash") || strings.Contains(lower, "exec") || strings.Contains(lower, "command") || strings.Contains(lower, "terminal"):
		return "terminal"
	case strings.Contains(lower, "read") || strings.Contains(lower, "file") || strings.Contains(lower, "dir") || strings.Contains(lower, "ls"):
		return "folder"
	case strings.Contains(lower, "grep") || strings.Contains(lower, "find") || strings.Contains(lower, "search"):
		return "search"
	case strings.Contains(lower, "edit") || strings.Contains(lower, "write") || strings.Contains(lower, "wrote") || strings.Contains(lower, "patch") || strings.Contains(lower, "replace"):
		return "compose"
	default:
		return "settings"
	}
}
