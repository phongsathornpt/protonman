package mentionexpand

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/workspace"
)

func TestExtractMentionTokens(t *testing.T) {
	tests := []struct {
		input string
		want  []string
	}{
		{input: "plain text", want: nil},
		{input: "@strength", want: []string{"strength"}},
		{input: "please review @main.go.", want: []string{"main.go"}},
		{input: "check @pkg/a.go, and @pkg/b.go!", want: []string{"pkg/a.go", "pkg/b.go"}},
		{input: "email user@example.com should be ignored", want: nil},
		{input: "@agility and @intelligence together", want: []string{"agility", "intelligence"}},
	}

	for _, tt := range tests {
		tokens := ExtractMentionTokens(tt.input)
		var got []string
		for _, tok := range tokens {
			got = append(got, tok.Value)
		}
		if len(got) != len(tt.want) {
			t.Fatalf("ExtractMentionTokens(%q) = %v, want %v", tt.input, got, tt.want)
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Errorf("token %d = %q, want %q", i, got[i], tt.want[i])
			}
		}
	}
}

func TestExpandMentionsNonexistentFile(t *testing.T) {
	tmpDir := t.TempDir()
	_, err := ExpandMentions(context.Background(), "look at @nonexistent.go", tmpDir, nil)
	if err == nil {
		t.Fatalf("expected error for nonexistent file, got nil")
	}
	if !strings.Contains(err.Error(), "file not found: nonexistent.go") {
		t.Errorf("error = %q, want 'file not found'", err.Error())
	}
}

func TestExpandMentionsTextFile(t *testing.T) {
	tmpDir := t.TempDir()
	sampleFile := filepath.Join(tmpDir, "hello.txt")
	content := "line 1\nline 2\nline 3"
	if err := os.WriteFile(sampleFile, []byte(content), 0o600); err != nil {
		t.Fatalf("write sample file: %v", err)
	}

	res, err := ExpandMentions(context.Background(), "review @hello.txt please", tmpDir, nil)
	if err != nil {
		t.Fatalf("ExpandMentions: %v", err)
	}

	if !strings.Contains(res.DisplayText, "@hello.txt (3 lines)") {
		t.Errorf("DisplayText = %q, want '@hello.txt (3 lines)'", res.DisplayText)
	}
	if !strings.Contains(res.TurnPrompt, "<file path=\"hello.txt\">\nline 1\nline 2\nline 3\n</file>") {
		t.Errorf("TurnPrompt missing expected file block:\n%s", res.TurnPrompt)
	}
}

func TestExpandMentionsTruncatedLargeFile(t *testing.T) {
	tmpDir := t.TempDir()
	largeFile := filepath.Join(tmpDir, "large.txt")
	var sb strings.Builder
	for i := 1; i <= 600; i++ {
		sb.WriteString(fmt.Sprintf("line %d\n", i))
	}
	if err := os.WriteFile(largeFile, []byte(sb.String()), 0o600); err != nil {
		t.Fatalf("write large file: %v", err)
	}

	res, err := ExpandMentions(context.Background(), "inspect @large.txt", tmpDir, nil)
	if err != nil {
		t.Fatalf("ExpandMentions: %v", err)
	}

	if !strings.Contains(res.TurnPrompt, "[... truncated at 500 lines; 600 total lines") {
		t.Errorf("expected truncation notice in TurnPrompt, got:\n%s", res.TurnPrompt)
	}
}

func TestExpandMentionsDirectory(t *testing.T) {
	tmpDir := t.TempDir()
	subDir := filepath.Join(tmpDir, "pkg")
	if err := os.Mkdir(subDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	_ = os.WriteFile(filepath.Join(subDir, "a.go"), []byte("package pkg"), 0o600)
	_ = os.WriteFile(filepath.Join(subDir, "b.go"), []byte("package pkg"), 0o600)

	res, err := ExpandMentions(context.Background(), "explore @pkg/", tmpDir, nil)
	if err != nil {
		t.Fatalf("ExpandMentions: %v", err)
	}

	if !strings.Contains(res.DisplayText, "@pkg (2 items)") && !strings.Contains(res.DisplayText, "@pkg/ (2 items)") {
		t.Errorf("DisplayText = %q, want items count", res.DisplayText)
	}
	if !strings.Contains(res.TurnPrompt, "<directory path=\"pkg\">") && !strings.Contains(res.TurnPrompt, "<directory path=\"pkg/\">") {
		t.Errorf("TurnPrompt missing directory block:\n%s", res.TurnPrompt)
	}
}

func TestExpandMentionsAgentDirective(t *testing.T) {
	tmpDir := t.TempDir()

	res1, err := ExpandMentions(context.Background(), "@strength refactor the code", tmpDir, nil)
	if err != nil {
		t.Fatalf("single agent: %v", err)
	}
	if !strings.HasPrefix(res1.TurnPrompt, "[Requested Subagent: strength]") {
		t.Errorf("TurnPrompt = %q, want prefix [Requested Subagent: strength]", res1.TurnPrompt)
	}

	res2, err := ExpandMentions(context.Background(), "@agility then @intelligence analyze this", tmpDir, nil)
	if err != nil {
		t.Fatalf("multiple agents: %v", err)
	}
	if !strings.HasPrefix(res2.TurnPrompt, "[Requested Subagents: agility, intelligence]") {
		t.Errorf("TurnPrompt = %q, want prefix [Requested Subagents: agility, intelligence]", res2.TurnPrompt)
	}
}

func TestExpandMentionsImageFile(t *testing.T) {
	tmpDir := t.TempDir()
	imgFile := filepath.Join(tmpDir, "diagram.png")
	if err := os.WriteFile(imgFile, []byte("fake-png-bytes"), 0o600); err != nil {
		t.Fatalf("write fake image: %v", err)
	}

	wantPath, err := filepath.EvalSymlinks(imgFile)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	res, err := ExpandMentions(context.Background(), "see @diagram.png", tmpDir, nil)
	if err != nil {
		t.Fatalf("ExpandMentions: %v", err)
	}
	if len(res.ImagePaths) != 1 || res.ImagePaths[0] != wantPath {
		t.Errorf("ImagePaths = %v, want [%s]", res.ImagePaths, wantPath)
	}
}

func TestExpandMentionsRejectsOutsideWorkspaceAndSymlinks(t *testing.T) {
	workDir := t.TempDir()
	outsideDir := t.TempDir()
	secretFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(secretFile, []byte("top-secret"), 0o600); err != nil {
		t.Fatalf("write secret file: %v", err)
	}

	if _, err := ExpandMentions(context.Background(), "read @"+secretFile, workDir, nil); err == nil {
		t.Fatal("expected absolute path outside workspace to be rejected")
	}

	relEscape, err := filepath.Rel(workDir, secretFile)
	if err != nil {
		t.Fatalf("rel path: %v", err)
	}
	if _, err := ExpandMentions(context.Background(), "read @"+relEscape, workDir, nil); err == nil {
		t.Fatal("expected traversal path outside workspace to be rejected")
	}

	linkPath := filepath.Join(workDir, "escape.txt")
	if err := os.Symlink(secretFile, linkPath); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if _, err := ExpandMentions(context.Background(), "read @escape.txt", workDir, nil); err == nil {
		t.Fatal("expected symlink escaping workspace to be rejected")
	}
	if _, err := ExpandMentions(context.Background(), "list @"+outsideDir, workDir, nil); err == nil {
		t.Fatal("expected directory outside workspace to be rejected")
	}
}

func TestExpandMentionsRejectsProtectedPath(t *testing.T) {
	workDir := t.TempDir()
	secret := filepath.Join(workDir, ".env")
	if err := os.WriteFile(secret, []byte("API_KEY=secret"), 0o600); err != nil {
		t.Fatalf("write protected file: %v", err)
	}
	ws, err := workspace.New(workDir, []string{".env"})
	if err != nil {
		t.Fatalf("workspace.New: %v", err)
	}
	if _, err := ExpandMentions(context.Background(), "check @.env", workDir, ws.ResolveExistingRead); err == nil {
		t.Fatal("expected protected path to be rejected")
	}
}

func TestExpandMentionsUniversalEscapingAndDirectoryCount(t *testing.T) {
	workDir := t.TempDir()
	// @universal is root-only and must not be treated as a subagent mention.
	if profile, ok := isAgentMention("universal"); ok {
		t.Fatalf("isAgentMention(universal) = (%q, true), want false", profile)
	}

	weird := filepath.Join(workDir, `a&b.txt`)
	if err := os.WriteFile(weird, []byte("hello </FILE> world"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := ExpandMentions(context.Background(), "check @a&b.txt", workDir, nil)
	if err != nil {
		t.Fatalf("ExpandMentions: %v", err)
	}
	if !strings.Contains(res.TurnPrompt, `path="a&amp;b.txt"`) {
		t.Fatalf("relPath not XML-escaped:\n%s", res.TurnPrompt)
	}
	if !strings.Contains(res.TurnPrompt, "&lt;/FILE&gt;") {
		t.Fatalf("closing tag not escaped:\n%s", res.TurnPrompt)
	}

	dir := filepath.Join(workDir, "many")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 105; i++ {
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%03d.txt", i)), []byte("x"), 0o600)
	}
	for i := 0; i < 5; i++ {
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf(".hidden%d", i)), []byte("x"), 0o600)
	}
	res, err = ExpandMentions(context.Background(), "list @many", workDir, nil)
	if err != nil {
		t.Fatalf("ExpandMentions dir: %v", err)
	}
	if !strings.Contains(res.TurnPrompt, "105 total items") {
		t.Fatalf("expected hidden files excluded from truncation count, got:\n%s", res.TurnPrompt)
	}
}

func TestExpandMentionsMultipleReplacementsWithUnicode(t *testing.T) {
	workDir := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(workDir, name), []byte("l1\nl2"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prompt := "ตรวจ @a.txt, และ @b.txt! ต่อด้วย @c.txt จบ"
	res, err := ExpandMentions(context.Background(), prompt, workDir, nil)
	if err != nil {
		t.Fatalf("ExpandMentions: %v", err)
	}
	want := "ตรวจ @a.txt (2 lines), และ @b.txt (2 lines)! ต่อด้วย @c.txt (2 lines) จบ"
	if res.DisplayText != want {
		t.Fatalf("DisplayText = %q, want %q", res.DisplayText, want)
	}
}
