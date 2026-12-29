package runtime

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"context"
	"encoding/json"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/transcriptutil"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/turn"
	domain "github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"math"
	"strings"
	"testing"
	"time"
)

func TestHistoryStateStreamsAssistantIntoActiveCell(t *testing.T) {
	state := NewHistoryState(100)
	state.Append(&UserCell{Text: "hello"})
	state.AppendAssistantDelta("hel")
	state.AppendAssistantDelta("lo")
	active, ok := state.Active().(*AssistantCell)
	if !ok {
		t.Fatalf("active cell = %T, want *AssistantCell", state.Active())
	}
	if active.Text != "hello" {
		t.Fatalf("active text = %q, want hello", active.Text)
	}
	if got := state.Raw(); got != "hello\nhello" {
		t.Fatalf("raw transcript = %q", got)
	}
	state.CommitActive()
	if state.Active() != nil {
		t.Fatalf("active cell = %T after commit, want nil", state.Active())
	}
	if got := len(state.Cells()); got != 2 {
		t.Fatalf("cell count = %d, want 2", got)
	}
}

func TestHistoryStateToolRunningToCompleted(t *testing.T) {
	state := NewHistoryState(100)
	state.StartTool("bash")
	active, ok := state.Active().(*ToolCell)
	if !ok || !active.Running {
		t.Fatalf("active tool = %#v, want running ToolCell", state.Active())
	}
	exitCode := 0
	state.CompleteTool(ToolCell{Name: "bash", Body: "ok", ExitCode: &exitCode})
	if state.Active() != nil {
		t.Fatal("completed tool should be committed")
	}
	cells := state.Cells()
	if len(cells) != 1 {
		t.Fatalf("cell count = %d, want 1", len(cells))
	}
	toolCell, ok := cells[0].(*ToolCell)
	if !ok {
		t.Fatalf("cell = %T, want *ToolCell", cells[0])
	}
	if toolCell.Running {
		t.Fatal("completed tool is still marked running")
	}
	if got := state.Raw(); !strings.Contains(got, "Run\nok\nexit 0") {
		t.Fatalf("raw transcript missing tool result: %q", got)
	}
}

func TestHistoryStateCompletesPreviouslyCommittedParallelTool(t *testing.T) {
	state := NewHistoryState(100)
	state.StartTool("read")
	state.StartTool("grep")
	state.CompleteTool(ToolCell{Name: "read", Body: "contents"})
	cells := state.Cells()
	if len(cells) != 2 {
		t.Fatalf("cell count = %d, want 2", len(cells))
	}
	first, ok := cells[0].(*ToolCell)
	if !ok || first.Running || first.Body != "contents" {
		t.Fatalf("first tool = %#v, want completed read", cells[0])
	}
	second, ok := cells[1].(*ToolCell)
	if !ok || !second.Running || second.Name != "grep" {
		t.Fatalf("second tool = %#v, want active grep", cells[1])
	}
}

func TestHistoryStateUsesCallIDForSameNameParallelTools(t *testing.T) {
	state := NewHistoryState(100)
	state.StartToolCall("read-1", "read")
	state.StartToolCall("read-2", "read")
	state.CompleteTool(ToolCell{CallID: "read-1", Name: "read", Body: "first"})
	cells := state.Cells()
	if len(cells) != 2 {
		t.Fatalf("cell count = %d, want 2", len(cells))
	}
	first, ok := cells[0].(*ToolCell)
	if !ok || first.CallID != "read-1" || first.Running || first.Body != "first" {
		t.Fatalf("first tool = %#v, want completed read-1", cells[0])
	}
	second, ok := cells[1].(*ToolCell)
	if !ok || second.CallID != "read-2" || !second.Running {
		t.Fatalf("second tool = %#v, want active read-2", cells[1])
	}
	state.CompleteTool(ToolCell{CallID: "read-2", Name: "read", Body: "second"})
	cells = state.Cells()
	second = cells[1].(*ToolCell)
	if second.Running || second.Body != "second" {
		t.Fatalf("second tool = %#v, want completed read-2", second)
	}
}

func TestHistoryStateBoundsCommittedScrollback(t *testing.T) {
	state := NewHistoryState(3)
	state.Append(&SystemCell{Text: "one"})
	state.Append(&SystemCell{Text: "two"})
	state.Append(&SystemCell{Text: "three"})
	state.Append(&SystemCell{Text: "four"})
	if got := state.Raw(); got != "two\nthree\nfour" {
		t.Fatalf("trimmed transcript = %q", got)
	}
}

func TestHistoryCellKindEnum(t *testing.T) {
	tests := []struct {
		kind HistoryCellKind
		want string
	}{{HistoryCellUnknown, "unknown"}, {HistoryCellUser, "user"}, {HistoryCellAssistant, "assistant"}, {HistoryCellTool, "tool"}, {HistoryCellSystem, "system"}, {HistoryCellError, "error"}, {HistoryCellKind(99), "unknown"}}
	for _, tt := range tests {
		if got := tt.kind.String(); got != tt.want {
			t.Errorf("HistoryCellKind(%d).String() = %q, want %q", tt.kind, got, tt.want)
		}
	}
}

func TestHistoryStateStartsAssistantOnlyOnFirstDelta(t *testing.T) {
	state := NewHistoryState(100)
	if active := state.Active(); active != nil {
		t.Fatalf("active cell before model output = %T, want nil", active)
	}
	state.AppendAssistantDelta("Hello world")
	assistant, ok := state.Active().(*AssistantCell)
	if !ok {
		t.Fatalf("active cell = %T, want *AssistantCell", state.Active())
	}
	if assistant.Text != "Hello world" {
		t.Fatalf("assistant text = %q, want Hello world", assistant.Text)
	}
}

func TestActivateSkillToolCellCompactRendering(t *testing.T) {
	xmlBody := `<skill_content name="golang-performance">
**Persona:** You are a Go performance engineer.
# Go Performance Optimization
1. Profile before optimizing...
</skill_content>`
	cell := ToolCell{Name: "skill", Body: xmlBody}
	raw := cell.RawLines()
	for _, line := range raw {
		if strings.Contains(line, "Profile before optimizing") {
			t.Fatalf("RawLines should not contain raw instruction markdown, got: %v", raw)
		}
	}
	rendered := cell.RenderWidth(80)
	joined := testPlain(strings.Join(rendered, "\n"))
	if !strings.Contains(joined, `Activated skill "golang-performance"`) {
		t.Fatalf("expected compact activation badge in render, got: %s", joined)
	}
	if strings.Contains(joined, "Profile before optimizing") {
		t.Fatalf("rendered output contains full skill instructions: %s", joined)
	}
}

func TestLoadInitialMessagesCompactsSkillDetail(t *testing.T) {
	bm := newBubbleModel(context.Background(), nil, nil, nil, nil, newPermissionBridge(), "")
	bm.loadInitialMessages([]model.Message{{Role: model.RoleTool, ToolName: "skill", Content: `<skill_content name="golang-code-style">\n# Full instructions...\n</skill_content>`}, {Role: model.RoleUser, Content: "Activated skill pdf-tool [user]:\n# PDF Guide\nLong content here..."}})
	rendered := testPlain(strings.Join(bm.historyState.RenderLines(), "\n"))
	if strings.Contains(rendered, "Full instructions") {
		t.Fatalf("history rendered full skill instructions from tool message: %s", rendered)
	}
	if strings.Contains(rendered, "Long content here") {
		t.Fatalf("history rendered full skill instructions from user message: %s", rendered)
	}
	if !strings.Contains(rendered, `Activated skill "golang-code-style"`) {
		t.Fatalf("history missing compact badge: %s", rendered)
	}
}

func TestToolCellRefinedRenderingWebFetch(t *testing.T) {
	htmlPayload := `<!DOCTYPE html>
<html lang="th">
  <head>
    <meta charset="UTF-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1.0, viewport-fit=cover" />
    <title>รวม AI ราคาถูกใน API เดียว | protonmanAI</title>
  </head>
  <body><h1>Protonman</h1><p>Many lines of HTML...</p></body>
</html>`
	state := NewHistoryState(100)
	runningCell := &ToolCell{CallID: "call-web-1", Name: "web", Target: "https://protonman.dev", ToolKind: tool.KindWeb, Running: true}
	state.StartToolCell(runningCell)
	rendered := state.RenderLines()
	joinedRunning := strings.Join(rendered, "\n")
	if !strings.Contains(joinedRunning, "↗") || !strings.Contains(joinedRunning, "Web") || !strings.Contains(joinedRunning, "https://protonman.dev") {
		t.Fatalf("expected running cell to show category icon and target, got: %s", joinedRunning)
	}
	completedCell := &ToolCell{CallID: "call-web-1", Name: "web", Target: "https://protonman.dev", ToolKind: tool.KindWeb, Body: htmlPayload, Summary: summarizeToolOutput("web", tool.KindWeb, "https://protonman.dev", htmlPayload, nil, false)}
	state.CompleteToolCall("call-web-1", "web", completedCell)
	rendered = state.RenderLines()
	joinedCompleted := strings.Join(rendered, "\n")
	if !strings.Contains(joinedCompleted, "✓") || !strings.Contains(joinedCompleted, "https://protonman.dev") {
		t.Fatalf("expected completed summary header, got: %s", joinedCompleted)
	}
	if !strings.Contains(joinedCompleted, "รวม AI ราคาถูกใน API เดียว | protonmanAI") {
		t.Fatalf("expected page title in summary, got: %s", joinedCompleted)
	}
	if strings.Contains(joinedCompleted, "<!DOCTYPE html>") || strings.Contains(joinedCompleted, "<body>") {
		t.Fatalf("raw HTML was not suppressed from rendered viewport lines: %s", joinedCompleted)
	}
	raw := state.Raw()
	if !strings.Contains(raw, "<!DOCTYPE html>") || !strings.Contains(raw, "Protonman") {
		t.Fatalf("raw transcript failed to preserve complete HTML payload: %s", raw)
	}
}

func TestToolCellRefinedRenderingReadFile(t *testing.T) {
	fileContent := strings.Repeat("fmt.Println(\"code\")\n", 50)
	cell := &ToolCell{Name: "read", Target: "internal/tui/theme.go", ToolKind: tool.KindRead, Body: fileContent, Summary: summarizeToolOutput("read", tool.KindRead, "internal/tui/theme.go", fileContent, nil, false)}
	rendered := testPlain(strings.Join(cell.RenderWidth(80), "\n"))
	if !strings.Contains(rendered, "50 lines") || !strings.Contains(rendered, "internal/tui/theme.go") {
		t.Fatalf("expected summary with line count and target, got: %s", rendered)
	}
	if !strings.Contains(rendered, "Read") {
		t.Fatalf("expected action verb 'Read' in header, got: %s", rendered)
	}
	if strings.Contains(rendered, "read") {
		t.Fatalf("raw 'read' should be replaced by SSOT DisplayName, got: %s", rendered)
	}
	if strings.Contains(rendered, "fmt.Println") {
		t.Fatalf("raw file contents should be suppressed from viewport, got: %s", rendered)
	}
	raw := strings.Join(cell.RawLines(), "\n")
	if !strings.Contains(raw, "fmt.Println") {
		t.Fatalf("raw transcript missing file content: %s", raw)
	}
	if !strings.HasPrefix(raw, "Read") {
		t.Fatalf("expected RawLines header to start with 'Read', got: %s", raw)
	}
}

func TestExecCellFolding(t *testing.T) {
	exit0 := 0
	longOutput := "line 1\nline 2\nline 3\nline 4\nline 5\nline 6\nline 7\nline 8\n"
	cell := &ExecCell{Command: "npm test", Body: longOutput, ExitCode: &exit0, Presentation: presentExecCell("npm test", "", "", longOutput)}
	rendered := testPlain(strings.Join(cell.RenderWidth(80), "\n"))
	if !strings.Contains(rendered, "Npm test") || strings.Contains(rendered, "exit 0") {
		t.Fatalf("expected semantic command title without redundant exit 0, got: %s", rendered)
	}
	if !strings.Contains(rendered, "more") || !strings.Contains(rendered, "ctrl+t") {
		t.Fatalf("expected fold indicator in long exec output, got: %s", rendered)
	}
	raw := strings.Join(cell.RawLines(), "\n")
	if !strings.Contains(raw, "line 1") || !strings.Contains(raw, "line 8") {
		t.Fatalf("raw lines should not be folded, got: %s", raw)
	}
}

func TestErrorCellDiagnosticRenderingIsInline(t *testing.T) {
	cell := &ErrorCell{ErrorKind: string(ErrorKindModelNotFound), ErrorCodeLabel: "MODEL_NOT_FOUND", Title: "Model Not Supported", Badge: "MODEL_NOT_FOUND", Text: "Model not supported detail", Suggestions: []string{"Did you mean: fallback-model"}}
	rendered := ansi.Strip(strings.Join(cell.RenderWidth(80), "\n"))
	if rendered != "× Model Not Supported · MODEL_NOT_FOUND" {
		t.Fatalf("inline diagnostic = %q", rendered)
	}
	if strings.Contains(rendered, "Did you mean") || strings.Contains(rendered, "detail") {
		t.Fatalf("inline diagnostic leaked verbose detail: %q", rendered)
	}
	raw := strings.Join(cell.RawLines(), "\n")
	if !strings.Contains(raw, "Model not supported detail") || !strings.Contains(raw, "Did you mean: fallback-model") {
		t.Fatalf("raw diagnostic lost details: %q", raw)
	}
}

func TestErrorCellIncompleteStreamUsesDistinctStableCode(t *testing.T) {
	cell := &ErrorCell{ErrorKind: string(ErrorKindStreamIncomplete), ErrorCodeLabel: "STREAM_INCOMPLETE", Title: "Provider Stream Ended Early", Badge: "STREAM_INCOMPLETE", Text: "provider closed before terminal event"}
	rendered := ansi.Strip(strings.Join(cell.RenderWidth(80), "\n"))
	if rendered != "× Provider Stream Ended Early · STREAM_INCOMPLETE" {
		t.Fatalf("incomplete stream diagnostic = %q", rendered)
	}
	if strings.Contains(rendered, "STREAM_TIMEOUT") {
		t.Fatalf("incomplete stream rendered as timeout: %q", rendered)
	}
}

func TestErrorCellServerOverloadedUsesStableCode(t *testing.T) {
	cell := &ErrorCell{ErrorKind: string(ErrorKindServerOverloaded), ErrorCodeLabel: "PROVIDER_OVERLOADED", Title: "Provider Server Overloaded", Badge: "503 SERVER_ERROR", Text: "upstream unavailable"}
	rendered := ansi.Strip(strings.Join(cell.RenderWidth(80), "\n"))
	if rendered != "× Provider Server Overloaded · PROVIDER_OVERLOADED" {
		t.Fatalf("server overload diagnostic = %q", rendered)
	}
	if strings.Contains(rendered, "503") || strings.Contains(rendered, "SERVER_ERROR") {
		t.Fatalf("stable diagnostic leaked provider transport code: %q", rendered)
	}
}

func TestErrorCellToolFailureKeepsTargetAndDiscoveryCompact(t *testing.T) {
	cell := &ErrorCell{
		ErrorKind: string(ErrorKindToolFailed), IsToolFailure: true, Title: "Read", Target: "internal/base/runtimepolicy/runtimepolicy.go",
		Code: tool.ErrorCodeNotFound, Badge: string(tool.ErrorCodeNotFound), Text: `not found: "internal/base/runtimepolicy/runtimepolicy.go"`,
		Suggestions: []string{`searched "internal/base/runtimepolicy"`, "defaults.go", "doc.go", "hardcode_guard_test.go"},
	}
	rendered := ansi.Strip(strings.Join(cell.RenderWidth(80), "\n"))
	for _, want := range []string{"× Read · not found", "internal/base/runtimepolicy/runtimepolicy.go", `↳ searched "internal/base/runtimepolicy"`, "defaults.go", "doc.go", "hardcode_guard_test.go"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("rendered tool failure missing %q:\n%s", want, rendered)
		}
	}
	if strings.Contains(rendered, "[not_found]") || strings.Contains(rendered, "Read: not found:") {
		t.Fatalf("rendered tool failure kept noisy legacy format:\n%s", rendered)
	}
	narrow := ansi.Strip(strings.Join(cell.RenderWidth(42), "\n"))
	for _, line := range strings.Split(narrow, "\n") {
		if strings.HasPrefix(strings.TrimLeft(line, " "), "internal/base") && !strings.HasPrefix(line, "  ") {
			t.Fatalf("wrapped target lost indentation: %q", line)
		}
	}
}

func TestErrorCellToolFailureShowsDiagnosticAlongsideTarget(t *testing.T) {
	cell := &ErrorCell{
		ErrorKind:     string(ErrorKindToolFailed),
		IsToolFailure: true,
		Title:         "Read",
		Target:        "internal/core/tool/tool.go",
		Badge:         "invalid_arguments",
		Text:          "read endLine must be greater than or equal to startLine",
	}
	rendered := ansi.Strip(strings.Join(cell.RenderWidth(80), "\n"))
	for _, want := range []string{"invalid arguments", "internal/core/tool/tool.go", "endLine must be greater than or equal to startLine"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("tool failure missing %q:\n%s", want, rendered)
		}
	}
}

func TestErrorCellFallbackRendering(t *testing.T) {
	cell := &ErrorCell{Title: "read", Text: "file not found"}
	rendered := strings.Join(cell.RenderWidth(80), "\n")
	if !strings.Contains(rendered, "read: file not found") {
		t.Fatalf("expected simple fallback error line, got:\n%s", rendered)
	}
	raw := strings.Join(cell.RawLines(), "\n")
	if raw != "read: file not found" {
		t.Fatalf("expected raw text to match, got %q", raw)
	}
}

func TestToolCellReadDetailFollowsDensity(t *testing.T) {
	minimal := &ToolCell{Name: "read", Target: "internal/tui/theme.go", ToolKind: tool.KindRead, Body: "// Package tui\npackage tui\n\nimport \"fmt\"\n", Summary: "4 lines (45 B)"}
	if rendered := strings.Join(minimal.RenderWidth(80), "\n"); strings.Contains(rendered, "↳") {
		t.Fatalf("minimal read leaked excerpt:\n%s", rendered)
	}
	detailed := *minimal
	detailed.ShowDetail = true
	if rendered := strings.Join(detailed.RenderWidth(80), "\n"); !strings.Contains(rendered, "package tui") || !strings.Contains(rendered, "↳") {
		t.Fatalf("detailed read missing excerpt:\n%s", rendered)
	}
}

func TestToolFailureSuggestions(t *testing.T) {
	notFoundSugg := transcriptutil.ToolFailureSuggestions("read", "", &tool.Failure{Code: tool.ErrorCodeNotFound})
	if len(notFoundSugg) == 0 {
		t.Fatalf("expected suggestions for read not found error")
	}
	protectedSugg := transcriptutil.ToolFailureSuggestions("read", "", &tool.Failure{Code: tool.ErrorCodeProtectedPath})
	if len(protectedSugg) == 0 || !strings.Contains(protectedSugg[0], "workspace protection rules") {
		t.Fatalf("expected suggestions for protected path error")
	}
	escapeSugg := transcriptutil.ToolFailureSuggestions("read", "", &tool.Failure{Code: tool.ErrorCodeOutsideWorkspace})
	if len(escapeSugg) != 1 || escapeSugg[0] != "use . or a workspace-relative path" {
		t.Fatalf("expected actionable suggestions for outside workspace error: %#v", escapeSugg)
	}
}

func TestToolFailureSuggestionsUseDiscoveryEvidence(t *testing.T) {
	failure := &tool.Failure{
		Code: tool.ErrorCodeNotFound,
		Recovery: &tool.Recovery{
			Action: tool.RecoveryDiscoverResource, Tool: tool.NameLS,
			Arguments: json.RawMessage(`{"path":"internal/base/runtimepolicy"}`),
		},
		RecoveryEvidence: &tool.RecoveryEvidence{
			Action: tool.RecoveryDiscoverResource, Tool: tool.NameLS, Output: "defaults.go",
			StructuredOutput: json.RawMessage(`{"path":"internal/base/runtimepolicy","entries":[{"name":"defaults.go","kind":"file"},{"name":"doc.go","kind":"file"},{"name":"hardcode_guard_test.go","kind":"file"},{"name":"more.go","kind":"file"}]}`),
		},
	}
	suggestions := transcriptutil.ToolFailureSuggestions(tool.NameRead, "internal/base/runtimepolicy/runtimepolicy.go", failure)
	want := []string{"nearby in internal/base/runtimepolicy: defaults.go · doc.go · hardcode_guard_test.go · +1 more"}
	if fmt.Sprint(suggestions) != fmt.Sprint(want) {
		t.Fatalf("discovery suggestions = %#v, want %#v", suggestions, want)
	}
}

func TestToolFailureSuggestionsRankNearbyFilenames(t *testing.T) {
	failure := &tool.Failure{
		Code: tool.ErrorCodeNotFound,
		Recovery: &tool.Recovery{
			Action: tool.RecoveryDiscoverResource, Tool: tool.NameLS,
			Arguments: json.RawMessage(`{"path":"internal/base/runtimepolicy"}`),
		},
		RecoveryEvidence: &tool.RecoveryEvidence{
			Action: tool.RecoveryDiscoverResource, Tool: tool.NameLS,
			StructuredOutput: json.RawMessage(`{"entries":[{"name":"z_misc.go","kind":"file"},{"name":"runtimepolicy_test.go","kind":"file"},{"name":"runtime_policy.go","kind":"file"},{"name":"runtimepolicy.md","kind":"file"}]}`),
		},
	}
	suggestions := transcriptutil.ToolFailureSuggestions(tool.NameRead, "internal/base/runtimepolicy/runtimepolicy.go", failure)
	want := []string{"nearby in internal/base/runtimepolicy: runtimepolicy.md · runtimepolicy_test.go · runtime_policy.go · +1 more"}
	if fmt.Sprint(suggestions) != fmt.Sprint(want) {
		t.Fatalf("ranked suggestions = %#v, want %#v", suggestions, want)
	}
}

func TestHistoryStateAlternateRenderCacheInvalidatesOnCommit(t *testing.T) {
	state := NewHistoryState(1000)
	state.Append(&AssistantCell{Text: "first"})
	before := strings.Join(state.RenderLinesAt(40), "\n")
	if !strings.Contains(before, "first") {
		t.Fatalf("initial alternate render missing content: %q", before)
	}
	state.Append(&AssistantCell{Text: "second"})
	after := strings.Join(state.RenderLinesAt(40), "\n")
	if !strings.Contains(after, "second") {
		t.Fatalf("alternate render cache was stale after commit: %q", after)
	}
}

func TestHistoryStateAlternateRenderCacheTracksWidth(t *testing.T) {
	state := NewHistoryState(1000)
	state.Append(&AssistantCell{Text: "a long assistant response that wraps differently by width"})
	wide := state.RenderLinesAt(60)
	narrow := state.RenderLinesAt(20)
	if len(narrow) <= len(wide) {
		t.Fatalf("narrow alternate render lines = %d, want more than wide %d", len(narrow), len(wide))
	}
}

func TestHistoryStateRenderContentMatchesRenderLines(t *testing.T) {
	state := NewHistoryState(50000)
	state.Append(&UserCell{Text: "question"})
	state.Append(&AssistantCell{Text: "## answer\n\n- one\n- two"})
	state.AppendAssistantDelta("streaming **tail**")
	want := strings.Join(state.RenderLines(), "\n")
	if got := state.RenderContent(); got != want {
		t.Fatalf("RenderContent mismatch\nwant: %q\n got: %q", want, got)
	}
	state.CommitActive()
	want = strings.Join(state.RenderLines(), "\n")
	if got := state.RenderContent(); got != want {
		t.Fatalf("committed RenderContent mismatch\nwant: %q\n got: %q", want, got)
	}
}

func TestHistoryStateRenderTailContentMatchesFullSuffix(t *testing.T) {
	state := NewHistoryState(50000)
	for i := 0; i < 8; i++ {
		state.Append(&AssistantCell{Text: fmt.Sprintf("answer %d\nsecond line", i)})
	}
	state.AppendAssistantDelta("stream one\nstream two\nstream three")
	full := strings.Split(state.RenderContent(), "\n")
	got, truncated := state.RenderTailContent(5)
	if !truncated {
		t.Fatal("expected tail render to truncate older content")
	}
	want := strings.Join(full[len(full)-5:], "\n")
	if got != want {
		t.Fatalf("tail mismatch\nwant: %q\n got: %q", want, got)
	}
}

func TestHistoryStateRenderTailContentMatchesFullSuffixInsideOpenFence(t *testing.T) {
	state := NewHistoryState(50000)
	for i := 0; i < 12; i++ {
		state.Append(&AssistantCell{Text: fmt.Sprintf("answer %d\nsecond line", i)})
	}
	state.AppendAssistantDelta("```go\npackage main\nfunc main() {\nprintln(\"streaming\")")
	full := strings.Split(state.RenderContent(), "\n")
	got, truncated := state.RenderTailContent(6)
	if !truncated {
		t.Fatal("expected fenced tail render to truncate older content")
	}
	want := strings.Join(full[len(full)-6:], "\n")
	if got != want {
		t.Fatalf("fenced tail mismatch\nwant: %q\n got: %q", want, got)
	}
}

func TestExecCellSeparatesStderrAndStreamTruncation(t *testing.T) {
	exit1 := 1
	cell := &ExecCell{Command: "go test ./...", Stdout: "package a ok\n", Stderr: "package b failed\n", ExitCode: &exit1, StdoutTruncated: true, Truncated: true, FailureCode: tool.ErrorCodeCommandFailed, Presentation: presentExecCell("go test ./...", "package a ok\n", "package b failed\n", "")}
	rendered := strings.Join(cell.RenderWidth(80), "\n")
	for _, want := range []string{"Go test ./...", "exit 1", "package a ok", "stderr:", "package b failed", "stdout truncated"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("render missing %q:\n%s", want, rendered)
		}
	}
	raw := strings.Join(cell.RawLines(), "\n")
	for _, want := range []string{"stderr:", "exit 1"} {
		if !strings.Contains(raw, want) {
			t.Fatalf("raw missing %q:\n%s", want, raw)
		}
	}
	if strings.Contains(raw, "failure: command_failed") {
		t.Fatalf("raw redundantly exposes command_failed next to exit code:\n%s", raw)
	}
}

func TestExecCellHugeMixedOutputStaysBoundedButRawRemainsComplete(t *testing.T) {
	exit := 1
	stdout := strings.Repeat("stdout payload ไทย 東京 "+strings.Repeat("x", 80)+"\n", 2000)
	stderr := strings.Repeat("stderr payload "+strings.Repeat("y", 80)+"\n", 1200)
	cell := &ExecCell{Name: "bash", Command: "stress-output", Stdout: stdout, Stderr: stderr, ExitCode: &exit}
	rendered := cell.RenderWidth(40)
	if len(rendered) > 16 {
		t.Fatalf("huge mixed output rendered %d viewport lines, want bounded presentation", len(rendered))
	}
	joined := testPlain(strings.Join(rendered, "\n"))
	for _, want := range []string{"more · ctrl+t", "stderr:", "exit 1"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("bounded mixed output missing %q: %q", want, joined)
		}
	}
	for _, line := range rendered {
		if got := textview.Width(line); got > 40 {
			t.Fatalf("huge mixed output line width=%d exceeds 40: %q", got, line)
		}
	}
	raw := strings.Join(cell.RawLines(), "\n")
	if !strings.Contains(raw, "stdout payload ไทย 東京") || !strings.Contains(raw, "stderr payload") {
		t.Fatal("raw transcript lost huge stdout/stderr content")
	}
}

func TestAgentToolCellRendersOrchestrationSemantics(t *testing.T) {
	running := (&AgentToolCell{Name: "subagent", Target: "explorer-7", Running: true, Spinner: "⠋"}).RenderWidth(80)
	if got := strings.Join(running, "\n"); !strings.Contains(got, "Coordinating subagents") || strings.Contains(got, "wait agent") {
		t.Fatalf("running agent cell=%q", got)
	}
	completed := (&AgentToolCell{Name: "subagent", Target: "explorer-7", Summary: "explorer-7 · completed · found routing issue"}).RenderWidth(80)
	if got := strings.Join(completed, "\n"); !strings.Contains(got, "found routing issue") {
		t.Fatalf("completed agent cell=%q", got)
	}
}

func TestApplyTurnEventsCoalescesContiguousText(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, nil)
	m.applyTurnEvents([]turn.Event{{Kind: turn.EventTextDelta, Round: 2, Text: "alpha"}, {Kind: turn.EventTextDelta, Round: 2, Text: " beta"}, {Kind: turn.EventTextDelta, Round: 2, Text: " gamma"}})
	active, ok := m.historyState.Active().(*AssistantCell)
	if !ok {
		t.Fatalf("active cell=%T, want assistant", m.historyState.Active())
	}
	if active.Text != "alpha beta gamma" {
		t.Fatalf("assistant text=%q", active.Text)
	}
	if m.turnProgress.Round != 2 {
		t.Fatalf("round=%d, want 2", m.turnProgress.Round)
	}
}

func TestAgentToolCellRawLinesUseOrchestrationLabel(t *testing.T) {
	cell := AgentToolCell{Name: "subagent", Target: "explorer-7", Running: true, Spinner: "⠋"}
	got := strings.Join(cell.RawLines(), "\n")
	if got != "Coordinating subagents" {
		t.Fatalf("RawLines()=%q", got)
	}
}

func TestPatchCellRenderingPolish(t *testing.T) {
	patch := &PatchCell{Name: "edit", Summary: "1 file", Paths: []string{"cmd/protonman/main.go"}, Body: "Wrote file successfully to cmd/protonman/main.go."}
	rendered := patch.RenderWidth(80)
	joined := testPlain(strings.Join(rendered, "\n"))
	if strings.Contains(joined, "✓ +") {
		t.Fatalf("unexpected glyph stutter '✓ +' in patch cell header:\n%s", joined)
	}
	if !strings.Contains(joined, "✓") || !strings.Contains(joined, "Edit") {
		t.Fatalf("expected clean checkmark and tool display name 'Edit' in patch cell header:\n%s", joined)
	}
	if strings.Contains(joined, "Wrote file successfully to") {
		t.Fatalf("expected redundant body to be suppressed in patch cell:\n%s", joined)
	}
	multiPatch := &PatchCell{Name: "edit", Summary: "6 files", Paths: []string{"file1.go", "file2.go", "file3.go", "file4.go", "file5.go", "file6.go"}}
	multiRendered := multiPatch.RenderWidth(80)
	multiJoined := strings.Join(multiRendered, "\n")
	if !strings.Contains(multiJoined, "file1.go") || !strings.Contains(multiJoined, "file3.go") {
		t.Fatalf("expected first 3 files to be visible:\n%s", multiJoined)
	}
	if strings.Contains(multiJoined, "file4.go") {
		t.Fatalf("expected file4.go and beyond to be folded:\n%s", multiJoined)
	}
	if !strings.Contains(multiJoined, "+3 more files") {
		t.Fatalf("expected fold hint for remaining files:\n%s", multiJoined)
	}
}

func TestExecCellClampsLongLinesAndHighlightsDiff(t *testing.T) {
	longLine := "data: " + strings.Repeat("x", 200)
	cell := &ExecCell{Name: "bash", Command: "curl https://api.example.com", Stdout: longLine}
	rendered := cell.RenderWidth(60)
	joined := testPlain(strings.Join(rendered, "\n"))
	if strings.Contains(joined, strings.Repeat("x", 200)) {
		t.Fatalf("expected 200-char line to be clamped horizontally in viewport:\n%s", joined)
	}
	if !strings.Contains(joined, "…") {
		t.Fatalf("expected ellipsis truncation indicator on long line:\n%s", joined)
	}
	diffCell := &ExecCell{Name: "bash", Command: "git diff", Stdout: "@@ -1,3 +1,4 @@\n+func New() {}\n-old()\n"}
	diffRendered := diffCell.RenderWidth(80)
	diffJoined := strings.Join(diffRendered, "\n")
	if !strings.Contains(diffJoined, "+func New() {}") || !strings.Contains(diffJoined, "-old()") {
		t.Fatalf("expected diff lines to be preserved in diff render:\n%s", diffJoined)
	}
}

func TestActivateSkillFallbackToTarget(t *testing.T) {
	cell := &ToolCell{Name: "skill", Target: `"pdf-processing"`, Body: "Loaded skill instructions successfully.", ToolKind: tool.KindRead}
	rendered := cell.RenderWidth(80)
	joined := testPlain(strings.Join(rendered, "\n"))
	if !strings.Contains(joined, `"pdf-processing"`) {
		t.Fatalf("expected target skill name to appear in header:\n%s", joined)
	}
	if !strings.Contains(joined, "Activated skill") {
		t.Fatalf("expected 'Activated skill' in header:\n%s", joined)
	}
}

func TestTaskBodySuppressionInTranscript(t *testing.T) {
	if !shouldSuppressBody(tool.KindTask, "todo") {
		t.Fatal("expected KindTask to suppress body in transcript")
	}
	if !shouldSuppressBody(tool.KindTask, "todo") {
		t.Fatal("expected todo to suppress body in transcript")
	}
	if !shouldSuppressBody(tool.KindEdit, "edit") {
		t.Fatal("expected KindEdit to suppress body in transcript")
	}
}

func TestEditToolUsesStructuredPatchCell(t *testing.T) {
	registry := newNamedTestRegistry(tool.Definition{Name: "edit", Description: "apply a workspace patch", Kind: tool.KindEdit, PermissionDetailKey: "patch"})
	service := newBubbleTestService(t, registry, permission.ModeAlwaysApprove, permission.Config{})
	m := newBubbleModel(context.Background(), service, registry, emptyTodoItems(), nil, newPermissionBridge(), "")
	call, err := tool.NewCall("edit-1", "edit", []byte(`{"action":"patch","patch":"*** Begin Patch\n*** Update File: internal/a.go\n*** End Patch"}`))
	if err != nil {
		t.Fatalf("NewCall() error = %v", err)
	}
	m.appendToolCall(call)
	cell, ok := m.historyState.Active().(*PatchCell)
	if !ok {
		t.Fatalf("active cell = %T, want *PatchCell", m.historyState.Active())
	}
	if len(cell.Paths) != 1 || cell.Paths[0] != "internal/a.go" {
		t.Fatalf("patch paths = %#v, want internal/a.go", cell.Paths)
	}
}

func TestEditToolRetryCoalescingInSameLine(t *testing.T) {
	registry := newNamedTestRegistry(tool.Definition{Name: "edit", Description: "apply a workspace patch", Kind: tool.KindEdit, PermissionDetailKey: "patch"})
	service := newBubbleTestService(t, registry, permission.ModeAlwaysApprove, permission.Config{})
	m := newBubbleModel(context.Background(), service, registry, emptyTodoItems(), nil, newPermissionBridge(), "")

	// 1. First edit attempt on update_runtime.go
	call1, err := tool.NewCall("edit-1", "edit", []byte(`{"action":"replace","filePath":"update_runtime.go","oldString":"foo","newString":"bar"}`))
	if err != nil {
		t.Fatal(err)
	}
	m.appendToolCall(call1)

	// 1b. Fail the first attempt
	m.applyToolResult("edit", tool.Result{
		CallID:   "edit-1",
		ToolName: "edit",
		Failure:  &tool.Failure{Code: tool.ErrorCodeExecution, Message: "execute edit: oldString was not found in \"update_runtime.go\""},
	}, nil)

	// Verify it was marked as retrying
	committed := m.historyState.Committed()
	if len(committed) != 1 {
		t.Fatalf("expected 1 committed cell after initial failure, got %d", len(committed))
	}
	patch1, ok := committed[0].(*PatchCell)
	if !ok || !patch1.Retrying {
		t.Fatalf("expected committed cell to be retrying *PatchCell, got %#v", committed[0])
	}

	// 2. Intermediate recovery read on the same file
	readCall, err := tool.NewCall("read-1", "read", []byte(`{"path":"update_runtime.go"}`))
	if err != nil {
		t.Fatal(err)
	}
	m.appendToolCall(readCall)
	m.applyToolResult("read", tool.Result{
		CallID:   "read-1",
		ToolName: "read",
		Output:   "file contents 19 lines",
	}, nil)

	if len(m.historyState.Committed()) != 2 {
		t.Fatalf("expected 2 committed cells (failed edit + recovery read), got %d", len(m.historyState.Committed()))
	}

	// 3. Retry edit on the same file
	call2, err := tool.NewCall("edit-2", "edit", []byte(`{"action":"replace","filePath":"update_runtime.go","oldString":"actual","newString":"bar"}`))
	if err != nil {
		t.Fatal(err)
	}
	m.appendToolCall(call2)

	// The retry should coalesce into the same line and discard the recovery read
	if len(m.historyState.Committed()) != 1 {
		t.Fatalf("expected intermediate read to be discarded and retry coalesced to 1 cell, got %d", len(m.historyState.Committed()))
	}

	// 3b. Complete the retry successfully
	m.applyToolResult("edit", tool.Result{
		CallID:   "edit-2",
		ToolName: "edit",
		Output:   "The file update_runtime.go has been updated.",
	}, nil)

	finalCommitted := m.historyState.Committed()
	if len(finalCommitted) != 1 {
		t.Fatalf("expected exactly 1 final committed cell, got %d", len(finalCommitted))
	}
	finalPatch, ok := finalCommitted[0].(*PatchCell)
	if !ok {
		t.Fatalf("expected final cell to be *PatchCell, got %T", finalCommitted[0])
	}
	if finalPatch.Attempts != 2 {
		t.Errorf("Attempts = %d, want 2", finalPatch.Attempts)
	}
	if finalPatch.Retrying {
		t.Errorf("expected Retrying to be false on completed patch")
	}
	rendered := finalPatch.RenderWidth(80)
	if len(rendered) == 0 || !strings.Contains(rendered[0], "retried 1x") {
		t.Fatalf("expected 'retried 1x' in rendered header: %q", rendered[0])
	}
}

func TestEditToolFinalFailureWhenUnrecovered(t *testing.T) {
	registry := newNamedTestRegistry(tool.Definition{Name: "edit", Description: "apply a workspace patch", Kind: tool.KindEdit, PermissionDetailKey: "patch"})
	service := newBubbleTestService(t, registry, permission.ModeAlwaysApprove, permission.Config{})
	m := newBubbleModel(context.Background(), service, registry, emptyTodoItems(), nil, newPermissionBridge(), "")

	// 1. First attempt fails
	call1, _ := tool.NewCall("edit-1", "edit", []byte(`{"action":"replace","filePath":"update_runtime.go","oldString":"foo","newString":"bar"}`))
	m.appendToolCall(call1)
	m.applyToolResult("edit", tool.Result{CallID: "edit-1", ToolName: "edit", Failure: &tool.Failure{Code: tool.ErrorCodeExecution, Message: "error 1"}}, nil)

	// 2. Retry attempt fails
	call2, _ := tool.NewCall("edit-2", "edit", []byte(`{"action":"replace","filePath":"update_runtime.go","oldString":"foo","newString":"bar"}`))
	m.appendToolCall(call2)
	m.applyToolResult("edit", tool.Result{CallID: "edit-2", ToolName: "edit", Failure: &tool.Failure{Code: tool.ErrorCodeExecution, Message: "error 2"}}, nil)

	// 3. Turn completes without recovery
	m.historyState.FinalizeRetryingTools()

	committed := m.historyState.Committed()
	if len(committed) != 1 {
		t.Fatalf("expected 1 committed cell, got %d", len(committed))
	}
	patch, ok := committed[0].(*PatchCell)
	if !ok {
		t.Fatalf("expected *PatchCell, got %T", committed[0])
	}
	if patch.Attempts != 2 {
		t.Errorf("Attempts = %d, want 2", patch.Attempts)
	}
	if patch.Retrying {
		t.Errorf("expected Retrying to be false after finalize")
	}
	rendered := patch.RenderWidth(80)
	if len(rendered) == 0 || !strings.Contains(rendered[0], "failed after 2 attempts") {
		t.Fatalf("expected 'failed after 2 attempts' in header: %q", rendered[0])
	}
}

func TestTranscriptRawRichTogglePreservesRelativeScrollPosition(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(80, 24)
	for i := 0; i < 80; i++ {
		m.appendUser(fmt.Sprintf("question %02d", i))
		m.appendAssistant("answer with **markdown** and some detail")
	}
	m.panes.showTranscript = true
	m.refreshTranscriptViewport(true)
	m.panes.transcript.SetYOffset(m.panes.transcript.YOffset() / 2)
	before := m.panes.transcript.ScrollPercent()
	if before <= 0 || before >= 1 {
		t.Fatalf("test setup scroll percent=%f, want middle position", before)
	}
	_ = m.updateTranscriptKey(testText("r"))
	afterRaw := m.panes.transcript.ScrollPercent()
	if diff := math.Abs(afterRaw - before); diff > 0.08 {
		t.Fatalf("raw toggle scroll percent jumped from %.3f to %.3f", before, afterRaw)
	}
	_ = m.updateTranscriptKey(testText("r"))
	afterRich := m.panes.transcript.ScrollPercent()
	if diff := math.Abs(afterRich - before); diff > 0.08 {
		t.Fatalf("rich toggle scroll percent jumped from %.3f to %.3f", before, afterRich)
	}
}

func TestTranscriptOverlayIncludesLiveAssistantTail(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(80, 24)
	m.appendAssistantDelta("streaming now")
	m.panes.showTranscript = true
	m.refreshTranscriptViewport(true)
	if !strings.Contains(m.transcriptOverlayView(), "streaming now") {
		t.Fatalf("transcript overlay omitted active cell: %s", m.transcriptOverlayView())
	}
	_ = m.updateTranscriptKey(testText("r"))
	if !m.panes.rawTranscript {
		t.Fatal("r did not toggle raw transcript mode")
	}
}

func TestTranscriptOverlayUsesTailDuringStreamingAndHydratesForScroll(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(80, 24)
	for i := 0; i < 70; i++ {
		m.appendUser(fmt.Sprintf("question %02d with context", i))
		m.appendAssistant("answer with **markdown** and enough detail to wrap across lines")
	}
	m.appendAssistantDelta(strings.Repeat("live response line\n", 20))
	m.busy = true
	m.panes.showTranscript = true
	m.refreshTranscriptViewport(true)
	_ = m.panes.transcript.View()
	if !m.panes.transcriptTailOnly {
		t.Fatal("live transcript did not use a bounded tail")
	}
	tailLines := m.panes.transcript.TotalLineCount()
	fullLines := len(m.historyState.RenderLinesAt(max(1, m.panes.transcript.Width())))
	if tailLines >= fullLines {
		t.Fatalf("tail line count=%d, want fewer than full history=%d", tailLines, fullLines)
	}

	_ = m.updateTranscriptKey(testKey(tea.KeyPgUp))
	if m.panes.transcriptTailOnly {
		t.Fatal("scrolling did not hydrate full transcript history")
	}
	if m.panes.transcript.TotalLineCount() <= tailLines {
		t.Fatalf("hydrated line count=%d, want more than bounded tail=%d", m.panes.transcript.TotalLineCount(), tailLines)
	}
	if m.panes.transcript.AtBottom() {
		t.Fatalf("scroll-up did not move into transcript history: offset=%d height=%d lines=%d", m.panes.transcript.YOffset(), m.panes.transcript.Height(), m.panes.transcript.TotalLineCount())
	}

	m.appendAssistantDelta("latest delta")
	m.refreshTranscriptViewport(false)
	if !m.panes.transcriptTailStale {
		t.Fatal("offscreen stream update did not mark transcript tail stale")
	}
	visibleLines := m.panes.transcript.TotalLineCount()
	m.panes.transcript.GotoBottom()
	m.refreshTranscriptViewport(false)
	if !m.panes.transcriptTailOnly || m.panes.transcriptTailStale {
		t.Fatalf("returning to live tail left tail_only=%v stale=%v", m.panes.transcriptTailOnly, m.panes.transcriptTailStale)
	}
	if m.panes.transcript.TotalLineCount() >= visibleLines {
		t.Fatalf("return to tail kept full history lines=%d, previous full lines=%d", m.panes.transcript.TotalLineCount(), visibleLines)
	}
	if !strings.Contains(testPlain(m.panes.transcript.View()), "latest delta") {
		t.Fatal("live transcript tail omitted the latest streamed delta")
	}
	m.updateMouseEvent(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if m.panes.transcriptTailOnly || m.panes.transcript.AtBottom() {
		t.Fatalf("mouse scroll did not hydrate older transcript: tail_only=%v offset=%d lines=%d", m.panes.transcriptTailOnly, m.panes.transcript.YOffset(), m.panes.transcript.TotalLineCount())
	}
}

func TestInitialMessagesRestoreIntoHistoryAndNextTurn(t *testing.T) {
	registry, _ := newBubbleTestRegistry()
	service := newBubbleTestService(t, registry, permission.ModeAsk, permission.Config{})
	messages := []model.Message{{Role: model.RoleUser, Content: "previous question"}, {Role: model.RoleAssistant, Content: "previous answer"}}
	m := newBubbleModel(context.Background(), service, registry, emptyTodoItems(), nil, newPermissionBridge(), "", messages)
	plain := plainTranscript(m)
	if !strings.Contains(plain, "previous question") || !strings.Contains(plain, "previous answer") {
		t.Fatalf("restored transcript = %q", plain)
	}
	if len(m.conversation.Messages()) != 2 {
		t.Fatalf("provider history length = %d, want 2", len(m.conversation.Messages()))
	}
}

func TestRetryLifecycleUpdatesAndClearsTUIProgress(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, nil)
	retry := domain.RetryEvent{Reason: "overloaded", Attempt: 1, MaxRetries: 2, RetryAt: time.Now().Add(2 * time.Second)}
	m.applyTurnEvent(turn.Event{Kind: turn.EventRetryScheduled, Round: 1, Retry: retry})
	if m.activity != "retrying" || m.turnProgress.Retry.Attempt != 1 {
		t.Fatalf("retry progress = %+v activity=%q", m.turnProgress.Retry, m.activity)
	}
	m.applyTurnEvent(turn.Event{Kind: turn.EventTextDelta, Round: 1, Text: "recovered"})
	if !m.turnProgress.Retry.RetryAt.IsZero() || m.activity != "" {
		t.Fatalf("retry state not cleared after model output: %+v activity=%q", m.turnProgress.Retry, m.activity)
	}
}

func TestTranscriptKeyboardNavigationMode(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(80, 24)

	reasoning := &ReasoningCell{Content: "streaming thoughts", Streaming: false}
	reasoning.SetExpanded(false)
	patch := &PatchCell{
		Name:      "edit",
		Diff:      "@@ -1,5 +1,15 @@\n+line1\n+line2\n+line3\n+line4\n+line5\n+line6\n+line7\n+line8\n+line9\n+line10",
		Additions: 10,
	}
	m.historyState.Append(reasoning)
	m.historyState.Append(patch)

	collapsibles := m.historyState.CollapsibleCells()
	if len(collapsibles) != 2 {
		t.Fatalf("expected 2 collapsibles, got %d", len(collapsibles))
	}

	if m.navMode {
		t.Fatal("expected navMode to be false initially")
	}

	// Press Esc with empty prompt -> enters navMode
	m.Update(testKey(tea.KeyEsc))
	if !m.navMode {
		t.Fatal("expected Esc to enter navMode")
	}
	if m.focusedCellIndex != 1 {
		t.Fatalf("expected focusedCellIndex=1, got %d", m.focusedCellIndex)
	}
	if !patch.Highlighted {
		t.Fatal("expected patch to be highlighted")
	}

	// Press 'k' -> moves highlight to index 0 (reasoning)
	m.Update(testText("k"))
	if m.focusedCellIndex != 0 {
		t.Fatalf("expected focusedCellIndex=0, got %d", m.focusedCellIndex)
	}
	if !reasoning.Highlighted || patch.Highlighted {
		t.Fatal("expected reasoning highlighted and patch not highlighted")
	}

	// Press Enter -> toggles reasoning expansion
	if reasoning.IsExpanded() {
		t.Fatal("expected reasoning collapsed initially")
	}
	m.Update(testKey(tea.KeyEnter))
	if !reasoning.IsExpanded() {
		t.Fatal("expected Enter to expand reasoning")
	}

	// Press 'j' -> moves highlight back to index 1 (patch)
	m.Update(testText("j"))
	if m.focusedCellIndex != 1 {
		t.Fatalf("expected focusedCellIndex=1, got %d", m.focusedCellIndex)
	}

	// Press Space -> toggles patch expansion
	if patch.IsExpanded() {
		t.Fatal("expected patch collapsed initially")
	}
	m.Update(testText(" "))
	if !patch.IsExpanded() {
		t.Fatal("expected Space to expand patch")
	}

	// Press 'i' -> exits navMode
	m.Update(testText("i"))
	if m.navMode {
		t.Fatal("expected 'i' to exit navMode")
	}
	if reasoning.Highlighted || patch.Highlighted {
		t.Fatal("expected highlights cleared after exiting navMode")
	}

	// Press Esc again -> re-enters navMode
	m.Update(testKey(tea.KeyEsc))
	if !m.navMode {
		t.Fatal("expected Esc to enter navMode again")
	}

	// Press Esc again -> exits navMode
	m.Update(testKey(tea.KeyEsc))
	if m.navMode {
		t.Fatal("expected Esc to exit navMode")
	}
}

func TestTranscriptMouseClickTogglesCollapsible(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(80, 24)

	reasoning := &ReasoningCell{Content: "thinking steps", Streaming: false}
	reasoning.SetExpanded(false)
	m.historyState.Append(reasoning)

	if reasoning.IsExpanded() {
		t.Fatal("expected reasoning to be collapsed initially")
	}

	// Click on line 0 in the viewport (offset by rendered header height)
	headerTop := 0
	if m.layout.frame.header != "" {
		headerTop = lipgloss.Height(m.layout.frame.header)
	}
	m.Update(tea.MouseClickMsg{X: 5, Y: headerTop, Button: tea.MouseLeft})
	if !reasoning.IsExpanded() {
		t.Fatal("expected mouse click to toggle reasoning expanded")
	}

	// Click again to collapse
	m.Update(tea.MouseClickMsg{X: 5, Y: headerTop, Button: tea.MouseLeft})
	if reasoning.IsExpanded() {
		t.Fatal("expected mouse click to toggle reasoning collapsed")
	}
}

func TestErrorCellRateLimitShowsFriendlyInlineGuidance(t *testing.T) {
	cell := &ErrorCell{
		ErrorKind:      string(ErrorKindRateLimit),
		ErrorCodeLabel: "RATE_LIMITED",
		ShowInlineText: true,
		Title:          "OpenCode Free Limit Reached",
		Badge:          "FREE_USAGE_LIMIT",
		Text:           "OpenCode's free usage limit has been reached. Wait for it to reset, switch to another model or provider, or subscribe to OpenCode Go: https://opencode.ai/go",
	}
	rendered := ansi.Strip(strings.Join(cell.RenderWidth(80), "\n"))
	if !strings.Contains(rendered, "× OpenCode Free Limit Reached · RATE_LIMITED") {
		t.Fatalf("inline rate-limit header = %q", rendered)
	}
	if !strings.Contains(rendered, "Wait for it to reset") || !strings.Contains(rendered, "https://opencode.ai/go") {
		t.Fatalf("inline rate-limit guidance missing: %q", rendered)
	}
}

func TestErrorCellAuthShowsInlineGuidanceAndSuggestion(t *testing.T) {
	cell := errorCellFromDiagnostic(ClassifiedError{
		Kind:        ErrorKindAuthentication,
		Title:       "Authentication Required",
		Message:     "Provider authentication failed. The API key is missing, invalid, or expired.",
		Suggestions: []string{"Run /provider to configure your API key"},
	})
	rendered := ansi.Strip(strings.Join(cell.RenderWidth(80), "\n"))
	if !strings.Contains(rendered, "Provider authentication failed") {
		t.Fatalf("auth diagnostic missing inline message: %q", rendered)
	}
	if !strings.Contains(rendered, "Run /provider to configure your API key") {
		t.Fatalf("auth diagnostic missing primary suggestion: %q", rendered)
	}
}
