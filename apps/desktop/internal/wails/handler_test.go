//go:build desktop_wails

package wailsdesktop

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshconnection"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/model"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

type fakeController struct {
	mu                 sync.Mutex
	snap               controller.Snapshot
	prompts            []string
	lastImagePaths     []string
	lastExpanded       controller.ExpandedPrompt
	cancels            int
	themes             []string
	runtimeModel       string
	runtimeReason      string
	runtimePermMode    string
	toggledSkills      []string
	resolvedPerms      []string
	resolvedQs         []desktopstate.QuestionResponse
	termStarted        int
	termWrites         []string
	termResizes        []string
	termCleared        []string
	termKilled         []string
	termClosed         []string
	authCalls          []string
	savedProviders     []controller.ProvidersSaveParams
	deletedProvs       []string
	savedMCP           []string
	removedMCP         []string
	mcpReconnects      int
	savedPerms         *controller.PermissionSettingsSnapshot
	savedProfiles      *controller.ProfileSettingsSnapshot
	refreshedModels    []string
	allModelsRefreshed int
	savedProject       *userstores.ProjectWorkspaceSettings
	removedProjects    []string
	expandedSaved      [][]string
	newSessionCalls    [][2]string
	worktreeCalls      [][2]string
	projRefreshes      int
	sshProfiles        []sshconnection.Profile
	sshConfigHosts     []sshconnection.ConfigHostEntry
	sshActions         []string
	renamedSessions    []string
	deletedSessions    []string
	remoteAdded        []string
	remoteListing      controller.RemoteDirList
	agentActions       []string
	updateActions      []string
	applyErr           error
}

func newFakeController() *fakeController {
	timeline := make([]desktopstate.TimelineItem, 0, 75)
	for i := range 75 {
		timeline = append(timeline, desktopstate.TimelineItem{
			ID:   fmt.Sprintf("m-%d", i),
			Kind: desktopstate.TimelineAssistant,
			Text: fmt.Sprintf("message %d", i),
		})
	}
	return &fakeController{
		snap: controller.Snapshot{
			Connection: controller.ConnectionConnected,
			Theme:      "mocha",
			State: desktopstate.State{
				ActiveProjectID: "p1",
				ActiveSessionID: "s1",
				ActiveAgentID:   controller.ProtonmanAgentID,
				Projects: []desktopstate.ProjectState{
					{ID: "p1", Name: "protonman", Folders: []desktopstate.ProjectFolder{{Path: "/work/proton"}}},
				},
				Sessions: []desktopstate.SessionState{
					{
						ID:             "s1",
						AgentID:        controller.ProtonmanAgentID,
						ProjectID:      "p1",
						Title:          "Phase 1 live controller",
						LastActivityAt: time.Now(),
						Timeline:       timeline,
					},
				},
			},
		},
	}
}

func (f *fakeController) Snapshot() controller.Snapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snap
}

func (f *fakeController) SelectSessionForAgent(agentID, sessionID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap.State.ActiveAgentID = agentID
	f.snap.State.ActiveSessionID = sessionID
}

func (f *fakeController) SelectProject(projectID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap.State.ActiveProjectID = projectID
}

func (f *fakeController) NewSession() {}

func (f *fakeController) NewSessionInProject(projectID, agentID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.newSessionCalls = append(f.newSessionCalls, [2]string{projectID, agentID})
}

func (f *fakeController) NewSessionInWorktree(projectID, agentID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.worktreeCalls = append(f.worktreeCalls, [2]string{projectID, agentID})
}

func (f *fakeController) SetTheme(theme string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.themes = append(f.themes, theme)
	f.snap.Theme = theme
}

func (f *fakeController) SetFilterMode(mode string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap.FilterMode = mode
}

func (f *fakeController) SetExpandedProjects(ids []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := append([]string(nil), ids...)
	f.expandedSaved = append(f.expandedSaved, cp)
	f.snap.ExpandedProjects = cp
	f.snap.ExpandedProjectsSet = true
}

func (f *fakeController) TogglePinSession(sessionID string, agentIDs ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	agentID := controller.ProtonmanAgentID
	if len(agentIDs) > 0 && agentIDs[0] != "" {
		agentID = agentIDs[0]
	}
	key := desktopstate.SessionRefStorageKey(desktopstate.SessionRef{AgentID: agentID, SessionID: sessionID})
	for i, existing := range f.snap.PinnedSessions {
		if existing == key || existing == sessionID {
			f.snap.PinnedSessions = append(f.snap.PinnedSessions[:i], f.snap.PinnedSessions[i+1:]...)
			return
		}
	}
	f.snap.PinnedSessions = append(f.snap.PinnedSessions, key)
}

func (f *fakeController) DeleteSessionAsync(sessionID string, agentIDs ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletedSessions = append(f.deletedSessions, sessionID)
}
func (f *fakeController) RenameSession(sessionID, newTitle string, agentIDs ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.renamedSessions = append(f.renamedSessions, sessionID+":"+newTitle)
}

func (f *fakeController) RefreshSessionsAsync() {}

func (f *fakeController) SendExpandedPrompt(p controller.ExpandedPrompt) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prompts = append(f.prompts, p.TurnPrompt)
	f.lastImagePaths = append([]string(nil), p.ImagePaths...)
	f.lastExpanded = p
	return ""
}

func (f *fakeController) CancelPrompt() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancels++
}

func (f *fakeController) SetRuntimeModel(provider, model string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runtimeModel = provider + "|" + model
}

func (f *fakeController) SetRuntimeReasoning(value string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runtimeReason = value
}

func (f *fakeController) SetRuntimePermissionMode(value string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runtimePermMode = value
}

func (f *fakeController) ToggleSkill(sessionID, skillName string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.toggledSkills = append(f.toggledSkills, sessionID+":"+skillName)
}

func (f *fakeController) ResolvePermission(requestID, optionID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resolvedPerms = append(f.resolvedPerms, requestID+":"+optionID)
}

func (f *fakeController) ResolveQuestion(requestID string, response desktopstate.QuestionResponse) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resolvedQs = append(f.resolvedQs, response)
}

func (f *fakeController) StartTerminal() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.termStarted++
	f.snap.TerminalActiveID = "term-1"
	f.snap.Terminals = []terminalservice.TerminalSnapshot{
		{
			ID:      "term-1",
			Title:   "shell",
			Running: true,
			Screen: terminalservice.TerminalScreen{
				Viewport: [][]terminalservice.TerminalCell{
					{{Text: "$"}, {Text: " "}, {Text: "l"}, {Text: "s"}},
				},
			},
		},
	}
}

func (f *fakeController) WriteTerminal(id string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.termWrites = append(f.termWrites, id+":"+string(data))
}

func (f *fakeController) ResizeTerminal(id string, cols, rows int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.termResizes = append(f.termResizes, fmt.Sprintf("%s:%dx%d", id, cols, rows))
}

func (f *fakeController) KillTerminal(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.termKilled = append(f.termKilled, id)
}

func (f *fakeController) ClearTerminal(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.termCleared = append(f.termCleared, id)
}

func (f *fakeController) CloseTerminal(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.termClosed = append(f.termClosed, id)
	kept := make([]terminalservice.TerminalSnapshot, 0, len(f.snap.Terminals))
	for _, t := range f.snap.Terminals {
		if t.ID != id {
			kept = append(kept, t)
		}
	}
	f.snap.Terminals = kept
	if f.snap.TerminalActiveID == id {
		f.snap.TerminalActiveID = ""
		if len(kept) > 0 {
			f.snap.TerminalActiveID = kept[0].ID
		}
	}
}

func (f *fakeController) RefreshAuthStatus() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.authCalls = append(f.authCalls, "refresh")
}

func (f *fakeController) Authenticate(methodID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.authCalls = append(f.authCalls, "login:"+methodID)
}

func (f *fakeController) Logout() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.authCalls = append(f.authCalls, "logout")
}

func (f *fakeController) RefreshProvidersAsync() {}

func (f *fakeController) SaveProvider(params controller.ProvidersSaveParams, onDone func(err error)) {
	f.mu.Lock()
	f.savedProviders = append(f.savedProviders, params)
	f.mu.Unlock()
	if onDone != nil {
		onDone(nil)
	}
}

func (f *fakeController) DeleteProvider(providerName string, onDone func(err error)) {
	f.mu.Lock()
	f.deletedProvs = append(f.deletedProvs, providerName)
	f.mu.Unlock()
	if onDone != nil {
		onDone(nil)
	}
}

func (f *fakeController) SaveMCPIntegration(name, command, argsJSON, envJSON string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.savedMCP = append(f.savedMCP, name+":"+command)
	f.snap.State.Integrations = append(f.snap.State.Integrations, desktopstate.MCPIntegrationState{Name: name, Command: command})
}

func (f *fakeController) RemoveMCPIntegration(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removedMCP = append(f.removedMCP, name)
}

func (f *fakeController) ReconnectMCP() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mcpReconnects++
}

func (f *fakeController) RefreshPermissionSettingsAsync() {}

func (f *fakeController) SavePermissionSettingsAsync(settings controller.PermissionSettingsSnapshot, onDone func(error)) {
	f.mu.Lock()
	cp := settings
	f.savedPerms = &cp
	f.snap.PermissionSettings = cp
	f.mu.Unlock()
	if onDone != nil {
		onDone(nil)
	}
}

func (f *fakeController) RefreshProfileSettingsAsync() {}

func (f *fakeController) SaveProfileSettingsAsync(settings controller.ProfileSettingsSnapshot, onDone func(error)) {
	f.mu.Lock()
	cp := settings
	f.savedProfiles = &cp
	f.snap.ProfileSettings = cp
	f.snap.ProfileSettingsLoaded = true
	f.mu.Unlock()
	if onDone != nil {
		onDone(nil)
	}
}

func (f *fakeController) SetAgentDefaultModel(agentID, model string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	agentID = strings.ToLower(strings.TrimSpace(agentID))
	model = strings.TrimSpace(model)
	if f.snap.AgentDefaultModels == nil {
		f.snap.AgentDefaultModels = make(map[string]string)
	}
	if model == "" {
		delete(f.snap.AgentDefaultModels, agentID)
	} else {
		f.snap.AgentDefaultModels[agentID] = model
	}
}

func (f *fakeController) SetAgentProfileModel(profile, model string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	profile = strings.ToLower(strings.TrimSpace(profile))
	model = strings.TrimSpace(model)
	if f.snap.AgentProfileModels == nil {
		f.snap.AgentProfileModels = make(map[string]string)
	}
	if model == "" {
		delete(f.snap.AgentProfileModels, profile)
	} else {
		f.snap.AgentProfileModels[profile] = model
	}
}

func (f *fakeController) RefreshAgentModelsAsync(agentID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refreshedModels == nil {
		f.refreshedModels = []string{}
	}
	f.refreshedModels = append(f.refreshedModels, agentID)
}

func (f *fakeController) RefreshAllProfileModelsAsync() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.allModelsRefreshed++
}

func (f *fakeController) SaveProjectSettings(settings userstores.ProjectWorkspaceSettings) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := settings
	f.savedProject = &cp
	return nil
}

func (f *fakeController) RemoveProject(workspaceKey string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removedProjects = append(f.removedProjects, workspaceKey)
	kept := make([]desktopstate.ProjectState, 0, len(f.snap.State.Projects))
	for _, p := range f.snap.State.Projects {
		if p.ID != workspaceKey && p.WorkspaceKey != workspaceKey {
			kept = append(kept, p)
		}
	}
	f.snap.State.Projects = kept
	return nil
}

func (f *fakeController) RefreshProjectAvailability() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.projRefreshes++
}

func (f *fakeController) SaveSSHConnection(profile sshconnection.Profile) (sshconnection.Profile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if profile.ID == "" {
		profile.ID = "dev-1"
	}
	f.sshProfiles = append(f.sshProfiles, profile)
	f.snap.SSHConnections = append(f.snap.SSHConnections, controller.SSHConnectionSnapshot{
		Profile: profile,
		State:   "disconnected",
	})
	return profile, nil
}

func (f *fakeController) DeleteSSHConnection(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sshActions = append(f.sshActions, "delete:"+id)
	f.snap.SSHConnections = nil
	return nil
}

func (f *fakeController) TestSSHConnection(id, _, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sshActions = append(f.sshActions, "test:"+id)
	return nil
}

func (f *fakeController) ConnectSSH(id, _, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sshActions = append(f.sshActions, "connect:"+id)
	for i := range f.snap.SSHConnections {
		if f.snap.SSHConnections[i].Profile.ID == id {
			f.snap.SSHConnections[i].State = "connected"
		}
	}
	return nil
}

func (f *fakeController) DisconnectSSH(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sshActions = append(f.sshActions, "disconnect:"+id)
	for i := range f.snap.SSHConnections {
		if f.snap.SSHConnections[i].Profile.ID == id {
			f.snap.SSHConnections[i].State = "disconnected"
		}
	}
	return nil
}

func (f *fakeController) OpenSSHRemoteSession(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sshActions = append(f.sshActions, "open:"+id)
	return nil
}

func (f *fakeController) ListSSHConfigHosts() []sshconnection.ConfigHostEntry {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sshconnection.ConfigHostEntry(nil), f.sshConfigHosts...)
}

func (f *fakeController) ListRemoteDirectories(agentID, remotePath string) (controller.RemoteDirList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.remoteListing, nil
}

func (f *fakeController) AddRemoteProject(agentID, remotePath, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.remoteAdded = append(f.remoteAdded, agentID+":"+remotePath+":"+name)
	return nil
}

func (f *fakeController) SetSelectedAgent(agentID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap.SelectedAgentID = agentID
	f.agentActions = append(f.agentActions, "select:"+agentID)
}

func (f *fakeController) SetAgentEnabled(agentID string, enabled bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agentActions = append(f.agentActions, fmt.Sprintf("toggle:%s:%t", agentID, enabled))
	for i := range f.snap.CLIAgents {
		if f.snap.CLIAgents[i].ID == agentID {
			f.snap.CLIAgents[i].Enabled = enabled
		}
	}
	return nil
}

func (f *fakeController) ConnectAgent(agentID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agentActions = append(f.agentActions, "connect:"+agentID)
	for i := range f.snap.CLIAgents {
		if f.snap.CLIAgents[i].ID == agentID {
			f.snap.CLIAgents[i].State = "connected"
		}
	}
	return nil
}

func (f *fakeController) DisconnectAgent(agentID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agentActions = append(f.agentActions, "disconnect:"+agentID)
	for i := range f.snap.CLIAgents {
		if f.snap.CLIAgents[i].ID == agentID {
			f.snap.CLIAgents[i].State = "idle"
		}
	}
	return nil
}

func (f *fakeController) SaveAgentConfig(cfg preferences.ACPAgentConfig) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agentActions = append(f.agentActions, "save:"+cfg.ID)
	return nil
}

func (f *fakeController) ResetOrDeleteAgent(agentID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agentActions = append(f.agentActions, "reset:"+agentID)
	return nil
}

func (f *fakeController) RecheckAgents() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agentActions = append(f.agentActions, "recheck")
}

func (f *fakeController) AuthenticateAgent(agentID, methodID string, remember bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agentActions = append(f.agentActions, fmt.Sprintf("auth:%s:%s:%t", agentID, methodID, remember))
}

func (f *fakeController) LogoutAgent(agentID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agentActions = append(f.agentActions, "logout:"+agentID)
}

func (f *fakeController) RefreshAgentAuthStatus(agentID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agentActions = append(f.agentActions, "auth-refresh:"+agentID)
}

func (f *fakeController) DismissAgentAuthPrompt(agentID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agentActions = append(f.agentActions, "auth-dismiss:"+agentID)
	for i := range f.snap.CLIAgents {
		if f.snap.CLIAgents[i].ID == agentID {
			f.snap.CLIAgents[i].PendingAuth = false
		}
	}
}

func (f *fakeController) NewSessionForAgent(agentID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.agentActions = append(f.agentActions, "new:"+agentID)
}

func (f *fakeController) CheckForUpdates() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updateActions = append(f.updateActions, "check")
}

func (f *fakeController) DownloadUpdate() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updateActions = append(f.updateActions, "download")
}

func (f *fakeController) CancelUpdateDownload() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updateActions = append(f.updateActions, "cancel")
}

func (f *fakeController) SkipUpdateVersion(version string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updateActions = append(f.updateActions, "skip:"+version)
}

func (f *fakeController) ApplyUpdate(confirmStop bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updateActions = append(f.updateActions, fmt.Sprintf("apply:%t", confirmStop))
	return f.applyErr
}

func (f *fakeController) DismissUpdateNotice() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updateActions = append(f.updateActions, "dismiss")
}

func (f *fakeController) SetUpdatePreferences(autoCheck, autoDownload bool, channel string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updateActions = append(f.updateActions, fmt.Sprintf("prefs:%t:%t:%s", autoCheck, autoDownload, channel))
	return nil
}

func TestPageSetsCSPAndRendersHome(t *testing.T) {
	ctrl := newFakeController()
	h := newHandler(ctrl, newUIState("mocha"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Fatalf("missing strict CSP header: %q", csp)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"/assets/htmx.min.js",
		"Home Overview",
		`id="home-body"`,
		`class="home-top-grid"`,
		`aria-current="page"`,
		"New conversations open in ",
		"1 session",
		"proton:refresh",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("GET / missing %q", want)
		}
	}
	if model.SSHHostMenuEnabled {
		for _, want := range []string{`aria-current="true"`, "1 project · online"} {
			if !strings.Contains(body, want) {
				t.Fatalf("GET / missing %q", want)
			}
		}
	}
	if strings.Contains(body, "Home stays active without stuck state") {
		t.Fatal("Home still contains dev jargon empty-state copy")
	}
}

func TestHomeDeltaSyncAndEmptyStates(t *testing.T) {
	ctrl := newFakeController()
	ui := newUIState("mocha")
	h := newHandler(ctrl, ui)

	// Initial page load + first sync updates #home-body.
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	if rec1.Code != http.StatusOK || !strings.Contains(rec1.Body.String(), `hx-target="#home-body"`) {
		t.Fatalf("first Home sync = %d, body=%.240s", rec1.Code, rec1.Body.String())
	}

	// Unchanged revision returns 204.
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	if rec2.Code != http.StatusNoContent {
		t.Fatalf("unchanged Home sync = %d, want 204", rec2.Code)
	}

	// Clearing recent sessions and advancing revision updates #home-body with empty state.
	ctrl.mu.Lock()
	ctrl.snap.State.Sessions = nil
	ctrl.snap.Revision++
	ctrl.mu.Unlock()
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	if rec3.Code != http.StatusOK || !strings.Contains(rec3.Body.String(), "No recent conversations yet.") {
		t.Fatalf("empty recent Home sync = %d, body=%.240s", rec3.Code, rec3.Body.String())
	}
	// Empty recent-list box must not render when there are no sessions.
	if strings.Contains(rec3.Body.String(), `class="recent-list"`) {
		t.Fatal("empty recent sessions must not render empty .recent-list container")
	}
}

func TestHomeClosesSearchAndSwitcherAtomically(t *testing.T) {
	ctrl := newFakeController()
	ui := newUIState("mocha")
	ui.view = "session"
	ui.searchOpen = true
	ui.query = "needle"
	ui.switcherOpen = true
	h := newHandler(ctrl, ui)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/views/home", nil))
	body := rec.Body.String()
	for _, want := range []string{`<hx-partial hx-target="#sidebar"`, `<hx-partial hx-target="#topbar"`, `<hx-partial hx-target="#workspace"`, `<hx-partial hx-target="#overlay-host"`, `aria-current="page"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("Home partial response missing %q", want)
		}
	}
	if strings.Contains(body, `id="popoverBackdrop"`) || strings.Contains(body, `id="sbSearchInput"`) {
		t.Fatal("Home click must close both switcher backdrop and search input")
	}
}

func TestTimelinePagesAndCapsDOMWindow(t *testing.T) {
	ctrl := newFakeController()
	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	body := rec.Body.String()
	if !strings.Contains(body, "Load earlier (15 hidden)") {
		t.Fatalf("expected paged timeline indicator, got snippet: %.240s", body)
	}
	if !strings.Contains(body, "message 74") || strings.Contains(body, "id=\"tl-m-0\"") {
		t.Fatal("default timeline window should render latest 60 items only")
	}

	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost, "/actions/timeline/more", nil))
	if !strings.Contains(rec2.Body.String(), "id=\"tl-m-0\"") {
		t.Fatal("Load earlier should reveal older messages")
	}
}

func TestPromptSendCancelAndXSSSafety(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.State.Sessions[0].Timeline[74].Text = "<script>alert(1)</script>"
	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)

	req := httptest.NewRequest(http.MethodPost, "/actions/prompt/send", strings.NewReader("prompt=hello+wails"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if len(ctrl.prompts) != 1 || ctrl.prompts[0] != "hello wails" {
		t.Fatalf("prompts = %#v, want [hello wails]", ctrl.prompts)
	}
	if strings.Contains(rec.Body.String(), "<script>alert(1)</script>") {
		t.Fatal("timeline item text was not HTML-escaped")
	}

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/actions/prompt/cancel", nil))
	if ctrl.cancels != 1 {
		t.Fatalf("cancels = %d, want 1", ctrl.cancels)
	}
}

func TestRefreshCoalescerCollapsesBursts(t *testing.T) {
	var count atomic.Int32
	c := newRefreshCoalescer(25*time.Millisecond, func() { count.Add(1) })
	defer c.Stop()
	for range 20 {
		c.Notify()
	}
	time.Sleep(60 * time.Millisecond)
	if got := count.Load(); got != 1 {
		t.Fatalf("coalesced emit count = %d, want 1", got)
	}
}

func TestBufferPoolDropsOversizedBuffers(t *testing.T) {
	buf := acquireBuffer()
	buf.Grow(maxPooledBufferBytes + 1024)
	releaseBuffer(buf)
	next := acquireBuffer()
	defer releaseBuffer(next)
	if next.Cap() > maxPooledBufferBytes {
		t.Fatalf("pool retained oversized buffer cap=%d > %d", next.Cap(), maxPooledBufferBytes)
	}
}

func TestUXUIProMaxFixes(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.State.Sessions[0].Timeline[74] = desktopstate.TimelineItem{
		ID:   "att-msg",
		Kind: desktopstate.TimelineUser,
		Text: "see image",
		Attachments: []desktopstate.AttachmentState{
			{ID: "img name.png", Name: "img name.png", MIME: "image/png", Width: 100, Height: 80, SizeBytes: 1234},
		},
	}
	ui := newUIState("mocha")
	h := newHandler(ctrl, ui)

	// Home uses h1, clean copy, and topbar gear icon.
	homeRec := httptest.NewRecorder()
	h.ServeHTTP(homeRec, httptest.NewRequest(http.MethodGet, "/", nil))
	homeBody := homeRec.Body.String()
	for _, want := range []string{`<h1>Home Overview</h1>`, `href="#i-settings"`} {
		if !strings.Contains(homeBody, want) {
			t.Fatalf("home missing %q", want)
		}
	}

	// Image viewer escapes attachment ID query param, uses h2, and labels zoom buttons.
	imgRec := httptest.NewRecorder()
	h.ServeHTTP(imgRec, httptest.NewRequest(http.MethodGet, "/modals/image-viewer?id=img+name.png", nil))
	imgBody := imgRec.Body.String()
	for _, want := range []string{
		`/assets/attachment?id=img+name.png`,
		`<h2>img name.png</h2>`,
		`aria-label="Zoom out"`,
		`aria-label="Zoom in"`,
	} {
		if !strings.Contains(imgBody, want) {
			t.Fatalf("image viewer missing %q: %.400s", want, imgBody)
		}
	}

	// Permissions uses sr-only radios, labeled checkboxes, and aria-current on active nav.
	permRec := httptest.NewRecorder()
	h.ServeHTTP(permRec, httptest.NewRequest(http.MethodGet, "/modals/settings/permissions?sub=safety", nil))
	permBody := permRec.Body.String()
	for _, want := range []string{`class="sr-only" type="radio"`, `<label class="kv-row check-row">`, `aria-current="page"`} {
		if !strings.Contains(permBody, want) {
			t.Fatalf("permissions modal missing %q", want)
		}
	}

	// CSS ships prefers-reduced-motion, focus-visible ring, and tabular-nums.
	cssRec := httptest.NewRecorder()
	h.ServeHTTP(cssRec, httptest.NewRequest(http.MethodGet, "/assets/app.css", nil))
	cssBody := cssRec.Body.String()
	for _, want := range []string{`prefers-reduced-motion: reduce`, `:focus-visible {`, `font-variant-numeric: tabular-nums;`} {
		if !strings.Contains(cssBody, want) {
			t.Fatalf("app.css missing %q", want)
		}
	}
}

func TestRemoveProjectTwoStepFlow(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.State.Projects[0].WorkspaceKey = "wk-p1"
	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)

	// Open project modal -> shows Remove Project button.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/project?id=p1", nil))
	if !strings.Contains(rec.Body.String(), "Remove Project") {
		t.Fatalf("project modal missing Remove Project button: %.400s", rec.Body.String())
	}

	// Step 1 (unconfirmed) -> asks confirmation, does not remove yet.
	step1 := postForm(h, "/actions/project/remove", "workspaceKey=wk-p1")
	if !strings.Contains(step1.Body.String(), "Confirm Remove") || len(ctrl.removedProjects) != 0 {
		t.Fatalf("unconfirmed remove should show Confirm Remove without removing: %.400s", step1.Body.String())
	}

	// Cancel -> restores default button without removing.
	cancelRec := postForm(h, "/actions/project/remove", "workspaceKey=wk-p1&cancel=true")
	if strings.Contains(cancelRec.Body.String(), "Confirm Remove") || len(ctrl.removedProjects) != 0 {
		t.Fatal("cancel should clear confirmation without removing")
	}

	// Step 2 (confirmed) -> calls RemoveProject, closes modal, returns to Home.
	_ = postForm(h, "/actions/project/remove", "workspaceKey=wk-p1")
	step2 := postForm(h, "/actions/project/remove", "workspaceKey=wk-p1&confirm=true")
	if len(ctrl.removedProjects) != 1 || ctrl.removedProjects[0] != "wk-p1" {
		t.Fatalf("removedProjects = %v, want [wk-p1]", ctrl.removedProjects)
	}
	if strings.Contains(step2.Body.String(), `id="modalBackdrop"`) || ui.buildViewModel(ctrl).View != "home" {
		t.Fatal("confirmed remove should close project modal and return to home")
	}
}

func TestSidebarSessionRenameDeleteAndMenu(t *testing.T) {
	ctrl := newFakeController()
	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)

	// Open session actions menu -> shows overlay backdrop, Rename, Delete.
	menuRec := postForm(h, "/actions/session/menu", "sessionId=s1")
	menuBody := menuRec.Body.String()
	for _, want := range []string{`id="popoverBackdrop"`, `role="menu"`, `Rename`, `Delete`, `aria-expanded="true"`} {
		if !strings.Contains(menuBody, want) {
			t.Fatalf("session menu missing %q: %.400s", want, menuBody)
		}
	}

	// Start rename -> shows inline input & cancel button.
	startRec := postForm(h, "/actions/session/rename-start", "sessionId=s1")
	if !strings.Contains(startRec.Body.String(), `id="sessRenameInput"`) || !strings.Contains(startRec.Body.String(), `id="btnCancelRename"`) {
		t.Fatalf("rename-start missing inline input: %.400s", startRec.Body.String())
	}

	// Cancel rename -> leaves controller untouched.
	cancelRec := postForm(h, "/actions/session/rename-cancel", "")
	if strings.Contains(cancelRec.Body.String(), `id="sessRenameInput"`) || len(ctrl.renamedSessions) != 0 {
		t.Fatal("rename-cancel should exit rename mode without renaming")
	}

	// Submit rename -> trims title and forwards to controller.
	_ = postForm(h, "/actions/session/rename-start", "sessionId=s1")
	renRec := postForm(h, "/actions/session/rename", "agentId=protonman&sessionId=s1&title=++Renamed+Title++")
	if strings.Contains(renRec.Body.String(), `id="sessRenameInput"`) {
		t.Fatal("rename should exit rename mode")
	}
	if len(ctrl.renamedSessions) != 1 || ctrl.renamedSessions[0] != "s1:Renamed Title" {
		t.Fatalf("renamedSessions = %v, want [s1:Renamed Title]", ctrl.renamedSessions)
	}

	// Delete step 1 (unconfirmed) -> asks confirmation, does not delete yet.
	del1 := postForm(h, "/actions/session/delete", "agentId=protonman&sessionId=s1")
	if !strings.Contains(del1.Body.String(), "Confirm delete") || len(ctrl.deletedSessions) != 0 {
		t.Fatalf("unconfirmed delete should ask Confirm delete without deleting: %.400s", del1.Body.String())
	}

	// Delete step 2 (confirmed) -> deletes active session and switches safely to home.
	del2 := postForm(h, "/actions/session/delete", "agentId=protonman&sessionId=s1&confirm=true")
	if len(ctrl.deletedSessions) != 1 || ctrl.deletedSessions[0] != "s1" {
		t.Fatalf("deletedSessions = %v, want [s1]", ctrl.deletedSessions)
	}
	if ui.buildViewModel(ctrl).View != "home" || strings.Contains(del2.Body.String(), `id="popoverBackdrop"`) {
		t.Fatal("confirmed delete of active session should close menu and return to home")
	}
}

func TestSidebarSmellFixes(t *testing.T) {
	ctrl := newFakeController()
	ui := newUIState("mocha")
	h := newHandler(ctrl, ui)

	// Collapsing the active/first project stays collapsed without disabling New Conversation.
	projID := ctrl.snap.State.Projects[0].ID
	rec := postForm(h, "/actions/project/toggle", "projectId="+projID)
	body := rec.Body.String()
	if strings.Contains(body, `class="proj-sessions"`) {
		t.Fatalf("active project should stay collapsed after toggle, got: %.400s", body)
	}
	vmCollapsed := ui.buildViewModel(ctrl)
	if vmCollapsed.ExpandedProjID != "" || vmCollapsed.ActiveProj == nil {
		t.Fatalf("expected ExpandedProjID=\"\" and non-nil ActiveProj, got expanded=%q active=%v", vmCollapsed.ExpandedProjID, vmCollapsed.ActiveProj)
	}

	// Expanding a project from the sidebar (without open=true) must not hijack Home view.
	_ = postForm(h, "/actions/project/toggle", "projectId="+projID)
	if ui.buildViewModel(ctrl).View != "home" {
		t.Fatalf("sidebar project expand hijacked view: got %q, want home", ui.buildViewModel(ctrl).View)
	}

	// Sidebar filter=pinned must NOT hide Home Recent or cross-host Search results.
	_ = postForm(h, "/actions/filter", "mode=pinned")
	vmFiltered := ui.buildViewModel(ctrl)
	if len(vmFiltered.Recent) == 0 {
		t.Fatal("sidebar pinned filter unexpectedly emptied Home Recent list")
	}
	_ = postForm(h, "/actions/search/toggle", "")
	srchRec := httptest.NewRecorder()
	h.ServeHTTP(srchRec, httptest.NewRequest(http.MethodGet, "/partials/search?q=Phase", nil))
	if !strings.Contains(srchRec.Body.String(), "Phase 1 live controller") {
		t.Fatalf("global search was unexpectedly blocked by sidebar pinned filter: %.300s", srchRec.Body.String())
	}

	// Search input must be wrapped with hx-morph-skip-children to preserve in-flight typing.
	pageRec := httptest.NewRecorder()
	h.ServeHTTP(pageRec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(pageRec.Body.String(), `class="sb-search-input-wrap" hx-morph-skip-children`) {
		t.Fatal("sbSearchInput missing hx-morph-skip-children wrapper")
	}

	// Global showAllSessions must not display Show Less on a small project (<= 6 sessions).
	_ = postForm(h, "/actions/sessions/show-all", "")
	_ = postForm(h, "/actions/search/toggle", "")
	_ = postForm(h, "/actions/filter", "mode=all")
	recAll := postForm(h, "/actions/popover/close", "")
	if strings.Contains(recAll.Body.String(), "Show Less") {
		t.Fatal("small project (<= 6 sessions) should not render Show Less when showAllSessions is true")
	}
}

func TestPhase2SidebarCollapseFilterAndModals(t *testing.T) {
	ctrl := newFakeController()
	ui := newUIState("mocha")
	h := newHandler(ctrl, ui)

	// Sidebar collapse/expand.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/actions/sidebar/toggle", nil))
	collapsedBody := rec.Body.String()
	if !strings.Contains(collapsedBody, `class="sidebar collapsed"`) ||
		!strings.Contains(collapsedBody, `class="sidebar-resizer hidden"`) ||
		!strings.Contains(collapsedBody, `id="btnSidebarExpand"`) ||
		!strings.Contains(collapsedBody, `aria-expanded="false"`) {
		t.Fatalf("sidebar toggle did not collapse cleanly: %.400s", collapsedBody)
	}

	// Sync while collapsed skips redundant #sidebar morphs even after sidebar data changes.
	ctrl.snap.Revision++
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	ctrl.snap.Revision++
	origTitle := ctrl.snap.State.Sessions[0].Title
	ctrl.snap.State.Sessions[0].Title = "Hidden sidebar mutation"
	syncCollapsed := httptest.NewRecorder()
	h.ServeHTTP(syncCollapsed, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	if strings.Contains(syncCollapsed.Body.String(), `hx-target="#sidebar"`) {
		t.Fatalf("collapsed sidebar should skip #sidebar sync morph, got: %.300s", syncCollapsed.Body.String())
	}
	ctrl.snap.State.Sessions[0].Title = origTitle

	// Opening search while sidebar is collapsed auto-expands the sidebar.
	searchRec := httptest.NewRecorder()
	h.ServeHTTP(searchRec, httptest.NewRequest(http.MethodPost, "/actions/search/toggle", nil))
	searchBody := searchRec.Body.String()
	if strings.Contains(searchBody, `class="sidebar collapsed"`) || !strings.Contains(searchBody, `id="sbSearchInput"`) {
		t.Fatalf("search toggle should auto-expand collapsed sidebar: %.400s", searchBody)
	}
	// Close search to restore default state for remaining assertions.
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/actions/search/toggle", nil))

	// Filter pinned shows empty notice until pinned.
	req := httptest.NewRequest(http.MethodPost, "/actions/filter", strings.NewReader("mode=pinned"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "No pinned sessions") {
		t.Fatal("pinned filter should show empty notice when nothing is pinned")
	}

	// Pin session and confirm it reappears.
	pinReq := httptest.NewRequest(http.MethodPost, "/actions/session/pin", strings.NewReader("agentId=protonman&sessionId=s1"))
	pinReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, pinReq)
	if !strings.Contains(rec.Body.String(), "Phase 1 live controller") {
		t.Fatal("pinned session should appear under pinned filter")
	}

	// Settings modal opens MCP tab and closes cleanly.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/mcp", nil))
	if !strings.Contains(rec.Body.String(), "MCP Integrations") || !strings.Contains(rec.Body.String(), `id="modalBackdrop"`) {
		t.Fatal("settings modal did not open MCP tab")
	}

	// Project modal opens with real folder list.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/project/p1", nil))
	if !strings.Contains(rec.Body.String(), "/work/proton") {
		t.Fatal("project modal missing folder path")
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/modals/close", nil))
	if strings.Contains(rec.Body.String(), `id="modalBackdrop"`) {
		t.Fatal("modal close did not dismiss modal")
	}
}

func TestPhase3MarkdownPermissionsRuntimeAndRightBar(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.State.Sessions[0].Timeline[73] = desktopstate.TimelineItem{
		ID:   "m-md",
		Kind: desktopstate.TimelineAssistant,
		Text: "**bold** and `code`\n```go\nfunc main() { return }\n```\n<script>alert(1)</script>",
	}
	ctrl.snap.State.Sessions[0].Timeline[74] = desktopstate.TimelineItem{
		ID:    "m-diff",
		Kind:  desktopstate.TimelineTool,
		Title: "edit foo.go",
		Text:  "--- a/foo.go\n+++ b/foo.go\n@@ -1 +1 @@\n-old\n+new",
	}
	ctrl.snap.State.Sessions[0].Context.Goal = "Ship Phase 3"
	ctrl.snap.State.Sessions[0].AvailableModels = []string{"model-a", "model-b"}
	ctrl.snap.State.PermissionInbox = []desktopstate.PermissionRequest{
		{
			RequestID: "perm-1",
			Title:     "Run shell command",
			Command:   "go test ./...",
			Risk:      "high",
			Options: []desktopstate.PermissionOption{
				{ID: "allow", Name: "Allow once", Kind: "allow_once"},
				{ID: "deny", Name: "Deny", Kind: "reject_once"},
			},
		},
	}
	ctrl.snap.State.QuestionInbox = []desktopstate.QuestionRequest{
		{
			RequestID: "q-1",
			Questions: []desktopstate.QuestionItemState{
				{Question: "Pick target?", Options: []string{"macOS", "Linux"}},
			},
		},
	}

	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	for _, want := range []string{"<strong>bold</strong>", `class="code-card"`, `class="t-k">func</span>`, `class="diff-row diff-add">+new`, `id="perm-perm-1"`, `id="q-q-1"`, `aria-label="Model: `, `aria-label="Reasoning level: `, `aria-label="Permission mode: `} {
		if !strings.Contains(body, want) {
			t.Fatalf("Phase 3 page missing %q", want)
		}
	}
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Fatal("assistant markdown leaked raw <script>")
	}

	postForm := func(path, data string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(data))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	postForm("/actions/permission", "requestId=perm-1&optionId=allow")
	if len(ctrl.resolvedPerms) != 1 || ctrl.resolvedPerms[0] != "perm-1:allow" {
		t.Fatalf("resolvedPerms = %#v, want [perm-1:allow]", ctrl.resolvedPerms)
	}

	postForm("/actions/question", "requestId=q-1&status=answered&answer=macOS")
	postForm("/actions/question", "requestId=q-2&status=declined")
	if len(ctrl.resolvedQs) != 2 || ctrl.resolvedQs[0].Answer != "macOS" || ctrl.resolvedQs[1].Status != "declined" {
		t.Fatalf("resolvedQs = %#v", ctrl.resolvedQs)
	}

	postForm("/actions/runtime/model", "model=anthropic|claude-sonnet")
	postForm("/actions/runtime/reasoning", "reasoning=high")
	postForm("/actions/runtime/permission-mode", "mode=plan")
	if ctrl.runtimeModel != "anthropic|claude-sonnet" || ctrl.runtimeReason != "high" || ctrl.runtimePermMode != "plan" {
		t.Fatalf("runtime = (%q, %q, %q)", ctrl.runtimeModel, ctrl.runtimeReason, ctrl.runtimePermMode)
	}

	// Explicit provider/model form fields preserve pipe characters in model IDs.
	postForm("/actions/runtime/model", "provider=openrouter&model=vendor%2Fmodel%7Cbeta")
	if ctrl.runtimeModel != "openrouter|vendor/model|beta" {
		t.Fatalf("runtimeModel with pipe = %q, want openrouter|vendor/model|beta", ctrl.runtimeModel)
	}

	// Composer hides Skills button and drives model, reasoning level, and permission popovers.
	pageRec := httptest.NewRecorder()
	h.ServeHTTP(pageRec, httptest.NewRequest(http.MethodGet, "/", nil))
	pageBody := pageRec.Body.String()
	for _, want := range []string{
		`id="composer-controls"`,
		`id="btnModelTrigger"`,
		`id="btnReasoningTrigger"`,
		`id="btnPermissionTrigger"`,
	} {
		if !strings.Contains(pageBody, want) {
			t.Fatalf("composer missing %q", want)
		}
	}
	if strings.Contains(pageBody, `comp-skills-btn`) || strings.Contains(pageBody, `<select class="comp-select"`) {
		t.Fatal("composer must hide Skills button and replace raw selects with popover triggers")
	}

	ctrl.snap.State.Sessions[0].Runtime.Provider = "openai"
	ctrl.snap.State.Sessions[0].Runtime.Model = "gpt-5"
	ctrl.snap.State.Sessions[0].AvailableModels = []string{"gpt-5", "gpt-5|fast"}
	rec = postForm("/actions/composer/menu", "name=model")
	modelMenuBody := rec.Body.String()
	for _, want := range []string{
		`role="menu" aria-label="Select model"`,
		`class="comp-popover-badge">openai<`,
		`id="popoverBackdrop"`,
		`role="menuitemradio"`,
		`gpt-5|fast`,
	} {
		if !strings.Contains(modelMenuBody, want) {
			t.Fatalf("model menu missing %q: %.400s", want, modelMenuBody)
		}
	}

	rec = postForm("/actions/composer/menu", "name=reasoning")
	reasonMenuBody := rec.Body.String()
	for _, want := range []string{
		`role="menu" aria-label="Select reasoning level"`,
		`>Auto<`,
		`>XHigh<`,
		`>Max<`,
	} {
		if !strings.Contains(reasonMenuBody, want) {
			t.Fatalf("reasoning menu missing %q: %.400s", want, reasonMenuBody)
		}
	}

	rec = postForm("/actions/composer/menu", "name=permission")
	permMenuBody := rec.Body.String()
	for _, want := range []string{
		`role="menu" aria-label="Select permission mode"`,
		`>Ask<`,
		`>Plan<`,
		`>Auto-approve<`,
		`warn-tone`,
	} {
		if !strings.Contains(permMenuBody, want) {
			t.Fatalf("permission menu missing %q: %.400s", want, permMenuBody)
		}
	}

	// Dismissing via popover close clears composerMenu and updates #composer-controls.
	rec = postForm("/actions/popover/close", "")
	if strings.Contains(rec.Body.String(), `id="popoverBackdrop"`) || strings.Contains(rec.Body.String(), `role="menu"`) {
		t.Fatalf("popover close did not close composer menu: %.400s", rec.Body.String())
	}

	// Right bar overview -> terminal -> start -> input -> clear -> kill -> close.
	rec = postForm("/actions/rightbar/toggle", "")
	if !strings.Contains(rec.Body.String(), "Ship Phase 3") || !strings.Contains(rec.Body.String(), "<span>Recent tools</span>") {
		t.Fatal("rightbar overview missing active goal or Recent tools header")
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/partials/rightbar/terminal", nil))
	if !strings.Contains(rec.Body.String(), "No active terminal yet.") || !strings.Contains(rec.Body.String(), "Start terminal") {
		t.Fatal("empty terminal tab missing CTA")
	}

	rec = postForm("/actions/terminal/start", "")
	if ctrl.termStarted != 1 || !strings.Contains(rec.Body.String(), "$ ls") {
		t.Fatalf("terminal start failed: started=%d", ctrl.termStarted)
	}
	if !strings.Contains(rec.Body.String(), "term-screen-full") ||
		!strings.Contains(rec.Body.String(), "rb-term-head") ||
		!strings.Contains(rec.Body.String(), `id="rightbarResizer"`) ||
		!strings.Contains(rec.Body.String(), `rb-mobile-backdrop`) ||
		!strings.Contains(rec.Body.String(), `title="shell"`) ||
		!strings.Contains(rec.Body.String(), `tabindex="0"`) ||
		!strings.Contains(rec.Body.String(), `data-term-running="true"`) ||
		strings.Contains(rec.Body.String(), "term-prompt-dock") {
		t.Fatal("terminal did not render direct-input full-bleed screen without bottom input dock")
	}
	// Overflow menu toggle exposes Clear/Kill/Close + backdrop dismiss + aria-haspopup.
	rec = postForm("/actions/terminal/menu/toggle", "")
	if !strings.Contains(rec.Body.String(), `class="term-menu"`) ||
		!strings.Contains(rec.Body.String(), `id="popoverBackdrop"`) ||
		!strings.Contains(rec.Body.String(), `aria-haspopup="menu"`) ||
		!strings.Contains(rec.Body.String(), `data-confirm-inline="Kill terminal?"`) {
		t.Fatal("terminal overflow menu did not open with expected a11y/confirm attributes")
	}
	rec = postForm("/actions/popover/close", "")
	if strings.Contains(rec.Body.String(), `class="term-menu"`) {
		t.Fatal("popover close did not dismiss terminal overflow menu")
	}
	// Expand toggle expands right bar and flips aria-pressed / label.
	rec = postForm("/actions/rightbar/expand", "")
	if !strings.Contains(rec.Body.String(), `class="rightbar expanded"`) ||
		!strings.Contains(rec.Body.String(), `aria-label="Collapse panel"`) ||
		!strings.Contains(rec.Body.String(), `aria-pressed="true"`) {
		t.Fatal("rightbar expand toggle missing expanded state or aria attributes")
	}
	// Sync on terminal tab patches screen/header/error directly (preserves prompt input focus).
	ctrl.snap.TerminalError = "shell warning"
	ctrl.snap.Revision++
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	syncTermBody := rec.Body.String()
	if !strings.Contains(syncTermBody, `hx-target="#term-screen-term-1"`) ||
		!strings.Contains(syncTermBody, `hx-target="#rb-term-head"`) ||
		!strings.Contains(syncTermBody, `hx-target="#term-err-bar"`) ||
		!strings.Contains(syncTermBody, "shell warning") ||
		strings.Contains(syncTermBody, `class="term-prompt-dock`) {
		t.Fatalf("terminal sync unexpected partials: %.320s", syncTermBody)
	}
	inRec := postForm("/actions/terminal/input", "id=term-1&input=pwd")
	if !strings.Contains(inRec.Body.String(), `hx-target="#term-screen-term-1"`) ||
		strings.Contains(inRec.Body.String(), `hx-target="#rightbar"`) ||
		strings.Contains(inRec.Body.String(), `class="term-prompt-dock`) {
		t.Fatalf("terminal input should only patch screen node, got: %.240s", inRec.Body.String())
	}
	rawRec := postForm("/actions/terminal/input", "id=term-1&raw=true&data=ls%0D")
	if rawRec.Code != http.StatusNoContent {
		t.Fatalf("raw terminal input status = %d, want 204", rawRec.Code)
	}
	resizeRec := postForm("/actions/terminal/resize", "id=term-1&cols=92&rows=38")
	if resizeRec.Code != http.StatusNoContent {
		t.Fatalf("terminal resize status = %d, want 204", resizeRec.Code)
	}
	postForm("/actions/terminal/resize", "id=term-1&cols=0&rows=10")
	if len(ctrl.termResizes) != 1 || ctrl.termResizes[0] != "term-1:92x38" {
		t.Fatalf("termResizes = %#v, want [term-1:92x38]", ctrl.termResizes)
	}
	postForm("/actions/terminal/input", "id=term-1&input=")
	postForm("/actions/terminal/input", "id=term-1&signal=sigint")
	if len(ctrl.termWrites) != 4 ||
		ctrl.termWrites[0] != "term-1:pwd\n" ||
		ctrl.termWrites[1] != "term-1:ls\r" ||
		ctrl.termWrites[2] != "term-1:\n" ||
		ctrl.termWrites[3] != "term-1:\x03" {
		t.Fatalf("termWrites = %#v", ctrl.termWrites)
	}
	// Closing a non-active terminal preserves the currently selected activeTerminalID.
	ui.mu.Lock()
	ui.activeTerminalID = "term-1"
	ui.mu.Unlock()
	postForm("/actions/terminal/close", "id=other-term")
	ui.mu.Lock()
	keptActive := ui.activeTerminalID
	ui.mu.Unlock()
	if keptActive != "term-1" {
		t.Fatalf("closing non-active terminal cleared activeTerminalID: got %q, want term-1", keptActive)
	}
	// Exited terminal marks direct screen as exited on sync transition.
	ctrl.snap.Terminals[0].Running = false
	ctrl.snap.Revision++
	exitedRec := httptest.NewRecorder()
	h.ServeHTTP(exitedRec, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	if !strings.Contains(exitedRec.Body.String(), `data-term-running="false"`) ||
		!strings.Contains(exitedRec.Body.String(), `Terminal session exited`) ||
		strings.Contains(exitedRec.Body.String(), `term-prompt-dock`) {
		t.Fatalf("exited terminal sync should mark screen exited without input dock: %.320s", exitedRec.Body.String())
	}
	postForm("/actions/terminal/clear", "id=term-1")
	postForm("/actions/terminal/kill", "id=term-1")
	rec = postForm("/actions/terminal/close", "id=term-1")
	if len(ctrl.termCleared) != 1 || len(ctrl.termKilled) != 1 || len(ctrl.termClosed) != 2 {
		t.Fatalf("terminal lifecycle counts unexpected: clear=%d kill=%d close=%d", len(ctrl.termCleared), len(ctrl.termKilled), len(ctrl.termClosed))
	}
	if strings.Contains(rec.Body.String(), `id="term-screen-term-1"`) {
		t.Fatal("closed terminal screen remained in DOM")
	}
}

func TestAuditFixesShellPopoversAndProjectModalQuery(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.SSHConnections = []controller.SSHConnectionSnapshot{
		{
			Profile: sshconnection.Profile{ID: "host", Name: "dev-box", Host: "dev.internal", Port: 22, User: "ubuntu", AuthMethod: sshconnection.AuthKey, RemoteWorkspace: "/srv/repo"},
			State:   "connected",
		},
	}
	ctrl.snap.State.Projects = append(ctrl.snap.State.Projects, desktopstate.ProjectState{
		ID:           "ssh:host/repo",
		WorkspaceKey: "wk-ssh",
		Name:         "remote-repo",
		AgentIDs:     []string{"ssh:host"},
		Folders: []desktopstate.ProjectFolder{
			{Path: "/srv/repo", Access: "read_write", Primary: true, Available: true},
		},
	})
	ui := newUIState("mocha")
	ui.view = "session"
	ui.expandedProjID = "p1"
	h := newHandler(ctrl, ui)

	// Active session has aria-current="page", pin has aria-pressed, composer keeps composer-ref and puts hx-morph-skip-children on textarea wrapper only.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`aria-current="page"`,
		`aria-pressed="false"`,
		`class="composer-ref"`,
		`class="composer-input-wrap" hx-morph-skip-children`,
		`hx-get="/modals/project?id=p1"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("page missing %q", want)
		}
	}
	if strings.Contains(body, `id="composer-wrap" hx-morph-skip-children`) {
		t.Fatal("hx-morph-skip-children must be on composer-input-wrap, not composer-wrap")
	}

	// Search form supports both debounced input and submit.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/actions/search/toggle", nil))
	if !strings.Contains(rec.Body.String(), `input delay:120ms from:#sbSearchInput, submit`) {
		t.Fatal("search form missing submit trigger")
	}

	// Opening settings, home, or toggling sidebar closes active terminal overflow popover.
	for _, path := range []struct {
		method string
		url    string
	}{
		{http.MethodGet, "/modals/settings/general"},
		{http.MethodGet, "/views/home"},
		{http.MethodPost, "/actions/sidebar/toggle"},
	} {
		ui.mu.Lock()
		ui.rightBarOpen = true
		ui.rightBarTab = "terminal"
		ui.termMenuOpen = true
		ui.mu.Unlock()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(path.method, path.url, nil))
		if strings.Contains(w.Body.String(), `id="popoverBackdrop"`) {
			t.Fatalf("%s %s did not dismiss termMenuOpen popover", path.method, path.url)
		}
	}

	// Project modal accepts query-encoded IDs containing colons and slashes, lists cross-host projects, and shows Browse remote for online SSH hosts.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/project?id=ssh%3Ahost%2Frepo", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "/srv/repo") || !strings.Contains(rec.Body.String(), `hx-get="/modals/project?id=ssh%3Ahost%2Frepo"`) || !strings.Contains(rec.Body.String(), `class="proj-host-tag">dev-box<`) || !strings.Contains(rec.Body.String(), "Browse remote") {
		t.Fatalf("GET /modals/project with encoded id failed: code=%d body=%.300s", rec.Code, rec.Body.String())
	}
}

func TestChatTimelinePhase1And2Parity(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.State.Sessions[0].Status = desktopstate.TaskRunning
	ctrl.snap.State.Sessions[0].Timeline = []desktopstate.TimelineItem{
		{
			ID:   "u-1",
			Kind: desktopstate.TimelineUser,
			Text: "hello full payload check",
			Attachments: []desktopstate.AttachmentState{
				{ID: "dir/file name.png", Name: "file name.png", MIME: "image/png"},
			},
		},
		{
			ID:        "a-1",
			Kind:      desktopstate.TimelineAssistant,
			Text:      "streaming reply text",
			Streaming: true,
		},
		{
			ID:     "s-1",
			Kind:   desktopstate.TimelineStatus,
			Title:  "OpenCode Free Limit Reached",
			Text:   "Switch providers or wait.",
			Status: "warning",
		},
		{
			ID:     "p-1",
			Kind:   desktopstate.TimelinePermission,
			Title:  "Allowed once",
			Text:   "bash: ls",
			Status: "allowed",
		},
		{
			ID:     "t-1",
			Kind:   desktopstate.TimelineTool,
			Title:  "edit app.css",
			Text:   "@@ -1 +1 @@\n-a\n+b\n",
			Status: "completed",
		},
		{
			ID:   "",
			Kind: desktopstate.TimelineAssistant,
			Text: "fallback id message",
		},
	}
	ctrl.snap.State.QuestionInbox = []desktopstate.QuestionRequest{
		{
			RequestID: "q-multi",
			Questions: []desktopstate.QuestionItemState{
				{Question: "First?", Options: []string{"Alpha", "Beta"}, Recommended: "Beta"},
				{Question: "Second?", Options: []string{"One", "Two"}},
			},
		},
	}

	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)

	// Full page render checks.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`class="tb-spinner"`,
		`>Working</span>`,
		`id="goal-strip"`,
		`id="tlFade"`,
		`id="jumpToBottom"`,
		`id="composer-submit"`,
		`id="composer-busy-hint"`,
		`data-copy-target="#tl-u-1-body"`,
		`/assets/attachment?id=dir%2Ffile+name.png`,
		`/modals/image-viewer?id=dir%2Ffile+name.png`,
		`aria-busy="true"`,
		`tl-status-card warn`,
		`tl-perm-audit`,
		`data-tool-id="tl-grp-t-1"`,
		`id="tl-idx-5"`,
		`Question 1 of 2`,
		`class="q-num-row recommended" type="button" hx-post="/actions/question" hx-vals="{&#34;requestId&#34;:&#34;q-multi&#34;,&#34;status&#34;:&#34;answered&#34;,&#34;answer&#34;:&#34;Beta&#34;}"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("timeline HTML missing %q", want)
		}
	}
	if strings.Contains(body, `class="q-num-row recommended" type="button" hx-post="/actions/question" hx-vals="{&#34;requestId&#34;:&#34;q-multi&#34;,&#34;status&#34;:&#34;answered&#34;,&#34;answer&#34;:&#34;Alpha&#34;}"`) {
		t.Fatal("non-recommended option Alpha must not be highlighted when Recommended is Beta")
	}
	if strings.Contains(body, `data-copy-text="hello full payload check"`) {
		t.Fatal("timeline user message must not duplicate full text into data-copy-text")
	}
	if strings.Contains(body, `<details data-tool-id="tl-grp-t-1" open`) {
		t.Fatal("completed tool group must start collapsed instead of forcing open on every morph")
	}

	// SyncResponse morphs goal-strip, composer-submit, and composer-busy-hint.
	ctrl.snap.Revision++
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	syncBody := rec.Body.String()
	for _, want := range []string{
		`hx-target="#goal-strip"`,
		`hx-target="#composer-submit"`,
		`hx-target="#composer-busy-hint"`,
	} {
		if !strings.Contains(syncBody, want) {
			t.Fatalf("SyncResponse missing %q", want)
		}
	}

	// Multi-question stepper: step 1 -> step 2 -> Back -> step 1 -> step 2 -> Submit.
	postForm := func(values string) string {
		req := httptest.NewRequest(http.MethodPost, "/actions/question", strings.NewReader(values))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Body.String()
	}
	step2 := postForm("requestId=q-multi&status=answered&answer=Beta")
	if !strings.Contains(step2, "Question 2 of 2") || !strings.Contains(step2, "Second?") || !strings.Contains(step2, "Submit") || !strings.Contains(step2, "Back") {
		t.Fatalf("expected step 2 with Back/Submit, got: %.300s", step2)
	}
	if len(ctrl.resolvedQs) != 0 {
		t.Fatal("multi-question should not resolve on step 1")
	}
	back := postForm("requestId=q-multi&nav=prev")
	if !strings.Contains(back, "Question 1 of 2") || !strings.Contains(back, "First?") {
		t.Fatalf("expected Back to return to step 1, got: %.300s", back)
	}
	_ = postForm("requestId=q-multi&status=answered&answer=Alpha")
	_ = postForm("requestId=q-multi&status=answered&answer=Two")
	if len(ctrl.resolvedQs) != 1 || len(ctrl.resolvedQs[0].Answers) != 2 || ctrl.resolvedQs[0].Answers[0].Answer != "Alpha" || ctrl.resolvedQs[0].Answers[1].Answer != "Two" {
		t.Fatalf("resolved multi-question unexpected: %#v", ctrl.resolvedQs)
	}
}

func TestChatTimelinePhase3ThinkingToolGroupAndSubagents(t *testing.T) {
	t0 := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	ctrl := newFakeController()
	ctrl.snap.State.Sessions[0].Timeline = []desktopstate.TimelineItem{
		{
			ID:         "th-1",
			Kind:       desktopstate.TimelineStatus,
			Title:      "Thinking",
			Text:       "Inspecting thought chunk",
			Status:     "thought",
			StartedAt:  t0,
			FinishedAt: t0.Add(4 * time.Second),
		},
		{
			ID:         "tool-1",
			Kind:       desktopstate.TimelineTool,
			Title:      "read app.go",
			Text:       "package wailsdesktop",
			Status:     "completed",
			StartedAt:  t0,
			FinishedAt: t0.Add(2 * time.Second),
		},
		{
			ID:         "tool-2",
			Kind:       desktopstate.TimelineTool,
			Title:      "edit app.css",
			Text:       "@@ -1 +1 @@\n-old\n+new\n+more\n",
			Status:     "completed",
			StartedAt:  t0.Add(2 * time.Second),
			FinishedAt: t0.Add(12 * time.Second),
		},
		{
			ID:     "tool-3",
			Kind:   desktopstate.TimelineTool,
			Title:  "bash go test ./...",
			Text:   "PASS",
			Status: "completed",
		},
		{
			ID:         "a-think",
			Kind:       desktopstate.TimelineAssistant,
			Text:       "<think>Plan the change carefully.</think>\nFinal **answer** here.",
			StartedAt:  t0,
			FinishedAt: t0.Add(7 * time.Second),
		},
		{
			ID:        "a-stream-think",
			Kind:      desktopstate.TimelineAssistant,
			Text:      "<think>Still reasoning...",
			Streaming: true,
		},
	}
	ctrl.snap.State.Sessions[0].Subagents = []desktopstate.SubagentState{
		{
			ID:      "child-1",
			Profile: "agility",
			Task:    "Trace layout overflow",
			Summary: "Found 2 missing min-height rules",
			Status:  "running",
			Steps: []desktopstate.SubagentStepState{
				{ID: "s1", Title: "read app.css", Status: "completed"},
				{ID: "s2", Title: "grep overflow", Status: "running"},
			},
		},
		{
			ID:      "child-2",
			Profile: "strength",
			Task:    "Audit diff spacing",
			Summary: "Confirmed full-bleed diff rows",
			Status:  "completed",
			Steps: []desktopstate.SubagentStepState{
				{ID: "s1", Title: "read app.css", Status: "completed"},
			},
		},
	}

	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`class="tl-item tl-activity-group"`,
		`class="ag-meta">1 thought<`,
		`class="think-elapsed">4s<`,
		`Inspecting thought chunk`,
		`Explored 1 item, ran 1 command, edited 1 file`,
		`<span class="tg-elapsed">12s</span>`,
		`<b>Read</b>`,
		`app.go`,
		`<b>Edited</b>`,
		`app.css`,
		`+2`,
		`−1`,
		`<b>Ran</b>`,
		`go test ./...`,
		`Thought for 7s`,
		`Plan the change carefully.`,
		`<strong>answer</strong>`,
		`<span class="shimmer">Thinking…</span>`,
		`Still reasoning...`,
		`class="live-agents-dock"`,
		`Trace layout overflow`,
		`<span class="ag-pill neutral">agility</span>`,
		`running · 2 steps`,
		`grep overflow`,
		`class="tl-subagents"`,
		`Audit diff spacing`,
		`<span class="sub-kind">strength</span>`,
		`Confirmed full-bleed diff rows`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("Phase 3 timeline missing %q in:\n%s", want, body)
		}
	}
}

func TestChatTimelinePhase4DragDropAndDraftAttachments(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "sample.png")
	// Minimal valid 1x1 PNG header bytes.
	pngBytes := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89,
		0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41, 0x54,
		0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00, 0x05, 0x00, 0x01,
		0x0d, 0x0a, 0x2d, 0xb4,
		0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
	}
	if err := os.WriteFile(imgPath, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	badPath := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(badPath, []byte("not an image"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctrl := newFakeController()
	ui := newUIState("mocha")
	ui.view = "session"
	ui.pickImages = func() ([]string, error) {
		return []string{imgPath, imgPath, badPath}, nil
	}
	h := newHandler(ctrl, ui)

	// Session view exposes enabled attach button and drop zone overlay.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`id="session-drop-scope" data-file-drop-target`,
		`class="drop-pane-tint"`,
		`Drop images to attach`,
		`hx-post="/actions/composer/attach-pick"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("Phase 4 composer missing %q", want)
		}
	}

	// Pick images attaches 1 deduped PNG and skips unsupported .txt.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/actions/composer/attach-pick", nil))
	if !strings.Contains(rec.Body.String(), `class="draft-chip"`) {
		t.Fatalf("expected draft chip after attach-pick, got: %.300s", rec.Body.String())
	}
	key := ui.activeDraftKey(ctrl.Snapshot())
	if got := ui.draftAttachmentsBySession[key]; len(got) != 1 || got[0].Path != imgPath {
		t.Fatalf("draftAttachments = %#v, want single %q", got, imgPath)
	}
	attID := ui.draftAttachmentsBySession[key][0].ID
	if attID == "" || attID == imgPath || strings.ContainsAny(attID, "/\\") {
		t.Fatalf("draft attachment ID must be opaque, got %q", attID)
	}

	// Draft preview serves image with no-store.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/draft-attachment?id="+url.QueryEscape(attID), nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("draft-attachment response unexpected: code=%d headers=%v", rec.Code, rec.Header())
	}

	// Sending prompt forwards image paths and clears draft attachments.
	req := httptest.NewRequest(http.MethodPost, "/actions/prompt/send", strings.NewReader("prompt=check+this"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if len(ctrl.lastImagePaths) != 1 || ctrl.lastImagePaths[0] != imgPath {
		t.Fatalf("SendExpandedPrompt ImagePaths = %#v, want [%q]", ctrl.lastImagePaths, imgPath)
	}
	if got := ui.draftAttachmentsBySession[key]; len(got) != 0 {
		t.Fatalf("draftAttachments not cleared after send: %#v", got)
	}

	// Attach then remove works.
	ui.addDraftAttachmentPaths(key, []string{imgPath})
	remReq := httptest.NewRequest(http.MethodPost, "/actions/composer/attach-remove", strings.NewReader("id="+url.QueryEscape(attID)))
	remReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, remReq)
	if got := ui.draftAttachmentsBySession[key]; len(got) != 0 {
		t.Fatalf("draftAttachments not removed: %#v", got)
	}
}

func TestTerminalScreenToHTMLCursorAndStyleCaching(t *testing.T) {
	green := terminalservice.TerminalStyle{FG: terminalservice.TerminalColor{Kind: terminalservice.TerminalColorIndex, Index: 2}}
	screen := terminalservice.TerminalScreen{
		Cols:          10,
		Rows:          2,
		CursorX:       4,
		CursorY:       0,
		CursorVisible: true,
		Viewport: [][]terminalservice.TerminalCell{
			{
				{Text: "o", Style: green},
				{Text: "k", Style: green},
			},
			{
				{Text: "a"},
				{Text: "b"},
			},
		},
	}
	got := terminalScreenToHTML(screen, 20)
	if !strings.Contains(got, `<span class="tf-2">ok</span>`) {
		t.Fatalf("expected coalesced style run, got %q", got)
	}
	if !strings.Contains(got, `<span class="t-cur"> </span>`) {
		t.Fatalf("expected visible cursor past EOL, got %q", got)
	}
}

type fakeNativeTermHost struct {
	mu       sync.Mutex
	visible  bool
	frame    [4]float64
	selected string
	closed   []string
	cleared  []string
	theme    string
	sessions map[string]bool
	fed      map[string]string
}

func newFakeNativeTermHost() *fakeNativeTermHost {
	return &fakeNativeTermHost{sessions: map[string]bool{}, fed: map[string]string{}}
}

func (f *fakeNativeTermHost) Supported() bool { return true }
func (f *fakeNativeTermHost) SetVisible(v bool) {
	f.mu.Lock()
	f.visible = v
	f.mu.Unlock()
}
func (f *fakeNativeTermHost) SetFrame(x, y, w, h float64) {
	f.mu.Lock()
	f.frame = [4]float64{x, y, w, h}
	f.mu.Unlock()
}
func (f *fakeNativeTermHost) SelectSession(id string) {
	f.mu.Lock()
	f.selected = id
	f.sessions[id] = true
	f.mu.Unlock()
}
func (f *fakeNativeTermHost) CloseSession(id string) {
	f.mu.Lock()
	delete(f.sessions, id)
	f.closed = append(f.closed, id)
	f.mu.Unlock()
}
func (f *fakeNativeTermHost) FeedBytes(id string, data []byte) {
	f.mu.Lock()
	f.sessions[id] = true
	f.fed[id] += string(data)
	f.mu.Unlock()
}
func (f *fakeNativeTermHost) Clear(id string) {
	f.mu.Lock()
	f.cleared = append(f.cleared, id)
	f.mu.Unlock()
}
func (f *fakeNativeTermHost) SetTheme(theme string) {
	f.mu.Lock()
	f.theme = theme
	f.mu.Unlock()
}
func (f *fakeNativeTermHost) Focus(string) {}
func (f *fakeNativeTermHost) HasSession(id string) bool {
	f.mu.Lock()
	ok := f.sessions[id]
	f.mu.Unlock()
	return ok
}
func (f *fakeNativeTermHost) Destroy() {}

func TestNativeTerminalSlotAndOverlayHide(t *testing.T) {
	ctrl := newFakeController()
	ctrl.StartTerminal()
	ui := newUIState("mocha")
	nt := newFakeNativeTermHost()
	ui.nativeTerm = nt
	ui.termRawHistory = func(string) []byte { return []byte("prompt$ ") }
	ui.rightBarOpen = true
	ui.rightBarTab = "terminal"
	h := newHandler(ctrl, ui)

	// Renders #term-native-slot instead of <pre> HTML screen and shows native host.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(rec.Body.String(), `id="term-native-slot"`) || strings.Contains(rec.Body.String(), `class="term-screen-full`) {
		t.Fatalf("expected native slot without HTML pre screen: %.300s", rec.Body.String())
	}
	if !nt.visible || nt.selected != "term-1" || nt.fed["term-1"] != "prompt$ " {
		t.Fatalf("unexpected native host state: visible=%v selected=%q fed=%q", nt.visible, nt.selected, nt.fed["term-1"])
	}

	// Rect updates forward cleanly.
	req := httptest.NewRequest(http.MethodPost, "/actions/terminal/native-rect", strings.NewReader("x=860&y=44&w=340&h=676"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rectRec := httptest.NewRecorder()
	h.ServeHTTP(rectRec, req)
	if rectRec.Code != http.StatusNoContent || nt.frame != [4]float64{860, 44, 340, 676} {
		t.Fatalf("native-rect failed: code=%d frame=%v", rectRec.Code, nt.frame)
	}

	// Opening overflow menu hides native NSView so menu renders above it.
	menuRec := httptest.NewRecorder()
	h.ServeHTTP(menuRec, httptest.NewRequest(http.MethodPost, "/actions/terminal/menu/toggle", nil))
	if nt.visible {
		t.Fatal("native terminal must hide when terminal overflow menu opens")
	}

	// Dismissing menu shows it again.
	closeRec := httptest.NewRecorder()
	h.ServeHTTP(closeRec, httptest.NewRequest(http.MethodPost, "/actions/popover/close", nil))
	if !nt.visible {
		t.Fatal("native terminal must reappear after closing popover")
	}
}

func TestTimelineUIReviewRegressions(t *testing.T) {
	// Non-leading <think> extracted while code-fenced/inline <think> stays untouched.
	th, prose, active := extractThinking("Intro\n<think>hidden step</think>\nDone.", false)
	if th != "hidden step" || prose != "Intro\nDone." || active {
		t.Fatalf("non-leading think unexpected: th=%q prose=%q active=%v", th, prose, active)
	}
	th2, prose2, _ := extractThinking("Use `<think>` literally.\n```md\n<think>example</think>\n```", false)
	if th2 != "" || !strings.Contains(prose2, "<think>example</think>") {
		t.Fatalf("code-wrapped <think> must not be stripped: th=%q prose=%q", th2, prose2)
	}

	// Failed tool step with duration keeps failed label visible; subagent keeps failed status;
	// fallback DOM ID stays anchored to absolute index after Load earlier.
	t0 := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	ctrl := newFakeController()
	tl := make([]desktopstate.TimelineItem, 0, 62)
	for i := range 60 {
		tl = append(tl, desktopstate.TimelineItem{
			ID:   "",
			Kind: desktopstate.TimelineAssistant,
			Text: fmt.Sprintf("msg %d", i),
		})
	}
	tl = append(tl,
		desktopstate.TimelineItem{
			ID:         "fail-tool",
			Kind:       desktopstate.TimelineTool,
			Title:      "bash exit 1",
			Text:       "boom",
			Status:     "failed",
			StartedAt:  t0,
			FinishedAt: t0.Add(3 * time.Second),
		},
		desktopstate.TimelineItem{
			ID:        "live-think",
			Kind:      desktopstate.TimelineAssistant,
			Text:      "<think>working",
			Streaming: true,
			StartedAt: time.Now().Add(-5 * time.Second),
		},
	)
	ctrl.snap.State.Sessions[0].Timeline = tl
	ctrl.snap.State.Sessions[0].Subagents = []desktopstate.SubagentState{
		{
			ID:     "sa-fail",
			Task:   "Run checks",
			Status: "failed",
			Steps:  []desktopstate.SubagentStepState{{ID: "s1", Title: "bash go test", Status: "failed"}},
		},
	}

	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/", nil))
	b1 := rec1.Body.String()
	for _, want := range []string{
		`id="tl-idx-2"`,
		`role="log" aria-live="off"`,
		`<span class="sr-only">Assistant</span>`,
		`<span class="step-time err">failed</span>`,
		`<span class="step-time">3s</span>`,
		`failed · 1 step`,
		`class="think-elapsed"`,
		`id="copyLiveStatus"`,
	} {
		if !strings.Contains(b1, want) {
			t.Fatalf("initial timeline missing %q", want)
		}
	}

	// Expanding window via Load earlier must keep item at absolute index 2 as id="tl-idx-2".
	rec2 := postForm(h, "/actions/timeline/more", "")
	b2 := rec2.Body.String()
	if !strings.Contains(b2, `id="tl-idx-0"`) || !strings.Contains(b2, `id="tl-idx-2"`) {
		t.Fatal("fallback DOM IDs shifted or missing after Load earlier")
	}
	if strings.Contains(b2, `id="tl-idx-2" aria-busy="false"><span class="sr-only">Assistant</span><div class="md-body" id="tl-idx-2-body"><p>msg 0</p>`) {
		t.Fatal("tl-idx-2 shifted to msg 0 after Load earlier")
	}

	// CSS/JS static assertions for critical fixes.
	cssRec := httptest.NewRecorder()
	h.ServeHTTP(cssRec, httptest.NewRequest(http.MethodGet, "/assets/app.css", nil))
	css := cssRec.Body.String()
	for _, want := range []string{
		`details[open] > summary .tool-chev`,
		`forced-colors: active`,
		`.code-head`,
		`padding: 12px 0;`,
		`.diff-inner`,
		`.code-pre.numbered`,
		`.tl-assistant-plain.tl-streaming::before`,
		`max-width: 72ch;`,
		`.md-body h6`,
		`max-height: 280px;`,
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("app.css missing %q", want)
		}
	}
	jsRec := httptest.NewRecorder()
	h.ServeHTTP(jsRec, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	js := jsRec.Body.String()
	for _, want := range []string{`tlWasAtBottom`, `serializeMarkdownBody`, `announceCopy`, `activeDragCleanup`, `copyLiveTimer`} {
		if !strings.Contains(js, want) {
			t.Fatalf("app.js missing %q", want)
		}
	}
}

func TestTimelineAutoFollowRegressions(t *testing.T) {
	ctrl := newFakeController()
	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)
	jsRec := httptest.NewRecorder()
	h.ServeHTTP(jsRec, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	js := jsRec.Body.String()

	if strings.Contains(js, `addEventListener("toggle"`) {
		t.Fatal("app.js must not track server-driven <details open> via toggle listener")
	}
	for _, want := range []string{
		`syncTimelineFollowFromScroll`,
		`scrollTimelineToBottom`,
		`restoreOpenTools`,
		`swapTouchesTimeline`,
		`promptScrollContexts`,
		`timelineSwapContexts`,
		`addEventListener("load"`,
		`X-Proton-Keep-Draft`,
	} {
		if !strings.Contains(js, want) {
			t.Fatalf("app.js missing auto-follow contract %q", want)
		}
	}

	afterSwapIdx := strings.Index(js, `addEventListener("htmx:after:swap"`)
	if afterSwapIdx < 0 {
		t.Fatal("app.js missing htmx:after:swap listener")
	}
	afterSwap := js[afterSwapIdx:]
	restoreIdx := strings.Index(afterSwap, `restoreOpenTools(tl)`)
	loadEarlierIdx := strings.Index(afterSwap, `if (loadEarlierState)`)
	scrollIdx := strings.Index(afterSwap, `scrollTimelineToBottom(tl)`)
	if restoreIdx < 0 || loadEarlierIdx < 0 || scrollIdx < 0 {
		t.Fatalf("htmx:after:swap missing expected calls: restore=%d loadEarlier=%d scroll=%d", restoreIdx, loadEarlierIdx, scrollIdx)
	}
	if restoreIdx >= loadEarlierIdx {
		t.Fatal("restoreOpenTools(tl) must run before loadEarlierState height delta calculation")
	}
	if secondScroll := strings.Index(afterSwap[loadEarlierIdx:], `scrollTimelineToBottom(tl)`); secondScroll < 0 || restoreIdx >= loadEarlierIdx+secondScroll {
		t.Fatal("restoreOpenTools(tl) must run before scrolling timeline to bottom")
	}
}

func TestNativeTermFeederCoalescesAndStops(t *testing.T) {
	var mu sync.Mutex
	var batches []string
	feeder := newNativeTermFeeder(func(termID string, data []byte) {
		mu.Lock()
		batches = append(batches, termID+":"+string(data))
		mu.Unlock()
	})
	defer feeder.Stop()

	feeder.Enqueue("term-1", []byte("a"))
	feeder.Enqueue("term-1", []byte("b"))
	feeder.Enqueue("term-1", []byte("c"))
	time.Sleep(25 * time.Millisecond)
	mu.Lock()
	if len(batches) != 1 || batches[0] != "term-1:abc" {
		t.Fatalf("expected single coalesced batch [term-1:abc], got %#v", batches)
	}
	batches = nil
	mu.Unlock()

	// Switching terminal ID flushes previous term immediately before queueing new term.
	feeder.Enqueue("term-1", []byte("x"))
	feeder.Enqueue("term-2", []byte("y"))
	feeder.Flush()
	mu.Lock()
	if len(batches) != 2 || batches[0] != "term-1:x" || batches[1] != "term-2:y" {
		t.Fatalf("expected ordered term switch flush, got %#v", batches)
	}
	batches = nil
	mu.Unlock()

	// Oversized burst flushes immediately on caller goroutine.
	big := make([]byte, nativeFeedImmediateBytes)
	feeder.Enqueue("term-2", big)
	mu.Lock()
	if len(batches) != 1 || len(batches[0]) != len("term-2:")+len(big) {
		t.Fatalf("expected immediate oversized flush, got %d batches", len(batches))
	}
	batches = nil
	mu.Unlock()

	// Stop drops pending queued bytes cleanly.
	feeder.Enqueue("term-2", []byte("drop"))
	feeder.Stop()
	time.Sleep(20 * time.Millisecond)
	mu.Lock()
	if len(batches) != 0 {
		t.Fatalf("Stop did not drop pending flush: %#v", batches)
	}
	mu.Unlock()
}

func TestBuildViewModelNoTimelineSkipsMarkdownAndKeepsInspector(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.State.Sessions[0].Timeline = []desktopstate.TimelineItem{
		{ID: "t1", Kind: desktopstate.TimelineTool, Title: "edit main.go", Text: "@@ -1 +1 @@\n-old\n+new\n", Status: "completed"},
		{ID: "a1", Kind: desktopstate.TimelineAssistant, Text: "## Heavy\n\n```go\nfunc x() {}\n```"},
	}
	ui := newUIState("mocha")
	ui.view = "session"
	ui.rightBarOpen = true
	ui.rightBarTab = "overview"

	vm := ui.buildViewModelNoTimeline(ctrl)
	if len(vm.Timeline) != 0 {
		t.Fatalf("buildViewModelNoTimeline returned %d timeline items, want 0", len(vm.Timeline))
	}
	if vm.Inspector.DiffAdd != 1 || vm.Inspector.DiffDel != 1 || len(vm.Inspector.RecentTools) != 1 {
		t.Fatalf("inspector stats lost when skipping timeline: %+v", vm.Inspector)
	}
}

func TestComposerSuggestSlashAndMention(t *testing.T) {
	workDir := t.TempDir()
	outsideDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workDir, "pkg"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "pkg", "util.go"), []byte("package pkg\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, hiddenDir := range []string{".git", ".hidden", "node_modules"} {
		dir := filepath.Join(workDir, hiddenDir)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("secret"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	outsideFile := filepath.Join(outsideDir, "escape.txt")
	if err := os.WriteFile(outsideFile, []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(outsideFile, filepath.Join(workDir, "linked.txt"))

	ctrl := newFakeController()
	ctrl.snap.State.Sessions[0].Workspace = workDir
	ctrl.snap.State.Sessions[0].AvailableCommands = []desktopstate.AvailableCommandState{
		{Name: "mode", Description: "Switch mode", InputHint: "<ask|plan>"},
		{Name: "model", Description: "Switch model"},
		{Name: "new", Description: "Start a new session"},
	}
	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)

	// Slash suggestions filter commands by prefix and carry hints.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/partials/composer/suggest?trigger=slash&q=mo", nil))
	slashBody := rec.Body.String()
	for _, want := range []string{
		`role="listbox"`,
		`data-suggest-trigger="slash"`,
		`data-suggest-insert="/mode "`,
		`data-suggest-insert="/model "`,
		`&lt;ask|plan&gt;`,
	} {
		if !strings.Contains(slashBody, want) {
			t.Fatalf("slash suggest missing %q: %.500s", want, slashBody)
		}
	}
	if !strings.Contains(slashBody, `title="Switch mode"`) {
		t.Fatalf("slash suggest missing description title attribute: %.500s", slashBody)
	}
	if strings.Contains(slashBody, `data-suggest-insert="/new "`) {
		t.Fatalf("slash suggest did not filter out /new: %.500s", slashBody)
	}

	// Empty slash match renders empty state.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/partials/composer/suggest?trigger=slash&q=zzz", nil))
	if !strings.Contains(rec.Body.String(), "No matching commands") {
		t.Fatalf("expected empty slash message, got: %.300s", rec.Body.String())
	}

	// Mention suggestions include agents + workspace files/dirs, skipping dot-dirs/node_modules/symlinks.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/partials/composer/suggest?trigger=mention&q=", nil))
	mentionBody := rec.Body.String()
	for _, want := range []string{
		`data-suggest-insert="@strength "`,
		`data-suggest-insert="@agility "`,
		`data-suggest-insert="@intelligence "`,
		`data-suggest-insert="@main.go "`,
		`data-suggest-insert="@pkg/"`,
	} {
		if !strings.Contains(mentionBody, want) {
			t.Fatalf("mention suggest missing %q: %.600s", want, mentionBody)
		}
	}
	for _, forbidden := range []string{".git", ".hidden", "node_modules", "linked.txt", "secret.txt"} {
		if strings.Contains(mentionBody, forbidden) {
			t.Fatalf("mention suggest leaked %q: %.600s", forbidden, mentionBody)
		}
	}

	// Remote SSH sessions offer agents only and must not scan local workspace files.
	ctrl.snap.State.ActiveAgentID = "ssh:dev"
	ctrl.snap.State.Sessions[0].AgentID = "ssh:dev"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/partials/composer/suggest?trigger=mention&q=", nil))
	remoteBody := rec.Body.String()
	if !strings.Contains(remoteBody, `data-suggest-insert="@strength "`) {
		t.Fatalf("remote mention suggest missing @strength: %.400s", remoteBody)
	}
	if strings.Contains(remoteBody, "main.go") || strings.Contains(remoteBody, "pkg/") {
		t.Fatalf("remote mention suggest must not list local files: %.400s", remoteBody)
	}

	// Unknown trigger returns empty 200.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/partials/composer/suggest?trigger=unknown&q=x", nil))
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Fatalf("unknown trigger got status=%d body=%q", rec.Code, rec.Body.String())
	}

	// Verify page markup and CSS/JS assets wire autocomplete cleanly without backdrop-filter.
	pageRec := httptest.NewRecorder()
	h.ServeHTTP(pageRec, httptest.NewRequest(http.MethodGet, "/", nil))
	for _, want := range []string{`id="composer-suggest"`, `aria-controls="composer-suggest"`, `aria-autocomplete="list"`, `id="composer-error"`} {
		if !strings.Contains(pageRec.Body.String(), want) {
			t.Fatalf("session page missing %q", want)
		}
	}
	cssRec := httptest.NewRecorder()
	h.ServeHTTP(cssRec, httptest.NewRequest(http.MethodGet, "/assets/app.css", nil))
	css := cssRec.Body.String()
	if !strings.Contains(css, ".composer-suggest-card") || !strings.Contains(css, ".composer-error") {
		t.Fatal("app.css missing composer suggest/error styles")
	}
	assertCSSRule := func(selector string, props ...string) {
		t.Helper()
		start := strings.Index(css, selector)
		if start < 0 {
			t.Fatalf("app.css missing rule %q", selector)
		}
		block := css[start:]
		if end := strings.Index(block, "}"); end >= 0 {
			block = block[:end]
		}
		for _, prop := range props {
			if !strings.Contains(block, prop) {
				t.Fatalf("app.css rule %q missing %q: %s", selector, prop, block)
			}
		}
	}
	assertCSSRule(".comp-pop-group-label {", "flex-shrink: 0;")
	assertCSSRule(".comp-pop-item {", "flex-shrink: 0;")
	assertCSSRule(".comp-suggest-item .comp-pop-sub {", "overflow: hidden;", "text-overflow: ellipsis;", "white-space: nowrap;")
	if strings.Contains(css, "backdrop-filter") {
		t.Fatal("app.css must not use backdrop-filter")
	}
	jsRec := httptest.NewRecorder()
	h.ServeHTTP(jsRec, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	js := jsRec.Body.String()
	for _, want := range []string{"detectComposerTrigger", "X-Proton-Keep-Draft", "/partials/composer/suggest"} {
		if !strings.Contains(js, want) {
			t.Fatalf("app.js missing %q", want)
		}
	}
}

func TestPromptSendExpandsMentionsAndKeepsDraftOnError(t *testing.T) {
	workDir := t.TempDir()
	helloPath := filepath.Join(workDir, "hello.go")
	if err := os.WriteFile(helloPath, []byte("package main\nfunc hello() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	imgPath := filepath.Join(workDir, "shot.png")
	if err := os.WriteFile(imgPath, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctrl := newFakeController()
	ctrl.snap.State.Sessions[0].Workspace = workDir
	ui := newUIState("mocha")
	ui.view = "session"
	key := draftKeyFor(controller.ProtonmanAgentID, ctrl.snap.State.ActiveSessionID)
	ui.draftAttachmentsBySession = map[string][]desktopstate.AttachmentState{
		key: {{ID: "att-1", Name: "shot.png", Path: imgPath}},
	}
	h := newHandler(ctrl, ui)

	postForm := func(path, data string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(data))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// Missing @file surfaces inline error, keeps draft header, and preserves attachments.
	rec := postForm("/actions/prompt/send", "prompt="+url.QueryEscape("check @missing.go"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if rec.Header().Get("X-Proton-Keep-Draft") != "1" {
		t.Fatalf("expected X-Proton-Keep-Draft=1, got %q", rec.Header().Get("X-Proton-Keep-Draft"))
	}
	if !strings.Contains(rec.Body.String(), `id="composer-error"`) || !strings.Contains(rec.Body.String(), "missing.go") {
		t.Fatalf("expected #composer-error mentioning missing.go, got: %.500s", rec.Body.String())
	}
	if len(ctrl.prompts) != 0 {
		t.Fatalf("expected prompt not sent on mention error, got %#v", ctrl.prompts)
	}
	ui.mu.Lock()
	keptAtts := len(ui.draftAttachmentsBySession[key])
	ui.mu.Unlock()
	if keptAtts != 1 {
		t.Fatalf("draftAttachments lost on mention error: %d", keptAtts)
	}

	// Switching sessions clears stale draft error.
	postForm("/actions/session/select", "hostId="+url.QueryEscape(controller.ProtonmanAgentID)+"&sessionId=s1")
	ui.mu.Lock()
	errAfterSelect := ui.draftErrorBySession[draftKeyFor(controller.ProtonmanAgentID, "s1")]
	ui.mu.Unlock()
	if errAfterSelect != "" {
		t.Fatalf("expected draftError cleared on session select, got %q", errAfterSelect)
	}

	// Valid @agent + @file expands locally and consumes draft attachments.
	rec = postForm("/actions/prompt/send", "prompt="+url.QueryEscape("@strength inspect @hello.go"))
	if rec.Header().Get("X-Proton-Keep-Draft") != "" {
		t.Fatalf("unexpected X-Proton-Keep-Draft header on success: %q", rec.Header().Get("X-Proton-Keep-Draft"))
	}
	if len(ctrl.prompts) != 1 {
		t.Fatalf("expected 1 sent prompt, got %d", len(ctrl.prompts))
	}
	if len(ctrl.lastExpanded.MentionedAgents) != 1 || ctrl.lastExpanded.MentionedAgents[0] != "strength" {
		t.Fatalf("MentionedAgents = %#v, want [strength]", ctrl.lastExpanded.MentionedAgents)
	}
	if len(ctrl.lastExpanded.MentionedFiles) != 1 || ctrl.lastExpanded.MentionedFiles[0] != "hello.go" {
		t.Fatalf("MentionedFiles = %#v, want [hello.go]", ctrl.lastExpanded.MentionedFiles)
	}
	if !strings.Contains(ctrl.lastExpanded.TurnPrompt, "func hello() {}") {
		t.Fatalf("TurnPrompt did not inline hello.go: %q", ctrl.lastExpanded.TurnPrompt)
	}
	if len(ctrl.lastExpanded.Attachments) != 1 || ctrl.lastExpanded.Attachments[0].ID != "att-1" {
		t.Fatalf("Attachments not preserved: %#v", ctrl.lastExpanded.Attachments)
	}

	// Remote SSH sessions skip local @file expansion and forward raw prompt.
	ctrl.snap.State.ActiveAgentID = "ssh:dev"
	ctrl.snap.State.Sessions[0].AgentID = "ssh:dev"
	rec = postForm("/actions/prompt/send", "prompt="+url.QueryEscape("check @missing.go"))
	if rec.Header().Get("X-Proton-Keep-Draft") != "" {
		t.Fatalf("remote prompt should not fail local expansion: %q", rec.Header().Get("X-Proton-Keep-Draft"))
	}
	if len(ctrl.prompts) != 2 || ctrl.prompts[1] != "check @missing.go" {
		t.Fatalf("remote prompt = %#v, want raw 'check @missing.go'", ctrl.prompts)
	}
}

func TestMultiTurnInterleavedThinkingActivityGroup(t *testing.T) {
	t0 := time.Date(2026, 12, 23, 1, 0, 0, 0, time.UTC)
	var items []desktopstate.TimelineItem
	for round := range 5 {
		base := t0.Add(time.Duration(round*2) * time.Second)
		items = append(items,
			desktopstate.TimelineItem{
				ID:         fmt.Sprintf("r%d-t1", round),
				Kind:       desktopstate.TimelineTool,
				Title:      fmt.Sprintf("read file_%d_a.go", round),
				Text:       "package main",
				Status:     "completed",
				StartedAt:  base,
				FinishedAt: base.Add(500 * time.Millisecond),
			},
			desktopstate.TimelineItem{
				ID:         fmt.Sprintf("r%d-t2", round),
				Kind:       desktopstate.TimelineTool,
				Title:      fmt.Sprintf("grep sym_%d", round),
				Text:       "hit",
				Status:     "completed",
				StartedAt:  base.Add(500 * time.Millisecond),
				FinishedAt: base.Add(time.Second),
			},
			desktopstate.TimelineItem{
				ID:         fmt.Sprintf("r%d-th", round),
				Kind:       desktopstate.TimelineStatus,
				Title:      "Thinking",
				Text:       fmt.Sprintf("Considering step %d\nmore detail", round),
				Status:     "thought",
				StartedAt:  base.Add(time.Second),
				FinishedAt: base.Add(2 * time.Second),
			},
		)
	}
	items = append(items, desktopstate.TimelineItem{
		ID:         "r5-t1",
		Kind:       desktopstate.TimelineTool,
		Title:      "read final.go",
		Text:       "package main",
		Status:     "completed",
		StartedAt:  t0.Add(10 * time.Second),
		FinishedAt: t0.Add(11 * time.Second),
	})

	ctrl := newFakeController()
	ctrl.snap.State.Sessions[0].Status = "running"
	ctrl.snap.State.Sessions[0].Timeline = items

	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()

	if count := strings.Count(body, `class="tl-item tl-activity-group`); count != 1 {
		t.Fatalf("expected 1 coalesced activity-group, got %d", count)
	}
	for _, want := range []string{
		`id="tl-ag-grp-r0-t1"`,
		`Explored 11 items`,
		`class="ag-meta">5 thoughts<`,
		`class="ag-live-line"`,
		`<span class="shimmer">Working…</span>`,
		`class="activity-rail"`,
		`Considering step 0`,
		`file_4_a.go`,
		`final.go`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("multi-turn activity group missing %q", want)
		}
	}
	if strings.Contains(body, `class="agent-loading"`) {
		t.Fatal("must not render duplicate orphan .agent-loading row when trailing activity-group is active")
	}

	// Completing the turn with assistant prose collapses the trace cleanly and keeps prose top-level.
	ctrl.snap.State.Sessions[0].Status = "idle"
	ctrl.snap.State.Sessions[0].Timeline = append(items, desktopstate.TimelineItem{
		ID:   "final-ans",
		Kind: desktopstate.TimelineAssistant,
		Text: "All done with **summary**.",
	})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	doneBody := rec.Body.String()
	if strings.Contains(doneBody, `class="ag-live-line"`) {
		t.Fatal("completed activity-group must not show live status line")
	}
	if strings.Contains(doneBody, `<details data-tool-id="tl-ag-grp-r0-t1" open`) {
		t.Fatal("activity-group must default collapsed")
	}
	if !strings.Contains(doneBody, `<strong>summary</strong>`) {
		t.Fatal("final assistant prose missing")
	}
	// Verify failed tool inside activity-group surfaces a danger pill on the summary header.
	ctrl.snap.State.Sessions[0].Timeline[0].Status = "failed"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(rec.Body.String(), `class="ag-pill err">1 failed<`) {
		t.Fatal("expected failed count badge on collapsed activity-group header")
	}
}

func TestFeatureToolsUXPolish(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.State.Sessions[0].Timeline = []desktopstate.TimelineItem{
		{ID: "ft-1", Kind: desktopstate.TimelineTool, Title: "Search web: golang generics", Text: "result", Status: "completed"},
		{ID: "ft-2", Kind: desktopstate.TimelineTool, Title: "Fetch https://go.dev", Text: "ok", Status: "completed"},
		{ID: "ft-3", Kind: desktopstate.TimelineTool, Title: "Activate skill caveman", Text: "activated", Status: "completed"},
		{ID: "ft-4", Kind: desktopstate.TimelineTool, Title: "Update tasks (2 changes)", Text: "done", Status: "completed"},
		{ID: "ft-5", Kind: desktopstate.TimelineTool, Title: "Check task list", Text: "[]", Status: "completed"},
		{ID: "ft-6", Kind: desktopstate.TimelineTool, Title: "mcp.github.list_issues", Text: "[]", Status: "completed"},
		{ID: "ft-7", Kind: desktopstate.TimelineTool, Title: "Delegate [agility]: Trace bug", Text: "ok", Status: "completed"},
		{ID: "ft-8", Kind: desktopstate.TimelineTool, Title: "Ask: Which target?", Text: "macOS", Status: "completed"},
	}
	ctrl.snap.State.Sessions[0].Subagents = []desktopstate.SubagentState{
		{ID: "sa-run", Profile: "agility", Task: "Scan repo", Status: "running"},
	}
	ctrl.snap.State.PermissionInbox = []desktopstate.PermissionRequest{
		{RequestID: "p-mcp", Title: "Call GitHub", ToolName: "mcp.github.create_issue", Risk: "medium"},
	}
	ctrl.snap.State.QuestionInbox = []desktopstate.QuestionRequest{
		{RequestID: "q-ux", Questions: []desktopstate.QuestionItemState{{Question: "Pick?", Options: []string{"A", "B"}}}},
	}

	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()

	for _, want := range []string{
		`2 web lookups, activated 1 skill, updated tasks, 1 MCP call, 1 subagent, 1 step`,
		`<b>Web</b>`,
		`golang generics`,
		`<b>Skill</b>`,
		`caveman`,
		`<b>Tasks</b>`,
		`<b>MCP</b>`,
		`<span class="srv">github · </span>`,
		`list_issues`,
		`<b>Subagent</b>`,
		`<b>Asked</b>`,
		`class="ag-pill mcp">MCP<`,
		`class="ag-pill mcp">skill<`,
		`class="ag-pill info">web<`,
		`class="tb-spinner"`,
		`class="q-submit-pill" type="submit" disabled`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("feature tools UX missing %q", want)
		}
	}
	if strings.Contains(body, `aria-label="Skip question"`) {
		t.Fatal("duplicate top-right Skip question button should be removed")
	}

	cssRec := httptest.NewRecorder()
	h.ServeHTTP(cssRec, httptest.NewRequest(http.MethodGet, "/assets/app.css", nil))
	if !strings.Contains(cssRec.Body.String(), ".q-submit-pill:disabled") {
		t.Fatal("app.css missing .q-submit-pill:disabled styling")
	}
}

func TestDesktopSkillsAutocompleteAndRightBarToggle(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.State.Sessions[0].Skills = []desktopstate.SkillState{
		{Name: "caveman", Description: "Concise replies", Scope: "user", Active: true},
		{Name: "ui-ux-pro-max", Description: "UI design guidance", Scope: "project", Active: false},
	}
	ui := newUIState("mocha")
	ui.view = "session"
	ui.rightBarOpen = true
	ui.rightBarTab = "overview"
	h := newHandler(ctrl, ui)

	// /skill <query> autocompletes discovered skills from session state.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/partials/composer/suggest?trigger=slash&q="+url.QueryEscape("skill ca"), nil))
	suggestBody := rec.Body.String()
	for _, want := range []string{`data-suggest-insert="/skill caveman "`, `Concise replies`, `>active<`} {
		if !strings.Contains(suggestBody, want) {
			t.Fatalf("skill suggest missing %q: %.400s", want, suggestBody)
		}
	}
	if strings.Contains(suggestBody, "ui-ux-pro-max") {
		t.Fatal("skill suggest did not filter out ui-ux-pro-max")
	}

	// Right bar renders interactive Skills section.
	pageRec := httptest.NewRecorder()
	h.ServeHTTP(pageRec, httptest.NewRequest(http.MethodGet, "/", nil))
	pageBody := pageRec.Body.String()
	for _, want := range []string{`class="rb-skill-list"`, `hx-post="/actions/skills/toggle"`, `caveman`, `ui-ux-pro-max`, `>project<`, `>active<`} {
		if !strings.Contains(pageBody, want) {
			t.Fatalf("rightbar skills missing %q", want)
		}
	}

	// Toggling calls ctrl.ToggleSkill.
	req := httptest.NewRequest(http.MethodPost, "/actions/skills/toggle", strings.NewReader("name=ui-ux-pro-max"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	toggleRec := httptest.NewRecorder()
	h.ServeHTTP(toggleRec, req)
	if toggleRec.Code != http.StatusOK || len(ctrl.toggledSkills) != 1 || ctrl.toggledSkills[0] != "s1:ui-ux-pro-max" {
		t.Fatalf("toggledSkills = %#v (status=%d)", ctrl.toggledSkills, toggleRec.Code)
	}
}

func TestRedesignClassifyToolsGoalTodoAndLiveSubagents(t *testing.T) {
	cases := []struct {
		title      string
		kind       string
		wantVerb   string
		wantServer string
		wantIcon   string
	}{
		{"read main.go", "", "Read", "", "i-file"},
		{"ls apps/desktop", "", "List", "", "i-folder"},
		{"find files *.go", "", "Find", "", "i-search"},
		{"grep foo", "", "Search", "", "i-search"},
		{"edit app.go", "", "Edited", "", "i-diff"},
		{"write out.go", "", "Write", "", "i-file"},
		{"apply patch fix.diff", "", "Patch", "", "i-diff"},
		{"restore checkpoint c1", "", "Restore", "", "i-history"},
		{"bash go test", "", "Ran", "", "i-terminal"},
		{"run: make build", "", "Ran", "", "i-terminal"},
		{"check git status", "", "Git", "", "i-git"},
		{"git status -s", "", "Git", "", "i-git"},
		{"calculate 2+2", "", "Calculate", "", "i-calc"},
		{"search web: wails v3", "", "Web", "", "i-globe"},
		{"fetch https://go.dev", "", "Web", "", "i-globe"},
		{"activate skill ui-ux-pro-max", "", "Skill", "", "i-spark"},
		{"update tasks (3 changes)", "", "Tasks", "", "i-checks"},
		{"check task list", "", "Tasks", "", "i-checks"},
		{"delegate [agility]: inspect", "", "Subagent", "", "i-cpu"},
		{"wait for agent activity", "", "Waited", "", "i-clock"},
		{"cancel agent a1", "", "Cancelled", "", "i-x-circle"},
		{"ask: confirm?", "", "Asked", "", "i-help"},
		{"mcp.github.list_issues", "", "MCP", "github", "i-plug"},
		{"mcp__slack__post_message", "", "MCP", "slack", "i-plug"},
		{"third_party_read", "read", "Read", "", "i-file"},
		{"third_party_edit", "edit", "Edited", "", "i-diff"},
		{"third_party_search", "search", "Search", "", "i-search"},
		{"third_party_exec", "execute", "Ran", "", "i-terminal"},
		{"third_party_fetch", "fetch", "Web", "", "i-globe"},
	}
	for _, tc := range cases {
		verb, server, _, icon, _ := classifyToolDetail(tc.title, tc.kind)
		if verb != tc.wantVerb || server != tc.wantServer || icon != tc.wantIcon {
			t.Errorf("classifyToolDetail(%q, %q) = (%q, %q, %q), want (%q, %q, %q)",
				tc.title, tc.kind, verb, server, icon, tc.wantVerb, tc.wantServer, tc.wantIcon)
		}
	}

	// Render GoalStrip (no Goal, only TodoItems + live subagent), RightBar todo/live subagents,
	// plan/compaction cards, bash-well failed step auto-open, args-fold, and honest LiveSubagentsDock.
	ctrl := newFakeController()
	ctrl.snap.State.Sessions[0].Context.Todo = desktopstate.TodoState{
		Items: []desktopstate.TodoItemState{
			{ID: "t1", Text: "Wire ACP metadata", Status: "completed"},
			{ID: "t2", Text: "Verify desktop build", Status: "in_progress"},
		},
	}
	ctrl.snap.State.Sessions[0].Timeline = []desktopstate.TimelineItem{
		{
			ID:     "plan-1",
			Kind:   desktopstate.TimelineStatus,
			Title:  "Plan",
			Status: "plan",
			Text:   "[x] Wire ACP metadata\n[~] Verify desktop build",
		},
		{
			ID:     "compaction-1",
			Kind:   desktopstate.TimelineStatus,
			Title:  "Context compaction",
			Status: "completed",
			Text:   "Summarized 18 earlier messages.",
		},
		{
			ID:        "bash-fail",
			Kind:      desktopstate.TimelineTool,
			Title:     "run: go test ./...",
			Status:    "failed",
			RawInput:  `{"command":"go test ./..."}`,
			RawOutput: `{"exitCode":2}`,
			Text:      "FAIL example_test.go",
		},
	}
	ctrl.snap.State.Sessions[0].Subagents = []desktopstate.SubagentState{
		{
			ID:      "sa-live",
			Profile: "intelligence",
			Task:    "Check CSS contrast",
			Status:  "running",
			Steps:   []desktopstate.SubagentStepState{{ID: "s1", Title: "read tokens.css", Status: "running"}},
		},
	}

	ui := newUIState("mocha")
	ui.view = "session"
	ui.rightBarOpen = true
	ui.rightBarTab = "overview"
	h := newHandler(ctrl, ui)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()

	for _, want := range []string{
		`id="btnGoalTasks"`,
		`id="todoPopover"`,
		`Task plan · 1 of 2 completed`,
		`data-focus-live-agents`,
		`1 running`,
		`class="plan-card"`,
		`Task plan updated`,
		`class="compaction-divider"`,
		`Context compaction`,
		`class="bash-well is-err"`,
		`exit 2`,
		`data-tool-id="tl-grp-bash-fail-s0" open`,
		`class="args-fold"`,
		`Arguments (JSON)`,
		`class="live-agents-dock"`,
		`Check CSS contrast`,
		`class="todo-card rb-todo-list"`,
		`class="rb-sub-stack"`,
		`Wire ACP metadata`,
		`Verify desktop build`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("redesign page missing %q", want)
		}
	}
	if strings.Contains(body, `/actions/subagent/cancel`) {
		t.Fatal("LiveSubagentsDock must not expose an unbacked per-subagent cancel action")
	}
	if got := strings.Count(body, `id="live-agents-dock"`); got != 1 {
		t.Fatalf(`id="live-agents-dock" count = %d, want 1`, got)
	}
}

func TestDraftAttachmentsIsolatedPerSessionAndPickerErrorsSurfaced(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.State.Sessions = append(ctrl.snap.State.Sessions, desktopstate.SessionState{
		ID: "s2", AgentID: controller.ProtonmanAgentID, Title: "Second",
	})
	imgPath := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(imgPath, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, 0o600); err != nil {
		t.Fatal(err)
	}

	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)

	// Attach in session s1.
	key1 := draftKeyFor(controller.ProtonmanAgentID, ctrl.snap.State.ActiveSessionID)
	if added, msg := ui.addDraftAttachmentPaths(key1, []string{imgPath}); added != 1 || msg != "" {
		t.Fatalf("addDraftAttachmentPaths() = (%d, %q), want (1, empty)", added, msg)
	}
	if vm := ui.buildViewModelNoTimeline(ctrl); len(vm.DraftAttachments) != 1 {
		t.Fatalf("s1 draft attachments = %d, want 1", len(vm.DraftAttachments))
	}

	// Switch to s2: s1's attachments must not bleed across.
	ctrl.snap.State.ActiveSessionID = "s2"
	if vm := ui.buildViewModelNoTimeline(ctrl); len(vm.DraftAttachments) != 0 {
		t.Fatalf("s2 leaked draft attachments from s1: %d", len(vm.DraftAttachments))
	}

	// Picker error is surfaced on s2's draft error without disturbing s1.
	ui.pickImages = func() ([]string, error) { return nil, fmt.Errorf("dialog unavailable") }
	req := httptest.NewRequest(http.MethodPost, "/actions/composer/attach-pick", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if vm := ui.buildViewModelNoTimeline(ctrl); !strings.Contains(vm.DraftError, "dialog unavailable") {
		t.Fatalf("s2 draft error = %q, want picker error", vm.DraftError)
	}

	// Switch back to s1: attachment preserved and s2's error absent.
	ctrl.snap.State.ActiveSessionID = ctrl.snap.State.Sessions[0].ID
	if vm := ui.buildViewModelNoTimeline(ctrl); len(vm.DraftAttachments) != 1 || vm.DraftError != "" {
		t.Fatalf("s1 state corrupted: atts=%d err=%q", len(vm.DraftAttachments), vm.DraftError)
	}

	// Malformed form encoding returns 400.
	badReq := httptest.NewRequest(http.MethodPost, "/actions/session/delete", strings.NewReader("%zz=1"))
	badReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("malformed form status = %d, want 400", badRec.Code)
	}
}

func TestWorktreeSessionActionAndBranchChipRendering(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.State.Sessions[0].WorktreeBranch = "protonman/codex-abc123"
	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)

	// Full page includes sidebar worktree action button and topbar branch chip.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body := rec.Body.String()
	for _, want := range []string{
		`proj-worktree-add`,
		`&#34;worktree&#34;:&#34;true&#34;`,
		`crumb-worktree`,
		`protonman/codex-abc123`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("rendered shell missing %q", want)
		}
	}

	// Posting worktree=true dispatches to NewSessionInWorktree.
	form := strings.NewReader("projectId=p1&worktree=true")
	postReq := httptest.NewRequest(http.MethodPost, "/actions/session/new", form)
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postRec := httptest.NewRecorder()
	h.ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusOK {
		t.Fatalf("worktree new session status = %d, want 200", postRec.Code)
	}
	ctrl.mu.Lock()
	wtCalls := len(ctrl.worktreeCalls)
	newCalls := len(ctrl.newSessionCalls)
	var firstWT [2]string
	if wtCalls > 0 {
		firstWT = ctrl.worktreeCalls[0]
	}
	ctrl.mu.Unlock()
	if wtCalls != 1 || newCalls != 0 || firstWT[0] != "p1" {
		t.Fatalf("worktreeCalls=%v newSessionCalls=%d, want 1 call for p1", ctrl.worktreeCalls, newCalls)
	}
}

func TestSidebarTreeNoReturnLeakAndStopsOnEmptySearch(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.State.Projects = nil
	ctrl.snap.State.Sessions = nil
	ui := newUIState("mocha")
	h := newHandler(ctrl, ui)

	// Empty project list must not render literal "return".
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/partials/sidebar", nil))
	body := rec.Body.String()
	if strings.Contains(body, ">return<") || strings.Contains(body, "yet.</div>return") || strings.Contains(body, "\nreturn") || strings.Contains(body, "return<") {
		t.Fatalf("empty sidebar leaked literal return: %s", body)
	}
	if !strings.Contains(body, "No projects on This Mac yet.") {
		t.Fatalf("empty sidebar missing notice: %s", body)
	}

	// Search with zero matches must not render project rows underneath.
	ctrl.snap.State.Projects = []desktopstate.ProjectState{
		{ID: "p1", Name: "proton-demo", Folders: []desktopstate.ProjectFolder{{Path: "/work/proton-demo"}}},
	}
	ctrl.snap.State.Sessions = []desktopstate.SessionState{
		{ID: "s1", AgentID: controller.ProtonmanAgentID, ProjectID: "p1", Title: "Alpha"},
	}
	ui.searchOpen = true
	ui.query = "NoSuchSession"
	searchRec := httptest.NewRecorder()
	h.ServeHTTP(searchRec, httptest.NewRequest(http.MethodGet, "/partials/search?q=NoSuchSession", nil))
	searchBody := searchRec.Body.String()
	if strings.Contains(searchBody, "proj-wrap") || strings.Contains(searchBody, "proton-demo") {
		t.Fatalf("empty search rendered project rows underneath: %s", searchBody)
	}
	if strings.Contains(searchBody, "</div>return") || strings.Contains(searchBody, "return") {
		t.Fatalf("empty search leaked literal return: %s", searchBody)
	}
}

func TestPromptSendResetsSyncDigestsBeforeFailureSync(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.Revision = 1
	ctrl.snap.State.Sessions[0].Status = desktopstate.TaskIdle
	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)

	// Initial delta sync records idle digests.
	sync1 := httptest.NewRecorder()
	h.ServeHTTP(sync1, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	if sync1.Code != http.StatusOK {
		t.Fatalf("initial sync status = %d, want 200", sync1.Code)
	}

	// Out-of-band prompt send must invalidate cached sync digests.
	sendReq := httptest.NewRequest(http.MethodPost, "/actions/prompt/send", strings.NewReader("prompt=hi"))
	sendReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	sendRec := httptest.NewRecorder()
	h.ServeHTTP(sendRec, sendReq)
	if sendRec.Code != http.StatusOK {
		t.Fatalf("prompt send status = %d, want 200", sendRec.Code)
	}

	// Prompt fails quickly back to non-busy status; next delta sync must re-emit idle chrome.
	ctrl.mu.Lock()
	ctrl.snap.Revision = 2
	ctrl.snap.State.Sessions[0].Status = desktopstate.TaskFailed
	ctrl.snap.State.Sessions[0].Timeline = append(ctrl.snap.State.Sessions[0].Timeline, desktopstate.TimelineItem{
		ID: "err-1", Kind: desktopstate.TimelineStatus, Title: "Authentication failed", Text: "401", Status: "failed",
	})
	ctrl.mu.Unlock()

	sync2 := httptest.NewRecorder()
	h.ServeHTTP(sync2, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	if sync2.Code != http.StatusOK {
		t.Fatalf("post-failure sync status = %d, want 200", sync2.Code)
	}
	body := sync2.Body.String()
	for _, want := range []string{
		`hx-target="#topbar"`,
		`hx-target="#composer-submit"`,
		`hx-target="#composer-busy-hint"`,
		`class="composer-busy-hint idle"`,
		`Authentication failed`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("post-failure sync missing %q in body", want)
		}
	}
}

func TestOpenProjectModalRefreshesAvailability(t *testing.T) {
	ctrl := newFakeController()
	ui := newUIState("mocha")
	h := newHandler(ctrl, ui)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/project?id=p1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("open project modal status = %d, want 200", rec.Code)
	}
	ctrl.mu.Lock()
	refreshes := ctrl.projRefreshes
	ctrl.mu.Unlock()
	if refreshes == 0 {
		t.Fatal("opening project modal did not refresh folder availability")
	}
}

func TestPermissionCardSuppressesRedundantToolRequestJSON(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.State.PermissionInbox = []desktopstate.PermissionRequest{{
		RequestID: "req-1",
		SessionID: "s1",
		AgentID:   controller.ProtonmanAgentID,
		Title:     "edit · router.go",
		Detail:    "Tool request:\n{\"name\":\"edit\"}",
		RawJSON:   "{\n  \"name\": \"edit\"\n}",
		Options:   []desktopstate.PermissionOption{{ID: "allow", Name: "Allow once", Kind: "allow_once"}},
	}}
	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	if strings.Contains(body, `class="perm-detail"`) {
		t.Fatalf("redundant Tool request JSON detail was rendered alongside RawJSON")
	}
	if !strings.Contains(body, `Show raw parameters (JSON)`) {
		t.Fatalf("expected collapsible raw parameters section")
	}
}
