package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/crash"
	mcppane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/panes/mcp"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/questionbridge"
	turnmsg "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/turn"
	diffpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/diff"
	mcppaneview "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/mcp"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	questiontool "github.com/phongsathornpt/protonman/apps/cli/internal/core/question"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

func TestOverlappingPermissionAndQuestionPromptsQueueAndCancelOnTurnError(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(80, 24)
	m.busy = true

	pResp1 := make(chan permissionResponse, 1)
	pResp2 := make(chan permissionResponse, 1)
	m.openPermission(permissionRequest{
		Request:  permission.Request{ToolName: "bash", ToolKind: permission.ToolBash, Detail: "cmd1"},
		Response: pResp1,
	})
	m.openPermission(permissionRequest{
		Request:  permission.Request{ToolName: "bash", ToolKind: permission.ToolBash, Detail: "cmd2"},
		Response: pResp2,
	})
	if len(m.pendingPermissions) != 1 {
		t.Fatalf("pendingPermissions = %d, want 1", len(m.pendingPermissions))
	}

	// Resolving first advances to second instead of dropping it.
	m.resolvePermission(optionDeny)
	select {
	case r := <-pResp1:
		if r.Resolution.Action != permission.ActionDeny {
			t.Fatalf("first permission = %s, want deny", r.Resolution.Action)
		}
	default:
		t.Fatal("first permission response was not delivered")
	}
	if !m.hasPermissionView() || len(m.pendingPermissions) != 0 {
		t.Fatalf("second permission did not become active (has=%v queued=%d)", m.hasPermissionView(), len(m.pendingPermissions))
	}

	qResp1 := make(chan questionbridge.Response, 1)
	qResp2 := make(chan questionbridge.Response, 1)
	m.openQuestion(questionRequest{
		Request:  questiontool.Request{Question: "Q1?"},
		Response: qResp1,
	})
	m.openQuestion(questionRequest{
		Request:  questiontool.Request{Question: "Q2?"},
		Response: qResp2,
	})
	if len(m.pendingQuestions) != 1 {
		t.Fatalf("pendingQuestions = %d, want 1", len(m.pendingQuestions))
	}

	// Turn error cancels active & queued permission and question prompts cleanly.
	m.updateTurnDone(turnmsg.Done{Err: errors.New("boom")})
	for name, ch := range map[string]chan permissionResponse{"p2": pResp2} {
		select {
		case r := <-ch:
			if r.Err == nil {
				t.Fatalf("%s expected cancel err", name)
			}
		default:
			t.Fatalf("%s remained blocked after turn error", name)
		}
	}
	for name, ch := range map[string]chan questionbridge.Response{"q1": qResp1, "q2": qResp2} {
		select {
		case r := <-ch:
			if r.Err == nil {
				t.Fatalf("%s expected cancel err", name)
			}
		default:
			t.Fatalf("%s remained blocked after turn error", name)
		}
	}
	if m.hasPermissionView() || m.questionView() != nil {
		t.Fatal("modals remained open after turn error")
	}
}

func TestReadExistingFileForDiffConfinedToWorkspace(t *testing.T) {
	ws := t.TempDir()
	outsideDir := t.TempDir()
	insideFile := filepath.Join(ws, "ok.txt")
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	linkFile := filepath.Join(ws, "escape.txt")
	if err := os.WriteFile(insideFile, []byte("inside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outsideFile, []byte("TOP-SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, linkFile); err != nil {
		t.Fatal(err)
	}
	if data, ok := readExistingFileForDiff(context.Background(), ws, "ok.txt", nil); !ok || string(data) != "inside" {
		t.Fatalf("inside read = (%q, %v), want inside", data, ok)
	}
	if _, ok := readExistingFileForDiff(context.Background(), ws, outsideFile, nil); ok {
		t.Fatal("outside absolute path must be rejected")
	}
	if _, ok := readExistingFileForDiff(context.Background(), ws, "escape.txt", nil); ok {
		t.Fatal("symlink escaping workspace must be rejected")
	}
}

func TestTranscriptNavExitsWhenNoCollapsiblesRemain(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(80, 24)
	m.navMode = true
	m.focusedCellIndex = 4
	handled, _ := m.handleTranscriptNavKey(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if handled {
		t.Fatal("expected unhandled key to pass through")
	}
	if m.navMode {
		t.Fatal("expected stale transcript nav mode to exit when no collapsibles exist")
	}
}

func TestRestoreSessionControlsResetsPlanReasoningAndNavBounds(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAlwaysApprove, emptyTodoItems())
	m.setPlanEnabled(true)
	m.navMode = true
	m.focusedCellIndex = 99
	m.resize(80, 24)
	r1 := &ReasoningCell{Content: "one"}
	m.historyState.Append(r1)
	// Clamps out-of-bounds focusedCellIndex instead of panicking.
	if handled, _ := m.handleTranscriptNavKey(tea.KeyPressMsg{Code: tea.KeyDown}); !handled {
		t.Fatal("expected nav down handled")
	}
	if m.focusedCellIndex != 0 {
		t.Fatalf("focusedCellIndex = %d, want 0", m.focusedCellIndex)
	}
	committedBefore, _ := m.historyState.Revisions()
	m.historyState.SetHighlightedCell(nil)
	committedAfter, _ := m.historyState.Revisions()
	if committedAfter <= committedBefore {
		t.Fatal("SetHighlightedCell must bump committedRevision so viewport redraws")
	}

	m.restoreSessionControls(&app.SessionDetail{ID: "sess-b"})
	if m.sessionID != "sess-b" || m.planMode || m.planModeFlag.Load() {
		t.Fatalf("restoreSessionControls failed to reset session/planMode: id=%q plan=%v", m.sessionID, m.planMode)
	}
	if m.service.Mode() != permission.ModeAsk {
		t.Fatalf("expected empty PermissionMode to reset to ask, got %s", m.service.Mode())
	}
}

func TestCrashReportRedactsSecretsAndMCPUpsertPreservesEnv(t *testing.T) {
	report := crash.BuildCrashReport("Authorization: Bearer sk-ant-secret-1234567890abcdef", "sk-proj-9999999999999999999999")
	if strings.Contains(report, "sk-ant-secret-1234567890abcdef") || strings.Contains(report, "sk-proj-9999999999999999999999") {
		t.Fatalf("crash report leaked secret:\n%s", report)
	}

	store := &fakeMCPStore{items: []userstores.MCPIntegration{{Name: "fs", Command: "npx", Args: []string{"old"}, Env: []string{"API_TOKEN"}}}}
	if err := mcppane.UpsertServer(context.Background(), userstores.NewMCPIntegrations(store), "fs", "node", []string{"new"}); err != nil {
		t.Fatalf("UpsertServer: %v", err)
	}
	if len(store.items) != 1 || len(store.items[0].Env) != 1 || store.items[0].Env[0] != "API_TOKEN" {
		t.Fatalf("UpsertServer wiped Env: %+v", store.items)
	}
}

type fakeMCPStore struct {
	items   []userstores.MCPIntegration
	loadErr error
}

func (f *fakeMCPStore) Available() bool { return true }
func (f *fakeMCPStore) Load(context.Context) ([]userstores.MCPIntegration, error) {
	if f.loadErr != nil {
		return nil, f.loadErr
	}
	return f.items, nil
}
func (f *fakeMCPStore) Save(_ context.Context, items []userstores.MCPIntegration) error {
	f.items = items
	return nil
}

func TestAgentsPaneKNavigatesXCancelAndPasteDraft(t *testing.T) {
	canceled := ""
	pv := &agentsPaneView{
		selected:    1,
		cancelAgent: func(id string) error { canceled = id; return nil },
		sendMessage: func(string, string) tea.Cmd { return nil },
	}
	ctx := paneRenderContext{
		width:  100,
		height: 30,
		agentSnapshot: []agent.AgentStatus{
			{ID: "a-1", Profile: agent.ProfileAgility, State: agent.StateRunning},
			{ID: "a-2", Profile: agent.ProfileStrength, State: agent.StateRunning},
		},
	}
	pv.HandlePaneKey(ctx, tea.KeyPressMsg{Text: "k", Code: 'k'})
	if pv.selected != 0 || canceled != "" {
		t.Fatalf("k key got selected=%d canceled=%q, want selected=0 canceled=\"\"", pv.selected, canceled)
	}
	pv.HandlePaneKey(ctx, tea.KeyPressMsg{Text: "x", Code: 'x'})
	if canceled != "a-1" {
		t.Fatalf("x key canceled=%q, want a-1", canceled)
	}
	pv.HandlePaneKey(ctx, tea.KeyPressMsg{Text: "m", Code: 'm'})
	res := pv.HandlePanePaste(ctx, tea.PasteMsg{Content: "hello\nworld"})
	if !res.handled || pv.messageDraft != "hello world" {
		t.Fatalf("paste got handled=%v draft=%q, want true/hello world", res.handled, pv.messageDraft)
	}
}

func TestProviderSelectEscClearsFilterAndScrolledDigitSelect(t *testing.T) {
	items := make([]providerSelectItem, 10)
	for i := range items {
		items[i] = providerSelectItem{name: string(rune('a' + i)), displayName: "prov-" + string(rune('a'+i))}
	}
	pv := &providerSelectPaneView{items: items}
	pv.initPicker()
	ctx := paneRenderContext{width: 100, height: 32}
	pv.picker.Select(7)
	pv.HandlePaneKey(ctx, tea.KeyPressMsg{Text: "1", Code: '1'})
	// Window of 6 with selected=7 in count=10 is [2, 8).
	if got := pv.picker.Index(); got != 2 {
		t.Fatalf("digit 1 after scroll selected %d, want 2", got)
	}
	pv.picker.SetFilterText("prov-a")
	res := pv.HandlePaneKey(ctx, tea.KeyPressMsg{Code: tea.KeyEscape})
	if res.action.kind == paneActionClose || pv.picker.IsFiltered() {
		t.Fatalf("esc should clear filter before closing: action=%+v filtered=%v", res.action, pv.picker.IsFiltered())
	}
	res = pv.HandlePaneKey(ctx, tea.KeyPressMsg{Code: tea.KeyEscape})
	if res.action.kind != paneActionClose {
		t.Fatalf("second esc should close pane, got %+v", res.action)
	}

	sv := &skillsPaneView{}
	sctx := paneRenderContext{
		width:  100,
		height: 30,
		skillItems: []skillListItem{
			{name: "alpha"},
			{name: "beta"},
		},
	}
	sv.ensurePicker(sctx)
	sv.HandlePaneKey(sctx, tea.KeyPressMsg{Text: "/", Code: '/'})
	sv.HandlePanePaste(sctx, tea.PasteMsg{Content: "be\n"})
	if sv.picker.FilterValue() != "be" || !sv.picker.SettingFilter() {
		t.Fatalf("skills paste got filter=%q setting=%v", sv.picker.FilterValue(), sv.picker.SettingFilter())
	}
	sv.HandlePaneKey(sctx, tea.KeyPressMsg{Text: "1", Code: '1'})
	if sv.picker.FilterValue() != "be1" {
		t.Fatalf("skills digit while filtering was intercepted: filter=%q", sv.picker.FilterValue())
	}
}

func TestQuestionMultiSelectWriteInMergesOptionsAndPaste(t *testing.T) {
	qv := &questionPaneView{
		items: []questiontool.QuestionItem{{
			Question: "Choose items",
			Multiple: true,
			Options:  []string{"One", "Two"},
		}},
		selected:    map[int]bool{0: true},
		index:       2,
		writeInMode: true,
	}
	ctx := paneRenderContext{width: 80, height: 24}
	res := qv.HandlePanePaste(ctx, tea.PasteMsg{Content: "Custom\nChoice"})
	if !res.handled || qv.writeInText != "Custom Choice" {
		t.Fatalf("paste got handled=%v text=%q", res.handled, qv.writeInText)
	}
	res = qv.HandlePaneKey(ctx, tea.KeyPressMsg{Code: tea.KeyEnter})
	if res.action.kind != paneActionQuestionResolve {
		t.Fatalf("expected resolve action after answering, got %+v", res.action)
	}
	if res.action.questionResponse.Answer != "One, Custom Choice" {
		t.Fatalf("answer = %q, want %q", res.action.questionResponse.Answer, "One, Custom Choice")
	}
	if got := strings.Join(res.action.questionResponse.SelectedOptions, "|"); got != "One|Custom Choice" {
		t.Fatalf("selectedOptions = %q, want One|Custom Choice", got)
	}
}

func TestProviderEditorShiftTabPresetGuardAndAPIKeyWhitespace(t *testing.T) {
	pv := newProviderPaneView()
	pv.isEditing = true
	pv.nameInput.SetValue("custom")
	pv.focusIndex = 1
	pv.syncInputFocus()
	ctx := paneRenderContext{width: 100, height: 32}

	pv.HandlePaneKey(ctx, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if pv.focusIndex != 0 {
		t.Fatalf("shift+tab focusIndex = %d, want 0", pv.focusIndex)
	}
	pv.HandlePaneKey(ctx, tea.KeyPressMsg{Code: '1', Mod: tea.ModAlt})
	if pv.nameInput.Value() != "custom" {
		t.Fatalf("alt+1 overwrote edited provider name: %q", pv.nameInput.Value())
	}
	pv.focusIndex = int(providerFieldAPIKey)
	pv.syncInputFocus()
	pv.HandlePanePaste(ctx, tea.PasteMsg{Content: "sk-1234 \t\r\nabcd 5678"})
	if got := pv.apiKeyInput.Value(); got != "sk-1234abcd5678" {
		t.Fatalf("apiKeyInput = %q, want internal whitespace stripped", got)
	}
}

func TestDiffPaneExpandedResetEmptyCommentAndDraftPreserved(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.resize(100, 30)
	m.panes.bottom.prompt().SetValue("existing draft")
	m.appendPromptNote("Review feedback on a.go: check err")
	if got := m.panes.bottom.prompt().Value(); got != "existing draft\n\nReview feedback on a.go: check err" {
		t.Fatalf("composer draft overwritten: %q", got)
	}

	pv := &diffPaneView{
		files:         []diffpane.FileSummary{{Path: "a.go"}, {Path: "b.go"}},
		expanded:      true,
		scrollOffset:  4,
		commenting:    true,
		commentDraft:  "   ",
		loadFullPatch: func(string) string { return "full" },
		onComment:     func(string, string) {},
	}
	ctx := paneRenderContext{width: 100, height: 30}
	res := pv.HandlePaneKey(ctx, tea.KeyPressMsg{Code: tea.KeyEnter})
	if res.action.kind == paneActionClose || pv.commenting || pv.statusNote != "Empty comment discarded" {
		t.Fatalf("empty comment submit got action=%+v commenting=%v note=%q", res.action, pv.commenting, pv.statusNote)
	}
	pv.HandlePaneKey(ctx, tea.KeyPressMsg{Code: tea.KeyDown})
	if pv.expanded || pv.scrollOffset != 0 || pv.selected != 1 {
		t.Fatalf("down failed to reset expanded/scroll: expanded=%v scroll=%d sel=%d", pv.expanded, pv.scrollOffset, pv.selected)
	}
	pv.expanded = true
	pv.HandlePaneKey(ctx, tea.KeyPressMsg{Code: tea.KeyTab})
	if pv.expanded {
		t.Fatal("tab switch did not reset expanded")
	}
}

func TestMCPPaneDeleteExpandedClearsExpandedAndLoadErrorSurfaced(t *testing.T) {
	pv := &mcpPaneView{
		snapshot: mcppaneview.Snapshot{Servers: []mcppaneview.Server{
			{Name: "alpha", Saved: true, Status: "saved"},
			{Name: "beta", Saved: true, Status: "saved"},
		}},
		selected:     0,
		expanded:     "alpha",
		scrollOffset: 3,
		deleteServer: func(string) error { return nil },
		refresh: func() mcppaneview.Snapshot {
			return mcppaneview.Snapshot{Servers: []mcppaneview.Server{{Name: "beta", Saved: true, Status: "saved"}}}
		},
	}
	pv.HandlePaneKey(paneRenderContext{width: 100, height: 30}, tea.KeyPressMsg{Text: "d", Code: 'd'})
	if pv.expanded != "" || pv.scrollOffset != 0 {
		t.Fatalf("delete expanded left stale state: expanded=%q scroll=%d", pv.expanded, pv.scrollOffset)
	}

	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.application.MCPIntegrations = userstores.NewMCPIntegrations(&fakeMCPStore{loadErr: errors.New("corrupt config")})
	snap := m.buildMCPSnapshot()
	if !strings.Contains(snap.ErrorNote, "corrupt config") {
		t.Fatalf("buildMCPSnapshot ErrorNote = %q, want corrupt config", snap.ErrorNote)
	}
}

// Keep unused tool import avoided if permission rule helpers change later.
var _ = tool.NameBash
