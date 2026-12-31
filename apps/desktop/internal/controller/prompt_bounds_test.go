//go:build desktop_mygo

package controller

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadFileContentBoundedTruncatesLongSingleLine(t *testing.T) {
	ws := t.TempDir()
	longLine := strings.Repeat("a", 300*1024)
	if err := os.WriteFile(filepath.Join(ws, "bundle.js"), []byte(longLine+"\nsecond\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()

	block, totalLines, err := readFileContentBounded(root, "bundle.js", "bundle.js")
	if err != nil {
		t.Fatalf("long minified line must truncate cleanly, got err=%v", err)
	}
	if totalLines != 2 {
		t.Fatalf("expected 2 total lines, got %d", totalLines)
	}
	if !strings.Contains(block, "truncated") {
		t.Fatalf("expected truncation marker in output (len=%d)", len(block))
	}
	if len(block) > maxMentionInlinedBytes+512 {
		t.Fatalf("expected bounded output, got len=%d", len(block))
	}
}
