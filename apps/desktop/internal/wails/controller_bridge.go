//go:build desktop_wails

package wailsdesktop

import (
	"sync"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshconnection"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

const (
	defaultTimelinePageSize = 60
	maxTimelinePageSize     = 150 // hard DOM window cap (memory-first P0)
	defaultVisibleSessions  = 6   // matches sidebar-remote-ref.html
	defaultHomeRecentCap    = 4   // keeps initial Home above-the-fold at 1200x720 (avoids extra scroll layer)
	maxVisibleSessionsCap   = 60  // never dump 1,000+ rows into WebKit DOM
	maxSearchResults        = 50
	refreshCoalesceDelay    = 120 * time.Millisecond
)

// runtimeController abstracts the shared desktop controller so HTTP handler
// tests can run fast without spawning a real ACP subprocess.
type runtimeController interface {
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
	// Phase 4: Auth, Providers, MCP, Permissions, Project Settings, SSH & Remote Picker.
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
	// Multi-agent CLI ACP support.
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
	// Desktop OTA updates.
	CheckForUpdates()
	DownloadUpdate()
	CancelUpdateDownload()
	SkipUpdateVersion(version string)
	ApplyUpdate(confirmStop bool) error
	DismissUpdateNotice()
	SetUpdatePreferences(autoCheck, autoDownload bool, channel string) error
}

type refreshCoalescer struct {
	mu      sync.Mutex
	delay   time.Duration
	emit    func()
	timer   *time.Timer
	stopped bool
}

func newRefreshCoalescer(delay time.Duration, emit func()) *refreshCoalescer {
	return &refreshCoalescer{delay: delay, emit: emit}
}

func (r *refreshCoalescer) Notify() {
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

func (r *refreshCoalescer) Stop() {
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
