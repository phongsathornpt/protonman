// Package session persists small, safety-relevant Protonman session state.
package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

const (
	currentStateVersion = 1
	maxStoredMessages   = 200
	maxStoredContent    = 32 * 1024
)

// State is the persisted portion of a Protonman session.
type State struct {
	// Version allows incompatible state formats to fail closed.
	Version int `json:"version"`
	// SessionID is the stable identity of this session. Legacy files may omit it.
	SessionID string `json:"session_id,omitempty"`
	// Revision is the durable optimistic-concurrency generation for this session state.
	Revision uint64 `json:"revision,omitempty"`
	// WorkspaceKey binds the session to the workspace it was created for without persisting an absolute path.
	WorkspaceKey string `json:"workspace_key,omitempty"`
	// WorkspaceName is a display-only basename for session discovery.
	WorkspaceName string `json:"workspace_name,omitempty"`
	// WorkspacePath records the absolute session cwd for protocol listings.
	WorkspacePath string `json:"workspace_path,omitempty"`
	// Title is the client-provided display title; empty means derive from preview.
	Title string `json:"title,omitempty"`
	// ClientSystemPrompt is the client-provided append-mode system instruction text.
	ClientSystemPrompt string `json:"client_system_prompt,omitempty"`
	// CreatedAt records the first successful save of the session.
	CreatedAt time.Time `json:"created_at,omitempty"`
	// PermissionMode is the configured mode spelling, not an enum number.
	PermissionMode string `json:"permission_mode"`
	// ActiveSkills records skills activated in this session.
	ActiveSkills []string `json:"active_skills,omitempty"`
	// ActiveGoal records the persistent objective for this session without persisting a generated system prompt.
	ActiveGoal string `json:"active_goal,omitempty"`
	// AgentProfile records the active named coding profile without persisting a generated system prompt.
	AgentProfile string `json:"agent_profile,omitempty"`
	// ModelProvider records the session-local provider override.
	ModelProvider string `json:"model_provider,omitempty"`
	// ModelID records the session-local model override.
	ModelID string `json:"model_id,omitempty"`
	// ReasoningEffort records the session reasoning override ("auto" preserves provider/profile defaults).
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	// LowConcurrencyMode records the TUI low-concurrency override: auto, on, or off.
	LowConcurrencyMode string `json:"low_concurrency_mode,omitempty"`
	// Messages is the redacted conversation transcript. Tool arguments are
	// never stored.
	Messages []Message `json:"messages,omitempty"`
	// UpdatedAt records the last successful save.
	UpdatedAt time.Time `json:"updated_at"`
}

// ToolCall is the redacted identity of an assistant-requested tool call.
// Arguments are intentionally omitted from persisted session state.
type ToolCall struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Part is one persisted provider-neutral content part. Image Data is transient
// process state and is externalized by the filesystem adapter into a bounded
// sidecar; only Blob is written to state.json.
type Part struct {
	Type     domain.ContentPartType `json:"type"`
	Text     string                 `json:"text,omitempty"`
	MIMEType string                 `json:"mime_type,omitempty"`
	Data     string                 `json:"-"`
	Blob     string                 `json:"blob,omitempty"`
}

// Message is one persisted conversation turn without tool arguments.
type Message struct {
	ID         string      `json:"id,omitempty"`
	Role       domain.Role `json:"role"`
	Content    string      `json:"content,omitempty"`
	Parts      []Part      `json:"parts,omitempty"`
	ToolName   string      `json:"tool_name,omitempty"`
	ToolCallID string      `json:"tool_call_id,omitempty"`
	ToolCalls  []ToolCall  `json:"tool_calls,omitempty"`
}

// ToModelMessages converts persisted session messages to provider-neutral model messages.
// Legacy redacted tool protocol groups are compacted to plain assistant history
// so resume never fabricates empty tool arguments.
func ToModelMessages(stored []Message) []domain.Message {
	stored = ensureStoredMessageIDs(stored)
	stored = compactToolHistory(stored)
	messages := make([]domain.Message, 0, len(stored))
	for _, message := range stored {
		if message.Role == domain.RoleSystem && isManagedSystemPrompt(message.Content) {
			continue
		}
		messages = append(messages, domain.Message{
			ID:      message.ID,
			Role:    message.Role,
			Content: message.Content,
			Parts:   toModelParts(message.Parts),
		})
	}
	return messages
}

// FromModelMessages converts provider-neutral model messages to persisted session messages.
// Tool arguments are never copied into the stored representation. Tool protocol
// groups are compacted to plain text before they leave process memory.
func FromModelMessages(messages []domain.Message) []Message {
	messages = domain.EnsureMessageIDs(messages)
	out := make([]Message, 0, len(messages))
	for _, message := range messages {
		if message.Role == domain.RoleSystem && isManagedSystemPrompt(message.Content) {
			continue
		}
		out = append(out, Message{
			ID:         message.ID,
			Role:       message.Role,
			Content:    message.Content,
			Parts:      fromModelParts(message.Parts),
			ToolName:   message.ToolName,
			ToolCallID: message.ToolCallID,
			ToolCalls:  fromModelToolCalls(message.ToolCalls),
		})
	}
	return compactToolHistory(out)
}

func toModelParts(parts []Part) []domain.ContentPart {
	if len(parts) == 0 {
		return nil
	}
	out := make([]domain.ContentPart, 0, len(parts))
	for _, part := range parts {
		out = append(out, domain.ContentPart{
			Type: part.Type, Text: part.Text, MIMEType: part.MIMEType, Data: part.Data,
		})
	}
	return out
}

func fromModelParts(parts []domain.ContentPart) []Part {
	if len(parts) == 0 {
		return nil
	}
	out := make([]Part, 0, len(parts))
	for _, part := range parts {
		out = append(out, Part{
			Type: part.Type, Text: part.Text, MIMEType: part.MIMEType, Data: part.Data,
		})
	}
	return out
}

func isManagedSystemPrompt(text string) bool {
	trimmed := strings.TrimSpace(text)
	return strings.HasPrefix(trimmed, "<proton-system-prompt ") ||
		strings.HasPrefix(trimmed, "You are Protonman, an autonomous coding agent operating inside a real workspace.") ||
		strings.HasPrefix(trimmed, "You are an Explorer subagent in Protonman.") ||
		strings.HasPrefix(trimmed, "You are a Code Reviewer subagent in Protonman.") ||
		strings.HasPrefix(trimmed, "You are a Worker subagent in Protonman.") ||
		strings.HasPrefix(trimmed, "You are Protonman in POW Mode") ||
		strings.HasPrefix(trimmed, "You are Protonman in DEX Mode") ||
		strings.HasPrefix(trimmed, "You are Protonman in INT Mode") ||
		strings.HasPrefix(trimmed, "You are Proton, an autonomous coding agent operating inside a real workspace.") ||
		strings.HasPrefix(trimmed, "You are an Explorer subagent in Proton.") ||
		strings.HasPrefix(trimmed, "You are a Code Reviewer subagent in Proton.") ||
		strings.HasPrefix(trimmed, "You are a Worker subagent in Proton.") ||
		strings.HasPrefix(trimmed, "You are Proton in POW Mode") ||
		strings.HasPrefix(trimmed, "You are Proton in DEX Mode") ||
		strings.HasPrefix(trimmed, "You are Proton in INT Mode")
}

// Summary is a bounded, display-oriented view of one persisted session.
type Summary struct {
	ID                 string    `json:"id"`
	WorkspaceKey       string    `json:"workspace_key,omitempty"`
	WorkspaceName      string    `json:"workspace_name,omitempty"`
	WorkspacePath      string    `json:"workspace_path,omitempty"`
	Title              string    `json:"title,omitempty"`
	CreatedAt          time.Time `json:"created_at,omitempty"`
	UpdatedAt          time.Time `json:"updated_at"`
	AgentProfile       string    `json:"agent_profile,omitempty"`
	ReasoningEffort    string    `json:"reasoning_effort,omitempty"`
	LowConcurrencyMode string    `json:"low_concurrency_mode,omitempty"`
	MessageCount       int       `json:"message_count"`
	Preview            string    `json:"preview,omitempty"`
}

// ListOptions bounds session discovery and optionally filters by workspace identity.
type ListOptions struct {
	WorkspaceKey string
	Prefix       string
	Limit        int
	Offset       int
}

// ErrInvalidSessionID indicates that an ID could escape the session store
// directory or otherwise cannot name a state file safely.
var ErrInvalidSessionID = errors.New("invalid session id")

// ErrRevisionConflict indicates that a stale session snapshot attempted to overwrite newer state.
var ErrRevisionConflict = errors.New("session revision conflict")

func inferWorkspaceKeyFromSessionID(sessionID string) string {
	const prefix = "workspace-"
	if !strings.HasPrefix(sessionID, prefix) {
		return ""
	}
	rest := strings.TrimPrefix(sessionID, prefix)
	if idx := strings.IndexByte(rest, '-'); idx > 0 {
		return rest[:idx]
	}
	return ""
}

func ensureStoredMessageIDs(messages []Message) []Message {
	out := append([]Message(nil), messages...)
	for i := range out {
		if strings.TrimSpace(out[i].ID) == "" {
			out[i].ID = domain.NewMessageID()
		}
	}
	return out
}

func compactToolHistory(messages []Message) []Message {
	if len(messages) == 0 {
		return []Message{}
	}

	compacted := make([]Message, 0, len(messages))
	for index := 0; index < len(messages); {
		message := messages[index]
		if message.Role == domain.RoleAssistant && len(message.ToolCalls) > 0 {
			if text := strings.TrimSpace(message.Content); text != "" {
				compacted = append(compacted, Message{ID: message.ID, Role: domain.RoleAssistant, Content: text})
			}

			results := make(map[string]Message, len(message.ToolCalls))
			next := index + 1
			for next < len(messages) && messages[next].Role == domain.RoleTool {
				results[messages[next].ToolCallID] = messages[next]
				next++
			}
			for _, call := range message.ToolCalls {
				result, ok := results[call.ID]
				resultID := result.ID
				if resultID == "" {
					resultID = domain.NewMessageID()
				}
				compacted = append(compacted, Message{
					ID:      resultID,
					Role:    domain.RoleAssistant,
					Content: compactToolResult(call.Name, result, ok),
				})
				delete(results, call.ID)
			}
			for _, result := range results {
				compacted = append(compacted, Message{
					ID:      result.ID,
					Role:    domain.RoleAssistant,
					Content: compactToolResult(result.ToolName, result, true),
				})
			}
			index = next
			continue
		}
		if message.Role == domain.RoleTool {
			compacted = append(compacted, Message{
				ID:      message.ID,
				Role:    domain.RoleAssistant,
				Content: compactToolResult(message.ToolName, message, true),
			})
			index++
			continue
		}
		message.ToolCalls = nil
		message.ToolName = ""
		message.ToolCallID = ""
		compacted = append(compacted, message)
		index++
	}
	return compacted
}

func compactToolResult(toolName string, message Message, found bool) string {
	toolName = strings.TrimSpace(toolName)
	if toolName == "" {
		toolName = "unknown"
	}
	if !found {
		return fmt.Sprintf("Historical tool %s was requested, but its result was not persisted.", toolName)
	}

	var result tool.Result
	if err := json.Unmarshal([]byte(message.Content), &result); err == nil && (result.ToolName != "" || result.CallID != "" || result.Failure != nil) {
		if result.ToolName != "" {
			toolName = strings.TrimSpace(result.ToolName)
		}
		if result.Failure != nil {
			return fmt.Sprintf("Historical tool %s failed [%s]: %s", toolName, result.Failure.Code, result.Failure.Message)
		}
		output := strings.TrimSpace(result.Output)
		if output == "" {
			return fmt.Sprintf("Historical tool %s completed with no text output.", toolName)
		}
		if result.Truncated && result.NextOffset != nil {
			return fmt.Sprintf("Historical tool %s result (truncated, next_offset=%d):\n%s", toolName, *result.NextOffset, output)
		}
		if result.Truncated {
			return fmt.Sprintf("Historical tool %s result (truncated):\n%s", toolName, output)
		}
		return fmt.Sprintf("Historical tool %s result:\n%s", toolName, output)
	}

	content := strings.TrimSpace(message.Content)
	if content == "" {
		return fmt.Sprintf("Historical tool %s completed with no text output.", toolName)
	}
	return fmt.Sprintf("Historical tool %s result:\n%s", toolName, content)
}

func sanitizeMessages(messages []Message) []Message {
	messages = ensureStoredMessageIDs(messages)
	messages = compactToolHistory(messages)
	if len(messages) == 0 {
		return []Message{}
	}
	if len(messages) > maxStoredMessages {
		messages = messages[len(messages)-maxStoredMessages:]
	}
	cleaned := make([]Message, 0, len(messages))
	for _, message := range messages {
		message.Content = truncateStoredContent(message.Content)
		message.Parts = sanitizeParts(message.Parts)
		cleaned = append(cleaned, message)
	}
	return cleaned
}

func sanitizeParts(parts []Part) []Part {
	if len(parts) == 0 {
		return nil
	}
	out := make([]Part, 0, len(parts))
	for _, part := range parts {
		if part.Type == domain.ContentPartText {
			part.Text = truncateStoredContent(part.Text)
		}
		out = append(out, part)
	}
	return out
}

func truncateStoredContent(content string) string {
	if len(content) <= maxStoredContent {
		return content
	}
	content = content[:maxStoredContent]
	for len(content) > 0 && !utf8.ValidString(content) {
		content = content[:len(content)-1]
	}
	return content
}

func normalizeActiveGoal(value string) string {
	value = strings.TrimSpace(value)
	if len(value) <= maxStoredContent {
		return value
	}
	value = value[:maxStoredContent]
	for len(value) > 0 && !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value
}

func validateReasoningSetting(value string) error {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	_, err := domain.ParseReasoningEffort(value)
	return err
}

func validateMessages(messages []Message) error {
	for _, message := range messages {
		parts := toModelParts(message.Parts)
		for index, part := range parts {
			if part.Type != domain.ContentPartImage || strings.TrimSpace(part.Data) != "" {
				continue
			}
			// Metadata-only loads retain the sidecar reference without
			// hydrating base64 payload bytes. Use a valid placeholder payload
			// so the message contract still validates the surrounding fields.
			if blob := strings.TrimSpace(message.Parts[index].Blob); blob != "" {
				parts[index].Data = "AA=="
			}
		}
		if err := (domain.Message{
			ID:         message.ID,
			Role:       message.Role,
			Content:    message.Content,
			Parts:      parts,
			ToolName:   message.ToolName,
			ToolCallID: message.ToolCallID,
			ToolCalls:  toModelToolCalls(message.ToolCalls),
		}).Validate(); err != nil {
			return err
		}
	}
	return nil
}

func toModelToolCalls(calls []ToolCall) []domain.ToolCall {
	if len(calls) == 0 {
		return nil
	}
	converted := make([]domain.ToolCall, 0, len(calls))
	for _, call := range calls {
		converted = append(converted, domain.ToolCall{
			ID:        call.ID,
			Name:      call.Name,
			Arguments: []byte(`{}`),
		})
	}
	return converted
}

func fromModelToolCalls(calls []domain.ToolCall) []ToolCall {
	if len(calls) == 0 {
		return nil
	}
	redacted := make([]ToolCall, 0, len(calls))
	for _, call := range calls {
		redacted = append(redacted, ToolCall{ID: call.ID, Name: strings.TrimSpace(call.Name)})
	}
	return redacted
}

func validateSessionID(sessionID string) error {
	if strings.TrimSpace(sessionID) == "" || sessionID == "." || sessionID == ".." {
		return fmt.Errorf("%w: %q", ErrInvalidSessionID, sessionID)
	}
	if filepath.Base(sessionID) != sessionID {
		return fmt.Errorf("%w: path separators are not allowed", ErrInvalidSessionID)
	}
	for _, character := range sessionID {
		allowed := character == '-' || character == '_' || character == '.' ||
			character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' ||
			character >= '0' && character <= '9'
		if !allowed {
			return fmt.Errorf("%w: unsupported character %q", ErrInvalidSessionID, character)
		}
	}
	return nil
}
