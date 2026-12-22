package acp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/conversation"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	domain "github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

type usageStreamingRunner struct {
	usage domain.Usage
}

func (r *usageStreamingRunner) Run(ctx context.Context, _ []model.Message, sink app.Sink) (app.Result, error) {
	if err := sink(ctx, app.Event{
		Kind: app.EventTextDelta,
		Text: "Hello world",
	}); err != nil {
		return app.Result{}, err
	}
	if err := sink(ctx, app.Event{
		Kind:  app.EventUsage,
		Usage: r.usage,
	}); err != nil {
		return app.Result{}, err
	}
	return app.Result{
		Message: model.Message{
			Role:    model.RoleAssistant,
			Content: "Hello world",
		},
	}, nil
}

func TestUsageUpdateAndSessionInfoUpdateConformToSchema(t *testing.T) {
	runner := &usageStreamingRunner{
		usage: domain.Usage{
			InputTokens:       150,
			OutputTokens:      50,
			TotalTokens:       200,
			CachedInputTokens: 25,
		},
	}
	server := newTestServerWithRunner(t, permission.ModeAlwaysApprove, runner)
	h := startServeHarness(t, server)
	h.initialize()

	// Create session
	h.request(1, "session/new", SessionNewParams{Cwd: t.TempDir()})
	newFrame := h.response(1, 2*time.Second)
	var newRes SessionNewResult
	if err := json.Unmarshal(newFrame["result"], &newRes); err != nil {
		t.Fatalf("decode session/new result: %v", err)
	}

	// Send prompt
	h.request(2, "session/prompt", SessionPromptParams{
		SessionID: newRes.SessionID,
		Prompt: []ContentBlock{
			{Type: BlockTypeText, Text: "What is the status?"},
		},
	})

	// Wait for prompt response
	h.response(2, 3*time.Second)

	// Collect notifications sent to harness
	var observedUsage map[string]json.RawMessage
	var observedInfo map[string]json.RawMessage

	for {
		select {
		case frame := <-h.notifications:
			if method, ok := frame["method"]; ok && string(method) == `"session/update"` {
				assertACPSchema(t, "SessionNotification", frame["params"])
				var params struct {
					SessionID string         `json:"sessionId"`
					Update    map[string]any `json:"update"`
				}
				if err := json.Unmarshal(frame["params"], &params); err == nil {
					switch params.Update["sessionUpdate"] {
					case "usage_update":
						observedUsage = frame
					case "session_info_update":
						observedInfo = frame
					}
				}
			}
		case frame := <-h.frames:
			if method, ok := frame["method"]; ok && string(method) == `"session/update"` {
				assertACPSchema(t, "SessionNotification", frame["params"])
				var params struct {
					SessionID string         `json:"sessionId"`
					Update    map[string]any `json:"update"`
				}
				if err := json.Unmarshal(frame["params"], &params); err == nil {
					switch params.Update["sessionUpdate"] {
					case "usage_update":
						observedUsage = frame
					case "session_info_update":
						observedInfo = frame
					}
				}
			}
		case <-time.After(200 * time.Millisecond):
			goto done
		}
	}
done:
	if observedUsage == nil {
		t.Fatal("expected usage_update notification, but none was observed")
	}
	if observedInfo == nil {
		t.Fatal("expected session_info_update notification, but none was observed")
	}

	var usageParams struct {
		SessionID string `json:"sessionId"`
		Update    struct {
			Used uint64 `json:"used"`
			Size uint64 `json:"size"`
		} `json:"update"`
	}
	if err := json.Unmarshal(observedUsage["params"], &usageParams); err != nil {
		t.Fatalf("decode usage update params: %v", err)
	}
	if usageParams.Update.Used != 200 {
		t.Errorf("usage used = %d, want 200", usageParams.Update.Used)
	}
	if usageParams.Update.Size <= 0 {
		t.Errorf("usage size = %d, want > 0", usageParams.Update.Size)
	}

	var infoParams struct {
		SessionID string `json:"sessionId"`
		Update    struct {
			Title     *string `json:"title"`
			UpdatedAt *string `json:"updatedAt"`
		} `json:"update"`
	}
	if err := json.Unmarshal(observedInfo["params"], &infoParams); err != nil {
		t.Fatalf("decode info update params: %v", err)
	}
	if infoParams.Update.Title == nil || *infoParams.Update.Title == "" {
		t.Errorf("expected non-empty title in session_info_update")
	}
	if infoParams.Update.UpdatedAt == nil || *infoParams.Update.UpdatedAt == "" {
		t.Errorf("expected non-empty updatedAt in session_info_update")
	}
}

type reasoningStreamingRunner struct{}

func (reasoningStreamingRunner) Run(ctx context.Context, _ []model.Message, sink app.Sink) (app.Result, error) {
	if err := sink(ctx, app.Event{Kind: app.EventReasoningDelta, Text: "thinking"}); err != nil {
		return app.Result{}, err
	}
	if err := sink(ctx, app.Event{Kind: app.EventTextDelta, Text: "answer"}); err != nil {
		return app.Result{}, err
	}
	return app.Result{Message: model.Message{Role: model.RoleAssistant, Content: "answer"}}, nil
}

func TestReasoningDeltaEmitsAgentThoughtChunk(t *testing.T) {
	server := newTestServerWithRunner(t, permission.ModeAlwaysApprove, reasoningStreamingRunner{})
	h := startServeHarness(t, server)
	h.initialize()
	h.request(1, "session/new", SessionNewParams{Cwd: t.TempDir()})
	var created SessionNewResult
	if err := json.Unmarshal(h.response(1, 2*time.Second)["result"], &created); err != nil {
		t.Fatal(err)
	}
	h.request(2, "session/prompt", SessionPromptParams{SessionID: created.SessionID, Prompt: []ContentBlock{{Type: BlockTypeText, Text: "hello"}}})
	h.response(2, 2*time.Second)
	for {
		select {
		case frame := <-h.notifications:
			if string(frame["method"]) != `"session/update"` {
				continue
			}
			assertACPSchema(t, "SessionNotification", frame["params"])
			var params struct {
				Update struct {
					SessionUpdate string `json:"sessionUpdate"`
					Content       struct {
						Type string `json:"type"`
						Text string `json:"text"`
					} `json:"content"`
				} `json:"update"`
			}
			if err := json.Unmarshal(frame["params"], &params); err != nil {
				t.Fatal(err)
			}
			if params.Update.SessionUpdate == "agent_thought_chunk" {
				if params.Update.Content.Type != "text" || params.Update.Content.Text != "thinking" {
					t.Fatalf("thought chunk = %#v", params.Update.Content)
				}
				return
			}
		case <-time.After(500 * time.Millisecond):
			t.Fatal("agent_thought_chunk notification not received")
		}
	}
}

type capturingConversation struct {
	messages []model.Message
}

func (c *capturingConversation) Run(ctx context.Context, messages []model.Message, sink app.Sink) (app.Result, error) {
	c.messages = append([]model.Message(nil), messages...)
	return app.Result{Message: model.Message{Role: model.RoleAssistant, Content: "ok"}}, nil
}

func TestExecutePromptInjectsClientSystemPrompt(t *testing.T) {
	runner := &capturingConversation{}
	sess := &Session{id: "system-prompt-session", cwd: "/workspace", runner: runner, retention: conversation.DefaultRetentionPolicy()}
	sess.SetSystemPrompt("Follow these client instructions.")
	sess.service = &toolcall.Service{}
	// ExecutePrompt without tools only needs a non-nil loop guard; use direct history path.
	// A nil service is tolerated until a tool is requested by the runner.
	_, _ = sess.ExecutePrompt(context.Background(), []ContentBlock{{Type: BlockTypeText, Text: "hello"}}, func(RPCNotification) error { return nil })
	if len(runner.messages) == 0 {
		t.Fatal("runner received no history")
	}
	if runner.messages[0].Role != model.RoleSystem || !strings.Contains(runner.messages[0].Content, "Follow these client instructions.") {
		t.Fatalf("first message = %#v, want client system instructions", runner.messages[0])
	}
	if runner.messages[len(runner.messages)-1].Role != model.RoleUser {
		t.Fatalf("last message = %#v, want user prompt", runner.messages[len(runner.messages)-1])
	}
}
