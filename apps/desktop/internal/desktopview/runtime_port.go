//go:build desktop_mygo

package desktopview

import (
	"strings"
	"sync"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshconnection"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

const (
	DefaultTimelinePageSize = 60
	MaxTimelinePageSize     = 150
	DefaultVisibleSessions  = 6
	DefaultHomeRecentCap    = 4
	MaxVisibleSessionsCap   = 60
	MaxSearchResults        = 50
	RefreshCoalesceDelay    = 120 * time.Millisecond

	MaxDiffDisplayLines     = 200
	MaxToolOutputLines      = 250
	MaxToolOutputBytes      = 16 << 10
	MaxThinkingDisplayLines = 400
	MaxThinkingDisplayBytes = 32 << 10
	MaxTerminalDisplayLines = 200
)

// RuntimeController abstracts the shared desktop controller so UI adapters and
// headless tests can run without spawning a real ACP subprocess.
type RuntimeController interface {
	Snapshot() controller.Snapshot
	SelectSessionForAgent(agentID, sessionID string)
	SelectProject(projectID string)
	NewSession()
	NewSessionInProject(projectID, agentID string)
	NewSessionInWorktree(projectID, agentID string)
	SetTheme(theme string)
	SetFilterMode(mode string)
	SetExpandedProjects(ids []string)
	TogglePinSession(sessionID string, agentIDs ...string)
	DeleteSessionAsync(sessionID string, agentIDs ...string)
	RenameSession(sessionID, newTitle string, agentIDs ...string)
	RefreshSessionsAsync()
	SendExpandedPrompt(prompt controller.ExpandedPrompt) string
	CancelPrompt()
	SetRuntimeModel(provider, model string)
	SetRuntimeReasoning(value string)
	SetRuntimePermissionMode(value string)
	ToggleSkill(sessionID string, skillName string)
	ResolvePermission(requestID, optionID string)
	ResolveQuestion(requestID string, response desktopstate.QuestionResponse)
	StartTerminal()
	WriteTerminal(id string, data []byte)
	ResizeTerminal(id string, cols, rows int)
	KillTerminal(id string)
	ClearTerminal(id string)
	CloseTerminal(id string)
	RefreshAuthStatus()
	Authenticate(methodID string)
	Logout()
	RefreshProvidersAsync()
	SaveProvider(params controller.ProvidersSaveParams, onDone func(err error))
	DeleteProvider(providerName string, onDone func(err error))
	SaveMCPIntegration(name, command, argsJSON, envJSON string)
	RemoveMCPIntegration(name string)
	ReconnectMCP()
	RefreshPermissionSettingsAsync()
	SavePermissionSettingsAsync(settings controller.PermissionSettingsSnapshot, onDone func(error))
	RefreshProfileSettingsAsync()
	SaveProfileSettingsAsync(settings controller.ProfileSettingsSnapshot, onDone func(error))
	SetAgentDefaultModel(agentID, model string)
	SetAgentProfileModel(profile, model string)
	RefreshAgentModelsAsync(agentID string)
	RefreshAllProfileModelsAsync()
	SaveProjectSettings(settings userstores.ProjectWorkspaceSettings) error
	RemoveProject(workspaceKey string) error
	RefreshProjectAvailability()
	SaveSSHConnection(profile sshconnection.Profile) (sshconnection.Profile, error)
	DeleteSSHConnection(id string) error
	TestSSHConnection(id, password, passphrase string) error
	ConnectSSH(id, password, passphrase string) error
	DisconnectSSH(id string) error
	OpenSSHRemoteSession(id string) error
	ListSSHConfigHosts() []sshconnection.ConfigHostEntry
	ListRemoteDirectories(agentID, remotePath string) (controller.RemoteDirList, error)
	AddRemoteProject(agentID, remotePath, name string) error
	SetSelectedAgent(agentID string)
	SetAgentEnabled(agentID string, enabled bool) error
	ConnectAgent(agentID string) error
	DisconnectAgent(agentID string) error
	SaveAgentConfig(cfg preferences.ACPAgentConfig) error
	ResetOrDeleteAgent(agentID string) error
	RecheckAgents()
	AuthenticateAgent(agentID, methodID string, remember bool)
	LogoutAgent(agentID string)
	RefreshAgentAuthStatus(agentID string)
	DismissAgentAuthPrompt(agentID string)
	NewSessionForAgent(agentID string)
	CheckForUpdates()
	DownloadUpdate()
	CancelUpdateDownload()
	SkipUpdateVersion(version string)
	ApplyUpdate(confirmStop bool) error
	DismissUpdateNotice()
	SetUpdatePreferences(autoCheck, autoDownload bool, channel string) error
}

// RenderHooks supplies optional HTML renderers used only by webview UI adapters
// (e.g. Wails + Templ). Native UI adapters (e.g. MyGo) leave these nil.
type RenderHooks struct {
	AssistantHTML func(prose string) string
	DiffHTML      func(diffText string) string
	TerminalHTML  func(screen terminalservice.TerminalScreen, maxLines int) string
}

// ViewState is the framework-neutral UI state passed into BuildViewModel.
type ViewState struct {
	Theme                   string
	View                    string
	HostID                  string
	ExpandedProjID          string
	ExpandedProjIDs         map[string]bool
	ExpandedInit            bool
	ProjectCollapsed        bool
	SidebarCollapsed        bool
	ProjectsCollapsed       bool
	PinnedCollapsed         bool
	RightBarOpen            bool
	RightBarTab             string
	RightBarExpanded        bool
	TermMenuOpen            bool
	ActiveTerminalID        string
	NativeTermEnabled       bool
	ComposerMenu            string
	SwitcherOpen            bool
	SessionMenuID           string
	SessionMenuScope        string
	ConfirmDeleteID         string
	RenamingSessionID       string
	RenamingSessionScope    string
	FilterMode              string
	AgentFilter             string
	FilterOpen              bool
	SearchOpen              bool
	ShowAllSessions         bool
	ShowAllProjIDs          map[string]bool
	Query                   string
	TimelineLimit           int
	Modal                   string
	SettingsTab             string
	SettingsDetailKind      string
	SettingsDetailID        string
	SettingsPreset          string
	AuthAgentID             string
	PermSubTab              string
	AgentsSubTab            string
	ModalProjectID          string
	ConfirmRemoveProjectKey string
	ModalNotice             string
	ModalError              string
	ConfirmUpdateBusy       bool
	UpdateBusySessions      int
	UpdateBusyTerminals     int
	RemotePicker            *model.RemotePickerView
	SSHConfigHosts          []model.SSHConfigHostView
	ImageID                 string
	ImageZoom               int
	ImageRotate             int
	QuestionSteps           map[string]int
	DraftAttachments        []desktopstate.AttachmentState
	DraftError              string
}

func NormalizeFilterMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "pinned", "running":
		return strings.ToLower(strings.TrimSpace(mode))
	default:
		return "all"
	}
}

func NormalizeSettingsTab(tab string) string {
	switch strings.ToLower(strings.TrimSpace(tab)) {
	case "general", "agents", "profiles", "auth", "providers", "mcp", "permissions", "remote", "about":
		return strings.ToLower(strings.TrimSpace(tab))
	default:
		return "general"
	}
}

func NormalizePermSubTab(sub string) string {
	switch strings.ToLower(strings.TrimSpace(sub)) {
	case "rules", "safety":
		return strings.ToLower(strings.TrimSpace(sub))
	default:
		return "policy"
	}
}

func NormalizeAgentsSubTab(sub string) string {
	if strings.ToLower(strings.TrimSpace(sub)) == "profiles" {
		return "profiles"
	}
	return "runtimes"
}

func NormalizeTheme(theme string) string {
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case "system", "mocha", "latte", "frappe", "macchiato":
		return strings.ToLower(strings.TrimSpace(theme))
	default:
		return "mocha"
	}
}

func NormalizeRightBarTab(tab string) string {
	switch strings.ToLower(strings.TrimSpace(tab)) {
	case "terminal":
		return "terminal"
	default:
		return "overview"
	}
}

// RefreshCoalescer coalesces bursts of controller state notifications onto a
// single delayed callback.
type RefreshCoalescer struct {
	mu      sync.Mutex
	delay   time.Duration
	emit    func()
	timer   *time.Timer
	stopped bool
}

func NewRefreshCoalescer(delay time.Duration, emit func()) *RefreshCoalescer {
	return &RefreshCoalescer{delay: delay, emit: emit}
}

func (r *RefreshCoalescer) Notify() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped || r.emit == nil || r.timer != nil {
		return
	}
	r.timer = time.AfterFunc(r.delay, func() {
		r.mu.Lock()
		r.timer = nil
		stopped := r.stopped
		emit := r.emit
		r.mu.Unlock()
		if !stopped && emit != nil {
			emit()
		}
	})
}

func (r *RefreshCoalescer) Stop() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopped = true
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
}
