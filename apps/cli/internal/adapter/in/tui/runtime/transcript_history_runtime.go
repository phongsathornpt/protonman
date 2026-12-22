package runtime

import (
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/transcriptutil"
	tuihistory "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/history"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/toolview"
	"github.com/phongsathornpt/protonman/apps/cli/internal/base/runtimepolicy"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

const maxBubbleScrollback = runtimepolicy.TUITranscriptMaxLines

func (m *bubbleModel) ensureHistoryState() *tuihistory.HistoryState {
	if m.historyState == nil {
		m.historyState = tuihistory.NewHistoryState(maxBubbleScrollback)
	}
	return m.historyState
}

func (m *bubbleModel) appendLine(line string) {
	m.ensureHistoryState().Append(&tuihistory.SystemCell{Text: line})
}

func (m *bubbleModel) appendUser(line string) {
	m.ensureHistoryState().Append(&tuihistory.UserCell{Text: line, Icons: m.icons})
}

func (m *bubbleModel) appendAssistant(text string) {
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return
	}
	m.ensureHistoryState().Append(&tuihistory.AssistantCell{Text: text})
}

func (m *bubbleModel) appendAssistantDelta(text string) {
	m.ensureHistoryState().AppendAssistantDelta(text)
}

func (m *bubbleModel) appendError(text string) {
	m.ensureHistoryState().Append(&tuihistory.ErrorCell{Text: text})
}

func (m *bubbleModel) appendMuted(text string) {
	m.ensureHistoryState().Append(&tuihistory.SystemCell{Text: text})
}

func (m *bubbleModel) appendToolRunning(name string) {
	m.ensureHistoryState().StartToolCell(&tuihistory.ToolCell{Name: name, Running: true, Icons: m.icons})
}

func (m *bubbleModel) appendToolCall(call tool.Call) {
	state := m.ensureHistoryState()
	var kind tool.Kind
	if handler, ok := m.registry.Lookup(call.Name); ok {
		kind = handler.Definition().Kind
	}
	target, resolvedKind := toolview.ExtractTarget(call.Name, kind, call.Arguments)
	if target != "" {
		m.activity = "running " + tool.DisplayName(call.Name) + " " + target
	} else {
		m.activity = "running " + tool.DisplayName(call.Name)
	}
	if call.Name == tool.NameSubagent {
		action := extractStringArg(call.Arguments, "action")
		if action == "" || action == tool.ActionSpawn {
			m.rememberAgentRun(call)
			if action == "" {
				m.touchAgentOperation(call.Name, call)
			}
			state.StartToolCell(&tuihistory.AgentToolCell{CallID: call.ID, Name: call.Name, Target: target, Running: true, Spinner: m.spinnerIndicator(), Icons: m.icons})
		} else {
			m.touchAgentOperation(call.Name, call)
		}
		return
	}
	switch resolvedKind {
	case tool.KindBash:
		cmd := target
		if cmd == "" {
			cmd = extractStringArg(call.Arguments, "command")
		}
		state.StartToolCell(&tuihistory.ExecCell{CallID: call.ID, Name: call.Name, Command: cmd, Presentation: presentExecCell(cmd, "", "", ""), Running: true, Spinner: m.spinnerIndicator(), StartedAt: time.Now(), Icons: m.icons})
	case tool.KindEdit:
		if call.Name == "edit" && strings.EqualFold(extractStringArg(call.Arguments, "action"), "restore") {
			state.StartToolCell(&tuihistory.ToolCell{CallID: call.ID, Name: call.Name, Target: target, ToolKind: resolvedKind, Running: true, Spinner: m.spinnerIndicator(), Icons: m.icons})
			return
		}
		summary, paths := transcriptutil.EditPresentation(call)
		if patch, ok := state.RetryPatchCell(call.ID, call.Name, paths); ok {
			patch.Icons = m.icons
			patch.Summary = summary
			patch.Spinner = m.spinnerIndicator()
			return
		}
		state.StartToolCell(&tuihistory.PatchCell{CallID: call.ID, Name: call.Name, Summary: summary, Paths: paths, Attempts: 1, Running: true, Spinner: m.spinnerIndicator(), Icons: m.icons})
	default:
		state.StartToolCell(&tuihistory.ToolCell{CallID: call.ID, Name: call.Name, Target: target, ToolKind: resolvedKind, Running: true, Spinner: m.spinnerIndicator(), Icons: m.icons})
	}
}
