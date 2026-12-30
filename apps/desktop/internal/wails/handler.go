//go:build desktop_wails

package wailsdesktop

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/model"
)

//go:embed assets/*
var embeddedAssets embed.FS

// maxPooledBufferBytes prevents a single oversized HTML partial from pinning
// memory inside the buffer pool (memory-first P0).
const maxPooledBufferBytes = 64 << 10

const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:; connect-src 'self'; object-src 'none'; base-uri 'none'"

var renderBufPool = sync.Pool{
	New: func() any {
		return new(bytes.Buffer)
	},
}

func acquireBuffer() *bytes.Buffer {
	buf := renderBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	return buf
}

func releaseBuffer(buf *bytes.Buffer) {
	if buf.Cap() > maxPooledBufferBytes {
		return
	}
	buf.Reset()
	renderBufPool.Put(buf)
}

type questionDraftState struct {
	step    int
	answers []string
}

type syncDigestSet struct {
	view                string
	sessionID           string
	rightBarOpen        bool
	rightBarTab         string
	sidebarCollapsed    bool
	termID              string
	termRunning         bool
	sidebar             uint64
	hasSidebar          bool
	topbar              uint64
	hasTopbar           bool
	home                uint64
	hasHome             bool
	goalStrip           uint64
	hasGoalStrip        bool
	timeline            uint64
	hasTimeline         bool
	liveAgentsDock      uint64
	hasLiveAgentsDock   bool
	inboxDock           uint64
	hasInboxDock        bool
	attachments         uint64
	hasAttachments      bool
	composerError       uint64
	hasComposerError    bool
	composerControls    uint64
	hasComposerControls bool
	composerSubmit      uint64
	hasComposerSubmit   bool
	composerBusyHint    uint64
	hasComposerBusy     bool
	rightBar            uint64
	hasRightBar         bool
	termHead            uint64
	hasTermHead         bool
	termErr             uint64
	hasTermErr          bool
	termScreen          uint64
	hasTermScreen       bool
	modalKey            string
	settingsNav         uint64
	hasSettingsNav      bool
	authHost            uint64
	hasAuthHost         bool
	agentsLive          uint64
	hasAgentsLive       bool
	profilesCatalog     uint64
	hasProfilesCatalog  bool
	updatesBanner       uint64
	hasUpdatesBanner    bool
	updatesHost         uint64
	hasUpdatesHost      bool
}

type uiState struct {
	mu                        sync.Mutex
	theme                     string
	view                      string
	hostID                    string
	expandedProjID            string
	expandedProjIDs           map[string]bool
	expandedInit              bool
	projectCollapsed          bool
	sidebarCollapsed          bool
	projectsCollapsed         bool
	pinnedCollapsed           bool
	rightBarOpen              bool
	rightBarTab               string
	rightBarExpanded          bool
	termMenuOpen              bool
	activeTerminalID          string
	nativeTerm                nativeTermHost
	termRawHistory            func(string) []byte
	nativeTermTheme           string
	nativeTermActiveID        string
	nativeTermIDs             map[string]struct{}
	composerMenu              string // "" | "model" | "reasoning" | "permission"
	switcherOpen              bool
	sessionMenuID             string
	sessionMenuScope          string
	confirmDeleteID           string
	renamingSessionID         string
	renamingSessionScope      string
	filterMode                string
	agentFilter               string
	filterOpen                bool
	searchOpen                bool
	showAllSessions           bool
	showAllProjIDs            map[string]bool
	query                     string
	timelineLimit             int
	modal                     string
	settingsTab               string
	settingsDetailKind        string // "" | "new" | "edit"
	settingsDetailID          string
	settingsPreset            string
	authAgentID               string
	permSubTab                string // "policy" | "rules" | "safety"
	agentsSubTab              string // "runtimes" | "profiles"
	modalProjectID            string
	confirmRemoveProjectKey   string
	modalNotice               string
	modalError                string
	confirmUpdateBusy         bool
	updateBusySessions        int
	updateBusyTerminals       int
	authMethodBusy            map[string]string
	formDrafts                model.FormDrafts
	remotePicker              *model.RemotePickerView
	sshConfigHosts            []model.SSHConfigHostView
	imageID                   string
	imageZoom                 int
	imageRotate               int
	lastSyncedRevision        uint64
	syncedOnce                bool
	syncGen                   uint64
	syncDigests               syncDigestSet
	questionDrafts            map[string]questionDraftState
	draftAttachmentsBySession map[string][]desktopstate.AttachmentState
	draftErrorBySession       map[string]string
	pickImages                func() ([]string, error)
}

const (
	maxDraftAttachments = 8
	newDraftKey         = "__new__"
)

func draftKeyFor(agentID, sessionID string) string {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return newDraftKey
	}
	aid := strings.ToLower(strings.TrimSpace(agentID))
	if aid == "" {
		aid = controller.ProtonmanAgentID
	}
	return aid + "\x00" + sid
}

func (u *uiState) activeDraftKeyLocked(snap controller.Snapshot) string {
	if u.view != "session" {
		return newDraftKey
	}
	return draftKeyFor(snap.State.ActiveAgentID, snap.State.ActiveSessionID)
}

func (u *uiState) activeDraftKey(snap controller.Snapshot) string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.activeDraftKeyLocked(snap)
}

func (u *uiState) setDraftError(key, msg string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.setDraftErrorLocked(key, msg)
}

func (u *uiState) setDraftErrorLocked(key, msg string) {
	if u.draftErrorBySession == nil {
		u.draftErrorBySession = make(map[string]string)
	}
	if msg == "" {
		delete(u.draftErrorBySession, key)
		return
	}
	u.draftErrorBySession[key] = msg
}

func (u *uiState) clearDraftLocked(agentID, sessionID string) {
	key := draftKeyFor(agentID, sessionID)
	delete(u.draftAttachmentsBySession, key)
	delete(u.draftErrorBySession, key)
}

func parseFormOrBadRequest(w http.ResponseWriter, r *http.Request) bool {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form data", http.StatusBadRequest)
		return false
	}
	return true
}

func newUIState(initialTheme string) *uiState {
	return &uiState{
		theme:         normalizeTheme(initialTheme),
		view:          "home",
		hostID:        controller.ProtonmanAgentID,
		filterMode:    "all",
		rightBarTab:   "overview",
		settingsTab:   "general",
		permSubTab:    "policy",
		agentsSubTab:  "runtimes",
		timelineLimit: defaultTimelinePageSize,
		imageZoom:     100,
	}
}

func normalizeFilterMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "pinned", "running":
		return strings.ToLower(strings.TrimSpace(mode))
	default:
		return "all"
	}
}

func normalizeSettingsTab(tab string) string {
	switch strings.ToLower(strings.TrimSpace(tab)) {
	case "general", "agents", "profiles", "auth", "providers", "mcp", "permissions", "remote", "about":
		return strings.ToLower(strings.TrimSpace(tab))
	default:
		return "general"
	}
}

func normalizePermSubTab(sub string) string {
	switch strings.ToLower(strings.TrimSpace(sub)) {
	case "rules", "safety":
		return strings.ToLower(strings.TrimSpace(sub))
	default:
		return "policy"
	}
}

func normalizeAgentsSubTab(sub string) string {
	if strings.ToLower(strings.TrimSpace(sub)) == "profiles" {
		return "profiles"
	}
	return "runtimes"
}

func normalizeTheme(theme string) string {
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case "system", "mocha", "latte", "frappe", "macchiato":
		return strings.ToLower(strings.TrimSpace(theme))
	default:
		return "mocha"
	}
}

func normalizeRightBarTab(tab string) string {
	switch strings.ToLower(strings.TrimSpace(tab)) {
	case "terminal":
		return "terminal"
	default:
		return "overview"
	}
}

func (u *uiState) closePopoversLocked() {
	u.switcherOpen = false
	u.filterOpen = false
	u.termMenuOpen = false
	u.composerMenu = ""
	u.sessionMenuID = ""
	u.sessionMenuScope = ""
	u.confirmDeleteID = ""
}

func (u *uiState) ensureExpandedInitLocked(snap controller.Snapshot) {
	if u.expandedInit {
		return
	}
	u.expandedProjIDs = make(map[string]bool)
	if u.expandedProjID != "" && !u.projectCollapsed {
		u.expandedProjIDs[u.expandedProjID] = true
		u.expandedInit = true
		return
	}
	if u.projectCollapsed {
		u.expandedInit = true
		return
	}
	if snap.ExpandedProjectsSet {
		for _, id := range snap.ExpandedProjects {
			if trimmed := strings.TrimSpace(id); trimmed != "" {
				u.expandedProjIDs[trimmed] = true
			}
		}
		u.expandedInit = true
		return
	}
	if initial := resolveExpandedProjID(snap, u.hostID, u.expandedProjID, false); initial != "" {
		u.expandedProjIDs[initial] = true
	}
	u.expandedInit = true
}

func (u *uiState) expandedIDsListLocked() []string {
	if len(u.expandedProjIDs) == 0 {
		return nil
	}
	out := make([]string, 0, len(u.expandedProjIDs))
	for id, open := range u.expandedProjIDs {
		if open {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

func (u *uiState) resetSyncDigests() {
	u.mu.Lock()
	u.resetSyncDigestsLocked()
	u.mu.Unlock()
}

func (u *uiState) resetSyncDigestsLocked() {
	u.syncGen++
	u.syncDigests = syncDigestSet{}
	u.syncedOnce = false
	u.lastSyncedRevision = 0
}

func (u *uiState) clearSettingsDetailLocked() {
	u.settingsDetailKind = ""
	u.settingsDetailID = ""
	u.settingsPreset = ""
	u.formDrafts = model.FormDrafts{}
}

type uiViewSnapshot struct {
	theme                   string
	view                    string
	hostID                  string
	expandedProjID          string
	expandedProjIDs         map[string]bool
	expandedInit            bool
	projectCollapsed        bool
	sidebarCollapsed        bool
	projectsCollapsed       bool
	pinnedCollapsed         bool
	rightBarOpen            bool
	rightBarTab             string
	rightBarExpanded        bool
	termMenuOpen            bool
	activeTerminalID        string
	nativeTermEnabled       bool
	composerMenu            string
	switcherOpen            bool
	sessionMenuID           string
	sessionMenuScope        string
	confirmDeleteID         string
	renamingSessionID       string
	renamingSessionScope    string
	filterMode              string
	agentFilter             string
	filterOpen              bool
	searchOpen              bool
	showAllSessions         bool
	showAllProjIDs          map[string]bool
	query                   string
	timelineLimit           int
	modal                   string
	settingsTab             string
	settingsDetailKind      string
	settingsDetailID        string
	settingsPreset          string
	authAgentID             string
	permSubTab              string
	agentsSubTab            string
	modalProjectID          string
	confirmRemoveProjectKey string
	modalNotice             string
	modalError              string
	confirmUpdateBusy       bool
	updateBusySessions      int
	updateBusyTerminals     int
	remotePicker            *model.RemotePickerView
	sshConfigHosts          []model.SSHConfigHostView
	imageID                 string
	imageZoom               int
	imageRotate             int
	questionSteps           map[string]int
	draftAttachments        []desktopstate.AttachmentState
	draftError              string
}

func (u *uiState) viewSnapshotLocked(snap controller.Snapshot) uiViewSnapshot {
	var qSteps map[string]int
	if len(u.questionDrafts) > 0 {
		live := make(map[string]struct{}, len(snap.State.QuestionInbox))
		for _, qItem := range snap.State.QuestionInbox {
			if len(qItem.Questions) > 0 {
				live[qItem.RequestID] = struct{}{}
			}
		}
		for reqID, draft := range u.questionDrafts {
			if _, ok := live[reqID]; !ok {
				delete(u.questionDrafts, reqID)
				continue
			}
			if qSteps == nil {
				qSteps = make(map[string]int, len(u.questionDrafts))
			}
			qSteps[reqID] = draft.step
		}
	}
	key := u.activeDraftKeyLocked(snap)
	var draftAtts []desktopstate.AttachmentState
	if items := u.draftAttachmentsBySession[key]; len(items) > 0 {
		draftAtts = append([]desktopstate.AttachmentState(nil), items...)
	}
	draftErr := u.draftErrorBySession[key]
	var expandedCopy map[string]bool
	if len(u.expandedProjIDs) > 0 {
		expandedCopy = make(map[string]bool, len(u.expandedProjIDs))
		for k, v := range u.expandedProjIDs {
			if v {
				expandedCopy[k] = true
			}
		}
	}
	var showAllCopy map[string]bool
	if len(u.showAllProjIDs) > 0 {
		showAllCopy = make(map[string]bool, len(u.showAllProjIDs))
		for k, v := range u.showAllProjIDs {
			if v {
				showAllCopy[k] = true
			}
		}
	}
	return uiViewSnapshot{
		theme:                   u.theme,
		view:                    u.view,
		hostID:                  u.hostID,
		expandedProjID:          u.expandedProjID,
		expandedProjIDs:         expandedCopy,
		expandedInit:            u.expandedInit,
		projectCollapsed:        u.projectCollapsed,
		sidebarCollapsed:        u.sidebarCollapsed,
		projectsCollapsed:       u.projectsCollapsed,
		pinnedCollapsed:         u.pinnedCollapsed,
		rightBarOpen:            u.rightBarOpen,
		rightBarTab:             u.rightBarTab,
		rightBarExpanded:        u.rightBarExpanded,
		termMenuOpen:            u.termMenuOpen,
		activeTerminalID:        u.activeTerminalID,
		nativeTermEnabled:       u.nativeTerm != nil && u.nativeTerm.Supported(),
		composerMenu:            u.composerMenu,
		switcherOpen:            u.switcherOpen,
		sessionMenuID:           u.sessionMenuID,
		sessionMenuScope:        u.sessionMenuScope,
		confirmDeleteID:         u.confirmDeleteID,
		renamingSessionID:       u.renamingSessionID,
		renamingSessionScope:    u.renamingSessionScope,
		filterMode:              u.filterMode,
		agentFilter:             u.agentFilter,
		filterOpen:              u.filterOpen,
		searchOpen:              u.searchOpen,
		showAllSessions:         u.showAllSessions,
		showAllProjIDs:          showAllCopy,
		query:                   u.query,
		timelineLimit:           u.timelineLimit,
		modal:                   u.modal,
		settingsTab:             u.settingsTab,
		settingsDetailKind:      u.settingsDetailKind,
		settingsDetailID:        u.settingsDetailID,
		settingsPreset:          u.settingsPreset,
		authAgentID:             u.authAgentID,
		permSubTab:              u.permSubTab,
		agentsSubTab:            u.agentsSubTab,
		modalProjectID:          u.modalProjectID,
		confirmRemoveProjectKey: u.confirmRemoveProjectKey,
		modalNotice:             u.modalNotice,
		modalError:              u.modalError,
		confirmUpdateBusy:       u.confirmUpdateBusy,
		updateBusySessions:      u.updateBusySessions,
		updateBusyTerminals:     u.updateBusyTerminals,
		remotePicker:            u.remotePicker,
		sshConfigHosts:          append([]model.SSHConfigHostView(nil), u.sshConfigHosts...),
		imageID:                 u.imageID,
		imageZoom:               u.imageZoom,
		imageRotate:             u.imageRotate,
		questionSteps:           qSteps,
		draftAttachments:        draftAtts,
		draftError:              draftErr,
	}
}

func (u *uiState) buildViewModel(ctrl runtimeController) model.ViewModel {
	return u.buildViewModelWithOptions(ctrl, true)
}

func (u *uiState) buildViewModelNoTimeline(ctrl runtimeController) model.ViewModel {
	return u.buildViewModelWithOptions(ctrl, false)
}

func (u *uiState) buildViewModelWithOptions(ctrl runtimeController, includeTimeline bool) model.ViewModel {
	snap := ctrl.Snapshot()
	u.mu.Lock()
	uvs := u.viewSnapshotLocked(snap)
	drafts := u.formDrafts
	u.mu.Unlock()
	vm := buildViewModelFromSnapshot(snap, uvs, time.Now(), includeTimeline)
	vm.FormDrafts = drafts
	u.applyAuthBusyMethods(&vm)
	syncNativeTermState(u, vm)
	return vm
}

func (u *uiState) setAuthBusyMethod(agentID, methodID string) {
	id := strings.ToLower(strings.TrimSpace(agentID))
	if id == "" {
		id = controller.ProtonmanAgentID
	}
	u.mu.Lock()
	if u.authMethodBusy == nil {
		u.authMethodBusy = make(map[string]string)
	}
	u.authMethodBusy[id] = strings.TrimSpace(methodID)
	u.mu.Unlock()
}

func (u *uiState) applyAuthBusyMethods(vm *model.ViewModel) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.authMethodBusy) == 0 {
		return
	}
	if vm.Auth.Busy {
		vm.Auth.BusyMethodID = u.authMethodBusy[controller.ProtonmanAgentID]
	} else {
		delete(u.authMethodBusy, controller.ProtonmanAgentID)
	}
	for i := range vm.Agents {
		if vm.Agents[i].IsProtonman {
			continue
		}
		if vm.Agents[i].AuthBusy {
			vm.Agents[i].AuthBusyMethodID = u.authMethodBusy[vm.Agents[i].ID]
		} else {
			delete(u.authMethodBusy, vm.Agents[i].ID)
		}
	}
	if vm.PendingAuthAgent != nil && vm.PendingAuthAgent.AuthBusy {
		vm.PendingAuthAgent.AuthBusyMethodID = u.authMethodBusy[vm.PendingAuthAgent.ID]
	}
}

func newHandler(ctrl runtimeController, ui *uiState) http.Handler {
	mux := http.NewServeMux()
	assetSub, err := fs.Sub(embeddedAssets, "assets")
	if err != nil {
		panic(err)
	}
	assetHandler := http.StripPrefix("/assets/", http.FileServer(http.FS(assetSub)))
	mux.Handle("GET /assets/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		assetHandler.ServeHTTP(w, r)
	}))

	registerShellRoutes(mux, ctrl, ui)
	registerSessionRoutes(mux, ctrl, ui)
	registerRightBarRoutes(mux, ctrl, ui)
	registerSettingsRoutes(mux, ctrl, ui)
	registerAgentRoutes(mux, ctrl, ui)
	registerRemoteRoutes(mux, ctrl, ui)
	registerProjectRoutes(mux, ctrl, ui)
	registerMediaRoutes(mux, ctrl, ui)
	registerUpdateRoutes(mux, ctrl, ui)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodDelete {
			if !isAllowedMutationOrigin(r) {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func isAllowedMutationOrigin(r *http.Request) bool {
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	scheme := strings.ToLower(parsed.Scheme)
	host := strings.ToLower(parsed.Hostname())
	switch scheme {
	case "wails":
		return host == "wails" || host == "wails.localhost"
	case "http", "https":
		return host == "wails.localhost"
	default:
		return false
	}
}

func renderComponent(w http.ResponseWriter, r *http.Request, status int, comp templ.Component) {
	buf := acquireBuffer()
	defer releaseBuffer(buf)
	if err := comp.Render(r.Context(), buf); err != nil {
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}
