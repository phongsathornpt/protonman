//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
	"github.com/phongsathornpt/protonman/packages/shared/imageprep"
	"github.com/phongsathornpt/protonman/packages/shared/pathutil"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

const (
	defaultSidebarWidth  = float32(252)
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

type memoryEntry struct {
	k string
	v string
}

// appStore holds immediate-mode desktop UI state backed by the shared ACP controller.
type appStore struct {
	ctrl        desktopview.RuntimeController
	termSvc     *terminalservice.Terminals
	pickImages  func() ([]string, error)
	pickFolders func() ([]string, error)
	openURL     func(string)
	quitApp     func()

	mu                        sync.Mutex
	win                       *mygo.Window
	invalidateFn              func()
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
	pendingToasts             []feedback.ToastProps
	lastSessionKey            string
	themeDirty                bool

	// View state (read/written on the UI thread).
	vm                 model.ViewModel
	themeName          string
	sidebarWidth       float32
	rightBarWidth      float32
	sidebarExpanded    bool
	projectsCollapsed  bool
	pinnedCollapsed    bool
	rightBarOpen       bool
	rightBarWasVisible bool
	rightBarUsedWidth  float32
	wsMemory           []memoryEntry
	glMemory           []memoryEntry
	rightBarTab        string
	rightBarExpanded   bool
	rightBarSections   map[string]bool
	searchOpen         bool
	searchQuery        string
	filterMode         string
	agentFilter        string
	showAllSessions    bool
	renamingSessionID  string
	renamingDraft      string
	confirmDeleteID    string
	timelineLimit      int
	timelineList       ui.ListState
	timelineFollow     bool
	activeView         string
	composerText       string
	composerError      string
	composerDragOver   bool
	composerMenu       string
	suggestOpen        bool
	suggestQuery       string
	suggestMode        string // "" | "@" | "/"
	suggestIndex       int
	requestedSubagents []string
	questionStep       int
	questionCollapsed  bool
	activeTerminalID   string
	confirmTermAction  string
	termHost           *terminalHost

	// Modals & settings state
	modal              string
	modalOpen          bool
	settingsTab        string
	agentsSubTab       string
	permSubTab         string
	settingsDetailKind string
	settingsDetailID   string
	settingsPreset     string
	settingsDirty      bool
	settingsDirtyBar   bool
	settingsPendingNav string
	modalProjectID     string
	confirmRemoveProj  string
	modalNotice        string
	modalError         string
	confirmUpdateBusy  bool
	updateBusySessions int
	updateBusyTerms    int
	imageID            string
	imageZoom          int
	imageRotate        int
	remotePicker       *model.RemotePickerView
	hostID             string
	expandedProjID     string
	projectCollapsed   bool
	authAgentID        string
	statusToast        string
	providerSaving     bool
	providerSaved      bool
	providerErr        string
	permSaving         bool
	permErr            string
	permRulesInit      string
	permRulesDraft     []controller.PermissionRuleSnapshot
	profileSaving      bool
	profileErr         string
	mcpErr             string
	remotePickerErr    string
	diffCache          map[string]*editor.DiffState
	sidebarFilterIdx   int
	rightBarTabIdx     int
	editingSessionFlag bool
	skillMenuOpen      bool
	settingsDirtyOpen  bool
	searchBarFocused   bool
	searchFocusPending bool
	terminalFocused    bool
	termFocusPending   bool
	scrollState        ui.ScrollState
	timelineScrolledUp bool
	lastTimelineCount  int

	// Settings form drafts (kept on store for immediate-mode inputs)
	agentInitKey           string
	agentIDDraft           string
	agentNewName           string
	agentNewCommand        string
	agentNewArgs           string
	agentNewEnv            string
	agentAuthDraft         string
	agentEnabledDraft      bool
	agentAutoStartDraft    bool
	profInitKey            string
	profEnabledDraft       bool
	profReasoningDraft     string
	profSubModels          []string
	profSubReasons         []string
	provInitKey            string
	provPrevName           string
	provName               string
	provBaseURL            string
	provAPIKey             string
	provProtocol           string
	provModelID            string
	provActivate           bool
	mcpInitKey             string
	mcpName                string
	mcpCmd                 string
	mcpArgs                string
	mcpEnv                 string
	permInitKey            string
	permModeDraft          string
	permDefaultActionDraft string
	permProtectedDraft     string
	permSessionGrantsDraft bool
	permInteractiveDraft   bool
	permOutsideWritesDraft bool
	permRuleAction         string
	permRuleTool           string
	permRulePattern        string
	aboutInitKey           string
	aboutAutoCheck         bool
	aboutAutoDownload      bool
	aboutChannel           string
	projNameDraft          string
	projFolders            []userstores.ProjectFolderSettings
	projNewFolderPath      string
	projBaselineName       string
	projBaselineFolders    []userstores.ProjectFolderSettings
	projInitDone           string
	confirmDeleteMCP       string
	confirmDeleteProvider  string
	confirmDeleteAgent     string
	settingsScroll         ui.ScrollState
}

func newAppStore(ctrl desktopview.RuntimeController, initialTheme string, termSvc *terminalservice.Terminals) *appStore {
	if initialTheme == "" {
		initialTheme = "mocha"
	}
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
		diffCache:                 make(map[string]*editor.DiffState),
		themeName:                 desktopview.NormalizeTheme(initialTheme),
		themeDirty:                true,
		sidebarWidth:              defaultSidebarWidth,
		rightBarWidth:             defaultRightBarWidth,
		sidebarExpanded:           true,
		rightBarTab:               "overview",
		rightBarSections: map[string]bool{
			"goal":      true,
			"subagents": true,
			"tools":     true,
			"skills":    true,
			"memory":    true,
		},
		filterMode:    "all",
		timelineLimit: desktopview.DefaultTimelinePageSize,
		timelineList: ui.ListState{
			FollowEnd: true,
		},
		timelineFollow: true,
		activeView:     "home",
		settingsTab:    "general",
		agentsSubTab:   "runtimes",
		permSubTab:     "policy",
		permRuleAction: "ask",
		imageZoom:      100,
		hostID:         controller.ProtonmanAgentID,
		authAgentID:    controller.ProtonmanAgentID,
	}
	st.timelineList.Key = func(i int) any {
		if i >= 0 && i < len(st.vm.Timeline) {
			return st.vm.Timeline[i].ID
		}
		return i
	}
	st.termHost = newTerminalHost(termSvc, ctrl)
	return st
}

func (s *appStore) setWindow(win *mygo.Window) {
	s.mu.Lock()
	s.win = win
	s.mu.Unlock()
}

func (s *appStore) post(fn func()) {
	s.mu.Lock()
	win := s.win
	inv := s.invalidateFn
	s.mu.Unlock()
	if win != nil {
		win.Update(fn)
		return
	}
	fn()
	if inv != nil {
		inv()
	}
}

func (s *appStore) requestInvalidate() {
	s.mu.Lock()
	win := s.win
	inv := s.invalidateFn
	s.mu.Unlock()
	if win != nil {
		win.Invalidate()
		return
	}
	if inv != nil {
		inv()
	}
}

func (s *appStore) bindFrame(c *ui.Context) {
	if c == nil {
		return
	}
	if s.openURL == nil {
		s.openURL = c.OpenURL
	}
	if s.themeDirty {
		// Snap ElementTransition colors on theme change so cards/buttons never
		// linger in the previous palette mid-transition.
		c.DisableAnimations()
		applyWindowTheme(c, s.themeName)
		s.themeDirty = false
	} else {
		themeConfigFor(s.themeName).Apply(c)
	}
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
		} else if initial := desktopview.ResolveExpandedProjID(snap, s.hostID, s.expandedProjID, false); initial != "" {
			s.expandedProjIDs[initial] = true
			s.expandedInit = true
		}
	}
	if snap.Theme != "" && s.themeName == "" {
		s.themeName = desktopview.NormalizeTheme(snap.Theme)
		s.themeDirty = true
	}
	key := s.activeDraftKey(snap)
	if s.lastSessionKey != "" && s.lastSessionKey != key {
		s.draftsBySession[s.lastSessionKey] = s.composerText
		s.composerText = s.draftsBySession[key]
		s.composerError = s.draftErrorBySession[key]
		s.requestedSubagents = nil
		s.timelineFollow = true
		s.timelineList.FollowEnd = true
		s.timelineList.ScrollToEnd()
		s.rightBarOpen = !s.userClosedRightBar[key] && s.activeView == "session"
	}
	s.lastSessionKey = key
	if s.activeView == "session" && snap.State.ActiveSessionID == "" {
		s.activeView = "home"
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
		Theme:                   s.themeName,
		View:                    s.activeView,
		HostID:                  s.hostID,
		ExpandedProjID:          s.expandedProjID,
		ExpandedProjIDs:         expandedCopy,
		ExpandedInit:            true,
		ProjectCollapsed:        s.projectCollapsed,
		SidebarCollapsed:        !s.sidebarExpanded,
		ProjectsCollapsed:       s.projectsCollapsed,
		PinnedCollapsed:         s.pinnedCollapsed,
		RightBarOpen:            s.rightBarOpen,
		RightBarTab:             s.rightBarTab,
		RightBarExpanded:        s.rightBarExpanded,
		ActiveTerminalID:        s.activeTerminalID,
		NativeTermEnabled:       s.termHost != nil,
		ComposerMenu:            s.composerMenu,
		ConfirmDeleteID:         s.confirmDeleteID,
		RenamingSessionID:       s.renamingSessionID,
		FilterMode:              s.filterMode,
		AgentFilter:             s.agentFilter,
		SearchOpen:              s.searchOpen,
		ShowAllSessions:         s.showAllSessions,
		ShowAllProjIDs:          showAllCopy,
		Query:                   s.searchQuery,
		TimelineLimit:           s.timelineLimit,
		Modal:                   s.modal,
		SettingsTab:             s.settingsTab,
		SettingsDetailKind:      s.settingsDetailKind,
		SettingsDetailID:        s.settingsDetailID,
		SettingsPreset:          s.settingsPreset,
		AuthAgentID:             s.authAgentID,
		PermSubTab:              s.permSubTab,
		AgentsSubTab:            s.agentsSubTab,
		ModalProjectID:          s.modalProjectID,
		ConfirmRemoveProjectKey: s.confirmRemoveProj,
		ModalNotice:             s.modalNotice,
		ModalError:              s.modalError,
		ConfirmUpdateBusy:       s.confirmUpdateBusy,
		UpdateBusySessions:      s.updateBusySessions,
		UpdateBusyTerminals:     s.updateBusyTerms,
		RemotePicker:            s.remotePicker,
		ImageID:                 s.imageID,
		ImageZoom:               s.imageZoom,
		ImageRotate:             s.imageRotate,
		QuestionSteps:           qSteps,
		DraftAttachments:        draftAtts,
		DraftError:              draftErr,
	}
	vm := desktopview.BuildViewModel(snap, vs, time.Now(), vs.View == "session", desktopview.RenderHooks{})
	if vm.ActiveTerminalID != "" && s.activeTerminalID != vm.ActiveTerminalID {
		s.activeTerminalID = vm.ActiveTerminalID
	}
	if s.termHost != nil {
		s.termHost.sync(vm, resolveTokens(s.themeName, true))
	}
	var wsMem, glMem []memoryEntry
	for _, sess := range snap.State.Sessions {
		if sess.ID == snap.State.ActiveSessionID {
			for _, m := range sess.Context.Memory.Workspace {
				wsMem = append(wsMem, memoryEntry{k: m.Key, v: m.Value})
			}
			for _, m := range sess.Context.Memory.Global {
				glMem = append(glMem, memoryEntry{k: m.Key, v: m.Value})
			}
			break
		}
	}
	s.wsMemory = wsMem
	s.glMemory = glMem
	s.vm = vm
	s.requestInvalidate()
}

func (s *appStore) notify() {
	s.post(s.syncNow)
}

func (s *appStore) setTheme(name string) {
	norm := desktopview.NormalizeTheme(name)
	s.themeName = norm
	s.themeDirty = true
	if s.ctrl != nil {
		s.ctrl.SetTheme(norm)
	}
	s.syncNow()
}

func (s *appStore) selectSession(agentID, sessionID string) {
	s.activeView = "session"
	if s.ctrl != nil {
		s.ctrl.SelectSessionForAgent(agentID, sessionID)
	}
	s.syncNow()
}

func (s *appStore) goHome() {
	s.activeView = "home"
	s.syncNow()
}

func (s *appStore) newSession() {
	s.activeView = "session"
	if s.ctrl != nil {
		s.ctrl.NewSession()
	}
	s.syncNow()
}

func (s *appStore) newSessionInProject(projectID, agentID string) {
	s.activeView = "session"
	if s.ctrl != nil {
		s.ctrl.NewSessionInProject(projectID, agentID)
	}
	s.syncNow()
}

func (s *appStore) newSessionInWorktree(projectID, agentID string) {
	s.activeView = "session"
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
	next := !s.rightBarOpen
	s.rightBarOpen = next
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

func (s *appStore) recordRightBarClosed() {
	if s.ctrl != nil {
		snap := s.ctrl.Snapshot()
		key := s.activeDraftKey(snap)
		s.mu.Lock()
		s.userClosedRightBar[key] = true
		s.mu.Unlock()
	}
	s.syncNow()
}

func (s *appStore) openSettings(tab string) {
	norm := desktopview.NormalizeSettingsTab(tab)
	if norm == "profiles" {
		norm = "agents"
		s.agentsSubTab = "profiles"
	}
	s.settingsTab = norm
	s.settingsDetailKind = ""
	s.settingsDetailID = ""
	s.settingsDirty = false
	s.settingsDirtyBar = false
	s.settingsPendingNav = ""
	s.confirmDeleteMCP = ""
	s.confirmDeleteProvider = ""
	s.confirmDeleteAgent = ""
	s.modalNotice = ""
	s.modalError = ""
	s.modal = "settings"
	s.modalOpen = true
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
			if s.agentsSubTab == "profiles" {
				s.ctrl.RefreshAllProfileModelsAsync()
			}
		}
	}
	s.syncNow()
}

func (s *appStore) openProjectModal(projectID string) {
	s.modalProjectID = projectID
	s.confirmRemoveProj = ""
	s.projNewFolderPath = ""
	s.modalNotice = ""
	s.modalError = ""
	s.projInitDone = ""
	s.modal = "project"
	s.modalOpen = true
	s.syncNow()
}

func (s *appStore) openImageViewer(attachmentID string) {
	s.imageID = attachmentID
	s.imageZoom = 100
	s.imageRotate = 0
	s.modal = "image"
	s.modalOpen = true
	s.syncNow()
}

func (s *appStore) openRemotePicker(agentID string) {
	s.modal = "remote-picker"
	s.modalOpen = true
	s.remotePickerErr = ""
	if s.ctrl != nil {
		go func() {
			list, err := s.ctrl.ListRemoteDirectories(agentID, "")
			s.post(func() {
				if err != nil {
					s.remotePickerErr = err.Error()
					s.syncNow()
					return
				}
				entries := make([]model.RemoteDirItemView, 0, len(list.Entries))
				for _, e := range list.Entries {
					entries = append(entries, model.RemoteDirItemView{Name: e.Name, Path: e.Path})
				}
				s.remotePicker = &model.RemotePickerView{
					AgentID: agentID,
					Path:    list.Path,
					Parent:  list.Parent,
					Entries: entries,
				}
				s.syncNow()
			})
		}()
	}
	s.syncNow()
}

func (s *appStore) navigateRemotePicker(agentID, dir string) {
	if s.ctrl == nil {
		return
	}
	s.remotePickerErr = ""
	go func() {
		list, err := s.ctrl.ListRemoteDirectories(agentID, dir)
		s.post(func() {
			if err != nil {
				s.remotePickerErr = err.Error()
				s.syncNow()
				return
			}
			entries := make([]model.RemoteDirItemView, 0, len(list.Entries))
			for _, e := range list.Entries {
				entries = append(entries, model.RemoteDirItemView{Name: e.Name, Path: e.Path})
			}
			s.remotePicker = &model.RemotePickerView{
				AgentID: agentID,
				Path:    list.Path,
				Parent:  list.Parent,
				Entries: entries,
			}
			s.syncNow()
		})
	}()
}

func (s *appStore) closeModal(force bool) {
	if !force && s.modal == "settings" && s.settingsDirty {
		s.settingsPendingNav = "__close__"
		s.settingsDirtyBar = true
		s.requestInvalidate()
		return
	}
	s.settingsDirty = false
	s.settingsDirtyBar = false
	s.settingsPendingNav = ""
	s.modal = ""
	s.modalOpen = false
	s.confirmRemoveProj = ""
	s.confirmDeleteMCP = ""
	s.confirmDeleteProvider = ""
	s.confirmDeleteAgent = ""
	s.modalNotice = ""
	s.modalError = ""
	s.syncNow()
}

func (s *appStore) switchSettingsTab(tab string) {
	if s.settingsDirty {
		s.settingsPendingNav = "tab:" + tab
		s.settingsDirtyBar = true
		s.requestInvalidate()
		return
	}
	s.openSettings(tab)
}

func (s *appStore) discardSettingsAndContinue() {
	pending := s.settingsPendingNav
	s.settingsDirty = false
	s.settingsDirtyBar = false
	s.settingsPendingNav = ""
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
	s.composerError = errMsg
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
		s.composerError = msg
		s.mu.Unlock()
		s.syncNow()
		return
	}
	tmpPath, width, height, err := imageprep.ValidateAndWriteTempPNG(data)
	if err != nil {
		msg := err.Error()
		s.draftErrorBySession[key] = msg
		s.composerError = msg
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
	s.composerError = ""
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
	text := strings.TrimSpace(s.composerText)
	snap := s.ctrl.Snapshot()
	key := s.activeDraftKey(snap)
	s.mu.Lock()
	atts := append([]desktopstate.AttachmentState(nil), s.draftAttachmentsBySession[key]...)
	s.mu.Unlock()
	subs := append([]string(nil), s.requestedSubagents...)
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
		s.composerError = errMsg
		s.mu.Lock()
		s.draftErrorBySession[key] = errMsg
		s.mu.Unlock()
		s.requestInvalidate()
		return
	}
	s.composerText = ""
	s.composerError = ""
	s.requestedSubagents = nil
	s.suggestOpen = false
	s.timelineFollow = true
	s.timelineList.FollowEnd = true
	s.timelineList.ScrollToEnd()
	s.activeView = "session"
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
	s.requestInvalidate()
}

func (s *appStore) showToast(msg string) {
	s.statusToast = msg
	s.mu.Lock()
	s.pendingToasts = append(s.pendingToasts, feedback.ToastProps{
		Title: msg,
		Type:  feedback.ToastDefault,
	})
	s.mu.Unlock()
	s.requestInvalidate()
}

func (s *appStore) drainToasts(c *ui.Context) {
	s.mu.Lock()
	if len(s.pendingToasts) == 0 {
		s.mu.Unlock()
		return
	}
	list := s.pendingToasts
	s.pendingToasts = nil
	s.mu.Unlock()
	for _, t := range list {
		feedback.ShowToast(c, t)
	}
}

func (s *appStore) copyText(c *ui.Context, text, label string) {
	if c != nil {
		c.WriteClipboard(text)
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
