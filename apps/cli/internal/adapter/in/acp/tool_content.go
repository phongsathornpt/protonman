package acp

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

func absoluteToolPath(cwd, path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if !filepath.IsAbs(path) && cwd != "" {
		path = filepath.Join(cwd, path)
	}
	return filepath.Clean(path)
}

func stringArgument(object map[string]json.RawMessage, keys ...string) string {
	for _, key := range keys {
		raw, ok := object[key]
		if !ok {
			continue
		}
		var value string
		if json.Unmarshal(raw, &value) == nil && strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func singleLineArgument(object map[string]json.RawMessage, key string) string {
	raw, ok := object[key]
	if !ok {
		return ""
	}
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return value
}

func diffContentForCall(call *tool.Call, result tool.Result, cwd string) []map[string]any {
	if call == nil || call.Name != tool.NameEdit {
		return nil
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(call.Arguments, &object); err != nil {
		return nil
	}
	action := strings.ToLower(strings.TrimSpace(stringArgument(object, "action")))
	path := absoluteToolPath(cwd, stringArgument(object, "filePath", "path"))
	switch action {
	case "write":
		if path == "" {
			return nil
		}
		return []map[string]any{{
			"type":    "diff",
			"path":    path,
			"newText": stringArgument(object, "content"),
		}}
	case "replace":
		if path == "" {
			return nil
		}
		return []map[string]any{{
			"type":    "diff",
			"path":    path,
			"oldText": stringArgument(object, "oldString"),
			"newText": stringArgument(object, "newString"),
		}}
	case "patch":
		if path != "" {
			result.AffectedPaths = append([]string{path}, result.AffectedPaths...)
		}
		var diffs []map[string]any
		seen := make(map[string]struct{})
		for _, affected := range result.AffectedPaths {
			absolute := absoluteToolPath(cwd, affected)
			if absolute == "" {
				continue
			}
			if _, exists := seen[absolute]; exists {
				continue
			}
			seen[absolute] = struct{}{}
			const maxDiffFileBytes = 2 << 20
			linfo, err := os.Lstat(absolute)
			if err != nil || linfo.Mode()&os.ModeSymlink != 0 || !linfo.Mode().IsRegular() || linfo.Size() > maxDiffFileBytes {
				continue
			}
			f, err := os.Open(absolute)
			if err != nil {
				continue
			}
			finfo, statErr := f.Stat()
			if statErr != nil || !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
				_ = f.Close()
				continue
			}
			content, readErr := io.ReadAll(io.LimitReader(f, maxDiffFileBytes+1))
			_ = f.Close()
			if readErr != nil || len(content) > maxDiffFileBytes {
				continue
			}
			diffs = append(diffs, map[string]any{
				"type":    "diff",
				"path":    absolute,
				"newText": string(content),
			})
		}
		return diffs
	default:
		return nil
	}
}

func structuredString(raw json.RawMessage, keys ...string) string {
	if len(raw) == 0 || !json.Valid(raw) {
		return ""
	}
	var object map[string]any
	if json.Unmarshal(raw, &object) != nil {
		return ""
	}
	for _, key := range keys {
		if value, ok := object[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	if agentObj, ok := object["agent"].(map[string]any); ok {
		if id, ok := agentObj["id"].(string); ok && strings.TrimSpace(id) != "" {
			return strings.TrimSpace(id)
		}
	}
	return ""
}

func toolCallContentForResult(call *tool.Call, result tool.Result, cwd string, supportsSubagents bool) []map[string]any {
	text := result.Output
	if text == "" && result.Failure != nil {
		text = result.Failure.Message
	}
	content := []map[string]any{{
		"type":    "content",
		"content": map[string]any{"type": string(BlockTypeText), "text": text},
	}}
	content = append(content, diffContentForCall(call, result, cwd)...)

	if terminalID := structuredString(result.StructuredOutput, "terminalId", "terminal_id"); terminalID != "" {
		content = append(content, map[string]any{"type": "terminal", "terminalId": terminalID})
	}

	if supportsSubagents && call != nil && call.Name == tool.NameSubagent {
		agentID := structuredString(result.StructuredOutput, "agentId", "agent_id")
		if agentID == "" {
			var args map[string]json.RawMessage
			if json.Unmarshal(call.Arguments, &args) == nil {
				agentID = stringArgument(args, "agentId", "agent_id")
			}
		}
		if agentID != "" {
			content = append(content, map[string]any{"type": "session", "sessionId": agentID})
		}
	}
	return content
}

func rawOutputForResult(result tool.Result) any {
	if len(result.StructuredOutput) > 0 && json.Valid(result.StructuredOutput) {
		return json.RawMessage(append([]byte(nil), result.StructuredOutput...))
	}
	if result.Output != "" {
		return map[string]any{"output": result.Output}
	}
	return nil
}

func rawInputForCall(call tool.Call) any {
	if len(call.Arguments) > 0 && json.Valid(call.Arguments) {
		return json.RawMessage(append([]byte(nil), call.Arguments...))
	}
	return nil
}
