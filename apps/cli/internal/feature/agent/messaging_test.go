package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/turn"
	domain "github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func TestCoordinatorSendMessageQueuesFollowUpAndContinuation(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	var conversations [][]model.Message
	var callCount int
	coord := NewCoordinator(nil, emptyRegistry{}, nil, nil, WithRunnerFactory(func(Profile, *toolcall.Service) (turn.Runner, error) {
		return &mockRunner{runFunc: func(ctx context.Context, messages []model.Message, sink turn.Sink) (turn.Result, error) {
			mu.Lock()
			idx := callCount
			callCount++
			conversations = append(conversations, append([]model.Message(nil), messages...))
			mu.Unlock()
			if idx == 0 {
				close(started)
				select {
				case <-release:
				case <-ctx.Done():
					return turn.Result{}, ctx.Err()
				}
			}
			return turn.Result{
				Message: domain.Message{Role: domain.RoleAssistant, Content: fmt.Sprintf("reply-%d", idx+1)},
				Rounds:  1,
			}, nil
		}}, nil
	}))
	defer coord.Close()
	events, unsubscribe := coord.Subscribe(128)
	defer unsubscribe()

	ctx := context.Background()
	handle, err := coord.Spawn(ctx, Request{SessionID: "session-1", ParentID: "turn-1", Profile: ProfileAgility, Task: "initial task"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("subagent did not start")
	}

	// Active child: message is queued and injected as a follow-up turn.
	sent, err := coord.SendMessage(ctx, AgentRef{SessionID: "session-1", AgentID: handle.ID}, "follow up one")
	if err != nil {
		t.Fatal(err)
	}
	if sent.ID != handle.ID {
		t.Fatalf("active message handle = %q, want %q", sent.ID, handle.ID)
	}
	close(release)
	waitResult, err := coord.Wait(ctx, handle.ID, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if waitResult.Result == nil || strings.TrimSpace(waitResult.Result.Conclusion) != "reply-2" {
		t.Fatalf("active message result = %#v, want reply-2", waitResult.Result)
	}

	mu.Lock()
	activeCalls := len(conversations)
	secondConversation := conversations[1]
	mu.Unlock()
	if activeCalls != 2 {
		t.Fatalf("active message runner calls = %d, want 2", activeCalls)
	}
	foundFollowUp := false
	for _, msg := range secondConversation {
		if msg.Role == model.RoleUser && strings.Contains(msg.Content, "follow up one") {
			foundFollowUp = true
		}
	}
	if !foundFollowUp {
		t.Fatalf("follow-up message missing from second conversation: %#v", secondConversation)
	}

	// Collect the intermediate reply event emitted in the child->parent direction.
	var replyText string
	deadline := time.After(time.Second)
	for replyText == "" {
		select {
		case ev := <-events:
			if ev.AgentID == handle.ID && ev.Kind == EventAgentProgress && ev.ProgressKind == "reply" {
				replyText = ev.Text
			}
		case <-deadline:
			t.Fatal("intermediate reply progress event was not emitted")
		}
	}
	if replyText != "reply-1" {
		t.Fatalf("intermediate reply = %q, want reply-1", replyText)
	}

	// Completed child: message starts a continuation worker retaining prior context.
	continuation, err := coord.SendMessage(ctx, AgentRef{SessionID: "session-1", AgentID: handle.ID}, "follow up two")
	if err != nil {
		t.Fatal(err)
	}
	if continuation.ID != handle.ID || continuation.ID == "" {
		t.Fatalf("continuation handle = %#v, want stable session ID %q", continuation, handle.ID)
	}
	contResult, err := coord.Wait(ctx, continuation.ID, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if contResult.Result == nil || strings.TrimSpace(contResult.Result.Conclusion) != "reply-3" {
		t.Fatalf("continuation result = %#v, want reply-3", contResult.Result)
	}
	mu.Lock()
	thirdConversation := conversations[2]
	mu.Unlock()
	joinedContinuation := ""
	for _, message := range thirdConversation {
		joinedContinuation += message.Content + "\n"
	}
	for _, want := range []string{"reply-2", "follow up two"} {
		if !strings.Contains(joinedContinuation, want) {
			t.Fatalf("continuation transcript missing %q: %#v", want, thirdConversation)
		}
	}
}
