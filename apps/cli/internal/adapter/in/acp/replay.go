package acp

import (
	"encoding/json"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

func replayContentBlocks(msg domain.Message) []map[string]any {
	var blocks []map[string]any
	if len(msg.Parts) > 0 {
		for _, part := range msg.Parts {
			switch part.Type {
			case domain.ContentPartText:
				if part.Text != "" {
					blocks = append(blocks, map[string]any{"type": string(BlockTypeText), "text": part.Text})
				}
			case domain.ContentPartImage:
				if part.Data != "" {
					block := map[string]any{"type": string(BlockTypeImage), "data": part.Data}
					if part.MIMEType != "" {
						block["mimeType"] = part.MIMEType
					}
					blocks = append(blocks, block)
				}
			}
		}
	}
	if len(blocks) == 0 && msg.Content != "" {
		blocks = append(blocks, map[string]any{"type": string(BlockTypeText), "text": msg.Content})
	}
	return blocks
}

func replayToolCall(messageID string, call domain.ToolCall, cwd string) map[string]any {
	args := call.Arguments
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	toolCall, err := tool.NewCall(call.ID, call.Name, args)
	if err != nil {
		toolCall = tool.Call{ID: call.ID, Name: call.Name, Arguments: json.RawMessage(`{}`)}
	}
	_ = messageID
	update := map[string]any{
		"sessionUpdate": "tool_call",
		"toolCallId":    toolCall.ID,
		"name":          toolCall.Name,
		"title":         TitleForToolCall(toolCall),
		"kind":          string(ToolKindForCall(toolCall)),
		"status":        string(ToolCallStatusInProgress),
		"rawInput":      toolCall.Arguments,
	}
	if locations := LocationsForToolCallInDir(toolCall, cwd); len(locations) > 0 {
		update["locations"] = locations
	}
	return update
}

// replayConversation streams every persisted message role, tool call/result,
// thought, and plan state in conversation order.
func (s *Session) replayConversation(notifier func(RPCNotification) error) error {
	s.mu.Lock()
	messages := domain.SnapshotMessages(s.messages)
	s.mu.Unlock()
	messages = domain.EnsureMessageIDs(messages)

	emitUpdate := func(update map[string]any) error {
		return notifier(RPCNotification{
			JSONRPC: "2.0",
			Method:  "session/update",
			Params:  map[string]any{"sessionId": s.id, "update": update},
		})
	}

	for _, msg := range messages {
		switch msg.Role {
		case domain.RoleUser:
			for _, block := range replayContentBlocks(msg) {
				if err := emitUpdate(map[string]any{
					"sessionUpdate": "user_message_chunk",
					"messageId":     msg.ID,
					"content":       block,
				}); err != nil {
					return err
				}
			}
		case domain.RoleAssistant:
			if msg.ReasoningContent != "" {
				if err := emitUpdate(map[string]any{
					"sessionUpdate": "agent_thought_chunk",
					"messageId":     msg.ID,
					"content":       map[string]any{"type": string(BlockTypeText), "text": msg.ReasoningContent},
				}); err != nil {
					return err
				}
			}
			for _, block := range replayContentBlocks(msg) {
				if err := emitUpdate(map[string]any{
					"sessionUpdate": "agent_message_chunk",
					"messageId":     msg.ID,
					"content":       block,
				}); err != nil {
					return err
				}
			}
			for _, call := range msg.ToolCalls {
				if err := emitUpdate(replayToolCall(msg.ID, call, s.cwd)); err != nil {
					return err
				}
			}
		case domain.RoleTool:
			callID := msg.ToolCallID
			if callID == "" {
				continue
			}
			status := string(ToolCallStatusCompleted)
			if msg.ToolResultIsError {
				status = string(ToolCallStatusFailed)
			}
			update := map[string]any{
				"sessionUpdate": "tool_call_update",
				"toolCallId":    callID,
				"status":        status,
			}
			if text := msg.TextContent(); text != "" {
				update["content"] = []map[string]any{{
					"type":    "content",
					"content": map[string]any{"type": string(BlockTypeText), "text": text},
				}}
			}
			if err := emitUpdate(update); err != nil {
				return err
			}
		}
	}
	return nil
}
