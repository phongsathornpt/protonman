package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/workspaceio"
	tuihistory "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/history"
	artifactpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/artifact"
	diffpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/diff"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
	tododomain "github.com/phongsathornpt/protonman/apps/cli/internal/feature/todo"
)

func TestDiffPaneTabsCommentAndScrollPurity(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(120, 36)
	pv := &diffPaneView{
		tab: diffpane.TabWorkingTree,
		files: []diffpane.FileSummary{
			{Status: "M", Path: "internal/app/session.go", Additions: 12, Deletions: 3, Patch: "@@ -1,2 +1,3 @@\n-old\n+new"},
		},
		loadTab: func(tab diffpane.Tab) ([]diffpane.FileSummary, error) {
			if tab == diffpane.TabPerTurn {
				return []diffpane.FileSummary{{Status: "M", Path: "turn.go", Additions: 1, Deletions: 0}}, nil
			}
			return nil, nil
		},
		onComment: func(path, comment string) {
			m.panes.bottom.prompt().SetValue("Review feedback on " + path + ": " + comment)
		},
	}
	m.panes.bottom.push(pv)
	m.requestRelayout()
	m.reconcileLayout()
	m.primeViewCaches()

	plain := ansi.Strip(m.View().Content)
	for _, want := range []string{"Diff", "Working tree", "Per turn", "Commits", "internal/app/session.go", "+12", "-3"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("/diff missing %q:\n%s", want, plain)
		}
	}
	// Inline comment flows back to composer and closes pane.
	pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Text: "c", Code: 'c'})
	for _, r := range "check nil guard" {
		pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Text: string(r), Code: r})
	}
	res := pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Code: tea.KeyEnter})
	if res.action.kind != paneActionClose || res.action.paneID != diffViewID {
		t.Fatalf("comment enter action = %+v, want close", res.action)
	}
	if !strings.Contains(m.panes.bottom.prompt().Value(), "check nil guard") {
		t.Fatalf("composer missing review comment: %q", m.panes.bottom.prompt().Value())
	}

	// Tab switch loads Per turn data.
	pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Code: tea.KeyRight})
	if len(pv.files) != 1 || pv.files[0].Path != "turn.go" {
		t.Fatalf("Per turn files = %+v", pv.files)
	}
	// Narrow width fallback must not overflow.
	m.resize(60, 24)
	m.primeViewCaches()
	assertLinesWithinWidth(t, "diff narrow", m.View().Content, 60)
}

func TestArtifactPaneDiscoversPreviewsAndToggles(t *testing.T) {
	dir := t.TempDir()
	artDir := filepath.Join(dir, "artifacts")
	if err := os.MkdirAll(artDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artDir, "notes.md"), []byte("# Audit Notes\nAll checks passed.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.workDir = dir
	m.resize(120, 36)
	cmd := m.executeCommand("/artifact")
	if !m.panes.bottom.has(artifactViewID) {
		t.Fatal("expected /artifact to open artifact pane")
	}
	if cmd == nil {
		t.Fatal("expected /artifact to return async discovery cmd")
	}
	m.Update(cmd())
	m.reconcileLayout()
	m.primeViewCaches()
	plain := ansi.Strip(m.View().Content)
	for _, want := range []string{"Generated files", "notes.md", "Markdown document", "Preview · notes.md", "All checks passed."} {
		if !strings.Contains(plain, want) {
			t.Fatalf("/artifact missing %q:\n%s", want, plain)
		}
	}
	pv := m.panes.bottom.top().(*artifactPaneView)
	pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Text: "p", Code: 'p'})
	if pv.showPreview {
		t.Fatal("expected p to toggle preview off")
	}
	m.resize(60, 24)
	m.primeViewCaches()
	assertLinesWithinWidth(t, "artifact narrow", m.View().Content, 60)
}

func TestGoalPlanPaneRendersTasksAndActions(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, []tododomain.Item{
		{ID: "t1", Text: "Verify trust gate", Status: tododomain.StatusCompleted},
		{ID: "t2", Text: "Wire plan review", Status: tododomain.StatusInProgress},
	})
	m.activeGoal = "Ship trust hardening"
	m.planMode = true
	m.todoRevision = 7
	m.resize(120, 36)

	_ = m.executeCommand("/goal review")
	if !m.panes.bottom.has(goalPlanViewID) {
		t.Fatal("expected /goal review to open goal-plan pane")
	}
	m.reconcileLayout()
	m.primeViewCaches()
	plain := ansi.Strip(m.View().Content)
	for _, want := range []string{
		"Review plan",
		"plan mode",
		"Ship trust hardening",
		"TODO plan · revision 7",
		"Verify trust gate",
		"Approve and execute",
		"Approve plan only (stay in plan mode)",
		"Revise with feedback",
		"Cancel",
	} {
		if !strings.Contains(plain, want) {
			t.Fatalf("/goal review missing %q:\n%s", want, plain)
		}
	}

	// Selecting "Revise with feedback" prefills composer.
	pv := m.panes.bottom.top().(*goalPlanPaneView)
	pv.actionIndex = 2
	res := pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Code: tea.KeyEnter})
	if res.action.kind != paneActionClose || res.action.paneID != goalPlanViewID {
		t.Fatalf("enter action = %+v, want close", res.action)
	}
	if got := m.panes.bottom.prompt().Value(); got != "Revise plan: " {
		t.Fatalf("composer prompt = %q, want %q", got, "Revise plan: ")
	}
}

func TestAgentsPaneMessageActionSendsAsync(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.agentSnapshot = []agent.AgentStatus{{ID: "strength-1", Profile: agent.ProfileStrength, State: agent.StateRunning, Task: "trace"}}
	var gotID, gotText string
	pv := &agentsPaneView{
		sendMessage: func(id, text string) tea.Cmd {
			gotID, gotText = id, text
			return nil
		},
	}
	ctx := newPaneRenderContext(m)
	pv.HandlePaneKey(ctx, tea.KeyPressMsg{Text: "m", Code: 'm'})
	if !pv.messaging {
		t.Fatal("expected m to enter message input mode")
	}
	for _, r := range "focus on tests" {
		pv.HandlePaneKey(ctx, tea.KeyPressMsg{Text: string(r), Code: r})
	}
	pv.HandlePaneKey(ctx, tea.KeyPressMsg{Code: tea.KeyEnter})
	if gotID != "strength-1" || gotText != "focus on tests" {
		t.Fatalf("sendMessage got (%q, %q), want (strength-1, focus on tests)", gotID, gotText)
	}
}

func TestDiffPaneEnterTogglesFullPatch(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(120, 36)
	pv := &diffPaneView{
		tab:   diffpane.TabWorkingTree,
		files: []diffpane.FileSummary{{Status: "M", Path: "a.go", Patch: "short"}},
		loadFullPatch: func(path string) string {
			return "full patch for " + path
		},
	}
	pv.HandlePaneKey(newPaneRenderContext(m), tea.KeyPressMsg{Code: tea.KeyEnter})
	if !pv.expanded || pv.files[0].Patch != "full patch for a.go" {
		t.Fatalf("expanded=%v patch=%q", pv.expanded, pv.files[0].Patch)
	}
}

func TestOpenArtifactFileRefusesTraversalOutsideArtifacts(t *testing.T) {
	dir := t.TempDir()
	artDir := filepath.Join(dir, "artifacts")
	if err := os.MkdirAll(artDir, 0o755); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(secret, []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := workspaceio.OpenArtifactFile(dir, "../secret.txt"); err == nil {
		t.Fatal("expected traversal outside artifacts/ to fail")
	}
	if err := workspaceio.OpenArtifactFile(dir, "secret.txt"); err == nil {
		t.Fatal("expected path outside artifacts/ to fail")
	}
}

func TestAsyncStaleGenerationGuards(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(100, 30)
	pv := &diffPaneView{tab: diffpane.TabCommits, loadGen: 2}
	m.panes.bottom.push(pv)
	m.updateDiffTabLoaded(diffTabLoadedMsg{tab: diffpane.TabCommits, gen: 1, files: []diffpane.FileSummary{{Path: "stale.go"}}})
	if len(pv.files) != 0 {
		t.Fatalf("stale diff generation applied: %+v", pv.files)
	}
	m.updateDiffTabLoaded(diffTabLoadedMsg{tab: diffpane.TabCommits, gen: 2, files: []diffpane.FileSummary{{Path: "fresh.go"}}})
	if len(pv.files) != 1 || pv.files[0].Path != "fresh.go" {
		t.Fatalf("fresh diff generation dropped: %+v", pv.files)
	}

	av := &artifactPaneView{loadGen: 2}
	m.panes.bottom.push(av)
	m.workDir = "/ws"
	m.updateArtifactsLoaded(artifactsLoadedMsg{workDir: "/ws", gen: 1, entries: []artifactpane.Entry{{Name: "stale.md"}}})
	if len(av.entries) != 0 {
		t.Fatalf("stale artifacts applied: %+v", av.entries)
	}

	m.sessionID = "sess-active"
	m.updateTodoStoreOpened(todoStoreOpenedMsg{sessionID: "sess-old", err: os.ErrNotExist})
	if strings.Contains(plainTranscript(m), "TODO store") {
		t.Fatal("stale session todo error leaked into active session")
	}
}

func TestMentionCacheEmptyAndSymlinkSkip(t *testing.T) {
	emptyDir := t.TempDir()
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.workDir = emptyDir
	if items := m.getWorkspaceMentionItems(); len(items) != 0 {
		t.Fatalf("expected empty scan, got %+v", items)
	}
	if !m.mentionCache.loaded {
		t.Fatal("expected empty workspace scan to set mentionCache.loaded")
	}

	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	insideDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(insideDir, "ok.txt"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(insideDir, "escape.txt")); err != nil {
		t.Fatal(err)
	}
	scanned := scanWorkspaceFiles(insideDir)
	for _, item := range scanned {
		if item.Name == "escape.txt" {
			t.Fatal("scanWorkspaceFiles leaked symlink escaping workspace")
		}
	}
}

func TestNarrowHistoryCellWidths(t *testing.T) {
	const width = 28
	assertLinesWithinWidth(t, "tool read excerpt", strings.Join((ToolCell{
		Name: tool.NameRead, ToolKind: tool.KindRead, ShowDetail: true,
		Body: strings.Repeat("long-read-content ", 6),
	}).RenderWidth(width), "\n"), width)
	assertLinesWithinWidth(t, "tool image preview", strings.Join((ToolCell{
		Name: tool.NameRead, ToolKind: tool.KindRead, ShowDetail: true,
		Preview: strings.Repeat("▀", 48),
	}).RenderWidth(width), "\n"), width)
	assertLinesWithinWidth(t, "patch collapsed fold", strings.Join((PatchCell{
		Name: tool.NameEdit, Paths: []string{"a.go"}, Additions: 20, Deletions: 5,
		Diff: "+a\n-b",
	}).RenderWidth(width), "\n"), width)
	assertLinesWithinWidth(t, "highlighted agent run", strings.Join((AgentRunCell{
		AgentID: "a1", Profile: agent.ProfileStrength, Task: strings.Repeat("long task ", 5),
		State: agent.StateRunning, Highlighted: true,
	}).RenderWidth(width), "\n"), width)
	assertLinesWithinWidth(t, "exec meta no duration", strings.Join((ExecCell{
		Name: tool.NameBash, Command: "echo hi", Presentation: &tuihistory.ExecPresentation{Title: "$ echo hi", Summary: strings.Repeat("summary ", 8)},
	}).RenderWidth(width), "\n"), width)
}
