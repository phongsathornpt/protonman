package turn

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"log/slog"
	"strings"
)

func finalizeSafetyBudgetResponse(
	ctx context.Context,
	sink Sink,
	round int,
	assistant domain.Message,
) (domain.Message, error) {
	slog.DebugContext(ctx, "turn ignored tool calls after safety budget exhaustion",
		"round", round,
	)
	return finalizeDisabledToolCallResponse(ctx, sink, round, assistant, SafetyBudgetFallback, "safety-budget")
}

func finalizeNoProgressToolCallResponse(
	ctx context.Context,
	sink Sink,
	round int,
	assistant domain.Message,
) (domain.Message, error) {
	slog.DebugContext(ctx, "turn ignored tool calls after no-progress detection",
		"round", round,
	)
	return finalizeDisabledToolCallResponse(ctx, sink, round, assistant, NoProgressFallback, "no-progress")
}

func finalizeDisabledToolCallResponse(
	ctx context.Context,
	sink Sink,
	round int,
	assistant domain.Message,
	addition string,
	label string,
) (domain.Message, error) {
	ignoredToolCalls := len(assistant.ToolCalls)
	assistant.ToolCalls = nil
	if strings.TrimSpace(assistant.Content) != "" {
		addition = "\n\n" + addition
	}
	assistant.Content += addition
	slog.DebugContext(ctx, "turn appended disabled-tool fallback",
		"round", round,
		"ignored_tool_calls", ignoredToolCalls,
		"fallback", label,
	)
	if err := emit(ctx, sink, Event{
		Kind:  EventTextDelta,
		Round: round,
		Text:  addition,
	}); err != nil {
		return domain.Message{}, fmt.Errorf("emit %s fallback: %w", label, err)
	}
	return assistant, nil
}

func toolMessagesForExecutions(executions []executedCall, supportsVision bool) ([]domain.Message, error) {
	messages := make([]domain.Message, 0, len(executions))
	for _, execution := range executions {
		toolResult := execution.result
		content, err := json.Marshal(toolResult.ModelPayload())
		if err != nil {
			return nil, fmt.Errorf("encode tool result %q: %w", execution.call.Name, err)
		}
		modelToolName := execution.modelToolName
		if modelToolName == "" {
			modelToolName = execution.call.Name
		}
		msg := domain.Message{
			ID:                domain.NewMessageID(),
			Role:              domain.RoleTool,
			Content:           string(content),
			ToolCallID:        execution.call.ID,
			ToolName:          modelToolName,
			ToolResultIsError: execution.err != nil || toolResult.Denied || toolResult.Failure != nil,
		}
		if supportsVision && toolResult.Image != nil && toolResult.Image.Data != "" {
			msg.Parts = []domain.ContentPart{
				{Type: domain.ContentPartText, Text: string(content)},
				{Type: domain.ContentPartImage, MIMEType: toolResult.Image.MIMEType, Data: toolResult.Image.Data},
			}
		}
		messages = append(messages, msg)
	}
	return messages, nil
}
