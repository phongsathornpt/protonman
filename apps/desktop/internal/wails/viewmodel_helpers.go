//go:build desktop_wails

package wailsdesktop

import (
	"fmt"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/model"
	"strings"
	"time"
)

func findAttachmentInSnapshot(snap controller.Snapshot, id string) (desktopstate.AttachmentState, bool) {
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

func firstLinePreview(s string, maxRunes int) string {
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

func countDiffLines(text string) (add, del int) {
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
func extractThinking(text string, streaming bool) (thinking, rest string, active bool) {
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

func classifyToolVerb(title string) (verb, target string) {
	trimmed := strings.TrimSpace(title)
	lowerFull := strings.ToLower(trimmed)
	// Match multi-word runtime titles emitted by apps/cli/internal/core/tool/metadata.go first.
	switch {
	case strings.HasPrefix(lowerFull, "search web:"):
		return "Web", strings.TrimSpace(trimmed[len("search web:"):])
	case lowerFull == "search web":
		return "Web", "search"
	case strings.HasPrefix(lowerFull, "activate skill "):
		return "Skill", strings.TrimSpace(trimmed[len("activate skill "):])
	case lowerFull == "activate skill":
		return "Skill", ""
	case strings.HasPrefix(lowerFull, "update tasks"):
		return "Tasks", strings.TrimSpace(trimmed[len("update tasks"):])
	case lowerFull == "check task list":
		return "Tasks", "check list"
	case strings.HasPrefix(lowerFull, "delegate "):
		return "Subagent", strings.TrimSpace(trimmed[len("delegate "):])
	case strings.HasPrefix(lowerFull, "delegate:"):
		return "Subagent", strings.TrimSpace(trimmed[len("delegate:"):])
	case lowerFull == "wait for agent activity" || lowerFull == "wait for background work":
		return "Waited", strings.TrimSpace(trimmed[len("wait for "):])
	case strings.HasPrefix(lowerFull, "get agent status"):
		return "Subagent", strings.TrimSpace(trimmed[len("get "):])
	case lowerFull == "list subagents":
		return "Subagent", "list"
	case strings.HasPrefix(lowerFull, "cancel agent"):
		return "Cancelled", strings.TrimSpace(trimmed[len("cancel "):])
	case lowerFull == "cancel background work":
		return "Cancelled", "background work"
	case strings.HasPrefix(lowerFull, "resume agent"):
		return "Subagent", trimmed
	case strings.HasPrefix(lowerFull, "message agent"):
		return "Subagent", trimmed
	case strings.HasPrefix(lowerFull, "ask:"):
		return "Asked", strings.TrimSpace(trimmed[len("ask:"):])
	case lowerFull == "ask user question":
		return "Asked", "question"
	}
	head, tail, _ := strings.Cut(trimmed, " ")
	lower := strings.ToLower(head)
	if model.IsMCPToolName(lower) {
		name := head
		for _, pfx := range []string{"mcp.", "mcp__", "mcp:"} {
			if strings.HasPrefix(lower, pfx) {
				name = head[len(pfx):]
				break
			}
		}
		return "MCP", strings.TrimSpace(strings.TrimSpace(name) + " " + strings.TrimSpace(tail))
	}
	switch lower {
	case "read", "ls", "cat":
		return "Read", strings.TrimSpace(tail)
	case "edit", "edited", "write", "replace", "patch":
		return "Edited", strings.TrimSpace(tail)
	case "bash", "run", "ran", "shell", "exec":
		return "Ran", strings.TrimSpace(tail)
	case "grep", "find", "search", "searched":
		return "Searched", strings.TrimSpace(tail)
	case "web", "fetch", "webfetch", "web_search":
		return "Web", strings.TrimSpace(tail)
	case "skill", "skills":
		return "Skill", strings.TrimSpace(tail)
	case "todo", "todos":
		return "Tasks", strings.TrimSpace(tail)
	case "subagent":
		return "Subagent", strings.TrimSpace(tail)
	case "wait":
		return "Waited", strings.TrimSpace(tail)
	case "cancel":
		return "Cancelled", strings.TrimSpace(tail)
	default:
		return head, strings.TrimSpace(tail)
	}
}

func buildToolStepView(it desktopstate.TimelineItem, idx int, collectInspector bool, inspector *model.InspectorView, recentTools *[]model.ToolSummary) model.ToolStepView {
	verb, target := classifyToolVerb(it.Title)
	if target == "" {
		target = it.Title
	}
	badge := ""
	if verb == "MCP" {
		badge = "MCP"
	} else if verb == "Skill" {
		badge = "skill"
	} else if verb == "Web" {
		badge = "web"
	}
	id := it.ID
	if id == "" {
		id = fmt.Sprintf("tool-%d", idx)
	}
	step := model.ToolStepView{
		ID:       id,
		Title:    it.Title,
		Verb:     verb,
		Target:   target,
		Status:   it.Status,
		Duration: formatDurationSpan(it.StartedAt, it.FinishedAt),
		Badge:    badge,
		Text:     it.Text,
	}
	if isUnifiedDiff(it.Text) {
		step.SafeHTML = renderDiffHTML(it.Text)
		add, del := countDiffLines(it.Text)
		step.DiffAdd = add
		step.DiffDel = del
		if collectInspector {
			inspector.DiffAdd += add
			inspector.DiffDel += del
		}
	} else if it.Text != "" {
		step.Text = truncateDisplayText(it.Text, maxToolOutputLines, maxToolOutputBytes)
	}
	if collectInspector {
		*recentTools = append(*recentTools, model.ToolSummary{
			Title:    it.Title,
			Subtitle: firstLinePreview(it.Text, 64),
			Status:   it.Status,
		})
	}
	return step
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
			Duration:     formatDurationSpan(total.minStart, end),
			Streaming:    active,
		})
		i = j
	}
	return out
}
