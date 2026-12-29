package runtime

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/cmdpolicy"
	difflogic "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/panes/diff"
	providerdomain "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/provider"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/transientnotice"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/workspaceio"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/state/runtimeui"
	tuihistory "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/history"
	artifactpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/artifact"
	diffpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/diff"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelcatalog"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/skill"
	tododomain "github.com/phongsathornpt/protonman/apps/cli/internal/feature/todo"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/shared/strutil"
)

func (m *bubbleModel) executeCommand(line string) tea.Cmd {
	defer m.reconcileLayout()

	cmd := cmdpolicy.Classify(line)
	switch cmd.Kind {
	case cmdpolicy.KindHelp:
		m.appendHelp()
	case cmdpolicy.KindPermission:
		if strings.EqualFold(strings.TrimSpace(cmd.Argument), "rules") {
			m.openPermissionRulesPane()
		} else {
			m.openPermissionModePane()
		}
	case cmdpolicy.KindLow:
		return m.handleLowConcurrencyCommand(cmd.Argument)
	case cmdpolicy.KindSkills:
		return m.handleSkillsCommand(cmd.Argument, cmd.Parts)
	case cmdpolicy.KindGoal:
		return m.executeConversationCommand(cmd.Name, cmd.Rest)
	case cmdpolicy.KindClear, cmdpolicy.KindTodo:
		return m.executeConversationCommand(cmd.Name, cmd.Argument)
	case cmdpolicy.KindResume:
		return m.handleResumeCommand(cmd.Argument, cmd.Rest)
	case cmdpolicy.KindModel:
		return m.executeModelCommand(cmd.Argument)
	case cmdpolicy.KindProvider:
		return m.executeProviderCommand(line, cmd.Name)
	case cmdpolicy.KindAgents:
		return m.openAgentsPane()
	case cmdpolicy.KindContext:
		m.openContextPane()
	case cmdpolicy.KindMCP:
		m.openMCPPane()
	case cmdpolicy.KindDiff:
		return m.openDiffPaneAsync()
	case cmdpolicy.KindArtifact:
		return m.openArtifactPaneAsync()
	case cmdpolicy.KindCall:
		return m.startCall(cmd.Parts)
	case cmdpolicy.KindQuit:
		return tea.Quit
	default:
		if m.skills != nil {
			if s, ok := m.skills.Lookup(cmd.Name); ok {
				return m.handleSkillCommand(s, cmd.Rest)
			}
		}
		m.appendError(fmt.Sprintf("unknown command %q; try /help", cmd.Name))
	}
	m.refreshViewport()
	return nil
}

func (m *bubbleModel) appendHelp() {
	for _, command := range slashCatalog {
		m.appendLine("/" + textview.PadRight(command.Name, 16) + " " + command.Description)
	}
	if m.skills != nil {
		activeSkills := m.skills.ActiveSkills()
		if len(activeSkills) > 0 {
			m.appendLine("")
			m.appendLine("Active Skills:")
			for _, s := range activeSkills {
				m.appendLine("/" + textview.PadRight(s.Name, 16) + " " + s.Description)
			}
		}
	}
}

// Conversation commands (/goal, /clear, /todo)

func (m *bubbleModel) executeConversationCommand(name, argument string) tea.Cmd {
	switch name {
	case "goal":
		return m.handleGoalCommand(argument)
	case "clear":
		if strings.TrimSpace(argument) != "" {
			m.appendError("usage: /clear")
			break
		}
		m.clearConversation()
	case "todo":
		switch strings.ToLower(strings.TrimSpace(argument)) {
		case "":
			return m.toggleTodoPane()
		case "show":
			return m.openTodoPane()
		case "hide":
			m.panes.bottom.remove(todoInspectViewID)
			m.requestRelayout()
		default:
			m.appendError("usage: /todo [show|hide]")
		}
	}
	return nil
}

func (m *bubbleModel) handleGoalCommand(argument string) tea.Cmd {
	goal := strings.TrimSpace(argument)
	switch strings.ToLower(goal) {
	case "":
		if m.activeGoal == "" {
			m.appendMuted("no active goal")
			return nil
		}
		m.appendMuted("goal · " + m.activeGoal)
		return nil
	case "clear":
		if err := m.setActiveGoal(""); err != nil {
			m.appendError("failed to clear goal: " + err.Error())
			return nil
		}
		m.appendMuted("goal cleared")
		return nil
	case "review":
		m.openGoalPlanPane()
		return nil
	default:
		if m.busy {
			m.appendError("cannot change goal while a turn is running")
			return nil
		}
		if err := m.setActiveGoal(goal); err != nil {
			m.appendError("failed to set goal: " + err.Error())
			return nil
		}
		m.appendMuted("goal · " + goal)
		return m.startTurn(goal)
	}
}

func (m *bubbleModel) handleSkillCommand(s skill.Skill, args string) tea.Cmd {
	if m.skills == nil {
		m.appendError("skills registry is not available")
		return nil
	}
	if !m.skills.IsActivated(s.Name) {
		if err := m.skills.Activate(s.Name); err != nil {
			m.appendError(fmt.Sprintf("failed to activate skill %q: %v", s.Name, err))
			return nil
		}
		m.appendMuted(fmt.Sprintf("activated skill %q", s.Name))
		m.persistActiveSkills()
		m.refreshSkillsPane()
	}

	trimmedArgs := strings.TrimSpace(args)
	var prompt string
	if trimmedArgs != "" {
		prompt = trimmedArgs
	} else if strings.TrimSpace(m.activeGoal) != "" {
		prompt = fmt.Sprintf("Apply %s to the active goal: %s", s.Name, m.activeGoal)
	} else {
		prompt = fmt.Sprintf("Apply %s to the current workspace.", s.Name)
	}

	return m.startTurn(prompt)
}

func (m *bubbleModel) isSkillCommand(name string) bool {
	if m == nil || m.skills == nil {
		return false
	}
	name = cmdpolicy.CanonicalName(name)
	if cmdpolicy.Classify("/" + name).IsKnown() {
		return false
	}
	_, ok := m.skills.Lookup(name)
	return ok
}

func (m *bubbleModel) setActiveGoal(goal string) error {
	goal = strings.TrimSpace(goal)
	nextRunner := m.runner
	if m.runner != nil {
		runner, err := app.CloneConversationWithGoal(m.runner, goal)
		if err != nil {
			return err
		}
		nextRunner = runner
	}
	if binder, ok := m.todoStore.(tododomain.GoalBoundRepository); ok {
		snapshot, _, err := binder.BindGoal(m.ctx, goal)
		if err != nil {
			return fmt.Errorf("bind task plan to goal: %w", err)
		}
		if m.applyTodoSnapshot(snapshot) {
			m.requestRelayout()
		}
	}
	m.runner = nextRunner
	m.activeGoal = goal
	return nil
}

func (m *bubbleModel) clearConversation() {
	m.clearQueuedInputs()
	m.navMode = false
	m.focusedCellIndex = 0
	if m.conversation != nil {
		m.conversation.Reset()
	}
	m.conversationViewport = conversationViewportState{mode: viewportFollowing}
	m.agentHistory.Reset()
	m.ensureHistoryState().Reset()
	m.closeTranscriptOverlay()
	m.refreshViewport()
	m.appendMuted("conversation cleared")
}

// Resume command (/resume)

func (m *bubbleModel) handleResumeCommand(argument, rest string) tea.Cmd {
	if m.busy {
		m.appendError("cannot switch session while a turn is running")
		return nil
	}
	if m.sessions == nil {
		m.appendError("session service is unavailable")
		return nil
	}
	arg := strings.TrimSpace(rest)
	if arg == "" {
		arg = strings.TrimSpace(argument)
	}
	if strings.HasPrefix(strings.ToLower(arg), "session ") {
		arg = strings.TrimSpace(arg[len("session "):])
	} else if strings.EqualFold(arg, "session") {
		arg = ""
	}
	if arg == "" {
		m.openSessionResumePane()
		return nil
	}
	return m.resumeSession(arg)
}

func (m *bubbleModel) resumeSession(targetID string) tea.Cmd {
	targetID = strings.TrimSpace(targetID)
	if targetID == "" {
		m.appendError("session id cannot be empty")
		return nil
	}
	if m.busy {
		m.appendError("cannot switch session while a turn is running")
		return nil
	}
	if m.sessions == nil {
		m.appendError("session service is unavailable")
		return nil
	}

	if m.panes.bottom.has(sessionResumeViewID) {
		m.panes.bottom.remove(sessionResumeViewID)
	}
	if targetID == m.sessionID {
		m.appendMuted("already in session " + targetID)
		m.refreshViewport()
		m.requestRelayout()
		return nil
	}

	detail, ok := m.fetchSessionDetail(targetID)
	if !ok {
		return nil
	}

	m.saveOutgoingSession()
	m.restoreSessionControls(detail)
	m.restoreSessionSkills(detail)
	todoCmd := m.rebindSessionTodo(detail)
	m.rebindSessionAgents(detail.ID)
	m.reloadSessionConversation(detail)

	// Reconfigure runner
	m.reconfigureRunner()

	// Close session resume pane if open
	if m.panes.bottom.has(sessionResumeViewID) {
		m.panes.bottom.remove(sessionResumeViewID)
	}

	m.appendMuted("resumed session " + detail.ID)
	m.refreshViewport()
	m.requestRelayout()
	return todoCmd
}

// fetchSessionDetail loads the resume target ("latest" resolves within the
// current workspace first). Load failures are reported to the transcript; the
// bool reports whether a usable detail was found.
func (m *bubbleModel) fetchSessionDetail(targetID string) (*app.SessionDetail, bool) {
	var detail *app.SessionDetail
	var err error
	if strings.EqualFold(targetID, "latest") {
		detail, err = m.sessions.LatestDetail(m.ctx, m.workspaceKey)
		if err != nil || detail == nil {
			detail, err = m.sessions.LatestDetail(m.ctx, "")
		}
	} else {
		detail, err = m.sessions.LoadDetail(m.ctx, targetID, "")
	}
	if err != nil {
		m.appendError("failed to resume session: " + err.Error())
		return nil, false
	}
	if detail == nil {
		m.appendError("session not found")
		return nil, false
	}
	return detail, true
}

// saveOutgoingSession persists the controls and messages of the session being
// left; failures are reported but do not abort the switch.
func (m *bubbleModel) saveOutgoingSession() {
	if m.sessionID == "" {
		return
	}
	var activeSkills []string
	if m.skills != nil {
		activeSkills = m.skills.ActivatedList()
	}
	permMode := "ask"
	if m.service != nil {
		permMode = m.service.Mode().String()
	}
	effortStr := "auto"
	if m.reasoningEffort != "" {
		effortStr = string(m.reasoningEffort)
	}
	var currentMsgs []domain.Message
	if m.conversation != nil {
		currentMsgs = m.conversation.SnapshotMessages()
	}
	if err := m.sessions.SaveCurrent(m.ctx, app.SessionDetail{
		ID:                 m.sessionID,
		WorkspaceKey:       m.workspaceKey,
		PermissionMode:     permMode,
		ActiveSkills:       activeSkills,
		ActiveGoal:         m.activeGoal,
		AgentProfile:       m.agentProfile,
		ReasoningEffort:    effortStr,
		LowConcurrencyMode: m.lowConcurrencyMode.String(),
		Messages:           currentMsgs,
	}); err != nil {
		m.appendError(fmt.Sprintf("failed to save outgoing session %s: %v", m.sessionID, err))
	}
}

// restoreSessionControls applies the incoming session's identity, goal, and
// reasoning, low-concurrency, and permission-mode controls.
func (m *bubbleModel) restoreSessionControls(detail *app.SessionDetail) {
	m.sessionID = detail.ID
	m.activeGoal = detail.ActiveGoal
	if detail.AgentProfile != "" {
		m.agentProfile = detail.AgentProfile
	} else {
		m.agentProfile = "universal"
	}
	if detail.ReasoningEffort != "" {
		if effort, parseErr := domain.ParseReasoningEffort(detail.ReasoningEffort); parseErr == nil {
			m.applyReasoningPreference(effort, reasoningPreferenceSession)
		} else {
			m.applyReasoningPreference(domain.ReasoningDefault, reasoningPreferenceConfig)
			m.appendError(fmt.Sprintf("failed to restore reasoning effort %q: %v", detail.ReasoningEffort, parseErr))
		}
	} else {
		m.applyReasoningPreference(domain.ReasoningDefault, reasoningPreferenceConfig)
	}
	if detail.LowConcurrencyMode != "" {
		if setting, parseErr := modelconfig.ParseLowConcurrencySetting(detail.LowConcurrencyMode); parseErr == nil {
			m.lowConcurrencyMode = setting
		} else {
			m.lowConcurrencyMode = modelconfig.LowConcurrencyAuto
			m.appendError(fmt.Sprintf("failed to restore low-concurrency mode %q: %v", detail.LowConcurrencyMode, parseErr))
		}
	} else {
		m.lowConcurrencyMode = modelconfig.LowConcurrencyAuto
	}
	m.setPlanEnabled(false)
	if detail.PermissionMode != "" {
		if mode, parseErr := permission.ParseMode(detail.PermissionMode); parseErr == nil {
			if modeErr := m.setPermissionMode(mode); modeErr != nil {
				m.appendError(fmt.Sprintf("failed to restore permission mode: %v", modeErr))
			}
		} else {
			m.appendError(fmt.Sprintf("failed to restore permission mode %q: %v", detail.PermissionMode, parseErr))
		}
	} else if modeErr := m.setPermissionMode(permission.ModeAsk); modeErr != nil {
		m.appendError(fmt.Sprintf("failed to reset permission mode: %v", modeErr))
	}
}

// restoreSessionSkills resets outgoing session skills and activates the incoming
// session's saved skills, reporting per-skill failures without aborting the switch.
func (m *bubbleModel) restoreSessionSkills(detail *app.SessionDetail) {
	if m.skills == nil {
		return
	}
	m.skills.ResetActivated()
	for _, name := range detail.ActiveSkills {
		if err := m.skills.Activate(name); err != nil {
			m.appendError(fmt.Sprintf("failed to activate skill %q: %v", name, err))
		}
	}
}

type diffTabLoadedMsg struct {
	tab   diffpane.Tab
	gen   uint64
	files []diffpane.FileSummary
	err   error
}

type diffFullPatchLoadedMsg struct {
	path  string
	gen   uint64
	patch string
}

type artifactsLoadedMsg struct {
	workDir string
	gen     uint64
	entries []artifactpane.Entry
}

type todoStoreOpenedMsg struct {
	sessionID string
	store     tododomain.Repository
	err       error
}

func (m *bubbleModel) loadDiffTabAsync(tab diffpane.Tab, gen uint64) tea.Cmd {
	if tab == diffpane.TabPerTurn {
		var out []diffpane.FileSummary
		if m.historyState != nil {
			for _, cell := range m.historyState.Cells() {
				if pc, ok := cell.(*tuihistory.PatchCell); ok && pc != nil {
					path := pc.Summary
					if len(pc.Paths) > 0 {
						path = pc.Paths[0]
					}
					out = append(out, diffpane.FileSummary{Status: "M", Path: path, Additions: pc.Additions, Deletions: pc.Deletions, Patch: pc.Diff})
				}
			}
		}
		return func() tea.Msg { return diffTabLoadedMsg{tab: tab, gen: gen, files: out} }
	}
	workDir := m.workDir
	return func() tea.Msg {
		if tab == diffpane.TabCommits {
			entries, err := difflogic.LoadCommits(workspaceio.OSGitRunner{}, workDir, 8)
			if err != nil {
				return diffTabLoadedMsg{tab: tab, gen: gen, err: err}
			}
			out := make([]diffpane.FileSummary, 0, len(entries))
			for _, e := range entries {
				out = append(out, diffpane.FileSummary{Status: e.ShortHash, Path: e.Message, Patch: e.Stat})
			}
			return diffTabLoadedMsg{tab: tab, gen: gen, files: out}
		}
		entries, err := difflogic.LoadWorkingTree(workspaceio.OSGitRunner{}, workDir, 6, 24)
		if err != nil {
			return diffTabLoadedMsg{tab: tab, gen: gen, err: err}
		}
		out := make([]diffpane.FileSummary, 0, len(entries))
		for _, e := range entries {
			out = append(out, diffpane.FileSummary{Status: "M", Path: e.Path, Additions: e.Additions, Deletions: e.Deletions, Patch: e.Patch})
		}
		return diffTabLoadedMsg{tab: tab, gen: gen, files: out}
	}
}

func (m *bubbleModel) openDiffPaneAsync() tea.Cmd {
	if m.panes.bottom.has(diffViewID) {
		m.panes.bottom.remove(diffViewID)
		m.requestRelayout()
		return nil
	}
	workDir := m.workDir
	pv := &diffPaneView{
		loadTabAsync: m.loadDiffTabAsync,
		loadFullPatchAsync: func(path string, gen uint64) tea.Cmd {
			return func() tea.Msg {
				patch := difflogic.LoadFullPatch(workspaceio.OSGitRunner{}, workDir, path, 160, "… (diff truncated at 160 lines)")
				return diffFullPatchLoadedMsg{path: path, gen: gen, patch: patch}
			}
		},
		onComment: func(path, comment string) {
			m.appendPromptNote(fmt.Sprintf("Review feedback on %s: %s", path, comment))
		},
	}
	cmd := pv.switchTab(diffpane.TabWorkingTree)
	m.panes.bottom.push(pv)
	m.requestRelayout()
	return cmd
}

func (m *bubbleModel) updateDiffTabLoaded(msg diffTabLoadedMsg) {
	pv, _ := m.panes.bottom.find(diffViewID).(*diffPaneView)
	if pv == nil || pv.tab != msg.tab || pv.loadGen != msg.gen {
		return
	}
	pv.statusNote = ""
	if msg.err != nil {
		pv.files, pv.errorNote = nil, msg.err.Error()
	} else {
		pv.files, pv.errorNote = msg.files, ""
	}
	m.requestPaneRefresh()
}

func (m *bubbleModel) updateDiffFullPatchLoaded(msg diffFullPatchLoadedMsg) {
	pv, _ := m.panes.bottom.find(diffViewID).(*diffPaneView)
	if pv == nil || !pv.expanded || pv.loadGen != msg.gen || msg.patch == "" {
		return
	}
	for i := range pv.files {
		if pv.files[i].Path == msg.path {
			pv.files[i].Patch = msg.patch
			break
		}
	}
	m.requestPaneRefresh()
}

func (m *bubbleModel) openArtifactPaneAsync() tea.Cmd {
	if m.panes.bottom.has(artifactViewID) {
		m.panes.bottom.remove(artifactViewID)
		m.requestRelayout()
		return nil
	}
	workDir := m.workDir
	pv := &artifactPaneView{
		loadGen:    1,
		statusNote: "Scanning artifacts…",
		openEntry:  func(relPath string) error { return workspaceio.OpenArtifactFile(workDir, relPath) },
	}
	m.panes.bottom.push(pv)
	m.requestRelayout()
	return func() tea.Msg {
		found := workspaceio.DiscoverArtifacts(workDir, time.Now())
		entries := make([]artifactpane.Entry, 0, len(found))
		for _, f := range found {
			entries = append(entries, artifactpane.Entry{
				Name: f.Name, RelPath: f.RelPath, KindLabel: f.KindLabel,
				SizeLabel: f.SizeLabel, UpdatedAgo: f.UpdatedAgo, PreviewLine: f.PreviewLine,
			})
		}
		return artifactsLoadedMsg{workDir: workDir, gen: pv.loadGen, entries: entries}
	}
}

func (m *bubbleModel) updateArtifactsLoaded(msg artifactsLoadedMsg) {
	pv, _ := m.panes.bottom.find(artifactViewID).(*artifactPaneView)
	if pv == nil || pv.loadGen != msg.gen || m.workDir != msg.workDir {
		return
	}
	pv.entries, pv.showPreview, pv.statusNote, pv.selected, pv.scrollOffset = msg.entries, len(msg.entries) > 0, "", 0, 0
	m.requestPaneRefresh()
}

// rebindSessionTodo asynchronously opens the target session's TODO store; a
// failed or stale open leaves the previous store untouched.
func (m *bubbleModel) rebindSessionTodo(detail *app.SessionDetail) tea.Cmd {
	m.todoLifecycle = todoLifecycleState{}
	ctx, sessions, sessionID, goal := m.runtimeCtx(), m.sessions, detail.ID, detail.ActiveGoal
	if ctx == nil {
		ctx = context.Background()
	}
	return func() tea.Msg {
		store, err := sessions.OpenTodoStore(ctx, sessionID, goal)
		return todoStoreOpenedMsg{sessionID: sessionID, store: store, err: err}
	}
}

func (m *bubbleModel) updateTodoStoreOpened(msg todoStoreOpenedMsg) {
	if msg.sessionID != m.sessionID {
		return
	}
	if msg.err != nil {
		m.appendError(fmt.Sprintf("failed to open session TODO store: %v", msg.err))
		m.refreshViewport()
		return
	}
	if msg.store == nil {
		return
	}
	m.todoStore = msg.store
	if m.todoHandlerFactory != nil {
		handler := m.todoHandlerFactory(msg.store, msg.sessionID)
		if reg, ok := m.registry.(tool.Registrar); ok {
			if err := reg.Register(handler); err != nil {
				m.appendError(fmt.Sprintf("failed to register todo handler: %v", err))
			}
		}
	}
	m.applyTodoSnapshot(msg.store.Snapshot())
	m.requestRelayout()
}

// rebindSessionAgents repoints agent lifecycle state at the target session and
// resets the per-session activity projection.
func (m *bubbleModel) rebindSessionAgents(sessionID string) {
	if m.agents.Available() {
		m.agents = m.agents.ForSession(sessionID)
		m.agentSnapshot = m.agents.List()
	} else {
		m.agentSnapshot = nil
	}
	m.agentSnapshotGen++
	m.filteredSnapshot = nil
	m.filteredSnapshotOwner = ""
	m.filteredSnapshotGen = 0
	m.agentActivity = make(map[string]AgentActivity)
	m.agentHistory.Reset()
	m.activity = runtimeui.ActivityReady
	m.resetWorkspaceMentionCache()
}

// reloadSessionConversation replaces retained history and messages with the
// target session's conversation and returns the viewport to the live tail.
func (m *bubbleModel) reloadSessionConversation(detail *app.SessionDetail) {
	m.clearQueuedInputs()
	m.navMode = false
	m.focusedCellIndex = 0
	if m.conversation != nil {
		m.conversation.Reset()
		if len(detail.Messages) > 0 {
			m.conversation.SetMessages(detail.Messages)
		}
	}
	m.ensureHistoryState().Reset()
	m.loadInitialMessages(detail.Messages)
	m.conversationViewport = conversationViewportState{mode: viewportFollowing}
	m.closeTranscriptOverlay()
}

// Low concurrency command (/low)

func (m *bubbleModel) handleLowConcurrencyCommand(argument string) tea.Cmd {
	raw := strings.TrimSpace(argument)
	if raw == "" {
		m.openLowConcurrencyPane()
		return nil
	}
	if m.busy {
		m.appendError("cannot change low concurrency mode while a turn is running")
		return nil
	}

	next, err := modelconfig.ParseLowConcurrencySetting(raw)
	if err != nil {
		m.appendError(err.Error())
		return nil
	}
	return m.applyLowConcurrencySetting(next)
}

func (m *bubbleModel) applyLowConcurrencySetting(next modelconfig.LowConcurrencySetting) tea.Cmd {
	if m.busy {
		m.appendError("cannot change low concurrency mode while a turn is running")
		return nil
	}
	m.lowConcurrencyMode = next
	m.reconfigureRunner()
	effective := "off"
	if m.lowConcurrencyEffective() {
		effective = "on"
	}
	m.refreshViewport()
	return m.showTransientNotice(fmt.Sprintf("low concurrency · %s · effective %s", next, effective))
}

func (m *bubbleModel) lowConcurrencyEffective() bool {
	if strings.TrimSpace(m.activeModel) == "" {
		return false
	}
	if m.lowConcurrencyMode == modelconfig.LowConcurrencyOn {
		return true
	}
	if m.lowConcurrencyMode == modelconfig.LowConcurrencyOff {
		return false
	}
	providerName := strings.TrimSpace(m.activeProvider)
	if providerName == "" {
		providerName = modelconfig.DefaultOpenCodeName
	}
	provider, ok := m.providers[strings.ToLower(providerName)]
	baseURL := ""
	if ok {
		baseURL = provider.BaseURL
	}
	return modelconfig.IsProvider(modelconfig.DefaultOpenCodeName, providerName, baseURL) && modelcatalog.IsFreeModel(m.activeModel)
}

func (m *bubbleModel) showTransientNotice(text string) tea.Cmd {
	if m == nil {
		return nil
	}
	m.transientNoticeID++
	id := m.transientNoticeID
	m.transientNotice = strings.TrimSpace(text)
	m.refreshFrameLayout()
	return transientnotice.ExpireAfter(id, transientnotice.DefaultDuration)
}

// Model command (/model)

func (m *bubbleModel) selectModelDirect(modelID string) tea.Cmd {
	providerName := strings.TrimSpace(m.activeProvider)
	if providerName == "" {
		providerName = modelconfig.DefaultOpenCodeName
	}
	return m.beginModelSetup(providerName, modelID, !m.modelIDKnown(providerName, modelID))
}

func (m *bubbleModel) executeModelCommand(argument string) tea.Cmd {
	switch arg := strings.TrimSpace(argument); arg {
	case "add":
		if !m.panes.bottom.has(providerViewID) {
			m.pushProviderPane(newProviderPaneView())
			m.requestRelayout()
		}
		return nil
	case "free":
		if !m.panes.bottom.has(providerViewID) {
			m.pushProviderPane(newProviderPaneViewWithPreset(modelconfig.DefaultOpenCodeName))
			m.requestRelayout()
		}
		return nil
	case "", "select":
		return m.openModelSetupPane()
	default:
		return m.selectModelDirect(arg)
	}
}

// Provider command (/provider)

func (m *bubbleModel) executeProviderCommand(line, rawName string) tea.Cmd {
	cmdLine := strings.TrimSpace(strings.TrimPrefix(line, "/"))
	cmdLine = strings.TrimSpace(strings.TrimPrefix(cmdLine, rawName))
	fields := strings.Fields(cmdLine)
	subCmd, preset := "", ""
	if len(fields) > 0 {
		subCmd = fields[0]
	}
	if len(fields) > 1 {
		preset = fields[1]
	}
	if subCmd == "add" {
		if !m.panes.bottom.has(providerViewID) {
			if preset != "" {
				m.pushProviderPane(newProviderPaneViewWithPreset(preset))
			} else {
				m.pushProviderPane(newProviderPaneView())
			}
			m.requestRelayout()
		}
		return nil
	}
	if subCmd == "" || subCmd == "select" {
		if !m.panes.bottom.has(providerSelectViewID) {
			m.panes.bottom.push(newProviderSelectPaneView(m))
			m.requestRelayout()
		}
		return nil
	}
	if subCmd == "list" {
		m.appendProviderList()
		return nil
	}
	for name := range m.providers {
		if strings.EqualFold(name, subCmd) {
			return m.beginProviderSelect(name)
		}
	}
	if p := modelconfig.LookupPreset(subCmd); p != nil {
		if !m.panes.bottom.has(providerViewID) {
			m.pushProviderPane(newProviderPaneViewWithPreset(p.ID))
			m.requestRelayout()
		}
		return nil
	}
	m.appendLine(mutedStyle.Render(fmt.Sprintf("unknown provider %q; try /provider, /provider list, or /provider add", subCmd)))
	m.refreshViewport()
	return nil
}

func (m *bubbleModel) appendProviderList() {
	entries := providerdomain.BuildSelectionEntries(m.providers, m.activeProvider)
	if len(m.providers) == 0 {
		m.appendLine(mutedStyle.Render("No providers configured yet. Use /provider to see supported providers."))
	} else {
		m.appendLine(brandStyle.Render("Configured Providers:"))
		for _, entry := range entries {
			if entry.Kind != providerdomain.SelectionConfigured {
				continue
			}
			tags := ""
			if entry.IsActive {
				tags += " " + successStyle.Render("[active]")
				if m.activeModel != "" {
					tags += mutedStyle.Render(" · " + m.activeModel)
				}
			}
			if entry.IsFree {
				tags += " " + successStyle.Render("[free]")
			}
			if entry.NeedsKey {
				tags += " " + warningStyle.Render("[needs key]")
			}
			m.appendLine(fmt.Sprintf("  • %s: %s%s", entry.DisplayName, entry.BaseURL, tags))
		}
		if m.activeModel != "" {
			m.appendLine(mutedStyle.Render(fmt.Sprintf("Active model: %s", m.activeModel)))
		}
	}
	m.refreshViewport()
}

// Skills commands (/skills)

func (m *bubbleModel) openSkillsPane() tea.Cmd {
	if m.skills == nil || len(m.skills.List()) == 0 {
		m.appendNoSkillsDiscovered()
		return nil
	}
	if !m.panes.bottom.has(skillsViewID) {
		m.panes.bottom.push(&skillsPaneView{})
	}
	m.requestRelayout()
	return nil
}

func (m *bubbleModel) toggleSkillsPane() tea.Cmd {
	if m.panes.bottom.has(skillsViewID) {
		m.panes.bottom.remove(skillsViewID)
		m.requestRelayout()
		return nil
	}
	return m.openSkillsPane()
}

func (m *bubbleModel) handleSkillsCommand(argument string, parts []string) tea.Cmd {
	trimmedArg := strings.TrimSpace(argument)
	if m.skills == nil || len(m.skills.List()) == 0 {
		m.appendNoSkillsDiscovered()
		return nil
	}
	switch trimmedArg {
	case "":
		return m.openSkillsPane()
	case "active":
		return m.skillsActiveList()
	case "check", "verify":
		return m.skillsLockStatus()
	case "lock":
		return m.skillsLockGenerate()
	case "toggle":
		return m.skillsToggle(parts)
	case "deactivate", "disable", "remove", "off":
		return m.skillsDeactivate(trimmedArg, parts)
	}
	target := trimmedArg
	if (trimmedArg == "activate" || trimmedArg == "enable" || trimmedArg == "on") && len(parts) >= 3 {
		target = strings.TrimSpace(parts[2])
	}
	return m.skillsActivate(target)
}

// appendNoSkillsDiscovered reports the empty-discovery state shared by bare
// /skills and the skills pane opener.
func (m *bubbleModel) appendNoSkillsDiscovered() {
	m.appendLine("No agent skills discovered.")
	m.appendLine(fmt.Sprintf("Place skills in %s or .protonman/skills/ (with PROTONMAN_TRUST_PROJECT=1).", app.DefaultDisplayPaths().UserSkills))
	m.refreshViewport()
}

// skillsActiveList implements /skills active.
func (m *bubbleModel) skillsActiveList() tea.Cmd {
	active := m.skills.ActivatedList()
	if len(active) == 0 {
		m.appendLine("No active agent skills in this session.")
		m.appendLine("Activate skills using /skills <name> or the skill tool.")
	} else {
		m.appendLine(fmt.Sprintf("Active Agent Skills (%d):", len(active)))
		for _, name := range active {
			m.appendLine(fmt.Sprintf("  [x] %s", name))
		}
	}
	m.refreshViewport()
	return nil
}

// projectLockPath resolves the project skill lockfile location, falling back
// to the workspace root when no project lock is registered.
func (m *bubbleModel) projectLockPath() string {
	if lockPath := m.skills.ProjectLockPath(); lockPath != "" {
		return lockPath
	}
	return filepath.Join(m.workDir, skill.LockFileName)
}

// projectScopedSkills lists discovered skills bound to the current project.
func (m *bubbleModel) projectScopedSkills() []skill.Skill {
	projectSkills := make([]skill.Skill, 0)
	for _, s := range m.skills.List() {
		if s.Scope == skill.ScopeProject {
			projectSkills = append(projectSkills, s)
		}
	}
	return projectSkills
}

// skillsLockStatus implements /skills check|verify.
func (m *bubbleModel) skillsLockStatus() tea.Cmd {
	lockPath := m.projectLockPath()
	lock, err := skill.ReadLockFile(lockPath)
	if err != nil || len(lock.Skills) == 0 {
		m.appendLine(fmt.Sprintf("No project skill lock found (%s).", lockPath))
		m.appendLine("Use /skills lock to generate a lockfile for project skills.")
		m.refreshViewport()
		return nil
	}

	projectSkills := m.projectScopedSkills()
	report := skill.VerifyProjectSkills(lock, projectSkills)
	report.LockPath = lockPath
	m.skills.SetProjectLock(lockPath, &report)

	m.appendLine(fmt.Sprintf("Project Skill Lock (%s):", report.LockPath))
	verified, drifted, missing, unlocked := report.Summary()
	m.appendLine(fmt.Sprintf("  Summary: %d verified, %d drifted, %d missing, %d unlocked", verified, drifted, missing, unlocked))
	for _, res := range report.Results {
		switch res.Status {
		case skill.LockStatusVerified:
			m.appendLine(fmt.Sprintf("  [verified] %s (%s)", res.Name, shortHash(res.ComputedHash)))
		case skill.LockStatusDrifted:
			m.appendError(fmt.Sprintf("  [drifted]  %s: expected %s, got %s", res.Name, shortHash(res.ExpectedHash), shortHash(res.ComputedHash)))
		case skill.LockStatusMissing:
			m.appendError(fmt.Sprintf("  [missing]  %s: expected %s (not on disk)", res.Name, shortHash(res.ExpectedHash)))
		case skill.LockStatusUnlocked:
			m.appendLine(fmt.Sprintf("  [unlocked] %s: on disk but not locked", res.Name))
		}
	}
	if report.IsClean() {
		m.appendLine("All locked skills verified cleanly.")
	}
	m.refreshViewport()
	return nil
}

// skillsLockGenerate implements /skills lock.
func (m *bubbleModel) skillsLockGenerate() tea.Cmd {
	projectSkills := m.projectScopedSkills()
	if len(projectSkills) == 0 {
		m.appendError("No project skills found to lock. Only project-scoped skills can be locked.")
		m.refreshViewport()
		return nil
	}

	lockPath := m.projectLockPath()
	existingLock, _ := skill.ReadLockFile(lockPath)
	newLock, err := skill.GenerateProjectLock(projectSkills, &existingLock)
	if err != nil {
		m.appendError(fmt.Sprintf("generate project skill lock: %v", err))
		m.refreshViewport()
		return nil
	}

	if err := skill.WriteLockFile(lockPath, newLock); err != nil {
		m.appendError(fmt.Sprintf("write project skill lock: %v", err))
		m.refreshViewport()
		return nil
	}

	report := skill.VerifyProjectSkills(newLock, projectSkills)
	report.LockPath = lockPath
	m.skills.SetProjectLock(lockPath, &report)

	m.appendLine(fmt.Sprintf("Locked %d project skill(s) to %s.", len(newLock.Skills), lockPath))
	m.refreshViewport()
	return nil
}

// skillsToggle implements /skills toggle <name>.
func (m *bubbleModel) skillsToggle(parts []string) tea.Cmd {
	if len(parts) < 3 || strings.TrimSpace(parts[2]) == "" {
		m.appendError("usage: /skills toggle <name>")
		m.refreshViewport()
		return nil
	}
	target := strings.TrimSpace(parts[2])
	active, err := m.skills.Toggle(target)
	if err != nil {
		m.appendError(err.Error())
		m.refreshViewport()
		return nil
	}
	m.persistActiveSkills()
	m.refreshSkillsPane()
	state := "deactivated"
	box := "[ ]"
	if active {
		state = "activated"
		box = "[x]"
	}
	m.appendLine(fmt.Sprintf("%s Skill %q %s.", box, target, state))
	m.refreshViewport()
	return nil
}

// skillsDeactivate implements the /skills deactivation verbs; verb is the
// user-typed subcommand used in the usage message.
func (m *bubbleModel) skillsDeactivate(verb string, parts []string) tea.Cmd {
	if len(parts) < 3 || strings.TrimSpace(parts[2]) == "" {
		m.appendError(fmt.Sprintf("usage: /skills %s <name>", verb))
		m.refreshViewport()
		return nil
	}
	target := strings.TrimSpace(parts[2])
	if _, ok := m.skills.Lookup(target); !ok {
		m.appendError(fmt.Sprintf("skill %q not found; try /skills to list available skills", target))
		m.refreshViewport()
		return nil
	}
	if !m.skills.IsActivated(target) {
		m.appendLine(fmt.Sprintf("[ ] Skill %q is not active.", target))
		m.refreshViewport()
		return nil
	}
	m.skills.Deactivate(target)
	m.persistActiveSkills()
	m.refreshSkillsPane()
	m.appendLine(fmt.Sprintf("[ ] Skill %q deactivated.", target))
	m.refreshViewport()
	return nil
}

// skillsActivate activates the named skill (or activation-verb target) and
// lists its bundled resources.
func (m *bubbleModel) skillsActivate(target string) tea.Cmd {
	s, ok := m.skills.Lookup(target)
	if !ok {
		m.appendError(fmt.Sprintf("skill %q not found; try /skills to list available skills", target))
		m.refreshViewport()
		return nil
	}
	if m.skills.IsActivated(s.Name) {
		m.appendLine(fmt.Sprintf("[x] Skill %q is already active. Use /skills toggle %s to deactivate.", s.Name, s.Name))
		m.refreshViewport()
		return nil
	}
	if err := m.skills.Activate(s.Name); err != nil {
		m.appendError(err.Error())
		m.refreshViewport()
		return nil
	}
	m.persistActiveSkills()
	m.refreshSkillsPane()
	m.appendLine(fmt.Sprintf("[x] Activated skill %s [%s]: %s", s.Name, s.Scope, s.Description))
	if len(s.Resources) > 0 {
		if len(s.Resources) <= 5 {
			m.appendLine("Bundled resources:")
			for _, r := range s.Resources {
				m.appendLine("  - " + r)
			}
		} else {
			m.appendLine(fmt.Sprintf("Bundled resources: %s and %d more", strings.Join(s.Resources[:3], ", "), len(s.Resources)-3))
		}
	}
	m.refreshViewport()
	return nil
}

// refreshSkillsPane reloads the skills picker after activation changes.
func (m *bubbleModel) refreshSkillsPane() {
	if view, _ := m.panes.bottom.find(skillsViewID).(*skillsPaneView); view != nil {
		_ = view.refreshItems(newPaneRenderContext(m))
	}
}

// Tool call commands (/call)

func (m *bubbleModel) startCall(parts []string) tea.Cmd {
	if len(parts) < 2 || strings.TrimSpace(parts[1]) == "" {
		m.appendError("usage: /call <tool> <json>")
		m.refreshViewport()
		return nil
	}
	arguments := "{}"
	if len(parts) == 3 && strings.TrimSpace(parts[2]) != "" {
		arguments = parts[2]
	}
	m.nextID++
	call, err := tool.NewCall(fmt.Sprintf("bubble-%d", m.nextID), strings.TrimSpace(parts[1]), []byte(arguments))
	if err != nil {
		m.appendError(err.Error())
		m.refreshViewport()
		return nil
	}
	return m.startTool(call)
}

func (m *bubbleModel) startBash(command string) tea.Cmd {
	m.nextID++
	payload := fmt.Sprintf(`{"command":%q}`, command)
	call, err := tool.NewCall(fmt.Sprintf("bubble-%d", m.nextID), "bash", []byte(payload))
	if err != nil {
		m.appendError(err.Error())
		m.refreshViewport()
		return nil
	}
	return m.startTool(call)
}

func (m *bubbleModel) persistActiveSkills() {
	if m == nil || m.skills == nil {
		return
	}
	if m.application == (app.Services{}) {
		return
	}
	active := m.skills.ActivatedList()
	slices.Sort(active)
	if err := m.application.SaveActiveSkills(m.workDir, active); err != nil {
		m.appendError(fmt.Sprintf("Failed to save active skills: %v", err))
	}
}

func shortHash(h string) string {
	return strutil.ShortHash(h)
}
