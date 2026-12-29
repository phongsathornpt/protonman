package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/transcriptutil"
	tuihistory "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/history"
	tuipresentation "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/presentation"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/toolview"
	questiontool "github.com/phongsathornpt/protonman/apps/cli/internal/core/question"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

func (m *bubbleModel) applyToolResult(name string, result tool.Result, err error) {
	if name == "" {
		name = result.ToolName
	}
	if name == "bash" {
		// Shell commands may change HEAD or switch worktrees. Refresh the cached
		// welcome metadata once after completion instead of reading .git during View.
		m.invalidateSessionHeaderBranch()
	}
	if name == "" {
		name = m.lastRunningToolName()
	}
	state := m.ensureHistoryState()
	body := result.Output
	name = strings.TrimSpace(name)
	if len(result.StructuredOutput) > 0 && (name == "todo" || name == "subagent") {
		body = string(result.StructuredOutput)
	}
	if result.CheckpointID != "" {
		body = transcriptutil.JoinBody(body, "checkpoint: "+result.CheckpointID)
	}
	if result.Failure == nil && err == nil && m.applyAgentToolResult(name, result, body) {
		return
	}
	if (result.Failure != nil || err != nil) && m.applyAgentToolFailure(name, result, err) {
		return
	}
	if result.Failure != nil && result.Failure.Message != "" && result.Failure.Code != tool.ErrorCodeCanceled {
		if name == "bash" && transcriptutil.ExecFailureUsesExecCell(result.Failure.Code) {
			completed := m.completedToolCell(result.CallID, name, body, result)
			state.CompleteToolCall(result.CallID, name, completed)
			return
		}
		running := m.runningToolCell(result.CallID, name)
		if (name == "edit" || m.isEditTool(name)) && !result.Denied {
			if patch, ok := running.(*tuihistory.PatchCell); ok {
				completed := *patch
				completed.Running = false
				completed.Retrying = true
				completed.FailureCode = result.Failure.Code
				completed.LastError = result.Failure.Message
				if strings.TrimSpace(result.Failure.Diagnostic) != "" {
					completed.LastError = result.Failure.Diagnostic
				}
				completed.Body = body
				completed.Truncated = result.Truncated
				completed.Denied = result.Denied
				if result.CheckpointID != "" {
					completed.CheckpointID = result.CheckpointID
				}
				state.CompleteToolCall(result.CallID, name, &completed)
				return
			}
		}
		target := toolCellTarget(running)
		suggestions := transcriptutil.ToolFailureSuggestions(name, target, result.Failure)
		title := tool.DisplayName(name)
		badge := string(result.Failure.Code)
		text := result.Failure.Message
		if strings.TrimSpace(result.Failure.Diagnostic) != "" {
			text = result.Failure.Diagnostic
		}
		if name == "todo" && result.Failure.Code == tool.ErrorCodeConflict {
			title = "Task plan changed"
			badge = "stale"
			text = "The task plan changed while this update was being prepared."
			suggestions = []string{"Refresh tasks with todo action=get, then retry the update."}
		}
		errorCell := &tuihistory.ErrorCell{ErrorKind: string(ErrorKindToolFailed), IsToolFailure: true, Title: title, Target: target, Badge: badge, Text: text, Code: result.Failure.Code, Suggestions: suggestions}
		state.CompleteToolCall(result.CallID, name, errorCell)
		return
	}
	if err != nil && !errors.Is(err, context.Canceled) && transcriptutil.FailureCode(result) != tool.ErrorCodeCanceled {
		errorCell := &tuihistory.ErrorCell{ErrorKind: string(ErrorKindToolFailed), IsToolFailure: true, Title: tool.DisplayName(name), Text: err.Error()}
		if result.Failure != nil {
			errorCell.Badge = string(result.Failure.Code)
			detail := result.Failure.Message
			if strings.TrimSpace(result.Failure.Diagnostic) != "" {
				detail = result.Failure.Diagnostic
			}
			errorCell.Text = fmt.Sprintf("[%s]: %s", result.Failure.Code, detail)
			errorCell.Code = result.Failure.Code
		}
		state.CompleteToolCall(result.CallID, name, errorCell)
		return
	}
	if errors.Is(err, context.Canceled) || transcriptutil.FailureCode(result) == tool.ErrorCodeCanceled {
		body = "cancelled"
	}
	if name == "todo" && result.Failure == nil && err == nil && !result.Denied {
		state.DiscardToolCall(result.CallID, name)
		return
	}
	completed := m.completedToolCell(result.CallID, name, body, result)
	state.CompleteToolCall(result.CallID, name, completed)
}

func (m *bubbleModel) finalizeRunningTools(err error) {
	if err == nil {
		return
	}
	failure := tool.FailureFromError(err)
	if failure == nil {
		failure = &tool.Failure{Code: tool.ErrorCodeExecution, Message: err.Error()}
	}
	body := "aborted"
	switch failure.Code {
	case tool.ErrorCodeCanceled:
		body = "cancelled"
	case tool.ErrorCodeDeadlineExceeded:
		body = "timed out"
	}
	for _, running := range m.ensureHistoryState().RunningTools() {
		m.applyToolResult(running.Name, tool.Result{CallID: running.CallID, ToolName: running.Name, Output: body, Failure: failure}, nil)
	}
}

func (m *bubbleModel) completedToolCell(callID string, name string, body string, result tool.Result) tuihistory.HistoryCell {
	return m.completedToolCellFromRunning(m.runningToolCell(callID, name), callID, name, body, result)
}

func (m *bubbleModel) completedToolCellFromRunning(running tuihistory.HistoryCell, callID string, name string, body string, result tool.Result) tuihistory.HistoryCell {
	var failureCode tool.ErrorCode
	if result.Failure != nil {
		failureCode = result.Failure.Code
	}
	var target string
	var toolKind tool.Kind
	icons := m.icons
	if running != nil {
		switch typed := running.(type) {
		case *tuihistory.ExecCell:
			duration := time.Duration(0)
			if !typed.StartedAt.IsZero() {
				duration = time.Since(typed.StartedAt)
			}
			return &tuihistory.ExecCell{CallID: typed.CallID, Name: typed.Name, Command: typed.Command, Presentation: presentExecCell(typed.Command, result.Stdout, result.Stderr, body), StartedAt: typed.StartedAt, Duration: duration, Body: body, Stdout: result.Stdout, Stderr: result.Stderr, ExitCode: result.ExitCode, Truncated: result.Truncated, StdoutTruncated: result.StdoutTruncated, StderrTruncated: result.StderrTruncated, Denied: result.Denied, FailureCode: failureCode, Icons: typed.Icons}
		case *tuihistory.PatchCell:
			diffText := ""
			var adds, dels int
			if len(result.StructuredOutput) > 0 {
				var payload struct {
					Diff      string `json:"diff"`
					Additions int    `json:"additions"`
					Deletions int    `json:"deletions"`
				}
				if json.Unmarshal(result.StructuredOutput, &payload) == nil {
					diffText = payload.Diff
					adds = payload.Additions
					dels = payload.Deletions
				}
			}
			return &tuihistory.PatchCell{
				CallID:       typed.CallID,
				Name:         typed.Name,
				Summary:      typed.Summary,
				Paths:        append([]string{}, typed.Paths...),
				Body:         body,
				Diff:         diffText,
				Additions:    adds,
				Deletions:    dels,
				Truncated:    result.Truncated,
				Denied:       result.Denied,
				FailureCode:  failureCode,
				Icons:        typed.Icons,
				Attempts:     typed.Attempts,
				Retrying:     false,
				CheckpointID: result.CheckpointID,
			}
		case *tuihistory.AgentToolCell:
			return &tuihistory.AgentToolCell{CallID: typed.CallID, Name: typed.Name, Target: typed.Target, Summary: toolview.SummarizeOutput(typed.Name, tool.KindAgent, typed.Target, body, result.ExitCode, result.Truncated), Icons: typed.Icons}
		case *tuihistory.ToolCell:
			callID = typed.CallID
			name = typed.Name
			target = typed.Target
			toolKind = typed.ToolKind
			icons = typed.Icons
		}
	}
	if toolKind == "" {
		if handler, ok := m.registry.Lookup(name); ok {
			toolKind = handler.Definition().Kind
		} else {
			toolKind = tool.KindForName(name)
		}
	}
	if name == tool.NameAskQuestion || name == "ask_question" || toolKind == tool.KindQuestion {
		var resp questiontool.Response
		if len(result.StructuredOutput) > 0 {
			_ = json.Unmarshal(result.StructuredOutput, &resp)
		}
		qText := target
		if qText == "" {
			qText = toolCellTarget(running)
		}
		ans := resp.Answer
		if ans == "" {
			ans = result.Output
		}
		return &tuihistory.QuestionCell{
			Question: qText,
			Answer:   ans,
			Declined: resp.Status == questiontool.StatusDeclined || strings.Contains(ans, "[Declined]"),
		}
	}
	summary := toolview.SummarizeOutput(name, toolKind, target, body, result.ExitCode, result.Truncated)
	preview := transcriptutil.ExtractImagePreview(result.StructuredOutput)
	return &tuihistory.ToolCell{CallID: callID, Name: name, Body: body, Target: target, ToolKind: toolKind, Summary: summary, ExitCode: result.ExitCode, Truncated: result.Truncated, Denied: result.Denied, FailureCode: failureCode, ShowDetail: tuipresentation.MinimalPolicy().ToolDetail(toolKind, result.Denied, failureCode != "") != tuipresentation.DetailSummary, Icons: icons, Preview: preview}
}

func (m *bubbleModel) runningToolTarget(callID, name string) string {
	return toolCellTarget(m.runningToolCell(callID, name))
}

func toolCellTarget(cell tuihistory.HistoryCell) string {
	switch cell := cell.(type) {
	case *tuihistory.ToolCell:
		return cell.Target
	case *tuihistory.AgentToolCell:
		return cell.Target
	}
	return ""
}

func (m *bubbleModel) runningToolCell(callID string, name string) tuihistory.HistoryCell {
	return m.ensureHistoryState().FindRunningTool(callID, name)
}

func (m *bubbleModel) lastRunningToolName() string {
	return m.ensureHistoryState().LastRunningToolName()
}

func (m *bubbleModel) isEditTool(name string) bool {
	if m != nil && m.registry != nil {
		if handler, ok := m.registry.Lookup(name); ok {
			return handler.Definition().Kind == tool.KindEdit
		}
	}
	return tool.KindForName(name) == tool.KindEdit
}
