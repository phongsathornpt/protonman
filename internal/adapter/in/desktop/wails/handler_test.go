//go:build desktop_wails

package wailsdesktop

import (
	"fmt"
	"net/http"
	"net/http/httptest"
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
	projRefreshes   int
	sshProfiles     []sshconnection.Profile
	sshActions      []string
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

func (f *fakeController) DeleteSessionAsync(string, ...string)    {}
func (f *fakeController) RenameSession(string, string, ...string) {}

func (f *fakeController) RefreshSessionsAsync() {}

func (f *fakeController) SendExpandedPrompt(p controller.ExpandedPrompt) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prompts = append(f.prompts, p.TurnPrompt)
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
	f.snap.Terminals = nil
	f.snap.TerminalActiveID = ""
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

func TestPhase2SidebarCollapseFilterAndModals(t *testing.T) {
	ctrl := newFakeController()
	ui := newUIState("mocha")
	h := newHandler(ctrl, ui)

	// Sidebar collapse/expand.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/actions/sidebar/toggle", nil))
	if !strings.Contains(rec.Body.String(), `class="sidebar collapsed"`) {
		t.Fatal("sidebar toggle did not collapse sidebar")
	}
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/actions/sidebar/toggle", nil))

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
	if !strings.Contains(rec.Body.String(), "Ship Phase 3") {
		t.Fatal("rightbar overview missing active goal")
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/partials/rightbar/terminal", nil))
	if !strings.Contains(rec.Body.String(), "pure-Go shell pane") {
		t.Fatal("empty terminal tab missing prompt")
	}

	rec = postForm("/actions/terminal/start", "")
	if ctrl.termStarted != 1 || !strings.Contains(rec.Body.String(), "$ ls") {
		t.Fatalf("terminal start failed: started=%d", ctrl.termStarted)
	}
	if !strings.Contains(rec.Body.String(), "term-screen-full") || !strings.Contains(rec.Body.String(), "rb-term-head") {
		t.Fatal("terminal did not render full-bleed single-row header design")
	}
	// Overflow menu toggle exposes Clear/Kill/Close + backdrop dismiss.
	rec = postForm("/actions/terminal/menu/toggle", "")
	if !strings.Contains(rec.Body.String(), `class="term-menu"`) || !strings.Contains(rec.Body.String(), `id="popoverBackdrop"`) {
		t.Fatal("terminal overflow menu did not open with dismiss backdrop")
	}
	rec = postForm("/actions/popover/close", "")
	if strings.Contains(rec.Body.String(), `class="term-menu"`) {
		t.Fatal("popover close did not dismiss terminal overflow menu")
	}
	// Expand toggle expands right bar.
	rec = postForm("/actions/rightbar/expand", "")
	if !strings.Contains(rec.Body.String(), `class="rightbar expanded"`) {
		t.Fatal("rightbar expand toggle failed")
	}
	// Sync on terminal tab patches #term-screen-term-1 directly (preserves prompt input focus).
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	if !strings.Contains(rec.Body.String(), `hx-target="#term-screen-term-1"`) || strings.Contains(rec.Body.String(), `class="term-prompt-dock`) {
		t.Fatalf("terminal sync should only update screen node, got: %.240s", rec.Body.String())
	}
	postForm("/actions/terminal/input", "id=term-1&input=pwd")
	postForm("/actions/terminal/input", "id=term-1&input=")
	postForm("/actions/terminal/input", "id=term-1&signal=sigint")
	if len(ctrl.termWrites) != 3 || ctrl.termWrites[0] != "term-1:pwd\n" || ctrl.termWrites[1] != "term-1:\n" || ctrl.termWrites[2] != "term-1:\x03" {
		t.Fatalf("termWrites = %#v", ctrl.termWrites)
	}
	postForm("/actions/terminal/clear", "id=term-1")
	postForm("/actions/terminal/kill", "id=term-1")
	rec = postForm("/actions/terminal/close", "id=term-1")
	if len(ctrl.termCleared) != 1 || len(ctrl.termKilled) != 1 || len(ctrl.termClosed) != 1 {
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
