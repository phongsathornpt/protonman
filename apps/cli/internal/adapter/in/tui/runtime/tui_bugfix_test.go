package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	crashview "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/crash"
	mcppane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/panes/mcp"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/questionbridge"
	turnmsg "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/turn"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	questiontool "github.com/phongsathornpt/protonman/apps/cli/internal/core/question"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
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
	if data, ok := readExistingFileForDiff(ws, "ok.txt", nil); !ok || string(data) != "inside" {
		t.Fatalf("inside read = (%q, %v), want inside", data, ok)
	}
	if _, ok := readExistingFileForDiff(ws, outsideFile, nil); ok {
		t.Fatal("outside absolute path must be rejected")
	}
	if _, ok := readExistingFileForDiff(ws, "escape.txt", nil); ok {
		t.Fatal("symlink escaping workspace must be rejected")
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
	report := crashview.BuildCrashReport("Authorization: Bearer sk-ant-secret-1234567890abcdef", "sk-proj-9999999999999999999999")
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
	items []userstores.MCPIntegration
}

func (f *fakeMCPStore) Available() bool { return true }
func (f *fakeMCPStore) Load(context.Context) ([]userstores.MCPIntegration, error) {
	return f.items, nil
}
func (f *fakeMCPStore) Save(_ context.Context, items []userstores.MCPIntegration) error {
	f.items = items
	return nil
}

// Keep unused tool import avoided if permission rule helpers change later.
var _ = tool.NameBash
