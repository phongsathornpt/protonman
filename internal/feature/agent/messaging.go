package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/phongsathornpt/protonman/internal/adapter/out/model"
	"github.com/phongsathornpt/protonman/pkg/proton-sdk/domain"
)

type messageInbox struct {
	mu       sync.Mutex
	messages []string
	closed   bool
}

func newMessageInbox() *messageInbox {
	return &messageInbox{messages: make([]string, 0, 4)}
}

func (i *messageInbox) push(text string) bool {
	if i == nil {
		return false
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.closed {
		return false
	}
	i.messages = append(i.messages, text)
	return true
}

func (i *messageInbox) accepts() bool {
	if i == nil {
		return false
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	return !i.closed
}

func (i *messageInbox) drain() []string {
	if i == nil {
		return nil
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if len(i.messages) == 0 {
		return nil
	}
	out := append([]string(nil), i.messages...)
	i.messages = nil
	return out
}

func (i *messageInbox) drainOrClose() ([]string, bool) {
	if i == nil {
		return nil, true
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if len(i.messages) > 0 {
		out := append([]string(nil), i.messages...)
		i.messages = nil
		return out, false
	}
	i.closed = true
	return nil, true
}

func (i *messageInbox) close() {
	if i == nil {
		return
	}
	i.mu.Lock()
	i.closed = true
	i.messages = nil
	i.mu.Unlock()
}

// FollowUpOptions allows a follow-up to update the target child's agent,
// description, model, or reasoning configuration. Empty fields preserve the
// previous request (except when switching agents, where the new agent
// definition supplies its own defaults).
//
// FollowUpOptions is intentionally transport-neutral: callers validate agent
// IDs, model references, and permissions at their own boundary.
type FollowUpOptions struct {
	Agent           string
	Description     string
	SystemPrompt    string
	Profile         Profile
	Model           string
	ReasoningEffort domain.ReasoningEffort
}

// SendMessage delivers a follow-up message to an active child session. If the
// child has already finished, a continuation worker is spawned with the prior
// task/result as context and the new message as its task.
func (c *Coordinator) SendMessage(ctx context.Context, ref AgentRef, message string) (Handle, error) {
	return c.SendMessageWithOptions(ctx, ref, message, FollowUpOptions{})
}

// SendMessageWithOptions delivers a follow-up message and optionally switches
// the child agent/model configuration. A running child joins its current run
// with the same agent; switching agents requires the child to be terminal.
func (c *Coordinator) SendMessageWithOptions(ctx context.Context, ref AgentRef, message string, opts FollowUpOptions) (Handle, error) {
	if c == nil || c.closed.Load() {
		return Handle{}, ErrCoordinatorClosed
	}
	message = strings.TrimSpace(message)
	if message == "" {
		return Handle{}, fmt.Errorf("subagent message is required")
	}
	opts.Agent = strings.TrimSpace(opts.Agent)
	opts.Description = strings.TrimSpace(opts.Description)
	opts.SystemPrompt = strings.TrimSpace(opts.SystemPrompt)
	opts.Model = strings.TrimSpace(opts.Model)
	ref = ref.normalized()
	c.agentsMu.Lock()
	entry := c.agents[ref.AgentID]
	if entry == nil || entry.status.SessionID != ref.SessionID {
		c.agentsMu.Unlock()
		return Handle{}, fmt.Errorf("%w: %q", ErrNotFound, ref.AgentID)
	}
	if entry.inbox != nil {
		if opts.Agent != "" && entry.request.Agent != "" && opts.Agent != entry.request.Agent {
			if entry.inbox.accepts() {
				c.agentsMu.Unlock()
				return Handle{}, fmt.Errorf("subagent %q is running with agent %s; wait for it to finish before switching to %s", ref.AgentID, entry.request.Agent, opts.Agent)
			}
		} else if entry.inbox.push(message) {
			// Description updates are presentation metadata; keep it aligned for
			// the retained lifecycle record and subsequent events.
			if opts.Description != "" {
				entry.request.Description = opts.Description
				entry.status.Description = opts.Description
			}
			handle := Handle{SessionID: entry.status.SessionID, ID: entry.status.ID, Profile: entry.status.Profile}
			c.agentsMu.Unlock()
			return handle, nil
		}
	}
	oldRequest := entry.request
	oldResult := entry.result
	profile := entry.status.Profile
	oldID := entry.status.ID
	parentID := entry.status.ParentID
	wasTerminal := entry.status.State.Terminal()
	c.agentsMu.Unlock()

	if turnRef := TurnRefFromContext(ctx); turnRef.TurnID != "" {
		parentID = turnRef.TurnID
	}
	contextParts := []string{fmt.Sprintf("Continuing conversation with subagent %s. Previous task: %s", oldID, strings.TrimSpace(oldRequest.Task))}
	if oldRequest.Context != "" {
		contextParts = append(contextParts, "Previous context:\n"+strings.TrimSpace(oldRequest.Context))
	}
	if conclusion := strings.TrimSpace(oldResult.Conclusion); conclusion != "" {
		contextParts = append(contextParts, "Previous result:\n"+conclusion)
	} else if summary := strings.TrimSpace(oldResult.Summary); summary != "" {
		contextParts = append(contextParts, "Previous result:\n"+summary)
	}
	continuation := Request{
		SessionID:       ref.SessionID,
		ID:              oldID,
		ParentID:        parentID,
		Profile:         profile,
		Agent:           oldRequest.Agent,
		Description:     oldRequest.Description,
		SystemPrompt:    oldRequest.SystemPrompt,
		Model:           oldRequest.Model,
		ReasoningEffort: oldRequest.ReasoningEffort,
		Depth:           oldRequest.Depth,
		Task:            message,
		Context:         strings.Join(contextParts, "\n\n"),
		ResumedFrom:     oldID,
		History:         append([]model.Message(nil), oldResult.Conversation...),
	}
	agentChanged := opts.Agent != "" && opts.Agent != oldRequest.Agent
	if opts.Agent != "" {
		continuation.Agent = opts.Agent
	}
	if opts.Description != "" {
		continuation.Description = opts.Description
	}
	if agentChanged {
		// Switching agents adopts the new agent's profile, prompt, model, and
		// reasoning defaults; stale configuration from the previous agent must
		// not leak into the new agent run.
		continuation.Profile = opts.Profile
		continuation.SystemPrompt = opts.SystemPrompt
		continuation.Model = opts.Model
		continuation.ReasoningEffort = opts.ReasoningEffort
	} else {
		if opts.Profile.IsSubagent() {
			continuation.Profile = opts.Profile
		}
		if opts.SystemPrompt != "" {
			continuation.SystemPrompt = opts.SystemPrompt
		}
		if opts.Model != "" {
			continuation.Model = opts.Model
		}
		if opts.ReasoningEffort != "" {
			continuation.ReasoningEffort = opts.ReasoningEffort
		}
	}
	if err := c.enabledAllowed(); err != nil {
		return Handle{}, err
	}
	// Reuse the child's stable session ID for a terminal follow-up.
	if wasTerminal {
		c.agentsMu.Lock()
		if current := c.agents[oldID]; current == entry {
			delete(c.agents, oldID)
		}
		c.agentsMu.Unlock()
	}
	return c.Spawn(ctx, continuation)
}

func (c *Coordinator) enabledAllowed() error {
	if c.enabled.Load() {
		return nil
	}
	return ErrSubagentsDisabled
}
