package runtime

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/composer"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/keyboardpolicy"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/paneutil"
)

var composerKeys = struct {
	ExitBash, HistoryUp, HistoryDown, PasteImage key.Binding
}{
	ExitBash:    key.NewBinding(key.WithKeys("backspace", "ctrl+h", "delete")),
	HistoryUp:   key.NewBinding(key.WithKeys("up")),
	HistoryDown: key.NewBinding(key.WithKeys("down")),
	PasteImage:  key.NewBinding(key.WithKeys("ctrl+v", "ctrl+alt+v"), key.WithHelp("ctrl+v", "paste image")),
}

func (m *bubbleModel) semanticKeyBindings() keyboardpolicy.Bindings {
	return keyboardpolicy.Bindings{
		Submit:          m.keys.Submit,
		Newline:         m.keys.Newline,
		CyclePermission: m.keys.CyclePermission,
		ToggleTodo:      m.keys.ToggleTodo,
		Transcript:      m.keys.Transcript,
		ToggleSkills:    m.keys.ToggleSkills,
		ToggleModel:     m.keys.ToggleModel,
		PageUp:          m.keys.PageUp,
		PageDown:        m.keys.PageDown,
	}
}

func (m *bubbleModel) handleInterruptKey() tea.Cmd {
	if m.panes.showTranscript {
		m.closeTranscriptOverlay()
		m.requestRelayout()
		return nil
	}
	if top := m.panes.bottom.top(); top != nil && top.ID() != permissionViewID && top.ID() != questionViewID && top.ID() != slashViewID {
		if provider, ok := top.(*providerPaneView); ok {
			provider.cancelFetch()
		} else if setup, ok := top.(*modelSetupPaneView); ok {
			setup.cancelFetch()
		}
		m.panes.bottom.remove(top.ID())
		m.requestRelayout()
		return nil
	}
	if m.imagePreparing {
		m.cancelImagePreparation()
		m.clearQueuedInputs()
		return nil
	}
	if m.busy && m.turnCancel != nil {
		m.cancelActiveTurn()
		m.clearQueuedInputs()
		return nil
	}
	prompt := m.panes.bottom.prompt()
	if prompt.Value() != "" || m.panes.bottom.bashMode() {
		m.resetPrompt()
		m.setBashMode(false)
		m.syncSlashView()
		m.requestRelayout()
		return nil
	}
	return tea.Quit
}

func (m *bubbleModel) updateKey(message tea.KeyPressMsg) tea.Cmd {
	bindings := m.semanticKeyBindings()
	priorityAction := bindings.Priority(message)

	// Shift+Tab is reserved for global permission cycling, even in blocking panes.
	if priorityAction == keyboardpolicy.CyclePermission {
		m.cyclePermission()
		return nil
	}
	top := m.panes.bottom.top()
	if top != nil && top.PresentationMode() == paneBlocking {
		if handled, command := m.handlePaneKey(message); handled {
			return m.withSpinner(command)
		}
		return nil
	}
	if priorityAction != keyboardpolicy.None {
		if handled, command := m.handleGlobalAction(priorityAction, message); handled {
			return m.withSpinner(command)
		}
	}
	if handled, command := m.handlePaneKey(message); handled {
		return m.withSpinner(command)
	}
	if navigationAction := bindings.Navigation(message); navigationAction != keyboardpolicy.None {
		if handled, command := m.handleGlobalAction(navigationAction, message); handled {
			return m.withSpinner(command)
		}
	}
	if handled, command := m.handleTranscriptNavKey(message); handled {
		return m.withSpinner(command)
	}
	return m.handlePromptKey(message)
}

func (m *bubbleModel) handlePaneKey(message tea.KeyPressMsg) (bool, tea.Cmd) {
	top := m.panes.bottom.top()
	if top == nil {
		return false, nil
	}
	if isolated, ok := top.(isolatedPaneKeyHandler); ok {
		result := isolated.HandlePaneKey(m.paneRenderContextForHandler(top), message)
		command := result.cmd
		if result.action.kind != paneActionNone {
			command = tea.Batch(command, m.applyPaneAction(result.action))
		}
		if result.handled {
			m.requestPaneRefresh()
		}
		return result.handled, command
	}
	return false, nil
}

func (m *bubbleModel) handleGlobalAction(action keyboardpolicy.Action, message tea.KeyPressMsg) (bool, tea.Cmd) {
	switch action {
	case keyboardpolicy.Transcript:
		m.openTranscriptOverlay()
		return true, nil
	case keyboardpolicy.ToggleSkills:
		return true, m.toggleSkillsPane()
	case keyboardpolicy.ToggleModel:
		return true, m.toggleModelSetupPane()
	case keyboardpolicy.ToggleTodo:
		return true, m.toggleTodoPane()
	case keyboardpolicy.PageUp, keyboardpolicy.PageDown:
		return true, m.updateConversationViewport(message)
	default:
		return false, nil
	}
}

type composerKeyAction = keyboardpolicy.Action

const (
	composerKeyActionNone    = keyboardpolicy.None
	composerKeyActionSubmit  = keyboardpolicy.Submit
	composerKeyActionNewline = keyboardpolicy.Newline
)

func (m *bubbleModel) composerAction(message tea.KeyPressMsg) composerKeyAction {
	return m.semanticKeyBindings().Composer(message)
}

func (m *bubbleModel) handlePromptKey(message tea.KeyPressMsg) tea.Cmd {
	prompt := m.panes.bottom.prompt()
	if key.Matches(message, composerKeys.PasteImage) && !m.panes.bottom.bashMode() {
		return m.beginClipboardImagePaste()
	}
	if message.Text == "?" && prompt.Value() == "" && !m.panes.bottom.bashMode() {
		m.openShortcutsPane()
		return nil
	}
	if key.Matches(message, paneutil.Keys.Tab) && m.busy {
		return m.withSpinner(m.submit())
	}
	if key.Matches(message, paneutil.Keys.Escape) {
		if m.panes.bottom.bashMode() {
			m.setBashMode(false)
		}
		if prompt.Value() != "" {
			m.resetPrompt()
			m.syncSlashView()
			m.requestRelayout()
			return nil
		}
		m.enterTranscriptNavMode()
		return nil
	}
	switch m.composerAction(message) {
	case composerKeyActionNewline:
		updated, command := prompt.Update(message)
		*prompt = updated
		m.syncSlashView()
		m.refreshComposerFrame()
		m.requestPaneRefresh()
		return command
	case composerKeyActionSubmit:
		return m.withSpinner(m.submit())
	}
	if !m.panes.bottom.bashMode() && prompt.Value() == "" && message.Text == "!" {
		m.setBashMode(true)
		return nil
	}
	if m.panes.bottom.bashMode() && prompt.Value() == "" && key.Matches(message, composerKeys.ExitBash) {
		m.setBashMode(false)
		return nil
	}
	if !m.panes.bottom.bashMode() && key.Matches(message, composerKeys.ExitBash) && m.panes.bottom.composer.attachments.Len() > 0 {
		cleanText := strings.TrimSpace(composer.StripPlaceholders(prompt.Value(), m.panes.bottom.composer.attachments.Snapshot(nil)))
		if cleanText == "" {
			if m.panes.bottom.composer.attachments.RemoveLast(prompt) {
				m.requestRelayout()
				return nil
			}
		}
	}
	if key.Matches(message, composerKeys.HistoryUp) {
		lineInfo := prompt.LineInfo()
		if prompt.LineCount() == 1 || (prompt.Line() == 0 && lineInfo.RowOffset == 0 && lineInfo.ColumnOffset == 0) {
			m.historyPrevious()
			m.syncSlashView()
			return nil
		}
	}
	if key.Matches(message, composerKeys.HistoryDown) && m.panes.bottom.historyNavigating() {
		m.historyNext()
		m.syncSlashView()
		return nil
	}
	updated, command := prompt.Update(message)
	*prompt = updated
	m.syncSlashView()
	m.refreshComposerFrame()
	m.requestPaneRefresh()
	return command
}

func (m *bubbleModel) handleTranscriptNavKey(message tea.KeyPressMsg) (bool, tea.Cmd) {
	if !m.navMode {
		return false, nil
	}
	collapsibles := m.ensureHistoryState().CollapsibleCells()
	if len(collapsibles) == 0 {
		m.exitTranscriptNavMode()
		return false, nil
	}
	keyStr := message.String()
	isExit := message.Code == tea.KeyEsc || keyStr == "i"
	isDown := keyStr == "j" || message.Code == tea.KeyDown
	isUp := keyStr == "k" || message.Code == tea.KeyUp
	isToggle := keyStr == " " || keyStr == "space" || message.Code == ' ' || message.Code == tea.KeySpace || message.Code == tea.KeyEnter
	if !isExit && !isDown && !isUp && !isToggle {
		return false, nil
	}
	if isExit {
		m.exitTranscriptNavMode()
		return true, nil
	}

	m.focusedCellIndex = min(max(0, m.focusedCellIndex), len(collapsibles)-1)
	switch {
	case isDown:
		if m.focusedCellIndex < len(collapsibles)-1 {
			m.focusedCellIndex++
		}
		m.ensureHistoryState().SetHighlightedCell(collapsibles[m.focusedCellIndex])
		m.refreshViewport()
		m.requestRelayout()
		return true, nil
	case isUp:
		if m.focusedCellIndex > 0 {
			m.focusedCellIndex--
		}
		m.ensureHistoryState().SetHighlightedCell(collapsibles[m.focusedCellIndex])
		m.refreshViewport()
		m.requestRelayout()
		return true, nil
	case isToggle:
		target := collapsibles[m.focusedCellIndex]
		target.ToggleExpanded()
		m.ensureHistoryState().InvalidateCell(target)
		m.refreshViewport()
		m.requestRelayout()
		return true, nil
	}
	return false, nil
}

func (m *bubbleModel) enterTranscriptNavMode() {
	collapsibles := m.ensureHistoryState().CollapsibleCells()
	if len(collapsibles) == 0 {
		return
	}
	m.navMode = true
	m.focusedCellIndex = len(collapsibles) - 1
	m.ensureHistoryState().SetHighlightedCell(collapsibles[m.focusedCellIndex])
	if prompt := m.panes.bottom.prompt(); prompt != nil {
		prompt.Blur()
	}
	m.refreshViewport()
	m.requestRelayout()
}

func (m *bubbleModel) exitTranscriptNavMode() {
	m.navMode = false
	m.ensureHistoryState().SetHighlightedCell(nil)
	if prompt := m.panes.bottom.prompt(); prompt != nil {
		_ = prompt.Focus()
	}
	m.refreshViewport()
	m.requestRelayout()
}
