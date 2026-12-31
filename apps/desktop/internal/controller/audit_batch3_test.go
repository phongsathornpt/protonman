//go:build desktop_mygo

package controller

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQuotedMentionRoundTripsPathsWithSpaces(t *testing.T) {
	ws := t.TempDir()
	// Include a shorter prefix file to ensure quoted parsing doesn't match the prefix.
	if err := os.WriteFile(filepath.Join(ws, "release"), []byte("wrong file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "release notes.md"), []byte("real release notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	dirPath := filepath.Join(ws, "my docs")
	if err := os.Mkdir(dirPath, 0o700); err != nil {
		t.Fatal(err)
	}

	fileTok := FormatMentionToken("release notes.md", false)
	if !strings.HasPrefix(fileTok, `@"release notes.md"`) {
		t.Fatalf("expected quoted file token, got %q", fileTok)
	}
	dirTok := FormatMentionToken("my docs", true)
	if dirTok != `@"my docs/"` {
		t.Fatalf("expected quoted dir token, got %q", dirTok)
	}

	expanded, err := ExpandPrompt("review "+fileTok+"and "+dirTok, ws, nil)
	if err != nil {
		t.Fatalf("ExpandPrompt with spaced mentions failed: %v", err)
	}
	if !strings.Contains(expanded.TurnPrompt, "real release notes") || strings.Contains(expanded.TurnPrompt, "wrong file") {
		t.Fatalf("expected real release notes content, got %q", expanded.TurnPrompt)
	}
	if len(expanded.MentionedFiles) != 2 {
		t.Fatalf("expected 2 resolved mentions, got %v", expanded.MentionedFiles)
	}

	// Simple paths remain unquoted.
	if got := FormatMentionToken("main.go", false); got != "@main.go " {
		t.Fatalf("unexpected simple file token: %q", got)
	}
}
