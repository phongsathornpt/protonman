//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
	"github.com/phongsathornpt/protonman/packages/shared/imageprep"
	"github.com/phongsathornpt/protonman/packages/shared/pathutil"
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
	Step    int
	Answers []string
}

type cachedBitmap struct {
	src ui.ImageSource
	w   float32
	h   float32
}

type appStore struct {
	ctrl       desktopview.RuntimeController
	termSvc    *terminalservice.Terminals
	pickImages func() ([]string, error)
	openURL    func(string)
	quitApp    func()

	mu                        sync.Mutex
	ctx                       *ui.Context
	expandedProjIDs           map[string]bool
	expandedInit              bool
	showAllProjIDs            map[string]bool
	draftsBySession           map[string]string
	draftAttachmentsBySession map[string][]desktopstate.AttachmentState
	draftErrorBySession       map[string]string
	questionDrafts            map[string]*questionDraft
	openToolIDs               map[string]bool
	userClosedRightBar        map[string]bool
	authMethodBusy            map[string]string
	imageCache                map[string]cachedBitmap
	lastSessionKey            string

	// Fine-grained reactive signals consumed directly by views.
	vm                 *ui.Signal[model.ViewModel]
	themeName          *ui.Signal[string]
	osDark             *ui.Signal[bool]
	tokens             *ui.Memo[CatppuccinTokens]
	sidebarWidth       *ui.Signal[float32]
	rightBarWidth      *ui.Signal[float32]
	sidebarCollapsed   *ui.Signal[bool]
	projectsCollapsed  *ui.Signal[bool]
	pinnedCollapsed    *ui.Signal[bool]
	rightBarOpen       *ui.Signal[bool]
	rightBarTab        *ui.Signal[string]
	rightBarExpanded   *ui.Signal[bool]
	searchOpen         *ui.Signal[bool]
	searchQuery        *ui.Signal[string]
	filterMode         *ui.Signal[string]
	agentFilter        *ui.Signal[string]
	showAllSessions    *ui.Signal[bool]
	renamingSessionID  *ui.Signal[string]
	renamingDraft      *ui.Signal[string]
	confirmDeleteID    *ui.Signal[string]
	timelineLimit      *ui.Signal[int]
	timelineFollow     *ui.Signal[bool]
	scrollBottomTick   *ui.Signal[int]
	activeView         *ui.Signal[string]
	composerText       *ui.Signal[string]
	composerError      *ui.Signal[string]
	composerDragOver   *ui.Signal[bool]
	composerMenu       *ui.Signal[string]
	suggestOpen        *ui.Signal[bool]
	suggestQuery       *ui.Signal[string]
	suggestMode        *ui.Signal[string] // "" | "@" | "/"
	suggestIndex       *ui.Signal[int]
	requestedSubagents *ui.Signal[[]string]
	questionStep       *ui.Signal[int]
	questionCollapsed  *ui.Signal[bool]
	activeTerminalID   *ui.Signal[string]
	confirmTermAction  *ui.Signal[string]
	termHost           *terminalHost
	modal              *ui.Signal[string]
	modalOpen          *ui.Signal[bool]
	settingsTab        *ui.Signal[string]
	agentsSubTab       *ui.Signal[string]
	permSubTab         *ui.Signal[string]
	settingsDetailKind *ui.Signal[string]
	settingsDetailID   *ui.Signal[string]
	settingsPreset     *ui.Signal[string]
	settingsDirty      *ui.Signal[bool]
	settingsDirtyBar   *ui.Signal[bool]
	settingsPendingNav *ui.Signal[string]
	modalProjectID     *ui.Signal[string]
	confirmRemoveProj  *ui.Signal[string]
	modalNotice        *ui.Signal[string]
	modalError         *ui.Signal[string]
	confirmUpdateBusy  *ui.Signal[bool]
	updateBusySessions *ui.Signal[int]
	updateBusyTerms    *ui.Signal[int]
	imageID            *ui.Signal[string]
	imageZoom          *ui.Signal[int]
	imageRotate        *ui.Signal[int]
	remotePicker       *ui.Signal[*model.RemotePickerView]
	hostID             *ui.Signal[string]
	expandedProjID     *ui.Signal[string]
	projectCollapsed   *ui.Signal[bool]
	authAgentID        *ui.Signal[string]
	statusToast        *ui.Signal[string]
	revision           *ui.Signal[int]
	toolRev            *ui.Signal[int]
	providerSaving     *ui.Signal[bool]
	providerSaved      *ui.Signal[bool]
	providerErr        *ui.Signal[string]
	permSaving         *ui.Signal[bool]
	permErr            *ui.Signal[string]
	permRulesInit      string
	permRulesDraft     *ui.Signal[[]controller.PermissionRuleSnapshot]
	profileSaving      *ui.Signal[bool]
	profileErr         *ui.Signal[string]
	mcpErr             *ui.Signal[string]
	remotePickerErr    *ui.Signal[string]
}

func newAppStore(ctrl desktopview.RuntimeController, initialTheme string, termSvc *terminalservice.Terminals) *appStore {
	if initialTheme == "" {
		initialTheme = "mocha"
	}
	themeSig := ui.NewSignal(desktopview.NormalizeTheme(initialTheme))
	osDarkSig := ui.NewSignal(true)
	st := &appStore{
		ctrl:                      ctrl,
		termSvc:                   termSvc,
		expandedProjIDs:           make(map[string]bool),
		showAllProjIDs:            make(map[string]bool),
		draftsBySession:           make(map[string]string),
		draftAttachmentsBySession: make(map[string][]desktopstate.AttachmentState),
		draftErrorBySession:       make(map[string]string),
		questionDrafts:            make(map[string]*questionDraft),
		openToolIDs:               make(map[string]bool),
		userClosedRightBar:        make(map[string]bool),
		authMethodBusy:            make(map[string]string),
		imageCache:                make(map[string]cachedBitmap),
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
		searchOpen:                ui.NewSignal(false),
		searchQuery:               ui.NewSignal(""),
		filterMode:                ui.NewSignal("all"),
		agentFilter:               ui.NewSignal(""),
		showAllSessions:           ui.NewSignal(false),
		renamingSessionID:         ui.NewSignal(""),
		renamingDraft:             ui.NewSignal(""),
		confirmDeleteID:           ui.NewSignal(""),
		timelineLimit:             ui.NewSignal(desktopview.DefaultTimelinePageSize),
		timelineFollow:            ui.NewSignal(true),
		scrollBottomTick:          ui.NewSignal(0),
		activeView:                ui.NewSignal("home"),
		composerText:              ui.NewSignal(""),
		composerError:             ui.NewSignal(""),
		composerDragOver:          ui.NewSignal(false),
		composerMenu:              ui.NewSignal(""),
		suggestOpen:               ui.NewSignal(false),
		suggestQuery:              ui.NewSignal(""),
		suggestMode:               ui.NewSignal(""),
		suggestIndex:              ui.NewSignal(0),
		requestedSubagents:        ui.NewSignalFunc([]string(nil), equalStringSlices),
		questionStep:              ui.NewSignal(0),
		questionCollapsed:         ui.NewSignal(false),
		activeTerminalID:          ui.NewSignal(""),
		confirmTermAction:         ui.NewSignal(""),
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
		statusToast:               ui.NewSignal(""),
		revision:                  ui.NewSignal(0),
		toolRev:                   ui.NewSignal(0),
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
	key := s.activeDraftKey(snap)
	if s.lastSessionKey != "" && s.lastSessionKey != key {
		s.draftsBySession[s.lastSessionKey] = s.composerText.Peek()
		s.composerText.Set(s.draftsBySession[key])
		s.composerError.Set(s.draftErrorBySession[key])
		s.requestedSubagents.Set(nil)
		s.timelineFollow.Set(true)
		s.scrollBottomTick.Update(func(n int) int { return n + 1 })
		s.rightBarOpen.Set(!s.userClosedRightBar[key] && s.activeView.Peek() == "session")
	}
	s.lastSessionKey = key
	if s.activeView.Peek() == "session" && snap.State.ActiveSessionID == "" {
		s.activeView.Set("home")
	}
	// Prune stale question drafts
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
		s.termHost.sync(vm, s.tokens.Peek())
	}
	s.vm.Set(vm)
	s.revision.Update(func(n int) int { return n + 1 })
}

func (s *appStore) notify() {
	s.post(s.syncNow)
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

func (s *appStore) selectSession(agentID, sessionID string) {
	s.activeView.Set("session")
	if s.ctrl != nil {
		s.ctrl.SelectSessionForAgent(agentID, sessionID)
	}
	s.syncNow()
}

func (s *appStore) goHome() {
	s.activeView.Set("home")
	s.syncNow()
}

func (s *appStore) newSession() {
	s.activeView.Set("session")
	if s.ctrl != nil {
		s.ctrl.NewSession()
	}
	s.syncNow()
}

func (s *appStore) newSessionInProject(projectID, agentID string) {
	s.activeView.Set("session")
	if s.ctrl != nil {
		s.ctrl.NewSessionInProject(projectID, agentID)
	}
	s.syncNow()
}

func (s *appStore) newSessionInWorktree(projectID, agentID string) {
	s.activeView.Set("session")
	if s.ctrl != nil {
		s.ctrl.NewSessionInWorktree(projectID, agentID)
	}
	s.syncNow()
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
	s.settingsDirty.Set(false)
	s.settingsDirtyBar.Set(false)
	s.settingsPendingNav.Set("")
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

func (s *appStore) openProjectModal(projectID string) {
	s.modalProjectID.Set(projectID)
	s.confirmRemoveProj.Set("")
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

func (s *appStore) openRemotePicker(agentID string) {
	s.modal.Set("remote-picker")
	s.modalOpen.Set(true)
	s.remotePickerErr.Set("")
	if s.ctrl != nil {
		go func() {
			list, err := s.ctrl.ListRemoteDirectories(agentID, "")
			s.post(func() {
				if err != nil {
					s.remotePickerErr.Set(err.Error())
					return
				}
				entries := make([]model.RemoteDirItemView, 0, len(list.Entries))
				for _, e := range list.Entries {
					entries = append(entries, model.RemoteDirItemView{Name: e.Name, Path: e.Path})
				}
				s.remotePicker.Set(&model.RemotePickerView{
					AgentID: agentID,
					Path:    list.Path,
					Parent:  list.Parent,
					Entries: entries,
				})
				s.syncNow()
			})
		}()
	}
	s.syncNow()
}

func (s *appStore) closeModal(force bool) {
	if !force && s.modal.Peek() == "settings" && s.settingsDirty.Peek() {
		s.settingsPendingNav.Set("__close__")
		s.settingsDirtyBar.Set(true)
		return
	}
	s.settingsDirty.Set(false)
	s.settingsDirtyBar.Set(false)
	s.settingsPendingNav.Set("")
	s.modal.Set("")
	s.modalOpen.Set(false)
	s.confirmRemoveProj.Set("")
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

func (s *appStore) discardSettingsAndContinue() {
	pending := s.settingsPendingNav.Peek()
	s.settingsDirty.Set(false)
	s.settingsDirtyBar.Set(false)
	s.settingsPendingNav.Set("")
	if pending == "__close__" {
		s.closeModal(true)
		return
	}
	if strings.HasPrefix(pending, "tab:") {
		s.openSettings(strings.TrimPrefix(pending, "tab:"))
	}
}

func (s *appStore) addDraftAttachmentPaths(paths []string) {
	if len(paths) == 0 || s.ctrl == nil {
		return
	}
	snap := s.ctrl.Snapshot()
	key := s.activeDraftKey(snap)
	s.mu.Lock()
	existing := append([]desktopstate.AttachmentState(nil), s.draftAttachmentsBySession[key]...)
	seen := make(map[string]struct{}, len(existing))
	for _, a := range existing {
		seen[a.Path] = struct{}{}
	}
	added := 0
	var errs []string
	for _, raw := range paths {
		clean := filepath.Clean(strings.TrimSpace(raw))
		if clean == "" {
			continue
		}
		if _, dup := seen[clean]; dup {
			continue
		}
		if len(existing) >= maxDraftAttachments {
			errs = append(errs, fmt.Sprintf("Maximum %d images per prompt.", maxDraftAttachments))
			break
		}
		mime := pathutil.ImageMIMEForPath(clean)
		if !allowedImageMIME(mime) {
			errs = append(errs, fmt.Sprintf("Unsupported file: %s", filepath.Base(clean)))
			continue
		}
		shot, err := imageprep.SnapshotLocal(clean)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", filepath.Base(clean), err))
			continue
		}
		id := fmt.Sprintf("draft-%d-%d", time.Now().UnixNano(), added)
		existing = append(existing, desktopstate.AttachmentState{
			ID:        id,
			Name:      filepath.Base(clean),
			Path:      clean,
			MIME:      shot.MIMEType,
			Width:     shot.Width,
			Height:    shot.Height,
			SizeBytes: int64(len(shot.Bytes)),
			Source:    "file",
		})
		seen[clean] = struct{}{}
		added++
	}
	s.draftAttachmentsBySession[key] = existing
	errMsg := ""
	if len(errs) > 0 {
		errMsg = strings.Join(errs, " ")
	}
	s.draftErrorBySession[key] = errMsg
	s.composerError.Set(errMsg)
	s.mu.Unlock()
	s.syncNow()
}

func (s *appStore) addDraftAttachmentBytes(name string, data []byte, mime string) {
	if len(data) == 0 || s.ctrl == nil {
		return
	}
	snap := s.ctrl.Snapshot()
	key := s.activeDraftKey(snap)
	s.mu.Lock()
	existing := append([]desktopstate.AttachmentState(nil), s.draftAttachmentsBySession[key]...)
	if len(existing) >= maxDraftAttachments {
		msg := fmt.Sprintf("Maximum %d images per prompt.", maxDraftAttachments)
		s.draftErrorBySession[key] = msg
		s.composerError.Set(msg)
		s.mu.Unlock()
		s.syncNow()
		return
	}
	tmpPath, width, height, err := imageprep.ValidateAndWriteTempPNG(data)
	if err != nil {
		msg := err.Error()
		s.draftErrorBySession[key] = msg
		s.composerError.Set(msg)
		s.mu.Unlock()
		s.syncNow()
		return
	}
	if name == "" {
		name = "pasted-image.png"
	}
	if mime == "" {
		mime = "image/png"
	}
	id := fmt.Sprintf("draft-%d", time.Now().UnixNano())
	existing = append(existing, desktopstate.AttachmentState{
		ID:        id,
		Name:      name,
		Path:      tmpPath,
		MIME:      mime,
		Width:     width,
		Height:    height,
		SizeBytes: int64(len(data)),
		Source:    "clipboard",
	})
	s.draftAttachmentsBySession[key] = existing
	s.draftErrorBySession[key] = ""
	s.composerError.Set("")
	s.mu.Unlock()
	s.syncNow()
}

func (s *appStore) removeDraftAttachment(id string) {
	if s.ctrl == nil {
		return
	}
	key := s.activeDraftKey(s.ctrl.Snapshot())
	s.mu.Lock()
	items := s.draftAttachmentsBySession[key]
	filtered := items[:0]
	for _, a := range items {
		if a.ID != id {
			filtered = append(filtered, a)
		}
	}
	if len(filtered) == 0 {
		delete(s.draftAttachmentsBySession, key)
	} else {
		s.draftAttachmentsBySession[key] = filtered
	}
	s.mu.Unlock()
	s.syncNow()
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
	// Sending a new prompt automatically supersedes any open question card.
	for _, q := range snap.State.QuestionInbox {
		if q.SessionID == snap.State.ActiveSessionID {
			s.ctrl.ResolveQuestion(q.RequestID, desktopstate.QuestionResponse{Status: "declined"})
		}
	}
	imagePaths := make([]string, 0, len(atts))
	for _, a := range atts {
		if a.Path != "" {
			imagePaths = append(imagePaths, a.Path)
		}
	}
	errMsg := s.ctrl.SendExpandedPrompt(controller.ExpandedPrompt{
		DisplayText:     text,
		TurnPrompt:      text,
		ImagePaths:      imagePaths,
		Attachments:     atts,
		MentionedAgents: subs,
	})
	if errMsg != "" {
		s.composerError.Set(errMsg)
		s.mu.Lock()
		s.draftErrorBySession[key] = errMsg
		s.mu.Unlock()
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
	s.openToolIDs[id] = !current
	s.mu.Unlock()
	s.toolRev.Update(func(n int) int { return n + 1 })
}

func (s *appStore) showToast(msg string) {
	s.statusToast.Set(msg)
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
