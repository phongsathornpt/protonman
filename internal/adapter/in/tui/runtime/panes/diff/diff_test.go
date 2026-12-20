package diff

import (
	"strings"
	"testing"
)

type fakeGit struct {
	outputs map[string]string
}

func (f fakeGit) Run(_ string, args ...string) (string, error) {
	return f.outputs[strings.Join(args, " ")], nil
}

func TestLoadWorkingTreeAndCommitsWithFakeGit(t *testing.T) {
	git := fakeGit{outputs: map[string]string{
		"diff --numstat --no-color":            "4\t2\ta.go\n",
		"diff --no-color -U2 -- a.go":          "@@ -1 +1 @@\n-old\n+new\n",
		"log -n 2 --oneline":                   "abcdef1234567 refactor panes\n",
		"show --stat --no-color abcdef1234567": " a.go | 6 ++--\n",
	}}
	entries, err := LoadWorkingTree(git, "/repo", 4, 10)
	if err != nil {
		t.Fatalf("LoadWorkingTree error = %v", err)
	}
	if len(entries) != 1 || entries[0].Path != "a.go" || entries[0].Additions != 4 || entries[0].Deletions != 2 {
		t.Fatalf("entries = %+v", entries)
	}
	commits, err := LoadCommits(git, "/repo", 2)
	if err != nil {
		t.Fatalf("LoadCommits error = %v", err)
	}
	if len(commits) != 1 || commits[0].ShortHash != "abcdef1" || commits[0].Message != "refactor panes" {
		t.Fatalf("commits = %+v", commits)
	}
}

func TestClipLines(t *testing.T) {
	got := ClipLines("a\nb\nc\nd", 2, "...")
	if got != "a\nb\n..." {
		t.Fatalf("ClipLines = %q", got)
	}
}
