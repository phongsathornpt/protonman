package acp

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

// ToolKindForName returns the ACP ToolKind for a Protonman tool name.
func ToolKindForName(name string) ToolKind {
	return ToolKindForCall(tool.Call{Name: name, Arguments: json.RawMessage(`{}`)})
}

// ToolKindForCall classifies canonical capability actions without depending on legacy tool names.
func ToolKindForCall(call tool.Call) ToolKind {
	args := call.ArgumentsMap()
	if call.Name == "web" {
		if strings.EqualFold(tool.ExtractString(args, "action"), "search") {
			return ToolKindSearch
		}
		return ToolKindFetch
	}
	if call.Name == "todo" {
		if strings.EqualFold(tool.ExtractString(args, "action"), "get") {
			return ToolKindRead
		}
		return ToolKindEdit
	}
	switch tool.KindForName(call.Name) {
	case tool.KindRead:
		return ToolKindRead
	case tool.KindEdit:
		return ToolKindEdit
	case tool.KindGrep:
		return ToolKindSearch
	case tool.KindBash, tool.KindAgent, tool.KindGit:
		return ToolKindExecute
	case tool.KindWeb:
		return ToolKindFetch
	case tool.KindTask:
		return ToolKindEdit
	default:
		return ToolKindOther
	}
}

// TitleForToolCall produces a human-readable title describing what the tool is doing.
func TitleForToolCall(call tool.Call) string {
	return call.Title()
}

// LocationsForToolCall returns paths affected by a tool call without a base
// directory. Callers serving an ACP session should use
// LocationsForToolCallInDir so relative workspace paths are emitted as
// absolute paths as required by the protocol.
func LocationsForToolCall(call tool.Call) []ToolCallLocation {
	return locationsForToolCall(call, "")
}

// LocationsForToolCallInDir resolves relative affected paths against cwd.
func LocationsForToolCallInDir(call tool.Call, cwd string) []ToolCallLocation {
	return locationsForToolCall(call, cwd)
}

func locationsForToolCall(call tool.Call, cwd string) []ToolCallLocation {
	paths := call.AffectedPaths()
	if len(paths) == 0 {
		return nil
	}
	locs := make([]ToolCallLocation, 0, len(paths))
	for _, p := range paths {
		path := strings.TrimSpace(p)
		if path == "" {
			continue
		}
		if cwd != "" && !filepath.IsAbs(path) {
			path = filepath.Join(cwd, path)
		}
		path = filepath.Clean(path)
		locs = append(locs, ToolCallLocation{Path: path})
	}
	if len(locs) == 0 {
		return nil
	}
	return locs
}

// validatePromptBlocks rejects empty prompts, unsupported content-block types,
// and blocks missing their schema-required payload instead of silently
// dropping them (which previously turned malformed prompts into empty model
// turns).
func validatePromptBlocks(blocks []ContentBlock) error {
	if len(blocks) == 0 {
		return invalidParamsf("prompt must contain at least one content block")
	}
	for i, block := range blocks {
		switch block.Type {
		case BlockTypeText:
			if block.Text == "" {
				return invalidParamsf("prompt[%d]: text is required", i)
			}
		case BlockTypeImage:
			if block.Data == "" {
				return invalidParamsf("prompt[%d]: image data is required", i)
			}
			if strings.TrimSpace(block.MIMEType) == "" {
				return invalidParamsf("prompt[%d]: image mimeType is required", i)
			}
		case BlockTypeResource:
			if block.Resource == nil || strings.TrimSpace(block.Resource.URI) == "" {
				return invalidParamsf("prompt[%d]: resource.uri is required", i)
			}
			if block.Resource.Text == "" && strings.TrimSpace(block.Resource.Blob) == "" {
				return invalidParamsf("prompt[%d]: resource must include text or blob", i)
			}
		case BlockTypeResourceLink:
			if strings.TrimSpace(block.URI) == "" || strings.TrimSpace(block.Name) == "" {
				return invalidParamsf("prompt[%d]: resource_link name and uri are required", i)
			}
		case BlockTypeAudio:
			return invalidParamsf("prompt[%d]: audio content is not supported", i)
		default:
			return invalidParamsf("prompt[%d]: unsupported content block type %q", i, block.Type)
		}
	}
	return nil
}

// ContentBlocksToModelMessage converts ACP prompt content blocks into a domain.Message.
func ContentBlocksToModelMessage(blocks []ContentBlock) domain.Message {
	msg := domain.Message{
		ID:   domain.NewMessageID(),
		Role: domain.RoleUser,
	}

	var textParts []string
	var parts []domain.ContentPart
	hasMultiModal := false

	for _, block := range blocks {
		switch block.Type {
		case BlockTypeText:
			if block.Text != "" {
				textParts = append(textParts, block.Text)
				parts = append(parts, domain.ContentPart{
					Type: domain.ContentPartText,
					Text: block.Text,
				})
			}
		case BlockTypeImage:
			hasMultiModal = true
			mime := block.MIMEType
			if mime == "" {
				mime = "image/png"
			}
			parts = append(parts, domain.ContentPart{
				Type:     domain.ContentPartImage,
				MIMEType: mime,
				Data:     block.Data,
			})
			textParts = append(textParts, fmt.Sprintf("[Attached Image: %s]", mime))
		case BlockTypeResource:
			if block.Resource == nil {
				continue
			}
			if block.Resource.Text != "" {
				resText := fmt.Sprintf("--- Context from %s ---\n%s\n--- End Context ---", block.Resource.URI, block.Resource.Text)
				textParts = append(textParts, resText)
				parts = append(parts, domain.ContentPart{
					Type: domain.ContentPartText,
					Text: resText,
				})
				continue
			}
			blob := strings.TrimSpace(block.Resource.Blob)
			if blob == "" {
				continue
			}
			mime := strings.ToLower(strings.TrimSpace(block.Resource.MIMEType))
			if strings.HasPrefix(mime, "image/") {
				hasMultiModal = true
				parts = append(parts, domain.ContentPart{
					Type:     domain.ContentPartImage,
					MIMEType: block.Resource.MIMEType,
					Data:     blob,
				})
				textParts = append(textParts, fmt.Sprintf("[Attached Resource Image: %s (%s)]", block.Resource.URI, block.Resource.MIMEType))
				continue
			}
			if decoded, err := base64.StdEncoding.DecodeString(blob); err == nil && utf8.Valid(decoded) &&
				(mime == "" || strings.HasPrefix(mime, "text/") || strings.Contains(mime, "json") || strings.Contains(mime, "xml")) {
				resText := fmt.Sprintf("--- Context from %s ---\n%s\n--- End Context ---", block.Resource.URI, string(decoded))
				textParts = append(textParts, resText)
				parts = append(parts, domain.ContentPart{Type: domain.ContentPartText, Text: resText})
				continue
			}
			placeholder := fmt.Sprintf("[Embedded Resource: %s (%s)]", block.Resource.URI, block.Resource.MIMEType)
			textParts = append(textParts, placeholder)
			parts = append(parts, domain.ContentPart{Type: domain.ContentPartText, Text: placeholder})
		case BlockTypeResourceLink:
			refText := fmt.Sprintf("[Reference to %s: %s]", block.Name, block.URI)
			textParts = append(textParts, refText)
			parts = append(parts, domain.ContentPart{
				Type: domain.ContentPartText,
				Text: refText,
			})
		}
	}

	msg.Content = strings.Join(textParts, "\n\n")
	if hasMultiModal {
		msg.Parts = parts
	}
	return msg
}

// DefaultAvailableCommands returns slash commands advertised to Zed.
func DefaultAvailableCommands() []AvailableCommand {
	return []AvailableCommand{
		{Name: "skills", Description: "List discovered Agent Skills"},
		{Name: "skill", Description: "Inspect or activate an Agent Skill", Input: &AvailableCommandInput{Hint: "skill-name"}},
		{Name: "mode", Description: "Switch permission mode", Input: &AvailableCommandInput{Hint: "ask | plan | always-approve"}},
		{Name: "ask", Description: "Switch to interactive permission mode"},
		{Name: "plan", Description: "Switch to read-only plan mode"},
		{Name: "always-approve", Description: "Switch to autonomous approval mode"},
		{Name: "new", Description: "Reset context and start a fresh session"},
		{Name: "model", Description: "Switch or view active model", Input: &AvailableCommandInput{Hint: "model-name"}},
		{Name: "reasoning", Description: "Show or set session reasoning effort", Input: &AvailableCommandInput{Hint: "auto | none | minimal | low | medium | high | xhigh | max"}},
	}
}

// DefaultSessionModes returns the standard modes available in Protonman.
func DefaultSessionModes(current string) *SessionModeState {
	if current == "" {
		current = "ask"
	} else if current == "deny" {
		current = "plan"
	}
	return &SessionModeState{
		CurrentModeID: current,
		AvailableModes: []SessionMode{
			{
				ID:          "ask",
				Name:        "Ask",
				Description: "Interactive permission requests before tool execution (default)",
			},
			{
				ID:          "plan",
				Name:        "Plan",
				Description: "Read-only inspection mode. Mutating file tools and commands are blocked",
			},
			{
				ID:          "always-approve",
				Name:        "Always Approve",
				Description: "Autonomous execution without confirmation prompts",
			},
		},
	}
}
