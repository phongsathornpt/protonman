//go:build desktop_mygo

package mygoui

import (
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

const (
	defaultSidebarWidth  = float32(236)
	minSidebarWidth      = float32(180)
	maxSidebarWidth      = float32(360)
	defaultRightBarWidth = float32(360)
	minRightBarWidth     = float32(280)
	maxRightBarWidth     = float32(640)
	minConversationWidth = float32(420)
	maxDraftAttachments  = 8
)

type questionDraft struct {
	Step      int
	Answers   []string
	Questions []string
	OtherText *ui.Signal[string]
	Collapsed bool
}

type cachedBitmap struct {
	src ui.ImageSource
	w   float32
	h   float32
}

type memoryEntry struct {
	k string
	v string
}

type composerDraftCarry struct {
	fromKey       string
	targetAgentID string
}

type appStore struct {
	ctrl        desktopview.RuntimeController
	termSvc     *terminalservice.Terminals
	pickImages  func() ([]string, error)
	pickFolders func() ([]string, error)
	openURL     func(string)
	quitApp     func()

	mu                        sync.Mutex
	ctx                       *ui.Context
	expandedProjIDs           map[string]bool
	expandedInit              bool
	showAllProjIDs            map[string]bool
	draftsBySession           map[string]string
	draftAttachmentsBySession map[string][]desktopstate.AttachmentState
	draftDigestsByID          map[string]string
	ownedTempFiles            map[string]bool
	draftErrorBySession       map[string]string
	questionDrafts            map[string]*questionDraft
	openToolIDs               map[string]bool
	userClosedRightBar        map[string]bool
	authMethodBusy            map[string]string
	imageCache                map[string]cachedBitmap
	thumbCache                map[string]cachedBitmap
	thumbOrder                []string
	thumbLoading              map[string]bool
	thumbFailed               map[string]bool
	lastSessionKey            string
	pendingNewSession         bool
	pendingSawCreating        bool
	pendingBaseSessionID      string
	pendingBaseAgentID        string
	pendingSwitchAgentID      string
	pendingSwitchProjID       string
	pendingDraftCarry         *composerDraftCarry
	projModalGen              uint64
	remotePickerGen           uint64
	holdTimeline              func()

	// Fine-grained reactive signals consumed directly by views.
	vm                    *ui.Signal[model.ViewModel]
	themeName             *ui.Signal[string]
	osDark                *ui.Signal[bool]
	tokens                *ui.Memo[CatppuccinTokens]
	sidebarWidth          *ui.Signal[float32]
	rightBarWidth         *ui.Signal[float32]
	sidebarCollapsed      *ui.Signal[bool]
	projectsCollapsed     *ui.Signal[bool]
	pinnedCollapsed       *ui.Signal[bool]
	rightBarOpen          *ui.Signal[bool]
	rightBarTab           *ui.Signal[string]
	rightBarExpanded      *ui.Signal[bool]
	wsMemory              *ui.Signal[[]memoryEntry]
	glMemory              *ui.Signal[[]memoryEntry]
	searchOpen            *ui.Signal[bool]
	searchFocusPending    *ui.Signal[bool]
	searchQuery           *ui.Signal[string]
	filterMode            *ui.Signal[string]
	agentFilter           *ui.Signal[string]
	showAllSessions       *ui.Signal[bool]
	renamingSessionID     *ui.Signal[string]
	renamingDraft         *ui.Signal[string]
	confirmDeleteID       *ui.Signal[string]
	timelineLimit         *ui.Signal[int]
	timelineOffset        *ui.Signal[int]
	timelineFollow        *ui.Signal[bool]
	scrollBottomTick      *ui.Signal[int]
	activeView            *ui.Signal[string]
	composerText          *ui.Signal[string]
	composerError         *ui.Signal[string]
	composerDragOver      *ui.Signal[bool]
	composerFocused       *ui.Signal[bool]
	composerFocusPending  *ui.Signal[bool]
	composerMenu          *ui.Signal[string]
	agentPickerOpen       *ui.Signal[bool]
	agentPickerIndex      *ui.Signal[int]
	pendingAgentSwitchSig *ui.Signal[string]
	modelPickerOpen       *ui.Signal[bool]
	modelPickerQuery      *ui.Signal[string]
	modelPickerIndex      *ui.Signal[int]
	suggestOpen           *ui.Signal[bool]
	suggestQuery          *ui.Signal[string]
	suggestMode           *ui.Signal[string] // "" | "@" | "/"
	suggestIndex          *ui.Signal[int]
	requestedSubagents    *ui.Signal[[]string]
	questionStep          *ui.Signal[int]
	activeTerminalID      *ui.Signal[string]
	termFocusPending      *ui.Signal[bool]
	termFocused           *ui.Signal[bool]
	confirmTermAction     *ui.Signal[string]
	termHost              *terminalHost
	cmdPalette            *command.State
	modal                 *ui.Signal[string]
	modalOpen             *ui.Signal[bool]
	settingsTab           *ui.Signal[string]
	agentsSubTab          *ui.Signal[string]
	permSubTab            *ui.Signal[string]
	settingsDetailKind    *ui.Signal[string]
	settingsDetailID      *ui.Signal[string]
	settingsPreset        *ui.Signal[string]
	settingsDirty         *ui.Signal[bool]
	settingsDirtyBar      *ui.Signal[bool]
	settingsPendingNav    *ui.Signal[string]
	modalProjectID        *ui.Signal[string]
	confirmRemoveProj     *ui.Signal[string]
	confirmDeleteMCP      *ui.Signal[string]
	confirmDeleteProv     *ui.Signal[string]
	confirmDeleteAgent    *ui.Signal[string]
	modalNotice           *ui.Signal[string]
	modalError            *ui.Signal[string]
	confirmUpdateBusy     *ui.Signal[bool]
	updateBusySessions    *ui.Signal[int]
	updateBusyTerms       *ui.Signal[int]
	imageID               *ui.Signal[string]
	imageZoom             *ui.Signal[int]
	imageRotate           *ui.Signal[int]
	remotePicker          *ui.Signal[*model.RemotePickerView]
	hostID                *ui.Signal[string]
	expandedProjID        *ui.Signal[string]
	projectCollapsed      *ui.Signal[bool]
	authAgentID           *ui.Signal[string]
	revision              *ui.Signal[int]
	toolRev               *ui.Signal[int]
	thumbRev              *ui.Signal[int]
	providerSaving        *ui.Signal[bool]
	providerSaved         *ui.Signal[bool]
	providerErr           *ui.Signal[string]
	permSaving            *ui.Signal[bool]
	permErr               *ui.Signal[string]
	permRulesInit         string
	permRulesDraft        *ui.Signal[[]controller.PermissionRuleSnapshot]
	profileSaving         *ui.Signal[bool]
	profileErr            *ui.Signal[string]
	mcpErr                *ui.Signal[string]
	remotePickerErr       *ui.Signal[string]

	// Agent runtime editor draft signals.
	agentInitKey        string
	agentIDDraft        *ui.Signal[string]
	agentNewName        *ui.Signal[string]
	agentNewCommand     *ui.Signal[string]
	agentNewArgs        *ui.Signal[string]
	agentNewEnv         *ui.Signal[string]
	agentAuthDraft      *ui.Signal[string]
	agentEnabledDraft   *ui.Signal[bool]
	agentAutoStartDraft *ui.Signal[bool]
	agentIDFieldErr     *ui.Signal[string]
	agentCmdFieldErr    *ui.Signal[string]
	agentSaving         *ui.Signal[bool]

	// Profile settings draft signals.
	profInitKey        string
	profEnabledDraft   *ui.Signal[bool]
	profProfileDraft   *ui.Signal[string]
	profRuntimeDraft   *ui.Signal[string]
	profReasoningDraft *ui.Signal[string]
	profSubRuntimes    []*ui.Signal[string]
	profSubModels      []*ui.Signal[string]
	profSubReasons     []*ui.Signal[string]

	// Project settings modal draft state.
	projInitDone        string
	projNameDraft       *ui.Signal[string]
	projNewFolderPath   *ui.Signal[string]
	projFolders         []userstores.ProjectFolderSettings
	projBaselineName    string
	projBaselineFolders []userstores.ProjectFolderSettings
	projRev             *ui.Signal[int]
}

func newAppStore(ctrl desktopview.RuntimeController, initialTheme string, termSvc *terminalservice.Terminals) *appStore {
	if initialTheme == "" {
		initialTheme = "mocha"
	}
	themeSig := ui.NewSignal(desktopview.NormalizeTheme(initialTheme))
	osDarkSig := ui.NewSignal(true)
	pal := command.NewState()
	pal.Label = "Command Palette"
	pal.Placeholder = "Search commands, views, settings, themes…"
	pal.EmptyText = "No matching commands"

	st := &appStore{
		ctrl:                      ctrl,
		termSvc:                   termSvc,
		expandedProjIDs:           make(map[string]bool),
		showAllProjIDs:            make(map[string]bool),
		draftsBySession:           make(map[string]string),
		draftAttachmentsBySession: make(map[string][]desktopstate.AttachmentState),
		draftDigestsByID:          make(map[string]string),
		ownedTempFiles:            make(map[string]bool),
		draftErrorBySession:       make(map[string]string),
		questionDrafts:            make(map[string]*questionDraft),
		openToolIDs:               make(map[string]bool),
		userClosedRightBar:        make(map[string]bool),
		authMethodBusy:            make(map[string]string),
		imageCache:                make(map[string]cachedBitmap),
		thumbCache:                make(map[string]cachedBitmap),
		thumbLoading:              make(map[string]bool),
		thumbFailed:               make(map[string]bool),
		vm:                        ui.NewSignalFunc(model.ViewModel{}, nil),
		themeName:                 themeSig,
		osDark:                    osDarkSig,
		sidebarWidth:              ui.NewSignal(defaultSidebarWidth),
		rightBarWidth:             ui.NewSignal(defaultRightBarWidth),
		sidebarCollapsed:          ui.NewSignal(false),
		projectsCollapsed:         ui.NewSignal(false),
		pinnedCollapsed:           ui.NewSignal(false),
		rightBarOpen:              ui.NewSignal(false),
		rightBarTab:               ui.NewSignal("overview"),
		rightBarExpanded:          ui.NewSignal(false),
		wsMemory:                  ui.NewSignalFunc([]memoryEntry(nil), nil),
		glMemory:                  ui.NewSignalFunc([]memoryEntry(nil), nil),
		searchOpen:                ui.NewSignal(false),
		searchFocusPending:        ui.NewSignal(false),
		searchQuery:               ui.NewSignal(""),
		filterMode:                ui.NewSignal("all"),
		agentFilter:               ui.NewSignal(""),
		showAllSessions:           ui.NewSignal(false),
		renamingSessionID:         ui.NewSignal(""),
		renamingDraft:             ui.NewSignal(""),
		confirmDeleteID:           ui.NewSignal(""),
		timelineLimit:             ui.NewSignal(desktopview.DefaultTimelinePageSize),
		timelineOffset:            ui.NewSignal(0),
		timelineFollow:            ui.NewSignal(true),
		scrollBottomTick:          ui.NewSignal(0),
		activeView:                ui.NewSignal("home"),
		composerText:              ui.NewSignal(""),
		composerError:             ui.NewSignal(""),
		composerDragOver:          ui.NewSignal(false),
		composerFocused:           ui.NewSignal(false),
		composerFocusPending:      ui.NewSignal(false),
		composerMenu:              ui.NewSignal(""),
		agentPickerOpen:           ui.NewSignal(false),
		agentPickerIndex:          ui.NewSignal(0),
		pendingAgentSwitchSig:     ui.NewSignal(""),
		modelPickerOpen:           ui.NewSignal(false),
		modelPickerQuery:          ui.NewSignal(""),
		modelPickerIndex:          ui.NewSignal(0),
		suggestOpen:               ui.NewSignal(false),
		suggestQuery:              ui.NewSignal(""),
		suggestMode:               ui.NewSignal(""),
		suggestIndex:              ui.NewSignal(0),
		requestedSubagents:        ui.NewSignalFunc([]string(nil), equalStringSlices),
		questionStep:              ui.NewSignal(0),
		activeTerminalID:          ui.NewSignal(""),
		termFocusPending:          ui.NewSignal(false),
		termFocused:               ui.NewSignal(false),
		confirmTermAction:         ui.NewSignal(""),
		cmdPalette:                pal,
		modal:                     ui.NewSignal(""),
		modalOpen:                 ui.NewSignal(false),
		settingsTab:               ui.NewSignal("general"),
		agentsSubTab:              ui.NewSignal("runtimes"),
		permSubTab:                ui.NewSignal("policy"),
		settingsDetailKind:        ui.NewSignal(""),
		settingsDetailID:          ui.NewSignal(""),
		settingsPreset:            ui.NewSignal(""),
		settingsDirty:             ui.NewSignal(false),
		settingsDirtyBar:          ui.NewSignal(false),
		settingsPendingNav:        ui.NewSignal(""),
		modalProjectID:            ui.NewSignal(""),
		confirmRemoveProj:         ui.NewSignal(""),
		confirmDeleteMCP:          ui.NewSignal(""),
		confirmDeleteProv:         ui.NewSignal(""),
		confirmDeleteAgent:        ui.NewSignal(""),
		modalNotice:               ui.NewSignal(""),
		modalError:                ui.NewSignal(""),
		confirmUpdateBusy:         ui.NewSignal(false),
		updateBusySessions:        ui.NewSignal(0),
		updateBusyTerms:           ui.NewSignal(0),
		imageID:                   ui.NewSignal(""),
		imageZoom:                 ui.NewSignal(100),
		imageRotate:               ui.NewSignal(0),
		remotePicker:              ui.NewSignalFunc[*model.RemotePickerView](nil, nil),
		hostID:                    ui.NewSignal(controller.ProtonmanAgentID),
		expandedProjID:            ui.NewSignal(""),
		projectCollapsed:          ui.NewSignal(false),
		authAgentID:               ui.NewSignal(controller.ProtonmanAgentID),
		revision:                  ui.NewSignal(0),
		toolRev:                   ui.NewSignal(0),
		thumbRev:                  ui.NewSignal(0),
		providerSaving:            ui.NewSignal(false),
		providerSaved:             ui.NewSignal(false),
		providerErr:               ui.NewSignal(""),
		permSaving:                ui.NewSignal(false),
		permErr:                   ui.NewSignal(""),
		permRulesDraft:            ui.NewSignalFunc[[]controller.PermissionRuleSnapshot](nil, nil),
		profileSaving:             ui.NewSignal(false),
		profileErr:                ui.NewSignal(""),
		mcpErr:                    ui.NewSignal(""),
		remotePickerErr:           ui.NewSignal(""),
		agentIDDraft:              ui.NewSignal(""),
		agentNewName:              ui.NewSignal(""),
		agentNewCommand:           ui.NewSignal(""),
		agentNewArgs:              ui.NewSignal(""),
		agentNewEnv:               ui.NewSignal(""),
		agentAuthDraft:            ui.NewSignal(""),
		agentEnabledDraft:         ui.NewSignal(true),
		agentAutoStartDraft:       ui.NewSignal(false),
		agentIDFieldErr:           ui.NewSignal(""),
		agentCmdFieldErr:          ui.NewSignal(""),
		agentSaving:               ui.NewSignal(false),
		profEnabledDraft:          ui.NewSignal(true),
		profProfileDraft:          ui.NewSignal("universal"),
		profRuntimeDraft:          ui.NewSignal(controller.ProtonmanAgentID),
		profReasoningDraft:        ui.NewSignal("auto"),
		projNameDraft:             ui.NewSignal(""),
		projNewFolderPath:         ui.NewSignal(""),
		projRev:                   ui.NewSignal(0),
	}
	st.tokens = ui.NewMemo(func() CatppuccinTokens {
		return resolveTokens(themeSig.Get(), osDarkSig.Get())
	})
	st.termHost = newTerminalHost(termSvc, ctrl)
	return st
}

func (s *appStore) bindContext(c *ui.Context) {
	s.mu.Lock()
	s.ctx = c
	s.mu.Unlock()
	if c != nil {
		s.openURL = c.OpenURL
		applyWindowTheme(c, s.themeName.Peek())
	}
}

func (s *appStore) post(fn func()) {
	s.mu.Lock()
	c := s.ctx
	s.mu.Unlock()
	if c != nil {
		c.Post(fn)
		return
	}
	fn()
}

// runAsync runs work off the UI thread when bound to a live window context and
// invokes onDone back on the UI thread. In headless unit tests (ctx == nil) it
// runs inline to stay deterministic and race-free.
func (s *appStore) runAsync(work func() error, onDone func(error)) {
	s.mu.Lock()
	c := s.ctx
	s.mu.Unlock()
	if c == nil {
		err := work()
		if onDone != nil {
			onDone(err)
		}
		return
	}
	go func() {
		err := work()
		if onDone != nil {
			c.Post(func() { onDone(err) })
		}
	}()
}

func (s *appStore) notify() {
	s.post(func() {
		s.syncNow()
	})
}

func (s *appStore) activeDraftKey(snap controller.Snapshot) string {
	agent := strings.TrimSpace(snap.State.ActiveAgentID)
	if agent == "" {
		agent = controller.ProtonmanAgentID
	}
	sid := strings.TrimSpace(snap.State.ActiveSessionID)
	if sid == "" {
		return agent + "::new"
	}
	return agent + "::" + sid
}

func (s *appStore) syncNow() {
	if s.ctrl == nil {
		return
	}
	snap := s.ctrl.Snapshot()
	s.mu.Lock()
	if !s.expandedInit {
		if len(snap.ExpandedProjects) > 0 {
			for _, id := range snap.ExpandedProjects {
				s.expandedProjIDs[id] = true
			}
			s.expandedInit = true
		} else if initial := desktopview.ResolveExpandedProjID(snap, s.hostID.Peek(), s.expandedProjID.Peek(), false); initial != "" {
			s.expandedProjIDs[initial] = true
			s.expandedInit = true
		}
	}
	if snap.Theme != "" && s.themeName.Peek() == "" {
		s.themeName.Set(desktopview.NormalizeTheme(snap.Theme))
	}
	var readyAgentID, readyProjID string
	var failedSwitchToast string
	var authSwitchAgentID, authSwitchAgentName string
	clearPendingSig := false
	if s.pendingSwitchAgentID != "" {
		target := s.pendingSwitchAgentID
		var found *controller.CLIAgentSnapshot
		for i := range snap.CLIAgents {
			if snap.CLIAgents[i].ID == target {
				found = &snap.CLIAgents[i]
				break
			}
		}
		if found == nil || !found.Enabled {
			s.pendingSwitchAgentID = ""
			s.pendingSwitchProjID = ""
			s.pendingDraftCarry = nil
			clearPendingSig = true
			failedSwitchToast = "Selected agent is no longer available"
		} else {
			switch found.State {
			case "connected":
				readyAgentID = target
				readyProjID = s.pendingSwitchProjID
				s.pendingSwitchAgentID = ""
				s.pendingSwitchProjID = ""
				clearPendingSig = true
			case "auth_required":
				authSwitchAgentID = found.ID
				authSwitchAgentName = found.DisplayName
				s.pendingSwitchAgentID = ""
				s.pendingSwitchProjID = ""
				s.pendingDraftCarry = nil
				clearPendingSig = true
			case "failed", "missing":
				reason := model.NonEmpty(found.Error, model.AgentStateLabel(found.State))
				failedSwitchToast = found.DisplayName + " unavailable: " + reason
				s.pendingSwitchAgentID = ""
				s.pendingSwitchProjID = ""
				s.pendingDraftCarry = nil
				clearPendingSig = true
			}
		}
	}
	if clearPendingSig {
		s.mu.Unlock()
		s.pendingAgentSwitchSig.Set("")
		if readyAgentID != "" {
			s.newSessionInProject(readyProjID, readyAgentID)
			return
		}
		if authSwitchAgentID != "" {
			s.showToast("Sign in required for " + authSwitchAgentName)
			s.openAgentDetail(authSwitchAgentID)
			return
		}
		if failedSwitchToast != "" {
			s.showToast(failedSwitchToast)
		}
		s.mu.Lock()
	}

	key := s.activeDraftKey(snap)
	if s.lastSessionKey != "" && s.lastSessionKey != key {
		newAgent, _, _ := strings.Cut(key, "::")
		if carry := s.pendingDraftCarry; carry != nil && newAgent == carry.targetAgentID {
			text := s.draftsBySession[carry.fromKey]
			if s.lastSessionKey == carry.fromKey {
				text = s.composerText.Peek()
			}
			delete(s.draftsBySession, carry.fromKey)
			s.composerText.Set(text)
			if atts := s.draftAttachmentsBySession[carry.fromKey]; len(atts) > 0 {
				s.draftAttachmentsBySession[key] = append([]desktopstate.AttachmentState(nil), atts...)
				delete(s.draftAttachmentsBySession, carry.fromKey)
			}
			if carry.fromKey != s.lastSessionKey {
				s.requestedSubagents.Set(nil)
			}
			s.composerError.Set(s.draftErrorBySession[key])
			s.composerFocusPending.Set(true)
			s.pendingDraftCarry = nil
		} else {
			s.draftsBySession[s.lastSessionKey] = s.composerText.Peek()
			s.composerText.Set(s.draftsBySession[key])
			s.composerError.Set(s.draftErrorBySession[key])
			s.requestedSubagents.Set(nil)
			if carry != nil && !s.pendingNewSession && s.pendingSwitchAgentID == "" {
				s.pendingDraftCarry = nil
			}
		}
		s.timelineFollow.Set(true)
		s.scrollBottomTick.Update(func(n int) int { return n + 1 })
		s.rightBarOpen.Set(!s.userClosedRightBar[key] && s.activeView.Peek() == "session")
		if pid := strings.TrimSpace(snap.State.ActiveProjectID); pid != "" {
			s.expandedProjIDs[pid] = true
		}
	}
	s.lastSessionKey = key
	if s.pendingNewSession {
		if snap.CreatingSession {
			s.pendingSawCreating = true
		}
		newSessionArrived := snap.State.ActiveSessionID != "" &&
			(snap.State.ActiveSessionID != s.pendingBaseSessionID || snap.State.ActiveAgentID != s.pendingBaseAgentID)
		createEndedWithoutSession := !snap.CreatingSession && (s.pendingSawCreating || isSessionCreateFailureStatus(snap.Status))
		if newSessionArrived || createEndedWithoutSession {
			s.pendingNewSession = false
			s.pendingSawCreating = false
			if createEndedWithoutSession {
				s.pendingDraftCarry = nil
			}
		}
	}
	if s.activeView.Peek() == "session" && snap.State.ActiveSessionID == "" && !s.pendingNewSession {
		s.activeView.Set("home")
	}
	qSteps := make(map[string]int, len(s.questionDrafts))
	live := make(map[string]struct{}, len(snap.State.QuestionInbox))
	for _, q := range snap.State.QuestionInbox {
		if len(q.Questions) > 0 {
			live[q.RequestID] = struct{}{}
		}
	}
	for reqID, d := range s.questionDrafts {
		if _, ok := live[reqID]; !ok {
			delete(s.questionDrafts, reqID)
			continue
		}
		qSteps[reqID] = d.Step
	}
	expandedCopy := make(map[string]bool, len(s.expandedProjIDs))
	for k, v := range s.expandedProjIDs {
		if v {
			expandedCopy[k] = true
		}
	}
	showAllCopy := make(map[string]bool, len(s.showAllProjIDs))
	for k, v := range s.showAllProjIDs {
		if v {
			showAllCopy[k] = true
		}
	}
	var draftAtts []desktopstate.AttachmentState
	if items := s.draftAttachmentsBySession[key]; len(items) > 0 {
		draftAtts = append([]desktopstate.AttachmentState(nil), items...)
	}
	draftErr := s.draftErrorBySession[key]
	s.mu.Unlock()

	vs := desktopview.ViewState{
		Theme:                   s.themeName.Peek(),
		View:                    s.activeView.Peek(),
		HostID:                  s.hostID.Peek(),
		ExpandedProjID:          s.expandedProjID.Peek(),
		ExpandedProjIDs:         expandedCopy,
		ExpandedInit:            true,
		ProjectCollapsed:        s.projectCollapsed.Peek(),
		SidebarCollapsed:        s.sidebarCollapsed.Peek(),
		ProjectsCollapsed:       s.projectsCollapsed.Peek(),
		PinnedCollapsed:         s.pinnedCollapsed.Peek(),
		RightBarOpen:            s.rightBarOpen.Peek(),
		RightBarTab:             s.rightBarTab.Peek(),
		RightBarExpanded:        s.rightBarExpanded.Peek(),
		ActiveTerminalID:        s.activeTerminalID.Peek(),
		NativeTermEnabled:       s.termHost != nil,
		ComposerMenu:            s.composerMenu.Peek(),
		ConfirmDeleteID:         s.confirmDeleteID.Peek(),
		RenamingSessionID:       s.renamingSessionID.Peek(),
		FilterMode:              s.filterMode.Peek(),
		AgentFilter:             s.agentFilter.Peek(),
		SearchOpen:              s.searchOpen.Peek(),
		ShowAllSessions:         s.showAllSessions.Peek(),
		ShowAllProjIDs:          showAllCopy,
		Query:                   s.searchQuery.Peek(),
		TimelineLimit:           s.timelineLimit.Peek(),
		TimelineOffset:          s.timelineOffset.Peek(),
		Modal:                   s.modal.Peek(),
		SettingsTab:             s.settingsTab.Peek(),
		SettingsDetailKind:      s.settingsDetailKind.Peek(),
		SettingsDetailID:        s.settingsDetailID.Peek(),
		SettingsPreset:          s.settingsPreset.Peek(),
		AuthAgentID:             s.authAgentID.Peek(),
		PermSubTab:              s.permSubTab.Peek(),
		AgentsSubTab:            s.agentsSubTab.Peek(),
		ModalProjectID:          s.modalProjectID.Peek(),
		ConfirmRemoveProjectKey: s.confirmRemoveProj.Peek(),
		ModalNotice:             s.modalNotice.Peek(),
		ModalError:              s.modalError.Peek(),
		ConfirmUpdateBusy:       s.confirmUpdateBusy.Peek(),
		UpdateBusySessions:      s.updateBusySessions.Peek(),
		UpdateBusyTerminals:     s.updateBusyTerms.Peek(),
		RemotePicker:            s.remotePicker.Peek(),
		ImageID:                 s.imageID.Peek(),
		ImageZoom:               s.imageZoom.Peek(),
		ImageRotate:             s.imageRotate.Peek(),
		QuestionSteps:           qSteps,
		DraftAttachments:        draftAtts,
		DraftError:              draftErr,
	}
	vm := desktopview.BuildViewModel(snap, vs, time.Now(), vs.View == "session", desktopview.RenderHooks{})
	if vm.ActiveTerminalID != "" && s.activeTerminalID.Peek() != vm.ActiveTerminalID {
		s.activeTerminalID.Set(vm.ActiveTerminalID)
	}
	if s.termHost != nil {
		s.termHost.sync(vm, resolveTokens(s.themeName.Peek(), s.osDark.Peek()))
	}
	var wsMem, glMem []memoryEntry
	for _, sess := range snap.State.Sessions {
		if sess.ID == snap.State.ActiveSessionID && (snap.State.ActiveAgentID == "" || sess.AgentID == snap.State.ActiveAgentID) {
			for _, m := range sess.Context.Memory.Workspace {
				wsMem = append(wsMem, memoryEntry{k: m.Key, v: m.Value})
			}
			for _, m := range sess.Context.Memory.Global {
				glMem = append(glMem, memoryEntry{k: m.Key, v: m.Value})
			}
			break
		}
	}
	s.wsMemory.Set(wsMem)
	s.glMemory.Set(glMem)
	s.vm.Set(vm)
	s.revision.Update(func(n int) int { return n + 1 })
}

func (s *appStore) setTheme(name string) {
	norm := desktopview.NormalizeTheme(name)
	s.themeName.Set(norm)
	if s.ctrl != nil {
		s.ctrl.SetTheme(norm)
	}
	s.mu.Lock()
	c := s.ctx
	s.mu.Unlock()
	applyWindowTheme(c, norm)
	s.syncNow()
}

func isSessionCreateFailureStatus(status string) bool {
	return strings.HasPrefix(status, "New session failed") ||
		strings.HasPrefix(status, "New session unavailable") ||
		strings.HasPrefix(status, "Worktree unavailable") ||
		strings.HasPrefix(status, "Sign in required for ")
}

func (s *appStore) beginPendingNewSession(fn func()) {
	var baseSID, baseAID string
	if s.ctrl != nil {
		snap := s.ctrl.Snapshot()
		baseSID = snap.State.ActiveSessionID
		baseAID = snap.State.ActiveAgentID
	}
	s.pendingNewSession = true
	s.pendingSawCreating = false
	s.pendingBaseSessionID = baseSID
	s.pendingBaseAgentID = baseAID
	s.activeView.Set("session")
	s.timelineLimit.Set(desktopview.DefaultTimelinePageSize)
	s.timelineOffset.Set(0)
	s.timelineFollow.Set(true)
	if fn != nil {
		fn()
	}
	s.syncNow()
}

func (s *appStore) clearPendingAgentSwitch() {
	s.mu.Lock()
	s.pendingSwitchAgentID = ""
	s.pendingSwitchProjID = ""
	s.pendingDraftCarry = nil
	s.mu.Unlock()
	s.pendingAgentSwitchSig.Set("")
}

func (s *appStore) goHome() {
	s.clearPendingAgentSwitch()
	s.pendingNewSession = false
	s.pendingSawCreating = false
	s.activeView.Set("home")
	s.syncNow()
}

func (s *appStore) selectSession(agentID, sessionID string) {
	s.clearPendingAgentSwitch()
	s.pendingNewSession = false
	s.pendingSawCreating = false
	s.activeView.Set("session")
	s.timelineLimit.Set(desktopview.DefaultTimelinePageSize)
	s.timelineOffset.Set(0)
	s.timelineFollow.Set(true)
	if s.ctrl != nil {
		s.ctrl.SelectSessionForAgent(agentID, sessionID)
	}
	s.syncNow()
}

func (s *appStore) newSession() {
	s.clearPendingAgentSwitch()
	s.beginPendingNewSession(func() {
		if s.ctrl != nil {
			s.ctrl.NewSession()
		}
	})
}

func (s *appStore) newSessionInProject(projectID, agentID string) {
	s.beginPendingNewSession(func() {
		if s.ctrl != nil {
			s.ctrl.NewSessionInProject(projectID, agentID)
		}
	})
}

func (s *appStore) newSessionInWorktree(projectID, agentID string) {
	s.beginPendingNewSession(func() {
		if s.ctrl != nil {
			s.ctrl.NewSessionInWorktree(projectID, agentID)
		}
	})
}

func (s *appStore) toggleProjectExpanded(projectID string) {
	s.mu.Lock()
	if s.expandedProjIDs[projectID] {
		delete(s.expandedProjIDs, projectID)
	} else {
		s.expandedProjIDs[projectID] = true
	}
	ids := make([]string, 0, len(s.expandedProjIDs))
	for k, v := range s.expandedProjIDs {
		if v {
			ids = append(ids, k)
		}
	}
	s.mu.Unlock()
	if s.ctrl != nil {
		s.ctrl.SetExpandedProjects(ids)
	}
	s.syncNow()
}

func (s *appStore) toggleRightBar() {
	next := !s.rightBarOpen.Peek()
	s.rightBarOpen.Set(next)
	if s.ctrl != nil {
		snap := s.ctrl.Snapshot()
		key := s.activeDraftKey(snap)
		s.mu.Lock()
		if !next {
			s.userClosedRightBar[key] = true
		} else {
			delete(s.userClosedRightBar, key)
		}
		s.mu.Unlock()
	}
	s.syncNow()
}

func (s *appStore) openSettings(tab string) {
	norm := desktopview.NormalizeSettingsTab(tab)
	if norm == "profiles" {
		norm = "agents"
		s.agentsSubTab.Set("profiles")
	}
	s.settingsTab.Set(norm)
	s.settingsDetailKind.Set("")
	s.settingsDetailID.Set("")
	s.mu.Lock()
	s.projModalGen++
	s.remotePickerGen++
	s.mu.Unlock()
	s.settingsDirty.Set(false)
	s.settingsDirtyBar.Set(false)
	s.settingsPendingNav.Set("")
	s.confirmDeleteMCP.Set("")
	s.confirmDeleteProv.Set("")
	s.confirmDeleteAgent.Set("")
	s.agentIDFieldErr.Set("")
	s.agentCmdFieldErr.Set("")
	s.modalNotice.Set("")
	s.modalError.Set("")
	s.modal.Set("settings")
	s.modalOpen.Set(true)
	if s.ctrl != nil {
		switch norm {
		case "providers":
			s.ctrl.RefreshProvidersAsync()
		case "auth":
			s.ctrl.RefreshAuthStatus()
		case "permissions":
			s.ctrl.RefreshPermissionSettingsAsync()
		case "agents":
			s.ctrl.RefreshProfileSettingsAsync()
			if s.agentsSubTab.Peek() == "profiles" {
				s.ctrl.RefreshAllProfileModelsAsync()
			}
		}
	}
	s.syncNow()
}

func (s *appStore) openAgentDetail(agentID string) {
	s.openSettings("agents")
	s.agentsSubTab.Set("runtimes")
	s.settingsDetailKind.Set("agent")
	s.settingsDetailID.Set(agentID)
	s.agentInitKey = ""
	s.agentIDFieldErr.Set("")
	s.agentCmdFieldErr.Set("")
	s.modalNotice.Set("")
	s.modalError.Set("")
	s.syncNow()
}

func (s *appStore) openProjectModal(projectID string) {
	s.mu.Lock()
	s.projModalGen++
	s.mu.Unlock()
	s.modalProjectID.Set(projectID)
	s.confirmRemoveProj.Set("")
	s.projNewFolderPath.Set("")
	s.projInitDone = ""
	s.modalNotice.Set("")
	s.modalError.Set("")
	s.modal.Set("project")
	s.modalOpen.Set(true)
	s.syncNow()
}

func (s *appStore) openImageViewer(attachmentID string) {
	s.imageID.Set(attachmentID)
	s.imageZoom.Set(100)
	s.imageRotate.Set(0)
	s.modal.Set("image")
	s.modalOpen.Set(true)
	s.syncNow()
}

func (s *appStore) projModalGenSnapshot() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.projModalGen
}

func (s *appStore) nextRemotePickerGen() uint64 {
	s.mu.Lock()
	s.remotePickerGen++
	gen := s.remotePickerGen
	s.mu.Unlock()
	return gen
}

func (s *appStore) remotePickerGenMatches(gen uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.remotePickerGen == gen
}

func (s *appStore) applyRemotePickerResult(gen uint64, agentID string, list controller.RemoteDirList, err error) {
	if !s.remotePickerGenMatches(gen) || s.modal.Peek() != "remote-picker" {
		return
	}
	if err != nil {
		s.remotePickerErr.Set(err.Error())
		return
	}
	entries := make([]model.RemoteDirItemView, 0, len(list.Entries))
	for _, e := range list.Entries {
		entries = append(entries, model.RemoteDirItemView{Name: e.Name, Path: e.Path})
	}
	s.remotePickerErr.Set("")
	s.remotePicker.Set(&model.RemotePickerView{
		AgentID: agentID,
		Path:    list.Path,
		Parent:  list.Parent,
		Entries: entries,
	})
	s.syncNow()
}

func (s *appStore) loadRemotePickerDir(agentID, dir string) {
	if s.ctrl == nil {
		return
	}
	gen := s.nextRemotePickerGen()
	s.remotePickerErr.Set("")
	go func() {
		list, err := s.ctrl.ListRemoteDirectories(agentID, dir)
		s.post(func() {
			s.applyRemotePickerResult(gen, agentID, list, err)
		})
	}()
}

func (s *appStore) openRemotePicker(agentID string) {
	s.modal.Set("remote-picker")
	s.modalOpen.Set(true)
	s.loadRemotePickerDir(agentID, "")
	s.syncNow()
}

func (s *appStore) navigateRemotePicker(agentID, dir string) {
	s.loadRemotePickerDir(agentID, dir)
}

func (s *appStore) closeModal(force bool) {
	if !force && s.modal.Peek() == "settings" && s.settingsDirty.Peek() {
		s.settingsPendingNav.Set("__close__")
		s.settingsDirtyBar.Set(true)
		return
	}
	s.mu.Lock()
	s.projModalGen++
	s.remotePickerGen++
	s.mu.Unlock()
	s.settingsDirty.Set(false)
	s.settingsDirtyBar.Set(false)
	s.settingsPendingNav.Set("")
	s.modal.Set("")
	s.modalOpen.Set(false)
	s.confirmRemoveProj.Set("")
	s.confirmDeleteMCP.Set("")
	s.confirmDeleteProv.Set("")
	s.confirmDeleteAgent.Set("")
	s.agentIDFieldErr.Set("")
	s.agentCmdFieldErr.Set("")
	s.modalNotice.Set("")
	s.modalError.Set("")
	s.syncNow()
}

func (s *appStore) switchSettingsTab(tab string) {
	if s.settingsDirty.Peek() {
		s.settingsPendingNav.Set("tab:" + tab)
		s.settingsDirtyBar.Set(true)
		return
	}
	s.openSettings(tab)
}

func (s *appStore) switchAgentsSubTab(next string) {
	if next == s.agentsSubTab.Peek() {
		return
	}
	if s.settingsDirty.Peek() {
		s.settingsPendingNav.Set("agents-sub:" + next)
		s.settingsDirtyBar.Set(true)
		return
	}
	s.applyAgentsSubTab(next)
}

func (s *appStore) applyAgentsSubTab(next string) {
	s.confirmDeleteAgent.Set("")
	s.settingsDetailKind.Set("")
	s.settingsDetailID.Set("")
	s.agentInitKey = ""
	s.agentIDFieldErr.Set("")
	s.agentCmdFieldErr.Set("")
	s.agentsSubTab.Set(next)
	if next == "profiles" {
		s.profInitKey = ""
		if s.ctrl != nil {
			s.ctrl.RefreshProfileSettingsAsync()
			s.ctrl.RefreshAllProfileModelsAsync()
		}
	}
	s.syncNow()
}

func (s *appStore) discardSettingsAndContinue() {
	pending := s.settingsPendingNav.Peek()
	s.mu.Lock()
	s.projModalGen++
	s.remotePickerGen++
	s.mu.Unlock()
	s.settingsDirty.Set(false)
	s.settingsDirtyBar.Set(false)
	s.settingsPendingNav.Set("")
	switch {
	case pending == "__close__":
		s.closeModal(true)
	case pending == "__agent-back__":
		s.confirmDeleteAgent.Set("")
		s.settingsDetailKind.Set("")
		s.settingsDetailID.Set("")
		s.agentInitKey = ""
		s.agentIDFieldErr.Set("")
		s.agentCmdFieldErr.Set("")
		s.syncNow()
	case strings.HasPrefix(pending, "agents-sub:"):
		s.applyAgentsSubTab(strings.TrimPrefix(pending, "agents-sub:"))
	case strings.HasPrefix(pending, "tab:"):
		s.openSettings(strings.TrimPrefix(pending, "tab:"))
	}
}

func (s *appStore) sendPrompt() {
	if s.ctrl == nil {
		return
	}
	text := strings.TrimSpace(s.composerText.Peek())
	snap := s.ctrl.Snapshot()
	key := s.activeDraftKey(snap)
	s.mu.Lock()
	atts := append([]desktopstate.AttachmentState(nil), s.draftAttachmentsBySession[key]...)
	s.mu.Unlock()
	subs := append([]string(nil), s.requestedSubagents.Peek()...)
	if text == "" && len(atts) == 0 {
		return
	}
	workDir, _, _, _, _ := desktopview.ActiveSessionContext(snap)
	promptText := mergeSubagentChipsIntoPrompt(text, subs)
	expanded, err := controller.ExpandPromptWithAttachments(promptText, workDir, atts)
	if err != nil {
		errMsg := err.Error()
		s.mu.Lock()
		s.draftErrorBySession[key] = errMsg
		s.mu.Unlock()
		s.composerError.Set(errMsg)
		return
	}
	if len(subs) > 0 {
		seen := make(map[string]struct{}, len(expanded.MentionedAgents)+len(subs))
		for _, ag := range expanded.MentionedAgents {
			seen[strings.ToLower(ag)] = struct{}{}
		}
		for _, sub := range subs {
			low := strings.ToLower(strings.TrimSpace(sub))
			if low == "" {
				continue
			}
			if _, dup := seen[low]; !dup {
				seen[low] = struct{}{}
				expanded.MentionedAgents = append(expanded.MentionedAgents, low)
			}
		}
	}
	errMsg := s.ctrl.SendExpandedPrompt(expanded)
	if errMsg != "" {
		s.mu.Lock()
		s.draftErrorBySession[key] = errMsg
		s.mu.Unlock()
		s.composerError.Set(errMsg)
		return
	}
	s.composerText.Set("")
	s.composerError.Set("")
	s.requestedSubagents.Set(nil)
	s.suggestOpen.Set(false)
	s.timelineFollow.Set(true)
	s.scrollBottomTick.Update(func(n int) int { return n + 1 })
	s.activeView.Set("session")
	s.mu.Lock()
	for _, a := range atts {
		delete(s.draftDigestsByID, a.ID)
		// Ownership of clipboard temp PNGs transfers to controller, which
		// promotes them into the bounded attachment cache and removes the temp file.
		delete(s.ownedTempFiles, a.Path)
	}
	delete(s.draftsBySession, key)
	delete(s.draftAttachmentsBySession, key)
	delete(s.draftErrorBySession, key)
	s.mu.Unlock()
	s.syncNow()
}

func (s *appStore) isToolOpen(id string, defaultOpen bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.openToolIDs[id]; ok {
		return v
	}
	return defaultOpen
}

func (s *appStore) toggleToolOpen(id string, current bool) {
	s.mu.Lock()
	hold := s.holdTimeline
	s.openToolIDs[id] = !current
	s.mu.Unlock()
	if hold != nil {
		hold()
	}
	s.toolRev.Update(func(n int) int { return n + 1 })
}

func (s *appStore) showToast(msg string) {
	s.mu.Lock()
	c := s.ctx
	s.mu.Unlock()
	if c != nil {
		c.AddToast(ui.Toast{Title: msg})
	}
}

func (s *appStore) copyText(text, label string) {
	s.mu.Lock()
	c := s.ctx
	s.mu.Unlock()
	if c != nil {
		c.Clipboard().SetText(text)
	}
	if label != "" {
		s.showToast("Copied " + label)
	} else {
		s.showToast("Copied")
	}
}

func allowedImageMIME(mime string) bool {
	switch strings.ToLower(strings.TrimSpace(mime)) {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return true
	default:
		return false
	}
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
