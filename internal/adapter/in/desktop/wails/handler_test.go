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

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/controller"
	"github.com/phongsathornpt/protonman/internal/app"
	"github.com/phongsathornpt/protonman/internal/core/sshconnection"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

type fakeController struct {
	mu              sync.Mutex
	snap            controller.Snapshot
	prompts         []string
	lastImagePaths  []string
	cancels         int
	themes          []string
	runtimeModel    string
	runtimeReason   string
	runtimePermMode string
	resolvedPerms   []string
	resolvedQs      []desktopstate.QuestionResponse
	termStarted     int
	termWrites      []string
	termCleared     []string
	termKilled      []string
	termClosed      []string
	authCalls       []string
	savedProviders  []controller.ProvidersSaveParams
	deletedProvs    []string
	savedMCP        []string
	removedMCP      []string
	mcpReconnects   int
	savedPerms      *controller.PermissionSettingsSnapshot
	savedProject    *app.ProjectWorkspaceSettings
	removedProjects []string
	projRefreshes   int
	sshProfiles     []sshconnection.Profile
	sshActions      []string
	renamedSessions []string
	deletedSessions []string
	remoteAdded     []string
	remoteListing   controller.RemoteDirList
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
	f.snap.Terminals = []app.TerminalSnapshot{
		{
			ID:      "term-1",
			Title:   "shell",
			Running: true,
			Screen: app.TerminalScreen{
				Viewport: [][]app.TerminalCell{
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
	kept := make([]app.TerminalSnapshot, 0, len(f.snap.Terminals))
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

func (f *fakeController) SaveProjectSettings(settings app.ProjectWorkspaceSettings) error {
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
	for _, want := range []string{"/assets/htmx.min.js", "Home Overview", `aria-current="page"`, "proton:refresh"} {
		if !strings.Contains(body, want) {
			t.Fatalf("GET / missing %q", want)
		}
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
	for _, want := range []string{"<strong>bold</strong>", `class="code-card"`, `class="t-k">func</span>`, `class="diff-add">+new`, `id="perm-perm-1"`, `id="q-q-1"`, `aria-label="Model"`, `aria-label="Reasoning effort"`, `aria-label="Permission mode"`} {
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
	if !strings.Contains(rec.Body.String(), "term-screen-full") || !strings.Contains(rec.Body.String(), "rb-term-head") {
		t.Fatal("terminal did not render full-bleed single-row header design")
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
	postForm("/actions/terminal/input", "id=term-1&input=")
	postForm("/actions/terminal/input", "id=term-1&signal=sigint")
	if len(ctrl.termWrites) != 3 || ctrl.termWrites[0] != "term-1:pwd\n" || ctrl.termWrites[1] != "term-1:\n" || ctrl.termWrites[2] != "term-1:\x03" {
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
	// Exited terminal disables prompt input on sync transition.
	ctrl.snap.Terminals[0].Running = false
	ctrl.snap.Revision++
	exitedRec := httptest.NewRecorder()
	h.ServeHTTP(exitedRec, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	if !strings.Contains(exitedRec.Body.String(), `Session exited`) || !strings.Contains(exitedRec.Body.String(), `disabled`) {
		t.Fatalf("exited terminal sync should disable prompt input: %.320s", exitedRec.Body.String())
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
	}

	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`Thought for 4s`,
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
		`Trace layout overflow`,
		`<span class="sub-kind">agility</span>`,
		`2 steps`,
		`grep overflow`,
		`Found 2 missing min-height rules`,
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
	if len(ui.draftAttachments) != 1 || ui.draftAttachments[0].Path != imgPath {
		t.Fatalf("draftAttachments = %#v, want single %q", ui.draftAttachments, imgPath)
	}

	// Draft preview serves image with no-store.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/draft-attachment?id="+url.QueryEscape(imgPath), nil))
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
	if len(ui.draftAttachments) != 0 {
		t.Fatalf("draftAttachments not cleared after send: %#v", ui.draftAttachments)
	}

	// Attach then remove works.
	ui.addDraftAttachmentPaths([]string{imgPath})
	remReq := httptest.NewRequest(http.MethodPost, "/actions/composer/attach-remove", strings.NewReader("id="+url.QueryEscape(imgPath)))
	remReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, remReq)
	if len(ui.draftAttachments) != 0 {
		t.Fatalf("draftAttachments not removed: %#v", ui.draftAttachments)
	}
}
