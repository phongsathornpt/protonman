//go:build desktop || desktop_gio

package conversation

import (
	"reflect"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/internal/base/diffutil"
)

// referenceToolDiff replicates the previous four-pass implementation
// (IsDiffText + ExtractDiffFilename + DiffStats + ExtractPreview) as an
// independent oracle for analyzeToolDiff/ToolDiffInfo equivalence.
func referenceIsDiff(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return false
	}
	if strings.HasPrefix(trimmed, "diff --git ") {
		return true
	}
	hasHunk, hasAddDel := false, false
	for _, l := range strings.Split(text, "\n") {
		tl := strings.TrimSpace(l)
		if strings.HasPrefix(tl, "diff --git ") {
			return true
		}
		if strings.HasPrefix(tl, "@@") && strings.Contains(tl[2:], "@@") {
			hasHunk = true
		}
		if strings.HasPrefix(l, "+") && !strings.HasPrefix(l, "+++") {
			hasAddDel = true
		}
		if strings.HasPrefix(l, "-") && !strings.HasPrefix(l, "---") {
			hasAddDel = true
		}
	}
	return hasHunk && hasAddDel
}

func referenceFilename(text string) string {
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "diff --git ") {
			parts := strings.Fields(trimmed)
			if len(parts) >= 4 {
				return strings.TrimPrefix(parts[3], "b/")
			}
		}
		if strings.HasPrefix(trimmed, "+++ b/") {
			return strings.TrimPrefix(trimmed, "+++ b/")
		}
	}
	return ""
}

func referenceToolDiff(text string) ToolDiffCacheEntry {
	entry := ToolDiffCacheEntry{Source: text}
	if referenceIsDiff(text) {
		entry.IsDiff = true
		entry.Filename = referenceFilename(text)
		entry.Additions, entry.Deletions = diffutil.DiffStats(text)
		entry.Preview, entry.Omitted = diffutil.ExtractPreview(text, 32)
	}
	return entry
}

func TestAnalyzeToolDiffMatchesReferenceImplementation(t *testing.T) {
	longDiff := "diff --git a/f.go b/f.go\n--- a/f.go\n+++ b/f.go\n@@ -1,3 +1,3 @@\n ctx\n-old\n+new\n"
	for i := 0; i < 40; i++ {
		longDiff += "+added line\n"
	}
	cases := map[string]string{
		"plain output":        "hello\nworld\n",
		"empty":               "",
		"git diff":            "diff --git a/main.go b/main.go\nindex 123..456 100644\n--- a/main.go\n+++ b/main.go\n@@ -1,2 +1,2 @@\n package main\n-var x = 1\n+var x = 2\n",
		"hunk without header": "@@ -1 +1 @@\n-a\n+b\n",
		"plus lines only":     "+one\n+two\n",
		"rename only":         "diff --git a/old.go b/new.go\nsimilarity index 90%\nrename from old.go\nrename to new.go\n",
		"long diff":           longDiff,
		"crlf":                "diff --git a/x b/x\r\n@@ -1 +1 @@\r\n-a\r\n+b\r\n",
		"no trailing nl":      "diff --git a/x b/x\n@@ -1 +1 @@\n-a\n+b",
		"plus header mention": "result:\n+++ b/not-a-diff.txt\nsome text\n",
		"indented hunk":       "  @@ -1 +1 @@\n-a\n+b\n",
	}
	for name, text := range cases {
		want := referenceToolDiff(text)
		got := ToolDiffInfo(nil, "k", text)
		if got.IsDiff != want.IsDiff || got.Filename != want.Filename ||
			got.Additions != want.Additions || got.Deletions != want.Deletions ||
			got.Omitted != want.Omitted || !reflect.DeepEqual(got.Preview, want.Preview) {
			t.Errorf("%s:\n got  %+v\nwant %+v", name, got, want)
		}
		if got := IsDiffText(text); got != want.IsDiff {
			t.Errorf("%s: IsDiffText = %v, want %v", name, got, want.IsDiff)
		}
		if got := ExtractDiffFilename(text); got != referenceFilename(text) {
			t.Errorf("%s: ExtractDiffFilename = %q, want %q", name, got, referenceFilename(text))
		}
	}
}
