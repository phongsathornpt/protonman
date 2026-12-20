//go:build desktop || desktop_gio

package shell

import (
	"image"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func toolOutputTestContext() (layout.Context, *op.Ops) {
	operations := new(op.Ops)
	return layout.Context{
		Ops:         operations,
		Constraints: layout.Exact(image.Pt(800, 600)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
	}, operations
}

func TestDiffToolItemsDefaultCollapsed(t *testing.T) {
	sh := New(NewTheme("dark"), Bindings{})
	gtx, _ := toolOutputTestContext()

	item := desktopstate.TimelineItem{
		Kind:   desktopstate.TimelineTool,
		ID:     "tool-diff",
		Title:  "edit",
		Status: "completed",
		Text: "diff --git a/main.go b/main.go\n" +
			strings.Repeat("+added line\n", 8) +
			strings.Repeat("-removed line\n", 8),
	}

	sh.layoutToolItem(gtx, "session-1", 0, item, sh.theme.Colors.OnSurface)

	if expanded, ok := sh.toolExpanded["tool-diff"]; ok && expanded {
		t.Fatal("diff tool items must default to collapsed")
	}
}

func TestDiffToolItemKeepsExplicitExpansion(t *testing.T) {
	sh := New(NewTheme("dark"), Bindings{})
	gtx, _ := toolOutputTestContext()

	item := desktopstate.TimelineItem{
		Kind:   desktopstate.TimelineTool,
		ID:     "tool-diff",
		Title:  "edit",
		Status: "completed",
		Text:   "diff --git a/main.go b/main.go\n@@ -1,1 +1,1 @@\n-old\n+new",
	}

	sh.toolExpanded = map[string]bool{"tool-diff": true}
	sh.layoutToolItem(gtx, "session-1", 0, item, sh.theme.Colors.OnSurface)

	if !sh.toolExpanded["tool-diff"] {
		t.Fatal("explicitly expanded diff items must stay expanded")
	}
}

func TestHistoricalToolsGroupIntoActivityRow(t *testing.T) {
	session := desktopstate.SessionState{
		ID: "s1",
		Timeline: []desktopstate.TimelineItem{
			{ID: "u1", Kind: desktopstate.TimelineUser, Text: "smell disk space"},
			{ID: "h1", Kind: desktopstate.TimelineTool, Title: "bash", Status: "completed", Text: "Filesystem Size Used\n/dev/disk3s1 228Gi", Historical: true},
			{ID: "h2", Kind: desktopstate.TimelineTool, Title: "bash", Status: "completed", Text: "129G\t/Users/gg", Historical: true},
		},
	}

	rows := buildTranscriptRows(session)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want user + 1 grouped activity row: %#v", len(rows), rows)
	}
	if rows[1].kind != transcriptRowActivity || rows[1].index != 1 || rows[1].toolsEnd != 3 {
		t.Fatalf("row 1 = %#v, want grouped activity row [1,3)", rows[1])
	}
}

func TestSummarizeActivityStepsCountsGitAsCommand(t *testing.T) {
	verb, _ := splitToolAction("git")
	if verb != "Ran" {
		t.Fatalf("splitToolAction(git) verb = %q, want Ran", verb)
	}
	tools := []desktopstate.TimelineItem{
		{Title: "ls", Status: "completed"},
		{Title: "git", Status: "completed"},
		{Title: "bash", Status: "completed"},
	}
	if got := summarizeActivitySteps(tools, nil); got != "Explored 1 file, ran 2 commands" {
		t.Fatalf("summarizeActivitySteps = %q, want %q", got, "Explored 1 file, ran 2 commands")
	}
}

func TestEmbeddedToolRunningShowsSpinnerAndLargeOutputPages(t *testing.T) {
	sh := New(NewTheme("mocha"), Bindings{})
	gtx, _ := toolOutputTestContext()
	gtx.Now = time.Unix(5, 0)
	running := desktopstate.TimelineItem{
		Kind:   desktopstate.TimelineTool,
		ID:     "tool-run",
		Title:  "bash: go test ./...",
		Status: "in_progress",
		Text:   strings.Repeat("output line\n", 1200),
	}
	dims := sh.layoutToolItem(gtx, "session-1", 0, running, sh.theme.Colors.OnSurface, true)
	if dims.Size.Y <= 0 {
		t.Fatal("expected non-empty embedded running tool item")
	}
	if !sh.animFrameScheduledFor.Equal(gtx.Now) {
		t.Fatalf("embedded running tool did not schedule spinner animation frame (got %v, want %v)", sh.animFrameScheduledFor, gtx.Now)
	}
	if _, paged := sh.toolOutputPages[makeConversationCacheKey("session-1", 0, running)]; !paged {
		t.Fatal("large nested tool output must initialize bounded paging state")
	}
}

func TestHistoricalToolCompactDisclosureTogglesInlineOutput(t *testing.T) {
	sh := New(NewTheme("dark"), Bindings{})
	gtx, _, _ := layoutTestContext(800, 600)
	gtx.Constraints = layout.Constraints{Max: image.Pt(800, 600)}

	item := desktopstate.TimelineItem{
		Kind:       desktopstate.TimelineTool,
		ID:         "tool-historical",
		Title:      "bash",
		Status:     "completed",
		Text:       "Filesystem Size Used\n/dev/disk3s1 228Gi 203Gi",
		Historical: true,
	}
	collapsed := sh.layoutToolItem(gtx, "session-1", 0, item, sh.theme.Colors.OnSurface)
	sh.toolExpandButtons["tool-historical"].Click()
	expanded := sh.layoutToolItem(gtx, "session-1", 0, item, sh.theme.Colors.OnSurface)
	if expanded.Size.Y <= collapsed.Size.Y {
		t.Fatalf("expanded historical tool height = %d, collapsed = %d; click should reveal output", expanded.Size.Y, collapsed.Size.Y)
	}
}

func TestHistoricalToolPreviewUsesFirstLine(t *testing.T) {
	if got := historicalToolPreview("129G\t/Users/gg\n 36G\t/Users/gg/Library\n"); got != "129G /Users/gg" {
		t.Fatalf("preview = %q, want first tab-aligned line", got)
	}
	if got := historicalToolPreview(" \n\t\n"); got != "No output" {
		t.Fatalf("empty preview = %q, want No output", got)
	}
}

func TestHistoricalDiffDefaultsExpanded(t *testing.T) {
	sh := New(NewTheme("dark"), Bindings{})
	gtx, _, _ := layoutTestContext(800, 600)
	gtx.Constraints = layout.Constraints{Max: image.Pt(800, 600)}

	item := desktopstate.TimelineItem{
		Kind:       desktopstate.TimelineTool,
		ID:         "tool-historical-diff",
		Title:      "edit",
		Status:     "completed",
		Text:       "diff --git a/main.go b/main.go\n@@ -1,1 +1,1 @@\n-old\n+new",
		Historical: true,
	}
	collapsed := item
	collapsed.Historical = false

	got := sh.layoutToolItem(gtx, "session-1", 0, item, sh.theme.Colors.OnSurface)
	baseline := sh.layoutToolItem(gtx, "session-1", 0, collapsed, sh.theme.Colors.OnSurface)
	if got.Size.Y <= baseline.Size.Y {
		t.Fatalf("historical diff height = %d, collapsed = %d; historical diff should default expanded", got.Size.Y, baseline.Size.Y)
	}
}

func TestToolOutputWindowPagesClampAndAdvance(t *testing.T) {
	text := strings.Repeat("x", int(messagePageBytes)*2+16)

	if _, pageCount, current := toolOutputWindow(text, -1); pageCount != 3 || current != 0 {
		t.Fatalf("negative page must clamp to 0: pages=%d current=%d", pageCount, current)
	}
	if _, pageCount, current := toolOutputWindow(text, 99); pageCount != 3 || current != 2 {
		t.Fatalf("out-of-range page must clamp to last: pages=%d current=%d", pageCount, current)
	}

	page := 1
	for range 5 {
		_, pageCount, current := toolOutputWindow(text, page)
		if current != page {
			t.Fatalf("page %d rendered as %d", page, current)
		}
		page++
		if page >= pageCount {
			page = pageCount - 1
		}
	}
}

func TestToolOutputWindowPreservesRuneBoundaries(t *testing.T) {
	text := strings.Repeat("é", int(messagePageBytes)) // 2 bytes per rune

	paged, pageCount, _ := toolOutputWindow(text, 1)
	if pageCount != 2 {
		t.Fatalf("expected 2 pages, got %d", pageCount)
	}
	if !utf8.ValidString(paged) {
		t.Fatal("paged output must stay valid UTF-8")
	}
	if want := messagePageBytes; len(paged) != want {
		t.Fatalf("page size = %d, want %d", len(paged), want)
	}
}

func TestLargeToolOutputsPageByDefault(t *testing.T) {
	sh := New(NewTheme("dark"), Bindings{})
	gtx, _ := toolOutputTestContext()

	item := desktopstate.TimelineItem{
		Kind:   desktopstate.TimelineTool,
		ID:     "tool-big",
		Title:  "bash",
		Status: "completed",
		Text:   strings.Repeat("diagnostic line\n", int(maxToolOutputUnpagedBytes)/8),
	}
	sh.toolExpanded = map[string]bool{"tool-big": true}

	sh.layoutToolItem(gtx, "session-1", 0, item, sh.theme.Colors.OnSurface)

	if expanded, ok := sh.conversationExpanded[makeConversationCacheKey("session-1", 0, item)]; ok && expanded {
		t.Fatal("large tool outputs must start in the preview state, not fully expanded")
	}
}

func TestSmallToolOutputsRenderUnpaged(t *testing.T) {
	sh := New(NewTheme("dark"), Bindings{})
	gtx, _ := toolOutputTestContext()

	item := desktopstate.TimelineItem{
		Kind:   desktopstate.TimelineTool,
		ID:     "tool-small",
		Title:  "bash",
		Status: "completed",
		Text:   "short output",
	}
	sh.toolExpanded = map[string]bool{"tool-small": true}

	sh.layoutToolItem(gtx, "session-1", 0, item, sh.theme.Colors.OnSurface)

	if expanded, ok := sh.conversationExpanded[makeConversationCacheKey("session-1", 0, item)]; ok && expanded {
		t.Fatal("small outputs must not reserve a paging slot in conversationExpanded")
	}
}

func TestSessionSwitchClearsToolOutputPagingState(t *testing.T) {
	sh := New(NewTheme("dark"), Bindings{})
	key := conversationCacheKey{sessionID: "s1", itemID: "tool-1"}

	sh.toolOutputPages = map[conversationCacheKey]*toolOutputPageButtons{
		key: {},
	}
	sh.conversationExpanded = map[conversationCacheKey]bool{key: true}

	sh.syncConversation(desktopstate.State{ActiveSessionID: "s2"})

	if len(sh.toolOutputPages) != 0 {
		t.Fatalf("toolOutputPages must reset on session switch, got %d entries", len(sh.toolOutputPages))
	}
}

func TestToolOutputPageStateEviction(t *testing.T) {
	sh := New(NewTheme("dark"), Bindings{})
	for index := range maxConversationExpansionKeys {
		sh.toolOutputPageState(conversationCacheKey{itemID: "tool-" + strconv.Itoa(index)})
	}
	if len(sh.toolOutputPages) != maxConversationExpansionKeys {
		t.Fatalf("expected %d entries, got %d", maxConversationExpansionKeys, len(sh.toolOutputPages))
	}

	sh.toolOutputPageState(conversationCacheKey{itemID: "overflow"})
	if len(sh.toolOutputPages) > maxConversationExpansionKeys {
		t.Fatalf("page-state map must stay bounded at %d, got %d", maxConversationExpansionKeys, len(sh.toolOutputPages))
	}
	if _, ok := sh.toolOutputPages[conversationCacheKey{itemID: "overflow"}]; !ok {
		t.Fatal("overflow entry must be present after eviction")
	}
}

// Eviction must be deterministic FIFO: the first key admitted is the first
// key dropped, regardless of map iteration order.
func TestExpansionEvictionIsDeterministicFIFO(t *testing.T) {
	sh := New(NewTheme("dark"), Bindings{})
	first := conversationCacheKey{sessionID: "s", itemID: "first"}
	second := conversationCacheKey{sessionID: "s", itemID: "second"}

	sh.admitExpansionKey(first)
	for index := range maxConversationExpansionKeys - 1 {
		sh.admitExpansionKey(conversationCacheKey{sessionID: "s", itemID: "filler-" + strconv.Itoa(index)})
	}
	sh.admitExpansionKey(second) // full: first is oldest

	if _, ok := sh.expansionOrder.Get(first); ok {
		t.Fatal("oldest expansion key must be evicted first")
	}
	if _, ok := sh.expansionOrder.Get(second); !ok {
		t.Fatal("newest expansion key must survive")
	}
}

// Evicting an expansion key must clean every expansion-state map, not just
// the map that happened to trigger the eviction.
func TestExpansionEvictionClearsAllExpansionMaps(t *testing.T) {
	sh := New(NewTheme("dark"), Bindings{})
	victim := conversationCacheKey{sessionID: "s", itemID: "victim"}

	// The victim registers through the tool-output path with page state.
	sh.toolOutputPageState(victim)
	sh.toolExpanded = map[string]bool{"victim-tool": true}

	// Seat it for the large-message path too, then churn past the bound.
	sh.largeMessageDisclosureButtons(victim)
	sh.conversationExpanded[victim] = true
	sh.conversationPage[victim] = 2

	for index := range maxConversationExpansionKeys {
		sh.largeMessageDisclosureButtons(conversationCacheKey{sessionID: "s", itemID: "msg-" + strconv.Itoa(index)})
	}

	if _, ok := sh.conversationExpandButtons[victim]; ok {
		t.Fatal("evicted key must leave conversationExpandButtons")
	}
	if _, ok := sh.toolOutputPages[victim]; ok {
		t.Fatal("evicted key must leave toolOutputPages")
	}
	if _, ok := sh.conversationExpanded[victim]; ok {
		t.Fatal("evicted key must leave conversationExpanded")
	}
	if _, ok := sh.conversationPage[victim]; ok {
		t.Fatal("evicted key must leave conversationPage")
	}
	if len(sh.conversationExpandButtons) > maxConversationExpansionKeys || len(sh.toolOutputPages) > maxConversationExpansionKeys {
		t.Fatal("expansion maps must stay within the shared bound")
	}
}

func TestHumanToolStatusLabels(t *testing.T) {
	cases := map[string]string{
		"completed":    "Completed",
		"in_progress":  "Running",
		"failed":       "Failed",
		"canceled":     "Canceled",
		"":             "Unknown",
		"custom_state": "Custom state",
	}
	for input, want := range cases {
		if got := humanToolStatus(input); got != want {
			t.Fatalf("humanToolStatus(%q) = %q, want %q", input, got, want)
		}
	}
}
