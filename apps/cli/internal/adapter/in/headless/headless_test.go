package headless

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/conversation"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/session"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	applicationturn "github.com/phongsathornpt/protonman/apps/cli/internal/engine/turn"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/skill"
)

func TestHeadlessCallRunsThroughService(t *testing.T) {
	registry, handler := newTestRegistry()
	service := newTestService(t, registry, permission.ModeAlwaysApprove)
	runner, err := New(service, registry, nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	var out bytes.Buffer
	if err := runner.Run(context.Background(), `:call read {"path":"README.md"}`, &out, FormatText); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if handler.calls != 1 {
		t.Fatalf("handler calls = %d, want 1", handler.calls)
	}
	if !strings.Contains(out.String(), "file contents") {
		t.Fatalf("output = %q, want file contents", out.String())
	}
}

func TestHeadlessAskModeDeniesWithoutPrompt(t *testing.T) {
	registry, handler := newTestRegistry()
	service := newTestService(t, registry, permission.ModeAsk)
	runner, err := New(service, registry, nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	var out bytes.Buffer
	err = runner.Run(context.Background(), `/call read {"path":"README.md"}`, &out, FormatText)
	if err == nil {
		t.Fatal("Run() error = nil, want permission denied")
	}
	if handler.calls != 0 {
		t.Fatalf("handler calls = %d, want 0", handler.calls)
	}
	if !strings.Contains(out.String(), "error:") {
		t.Fatalf("denied output missing error: %q", out.String())
	}
}

func TestHeadlessJSONEmitsEvents(t *testing.T) {
	registry, _ := newTestRegistry()
	service := newTestService(t, registry, permission.ModeAlwaysApprove)
	runner, err := New(service, registry, nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	var out bytes.Buffer
	if err := runner.Run(context.Background(), `/call read {}`, &out, FormatJSON); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !strings.Contains(out.String(), `"kind":"tool_call"`) {
		t.Fatalf("json missing tool_call: %s", out.String())
	}
	if !strings.Contains(out.String(), `"kind":"tool_result"`) {
		t.Fatalf("json missing tool_result: %s", out.String())
	}
}

func TestHeadlessPersistsTranscriptWithoutToolArguments(t *testing.T) {
	registry, _ := newTestRegistry()
	service := newTestService(t, registry, permission.ModeAlwaysApprove)
	runner, err := New(service, registry, nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	var out bytes.Buffer
	if err := runner.Run(context.Background(), `/call read {"path":"secret"}`, &out, FormatText); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	stored := runner.SessionState()
	if len(stored) != 2 {
		t.Fatalf("session messages = %d, want 2", len(stored))
	}
	if stored[0].Role != model.RoleUser || !strings.Contains(stored[0].Content, "/call read") {
		t.Fatalf("user message = %+v", stored[0])
	}
	if stored[1].Role != model.RoleAssistant || len(stored[1].ToolCalls) != 0 {
		t.Fatalf("compacted assistant history = %+v", stored[1])
	}
	if !strings.Contains(stored[1].Content, "Historical tool read result") {
		t.Fatalf("compacted history = %q", stored[1].Content)
	}
	if strings.Contains(stored[1].Content, "secret") {
		t.Fatalf("persisted tool arguments: %+v", stored)
	}

	next, err := New(service, registry, nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := next.LoadSession(session.State{Messages: stored}); err != nil {
		t.Fatalf("LoadSession() error = %v", err)
	}
	restored := next.Messages()
	if len(restored) != 2 {
		t.Fatalf("restored messages = %d, want 2", len(restored))
	}
	if restored[1].Role != model.RoleAssistant || len(restored[1].ToolCalls) != 0 {
		t.Fatalf("restored assistant history = %+v", restored[1])
	}
	if strings.Contains(restored[1].Content, `{}`) {
		t.Fatalf("restored history fabricated empty tool arguments: %q", restored[1].Content)
	}
}

func TestHeadlessTurnRequiresRunner(t *testing.T) {
	registry, _ := newTestRegistry()
	service := newTestService(t, registry, permission.ModeAsk)
	runner, err := New(service, registry, nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	err = runner.Run(context.Background(), "hello", ioDiscard(), FormatText)
	if err == nil || !strings.Contains(err.Error(), "model client is not configured") {
		t.Fatalf("Run() error = %v, want model client message", err)
	}
}

func TestHeadlessTurnStreamsEvents(t *testing.T) {
	registry, _ := newTestRegistry()
	service := newTestService(t, registry, permission.ModeAsk)
	loop := &scriptedTurn{
		events: []applicationturn.Event{
			{Kind: applicationturn.EventTextDelta, Text: "hello"},
		},
		result: applicationturn.Result{
			Message: model.Message{Role: model.RoleAssistant, Content: "hello"},
		},
	}
	runner, err := New(service, registry, loop)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	var out bytes.Buffer
	if err := runner.Run(context.Background(), "hi", &out, FormatText); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !strings.Contains(out.String(), "hello") {
		t.Fatalf("turn output = %q", out.String())
	}
	if len(runner.Messages()) != 2 {
		t.Fatalf("messages = %d, want 2", len(runner.Messages()))
	}
	if loop.parentID == "" || !strings.HasPrefix(loop.parentID, "headless-turn-") {
		t.Fatalf("parent id = %q, want headless turn ownership", loop.parentID)
	}
}

func ioDiscard() *bytes.Buffer {
	return &bytes.Buffer{}
}

type scriptedTurn struct {
	events   []applicationturn.Event
	result   applicationturn.Result
	err      error
	parentID string
}

func (s *scriptedTurn) Run(
	ctx context.Context,
	_ []model.Message,
	sink applicationturn.Sink,
) (applicationturn.Result, error) {
	s.parentID = agent.ParentIDFromContext(ctx)
	for _, event := range s.events {
		if err := sink(ctx, event); err != nil {
			return applicationturn.Result{}, err
		}
	}
	return s.result, s.err
}

func TestHeadlessPreservesReplaySafeCheckpointOnFailure(t *testing.T) {
	registry, _ := newTestRegistry()
	service := newTestService(t, registry, permission.ModeAsk)
	loop := &scriptedTurn{
		result: applicationturn.Result{ReplaySafe: true, Rounds: 1, Messages: []model.Message{
			{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "read-1", Name: "read", Arguments: json.RawMessage(`{"path":"README.md"}`)}}},
			{Role: model.RoleTool, ToolCallID: "read-1", ToolName: "read", Content: `{"output":"ok"}`},
		}},
		err: errors.New("later stream failed"),
	}
	runner, err := New(service, registry, loop)
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Run(context.Background(), "inspect", ioDiscard(), FormatText); err == nil {
		t.Fatal("Run() error = nil, want failure")
	}
	messages := runner.Messages()
	if len(messages) != 3 || messages[0].Role != model.RoleUser || messages[1].Role != model.RoleAssistant || messages[2].Role != model.RoleTool {
		t.Fatalf("messages = %#v, want user plus replay-safe assistant/tool checkpoint", messages)
	}
}

type testHandler struct {
	definition tool.Definition
	calls      int
}

func (h *testHandler) Definition() tool.Definition { return h.definition }

func (h *testHandler) Execute(_ context.Context, call tool.Call) (tool.Result, error) {
	h.calls++
	return tool.Result{CallID: call.ID, ToolName: call.Name, Output: "file contents"}, nil
}

type testRegistry struct {
	handler *testHandler
}

func (r *testRegistry) Lookup(name string) (tool.Handler, bool) {
	if name != r.handler.definition.Name {
		return nil, false
	}
	return r.handler, true
}

func (r *testRegistry) Definitions() []tool.Definition {
	return []tool.Definition{r.handler.definition}
}

func newTestRegistry() (*testRegistry, *testHandler) {
	handler := &testHandler{
		definition: tool.Definition{
			Name:                "read",
			Description:         "read a file",
			Kind:                tool.KindRead,
			PermissionDetailKey: "path",
		},
	}
	return &testRegistry{handler: handler}, handler
}

func newTestService(t *testing.T, registry tool.Registry, mode permission.Mode) *toolcall.Service {
	t.Helper()
	policy, err := permission.NewPolicy(permission.Config{})
	if err != nil {
		t.Fatalf("NewPolicy() error = %v", err)
	}
	service, err := toolcall.NewService(registry, policy, toolcall.WithMode(mode))
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	return service
}

func TestFormatEnumAndTextMarshaling(t *testing.T) {
	formats := []Format{FormatText, FormatJSON}
	for _, f := range formats {
		if !f.Valid() {
			t.Fatalf("expected format %s to be valid", f)
		}
		text, err := f.MarshalText()
		if err != nil {
			t.Fatalf("MarshalText() error = %v", err)
		}
		var decoded Format
		if err := decoded.UnmarshalText(text); err != nil {
			t.Fatalf("UnmarshalText() error = %v", err)
		}
		if decoded != f {
			t.Fatalf("round-trip failed: got %s, want %s", decoded, f)
		}
	}
	if FormatUnknown.Valid() {
		t.Fatal("FormatUnknown should not be valid")
	}
	if Format(99).Valid() {
		t.Fatal("Format(99) should not be valid")
	}
	var invalid Format
	if err := invalid.UnmarshalText([]byte("invalid")); err == nil {
		t.Fatal("UnmarshalText(invalid) error = nil, want error")
	}
}

func TestHeadlessSkillsCommands(t *testing.T) {
	registry, _ := newTestRegistry()
	service := newTestService(t, registry, permission.ModeAlwaysApprove)

	t.Run("no skills configured", func(t *testing.T) {
		runner, err := New(service, registry, nil)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		var out bytes.Buffer
		if err := runner.Run(context.Background(), "/skills", &out, FormatText); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if !strings.Contains(out.String(), "No agent skills discovered.") {
			t.Fatalf("output = %q, want no skills discovered", out.String())
		}
	})

	t.Run("list and activate skills", func(t *testing.T) {
		skills := skill.NewRegistry(
			skill.Skill{
				Name:        "pdf-processing",
				Description: "Extract PDF text",
				Scope:       skill.ScopeUser,
				Resources:   []string{"scripts/extract.py"},
			},
			skill.Skill{
				Name:        "git-helper",
				Description: "Git helper tools",
				Scope:       skill.ScopeProject,
			},
		)
		runner, err := New(service, registry, nil, WithSkills(skills))
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}

		// Initial list via /skills: 0/2 active
		var out bytes.Buffer
		if err := runner.Run(context.Background(), "/skills", &out, FormatText); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if !strings.Contains(out.String(), "Agent Skills (0/2 active):") ||
			!strings.Contains(out.String(), "[ ] pdf-processing [user]: Extract PDF text") ||
			!strings.Contains(out.String(), "[ ] git-helper [project]: Git helper tools") {
			t.Fatalf("output = %q, want skills checklist", out.String())
		}

		// Initial list via /skill (alias): also 0/2 active
		out.Reset()
		if err := runner.Run(context.Background(), "/skill", &out, FormatText); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if !strings.Contains(out.String(), "Agent Skills (0/2 active):") ||
			!strings.Contains(out.String(), "[ ] pdf-processing [user]: Extract PDF text") {
			t.Fatalf("output = %q, want skills checklist via /skill alias", out.String())
		}

		// List active: none
		out.Reset()
		if err := runner.Run(context.Background(), "/skills active", &out, FormatText); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if !strings.Contains(out.String(), "No active agent skills in this session.") {
			t.Fatalf("output = %q, want no active skills", out.String())
		}

		// Activate pdf-processing (case-insensitive)
		out.Reset()
		if err := runner.Run(context.Background(), "/skill PDF-Processing", &out, FormatText); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if !strings.Contains(out.String(), "[x] Activated skill pdf-processing [user]: Extract PDF text") ||
			!strings.Contains(out.String(), "scripts/extract.py") {
			t.Fatalf("output = %q, want activated skill notification card", out.String())
		}
		if !skills.IsActivated("pdf-processing") {
			t.Fatal("expected pdf-processing to be activated in registry")
		}

		// Active list now shows 1
		out.Reset()
		if err := runner.Run(context.Background(), "/skills active", &out, FormatText); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if !strings.Contains(out.String(), "Active Agent Skills (1):") ||
			!strings.Contains(out.String(), "[x] pdf-processing") {
			t.Fatalf("output = %q, want active list with 1 skill", out.String())
		}

		// Toggle off using /skills toggle
		out.Reset()
		if err := runner.Run(context.Background(), "/skills toggle pdf-processing", &out, FormatText); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if !strings.Contains(out.String(), "[ ] Skill \"pdf-processing\" deactivated.") {
			t.Fatalf("output = %q, want deactivated message", out.String())
		}
		if skills.IsActivated("pdf-processing") {
			t.Fatal("expected pdf-processing to be deactivated")
		}

		// Deactivate already inactive skill
		out.Reset()
		if err := runner.Run(context.Background(), "/skill deactivate pdf-processing", &out, FormatText); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if !strings.Contains(out.String(), "[ ] Skill \"pdf-processing\" is not active.") {
			t.Fatalf("output = %q, want not active message", out.String())
		}
	})

	t.Run("skills lock and check commands", func(t *testing.T) {
		tempDir := t.TempDir()
		skillDir := filepath.Join(tempDir, "git-helper")
		if err := os.MkdirAll(skillDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("git helper instructions"), 0o644); err != nil {
			t.Fatal(err)
		}

		skills := skill.NewRegistry(
			skill.Skill{
				Name:        "git-helper",
				Description: "Git helper tools",
				Scope:       skill.ScopeProject,
				BaseDir:     skillDir,
				Location:    filepath.Join(skillDir, "SKILL.md"),
			},
		)
		lockPath := filepath.Join(tempDir, "skills-lock.json")
		skills.SetProjectLock(lockPath, nil)

		runner, err := New(service, registry, nil, WithSkills(skills))
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}

		// Initially check: no lock found
		var out bytes.Buffer
		if err := runner.Run(context.Background(), "/skills check", &out, FormatText); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if !strings.Contains(out.String(), "No project skill lock found") {
			t.Fatalf("output = %q, want no lock found message", out.String())
		}

		// Lock project skills
		out.Reset()
		if err := runner.Run(context.Background(), "/skills lock", &out, FormatText); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if !strings.Contains(out.String(), "Locked 1 project skill(s)") {
			t.Fatalf("output = %q, want locked 1 skill message", out.String())
		}

		// Check after locking: verified
		out.Reset()
		if err := runner.Run(context.Background(), "/skills check", &out, FormatText); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if !strings.Contains(out.String(), "[verified] git-helper") || !strings.Contains(out.String(), "All locked skills verified cleanly") {
			t.Fatalf("output = %q, want verified message", out.String())
		}

		// Modify skill on disk: check detects drift
		if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("modified content"), 0o644); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		if err := runner.Run(context.Background(), "/skills check", &out, FormatText); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if !strings.Contains(out.String(), "[drifted]  git-helper") {
			t.Fatalf("output = %q, want drifted message", out.String())
		}
	})

	t.Run("tools command removed", func(t *testing.T) {
		runner, err := New(service, registry, nil)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		var out bytes.Buffer
		if err := runner.Run(context.Background(), "/help", &out, FormatText); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if strings.Contains(out.String(), "/tools") {
			t.Fatalf("help still advertises removed /tools command: %q", out.String())
		}
		out.Reset()
		if err := runner.Run(context.Background(), "/tools", &out, FormatText); err == nil || !strings.Contains(err.Error(), `unknown command "tools"`) {
			t.Fatalf("removed /tools error = %v, want unknown command", err)
		}
	})

	t.Run("help lists skill commands", func(t *testing.T) {
		runner, err := New(service, registry, nil)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		var out bytes.Buffer
		if err := runner.Run(context.Background(), "/help", &out, FormatText); err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if !strings.Contains(out.String(), "/skills [name]") ||
			!strings.Contains(out.String(), "(alias: /skill)") {
			t.Fatalf("help output missing unified skill command: %q", out.String())
		}
	})
}

func TestHeadlessSkillInvocation(t *testing.T) {
	registry, _ := newTestRegistry()
	service := newTestService(t, registry, permission.ModeAlwaysApprove)
	s := skill.Skill{
		Name:        "pdf-processing",
		Description: "Extract PDF text",
		Scope:       skill.ScopeUser,
	}

	t.Run("help lists active skills when activated", func(t *testing.T) {
		skillsReg := skill.NewRegistry(s)
		if err := skillsReg.Activate("pdf-processing"); err != nil {
			t.Fatal(err)
		}
		runner, err := New(service, registry, nil, WithSkills(skillsReg))
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := runner.Run(context.Background(), "/help", &out, FormatText); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "Active Skills:") || !strings.Contains(out.String(), "/pdf-processing") {
			t.Fatalf("expected /help to contain Active Skills section: %q", out.String())
		}
	})

	t.Run("invoke active skill with arguments", func(t *testing.T) {
		skillsReg := skill.NewRegistry(s)
		if err := skillsReg.Activate("pdf-processing"); err != nil {
			t.Fatal(err)
		}
		loop := &scriptedTurn{
			events: []applicationturn.Event{{Kind: applicationturn.EventTextDelta, Text: "extracted"}},
			result: applicationturn.Result{Message: model.Message{Role: model.RoleAssistant, Content: "extracted"}},
		}
		runner, err := New(service, registry, loop, WithSkills(skillsReg))
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := runner.Run(context.Background(), "/pdf-processing my-file.pdf", &out, FormatText); err != nil {
			t.Fatal(err)
		}
		if len(runner.Messages()) < 2 || runner.Messages()[0].Content != "my-file.pdf" {
			t.Fatalf("expected prompt 'my-file.pdf', got %#v", runner.Messages())
		}
	})

	t.Run("invoke bare active skill uses default workspace prompt", func(t *testing.T) {
		skillsReg := skill.NewRegistry(s)
		if err := skillsReg.Activate("pdf-processing"); err != nil {
			t.Fatal(err)
		}
		loop := &scriptedTurn{
			events: []applicationturn.Event{{Kind: applicationturn.EventTextDelta, Text: "done"}},
			result: applicationturn.Result{Message: model.Message{Role: model.RoleAssistant, Content: "done"}},
		}
		runner, err := New(service, registry, loop, WithSkills(skillsReg))
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := runner.Run(context.Background(), "/pdf-processing", &out, FormatText); err != nil {
			t.Fatal(err)
		}
		want := "Apply pdf-processing to the current workspace."
		if len(runner.Messages()) < 2 || runner.Messages()[0].Content != want {
			t.Fatalf("expected prompt %q, got %#v", want, runner.Messages())
		}
	})

	t.Run("invoke inactive skill auto-activates and starts turn", func(t *testing.T) {
		skillsReg := skill.NewRegistry(s)
		loop := &scriptedTurn{
			events: []applicationturn.Event{{Kind: applicationturn.EventTextDelta, Text: "done"}},
			result: applicationturn.Result{Message: model.Message{Role: model.RoleAssistant, Content: "done"}},
		}
		runner, err := New(service, registry, loop, WithSkills(skillsReg))
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := runner.Run(context.Background(), "/pdf-processing doc.pdf", &out, FormatText); err != nil {
			t.Fatal(err)
		}
		if !skillsReg.IsActivated("pdf-processing") {
			t.Fatal("expected skill to be auto-activated")
		}
		if !strings.Contains(out.String(), "[activated skill \"pdf-processing\"]") {
			t.Fatalf("expected output to contain activation notice: %q", out.String())
		}
		if len(runner.Messages()) < 2 || runner.Messages()[0].Content != "doc.pdf" {
			t.Fatalf("expected prompt 'doc.pdf', got %#v", runner.Messages())
		}
	})

	t.Run("invoke skill with colon prefix", func(t *testing.T) {
		skillsReg := skill.NewRegistry(s)
		loop := &scriptedTurn{
			events: []applicationturn.Event{{Kind: applicationturn.EventTextDelta, Text: "done"}},
			result: applicationturn.Result{Message: model.Message{Role: model.RoleAssistant, Content: "done"}},
		}
		runner, err := New(service, registry, loop, WithSkills(skillsReg))
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := runner.Run(context.Background(), ":pdf-processing file.pdf", &out, FormatText); err != nil {
			t.Fatal(err)
		}
		if !skillsReg.IsActivated("pdf-processing") {
			t.Fatal("expected skill to be auto-activated with colon prefix")
		}
		if len(runner.Messages()) < 2 || runner.Messages()[0].Content != "file.pdf" {
			t.Fatalf("expected prompt 'file.pdf', got %#v", runner.Messages())
		}
	})
}

func TestHeadlessCancellationCancelsOwnedSubagents(t *testing.T) {
	childStarted := make(chan struct{})
	coord := agent.NewCoordinator(nil, nil, nil, nil, agent.WithRunnerFactory(func(agent.Profile, *toolcall.Service) (applicationturn.Runner, error) {
		return headlessSubagentCancelRunner{started: childStarted}, nil
	}))
	defer coord.Close()
	h, err := coord.Spawn(context.Background(), agent.Request{SessionID: "session-a", ParentID: "headless-turn-1", Profile: agent.ProfileAgility, Task: "background"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-childStarted:
	case <-time.After(time.Second):
		t.Fatal("subagent did not start")
	}
	registry, _ := newTestRegistry()
	service := newTestService(t, registry, permission.ModeAlwaysApprove)
	conversationStarted := make(chan struct{})
	runner, err := New(service, registry, blockingHeadlessConversation{started: conversationStarted}, WithSessionID("session-a"), WithAgents(app.NewAgentsForSession(coord, "session-a")))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- runner.Run(ctx, "wait", &bytes.Buffer{}, FormatText) }()
	select {
	case <-conversationStarted:
	case <-time.After(time.Second):
		t.Fatal("conversation did not start")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("headless run did not stop")
	}
	wr, err := coord.Wait(context.Background(), h.ID, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if wr.State != agent.StateCanceled {
		t.Fatalf("state=%s, want canceled", wr.State)
	}
}

type blockingHeadlessConversation struct{ started chan struct{} }

func (r blockingHeadlessConversation) Run(ctx context.Context, _ []model.Message, _ applicationturn.Sink) (applicationturn.Result, error) {
	select {
	case <-r.started:
	default:
		close(r.started)
	}
	<-ctx.Done()
	return applicationturn.Result{}, ctx.Err()
}

type headlessSubagentCancelRunner struct{ started chan struct{} }

func (r headlessSubagentCancelRunner) Run(ctx context.Context, _ []model.Message, _ applicationturn.Sink) (applicationturn.Result, error) {
	select {
	case <-r.started:
	default:
		close(r.started)
	}
	<-ctx.Done()
	return applicationturn.Result{}, ctx.Err()
}

func TestHeadlessSetMessagesAppliesLiveRetention(t *testing.T) {
	r := &Runner{retention: conversation.RetentionPolicy{MaxMessages: 2}}
	if err := r.SetMessages([]model.Message{
		{Role: model.RoleUser, Content: "old"},
		{Role: model.RoleAssistant, Content: "middle"},
		{Role: model.RoleUser, Content: "latest"},
	}); err != nil {
		t.Fatalf("SetMessages() error = %v", err)
	}
	if len(r.messages) != 2 || r.messages[0].Content != "middle" || r.messages[1].Content != "latest" {
		t.Fatalf("retained headless history = %#v", r.messages)
	}
}
