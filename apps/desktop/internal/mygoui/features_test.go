//go:build desktop_mygo

package mygoui

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

type recordingController struct {
	*fakeController
	mu              sync.Mutex
	newInProject    []string
	deletedSessions []string
	killedTerms     []string
	closedTerms     []string
	clearedTerms    []string
	savedProjects   []userstores.ProjectWorkspaceSettings
	removedProjects []string
	addedRemote     []string
	authRefreshed   int
	authMethods     []string
	loggedOut       int
	recheckedAgents int
	removedMCP      []string
	savedPerms      []controller.PermissionSettingsSnapshot
	listedDirs      []string
}

func (r *recordingController) NewSessionInProject(pid, _ string) {
	r.mu.Lock()
	r.newInProject = append(r.newInProject, pid)
	r.mu.Unlock()
}
func (r *recordingController) DeleteSessionAsync(sid string, _ ...string) {
	r.mu.Lock()
	r.deletedSessions = append(r.deletedSessions, sid)
	r.mu.Unlock()
}
func (r *recordingController) KillTerminal(id string) {
	r.mu.Lock()
	r.killedTerms = append(r.killedTerms, id)
	r.mu.Unlock()
}
func (r *recordingController) CloseTerminal(id string) {
	r.mu.Lock()
	r.closedTerms = append(r.closedTerms, id)
	r.mu.Unlock()
}
func (r *recordingController) ClearTerminal(id string) {
	r.mu.Lock()
	r.clearedTerms = append(r.clearedTerms, id)
	r.mu.Unlock()
}
func (r *recordingController) SaveProjectSettings(s userstores.ProjectWorkspaceSettings) error {
	r.mu.Lock()
	r.savedProjects = append(r.savedProjects, s)
	r.mu.Unlock()
	return nil
}
func (r *recordingController) RemoveProject(key string) error {
	r.mu.Lock()
	r.removedProjects = append(r.removedProjects, key)
	r.mu.Unlock()
	return nil
}
func (r *recordingController) ListRemoteDirectories(_, path string) (controller.RemoteDirList, error) {
	r.mu.Lock()
	r.listedDirs = append(r.listedDirs, path)
	r.mu.Unlock()
	return controller.RemoteDirList{Path: path, Parent: "/home"}, nil
}
func (r *recordingController) AddRemoteProject(_, path, _ string) error {
	r.mu.Lock()
	r.addedRemote = append(r.addedRemote, path)
	r.mu.Unlock()
	return nil
}
func (r *recordingController) RefreshAuthStatus() {
	r.mu.Lock()
	r.authRefreshed++
	r.mu.Unlock()
}
func (r *recordingController) Authenticate(id string) {
	r.mu.Lock()
	r.authMethods = append(r.authMethods, id)
	r.mu.Unlock()
}
func (r *recordingController) Logout() {
	r.mu.Lock()
	r.loggedOut++
	r.mu.Unlock()
}
func (r *recordingController) RecheckAgents() {
	r.mu.Lock()
	r.recheckedAgents++
	r.mu.Unlock()
}
func (r *recordingController) RemoveMCPIntegration(name string) {
	r.mu.Lock()
	r.removedMCP = append(r.removedMCP, name)
	r.mu.Unlock()
}
func (r *recordingController) SavePermissionSettingsAsync(s controller.PermissionSettingsSnapshot, onDone func(error)) {
	r.mu.Lock()
	r.savedPerms = append(r.savedPerms, s)
	r.mu.Unlock()
	if onDone != nil {
		onDone(nil)
	}
}

func TestAllDesktopInteractiveFeatures(t *testing.T) {
	ws := t.TempDir()
	pngPath := makeTestPNG(t, "preview.png")
	base := newFakeController(ws)
	base.snap.ExpandedProjects = []string{"proj-1"}
	base.snap.ExpandedProjectsSet = true
	base.snap.PinnedSessions = []string{"sess-2"}
	base.snap.State.Sessions = append(base.snap.State.Sessions, desktopstate.SessionState{
		ID: "sess-2", AgentID: controller.ProtonmanAgentID, ProjectID: "proj-1",
		Title: "Pinned Task", Workspace: ws, LastActivityAt: time.Now(),
	})
	base.snap.State.Sessions[0].Subagents = []desktopstate.SubagentState{
		{ID: "sa-1", Profile: "strength", Task: "Refactor widget", Status: "running"},
	}
	base.snap.State.Sessions[0].Timeline[0].Attachments = []desktopstate.AttachmentState{
		{ID: "att-1", Name: "preview.png", Path: pngPath, Width: 16, Height: 16, MIME: "image/png"},
	}
	base.snap.Terminals = []terminalservice.TerminalSnapshot{
		{ID: "term-1", SessionID: "sess-1", Title: "zsh", Running: true},
	}
	base.snap.Providers = []desktopstate.ProviderState{
		{ID: "protonman", Name: "Protonman", Protocol: "openai", BaseURL: "https://api.example.com/v1", DefaultModel: "m1", IsActive: true},
	}
	base.snap.State.Integrations = []desktopstate.MCPIntegrationState{
		{Name: "github", Command: "npx", Args: []string{"-y", "gh"}},
		{Name: "broken-mcp", Command: "bad-bin"},
	}
	base.snap.MCPError = "broken-mcp: failed to start"
	base.snap.AuthState = "authenticated"
	base.snap.LogoutSupported = true
	base.snap.AuthMethods = []controller.ACPAuthMethod{{ID: "oauth", Name: "Browser OAuth"}}
	base.snap.CLIAgents = []controller.CLIAgentSnapshot{
		{ID: "protonman", DisplayName: "Protonman", Kind: "builtin", Transport: "builtin", Installed: true, Enabled: true, State: "connected"},
		{ID: "codex", DisplayName: "Codex", Kind: "cli", Transport: "adapter", Installed: true, Enabled: true, State: "idle"},
	}
	base.snap.PermissionSettingsLoaded = true
	base.snap.PermissionSettings = controller.PermissionSettingsSnapshot{
		Mode: "ask", DefaultAction: "ask",
		Rules: []controller.PermissionRuleSnapshot{
			{Action: "deny", Tool: "bash", Pattern: "rm -rf *", PatternMode: "glob"},
		},
	}
	rc := &recordingController{fakeController: base}
	st := newAppStore(rc, "mocha", nil)
	st.syncNow()

	tt := ui.NewTester(func(c *ui.Context) { renderShell(c, st) }, 1200, 720)
	tt.Frame()

	// 1. Sidebar project '+' must create session WITHOUT collapsing project
	if err := tt.Click("New conversation in proton"); err != nil {
		t.Fatalf("click project +: %v", err)
	}
	if len(rc.newInProject) != 1 || rc.newInProject[0] != "proj-1" {
		t.Fatalf("expected NewSessionInProject(proj-1), got %v", rc.newInProject)
	}
	if len(rc.snap.ExpandedProjects) == 0 {
		t.Fatalf("project + click bubbled and collapsed proj-1")
	}

	// 2. Sidebar inline delete confirm (No cancels, Yes deletes)
	st.confirmDeleteID = "sess-2"
	st.syncNow()
	tt.Frame()
	if err := tt.Click("No"); err != nil {
		t.Fatalf("click delete No: %v", err)
	}
	if len(rc.deletedSessions) != 0 {
		t.Fatalf("expected cancel to abort delete")
	}
	st.confirmDeleteID = "sess-2"
	st.syncNow()
	tt.Frame()
	if err := tt.Click("Yes"); err != nil {
		t.Fatalf("click delete Yes: %v", err)
	}
	if len(rc.deletedSessions) != 1 || rc.deletedSessions[0] != "sess-2" {
		t.Fatalf("expected DeleteSessionAsync(sess-2), got %v", rc.deletedSessions)
	}

	// 3. Search + multi-agent filter
	if err := tt.Click("Search sessions"); err != nil {
		t.Fatalf("click search: %v", err)
	}
	if !tt.HasText("All agents") || !tt.HasText("Codex") {
		t.Fatalf("expected multi-agent filter pills, texts=%q", tt.Texts())
	}

	// 4. Rightbar expand toggle + Terminal Kill/Close inline confirms
	st.activeView = "session"
	st.rightBarOpen = true
	st.rightBarTab = "terminal"
	st.syncNow()
	tt.Frame()
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	if err := tt.Click("Expand panel"); err != nil {
		t.Fatalf("click expand panel: %v", err)
	}
	tt.Advance(350 * time.Millisecond)
	if !st.rightBarExpanded || st.rightBarWidth < 500 {
		t.Fatalf("expected expanded rightbar, expanded=%v width=%v", st.rightBarExpanded, st.rightBarWidth)
	}
	if err := tt.Click("Kill terminal"); err != nil {
		t.Fatalf("click kill terminal: %v", err)
	}
	if !tt.HasText("Kill terminal process?") {
		t.Fatalf("expected kill confirmation bar")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("cancel kill: %v", err)
	}
	if len(rc.killedTerms) != 0 {
		t.Fatalf("cancel must not kill terminal")
	}
	_ = tt.Click("Kill terminal")
	tt.Frame()
	if err := tt.Click("Kill"); err != nil {
		t.Fatalf("confirm kill: %v", err)
	}
	if len(rc.killedTerms) != 1 || rc.killedTerms[0] != "term-1" {
		t.Fatalf("expected KillTerminal(term-1), got %v", rc.killedTerms)
	}
	_ = tt.Click("Close terminal")
	tt.Frame()
	if err := tt.Click("Close"); err != nil {
		t.Fatalf("confirm close: %v", err)
	}
	if len(rc.closedTerms) != 1 || rc.closedTerms[0] != "term-1" {
		t.Fatalf("expected CloseTerminal(term-1), got %v", rc.closedTerms)
	}

	// 5. Image viewer zoom/rotate/reset
	st.openImageViewer("att-1")
	tt.Frame()
	if err := tt.Click("+"); err != nil {
		t.Fatalf("zoom +: %v", err)
	}
	if err := tt.Click("Rotate 0°"); err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if st.imageZoom != 125 || st.imageRotate != 90 {
		t.Fatalf("expected zoom=125 rot=90, got %d %d", st.imageZoom, st.imageRotate)
	}
	if err := tt.Click("Reset"); err != nil {
		t.Fatalf("reset image: %v", err)
	}
	if st.imageZoom != 100 || st.imageRotate != 0 {
		t.Fatalf("expected reset zoom=100 rot=0")
	}
	st.closeModal(true)

	// 6. Remote picker Up + Add project
	st.modal = "remote-picker"
	st.modalOpen = true
	st.remotePicker = &model.RemotePickerView{
		AgentID: "ssh-1", Path: "/home/repo", Parent: "/home",
		Entries: []model.RemoteDirItemView{{Name: "app", Path: "/home/repo/app"}},
	}
	tt.Frame()
	if err := tt.Click("Add project"); err != nil {
		t.Fatalf("add remote project: %v", err)
	}
	if len(rc.addedRemote) != 1 || rc.addedRemote[0] != "/home/repo" {
		t.Fatalf("expected AddRemoteProject(/home/repo), got %v", rc.addedRemote)
	}

	// 7. Project settings save
	st.openProjectModal("proj-1")
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("save project: %v", err)
	}
	if len(rc.savedProjects) != 1 {
		t.Fatalf("expected SaveProjectSettings call")
	}
	st.closeModal(true)

	// 8. Question multi-step flow (Next -> Submit)
	rc.snap.State.QuestionInbox = []desktopstate.QuestionRequest{
		{
			RequestID: "q-multi", SessionID: "sess-1", AgentID: controller.ProtonmanAgentID,
			Questions: []desktopstate.QuestionItemState{
				{Question: "Q1?", Options: []string{"Alpha", "Beta"}, Recommended: "Alpha"},
				{Question: "Q2?", Options: []string{"Gamma", "Delta"}},
			},
		},
	}
	st.syncNow()
	tt.Frame()
	if err := tt.Click("Alpha"); err != nil {
		t.Fatalf("click Q1 option: %v", err)
	}
	if !tt.HasText("Q2?") || !tt.HasText("Submit") {
		t.Fatalf("expected step 2 with Submit button, texts=%q", tt.Texts())
	}
	if err := tt.Click("Gamma"); err != nil {
		t.Fatalf("click Q2 option: %v", err)
	}
	if len(rc.resolvedQuestions) != 1 || rc.resolvedQuestions[0].Status != "answered" || len(rc.resolvedQuestions[0].Answers) != 2 {
		t.Fatalf("unexpected resolved question: %+v", rc.resolvedQuestions)
	}

	// 9. Settings tabs: General (5 themes), Auth, Providers (Save & Activate), MCP (scoped error + Reconnect), Permissions (Add rule + Save), About
	st.openSettings("general")
	tt.Frame()
	for _, label := range []string{"System theme", "Latte theme", "Frappe theme", "Macchiato theme", "Mocha theme"} {
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %s: %v", label, err)
		}
	}
	st.openSettings("auth")
	tt.Frame()
	_ = tt.Click("Refresh")
	_ = tt.Click("Sign in")
	_ = tt.Click("Sign out")
	if rc.authRefreshed != 2 || len(rc.authMethods) != 1 || rc.loggedOut != 1 {
		t.Fatalf("auth callbacks unexpected: refresh=%d (want 1 auto + 1 manual) methods=%v logout=%d", rc.authRefreshed, rc.authMethods, rc.loggedOut)
	}
	st.openSettings("providers")
	st.settingsDetailKind = "provider"
	st.settingsDetailID = "protonman"
	tt.Frame()
	if err := tt.Click("Save & Activate"); err != nil {
		t.Fatalf("click Save & Activate: %v", err)
	}
	if len(rc.savedProviders) != 1 || !rc.savedProviders[0].Activate {
		t.Fatalf("expected SaveProvider with Activate=true, got %+v", rc.savedProviders)
	}
	st.openSettings("mcp")
	st.settingsDetailKind = "mcp"
	st.settingsDetailID = "github"
	tt.Frame()
	if err := tt.Click("Reconnect ACP"); err != nil {
		t.Fatalf("click Reconnect ACP: %v", err)
	}
	if rc.reconnectedMCP != 1 {
		t.Fatalf("expected ReconnectMCP call")
	}
	st.openSettings("permissions")
	st.permSubTab = "rules"
	tt.Frame()
	if err := tt.Click("Save permissions"); err != nil {
		t.Fatalf("click Save permissions: %v", err)
	}
	if len(rc.savedPerms) != 1 || len(rc.savedPerms[0].Rules) != 1 {
		t.Fatalf("expected saved permission rule, got %+v", rc.savedPerms)
	}
	st.openSettings("about")
	tt.Frame()
	if err := tt.Click("Automatically download updates"); err != nil {
		t.Fatalf("toggle auto download: %v", err)
	}
	if rc.updatePrefsCalls == 0 {
		t.Fatalf("expected SetUpdatePreferences call")
	}
}

func TestBundledGhosttyVTLoadsAndRendersThai(t *testing.T) {
	libPath := os.Getenv("MYGO_GHOSTTY_VT")
	if libPath == "" {
		t.Skip("MYGO_GHOSTTY_VT not set")
	}
	if err := terminal.Load(); err != nil {
		t.Fatalf("terminal.Load(%q): %v", libPath, err)
	}
	fc := newFakeController(t.TempDir())
	h := newTerminalHost(nil, fc)
	defer h.closeAll()
	term, errMsg := h.getOrCreate("t-live", mochaTokens)
	if errMsg != "" || term == nil {
		t.Fatalf("getOrCreate failed: %q", errMsg)
	}
	h.mu.Lock()
	entry := h.sessions["t-live"]
	h.mu.Unlock()
	if entry == nil || entry.conn == nil {
		t.Fatalf("expected managed conn for t-live")
	}
	entry.conn.push([]byte("\x1b[32mOK\x1b[0m สวัสดี Protonman\r\n"))
	time.Sleep(120 * time.Millisecond)
	txt := term.Text()
	if !strings.Contains(txt, "OK") || !strings.Contains(txt, "Protonman") {
		t.Fatalf("unexpected Ghostty screen text: %q", txt)
	}
	h.clear("t-live")
	h.sync(model.ViewModel{Terminals: []model.TerminalView{{ID: "t-live"}}}, latteTokens)
	h.closeID("t-live")
}

func TestProjectSettingsModalFlows(t *testing.T) {
	primaryDir := t.TempDir()
	roDir := t.TempDir()
	extraDir := t.TempDir()

	base := newFakeController(primaryDir)
	base.snap.State.Projects = []desktopstate.ProjectState{
		{
			ID:             "ws-multi",
			WorkspaceKey:   "ws-multi",
			Name:           "proton-multi",
			DefaultAgentID: controller.ProtonmanAgentID,
			Folders: []desktopstate.ProjectFolder{
				{Path: primaryDir, Label: "Core", Primary: true, Access: userstores.FolderAccessReadWrite, Available: true},
				{Path: roDir, Label: "Docs", Primary: false, Access: userstores.FolderAccessReadOnly, Available: true},
			},
			AgentIDs: []string{controller.ProtonmanAgentID},
		},
	}
	rc := &recordingController{fakeController: base}

	st := newAppStore(rc, "mocha", nil)
	st.pickFolders = func() ([]string, error) { return nil, nil }
	tt := ui.NewTester(func(c *ui.Context) { renderShell(c, st) }, 1200, 720)
	st.openProjectModal("ws-multi")
	tt.Frame()

	// 1. Existing read_only access and custom labels are preserved on Save.
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("save initial: %v", err)
	}
	if len(rc.savedProjects) != 1 {
		t.Fatalf("expected 1 save, got %d", len(rc.savedProjects))
	}
	saved := rc.savedProjects[0]
	if len(saved.Folders) != 2 {
		t.Fatalf("expected 2 folders, got %+v", saved.Folders)
	}
	if saved.Folders[0].Label != "Core" || !saved.Folders[0].Primary || saved.Folders[0].Access != userstores.FolderAccessReadWrite {
		t.Fatalf("unexpected primary folder: %+v", saved.Folders[0])
	}
	if saved.Folders[1].Label != "Docs" || saved.Folders[1].Primary || saved.Folders[1].Access != userstores.FolderAccessReadOnly {
		t.Fatalf("read_only folder was not preserved: %+v", saved.Folders[1])
	}

	// 2. Reject pending un-added path on Save instead of silently dropping it.
	st.projNewFolderPath = extraDir
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("save with pending folder: %v", err)
	}
	if len(rc.savedProjects) != 1 || st.modalError == "" {
		t.Fatalf("expected Save to block on pending path, saves=%d err=%q", len(rc.savedProjects), st.modalError)
	}

	// 3. Add folder, then promote it to primary and save.
	if err := tt.Click("Add"); err != nil {
		t.Fatalf("click Add: %v", err)
	}
	if len(st.projFolders) != 3 {
		t.Fatalf("expected 3 folders after Add, got %d", len(st.projFolders))
	}
	st.projFolders[2].Primary = true
	st.projFolders[0].Primary = false
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("save after Add: %v", err)
	}
	if len(rc.savedProjects) != 2 || !rc.savedProjects[1].Folders[2].Primary {
		t.Fatalf("expected promoted third folder primary, got %+v", rc.savedProjects)
	}

	// 4. Inline remove confirmation prevents accidental one-click delete.
	if err := tt.Click("Remove project"); err != nil {
		t.Fatalf("click Remove project: %v", err)
	}
	if len(rc.removedProjects) != 0 || st.confirmRemoveProj != "ws-multi" {
		t.Fatalf("expected confirmation state, removed=%v confirm=%q", rc.removedProjects, st.confirmRemoveProj)
	}
	tt.Frame()
	if err := tt.Click("Keep"); err != nil {
		t.Fatalf("click Keep: %v", err)
	}
	if st.confirmRemoveProj != "" || len(rc.removedProjects) != 0 {
		t.Fatalf("expected Keep to cancel removal")
	}
	tt.Frame()
	if err := tt.Click("Remove project"); err != nil {
		t.Fatalf("click Remove project 2: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Confirm remove"); err != nil {
		t.Fatalf("click Confirm remove: %v", err)
	}
	if len(rc.removedProjects) != 1 || rc.removedProjects[0] != "ws-multi" {
		t.Fatalf("expected RemoveProject(ws-multi), got %v", rc.removedProjects)
	}
}

func TestSettingsInlineDeleteConfirmations(t *testing.T) {
	base := newFakeController(t.TempDir())
	base.snap.State.Integrations = []desktopstate.MCPIntegrationState{
		{Name: "github", Command: "npx", Args: []string{"-y", "gh"}},
	}
	base.snap.Providers = []desktopstate.ProviderState{
		{ID: "protonman", Name: "Protonman", Protocol: "openai", BaseURL: "https://api.example.com/v1", DefaultModel: "coding", IsActive: true},
	}
	base.snap.CLIAgents = []controller.CLIAgentSnapshot{
		{ID: "claude", DisplayName: "Claude Code", Kind: "adapter", Installed: true, Enabled: true, State: "ready"},
	}
	rc := &recordingController{fakeController: base}
	st := newAppStore(rc, "mocha", nil)
	tt := ui.NewTester(func(c *ui.Context) { renderShell(c, st) }, 1200, 720)

	// MCP delete requires inline confirmation.
	st.openSettings("mcp")
	st.settingsDetailKind = "mcp"
	st.settingsDetailID = "github"
	tt.Frame()
	if err := tt.Click("Delete"); err != nil {
		t.Fatalf("click MCP Delete: %v", err)
	}
	if len(rc.removedMCP) != 0 || st.confirmDeleteMCP != "github" {
		t.Fatalf("expected MCP confirm state, removed=%v confirm=%q", rc.removedMCP, st.confirmDeleteMCP)
	}
	tt.Frame()
	if err := tt.Click("Keep"); err != nil {
		t.Fatalf("click MCP Keep: %v", err)
	}
	if st.confirmDeleteMCP != "" || len(rc.removedMCP) != 0 {
		t.Fatalf("expected MCP Keep to cancel")
	}
	tt.Frame()
	if err := tt.Click("Delete"); err != nil {
		t.Fatalf("click MCP Delete 2: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Confirm delete"); err != nil {
		t.Fatalf("click MCP Confirm delete: %v", err)
	}
	if len(rc.removedMCP) != 1 || rc.removedMCP[0] != "github" {
		t.Fatalf("expected RemoveMCPIntegration(github), got %v", rc.removedMCP)
	}

	// Provider delete requires inline confirmation.
	st.openSettings("providers")
	st.settingsDetailKind = "provider"
	st.settingsDetailID = "protonman"
	tt.Frame()
	if err := tt.Click("Delete provider"); err != nil {
		t.Fatalf("click Delete provider: %v", err)
	}
	if st.confirmDeleteProvider != "Protonman" {
		t.Fatalf("expected confirmDeleteProvider=Protonman, got %q", st.confirmDeleteProvider)
	}
	tt.Frame()
	if err := tt.Click("Keep"); err != nil {
		t.Fatalf("click provider Keep: %v", err)
	}
	if st.confirmDeleteProvider != "" {
		t.Fatalf("expected provider Keep to clear confirm")
	}

	// Custom agent delete requires inline confirmation.
	st.openSettings("agents")
	st.agentsSubTab = "runtimes"
	st.settingsDetailKind = "agent"
	st.settingsDetailID = "claude"
	tt.Frame()
	if err := tt.Click("Reset to defaults"); err != nil {
		t.Fatalf("click Reset to defaults: %v", err)
	}
	if st.confirmDeleteAgent != "claude" {
		t.Fatalf("expected confirmDeleteAgent=claude, got %q", st.confirmDeleteAgent)
	}
	tt.Frame()
	if err := tt.Click("Keep"); err != nil {
		t.Fatalf("click agent Keep: %v", err)
	}
	if st.confirmDeleteAgent != "" {
		t.Fatalf("expected agent Keep to clear confirm")
	}
}
