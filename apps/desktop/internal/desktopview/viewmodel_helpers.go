//go:build desktop_mygo

package desktopview

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func FindAttachmentInSnapshot(snap controller.Snapshot, id string) (desktopstate.AttachmentState, bool) {
	id = strings.TrimSpace(id)
	if id == "" || strings.ContainsAny(id, "/\\") || strings.Contains(id, "..") {
		return desktopstate.AttachmentState{}, false
	}
	for _, sess := range snap.State.Sessions {
		for _, item := range sess.Timeline {
			for _, att := range item.Attachments {
				if att.ID == id {
					return att, true
				}
			}
		}
	}
	return desktopstate.AttachmentState{}, false
}

func FirstLinePreview(s string, maxRunes int) string {
	for len(s) > 0 {
		line, rest, ok := strings.Cut(s, "\n")
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			r := []rune(trimmed)
			if len(r) > maxRunes {
				return string(r[:maxRunes]) + "…"
			}
			return trimmed
		}
		if !ok {
			break
		}
		s = rest
	}
	return ""
}

func CountDiffLines(text string) (add, del int) {
	for len(text) > 0 {
		line, rest, ok := strings.Cut(text, "\n")
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++ ") {
			add++
		} else if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "--- ") {
			del++
		}
		if !ok {
			break
		}
		text = rest
	}
	return add, del
}

// extractThinking extracts <think>...</think> blocks (or an unclosed
// <think>... while streaming) outside fenced/inline code spans so inner
// reasoning never leaks into rendered prose. Zero extra allocations when no
// <think> tag is present.
func ExtractThinking(text string, streaming bool) (thinking, rest string, active bool) {
	if !strings.Contains(text, "<think>") {
		return "", text, false
	}
	var thinks []string
	var body strings.Builder
	body.Grow(len(text))
	i := 0
	n := len(text)
	inFence := false
	fenceChar := byte(0)
	fenceLen := 0
	atLineStart := true
	inInline := false
	inlineLen := 0
	hasUnclosed := false

	for i < n {
		// Track fenced code blocks at line start so literal <think> inside code is preserved.
		if !inInline && atLineStart {
			j := i
			indent := 0
			for j < n && text[j] == ' ' && indent < 3 {
				j++
				indent++
			}
			if j < n && (text[j] == '`' || text[j] == '~') {
				fc := text[j]
				k := j
				for k < n && text[k] == fc {
					k++
				}
				flen := k - j
				if !inFence && flen >= 3 {
					inFence = true
					fenceChar = fc
					fenceLen = flen
				} else if inFence && fc == fenceChar && flen >= fenceLen {
					m := k
					for m < n && (text[m] == ' ' || text[m] == '\t') {
						m++
					}
					if m == n || text[m] == '\n' || text[m] == '\r' {
						inFence = false
						fenceChar = 0
						fenceLen = 0
					}
				}
				end := strings.IndexByte(text[i:], '\n')
				if end < 0 {
					body.WriteString(text[i:])
					i = n
				} else {
					body.WriteString(text[i : i+end+1])
					i += end + 1
				}
				atLineStart = true
				continue
			}
		}
		if inFence {
			end := strings.IndexByte(text[i:], '\n')
			if end < 0 {
				body.WriteString(text[i:])
				i = n
			} else {
				body.WriteString(text[i : i+end+1])
				i += end + 1
			}
			atLineStart = true
			continue
		}
		// Track inline backtick code spans.
		if text[i] == '`' {
			k := i
			for k < n && text[k] == '`' {
				k++
			}
			tlen := k - i
			if !inInline {
				inInline = true
				inlineLen = tlen
			} else if tlen == inlineLen {
				inInline = false
				inlineLen = 0
			}
			body.WriteString(text[i:k])
			i = k
			atLineStart = false
			continue
		}
		if !inInline && strings.HasPrefix(text[i:], "<think>") {
			afterOpen := text[i+len("<think>"):]
			if end := strings.Index(afterOpen, "</think>"); end >= 0 {
				if t := strings.TrimSpace(afterOpen[:end]); t != "" {
					thinks = append(thinks, t)
				}
				i += len("<think>") + end + len("</think>")
				for i < n && (text[i] == '\r' || text[i] == '\n') {
					i++
				}
				atLineStart = i == 0 || text[i-1] == '\n'
				continue
			}
			if t := strings.TrimSpace(afterOpen); t != "" {
				thinks = append(thinks, t)
			}
			hasUnclosed = true
			break
		}
		ch := text[i]
		body.WriteByte(ch)
		atLineStart = ch == '\n'
		i++
	}
	if len(thinks) == 0 && !hasUnclosed {
		return "", text, false
	}
	return strings.Join(thinks, "\n\n"), strings.TrimLeft(body.String(), "\r\n"), hasUnclosed && streaming
}

func formatDurationSpan(start, end time.Time) string {
	if start.IsZero() || end.IsZero() || end.Before(start) {
		return ""
	}
	d := end.Sub(start)
	sec := int(d.Round(time.Second).Seconds())
	if sec < 60 {
		return fmt.Sprintf("%ds", max(1, sec))
	}
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

func ClassifyToolDetail(title, acpKind string) (verb, server, target, icon string, tier int) {
	trimmed := strings.TrimSpace(title)
	lowerFull := strings.ToLower(trimmed)
	// Match multi-word canonical runtime titles emitted by apps/cli/internal/core/tool/metadata.go first.
	switch {
	case strings.HasPrefix(lowerFull, "search web:"):
		return "Web", "", strings.TrimSpace(trimmed[len("search web:"):]), "i-globe", 4
	case lowerFull == "search web":
		return "Web", "", "search", "i-globe", 4
	case strings.HasPrefix(lowerFull, "activate skill "):
		return "Skill", "", strings.TrimSpace(trimmed[len("activate skill "):]), "i-spark", 1
	case lowerFull == "activate skill":
		return "Skill", "", "", "i-spark", 1
	case strings.HasPrefix(lowerFull, "update tasks"):
		return "Tasks", "", strings.TrimSpace(trimmed[len("update tasks"):]), "i-checks", 2
	case lowerFull == "check task list":
		return "Tasks", "", "check list", "i-checks", 2
	case strings.HasPrefix(lowerFull, "find files "):
		return "Find", "", strings.TrimSpace(trimmed[len("find files "):]), "i-search", 1
	case lowerFull == "find files":
		return "Find", "", "*", "i-search", 1
	case strings.HasPrefix(lowerFull, "apply patch"):
		return "Patch", "", strings.TrimSpace(trimmed[len("apply patch"):]), "i-diff", 2
	case strings.HasPrefix(lowerFull, "restore checkpoint"):
		return "Restore", "", strings.TrimSpace(trimmed[len("restore checkpoint"):]), "i-history", 2
	case strings.HasPrefix(lowerFull, "check git status"):
		return "Git", "", "status", "i-git", 3
	case strings.HasPrefix(lowerFull, "git status"):
		return "Git", "", strings.TrimSpace(trimmed[len("git "):]), "i-git", 3
	case strings.HasPrefix(lowerFull, "run shell command"):
		return "Ran", "", "shell command", "i-terminal", 3
	case strings.HasPrefix(lowerFull, "run:"):
		return "Ran", "", strings.TrimSpace(trimmed[len("run:"):]), "i-terminal", 3
	case strings.HasPrefix(lowerFull, "delegate "):
		return "Subagent", "", strings.TrimSpace(trimmed[len("delegate "):]), "i-cpu", 4
	case strings.HasPrefix(lowerFull, "delegate:"):
		return "Subagent", "", strings.TrimSpace(trimmed[len("delegate:"):]), "i-cpu", 4
	case lowerFull == "wait for agent activity" || lowerFull == "wait for background work":
		return "Waited", "", strings.TrimSpace(trimmed[len("wait for "):]), "i-clock", 4
	case strings.HasPrefix(lowerFull, "get agent status"):
		return "Subagent", "", strings.TrimSpace(trimmed[len("get "):]), "i-cpu", 4
	case lowerFull == "list subagents":
		return "Subagent", "", "list", "i-cpu", 4
	case strings.HasPrefix(lowerFull, "cancel agent"):
		return "Cancelled", "", strings.TrimSpace(trimmed[len("cancel "):]), "i-x-circle", 4
	case lowerFull == "cancel background work":
		return "Cancelled", "", "background work", "i-x-circle", 4
	case strings.HasPrefix(lowerFull, "resume agent"):
		return "Subagent", "", trimmed, "i-cpu", 4
	case strings.HasPrefix(lowerFull, "message agent"):
		return "Subagent", "", trimmed, "i-cpu", 4
	case strings.HasPrefix(lowerFull, "ask:"):
		return "Asked", "", strings.TrimSpace(trimmed[len("ask:"):]), "i-help", 4
	case lowerFull == "ask user question":
		return "Asked", "", "question", "i-help", 4
	}
	head, tail, _ := strings.Cut(trimmed, " ")
	headClean := strings.TrimSuffix(head, ":")
	lower := strings.ToLower(headClean)
	if model.IsMCPToolName(lower) {
		name := headClean
		for _, pfx := range []string{"mcp.", "mcp__", "mcp:"} {
			if strings.HasPrefix(lower, pfx) {
				name = headClean[len(pfx):]
				break
			}
		}
		srv, toolName := splitMCPServerTool(name)
		targetText := toolName
		if tailTrim := strings.TrimSpace(tail); tailTrim != "" {
			targetText = strings.TrimSpace(toolName + " " + tailTrim)
		}
		return "MCP", srv, targetText, "i-plug", 4
	}
	switch lower {
	case "read", "cat":
		return "Read", "", strings.TrimSpace(tail), "i-file", 1
	case "ls", "list":
		return "List", "", strings.TrimSpace(tail), "i-folder", 1
	case "edit", "edited", "replace":
		return "Edited", "", strings.TrimSpace(tail), "i-diff", 2
	case "write":
		return "Write", "", strings.TrimSpace(tail), "i-file", 2
	case "patch":
		return "Patch", "", strings.TrimSpace(tail), "i-diff", 2
	case "restore":
		return "Restore", "", strings.TrimSpace(tail), "i-history", 2
	case "bash", "run", "ran", "shell", "exec":
		return "Ran", "", strings.TrimSpace(tail), "i-terminal", 3
	case "git":
		return "Git", "", strings.TrimSpace(tail), "i-git", 3
	case "grep", "find", "search", "searched":
		return "Search", "", strings.TrimSpace(tail), "i-search", 1
	case "math", "calculate", "calc":
		return "Calculate", "", strings.TrimSpace(tail), "i-calc", 1
	case "web", "fetch", "webfetch", "web_search":
		return "Web", "", strings.TrimSpace(tail), "i-globe", 4
	case "skill", "skills":
		return "Skill", "", strings.TrimSpace(tail), "i-spark", 1
	case "todo", "todos", "tasks":
		return "Tasks", "", strings.TrimSpace(tail), "i-checks", 2
	case "subagent":
		return "Subagent", "", strings.TrimSpace(tail), "i-cpu", 4
	case "wait":
		return "Waited", "", strings.TrimSpace(tail), "i-clock", 4
	case "cancel":
		return "Cancelled", "", strings.TrimSpace(tail), "i-x-circle", 4
	}
	// Fallback to ACP ToolKind for third-party agents (Claude Code, Codex, Antigravity).
	switch strings.ToLower(strings.TrimSpace(acpKind)) {
	case "read":
		return "Read", "", trimmed, "i-file", 1
	case "edit":
		return "Edited", "", trimmed, "i-diff", 2
	case "search":
		return "Search", "", trimmed, "i-search", 1
	case "execute":
		return "Ran", "", trimmed, "i-terminal", 3
	case "fetch":
		return "Web", "", trimmed, "i-globe", 4
	default:
		return headClean, "", strings.TrimSpace(tail), "i-terminal", 3
	}
}

func splitMCPServerTool(name string) (server, toolName string) {
	for _, sep := range []string{".", "__", ":"} {
		if srv, rest, ok := strings.Cut(name, sep); ok && srv != "" && rest != "" {
			return srv, rest
		}
	}
	return "", name
}

func parseToolJSONMap(raw string) map[string]any {
	raw = strings.TrimSpace(raw)
	if len(raw) < 2 || raw[0] != '{' {
		return nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil {
		return nil
	}
	return m
}

func extractTodoItemsFromAny(items []any) []model.TodoItemView {
	if len(items) == 0 {
		return nil
	}
	out := make([]model.TodoItemView, 0, len(items))
	for i, raw := range items {
		obj, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		text, _ := obj["text"].(string)
		if text == "" {
			text, _ = obj["content"].(string)
		}
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		id, _ := obj["id"].(string)
		if id == "" {
			id = fmt.Sprintf("td-%d", i+1)
		}
		status, _ := obj["status"].(string)
		out = append(out, model.TodoItemView{ID: id, Text: text, Status: normalizeTodoStatus(status)})
	}
	return out
}

func normalizeTodoStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "completed", "done":
		return "completed"
	case "in_progress", "doing", "active", "running":
		return "in_progress"
	default:
		return "pending"
	}
}

func populateInspectorTodos(inspector *model.InspectorView, items []desktopstate.TodoItemState) {
	if len(items) == 0 {
		return
	}
	views := make([]model.TodoItemView, 0, len(items))
	done := 0
	for i, td := range items {
		text := strings.TrimSpace(td.Text)
		if text == "" {
			continue
		}
		st := normalizeTodoStatus(td.Status)
		if st == "completed" {
			done++
		}
		id := td.ID
		if id == "" {
			id = fmt.Sprintf("todo-%d", i+1)
		}
		views = append(views, model.TodoItemView{ID: id, Text: text, Status: st})
	}
	inspector.TodoItems = views
	inspector.TodoCount = len(views)
	inspector.TodoDone = done
}

func parsePlanChecklist(text string) []model.TodoItemView {
	var out []model.TodoItemView
	lines := strings.Split(text, "\n")
	for i, ln := range lines {
		t := strings.TrimSpace(ln)
		switch {
		case strings.HasPrefix(t, "- "), strings.HasPrefix(t, "* "), strings.HasPrefix(t, "• "):
			t = strings.TrimSpace(t[len(t[:strings.IndexByte(t, ' ')+1]):])
		}
		var status, label string
		switch {
		case strings.HasPrefix(t, "[x] "), strings.HasPrefix(t, "[X] "):
			status, label = "completed", strings.TrimSpace(t[4:])
		case strings.HasPrefix(t, "[~] "):
			status, label = "in_progress", strings.TrimSpace(t[4:])
		case strings.HasPrefix(t, "[ ] "):
			status, label = "pending", strings.TrimSpace(t[4:])
		default:
			continue
		}
		if label != "" {
			out = append(out, model.TodoItemView{ID: fmt.Sprintf("plan-%d", i+1), Text: label, Status: status})
		}
	}
	return out
}

func extractDiffBasename(diffText, fallback string) string {
	for _, ln := range strings.Split(diffText, "\n") {
		if strings.HasPrefix(ln, "+++ b/") {
			p := strings.TrimSpace(strings.TrimPrefix(ln, "+++ b/"))
			if p != "" && p != "/dev/null" {
				return filepath.Base(p)
			}
		}
	}
	if fallback != "" {
		return filepath.Base(fallback)
	}
	return "diff"
}

// CleanToolTarget strips redundant verb prefixes (e.g. "File " on Read) and
// shortens workspace-local absolute paths (including missing-slash macOS paths
// like "Users/gg/...") to clean workspace-relative paths.
func CleanToolTarget(verb, target, workspace string) string {
	tgt := strings.TrimSpace(target)
	switch verb {
	case "Read", "Edited", "Write", "Patch", "List":
		if strings.HasPrefix(strings.ToLower(tgt), "file ") {
			tgt = strings.TrimSpace(tgt[5:])
		}
	}
	ws := filepath.ToSlash(strings.TrimSuffix(filepath.Clean(strings.TrimSpace(workspace)), "/"))
	if ws != "" && ws != "." && ws != "/" {
		tgtSlash := filepath.ToSlash(tgt)
		wsNoLead := strings.TrimPrefix(ws, "/")
		tgtNoLead := strings.TrimPrefix(tgtSlash, "/")
		if strings.HasPrefix(tgtSlash, ws+"/") {
			tgt = strings.TrimPrefix(tgtSlash, ws+"/")
		} else if wsNoLead != "" && strings.HasPrefix(tgtNoLead, wsNoLead+"/") {
			tgt = strings.TrimPrefix(tgtNoLead, wsNoLead+"/")
		}
	}
	return tgt
}

func buildToolStepView(it desktopstate.TimelineItem, idx int, workspace string, collectInspector bool, inspector *model.InspectorView, recentTools *[]model.ToolSummary, hooks RenderHooks) model.ToolStepView {
	verb, server, target, icon, tier := ClassifyToolDetail(it.Title, it.ToolKind)
	if target == "" && server == "" {
		if len(it.Locations) > 0 {
			target = it.Locations[0]
		} else {
			target = it.Title
		}
	}
	target = CleanToolTarget(verb, target, workspace)
	badge := ""
	badgeTone := ""
	switch verb {
	case "MCP":
		badge = "MCP"
		badgeTone = "mcp"
	case "Skill":
		badge = "skill"
		badgeTone = "mcp"
	case "Web":
		if strings.Contains(strings.ToLower(it.Title), "search") {
			badge = "search"
			badgeTone = "info"
		} else {
			badge = "web"
			badgeTone = "info"
		}
	}
	id := it.ID
	if id == "" {
		id = fmt.Sprintf("tool-%d", idx)
	}
	step := model.ToolStepView{
		ID:        id,
		Title:     it.Title,
		Verb:      verb,
		Server:    server,
		Target:    target,
		Icon:      icon,
		Tier:      tier,
		Status:    it.Status,
		Duration:  formatDurationSpan(it.StartedAt, it.FinishedAt),
		Badge:     badge,
		BadgeTone: badgeTone,
		RawInput:  it.RawInput,
		Text:      it.Text,
	}
	if inMap := parseToolJSONMap(it.RawInput); inMap != nil {
		if verb == "Ran" {
			if cmd, _ := inMap["command"].(string); strings.TrimSpace(cmd) != "" {
				step.Command = strings.TrimSpace(cmd)
			} else if cmd, _ := inMap["cmd"].(string); strings.TrimSpace(cmd) != "" {
				step.Command = strings.TrimSpace(cmd)
			}
		}
		if verb == "Read" && step.Meta == "" {
			if sl, ok := inMap["startLine"].(float64); ok {
				if el, ok2 := inMap["endLine"].(float64); ok2 {
					step.Meta = fmt.Sprintf("L%d–%d", int(sl), int(el))
				}
			}
		}
	}
	if verb == "Ran" && step.Command == "" {
		if trimmed := strings.TrimSpace(step.Target); trimmed != "" && trimmed != "shell command" {
			step.Command = trimmed
		}
	}
	if outMap := parseToolJSONMap(it.RawOutput); outMap != nil {
		for _, k := range []string{"exitCode", "exit_code"} {
			if v, ok := outMap[k].(float64); ok {
				step.ExitCode = int(v)
				step.HasExitCode = true
				break
			}
		}
		if verb == "Web" {
			for _, k := range []string{"statusCode", "status_code", "status"} {
				if v, ok := outMap[k].(float64); ok && v >= 100 && v < 600 {
					step.Badge = fmt.Sprintf("%d", int(v))
					if v >= 400 {
						step.BadgeTone = "err"
					} else {
						step.BadgeTone = "ok"
					}
					break
				}
			}
		}
		if verb == "Tasks" {
			if rawItems, ok := outMap["items"].([]any); ok {
				step.TodoItems = extractTodoItemsFromAny(rawItems)
				if len(step.TodoItems) > 0 {
					done := 0
					for _, td := range step.TodoItems {
						if td.Status == "completed" {
							done++
						}
					}
					step.Meta = fmt.Sprintf("%d/%d done", done, len(step.TodoItems))
				}
			}
		}
	}
	if IsUnifiedDiff(it.Text) {
		if hooks.DiffHTML != nil {
			step.SafeHTML = hooks.DiffHTML(it.Text)
		}
		step.DiffFile = extractDiffBasename(it.Text, target)
		add, del := CountDiffLines(it.Text)
		step.DiffAdd = add
		step.DiffDel = del
		if collectInspector {
			inspector.DiffAdd += add
			inspector.DiffDel += del
		}
	} else if it.Text != "" {
		step.Text = TruncateDisplayText(it.Text, MaxToolOutputLines, MaxToolOutputBytes)
	}
	if collectInspector {
		sub := FirstLinePreview(it.Text, 64)
		if IsUnifiedDiff(it.Text) {
			sub = fmt.Sprintf("+%d -%d", step.DiffAdd, step.DiffDel)
		}
		*recentTools = append(*recentTools, model.ToolSummary{
			Title:    it.Title,
			Verb:     verb,
			Target:   target,
			Icon:     icon,
			Subtitle: sub,
			Status:   it.Status,
		})
	}
	return step
}

func decorateStatusEntry(entry *model.TimelineEntry, status string) {
	if strings.EqualFold(status, "plan") {
		if items := parsePlanChecklist(entry.Text); len(items) > 0 {
			entry.TodoItems = items
			entry.Kind = "plan"
		}
	} else if strings.HasPrefix(entry.ID, "compaction-") || strings.EqualFold(entry.Title, "Context compaction") {
		entry.Kind = "compaction"
	}
}

func formatToolGroupSummary(readCnt, editCnt, runCnt, searchCnt, webCnt, skillCnt, todoCnt, mcpCnt, subagentCnt, otherCnt int) string {
	parts := make([]string, 0, 8)
	explored := readCnt + searchCnt
	if explored == 1 {
		parts = append(parts, "Explored 1 item")
	} else if explored > 1 {
		parts = append(parts, fmt.Sprintf("Explored %d items", explored))
	}
	if runCnt == 1 {
		parts = append(parts, "ran 1 command")
	} else if runCnt > 1 {
		parts = append(parts, fmt.Sprintf("ran %d commands", runCnt))
	}
	if editCnt == 1 {
		parts = append(parts, "edited 1 file")
	} else if editCnt > 1 {
		parts = append(parts, fmt.Sprintf("edited %d files", editCnt))
	}
	if webCnt == 1 {
		parts = append(parts, "1 web lookup")
	} else if webCnt > 1 {
		parts = append(parts, fmt.Sprintf("%d web lookups", webCnt))
	}
	if skillCnt == 1 {
		parts = append(parts, "activated 1 skill")
	} else if skillCnt > 1 {
		parts = append(parts, fmt.Sprintf("activated %d skills", skillCnt))
	}
	if todoCnt > 0 {
		parts = append(parts, "updated tasks")
	}
	if mcpCnt == 1 {
		parts = append(parts, "1 MCP call")
	} else if mcpCnt > 1 {
		parts = append(parts, fmt.Sprintf("%d MCP calls", mcpCnt))
	}
	if subagentCnt == 1 {
		parts = append(parts, "1 subagent")
	} else if subagentCnt > 1 {
		parts = append(parts, fmt.Sprintf("%d subagents", subagentCnt))
	}
	if otherCnt == 1 {
		parts = append(parts, "1 step")
	} else if otherCnt > 1 {
		parts = append(parts, fmt.Sprintf("%d steps", otherCnt))
	}
	if len(parts) == 0 {
		return "Tool activity"
	}
	out := strings.Join(parts, ", ")
	if out[0] >= 'a' && out[0] <= 'z' {
		return strings.ToUpper(out[:1]) + out[1:]
	}
	return out
}

type activityMeta struct {
	minStart    time.Time
	maxEnd      time.Time
	readCnt     int
	editCnt     int
	runCnt      int
	searchCnt   int
	webCnt      int
	skillCnt    int
	todoCnt     int
	mcpCnt      int
	subagentCnt int
	otherCnt    int
	failedCnt   int
	diffAdd     int
	diffDel     int
	thoughtCnt  int
	active      bool
	liveLabel   string
}

func isActivityCoalesceable(e model.TimelineEntry) bool {
	switch e.Kind {
	case "tool-group", "thinking":
		return true
	case "assistant":
		return e.Thinking != "" && e.Text == "" && e.SafeHTML == "" && len(e.Attachments) == 0
	default:
		return false
	}
}

func mergeActivityMeta(dst *activityMeta, src activityMeta) {
	if !src.minStart.IsZero() && (dst.minStart.IsZero() || src.minStart.Before(dst.minStart)) {
		dst.minStart = src.minStart
	}
	if !src.maxEnd.IsZero() && src.maxEnd.After(dst.maxEnd) {
		dst.maxEnd = src.maxEnd
	}
	dst.readCnt += src.readCnt
	dst.editCnt += src.editCnt
	dst.runCnt += src.runCnt
	dst.searchCnt += src.searchCnt
	dst.webCnt += src.webCnt
	dst.skillCnt += src.skillCnt
	dst.todoCnt += src.todoCnt
	dst.mcpCnt += src.mcpCnt
	dst.subagentCnt += src.subagentCnt
	dst.otherCnt += src.otherCnt
	dst.failedCnt += src.failedCnt
	dst.diffAdd += src.diffAdd
	dst.diffDel += src.diffDel
	dst.thoughtCnt += src.thoughtCnt
	if src.active {
		dst.active = true
	}
	if src.liveLabel != "" {
		dst.liveLabel = src.liveLabel
	}
}

func coalesceActivityGroups(entries []model.TimelineEntry, metas []activityMeta, now time.Time, sessionBusy bool) []model.TimelineEntry {
	if len(entries) == 0 {
		return entries
	}
	out := make([]model.TimelineEntry, 0, len(entries))
	for i := 0; i < len(entries); {
		if !isActivityCoalesceable(entries[i]) {
			out = append(out, entries[i])
			i++
			continue
		}
		j := i
		var total activityMeta
		for j < len(entries) && isActivityCoalesceable(entries[j]) {
			mergeActivityMeta(&total, metas[j])
			j++
		}
		if j-i < 2 {
			out = append(out, entries[i])
			i = j
			continue
		}
		steps := make([]model.TimelineEntry, 0, j-i)
		for k := i; k < j; k++ {
			step := entries[k]
			if step.Kind == "assistant" {
				step.Kind = "thinking"
			}
			steps = append(steps, step)
		}
		first := steps[0]
		groupID := first.ID
		if groupID == "" {
			groupID = fmt.Sprintf("idx-%d", first.AbsIndex)
		}
		hasTools := total.readCnt+total.editCnt+total.runCnt+total.searchCnt+total.webCnt+total.skillCnt+total.todoCnt+total.mcpCnt+total.subagentCnt+total.otherCnt > 0
		summary := ""
		metaText := ""
		if hasTools {
			summary = formatToolGroupSummary(total.readCnt, total.editCnt, total.runCnt, total.searchCnt, total.webCnt, total.skillCnt, total.todoCnt, total.mcpCnt, total.subagentCnt, total.otherCnt)
			if total.thoughtCnt == 1 {
				metaText = "1 thought"
			} else if total.thoughtCnt > 1 {
				metaText = fmt.Sprintf("%d thoughts", total.thoughtCnt)
			}
		} else if total.thoughtCnt > 1 {
			summary = fmt.Sprintf("Thought through %d steps", total.thoughtCnt)
		} else {
			summary = "Thought"
		}
		end := total.maxEnd
		if (total.active || (sessionBusy && j == len(entries))) && !total.minStart.IsZero() && end.Before(now) {
			end = now
		}
		live := total.liveLabel
		active := total.active
		if sessionBusy && j == len(entries) {
			active = true
			if live == "" {
				live = "Working…"
			}
		}
		out = append(out, model.TimelineEntry{
			ID:           "ag-" + groupID,
			AbsIndex:     first.AbsIndex,
			Kind:         "activity-group",
			GroupSteps:   steps,
			GroupActive:  active,
			GroupSummary: summary,
			GroupMeta:    metaText,
			GroupLive:    live,
			GroupFailed:  total.failedCnt,
			GroupDiffAdd: total.diffAdd,
			GroupDiffDel: total.diffDel,
			Duration:     formatDurationSpan(total.minStart, end),
			Streaming:    active,
		})
		i = j
	}
	return out
}
