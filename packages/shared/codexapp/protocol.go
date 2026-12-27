package codexapp

import (
	"fmt"
	"strings"
)

const (
	ModeAsk           = "ask"
	ModePlan          = "plan"
	ModeAlwaysApprove = "always-approve"
)

// PromptBlock represents one text or inline-image prompt block.
type PromptBlock struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

// FileChange represents one file patch entry in Codex fileChange notifications.
type FileChange struct {
	Path string `json:"path"`
	Diff string `json:"diff"`
}

// NormalizeMode maps arbitrary mode strings onto Codex bridge mode tokens.
func NormalizeMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ModePlan:
		return ModePlan
	case ModeAlwaysApprove:
		return ModeAlwaysApprove
	default:
		return ModeAsk
	}
}

// PolicyForMode returns Codex approvalPolicy, thread sandbox mode, and turn
// sandboxPolicy for the given Protonman permission mode. Default is fail-closed
// (`on-request` + `workspaceWrite`).
func PolicyForMode(mode string) (approvalPolicy string, sandboxMode string, sandboxPolicy map[string]any) {
	switch NormalizeMode(mode) {
	case ModePlan:
		return "on-request", "read-only", map[string]any{"type": "readOnly"}
	case ModeAlwaysApprove:
		return "never", "workspace-write", map[string]any{"type": "workspaceWrite"}
	default:
		return "on-request", "workspace-write", map[string]any{"type": "workspaceWrite"}
	}
}

// ParseVersion extracts the clean semver portion from Codex's InitializeResponse.userAgent.
func ParseVersion(userAgent string) string {
	ua := strings.TrimSpace(userAgent)
	if ua == "" {
		return ""
	}
	if first, _, ok := strings.Cut(ua, " "); ok {
		ua = strings.TrimSpace(first)
	}
	if _, ver, ok := strings.Cut(ua, "/"); ok && strings.TrimSpace(ver) != "" {
		return strings.TrimSpace(ver)
	}
	return ua
}

// BuildUserInput converts text/image prompt blocks into Codex v2 UserInput entries.
func BuildUserInput(blocks []PromptBlock) []map[string]any {
	input := make([]map[string]any, 0, len(blocks))
	for _, block := range blocks {
		switch strings.ToLower(strings.TrimSpace(block.Type)) {
		case "text":
			if block.Text != "" {
				input = append(input, map[string]any{"type": "text", "text": block.Text})
			}
		case "image":
			if block.Data != "" {
				mime := strings.TrimSpace(block.MimeType)
				if mime == "" {
					mime = "image/png"
				}
				input = append(input, map[string]any{
					"type": "image",
					"url":  "data:" + mime + ";base64," + block.Data,
				})
			}
		}
	}
	return input
}

// FormatChanges normalizes Codex fileChange entries into a display title,
// location list, and unified diff text with --- a/ +++ b/ headers when omitted.
func FormatChanges(changes []FileChange) (title string, locations []map[string]string, diffText string) {
	title = "Edit files"
	var diffParts []string
	for _, ch := range changes {
		path := strings.TrimSpace(ch.Path)
		if path != "" {
			locations = append(locations, map[string]string{"path": path})
		}
		d := strings.TrimSpace(ch.Diff)
		if d == "" {
			continue
		}
		if path != "" && !strings.HasPrefix(d, "diff --git ") && !strings.HasPrefix(d, "--- ") {
			d = "--- a/" + path + "\n+++ b/" + path + "\n" + d
		}
		diffParts = append(diffParts, d)
	}
	if len(locations) == 1 {
		title = "edit " + locations[0]["path"]
	} else if len(locations) > 1 {
		title = fmt.Sprintf("edit %d files", len(locations))
	}
	if len(diffParts) > 0 {
		diffText = strings.Join(diffParts, "\n")
	}
	return title, locations, diffText
}

// CompactTitle collapses whitespace and bounds display titles to 72 runes.
func CompactTitle(raw string) string {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return ""
	}
	joined := strings.Join(fields, " ")
	runes := []rune(joined)
	if len(runes) > 72 {
		return string(runes[:71]) + "…"
	}
	return joined
}

// ExtractTextArray joins string or {"text": ...} elements from Codex items.
func ExtractTextArray(items []any) string {
	var parts []string
	for _, el := range items {
		switch v := el.(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				parts = append(parts, v)
			}
		case map[string]any:
			if t, ok := v["text"].(string); ok && strings.TrimSpace(t) != "" {
				parts = append(parts, t)
			}
		}
	}
	return strings.Join(parts, "\n")
}

// TruncateUTF8 caps s to maxBytes with a truncation marker.
func TruncateUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	return s[:maxBytes] + "\n… truncated"
}
