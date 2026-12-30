//go:build desktop_mygo

package mygoui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshconnection"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

type fakeController struct {
	mu sync.Mutex

	snap                controller.Snapshot
	themes              []string
	sentPrompts         []controller.ExpandedPrompt
	resolvedPermissions []string
	resolvedQuestions   []desktopstate.QuestionResponse
	toggledSkills       []string
	renamed             []string
	savedProviders      []controller.ProvidersSaveParams
	savedAgents         []preferences.ACPAgentConfig
	deletedAgents       []string
	savedMCP            []string
	savedProfiles       []controller.ProfileSettingsSnapshot
	reconnectedMCP      int
	startedTerminals    int
	writtenTermData     []byte
	resizedTermCols     int
	resizedTermRows     int
	updatePrefsCalls    int
}

func newFakeController(wsDir string) *fakeController {
	now := time.Now()
	return &fakeController{
		snap: controller.Snapshot{
			Connection: controller.ConnectionConnected,
			Theme:      "mocha",
			State: desktopstate.State{
				ActiveAgentID:   controller.ProtonmanAgentID,
				ActiveSessionID: "sess-1",
				ActiveProjectID: "proj-1",
				Projects: []desktopstate.ProjectState{
					{
						ID:           "proj-1",
						WorkspaceKey: "ws-1",
						Name:         "proton",
						Folders: []desktopstate.ProjectFolder{
							{Path: wsDir, Primary: true, Access: "read_write", Available: true},
						},
					},
				},
				Sessions: []desktopstate.SessionState{
					{
						ID:             "sess-1",
						AgentID:        controller.ProtonmanAgentID,
						ProjectID:      "proj-1",
						Title:          "Port to MyGo",
						Workspace:      wsDir,
						LastActivityAt: now,
						Skills: []desktopstate.SkillState{
							{Name: "golang-pro", Description: "Go expert", Active: true},
						},
						Context: desktopstate.SessionContextState{
							Goal: "Complete native UI port",
							Todo: desktopstate.TodoState{
								Items: []desktopstate.TodoItemState{
									{ID: "t1", Text: "Build shell", Status: "completed"},
									{ID: "t2", Text: "Verify tests", Status: "in_progress"},
								},
							},
							Memory: desktopstate.MemoryState{
								Workspace: []desktopstate.MemoryEntryState{
									{ID: "m1", Key: "stack", Value: "MyGo pure Go"},
								},
							},
						},
						Timeline: []desktopstate.TimelineItem{
							{Kind: desktopstate.TimelineUser, ID: "u-1", Text: "Hello Protonman"},
							{Kind: desktopstate.TimelineAssistant, ID: "a-1", Text: "Here is a **plan**:\n\n```diff\n--- a/main.go\n+++ b/main.go\n@@ -1,2 +1,2 @@\n-old\n+new\n```"},
						},
					},
				},
			},
			ProfileSettingsLoaded: true,
			ProfileSettings: controller.ProfileSettingsSnapshot{
				SubagentsEnabled: true,
				ReasoningEffort:  "auto",
				Subagents: []controller.SubagentProfileSnapshot{
					{Profile: "strength", ShortLabel: "STR", Description: "Implementation", Mutating: true, DefaultReasoning: "medium", ReasoningEffort: "medium"},
					{Profile: "agility", ShortLabel: "AGI", Description: "Exploration", DefaultReasoning: "medium", ReasoningEffort: "low"},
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
	f.snap.State.ActiveAgentID = agentID
	f.snap.State.ActiveSessionID = sessionID
	f.mu.Unlock()
}
func (f *fakeController) SelectProject(projectID string) {
	f.mu.Lock()
	f.snap.State.ActiveProjectID = projectID
	f.mu.Unlock()
}
func (f *fakeController) NewSession()                         {}
func (f *fakeController) NewSessionInProject(string, string)  {}
func (f *fakeController) NewSessionInWorktree(string, string) {}
func (f *fakeController) SetTheme(theme string) {
	f.mu.Lock()
	f.themes = append(f.themes, theme)
	f.snap.Theme = theme
	f.mu.Unlock()
}
func (f *fakeController) SetFilterMode(mode string) {
	f.mu.Lock()
	f.snap.FilterMode = mode
	f.mu.Unlock()
}
func (f *fakeController) SetExpandedProjects(ids []string) {
	f.mu.Lock()
	f.snap.ExpandedProjects = ids
	f.mu.Unlock()
}
func (f *fakeController) TogglePinSession(string, ...string)   {}
func (f *fakeController) DeleteSessionAsync(string, ...string) {}
func (f *fakeController) RenameSession(_, title string, _ ...string) {
	f.mu.Lock()
	f.renamed = append(f.renamed, title)
	f.mu.Unlock()
}
func (f *fakeController) RefreshSessionsAsync() {}
func (f *fakeController) SendExpandedPrompt(p controller.ExpandedPrompt) string {
	f.mu.Lock()
	f.sentPrompts = append(f.sentPrompts, p)
	f.mu.Unlock()
	return ""
}
func (f *fakeController) CancelPrompt()                   {}
func (f *fakeController) SetRuntimeModel(string, string)  {}
func (f *fakeController) SetRuntimeReasoning(string)      {}
func (f *fakeController) SetRuntimePermissionMode(string) {}
func (f *fakeController) ToggleSkill(_, name string) {
	f.mu.Lock()
	f.toggledSkills = append(f.toggledSkills, name)
	f.mu.Unlock()
}
func (f *fakeController) ResolvePermission(reqID, optID string) {
	f.mu.Lock()
	f.resolvedPermissions = append(f.resolvedPermissions, reqID+":"+optID)
	f.snap.State.PermissionInbox = nil
	f.mu.Unlock()
}
func (f *fakeController) ResolveQuestion(_ string, resp desktopstate.QuestionResponse) {
	f.mu.Lock()
	f.resolvedQuestions = append(f.resolvedQuestions, resp)
	f.snap.State.QuestionInbox = nil
	f.mu.Unlock()
}
func (f *fakeController) StartTerminal() {
	f.mu.Lock()
	f.startedTerminals++
	f.mu.Unlock()
}
func (f *fakeController) WriteTerminal(_ string, data []byte) {
	f.mu.Lock()
	f.writtenTermData = append(f.writtenTermData, data...)
	f.mu.Unlock()
}
func (f *fakeController) ResizeTerminal(_ string, cols, rows int) {
	f.mu.Lock()
	f.resizedTermCols = cols
	f.resizedTermRows = rows
	f.mu.Unlock()
}
func (f *fakeController) KillTerminal(string)    {}
func (f *fakeController) ClearTerminal(string)   {}
func (f *fakeController) CloseTerminal(string)   {}
func (f *fakeController) RefreshAuthStatus()     {}
func (f *fakeController) Authenticate(string)    {}
func (f *fakeController) Logout()                {}
func (f *fakeController) RefreshProvidersAsync() {}
func (f *fakeController) SaveProvider(params controller.ProvidersSaveParams, onDone func(error)) {
	f.mu.Lock()
	f.savedProviders = append(f.savedProviders, params)
	f.mu.Unlock()
	if onDone != nil {
		onDone(nil)
	}
}
func (f *fakeController) DeleteProvider(_ string, onDone func(error)) {
	if onDone != nil {
		onDone(nil)
	}
}
func (f *fakeController) SaveMCPIntegration(name, cmd, argsJSON, envJSON string) {
	f.mu.Lock()
	f.savedMCP = append(f.savedMCP, name+"|"+cmd+"|"+argsJSON+"|"+envJSON)
	f.mu.Unlock()
}
func (f *fakeController) RemoveMCPIntegration(string) {}
func (f *fakeController) ReconnectMCP()               { f.mu.Lock(); f.reconnectedMCP++; f.mu.Unlock() }
func (f *fakeController) RefreshPermissionSettingsAsync() {
}
func (f *fakeController) SavePermissionSettingsAsync(_ controller.PermissionSettingsSnapshot, onDone func(error)) {
	if onDone != nil {
		onDone(nil)
	}
}
func (f *fakeController) RefreshProfileSettingsAsync() {}
func (f *fakeController) SaveProfileSettingsAsync(s controller.ProfileSettingsSnapshot, onDone func(error)) {
	f.mu.Lock()
	f.savedProfiles = append(f.savedProfiles, s)
	f.mu.Unlock()
	if onDone != nil {
		onDone(nil)
	}
}
func (f *fakeController) SetAgentDefaultModel(string, string)                           {}
func (f *fakeController) SetAgentProfileModel(string, string)                           {}
func (f *fakeController) RefreshAgentModelsAsync(string)                                {}
func (f *fakeController) RefreshAllProfileModelsAsync()                                 {}
func (f *fakeController) SaveProjectSettings(userstores.ProjectWorkspaceSettings) error { return nil }
func (f *fakeController) RemoveProject(string) error                                    { return nil }
func (f *fakeController) RefreshProjectAvailability()                                   {}
func (f *fakeController) SaveSSHConnection(p sshconnection.Profile) (sshconnection.Profile, error) {
	return p, nil
}
func (f *fakeController) DeleteSSHConnection(string) error { return nil }
func (f *fakeController) TestSSHConnection(string, string, string) error {
	return nil
}
func (f *fakeController) ConnectSSH(string, string, string) error { return nil }
func (f *fakeController) DisconnectSSH(string) error              { return nil }
func (f *fakeController) OpenSSHRemoteSession(string) error       { return nil }
func (f *fakeController) ListSSHConfigHosts() []sshconnection.ConfigHostEntry {
	return nil
}
func (f *fakeController) ListRemoteDirectories(string, string) (controller.RemoteDirList, error) {
	return controller.RemoteDirList{}, nil
}
func (f *fakeController) AddRemoteProject(string, string, string) error { return nil }
func (f *fakeController) SetSelectedAgent(string)                       {}
func (f *fakeController) SetAgentEnabled(string, bool) error            { return nil }
func (f *fakeController) ConnectAgent(string) error                     { return nil }
func (f *fakeController) DisconnectAgent(string) error                  { return nil }
func (f *fakeController) SaveAgentConfig(cfg preferences.ACPAgentConfig) error {
	f.mu.Lock()
	f.savedAgents = append(f.savedAgents, cfg)
	f.mu.Unlock()
	return nil
}
func (f *fakeController) ResetOrDeleteAgent(id string) error {
	f.mu.Lock()
	f.deletedAgents = append(f.deletedAgents, id)
	f.mu.Unlock()
	return nil
}
func (f *fakeController) RecheckAgents()                         {}
func (f *fakeController) AuthenticateAgent(string, string, bool) {}
func (f *fakeController) LogoutAgent(string)                     {}
func (f *fakeController) RefreshAgentAuthStatus(string)          {}
func (f *fakeController) DismissAgentAuthPrompt(string)          {}
func (f *fakeController) NewSessionForAgent(string)              {}
func (f *fakeController) CheckForUpdates()                       {}
func (f *fakeController) DownloadUpdate()                        {}
func (f *fakeController) CancelUpdateDownload()                  {}
func (f *fakeController) SkipUpdateVersion(string)               {}
func (f *fakeController) ApplyUpdate(bool) error                 { return nil }
func (f *fakeController) DismissUpdateNotice()                   {}
func (f *fakeController) SetUpdatePreferences(bool, bool, string) error {
	f.mu.Lock()
	f.updatePrefsCalls++
	f.mu.Unlock()
	return nil
}

func makeTestPNG(t *testing.T, name string) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: 203, G: 166, B: 247, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestShellNavigationThemeAndInspector(t *testing.T) {
	ws := t.TempDir()
	fc := newFakeController(ws)
	st := newAppStore(fc, "mocha", nil)
	st.syncNow()

	tt := ui.NewTester(func(c *ui.Context) { renderShell(c, st) }, 1200, 720)

	if !tt.HasText("Port to MyGo") {
		t.Fatalf("expected recent session on Home, got texts: %q", tt.Texts())
	}

	// Open session view
	if err := tt.Click("Port to MyGo"); err != nil {
		t.Fatalf("click session: %v", err)
	}
	if !tt.HasText("Hello Protonman") {
		t.Fatalf("expected user message in timeline, got: %q", tt.Texts())
	}

	// Toggle right bar via Cmd+I
	tt.Key(ui.Cmd, ui.KeyI)
	if !st.rightBarOpen {
		t.Fatal("expected Cmd+I to open right bar")
	}
	if !tt.HasText("Complete native UI port") || !tt.HasText("stack") || !tt.HasText("MyGo pure Go") {
		t.Fatalf("expected Goal and structured Memory in right bar overview, got: %q", tt.Texts())
	}

	// Open Settings and switch theme to Latte
	if err := tt.Click("Settings"); err != nil {
		t.Fatalf("click settings: %v", err)
	}
	if err := tt.Click("Latte theme"); err != nil {
		t.Fatalf("click latte theme: %v", err)
	}
	if st.themeName != "latte" {
		t.Fatalf("expected theme latte, got %q", st.themeName)
	}
	fc.mu.Lock()
	gotThemes := append([]string(nil), fc.themes...)
	fc.mu.Unlock()
	if len(gotThemes) == 0 || gotThemes[len(gotThemes)-1] != "latte" {
		t.Fatalf("expected controller SetTheme(latte), got %v", gotThemes)
	}
}

func TestTimelineStreamingDiffAndRequests(t *testing.T) {
	ws := t.TempDir()
	fc := newFakeController(ws)
	fc.snap.State.PermissionInbox = []desktopstate.PermissionRequest{
		{
			RequestID: "perm-1",
			AgentID:   controller.ProtonmanAgentID,
			Title:     "Run go test",
			Command:   "go test ./...",
			Options: []desktopstate.PermissionOption{
				{ID: "allow-once", Name: "Allow once", Kind: "allow_once"},
				{ID: "deny", Name: "Deny", Kind: "reject_once"},
			},
		},
	}
	fc.snap.State.QuestionInbox = []desktopstate.QuestionRequest{
		{
			RequestID: "q-1",
			SessionID: "sess-1",
			Questions: []desktopstate.QuestionItemState{
				{
					Question: "Which theme?",
					Options:  []string{"Mocha", "Latte"},
				},
			},
		},
	}
	st := newAppStore(fc, "mocha", nil)
	st.activeView = "session"
	st.syncNow()

	tt := ui.NewTester(func(c *ui.Context) { renderShell(c, st) }, 1200, 720)
	if !tt.HasText("Run go test") || !tt.HasText("Which theme?") {
		t.Fatalf("expected permission and question cards, got: %q", tt.Texts())
	}

	// Approve permission
	if err := tt.Click("Allow once"); err != nil {
		t.Fatalf("click Allow once: %v", err)
	}
	fc.mu.Lock()
	perms := append([]string(nil), fc.resolvedPermissions...)
	fc.mu.Unlock()
	if len(perms) != 1 || perms[0] != "perm-1:allow-once" {
		t.Fatalf("unexpected resolved permissions: %v", perms)
	}

	// Answer question
	if err := tt.Click("Latte"); err != nil {
		t.Fatalf("click question option: %v", err)
	}
	fc.mu.Lock()
	qs := append([]desktopstate.QuestionResponse(nil), fc.resolvedQuestions...)
	fc.mu.Unlock()
	if len(qs) != 1 || qs[0].Status != "answered" || qs[0].Answer != "Latte" {
		t.Fatalf("unexpected resolved questions: %+v", qs)
	}
}

func TestComposerAttachmentsAndMentionSafety(t *testing.T) {
	ws := t.TempDir()
	fc := newFakeController(ws)
	st := newAppStore(fc, "mocha", nil)
	st.activeView = "session"
	st.syncNow()

	// Reject unsupported file extensions
	badFile := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(badFile, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	st.addDraftAttachmentPaths([]string{badFile})
	if !strings.Contains(st.composerError, "Unsupported file") {
		t.Fatalf("expected unsupported error, got %q", st.composerError)
	}

	// Attach 9 valid PNGs -> capped at maxDraftAttachments (8)
	var paths []string
	for i := 0; i < 9; i++ {
		paths = append(paths, makeTestPNG(t, "img-"+string(rune('a'+i))+".png"))
	}
	st.addDraftAttachmentPaths(paths)
	if got := len(st.vm.DraftAttachments); got != maxDraftAttachments {
		t.Fatalf("expected %d draft attachments, got %d", maxDraftAttachments, got)
	}

	// Mention suggestions must never offer "universal"
	st.suggestMode = "@"
	st.suggestQuery = ""
	items := currentSuggestions(st)
	for _, it := range items {
		if strings.EqualFold(strings.TrimPrefix(strings.TrimSpace(it.InsertValue), "@"), "universal") {
			t.Fatalf("universal must never be offered as a subagent mention: %+v", it)
		}
	}

	// Send prompt with attachments
	st.composerText = "Review these screenshots"
	st.sendPrompt()
	fc.mu.Lock()
	sent := append([]controller.ExpandedPrompt(nil), fc.sentPrompts...)
	fc.mu.Unlock()
	if len(sent) != 1 || sent[0].DisplayText != "Review these screenshots" || len(sent[0].Attachments) != maxDraftAttachments {
		t.Fatalf("unexpected sent prompt: %+v", sent)
	}
}

func TestSettingsDirtyGuardAndNarrowDrillIn(t *testing.T) {
	ws := t.TempDir()
	fc := newFakeController(ws)
	st := newAppStore(fc, "mocha", nil)
	st.syncNow()

	// Narrow viewport (<820dp) triggers drill-in mode on Providers tab
	tt := ui.NewTester(func(c *ui.Context) { renderShell(c, st) }, 760, 640)
	st.openSettings("providers")
	tt.Frame()
	if err := tt.Click("New"); err != nil {
		t.Fatalf("click New provider: %v (texts=%q)", err, tt.Texts())
	}
	if !tt.HasText("← Back to providers") {
		t.Fatalf("expected narrow drill-in back button, got: %q", tt.Texts())
	}

	// Dirty state blocks tab switch with Stay / Discard bar
	st.settingsDirty = true
	st.switchSettingsTab("about")
	if !st.settingsDirtyBar || st.settingsTab != "providers" {
		t.Fatalf("expected dirty guard bar to block switch, bar=%v tab=%s", st.settingsDirtyBar, st.settingsTab)
	}
	st.discardSettingsAndContinue()
	if st.settingsTab != "about" || st.settingsDirty {
		t.Fatalf("expected discard to navigate to about, tab=%s dirty=%v", st.settingsTab, st.settingsDirty)
	}

	// Save MCP server converts lines to JSON arrays
	st.openSettings("mcp")
	st.settingsDetailKind = "mcp-new"
	args := splitNonEmptyLines("--stdio\n\n  --port=3000 ")
	if len(args) != 2 || args[0] != "--stdio" || args[1] != "--port=3000" {
		t.Fatalf("unexpected parsed args: %v", args)
	}
}

func TestTermConnConcurrentQueue(t *testing.T) {
	fc := newFakeController(t.TempDir())
	c := newTermConn("term-1", fc, []byte("boot:"))
	var wg sync.WaitGroup
	wg.Add(2)
	var received bytes.Buffer
	go func() {
		defer wg.Done()
		buf := make([]byte, 64)
		for {
			n, err := c.Read(buf)
			if n > 0 {
				received.Write(buf[:n])
			}
			if err == io.EOF {
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			c.push([]byte("chunk"))
		}
		_ = c.Resize(120, 40)
		_, _ = c.Write([]byte("ls\n"))
		_ = c.Close()
	}()
	wg.Wait()

	if !strings.HasPrefix(received.String(), "boot:") {
		t.Fatalf("expected initial history prefix, got len=%d", received.Len())
	}
	fc.mu.Lock()
	defer fc.mu.Unlock()
	if fc.resizedTermCols != 120 || fc.resizedTermRows != 40 || string(fc.writtenTermData) != "ls\n" {
		t.Fatalf("unexpected term callbacks: cols=%d rows=%d data=%q", fc.resizedTermCols, fc.resizedTermRows, string(fc.writtenTermData))
	}
}

func TestSettingsCustomAgentCRUD(t *testing.T) {
	ws := t.TempDir()
	fc := newFakeController(ws)
	st := newAppStore(fc, "mocha", nil)
	st.syncNow()

	tt := ui.NewTester(func(c *ui.Context) { renderShell(c, st) }, 1024, 720)
	st.openSettings("agents")
	tt.Frame()
	if err := tt.Click("New agent"); err != nil {
		t.Fatalf("click New agent: %v", err)
	}
	if !tt.HasText("New custom ACP agent") {
		t.Fatalf("expected custom agent editor, got: %q", tt.Texts())
	}
	info, ok := tt.AccessByRole(ui.RoleTextField, "Agent ID")
	if !ok {
		t.Fatalf("Agent ID text field not found in accessibility tree")
	}
	tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	tt.Type("custom-acp")
	if err := tt.Click("Agent display name"); err != nil {
		t.Fatalf("focus display name: %v", err)
	}
	tt.Type("Custom ACP")
	if err := tt.Click("Agent command"); err != nil {
		t.Fatalf("focus command: %v", err)
	}
	tt.Type("/usr/local/bin/custom-acp")
	if err := tt.Click("Save agent"); err != nil {
		t.Fatalf("click Save agent: %v", err)
	}
	fc.mu.Lock()
	agents := append([]preferences.ACPAgentConfig(nil), fc.savedAgents...)
	fc.mu.Unlock()
	if len(agents) != 1 || agents[0].ID != "custom-acp" || agents[0].Command != "/usr/local/bin/custom-acp" || !agents[0].Custom {
		t.Fatalf("unexpected saved agents: %+v", agents)
	}
}

func TestTimelineToolGroupPlanCompactionAndDiffSummary(t *testing.T) {
	ws := t.TempDir()
	fc := newFakeController(ws)
	fc.snap.State.Sessions[0].Timeline = []desktopstate.TimelineItem{
		{Kind: desktopstate.TimelineUser, ID: "u-1", Text: "Apply patch"},
		{
			Kind:   desktopstate.TimelineTool,
			ID:     "tool-1",
			Title:  "edit apps/desktop/internal/mygoui/shell.go",
			Status: "completed",
			Text:   "--- a/shell.go\n+++ b/shell.go\n@@ -1,2 +1,3 @@\n-old\n+new\n+more\n",
		},
		{
			Kind:   desktopstate.TimelineStatus,
			ID:     "plan-1",
			Title:  "Execution Plan",
			Status: "plan",
			Text:   "- [x] Inspect\n- [ ] Fix\n",
		},
		{
			Kind:   desktopstate.TimelineStatus,
			ID:     "compaction-1",
			Title:  "Context compaction",
			Status: "info",
			Text:   "Compacted 12 earlier turns.",
		},
	}
	st := newAppStore(fc, "mocha", nil)
	st.activeView = "session"
	st.rightBarOpen = true
	st.syncNow()

	tt := ui.NewTester(func(c *ui.Context) { renderShell(c, st) }, 1200, 720)
	tt.Frame()
	if !tt.HasText("apps/desktop/internal/mygoui/shell.go") && !tt.HasText("shell.go") {
		t.Fatalf("expected tool-group card for shell.go to render in timeline, texts=%q", tt.Texts())
	}
	if !tt.HasText("Edited") || !tt.HasText("shell.go") || !tt.HasText("+2") || !tt.HasText("-1") {
		t.Fatalf("expected clean basename and colored diff stats in rightbar recent tools, texts=%q", tt.Texts())
	}
	if !tt.HasText("Inspect") || !tt.HasText("Compacted 12 earlier turns.") {
		t.Fatalf("expected plan and compaction entries to render, texts=%q", tt.Texts())
	}
}

func TestP0AndParityRegressionGuards(t *testing.T) {
	// 1. rotateImage really rotates dimensions 90/270 degrees
	rect := image.NewRGBA(image.Rect(0, 0, 32, 16))
	rect.Set(0, 0, color.RGBA{R: 255, A: 255})
	rot90 := rotateImage(rect, 90)
	if rot90.Bounds().Dx() != 16 || rot90.Bounds().Dy() != 32 {
		t.Fatalf("rotateImage(90) bounds = %v, want 16x32", rot90.Bounds())
	}

	// 2. Coalesced tool-group must NOT report hidden items; Plan shows X/Y done; Permission shows risk; Question shows Next
	ws := t.TempDir()
	fc := newFakeController(ws)
	fc.snap.State.Sessions[0].Timeline = []desktopstate.TimelineItem{
		{Kind: desktopstate.TimelineTool, ID: "t1", Title: "read a.go", Status: "completed", Text: "package a"},
		{Kind: desktopstate.TimelineTool, ID: "t2", Title: "edit b.go", Status: "completed", Text: "--- a/b.go\n+++ b/b.go\n@@ -1 +1 @@\n-x\n+y\n"},
		{Kind: desktopstate.TimelineStatus, ID: "p1", Title: "Plan", Status: "plan", Text: "- [x] Inspect\n- [ ] Fix\n"},
	}
	fc.snap.State.PermissionInbox = []desktopstate.PermissionRequest{
		{
			RequestID: "perm-1", AgentID: controller.ProtonmanAgentID,
			Title: "Run command", ToolName: "bash", Risk: "medium",
			Command: "go test ./...", RawJSON: `{"command":"go test ./..."}`,
			Options: []desktopstate.PermissionOption{{ID: "ok", Name: "Allow once", Kind: "allow_once"}},
		},
	}
	fc.snap.State.QuestionInbox = []desktopstate.QuestionRequest{
		{
			RequestID: "q-1", SessionID: "sess-1", AgentID: controller.ProtonmanAgentID,
			Questions: []desktopstate.QuestionItemState{
				{Question: "Step 1?", Options: []string{"A", "B"}, Recommended: "A"},
				{Question: "Step 2?", Options: []string{"C", "D"}},
			},
		},
	}
	fc.snap.ExpandedProjects = []string{"proj-1"}
	fc.snap.ExpandedProjectsSet = true

	st := newAppStore(fc, "mocha", nil)
	st.activeView = "session"
	st.rightBarOpen = true
	st.syncNow()

	tt := ui.NewTester(func(c *ui.Context) { renderShell(c, st) }, 1200, 720)
	tt.Frame()
	if tt.HasText("Load earlier") {
		t.Fatalf("unexpected false Load earlier banner after tool-group coalescing")
	}
	if !tt.HasText("1/2 done") {
		t.Fatalf("expected structured plan progress badge '1/2 done', texts=%q", tt.Texts())
	}
	if !tt.HasText("medium") || !tt.HasText("Show raw parameters (JSON)") {
		t.Fatalf("expected permission risk pill and raw JSON toggle, texts=%q", tt.Texts())
	}
	if !tt.HasText("Next") || !tt.HasText("Question 1 of 2") {
		t.Fatalf("expected Next button and segmented question label, texts=%q", tt.Texts())
	}

	// 3. Built-in / suggest renders even when AvailableCommands is empty
	st.suggestMode = "/"
	st.suggestQuery = ""
	st.suggestOpen = true
	tt.Frame()
	if !tt.HasText("/skills") {
		t.Fatalf("expected built-in /skills suggestion popover, texts=%q", tt.Texts())
	}

	// 4. Remote picker exposes Up/Parent navigation
	st.modal = "remote-picker"
	st.modalOpen = true
	st.remotePicker = &model.RemotePickerView{
		AgentID: "ssh-1", Path: "/home/u/repo", Parent: "/home/u",
		Entries: []model.RemoteDirItemView{{Name: "src", Path: "/home/u/repo/src"}},
	}
	tt.Frame()
	if !tt.HasText("↑ Up") || !tt.HasText("..") {
		t.Fatalf("expected parent navigation in remote picker, texts=%q", tt.Texts())
	}

	// 5. Settings providers sticky dock offers Save & Activate; Permissions Rules supports Add/Remove
	st.openSettings("providers")
	st.settingsDetailKind = "provider-new"
	tt.Frame()
	if !tt.HasText("Save & Activate") {
		t.Fatalf("expected Save & Activate button in providers dock, texts=%q", tt.Texts())
	}
	st.openSettings("permissions")
	st.permSubTab = "rules"
	tt.Frame()
	if err := tt.Click("Rule tool"); err != nil {
		t.Fatalf("focus rule tool: %v", err)
	}
	tt.Type("bash")
	if err := tt.Click("Add"); err != nil {
		t.Fatalf("click Add rule: %v", err)
	}
	if len(st.permRulesDraft) != 1 || st.permRulesDraft[0].Tool != "bash" {
		t.Fatalf("expected added bash rule in draft, got %+v", st.permRulesDraft)
	}
}

func TestKeyboardShortcutsAndFocusSafety(t *testing.T) {
	ws := t.TempDir()
	fc := newFakeController(ws)
	st := newAppStore(fc, "mocha", nil)
	st.activeView = "session"
	st.syncNow()

	tt := ui.NewTester(func(c *ui.Context) { renderShell(c, st) }, 1200, 720)
	tt.Frame()

	// 1. Composer: Shift+Enter inserts newline, Enter sends and clears, Cmd+V pastes text.
	comp, ok := tt.AccessByRole(ui.RoleTextField, "Message composer")
	if !ok {
		t.Fatal("composer not found in accessibility tree")
	}
	tt.ClickAt(comp.Bounds.X+comp.Bounds.W/2, comp.Bounds.Y+comp.Bounds.H/2)
	tt.Type("line1")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("line2")
	tt.Frame()
	if !strings.Contains(st.composerText, "line1\nline2") {
		t.Fatalf("expected Shift+Enter newline, got %q", st.composerText)
	}
	if len(fc.sentPrompts) != 0 {
		t.Fatalf("Shift+Enter must not send prompt, got %+v", fc.sentPrompts)
	}
	tt.SetClipboard(" pasted")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if !strings.Contains(st.composerText, "pasted") {
		t.Fatalf("expected Cmd+V plain text paste to work, got %q", st.composerText)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(fc.sentPrompts) != 1 || !strings.Contains(fc.sentPrompts[0].DisplayText, "line1\nline2 pasted") {
		t.Fatalf("expected Enter to send prompt, got %+v", fc.sentPrompts)
	}
	if st.composerText != "" {
		t.Fatalf("expected composer cleared after send, got %q", st.composerText)
	}

	// 2. Composer suggest: Down/Up navigates without sending, Enter accepts, Esc closes suggest.
	tt.Type("/")
	tt.Frame()
	if !st.suggestOpen {
		t.Fatal("expected slash suggest popover open")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if st.suggestIndex != 1 {
		t.Fatalf("expected suggestIndex=1 after Down, got %d", st.suggestIndex)
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if st.suggestIndex != 0 {
		t.Fatalf("expected suggestIndex=0 after Up, got %d", st.suggestIndex)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if st.suggestOpen {
		t.Fatal("expected Esc to close suggest popover")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	st.composerText = ""

	// 3. Cmd+K toggles & focuses search, respects terminalFocused, Cmd+F opens & focuses, Cmd+B toggles sidebar.
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if !st.searchOpen {
		t.Fatal("expected Cmd+K to open search")
	}
	if !tt.Focused("Search conversations") {
		t.Fatal("expected Cmd+K to focus search input")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if st.searchOpen {
		t.Fatal("expected second Cmd+K to close search")
	}
	savedHost := st.termHost
	st.termHost = nil
	st.rightBarOpen = true
	st.rightBarTab = "terminal"
	st.terminalFocused = true
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if st.searchOpen {
		t.Fatal("Cmd+K must yield to focused terminal")
	}
	st.termHost = savedHost
	st.rightBarOpen = false
	st.rightBarTab = "overview"
	st.terminalFocused = false
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if !st.searchOpen || !tt.Focused("Search conversations") {
		t.Fatalf("expected Cmd+F to open and focus search, open=%v focused=%v", st.searchOpen, tt.Focused("Search conversations"))
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if st.searchOpen {
		t.Fatal("expected Esc to close search")
	}
	tt.Key(ui.Cmd, ui.KeyB)
	tt.Frame()
	if st.sidebarExpanded {
		t.Fatal("expected Cmd+B to collapse sidebar")
	}

	// 4. F2 expands sidebar + project and starts rename; ignored while modal open.
	tt.Key(0, ui.KeyF2)
	tt.Frame()
	if !st.sidebarExpanded || st.renamingSessionID != "sess-1" {
		t.Fatalf("expected F2 to expand sidebar and start rename, expanded=%v id=%q", st.sidebarExpanded, st.renamingSessionID)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if st.renamingSessionID != "" {
		t.Fatalf("expected Esc to cancel rename, got %q", st.renamingSessionID)
	}
	st.openSettings("general")
	tt.Frame()
	tt.Key(0, ui.KeyF2)
	tt.Frame()
	if st.renamingSessionID != "" {
		t.Fatal("F2 must not trigger while modal is open")
	}

	// 5. Permission + Question shortcuts are blocked behind modals, and Esc only resolves the top card.
	fc.snap.State.PermissionInbox = []desktopstate.PermissionRequest{
		{
			RequestID: "perm-k1", AgentID: controller.ProtonmanAgentID, Title: "Run cmd",
			Options: []desktopstate.PermissionOption{
				{ID: "allow-once", Name: "Allow once", Kind: "allow_once"},
				{ID: "deny", Name: "Deny", Kind: "reject_once"},
			},
		},
	}
	fc.snap.State.QuestionInbox = []desktopstate.QuestionRequest{
		{
			RequestID: "q-k1", SessionID: "sess-1", AgentID: controller.ProtonmanAgentID,
			Questions: []desktopstate.QuestionItemState{
				{Question: "Pick?", Options: []string{"One", "Two"}, Recommended: "Two"},
			},
		},
	}
	st.syncNow()
	tt.Frame()
	// Esc closes modal first, does NOT touch permission or question.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if st.modalOpen {
		t.Fatal("expected Esc to close settings modal")
	}
	if len(fc.resolvedPermissions) != 0 || len(fc.resolvedQuestions) != 0 {
		t.Fatalf("modal Esc must not resolve cards: perms=%v qs=%v", fc.resolvedPermissions, fc.resolvedQuestions)
	}
	// Next Esc denies ONLY Permission card (not Question card).
	tt.ClickAt(600, 120) // move focus off any text field
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if len(fc.resolvedPermissions) != 1 || fc.resolvedPermissions[0] != "perm-k1:deny" {
		t.Fatalf("expected Esc to deny permission card only, got %v", fc.resolvedPermissions)
	}
	if len(fc.resolvedQuestions) != 0 {
		t.Fatalf("Esc must NOT double-fire onto question card, got %+v", fc.resolvedQuestions)
	}
	// Now Question card is top; Enter picks recommended option ("Two").
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(fc.resolvedQuestions) != 1 || fc.resolvedQuestions[0].Answer != "Two" {
		t.Fatalf("expected Enter to pick recommended option 'Two', got %+v", fc.resolvedQuestions)
	}
}

func TestAnimationFixes(t *testing.T) {
	fc := newFakeController(t.TempDir())
	st := newAppStore(fc, "mocha", nil)
	tt := ui.NewTester(func(c *ui.Context) { renderShell(c, st) }, 1200, 720)
	st.syncNow()
	st.rightBarOpen = true
	tt.Frame()
	tt.Advance(350 * time.Millisecond)
	tt.Frame()

	// 1. Rightbar DraggablePanel stays visible while sliding out on Cmd+I, then clears after settle.
	if !st.rightBarWasVisible {
		t.Fatal("expected rightBarWasVisible=true when open")
	}
	tt.Key(ui.Cmd, ui.KeyI)
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if !st.rightBarWasVisible {
		t.Fatal("expected rightBar to stay visible mid-slide at 100ms")
	}
	if st.terminalFocused {
		t.Fatal("expected terminalFocused=false while closing rightbar")
	}
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	if st.rightBarWasVisible {
		t.Fatal("expected rightBarWasVisible=false after slide animation completes")
	}

	countRole := func(ttr *ui.Tester, role ui.Role) int {
		n := 0
		for _, info := range ttr.AccessAll() {
			if info.Role == role {
				n++
			}
		}
		return n
	}

	// 2. Completed step inside a streaming tool-group must NOT show a spinning loader.
	stDone := newAppStore(fc, "mocha", nil)
	ttDone := ui.NewTester(func(c *ui.Context) {
		stDone.bindFrame(c)
		renderToolStepCard(c, stDone, mochaTokens, "step-done", model.ToolStepView{
			Title:  "Read theme.go",
			Status: "completed",
		}, true)
	}, 600, 200)
	ttDone.Frame()
	if got := countRole(ttDone, ui.RoleStatus); got != 0 {
		t.Fatalf("completed step in streaming group must not spin, got %d status nodes", got)
	}
	ttRun := ui.NewTester(func(c *ui.Context) {
		stDone.bindFrame(c)
		renderToolStepCard(c, stDone, mochaTokens, "step-run", model.ToolStepView{
			Title:  "Run tests",
			Status: "running",
		}, true)
	}, 600, 200)
	ttRun.Frame()
	if got := countRole(ttRun, ui.RoleStatus); got != 1 {
		t.Fatalf("running step must spin once, got %d status nodes", got)
	}

	// 3. Downloading update at 0% still renders active progress bar.
	stUp := newAppStore(fc, "mocha", nil)
	stUp.vm.Updates = model.UpdatesView{
		HasAvailable:     true,
		State:            "downloading",
		AvailableVersion: "v0.0.15",
		ProgressPercent:  0,
	}
	ttUp := ui.NewTester(func(c *ui.Context) {
		stUp.bindFrame(c)
		renderSettingsAbout(c, stUp, mochaTokens)
	}, 800, 500)
	ttUp.Frame()
	if got := countRole(ttUp, ui.RoleProgress); got != 1 {
		t.Fatalf("expected active progress bar at 0%% downloading, got %d", got)
	}
}

func TestTitleBarAndRightBarAuditFixes(t *testing.T) {
	dir := t.TempDir()
	fc := newFakeController(dir)
	sess := &fc.snap.State.Sessions[0]
	sess.Title = "Very long session title that must truncate cleanly with ellipsis"
	sess.WorktreeBranch = "feat/very-long-worktree-branch-name"
	fc.snap.Terminals = []terminalservice.TerminalSnapshot{
		{ID: "t1", SessionID: sess.ID, Title: "zsh", Running: true},
	}

	st := newAppStore(fc, "mocha", nil)
	st.selectSession(sess.AgentID, sess.ID)
	st.sidebarExpanded = false
	st.rightBarOpen = true
	st.rightBarWidth = defaultRightBarWidth
	tt := ui.NewTester(func(c *ui.Context) { renderShell(c, st) }, 760, 600)
	tt.SetTitleBar(ui.TitleBar{Height: 52, Left: 78})
	st.syncNow()
	tt.Frame()
	tt.Advance(350 * time.Millisecond)
	tt.Frame()

	// At 760px with sidebar collapsed, maxAllowed = 340 (< 360), so Expand panel must be disabled and not shrink further.
	if st.rightBarWidth != 340 {
		t.Fatalf("expected rightBarWidth clamped to 340, got %.1f", st.rightBarWidth)
	}
	if info, ok := tt.AccessByRole(ui.RoleButton, "Expand panel"); !ok || !info.Disabled {
		t.Fatalf("expected disabled Expand panel button when constrained at 760px, ok=%v rbW=%.1f sbExp=%v info=%+v", ok, st.rightBarWidth, st.sidebarExpanded, info)
	}

	// Terminal count matches across header tab and Overview button for 1 terminal.
	if !tt.HasText("Terminal (1)") || !tt.HasText("Term (1)") {
		t.Fatalf("expected consistent Terminal (1) and Term (1) labels, texts=%q", tt.Texts())
	}

	// Clicking Overview Term (1) button switches to terminal tab AND sets termFocusPending.
	savedHost := st.termHost
	st.termHost = nil
	st.termFocusPending = false
	if err := tt.Click("Term (1)"); err != nil {
		t.Fatalf("click Term (1): %v", err)
	}
	if st.rightBarTab != "terminal" || !st.termFocusPending {
		t.Fatalf("expected tab=terminal and termFocusPending=true, tab=%q focus=%v", st.rightBarTab, st.termFocusPending)
	}
	st.termHost = savedHost

	// Memory entries cached on appStore during syncNow (no controller snapshot call in render).
	if len(st.wsMemory) != 1 || st.wsMemory[0].k != "stack" {
		t.Fatalf("expected projected workspace memory on appStore, got %+v", st.wsMemory)
	}

	// Unauthenticated status pill exposes button role for accessibility.
	fc.snap.AuthState = "unauthenticated"
	st.activeView = "home"
	st.syncNow()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "Sign in"); !ok {
		t.Fatalf("expected clickable Sign in status pill to have RoleButton")
	}
}

func TestIconAuditFixes(t *testing.T) {
	// 1. i-diff resolves to its dedicated Diff SVG rather than falling back to Info.
	if iconSVG("i-diff") == iconSVG("i-info") {
		t.Fatal("expected i-diff to map to lucide.Diff(), not default lucide.Info()")
	}
	diffImg := iconSVG("i-diff").Image(24, 24, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	infoImg := iconSVG("i-info").Image(24, 24, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	samePixels := true
	for y := 0; y < 24 && samePixels; y++ {
		for x := 0; x < 24; x++ {
			if diffImg.RGBAAt(x, y) != infoImg.RGBAAt(x, y) {
				samePixels = false
				break
			}
		}
	}
	if samePixels {
		t.Fatal("expected i-diff and i-info to render distinct glyphs")
	}

	// 2. Topbar hides duplicate right-pane toggle while rightbar is open and restores it when closed.
	dir := t.TempDir()
	fc := newFakeController(dir)
	st := newAppStore(fc, "mocha", nil)
	st.rightBarOpen = true
	tt := ui.NewTester(func(c *ui.Context) { renderShell(c, st) }, 1200, 720)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "Toggle workspace pane"); ok {
		t.Fatal("expected topbar Toggle workspace pane button hidden while rightbar is open")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Close workspace pane"); !ok {
		t.Fatal("expected Close workspace pane button visible while rightbar is open")
	}
	st.rightBarOpen = false
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "Toggle workspace pane"); !ok {
		t.Fatal("expected topbar Toggle workspace pane button visible when rightbar is closed")
	}

	// 3. Question card toggle flips label & chevron when collapsed.
	fc.snap.State.QuestionInbox = []desktopstate.QuestionRequest{
		{
			RequestID: "q-icon",
			SessionID: "sess-1",
			AgentID:   controller.ProtonmanAgentID,
			Questions: []desktopstate.QuestionItemState{
				{Question: "Collapse me?", Options: []string{"Yes", "No"}},
			},
		},
	}
	st.selectSession(controller.ProtonmanAgentID, "sess-1")
	st.syncNow()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "Collapse question"); !ok {
		t.Fatal("expected Collapse question button when expanded")
	}
	if err := tt.Click("Collapse question"); err != nil {
		t.Fatalf("click Collapse question: %v", err)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Expand question"); !ok {
		t.Fatal("expected Expand question button after collapsing")
	}
}
