package runtime

import (
	"os"

	"charm.land/bubbles/v2/cursor"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/clipboardimage"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/composer"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/questionbridge"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/transientnotice"
	turnmsg "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/turn"
	tuihistory "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/history"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
)

type clipboardImageLoadedMsg struct {
	draftText        string
	draftAttachments int
	path             string
	width            int
	height           int
	err              error
}

func loadClipboardImage(draftText string, draftAttachments int) tea.Cmd {
	return func() tea.Msg {
		loaded := clipboardimage.Load()
		return clipboardImageLoadedMsg{
			draftText:        draftText,
			draftAttachments: draftAttachments,
			path:             loaded.Path,
			width:            loaded.Width,
			height:           loaded.Height,
			err:              loaded.Err,
		}
	}
}

func (m *bubbleModel) beginClipboardImagePaste() tea.Cmd {
	if m == nil || m.panes.bottom == nil || !m.panes.bottom.composerVisible() || m.panes.bottom.prompt() == nil {
		return nil
	}
	if !m.currentModelAcceptsImageInput() {
		m.appendError(m.imageInputsNotSupportedMessage())
		m.requestRelayout()
		return nil
	}
	prompt := m.panes.bottom.prompt()
	return loadClipboardImage(prompt.Value(), m.panes.bottom.composer.attachments.Len())
}

func (m *bubbleModel) updateClipboardImageLoaded(message clipboardImageLoadedMsg) tea.Cmd {
	if m == nil || m.panes.bottom == nil || !m.panes.bottom.composerVisible() || m.panes.bottom.prompt() == nil {
		if message.path != "" {
			_ = os.Remove(message.path)
		}
		return nil
	}
	prompt := m.panes.bottom.prompt()
	if prompt.Value() != message.draftText || m.panes.bottom.composer.attachments.Len() != message.draftAttachments {
		if message.path != "" {
			_ = os.Remove(message.path)
		}
		return nil
	}
	if message.err != nil {
		m.appendError(message.err.Error())
		m.requestRelayout()
		return nil
	}
	if !m.currentModelAcceptsImageInput() {
		_ = os.Remove(message.path)
		m.appendError(m.imageInputsNotSupportedMessage())
		m.requestRelayout()
		return nil
	}
	m.panes.bottom.composer.attachments.AttachTemporary(prompt, message.path)
	m.syncSlashView()
	m.requestRelayout()
	return nil
}

func (m *bubbleModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Resolve header metadata first so invalidations land, then reconcile
	// layout, then refresh memoized view content — View() must stay read-only.
	defer func() {
		m.primeSessionHeaderCache()
		m.reconcileLayout()
		m.primeViewCaches()
	}()
	if command, handled := m.updateTerminalEvent(msg); handled {
		return m, command
	}
	if command, handled := m.updateAnimationEvent(msg); handled {
		return m, command
	}
	if command, handled := m.updateRuntimeEvent(msg); handled {
		return m, command
	}
	if command, handled := m.updatePaneEvent(msg); handled {
		return m, command
	}
	return m, nil
}

func (m *bubbleModel) updateTerminalEvent(msg tea.Msg) (tea.Cmd, bool) {
	switch message := msg.(type) {
	case tea.KeyboardEnhancementsMsg:
		m.updateKeyboardCapability(message)
		m.requestRelayout()
		return nil, true
	case tea.ModeReportMsg:
		m.updateWidthMethodReport(message)
		return nil, true
	case tea.WindowSizeMsg:
		m.resize(message.Width, message.Height)
		return nil, true
	case tea.PasteMsg:
		if m.panes.showTranscript || m.panes.bottom == nil {
			return nil, true
		}
		if top := m.panes.bottom.top(); top != nil {
			if handler, ok := top.(isolatedPanePasteHandler); ok {
				result := handler.HandlePanePaste(m.paneRenderContextForHandler(top), message)
				command := result.cmd
				if result.action.kind != paneActionNone {
					command = tea.Batch(command, m.applyPaneAction(result.action))
				}
				if result.handled {
					m.requestPaneRefresh()
				}
				return command, true
			}
		}
		if !m.panes.bottom.composerVisible() {
			return nil, true
		}
		prompt := m.panes.bottom.prompt()
		if prompt == nil {
			return nil, true
		}
		if path, ok := composer.LocalImagePathFromPaste(message.Content, m.workDir); ok {
			if !m.currentModelAcceptsImageInput() {
				m.appendError(m.imageInputsNotSupportedMessage())
				m.requestRelayout()
				return nil, true
			}
			m.panes.bottom.attachImage(path)
			m.syncSlashView()
			m.requestRelayout()
			return nil, true
		}
		cleaned := composer.NormalizePastedPath(message.Content, m.workDir)
		updated, command := prompt.Update(tea.PasteMsg{Content: cleaned})
		*prompt = updated
		m.syncSlashView()
		m.refreshComposerFrame()
		m.requestPaneRefresh()
		return command, true
	case tea.KeyPressMsg:
		m.debugKeyPress(message)
		if key.Matches(message, m.keys.Quit) {
			return m.handleInterruptKey(), true
		}
		if m.panes.showTranscript {
			return m.updateTranscriptKey(message), true
		}
		return m.updateKey(message), true
	case tea.MouseMsg:
		return m.updateMouseEvent(message), true
	default:
		return nil, false
	}
}

// updateWidthMethodReport mirrors Bubble Tea's renderer switch to grapheme
// width when the terminal negotiates DEC mode 2027 (Unicode core). Layout,
// wrapping, and truncation must use the same accounting or rows can overflow.
func (m *bubbleModel) updateWidthMethodReport(message tea.ModeReportMsg) {
	if m.widthMode != textview.WidthModeAuto {
		return
	}
	if message.Mode != ansi.ModeUnicodeCore {
		return
	}
	switch message.Value {
	case ansi.ModeReset, ansi.ModeSet, ansi.ModePermanentlySet:
	default:
		return
	}
	if !textview.SetWidthMethod(ansi.GraphemeWidth) {
		return
	}
	m.invalidateWidthDependentCaches()
}

func (m *bubbleModel) updateMouseEvent(message tea.MouseMsg) tea.Cmd {
	mouse := message.Mouse()
	if m.panes.showTranscript {
		if mouse.Button == tea.MouseWheelUp && m.panes.transcriptTailOnly {
			m.hydrateTranscriptViewport()
		}
		var command tea.Cmd
		m.panes.transcript, command = m.panes.transcript.Update(message)
		if m.panes.transcriptTailStale && m.panes.transcript.AtBottom() {
			m.refreshTranscriptViewport(true)
		}
		return command
	}
	if top := m.panes.bottom.top(); top != nil {
		if view, ok := top.(isolatedPaneKeyHandler); ok {
			var keyCode rune
			switch mouse.Button {
			case tea.MouseWheelUp:
				keyCode = tea.KeyUp
			case tea.MouseWheelDown:
				keyCode = tea.KeyDown
			}
			if keyCode != 0 {
				result := view.HandlePaneKey(m.paneRenderContextForHandler(top), tea.KeyPressMsg{Code: keyCode})
				m.requestPaneRefresh()
				return result.cmd
			}
		}
	}
	_, clicked := message.(tea.MouseClickMsg)
	if clicked && mouse.Button == tea.MouseLeft && m.panes.bottom.composerVisible() {
		if top, bottom, ok := m.composerMouseRegion(); ok && mouse.Y >= top && mouse.Y < bottom {
			if prompt := m.panes.bottom.prompt(); prompt != nil {
				_ = prompt.Focus()
				if m.navMode {
					m.exitTranscriptNavMode()
				}
				return nil
			}
		}
	}
	topPane := m.panes.bottom.top()
	topAnchored := topPane != nil && topPane.PresentationMode() == paneBelowComposer && topPane.ID() != slashViewID && topPane.ID() != mentionViewID
	if topAnchored {
		return nil
	}
	headerTop := 0
	if m.layout.frame.header != "" {
		headerTop = lipgloss.Height(m.layout.frame.header)
	}
	relY := mouse.Y - headerTop
	if relY < 0 || relY >= m.viewport.Height() {
		return nil
	}
	if clicked && mouse.Button == tea.MouseLeft {
		m.hydrateViewportForScroll()
		renderedLine := relY + m.viewport.YOffset()
		if cell := m.ensureHistoryState().CollapsibleCellAtLine(renderedLine); cell != nil {
			cell.ToggleExpanded()
			m.ensureHistoryState().InvalidateCell(cell)
			m.refreshViewport()
			m.requestRelayout()
			return nil
		}
	}
	if _, isWheel := message.(tea.MouseWheelMsg); !isWheel {
		return nil
	}
	return m.updateConversationViewport(message)
}

func (m *bubbleModel) composerMouseRegion() (int, int, bool) {
	if m == nil || m.layout.frame.composer == "" {
		return 0, 0, false
	}
	composerHeight := lipgloss.Height(m.layout.frame.composer)
	if composerHeight <= 0 {
		return 0, 0, false
	}
	top := 0
	addPart := func(part string) {
		if part == "" {
			return
		}
		top += lipgloss.Height(part)
	}
	topPane := m.panes.bottom.top()
	topAnchored := topPane != nil && topPane.PresentationMode() == paneBelowComposer && topPane.ID() != slashViewID && topPane.ID() != mentionViewID
	addPart(m.layout.frame.header)
	if !topAnchored {
		if vpHeight := m.viewport.Height(); vpHeight > 0 {
			top += vpHeight
		}
	}
	addPart(m.layout.frame.divider)
	addPart(m.layout.frame.status)
	addPart(m.layout.frame.tip)
	addPart(m.layout.frame.queueBar)
	if topPane == nil || topPane.PresentationMode() != paneBelowComposer {
		addPart(m.layout.frame.top)
	}
	return top, top + composerHeight, true
}

func (m *bubbleModel) updateAnimationEvent(msg tea.Msg) (tea.Cmd, bool) {
	switch message := msg.(type) {
	case spinner.TickMsg:
		var command tea.Cmd
		m.spinner, command = m.spinner.Update(message)
		if !m.busy || m.reducedMotion {
			m.spinnerActive = false
			return nil, true
		}
		m.spinnerActive = true
		if m.historyState != nil {
			m.historyState.UpdateActiveSpinner(m.spinnerIndicator())
			if active := m.historyState.Active(); active != nil {
				if _, isAssistant := active.(*tuihistory.AssistantCell); !isAssistant {
					m.refreshViewport()
				}
			}
		}
		m.refreshStatusFrame()
		return command, true
	case cursor.BlinkMsg:
		if m.reducedMotion {
			return nil, true
		}
		if top := m.panes.bottom.top(); top != nil {
			if handler, ok := top.(isolatedPaneMsgHandler); ok {
				result := handler.HandlePaneMsg(m.paneRenderContextForHandler(top), message)
				if result.handled {
					m.refreshFrameLayout()
					return result.cmd, true
				}
			}
		}
		prompt := m.panes.bottom.prompt()
		if prompt != nil {
			updated, command := prompt.Update(message)
			*prompt = updated
			m.refreshComposerFrame()
			return command, true
		}
		return nil, true
	default:
		return nil, false
	}
}

func (m *bubbleModel) updatePaneEvent(msg tea.Msg) (tea.Cmd, bool) {
	if m.panes.bottom == nil {
		return nil, false
	}
	if top := m.panes.bottom.top(); top != nil {
		if handler, ok := top.(isolatedPaneMsgHandler); ok {
			result := handler.HandlePaneMsg(m.paneRenderContextForHandler(top), msg)
			if result.handled {
				command := result.cmd
				if result.action.kind != paneActionNone {
					command = tea.Batch(command, m.applyPaneAction(result.action))
				}
				m.requestPaneRefresh()
				return command, true
			}
		}
	} else if m.panes.bottom.composerVisible() {
		if prompt := m.panes.bottom.prompt(); prompt != nil {
			oldVal := prompt.Value()
			oldTop := m.panes.bottom.top()
			updated, cmd := prompt.Update(msg)
			*prompt = updated
			if prompt.Value() != oldVal || cmd != nil {
				m.syncSlashView()
				if m.panes.bottom.top() != oldTop || m.panes.bottom.top() != nil {
					m.requestRelayout()
				} else {
					m.refreshComposerFrame()
				}
				return cmd, true
			}
		}
	}
	return nil, false
}

func (m *bubbleModel) updateRuntimeEvent(msg tea.Msg) (tea.Cmd, bool) {
	switch message := msg.(type) {
	case agentLifecycleMsg:
		return m.updateAgentLifecycle(message), true
	case agentMessageSentMsg:
		if m.panes.bottom != nil {
			if view, ok := m.panes.bottom.find(agentsViewID).(*agentsPaneView); ok {
				if message.err != nil {
					view.statusNote = "message failed: " + message.err.Error()
				} else {
					view.statusNote = "message sent to " + message.id
				}
			}
		}
		if message.err != nil {
			m.appendError("send agent message: " + message.err.Error())
		}
		m.requestRelayout()
		return nil, true
	case memoryActivityMsg:
		m.appendMemoryActivity(message.activity)
		return m.nextMemoryActivity(), true
	case permissionRequestMsg:
		return m.updatePermissionRequest(message), true
	case permissionBridgeClosedMsg:
		return nil, true
	case questionRequestMsg:
		return m.updateQuestionRequest(message), true
	case questionbridge.ClosedMsg:
		return nil, true
	case toolResultMsg:
		return m.updateToolResult(message), true
	case todoReloadedMsg:
		return m.updateTodoReloaded(message), true
	case todoStoreOpenedMsg:
		m.updateTodoStoreOpened(message)
		return nil, true
	case diffTabLoadedMsg:
		m.updateDiffTabLoaded(message)
		return nil, true
	case diffFullPatchLoadedMsg:
		m.updateDiffFullPatchLoaded(message)
		return nil, true
	case artifactsLoadedMsg:
		m.updateArtifactsLoaded(message)
		return nil, true
	case modelsFetchedMsg:
		return m.updateModelsFetched(message), true
	case providerSavedMsg:
		return m.updateProviderSaved(message), true
	case modelSetupAppliedMsg:
		return m.updateModelSetupApplied(message), true
	case providerActiveSelectedMsg:
		return m.updateProviderActiveSelected(message), true
	case providerDeletedMsg:
		return m.updateProviderDeleted(message), true
	case permissionRuleSavedMsg:
		return m.updatePermissionRuleSaved(message), true
	case clipboardImageLoadedMsg:
		return m.updateClipboardImageLoaded(message), true
	case imageSubmissionPreparedMsg:
		return m.updateImageSubmissionPrepared(message), true
	case transientnotice.Expired:
		if message.ID == m.transientNoticeID {
			m.transientNotice = ""
			m.refreshStatusFrame()
		}
		return nil, true
	case turnmsg.Delta:
		return m.updateTurnDelta(message), true
	case turnmsg.EventsClosed:
		return m.updateTurnEventsClosed(message), true
	case turnmsg.Done:
		return m.updateTurnDone(message), true
	default:
		return nil, false
	}
}
