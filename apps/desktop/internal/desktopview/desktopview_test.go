//go:build desktop_mygo

package desktopview

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRefreshCoalescerCollapsesBursts(t *testing.T) {
	var count atomic.Int32
	c := NewRefreshCoalescer(25*time.Millisecond, func() { count.Add(1) })
	defer c.Stop()
	for range 20 {
		c.Notify()
	}
	time.Sleep(60 * time.Millisecond)
	if got := count.Load(); got != 1 {
		t.Fatalf("coalesced emit count = %d, want 1", got)
	}
}

func TestExtractThinkingPreservesCode(t *testing.T) {
	th, prose, active := ExtractThinking("Intro\n<think>hidden step</think>\nDone.", false)
	if th != "hidden step" || prose != "Intro\nDone." || active {
		t.Fatalf("non-leading think unexpected: th=%q prose=%q active=%v", th, prose, active)
	}
	th2, prose2, _ := ExtractThinking("Use `<think>` literally.\n```md\n<think>example</think>\n```", false)
	if th2 != "" || !strings.Contains(prose2, "<think>example</think>") {
		t.Fatalf("code-wrapped <think> must not be stripped: th=%q prose=%q", th2, prose2)
	}
}

func TestClassifyToolDetail(t *testing.T) {
	cases := []struct {
		title      string
		kind       string
		wantVerb   string
		wantServer string
		wantIcon   string
	}{
		{"read main.go", "", "Read", "", "i-file"},
		{"ls apps/desktop", "", "List", "", "i-folder"},
		{"find files *.go", "", "Find", "", "i-search"},
		{"grep foo", "", "Search", "", "i-search"},
		{"edit app.go", "", "Edited", "", "i-diff"},
		{"write out.go", "", "Write", "", "i-file"},
		{"apply patch fix.diff", "", "Patch", "", "i-diff"},
		{"restore checkpoint c1", "", "Restore", "", "i-history"},
		{"bash go test", "", "Ran", "", "i-terminal"},
		{"run: make build", "", "Ran", "", "i-terminal"},
		{"check git status", "", "Git", "", "i-git"},
		{"git status -s", "", "Git", "", "i-git"},
		{"calculate 2+2", "", "Calculate", "", "i-calc"},
		{"search web: mygo", "", "Web", "", "i-globe"},
		{"fetch https://go.dev", "", "Web", "", "i-globe"},
		{"activate skill ui-ux-pro-max", "", "Skill", "", "i-spark"},
		{"update tasks (3 changes)", "", "Tasks", "", "i-checks"},
		{"check task list", "", "Tasks", "", "i-checks"},
		{"delegate [agility]: inspect", "", "Subagent", "", "i-cpu"},
		{"wait for agent activity", "", "Waited", "", "i-clock"},
		{"cancel agent a1", "", "Cancelled", "", "i-x-circle"},
		{"ask: confirm?", "", "Asked", "", "i-help"},
		{"mcp.github.list_issues", "", "MCP", "github", "i-plug"},
		{"mcp__slack__post_message", "", "MCP", "slack", "i-plug"},
		{"third_party_read", "read", "Read", "", "i-file"},
		{"third_party_edit", "edit", "Edited", "", "i-diff"},
		{"third_party_search", "search", "Search", "", "i-search"},
		{"third_party_exec", "execute", "Ran", "", "i-terminal"},
		{"third_party_fetch", "fetch", "Web", "", "i-globe"},
	}
	for _, tc := range cases {
		verb, server, _, icon, _ := ClassifyToolDetail(tc.title, tc.kind)
		if verb != tc.wantVerb || server != tc.wantServer || icon != tc.wantIcon {
			t.Errorf("ClassifyToolDetail(%q, %q) = (%q, %q, %q), want (%q, %q, %q)",
				tc.title, tc.kind, verb, server, icon, tc.wantVerb, tc.wantServer, tc.wantIcon)
		}
	}
}

func TestParsePlanChecklistSupportsMarkdownBullets(t *testing.T) {
	items := parsePlanChecklist("- [x] Done step\n* [~] Active step\n• [ ] Pending step\n[x] Bare step")
	if len(items) != 4 {
		t.Fatalf("got %d items, want 4: %+v", len(items), items)
	}
	want := []string{"completed", "in_progress", "pending", "completed"}
	for i, w := range want {
		if items[i].Status != w {
			t.Errorf("item %d status = %q, want %q", i, items[i].Status, w)
		}
	}
}

func TestBuildSlashSuggestionsDefaultFallback(t *testing.T) {
	items := BuildSlashSuggestions(nil, "")
	if len(items) == 0 {
		t.Fatal("expected default ACP slash commands when command list is empty")
	}
	foundSkills := false
	for _, it := range items {
		if it.Label == "/skills" {
			foundSkills = true
		}
	}
	if !foundSkills {
		t.Fatalf("expected /skills in default suggestions, got %+v", items)
	}
}
