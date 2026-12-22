//go:build desktop_wails

package controller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/phongsathornpt/protonman/internal/adapter/out/acpclient"
	"github.com/phongsathornpt/protonman/internal/app"
	"github.com/phongsathornpt/protonman/internal/base/buildinfo"
	"github.com/phongsathornpt/protonman/internal/base/failure"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

const (
	ProtonmanAgentID        = "protonman"
	reconnectInitialDelay   = time.Second
	reconnectMaxDelay       = 8 * time.Second
	reconnectRequestTimeout = 15 * time.Second
	newSessionTimeout       = 30 * time.Second
)

type ConnectionPhase string

const (
	ConnectionConnecting   ConnectionPhase = "connecting"
	ConnectionConnected    ConnectionPhase = "connected"
	ConnectionReconnecting ConnectionPhase = "reconnecting"
)

type acpSession struct {
	ID                    string   `json:"sessionId"`
	AgentID               string   `json:"agentId"`
	Title                 string   `json:"title"`
	UpdatedAt             string   `json:"updatedAt"`
	Cwd                   string   `json:"cwd"`
	WorkspaceKey          string   `json:"workspaceKey"`
	WorkspaceName         string   `json:"workspaceName"`
	AdditionalDirectories []string `json:"additionalDirectories"`
}

type Snapshot struct {
	State                         desktopstate.State
	Connection                    ConnectionPhase
	Status                        string
	CreatingSession               bool
	SessionsLoading               bool
	SessionsError                 string
	HistoryState                  HistoryState
	RuntimeUpdating               bool
	MCPUpdating                   bool
	MCPReconnecting               bool
	MCPError                      string
	AuthState                     string
	AuthAccounts                  []ACPAuthAccount
	AuthMethods                   []ACPAuthMethod
	AuthStatusSupported           bool
	LogoutSupported               bool
	AuthBusy                      bool
	AuthProgress                  string
	AuthError                     string
	Revision                      uint64
	PinnedSessions                []string
	CustomTitles                  map[string]string
	FilterMode                    string
	Theme                         string
	AgentDefaultModels            map[string]string
	AgentAvailableModels          map[string][]string
	Providers                     []desktopstate.ProviderState
	ActiveProvider                string
	ActiveModel                   string
	ProviderModels                map[string][]string
	ProviderModelsLoading         map[string]bool
	ProviderUpdating              bool
	ProviderError                 string
	RightBarStates                map[string]app.DesktopRightBarState
	ProjectSettingsError          string
	PermissionSettings            PermissionSettingsSnapshot
	PermissionSettingsLoaded      bool
	PermissionSettingsSaving      bool
	PermissionSettingsUnsupported bool
	PermissionSettingsError       string
	SSHConnections                []SSHConnectionSnapshot
	Terminals                     []app.TerminalSnapshot
	TerminalActiveID              string
	TerminalError                 string
}

type SnapshotCache struct {
	valid    bool
	revision uint64
	// timelineRevision is the controller's timeline-only revision counter at
	// cache time. The cache may be path-copied forward iff every revision
	// bump since then was timeline-only (delta equality), which is what lets
	// tool/subagent bursts between stream flushes reuse the cache instead of
	// forcing a full ClonePresentationState.
	timelineRevision uint64
	value            Snapshot
}

// presentationTimelineCache retains the detached active-session timeline slice
// last handed to a snapshot. Revisions that do not touch the timeline reuse it
// instead of copying the full transcript slice on every snapshot rebuild.
type presentationTimelineCache struct {
	valid    bool
	ref      desktopstate.SessionRef
	timeline []desktopstate.TimelineItem
}

type controller struct {
	ctx      context.Context
	cancel   context.CancelFunc
	onChange func()

	sessionLocks agentSessionLockRegistry
	mu           sync.RWMutex
	state        desktopstate.State
	profile      ACPAgentProfile
	client       *acpclient.Client
	features     acpAgentFeatures
	connection   ConnectionPhase
	// Multi-client registry: the local CLI agent plus one ACP client per
	// active SSH remote connection, keyed by agent identity.
	agentClients     map[string]*acpclient.Client
	clientAgents     map[*acpclient.Client]string
	agentFeatures    map[string]acpAgentFeatures
	agentConnections map[string]string
	status           string

	preferences                   *app.DesktopPreferences
	projectSettings               app.ProjectSettings
	projectSettingsValues         map[string]app.ProjectWorkspaceSettings
	projectSettingsError          string
	projectSettingsSaveMu         sync.Mutex
	permissionSettings            PermissionSettingsSnapshot
	permissionSettingsLoaded      bool
	permissionSettingsSaving      bool
	permissionSettingsUnsupported bool
	permissionSettingsError       string
	sshConnections                *app.SSHConnections
	rightBarStates                map[string]app.DesktopRightBarState
	userTerminals                 *app.Terminals
	terminalActive                map[string]string
	terminalError                 string
	pinnedSessions                []string
	customTitles                  map[string]string
	agentDefaultModels            map[string]string
	agentAvailableModels          map[string][]string
	activeProvider                string
	activeModel                   string
	providerModelsCache           map[string][]string
	providerModelsLoading         map[string]bool
	providerUpdating              bool
	providerError                 string
	filterMode                    string
	theme                         string

	histories               map[string]HistoryState
	historyLoads            map[string]*sessionHistoryLoad
	historyStaging          map[string][]desktopstate.Event
	historyStagingBytes     map[string]int
	historyStagingTruncated map[string]bool
	timelineBytes           map[string]int
	messageStreams          map[messageStreamKey]string
	messageStreamBuffers    map[messageStreamKey]*messageStreamBuffer
	messageSequence         map[string]uint64
	permissionWait          map[string]chan string
	questionWait            map[string]chan desktopstate.QuestionResponse
	compactionSummaries     map[string]compactionSummaryState
	servicesMu              sync.Mutex
	terminals               map[string]*desktopTerminal
	terminalSeq             atomic.Uint64
	contextRefresh          *sessionRefreshTracker
	memoryRefresh           *sessionRefreshTracker
	runtimeRefresh          *sessionRefreshTracker
	skillsRefresh           *sessionRefreshTracker
	runtimeMutation         string

	mcpIntegrations app.MCPIntegrations
	mcpMutation     bool
	mcpReconnect    bool
	mcpError        string

	authState            string
	authAccounts         []ACPAuthAccount
	authBusy             bool
	authProgress         string
	authError            string
	terminalAuthLauncher terminalAuthLauncherFunc
	pendingElicitations  map[string]pendingElicitation

	creatingSession bool
	sessionsLoaded  bool
	sessionsLoading bool
	sessionsError   string
	revision        uint64
	// timelineRevision counts only revision bumps whose mutations are confined
	// to a single session's Timeline/Subagents/HistoryTruncated (stream
	// flushes and session-update timeline events). See SnapshotCache.
	timelineRevision uint64
	// timelineRevCounter mints unique TimelineItem Rev values (see
	// TimelineItem.Rev). Unique-per-mutation counters (not per-item +1) keep
	// history reloads collision-free against render caches.
	timelineRevCounter   uint64
	snapshotCache        SnapshotCache
	presentationTimeline presentationTimelineCache
	// lastFreeOSMemoryNano debounces forced heap returns (startup settle and
	// session-switch evictions): live heap is small (~53MB) but arena pages
	// touched by startup transients otherwise stay resident for minutes.
	lastFreeOSMemoryNano atomic.Int64

	// lifecycleMu guards admission of background work. It is deliberately
	// separate from mu so spawning never contends with (or re-enters) the state
	// lock that callers may already hold.
	lifecycleMu sync.Mutex
	closed      bool
	bgTasks     sync.WaitGroup
}

func New(parent context.Context, onChange func(), integrations app.MCPIntegrations, preferences *app.DesktopPreferences, terminalServices ...*app.Terminals) *controller {
	ctx, cancel := context.WithCancel(parent)
	profile := DefaultACPAgentProfile()
	instance := &controller{
		ctx:                     ctx,
		cancel:                  cancel,
		onChange:                onChange,
		profile:                 CloneACPAgentProfile(profile),
		connection:              ConnectionConnecting,
		status:                  "Starting Protonman…",
		histories:               make(map[string]HistoryState),
		historyLoads:            make(map[string]*sessionHistoryLoad),
		historyStaging:          make(map[string][]desktopstate.Event),
		historyStagingBytes:     make(map[string]int),
		historyStagingTruncated: make(map[string]bool),
		timelineBytes:           make(map[string]int),
		messageStreams:          make(map[messageStreamKey]string),
		messageStreamBuffers:    make(map[messageStreamKey]*messageStreamBuffer),
		messageSequence:         make(map[string]uint64),
		permissionWait:          make(map[string]chan string),
		contextRefresh:          newSessionRefreshTracker(contextRefreshInterval),
		memoryRefresh:           newSessionRefreshTracker(memoryRefreshInterval),
		runtimeRefresh:          newSessionRefreshTracker(runtimeRefreshInterval),
		skillsRefresh:           newSessionRefreshTracker(skillsRefreshInterval),
		mcpIntegrations:         integrations,
		preferences:             preferences,
		permissionSettings:      defaultPermissionSettingsSnapshot(),
		agentClients:            make(map[string]*acpclient.Client),
		clientAgents:            make(map[*acpclient.Client]string),
		agentFeatures:           make(map[string]acpAgentFeatures),
		agentConnections:        make(map[string]string),
		rightBarStates:          make(map[string]app.DesktopRightBarState),
		terminalActive:          make(map[string]string),
		pinnedSessions:          make([]string, 0),
		customTitles:            make(map[string]string),
		agentDefaultModels:      make(map[string]string),
		agentAvailableModels:    make(map[string][]string),
		providerModelsCache:     make(map[string][]string),
		providerModelsLoading:   make(map[string]bool),
		filterMode:              "all",
		sessionsLoading:         true,
		theme:                   "system",
	}
	if len(terminalServices) > 0 && terminalServices[0] != nil {
		instance.userTerminals = terminalServices[0]
		instance.userTerminals.SetOnChange(instance.handleTerminalChange)
	}
	if integrations.Available() {
		instance.loadMCPIntegrations()
	}
	if preferences != nil && preferences.Available() {
		instance.loadPreferences()
	}
	instance.spawn(func() { instance.run() })
	// Return startup-transient heap pages (session list parse, first
	// snapshot clones) once the initial load settles instead of letting the
	// scavenger dribble them back over minutes.
	instance.spawn(func() {
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		select {
		case <-instance.ctx.Done():
		case <-timer.C:
			instance.freeOSMemory()
		}
	})
	return instance
}

// claimFreeOSMemory reports whether the caller won the debounce slot for a
// forced heap return (at most one per 5s).
func (c *controller) claimFreeOSMemory() bool {
	now := time.Now().UnixNano()
	for {
		last := c.lastFreeOSMemoryNano.Load()
		if last != 0 && now-last < int64(5*time.Second) {
			return false
		}
		if c.lastFreeOSMemoryNano.CompareAndSwap(last, now) {
			return true
		}
	}
}

func (c *controller) freeOSMemory() {
	if c.claimFreeOSMemory() {
		debug.FreeOSMemory()
	}
}

func (c *controller) context() context.Context {
	if c != nil && c.ctx != nil {
		return c.ctx
	}
	return context.Background()
}

func (c *controller) spawn(fn func()) {
	_ = c.trySpawn(fn)
}

func (c *controller) trySpawn(fn func()) bool {
	if c == nil {
		return false
	}
	c.lifecycleMu.Lock()
	if c.closed {
		c.lifecycleMu.Unlock()
		return false
	}
	c.bgTasks.Add(1)
	c.lifecycleMu.Unlock()

	go func() {
		defer c.bgTasks.Done()
		defer func() {
			if r := recover(); r != nil {
				log.Printf("desktop controller: background task panic: %v\n%s", r, debug.Stack())
			}
		}()
		fn()
	}()
	return true
}

func (c *controller) persistPreference(fn func(ctx context.Context) error) {
	if c == nil || c.preferences == nil {
		return
	}
	c.spawn(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := fn(ctx); err != nil && !errors.Is(err, context.Canceled) {
			c.mu.Lock()
			c.status = "Saving preferences failed · " + compactError(err)
			c.revision++
			c.mu.Unlock()
			c.notify()
		}
	})
}

func (c *controller) loadPreferences() {
	state, err := c.preferences.Load(c.context())
	if err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pinnedSessions = slices.Clone(state.PinnedSessions)
	c.customTitles = cloneCustomTitles(state.CustomTitles)
	if len(state.AgentDefaultModels) > 0 {
		c.agentDefaultModels = make(map[string]string, len(state.AgentDefaultModels))
		for k, v := range state.AgentDefaultModels {
			c.agentDefaultModels[k] = v
		}
	}
	if len(state.AgentAvailableModels) > 0 {
		c.agentAvailableModels = make(map[string][]string, len(state.AgentAvailableModels))
		for k, v := range state.AgentAvailableModels {
			c.agentAvailableModels[k] = slices.Clone(v)
		}
	}
	if state.FilterMode != "" {
		c.filterMode = state.FilterMode
	}
	if state.Theme != "" {
		c.theme = state.Theme
	}
	if len(state.RightBar) > 0 {
		if c.rightBarStates == nil {
			c.rightBarStates = make(map[string]app.DesktopRightBarState, len(state.RightBar))
		}
		for key, value := range state.RightBar {
			c.rightBarStates[key] = app.NormalizeDesktopRightBarState(value)
		}
	}
	c.revision++
}

func (c *controller) SetTheme(theme string) {
	c.mu.Lock()
	c.theme = theme
	c.revision++
	c.mu.Unlock()
	c.notify()

	if c.preferences != nil {
		c.persistPreference(func(ctx context.Context) error {
			return c.preferences.SetTheme(ctx, theme)
		})
	}
}

func cloneCustomTitles(m map[string]string) map[string]string {
	if m == nil {
		return make(map[string]string)
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func cloneRightBarStates(src map[string]app.DesktopRightBarState) map[string]app.DesktopRightBarState {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]app.DesktopRightBarState, len(src))
	for key, value := range src {
		out[key] = app.NormalizeDesktopRightBarState(value)
	}
	return out
}

// SetRightBarState updates and persists the activity-bar layout for a session.
func (c *controller) SetRightBarState(agentID, sessionID string, state app.DesktopRightBarState) {
	if c == nil {
		return
	}
	state = app.NormalizeDesktopRightBarState(state)
	c.mu.Lock()
	session, ok := SessionByID(c.state, sessionID, agentID)
	if !ok {
		c.mu.Unlock()
		return
	}
	storageKey := desktopSessionStorageKey(c.state, session.Ref())
	if c.rightBarStates == nil {
		c.rightBarStates = make(map[string]app.DesktopRightBarState)
	}
	c.rightBarStates[storageKey] = state
	c.revision++
	prefs := c.preferences
	c.mu.Unlock()
	if prefs != nil {
		c.persistPreference(func(ctx context.Context) error {
			return prefs.SetRightBarState(ctx, storageKey, state)
		})
	}
}

func (c *controller) handleTerminalChange() {
	if c == nil {
		return
	}
	c.lifecycleMu.Lock()
	closed := c.closed
	c.lifecycleMu.Unlock()
	if closed {
		return
	}
	c.mu.Lock()
	c.revision++
	c.mu.Unlock()
	c.notify()
}

// StartTerminal starts a local interactive shell in the active session workspace.
func (c *controller) StartTerminal() {
	if c == nil {
		return
	}
	c.mu.Lock()
	session, ok := SessionByID(c.state, c.state.ActiveSessionID, c.state.ActiveAgentID)
	service := c.userTerminals
	sshService := c.sshConnections
	storageKey := desktopSessionStorageKey(c.state, session.Ref())
	agentID := strings.TrimSpace(session.AgentID)
	connectionID := c.connectionIDForAgentLocked(agentID)
	c.mu.Unlock()
	if service == nil {
		c.setTerminalError("Terminal support is not available in this build")
		return
	}
	if !ok || strings.TrimSpace(session.Workspace) == "" {
		c.setTerminalError("Select a session with an authorized workspace to open a terminal")
		return
	}
	var started app.TerminalSnapshot
	var err error
	if isSSHAgent(agentID) {
		if sshService == nil || connectionID == "" {
			c.setTerminalError("Remote terminal support is unavailable for this connection")
			return
		}
		started, err = service.StartWithFactory(sshTerminalFactory{ctx: c.context(), service: sshService, connectionID: connectionID}, storageKey, strings.TrimSpace(session.Workspace), "", 0, 0)
	} else {
		started, err = service.Start(storageKey, strings.TrimSpace(session.Workspace), "", 0, 0)
	}
	if err != nil {
		c.setTerminalError(compactError(err))
		return
	}
	c.mu.Lock()
	c.terminalError = ""
	if c.terminalActive == nil {
		c.terminalActive = make(map[string]string)
	}
	c.terminalActive[storageKey] = started.ID
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func (c *controller) setTerminalError(message string) {
	c.mu.Lock()
	c.terminalError = strings.TrimSpace(message)
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func (c *controller) WriteTerminal(id string, data []byte) {
	if c == nil || c.userTerminals == nil || len(data) == 0 {
		return
	}
	_ = c.userTerminals.Write(id, data)
}

func (c *controller) ResizeTerminal(id string, cols, rows int) {
	if c == nil || c.userTerminals == nil {
		return
	}
	_ = c.userTerminals.Resize(id, cols, rows)
}

func (c *controller) KillTerminal(id string) {
	if c == nil || c.userTerminals == nil {
		return
	}
	if err := c.userTerminals.Kill(id); err != nil {
		c.setTerminalError(compactError(err))
	}
}

func (c *controller) ClearTerminal(id string) {
	if c == nil || c.userTerminals == nil {
		return
	}
	if err := c.userTerminals.ClearScrollback(id); err != nil {
		c.setTerminalError(compactError(err))
	}
}

func (c *controller) CloseTerminal(id string) {
	if c == nil || c.userTerminals == nil {
		return
	}
	if err := c.userTerminals.Close(id); err != nil && err != app.ErrTerminalNotFound {
		c.setTerminalError(compactError(err))
		return
	}
	c.mu.Lock()
	for key, active := range c.terminalActive {
		if active == id {
			delete(c.terminalActive, key)
		}
	}
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func (c *controller) Close() {
	c.lifecycleMu.Lock()
	if c.closed {
		c.lifecycleMu.Unlock()
		return
	}
	c.closed = true
	c.lifecycleMu.Unlock()
	c.closeClientTerminals()
	if c.userTerminals != nil {
		c.userTerminals.CloseAll()
	}

	c.mu.Lock()
	clients := make([]*acpclient.Client, 0, 1+len(c.agentClients))
	if c.client != nil {
		clients = append(clients, c.client)
	}
	for _, remote := range c.agentClients {
		if remote != nil && remote != c.client {
			clients = append(clients, remote)
		}
	}
	var closeSessions bool
	var sessionIDs []string
	var localClient *acpclient.Client
	if c.features.SupportsSessionClose && c.client != nil && c.connection == ConnectionConnected {
		closeSessions = true
		localClient = c.client
		for _, session := range c.state.Sessions {
			if strings.TrimSpace(session.ID) != "" && (session.AgentID == "" || session.AgentID == ProtonmanAgentID) {
				sessionIDs = append(sessionIDs, session.ID)
			}
		}
	}
	c.mu.Unlock()

	if closeSessions && len(sessionIDs) > 0 {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		for _, sessionID := range sessionIDs {
			_ = localClient.Call(closeCtx, "session/close", map[string]any{"sessionId": sessionID}, nil)
		}
		closeCancel()
	}

	c.mu.Lock()
	if c.cancel != nil {
		c.cancel()
	}
	c.client = nil
	clear(c.agentClients)
	clear(c.clientAgents)
	clear(c.agentFeatures)
	clear(c.agentConnections)
	for sessionID, load := range c.historyLoads {
		load.cancel()
		delete(c.historyLoads, sessionID)
	}
	for _, buffer := range c.messageStreamBuffers {
		if buffer != nil && buffer.timer != nil {
			buffer.timer.Stop()
		}
	}
	clear(c.messageStreamBuffers)
	clear(c.messageStreams)
	clear(c.histories)
	clear(c.historyStaging)
	clear(c.historyStagingBytes)
	clear(c.historyStagingTruncated)
	clear(c.timelineBytes)
	clear(c.messageSequence)
	for requestID, waiter := range c.permissionWait {
		if waiter != nil {
			select {
			case waiter <- "":
			default:
			}
		}
		delete(c.permissionWait, requestID)
	}
	for requestID, waiter := range c.questionWait {
		if waiter != nil {
			select {
			case waiter <- desktopstate.QuestionResponse{Status: "declined", Answer: "client closed"}:
			default:
			}
		}
		delete(c.questionWait, requestID)
	}
	clear(c.permissionWait)
	clear(c.questionWait)
	clear(c.compactionSummaries)
	clear(c.pendingElicitations)
	clear(c.rightBarStates)
	clear(c.terminalActive)
	sshConn := c.sshConnections
	c.sshConnections = nil
	for index := range c.state.Sessions {
		c.state.Sessions[index].Timeline = nil
		c.state.Sessions[index].Subagents = nil
	}
	c.snapshotCache = SnapshotCache{}
	c.invalidatePresentationTimelineLocked()
	c.contextRefresh.reset()
	c.memoryRefresh.reset()
	c.runtimeRefresh.reset()
	c.skillsRefresh.reset()
	c.mu.Unlock()

	c.bgTasks.Wait()
	for _, client := range clients {
		if client != nil {
			_ = client.Close()
		}
	}
	if sshConn != nil {
		sshConn.Close()
	}
}

func (c *controller) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.snapshotCache.valid && c.snapshotCache.revision == c.revision {
		return c.snapshotCache.value
	}
	if c.snapshotCache.valid && c.advanceSnapshotCacheForTimelineLocked(c.state.ActiveSessionID, c.state.ActiveAgentID) {
		return c.snapshotCache.value
	}
	c.snapshotCache = SnapshotCache{}
	var activeTimeline []desktopstate.TimelineItem
	if index, ok := sessionIndex(c.state.Sessions, c.state.ActiveSessionID, c.state.ActiveAgentID); ok {
		activeTimeline = c.presentationTimelineForLocked(&c.state.Sessions[index])
	} else {
		c.invalidatePresentationTimelineLocked()
	}
	activeStorageKey := desktopSessionStorageKey(c.state, desktopstate.SessionRef{AgentID: c.state.ActiveAgentID, SessionID: c.state.ActiveSessionID})
	snapshot := Snapshot{
		State:                         desktopstate.ClonePresentationStateWithActiveTimeline(c.state, activeTimeline),
		Connection:                    c.connection,
		Status:                        c.status,
		CreatingSession:               c.creatingSession,
		SessionsLoading:               c.sessionsLoading,
		SessionsError:                 c.sessionsError,
		HistoryState:                  HistoryStateUnloaded,
		RuntimeUpdating:               c.runtimeMutation != "",
		MCPUpdating:                   c.mcpMutation,
		MCPReconnecting:               c.mcpReconnect,
		MCPError:                      c.mcpError,
		AuthState:                     c.authState,
		AuthAccounts:                  append([]ACPAuthAccount(nil), c.authAccounts...),
		AuthMethods:                   cloneACPAuthMethods(c.features.AuthMethods),
		AuthStatusSupported:           c.features.SupportsAuthStatus,
		LogoutSupported:               c.features.SupportsLogout,
		AuthBusy:                      c.authBusy,
		AuthProgress:                  c.authProgress,
		AuthError:                     c.authError,
		Revision:                      c.revision,
		PinnedSessions:                slices.Clone(c.pinnedSessions),
		CustomTitles:                  cloneCustomTitles(c.customTitles),
		FilterMode:                    c.filterMode,
		Theme:                         c.theme,
		AgentDefaultModels:            make(map[string]string, len(c.agentDefaultModels)),
		AgentAvailableModels:          make(map[string][]string, len(c.agentAvailableModels)),
		Providers:                     slices.Clone(c.state.Providers),
		ActiveProvider:                c.activeProvider,
		ActiveModel:                   c.activeModel,
		ProviderModels:                cloneProviderModels(c.providerModelsCache),
		ProviderModelsLoading:         cloneBoolMap(c.providerModelsLoading),
		ProviderUpdating:              c.providerUpdating,
		ProviderError:                 c.providerError,
		RightBarStates:                cloneRightBarStates(c.rightBarStates),
		ProjectSettingsError:          c.projectSettingsError,
		PermissionSettings:            clonePermissionSettingsSnapshot(c.permissionSettings),
		PermissionSettingsLoaded:      c.permissionSettingsLoaded,
		PermissionSettingsSaving:      c.permissionSettingsSaving,
		PermissionSettingsUnsupported: c.permissionSettingsUnsupported,
		PermissionSettingsError:       c.permissionSettingsError,
		SSHConnections:                c.sshConnectionSnapshotsLocked(),
		TerminalError:                 c.terminalError,
		TerminalActiveID:              c.terminalActive[activeStorageKey],
	}
	for agentID, model := range c.agentDefaultModels {
		snapshot.AgentDefaultModels[agentID] = model
	}
	for agentID, models := range c.agentAvailableModels {
		snapshot.AgentAvailableModels[agentID] = slices.Clone(models)
	}
	activeKey := desktopSessionStorageKey(snapshot.State, desktopstate.SessionRef{AgentID: snapshot.State.ActiveAgentID, SessionID: snapshot.State.ActiveSessionID})
	if state, ok := c.histories[activeKey]; ok {
		snapshot.HistoryState = state
	}
	if c.userTerminals != nil && snapshot.State.ActiveSessionID != "" {
		snapshot.Terminals = c.userTerminals.Snapshot(activeKey)
	}
	c.snapshotCache.valid = true
	c.snapshotCache.revision = c.revision
	c.snapshotCache.timelineRevision = c.timelineRevision
	c.snapshotCache.value = snapshot
	return snapshot
}

func (c *controller) setAgentAvailableModelsLocked(agentID string, models []string) {
	agentID = strings.ToLower(strings.TrimSpace(agentID))
	if agentID == "" {
		agentID = ProtonmanAgentID
	}
	if len(models) == 0 {
		return
	}
	if c.agentAvailableModels == nil {
		c.agentAvailableModels = make(map[string][]string)
	}
	c.agentAvailableModels[agentID] = slices.Clone(models)
	if c.preferences != nil {
		cloned := slices.Clone(models)
		c.persistPreference(func(ctx context.Context) error {
			return c.preferences.SetAgentAvailableModels(ctx, agentID, cloned)
		})
	}
}

// presentationTimelineForLocked returns a detached timeline slice for the
// active session. When the live timeline still matches the previously
// detached copy, that immutable slice is shared with the new snapshot so
// unrelated revisions do not recopy the transcript. Caller must hold c.mu.
func (c *controller) presentationTimelineForLocked(live *desktopstate.SessionState) []desktopstate.TimelineItem {
	if live == nil {
		c.invalidatePresentationTimelineLocked()
		return nil
	}
	ref := live.Ref()
	if c.presentationTimeline.valid && c.presentationTimeline.ref == ref &&
		sameTimelineItems(c.presentationTimeline.timeline, live.Timeline) {
		return c.presentationTimeline.timeline
	}
	timeline := slices.Clone(live.Timeline)
	c.presentationTimeline = presentationTimelineCache{valid: true, ref: ref, timeline: timeline}
	return timeline
}

func (c *controller) invalidatePresentationTimelineLocked() {
	c.presentationTimeline = presentationTimelineCache{}
}

func (c *controller) invalidatePresentationTimelineForSessionLocked(sessionID string) {
	if c.presentationTimeline.valid && c.presentationTimeline.ref.SessionID == sessionID {
		c.invalidatePresentationTimelineLocked()
	}
}

// sameTimelineItems reports whether two timeline slices have identical content.
// Rev-versioned items compare their unique mutation revision plus the fields
// that do not participate in revision bumps; unversioned items fall back to
// full structural equality.
func sameTimelineItems(left, right []desktopstate.TimelineItem) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if !timelineItemsEqual(left[index], right[index]) {
			return false
		}
	}
	return true
}

func timelineItemsEqual(left, right desktopstate.TimelineItem) bool {
	if left.Rev != 0 && right.Rev != 0 {
		if left.Rev != right.Rev || left.ID != right.ID || left.Kind != right.Kind {
			return false
		}
		return left.Streaming == right.Streaming &&
			left.Historical == right.Historical &&
			left.Title == right.Title &&
			left.Status == right.Status &&
			len(left.Text) == len(right.Text) &&
			left.StartedAt.Equal(right.StartedAt) &&
			left.FinishedAt.Equal(right.FinishedAt) &&
			slices.Equal(left.Attachments, right.Attachments)
	}
	return left.Kind == right.Kind &&
		left.ID == right.ID &&
		left.Title == right.Title &&
		left.Text == right.Text &&
		left.Status == right.Status &&
		left.Streaming == right.Streaming &&
		left.Rev == right.Rev &&
		left.Historical == right.Historical &&
		left.StartedAt.Equal(right.StartedAt) &&
		left.FinishedAt.Equal(right.FinishedAt) &&
		slices.Equal(left.Attachments, right.Attachments)
}

// advanceSnapshotCacheForTimelineLocked reuses the cached presentation snapshot
// when every revision bump since it was built was timeline-only for the given
// session (delta equality between revision and timelineRevision). It
// path-copies the sessions slice and that session's timeline/subagents from
// live state, keeping snapshots already returned to the UI immutable while
// avoiding clones of unrelated state.
func (c *controller) advanceSnapshotCacheForTimelineLocked(sessionID string, agentIDs ...string) bool {
	cache := &c.snapshotCache
	agentID := ProtonmanAgentID
	if len(agentIDs) > 0 && agentIDs[0] != "" {
		agentID = agentIDs[0]
	}
	if !cache.valid || cache.revision > c.revision ||
		c.revision-cache.revision != c.timelineRevision-cache.timelineRevision ||
		cache.value.State.ActiveSessionID != sessionID || cache.value.State.ActiveAgentID != agentID {
		return false
	}
	index, ok := sessionIndex(cache.value.State.Sessions, sessionID, agentID)
	if !ok {
		return false
	}
	live := desktopstateSessionPointer(&c.state, sessionID, agentID)
	if live == nil {
		return false
	}

	next := cache.value
	next.State.Sessions = slices.Clone(cache.value.State.Sessions)
	// Delta equality guarantees the only live mutations since the cache build
	// are this session's Timeline/Subagents/HistoryTruncated (the classified
	// timeline-only bump sites mutate nothing else), so overlay just those
	// onto the cached session, which was deep-cloned at build time.
	nextSession := next.State.Sessions[index]
	nextSession.Timeline = c.presentationTimelineForLocked(live)
	if !equalSubagentStates(nextSession.Subagents, live.Subagents) {
		nextSession.Subagents = cloneSubagentStates(live.Subagents)
	}
	nextSession.HistoryTruncated = live.HistoryTruncated
	next.State.Sessions[index] = nextSession
	next.Revision = c.revision
	cache.value = next
	cache.revision = c.revision
	cache.timelineRevision = c.timelineRevision
	return true
}

func (c *controller) selectSession(sessionID string) {
	c.SelectSessionForAgent(ProtonmanAgentID, sessionID)
}

func (c *controller) SelectSession(agentID, sessionID string) {
	if strings.TrimSpace(agentID) == "" {
		agentID = ProtonmanAgentID
	}
	c.SelectSessionForAgent(agentID, sessionID)
}

func (c *controller) SelectSessionForAgent(agentID, sessionID string) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		agentID = ProtonmanAgentID
	}
	c.mu.Lock()
	previousSessionID := c.state.ActiveSessionID
	previousAgentID := c.state.ActiveAgentID
	desktopstate.Apply(&c.state, desktopstate.Event{
		Kind:      desktopstate.EventSessionSelected,
		AgentID:   agentID,
		SessionID: sessionID,
	})
	if session, ok := SessionByID(c.state, c.state.ActiveSessionID, c.state.ActiveAgentID); ok {
		c.state.ActiveProjectID = session.ProjectID
	}
	c.pruneInactiveSessionHistoryLocked(c.state.ActiveSessionID, previousSessionID,
		desktopstate.SessionRef{AgentID: c.state.ActiveAgentID, SessionID: c.state.ActiveSessionID},
		desktopstate.SessionRef{AgentID: previousAgentID, SessionID: previousSessionID},
	)
	if previousSessionID != c.state.ActiveSessionID {
		c.terminalError = ""
	}
	if previousSessionID != c.state.ActiveSessionID || previousAgentID != c.state.ActiveAgentID {
		c.invalidatePresentationTimelineLocked()
	}
	c.revision++
	c.snapshotCache = SnapshotCache{}
	activeSessionID := c.state.ActiveSessionID
	c.mu.Unlock()
	c.notify()
	c.loadSessionHistory(activeSessionID)
	c.RefreshActiveSession(true)
}

// SelectProject selects the project that owns Protonman sessions in the sidebar,
// scopes the list to it, and auto-selects that project's most recently active
// session. A project with no sessions clears the active selection.
func (c *controller) SelectProject(projectID string) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return
	}
	c.mu.Lock()
	previousSessionID := c.state.ActiveSessionID
	previousAgentID := c.state.ActiveAgentID
	c.state.ActiveProjectID = projectID
	latest, ok := latestSessionForProject(c.state.Sessions, projectID)
	if ok {
		desktopstate.Apply(&c.state, desktopstate.Event{
			Kind:      desktopstate.EventSessionSelected,
			AgentID:   latest.AgentID,
			SessionID: latest.ID,
		})
	} else {
		c.state.ActiveSessionID = ""
		c.state.ActiveAgentID = ""
	}
	activeSessionID := c.state.ActiveSessionID
	activeAgentID := c.state.ActiveAgentID
	c.pruneInactiveSessionHistoryLocked(activeSessionID, previousSessionID,
		desktopstate.SessionRef{AgentID: activeAgentID, SessionID: activeSessionID},
		desktopstate.SessionRef{AgentID: previousAgentID, SessionID: previousSessionID},
	)
	if previousSessionID != activeSessionID || previousAgentID != activeAgentID {
		c.invalidatePresentationTimelineLocked()
	}
	c.revision++
	c.snapshotCache = SnapshotCache{}
	c.mu.Unlock()
	c.notify()
	c.loadSessionHistory(activeSessionID)
	c.RefreshActiveSession(true)
}

func latestSessionForProject(sessions []desktopstate.SessionState, projectID string) (desktopstate.SessionState, bool) {
	var latest desktopstate.SessionState
	found := false
	for _, session := range sessions {
		if session.ProjectID != projectID {
			continue
		}
		if !found {
			latest, found = session, true
			continue
		}
		switch {
		case session.LastActivityAt.After(latest.LastActivityAt):
			latest = session
		case session.LastActivityAt.Equal(latest.LastActivityAt) && (session.ID < latest.ID || (session.ID == latest.ID && session.AgentID < latest.AgentID)):
			latest = session
		}
	}
	return latest, found
}

// DeleteSessionAsync removes a session without blocking the UI goroutine.
func (c *controller) DeleteSessionAsync(sessionID string, agentIDs ...string) {
	c.spawn(func() { c.DeleteSession(sessionID, agentIDs...) })
}

func (c *controller) DeleteSession(sessionID string, agentIDs ...string) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	targetAgentID := ""
	if len(agentIDs) > 0 {
		targetAgentID = strings.TrimSpace(agentIDs[0])
	}
	c.mu.Lock()
	if targetAgentID == "" {
		if session, ok := SessionByID(c.state, sessionID, c.state.ActiveAgentID); ok {
			targetAgentID = session.AgentID
		} else {
			targetAgentID = ProtonmanAgentID
		}
	}
	var (
		targetProjectID string
		storageKey      string
	)
	if session, ok := SessionByID(c.state, sessionID, targetAgentID); ok {
		targetAgentID = session.AgentID
		if strings.TrimSpace(targetAgentID) == "" {
			targetAgentID = ProtonmanAgentID
		}
		targetProjectID = session.ProjectID
		storageKey = desktopSessionStorageKey(c.state, session.Ref())
	}
	if storageKey == "" {
		c.mu.Unlock()
		return
	}
	client := c.clientForAgentLocked(targetAgentID)
	connected := c.agentConnectedLocked(targetAgentID, client)
	supportsClose := c.featuresForAgentLocked(targetAgentID).SupportsSessionClose
	supportsDelete := c.featuresForAgentLocked(targetAgentID).SupportsSessionDelete
	activeSessionDeleted := c.state.ActiveSessionID == sessionID
	c.mu.Unlock()

	if client != nil && connected {
		type sessionRefParams struct {
			SessionID string `json:"sessionId"`
		}
		callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
		if supportsClose {
			_ = client.Call(callCtx, "session/close", sessionRefParams{SessionID: sessionID}, nil)
		}
		if supportsDelete {
			_ = client.Call(callCtx, "session/delete", sessionRefParams{SessionID: sessionID}, nil)
		}
		cancel()
	}
	c.closeSessionTerminals(sessionID)
	if c.userTerminals != nil {
		c.userTerminals.CloseSession(storageKey)
	}

	if c.preferences != nil {
		_ = c.preferences.RemoveSession(c.ctx, storageKey)
	}

	c.mu.Lock()
	newSessions := make([]desktopstate.SessionState, 0, len(c.state.Sessions))
	var fallbackSessionID, fallbackAgentID string
	for _, sess := range c.state.Sessions {
		if sess.ID == sessionID && (sess.AgentID == targetAgentID || (sess.AgentID == "" && targetAgentID == ProtonmanAgentID)) {
			continue
		}
		newSessions = append(newSessions, sess)
		if activeSessionDeleted && sess.ProjectID == targetProjectID && fallbackSessionID == "" {
			fallbackSessionID = sess.ID
			fallbackAgentID = sess.AgentID
		}
	}
	c.state.Sessions = newSessions

	if activeSessionDeleted {
		c.state.ActiveSessionID = fallbackSessionID
		c.state.ActiveAgentID = fallbackAgentID
		if strings.TrimSpace(fallbackAgentID) == "" {
			c.state.ActiveAgentID = ProtonmanAgentID
		}
	}

	c.cleanupDeletedSessionRuntimeLocked(sessionID, "", storageKey)
	if activeSessionDeleted {
		c.invalidatePresentationTimelineLocked()
	} else {
		c.invalidatePresentationTimelineForSessionLocked(sessionID)
	}

	if c.preferences != nil {
		snap := c.preferences.Snapshot()
		c.pinnedSessions = slices.Clone(snap.PinnedSessions)
		c.customTitles = cloneCustomTitles(snap.CustomTitles)
		c.filterMode = snap.FilterMode
	}

	c.revision++
	c.mu.Unlock()

	if activeSessionDeleted && fallbackSessionID != "" {
		c.SelectSessionForAgent(ProtonmanAgentID, fallbackSessionID)
	} else {
		c.notify()
	}
}

func (c *controller) RenameSession(sessionID, newTitle string, agentIDs ...string) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	c.mu.Lock()
	resolveAgentID := ""
	if len(agentIDs) > 0 {
		resolveAgentID = strings.TrimSpace(agentIDs[0])
	}
	if resolveAgentID == "" {
		session, ok := SessionByID(c.state, sessionID, c.state.ActiveAgentID)
		if !ok {
			for _, candidate := range c.state.Sessions {
				if candidate.ID == sessionID {
					session, ok = candidate, true
					break
				}
			}
		}
		if ok {
			resolveAgentID = session.AgentID
		}
	}
	if resolveAgentID == "" {
		resolveAgentID = ProtonmanAgentID
	}
	session, ok := SessionByID(c.state, sessionID, resolveAgentID)
	storageKey := ""
	if ok {
		storageKey = desktopSessionStorageKey(c.state, session.Ref())
	}
	c.mu.Unlock()
	if storageKey == "" {
		return
	}
	newTitle = strings.TrimSpace(newTitle)
	if c.preferences != nil {
		_ = c.preferences.SetCustomTitle(c.ctx, storageKey, newTitle)
	}
	c.mu.Lock()
	if c.preferences != nil {
		c.customTitles = cloneCustomTitles(c.preferences.Snapshot().CustomTitles)
	} else {
		if c.customTitles == nil {
			c.customTitles = make(map[string]string)
		}
		if newTitle == "" {
			delete(c.customTitles, storageKey)
		} else {
			c.customTitles[storageKey] = newTitle
		}
	}
	c.revision++
	client := c.clientForAgentLocked(resolveAgentID)
	connected := c.agentConnectedLocked(resolveAgentID, client)
	supportsTitle := c.featuresForAgentLocked(resolveAgentID).SupportsSessionTitle
	c.mu.Unlock()
	c.notify()
	if client != nil && connected && supportsTitle && newTitle != "" {
		c.spawn(func() {
			callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
			defer cancel()
			var result struct {
				Title string `json:"title"`
			}
			if err := client.Call(callCtx, "session/set_title", map[string]any{
				"sessionId": sessionID,
				"title":     newTitle,
			}, &result); err != nil {
				if !isACPMethodNotFound(err) && c.context().Err() == nil {
					c.setStatus("Rename failed · " + compactError(err))
				}
				return
			}
			stored := strings.TrimSpace(result.Title)
			if stored == "" {
				stored = newTitle
			}
			c.mu.Lock()
			if c.clientForAgentLocked(resolveAgentID) == client {
				if sess := desktopstateSessionPointer(&c.state, sessionID, resolveAgentID); sess != nil {
					sess.Title = stored
					c.revision++
				}
				if c.customTitles != nil {
					if _, ok := c.customTitles[storageKey]; ok {
						c.customTitles[storageKey] = stored
						if c.preferences != nil {
							c.persistPreference(func(ctx context.Context) error {
								return c.preferences.SetCustomTitle(ctx, storageKey, stored)
							})
						}
					}
				}
			}
			c.mu.Unlock()
			c.notify()
		})
	}
}

func (c *controller) ToggleSkill(sessionID string, skillName string) {
	sessionID = strings.TrimSpace(sessionID)
	skillName = strings.TrimSpace(skillName)
	if sessionID == "" || skillName == "" {
		return
	}
	c.mu.Lock()
	session, hasSession := SessionByID(c.state, sessionID, c.state.ActiveAgentID)
	resolveAgentID := ProtonmanAgentID
	if hasSession && strings.TrimSpace(session.AgentID) != "" {
		resolveAgentID = session.AgentID
	}
	if !hasSession {
		for _, candidate := range c.state.Sessions {
			if candidate.ID == sessionID {
				session, hasSession = candidate, true
				if strings.TrimSpace(candidate.AgentID) != "" {
					resolveAgentID = candidate.AgentID
				}
				break
			}
		}
	}
	client := c.clientForAgentLocked(resolveAgentID)
	connected := c.agentConnectedLocked(resolveAgentID, client)
	c.mu.Unlock()
	if client == nil || !connected {
		return
	}

	c.spawn(func() {
		var result struct {
			SessionID string `json:"sessionId"`
			Name      string `json:"name"`
			Active    bool   `json:"active"`
		}
		if err := c.callInspector(client, "_protonman/session/skills/toggle", map[string]any{
			"sessionId": sessionID,
			"name":      skillName,
		}, &result); err != nil {
			return
		}
		c.refreshSessionSkills(sessionID, true, resolveAgentID)
	})
}

func (c *controller) TogglePinSession(sessionID string, agentIDs ...string) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	c.mu.Lock()
	resolveAgentID := ""
	if len(agentIDs) > 0 {
		resolveAgentID = strings.TrimSpace(agentIDs[0])
	}
	if resolveAgentID == "" {
		resolveAgentID = c.state.ActiveAgentID
	}
	session, ok := SessionByID(c.state, sessionID, resolveAgentID)
	if !ok && resolveAgentID != "" {
		for _, candidate := range c.state.Sessions {
			if candidate.ID == sessionID {
				session, ok = candidate, true
				break
			}
		}
	}
	storageKey := ""
	if ok {
		storageKey = desktopSessionStorageKey(c.state, session.Ref())
	}
	c.mu.Unlock()
	if storageKey == "" {
		return
	}
	if c.preferences != nil {
		_, _ = c.preferences.TogglePin(c.ctx, storageKey)
	}
	c.mu.Lock()
	if c.preferences != nil {
		c.pinnedSessions = slices.Clone(c.preferences.Snapshot().PinnedSessions)
	} else {
		idx := slices.Index(c.pinnedSessions, storageKey)
		if idx >= 0 {
			c.pinnedSessions = slices.Delete(c.pinnedSessions, idx, idx+1)
		} else {
			c.pinnedSessions = append(c.pinnedSessions, storageKey)
		}
	}
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func (c *controller) SetFilterMode(mode string) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "running" && mode != "pinned" {
		mode = "all"
	}
	if c.preferences != nil {
		_ = c.preferences.SetFilterMode(c.ctx, mode)
	}
	c.mu.Lock()
	c.filterMode = mode
	c.revision++
	c.mu.Unlock()
	c.notify()
}

type acpConfigOption struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	Category     string `json:"category,omitempty"`
	Type         string `json:"type,omitempty"`
	CurrentValue any    `json:"currentValue"`
	Options      []struct {
		Value string `json:"value"`
		Name  string `json:"name"`
	} `json:"options"`
}

func extractModelsFromConfigOptions(options []acpConfigOption) (models []string, currentModel string) {
	for _, opt := range options {
		if strings.TrimSpace(opt.ID) == "model" {
			currentModel = acpConfigStringValue(opt.CurrentValue)
			for _, o := range opt.Options {
				val := strings.TrimSpace(o.Value)
				if val != "" {
					models = append(models, val)
				}
			}
			return models, currentModel
		}
	}
	return nil, ""
}

type acpModelsResult struct {
	CurrentModelID  string `json:"currentModelId"`
	AvailableModels []struct {
		ModelID string `json:"modelId"`
		Name    string `json:"name"`
	} `json:"availableModels"`
}

func extractModelsFromACP(options []acpConfigOption, modelsResult *acpModelsResult) ([]string, string) {
	if modelsResult != nil && len(modelsResult.AvailableModels) > 0 {
		var models []string
		for _, m := range modelsResult.AvailableModels {
			id := strings.TrimSpace(m.ModelID)
			if id != "" {
				models = append(models, id)
			}
		}
		return models, strings.TrimSpace(modelsResult.CurrentModelID)
	}
	return extractModelsFromConfigOptions(options)
}

func (c *controller) NewSession() {
	c.mu.Lock()
	projectID := c.state.ActiveProjectID
	project, hasProject := projectByID(c.state, projectID)
	project.Folders = slices.Clone(project.Folders)
	targetAgentID := ProtonmanAgentID
	if hasProject {
		if remoteID, remote := projectIsRemote(project); remote {
			targetAgentID = remoteID
		}
	} else if isSSHAgent(c.state.ActiveAgentID) {
		targetAgentID = strings.TrimSpace(c.state.ActiveAgentID)
	}
	client := c.clientForAgentLocked(targetAgentID)
	connected := c.agentConnectedLocked(targetAgentID, client)
	if !connected || client == nil || c.creatingSession {
		c.mu.Unlock()
		return
	}
	candidates := workspaceCandidates(c.state, projectID)
	c.mu.Unlock()

	workspace, err := newSessionWorkspaceForAgent(targetAgentID, project, hasProject)
	if err != nil {
		c.mu.Lock()
		c.status = "New session unavailable \u00b7 " + compactError(err)
		c.revision++
		c.mu.Unlock()
		c.notify()
		return
	}
	requestedAdditionalDirectories := additionalDirectories(candidates, workspace)

	c.mu.Lock()
	if c.clientForAgentLocked(targetAgentID) != client || !c.agentConnectedLocked(targetAgentID, client) || c.creatingSession || c.state.ActiveProjectID != projectID {
		c.mu.Unlock()
		return
	}
	c.creatingSession = true
	c.status = "Creating session\u2026"
	c.revision++
	features := c.featuresForAgentLocked(targetAgentID)
	profile := c.profileForAgentLocked(targetAgentID)
	defaultModel := c.agentDefaultModels[targetAgentID]
	sessionDirectories := requestedAdditionalDirectories
	if !features.SupportsAdditionalDirectories {
		sessionDirectories = nil
	}
	folderMeta := folderAccessMeta(project, workspace, sessionDirectories)
	c.mu.Unlock()
	c.notify()
	params := c.mcpNewSessionParams(workspace, sessionDirectories)
	if len(folderMeta) > 0 {
		params["_meta"] = map[string]any{
			"protonman": map[string]any{"folders": folderMeta},
		}
	}

	c.spawn(func() {
		defer func() {
			c.mu.Lock()
			c.creatingSession = false
			c.revision++
			c.mu.Unlock()
			c.notify()
		}()

		defer c.lockAgentSession()()
		if features.SupportsSessionOptions && strings.TrimSpace(defaultModel) != "" {
			optionsCtx, optionsCancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
			var options struct {
				ConfigOptions []acpConfigOption `json:"configOptions,omitempty"`
			}
			optionsParams := map[string]any{"cwd": workspace}
			if len(sessionDirectories) > 0 {
				optionsParams["additionalDirectories"] = sessionDirectories
			}
			if err := client.Call(optionsCtx, "session/options", optionsParams, &options); err == nil {
				if initial := initialSessionConfigOptions(options.ConfigOptions, defaultModel); len(initial) > 0 {
					params["configOptions"] = initial
				}
			}
			optionsCancel()
		}
		var result struct {
			SessionID     string            `json:"sessionId"`
			Modes         *acpModeState     `json:"modes,omitempty"`
			ConfigOptions []acpConfigOption `json:"configOptions,omitempty"`
			Models        *acpModelsResult  `json:"models,omitempty"`
		}
		err := createACPSession(
			c.context(),
			client,
			profile,
			features.AuthMethods,
			params,
			&result,
			func(methodName string) {
				methodName = strings.TrimSpace(methodName)
				if methodName == "" {
					methodName = "agent"
				}
				if strings.HasPrefix(strings.ToLower(methodName), "sign in with ") {
					c.setStatus(methodName + "\u2026")
					return
				}
				c.setStatus("Signing in with " + methodName + "\u2026")
			},
		)
		if err == nil && strings.TrimSpace(result.SessionID) == "" {
			err = errors.New("ACP returned an empty session ID")
		}

		c.mu.Lock()
		if c.clientForAgentLocked(targetAgentID) != client {
			c.mu.Unlock()
			return
		}
		if err != nil {
			c.status = "New session failed \u00b7 " + compactError(err)
			c.mu.Unlock()
			return
		}
		agentID := targetAgentID
		c.state = addLocalSession(c.state, result.SessionID, workspace, agentID)
		if sess := desktopstateSessionPointer(&c.state, result.SessionID, agentID); sess != nil {
			applySessionSetupLocked(c, sess, result.ConfigOptions, result.Models, result.Modes)
			if sess.Runtime.Model == "" && c.agentDefaultModels[agentID] != "" {
				sess.Runtime.Model = c.agentDefaultModels[agentID]
			}
			if len(sess.AvailableModels) == 0 && c.agentAvailableModels != nil && len(c.agentAvailableModels[agentID]) > 0 {
				sess.AvailableModels = slices.Clone(c.agentAvailableModels[agentID])
			}
		}
		c.state.ActiveSessionID = result.SessionID
		c.state.ActiveAgentID = agentID
		c.state.ActiveProjectID = projectIDForAgent(agentID, workspace, result.SessionID)
		storageKey := desktopSessionStorageKey(c.state, desktopstate.SessionRef{AgentID: agentID, SessionID: result.SessionID})
		c.histories[storageKey] = HistoryStateLoaded
		c.clearMessageStreamsLocked(result.SessionID, agentID)
		c.status = "Session created"
		if len(requestedAdditionalDirectories) > 0 && !features.SupportsAdditionalDirectories {
			c.status = "Session created \u00b7 agent uses the primary folder only"
		}
		c.revision++
		c.mu.Unlock()
		c.RefreshActiveSession(true)
	})
}

func (c *controller) run() {
	c.spawn(func() { c.superviseProtonman() })
	<-c.context().Done()
}

func (c *controller) superviseProtonman() {
	profile := c.profile
	delay := reconnectInitialDelay
	for {
		if c.context().Err() != nil {
			return
		}
		c.setConnection(ConnectionConnecting, "Starting "+profile.DisplayName+"\u2026")
		var startedClient atomic.Pointer[acpclient.Client]
		client, err := acpclient.StartCommand(c.context(), CommandSpecForACPAgent(profile), func(event acpclient.Event) {
			if current := startedClient.Load(); current != nil {
				c.handleACPEventFrom(current, event)
			}
		})
		if err != nil {
			c.setConnection(ConnectionReconnecting, "Start failed \u00b7 "+compactError(err))
			if !waitForReconnect(c.context(), delay) {
				return
			}
			delay = nextReconnectDelay(delay)
			continue
		}
		startedClient.Store(client)

		features, err := initializeACP(c.context(), client)
		if err != nil {
			log.Printf("desktop controller: ACP initialize failed for %s: %v", profile.ID, err)
			_ = client.Close()
			if c.context().Err() != nil {
				return
			}
			c.setConnection(ConnectionReconnecting, "Connection failed \u00b7 "+compactError(err))
			if !waitForReconnect(c.ctx, delay) {
				return
			}
			delay = nextReconnectDelay(delay)
			continue
		}
		c.setFeatures(features)
		client.SetRequestHandler(func(requestCtx context.Context, request acpclient.Request) (any, error) {
			switch request.Method {
			case requestPermissionMethod:
				return c.handlePermissionRequestFrom(client, requestCtx, request)
			case requestQuestionMethod, legacyRequestQuestionMethod:
				return c.handleQuestionRequestFrom(client, requestCtx, request)
			case methodElicitationCreate:
				return c.handleElicitationRequestFrom(client, requestCtx, request)
			case methodFSReadTextFile:
				return c.handleReadTextFileRequest(requestCtx, request)
			case methodFSWriteTextFile:
				return c.handleWriteTextFileRequest(requestCtx, request)
			case methodTerminalCreate:
				return c.handleTerminalCreateRequest(requestCtx, request)
			case methodTerminalOutput:
				return c.handleTerminalOutputRequest(requestCtx, request)
			case methodTerminalWait:
				return c.handleTerminalWaitForExitRequest(requestCtx, request)
			case methodTerminalKill:
				return c.handleTerminalKillRequest(requestCtx, request)
			case methodTerminalRelease:
				return c.handleTerminalReleaseRequest(requestCtx, request)
			default:
				return nil, fmt.Errorf("%w: %s", acpclient.ErrMethodNotHandled, request.Method)
			}
		})

		c.setClient(client)
		delay = reconnectInitialDelay
		if err := c.refreshSessions(client); err != nil {
			if isACPMethodNotFound(err) {
				c.setStatus("Connected \u00b7 session list unavailable")
			} else {
				log.Printf("desktop controller: session refresh failed for %s: %v", profile.ID, err)
				c.setStatus("Connected \u00b7 session refresh failed")
			}
		}
		c.resumeKnownSessions(client)

		select {
		case <-c.context().Done():
			_ = client.Close()
			return
		case <-client.Done():
		}

		log.Printf("desktop controller: ACP client disconnected for %s", profile.ID)
		c.markDisconnected(client)
		if c.context().Err() != nil {
			return
		}
		if !waitForReconnect(c.context(), delay) {
			return
		}
	}
}

func (c *controller) refreshSessions(client *acpclient.Client) error {
	return c.refreshSessionsForAgent(client, ProtonmanAgentID)
}

func (c *controller) refreshSessionsForAgent(client *acpclient.Client, agentID string) error {
	c.mu.RLock()
	supported := c.supportsSessionListForAgentLocked(agentID)
	c.mu.RUnlock()
	if !supported {
		if agentID == ProtonmanAgentID {
			c.setStatus("Connected · session list unavailable")
		}
		c.mu.Lock()
		c.sessionsLoaded = true
		c.sessionsLoading = false
		c.sessionsError = ""
		c.revision++
		c.mu.Unlock()
		c.notify()
		return nil
	}
	c.mu.Lock()
	c.sessionsLoading = true
	c.sessionsError = ""
	c.revision++
	c.mu.Unlock()
	c.notify()
	defer c.lockAgentSession()()
	callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
	defer cancel()
	remoteSessions, err := listAllACPSessions(callCtx, client)
	if err != nil {
		c.mu.Lock()
		c.sessionsLoading = false
		c.sessionsLoaded = true
		c.sessionsError = compactError(err)
		c.revision++
		c.mu.Unlock()
		c.notify()
		return err
	}
	c.mu.RLock()
	candidates := workspaceCandidates(c.state, c.state.ActiveProjectID)
	c.mu.RUnlock()
	defaultWorkspace, _ := resolveSessionWorkspace(candidates)

	c.mu.Lock()
	if c.clientForAgentLocked(agentID) != client {
		c.sessionsLoading = false
		c.mu.Unlock()
		return errSessionHistoryClientChanged
	}
	next := projectSessions(c.state, agentID, remoteSessions, defaultWorkspace)
	c.state = next
	c.applyProjectSettingsLocked()
	c.sessionsLoaded = true
	c.sessionsLoading = false
	c.sessionsError = ""
	c.pruneSessionRuntimeLocked()
	c.pruneSessionRefreshersLocked()
	c.revision++
	activeSessionID := c.state.ActiveSessionID
	c.mu.Unlock()
	c.notify()
	c.refreshProjectAvailability()
	c.loadSessionHistory(activeSessionID)
	c.RefreshActiveSession(true)
	return nil
}

// RefreshSessionsAsync retries the session listing without blocking the UI
// event loop. The previous session rows remain visible while retrying, and a
// failure is surfaced as sidebar retry state rather than dropping the list.
func (c *controller) RefreshSessionsAsync() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.sessionsLoading {
		c.mu.Unlock()
		return
	}
	targetAgentID := strings.TrimSpace(c.state.ActiveAgentID)
	if targetAgentID == "" {
		targetAgentID = ProtonmanAgentID
	}
	client := c.clientForAgentLocked(targetAgentID)
	connected := c.agentConnectedLocked(targetAgentID, client)
	if client == nil || !connected {
		c.sessionsLoading = false
		if isSSHAgent(targetAgentID) {
			c.sessionsError = "Remote host is not connected"
		} else {
			c.sessionsError = "Not connected to Protonman"
		}
		c.revision++
		c.mu.Unlock()
		c.notify()
		return
	}
	c.sessionsLoading = true
	c.sessionsError = ""
	c.revision++
	c.mu.Unlock()
	c.notify()
	c.spawn(func() {
		if isSSHAgent(targetAgentID) {
			c.refreshProjectsForAgent(targetAgentID)
		}
		if err := c.refreshSessionsForAgent(client, targetAgentID); err != nil && !errors.Is(err, errSessionHistoryClientChanged) && c.context().Err() == nil {
			log.Printf("desktop controller: session refresh failed: %v", err)
		}
	})
}

func listAllACPSessions(ctx context.Context, client acpRPCClient) ([]acpSession, error) {
	if client == nil {
		return nil, errors.New("ACP client is unavailable")
	}
	const maxPages = 1024
	var all []acpSession
	seenCursors := make(map[string]bool)
	cursor := ""
	for page := 0; page < maxPages; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		var result struct {
			Sessions   []acpSession `json:"sessions"`
			NextCursor string       `json:"nextCursor"`
		}
		if err := client.Call(ctx, "session/list", params, &result); err != nil {
			return nil, err
		}
		all = append(all, result.Sessions...)
		next := strings.TrimSpace(result.NextCursor)
		if next == "" {
			return all, nil
		}
		if seenCursors[next] {
			return nil, fmt.Errorf("session/list repeated cursor %q", next)
		}
		seenCursors[next] = true
		cursor = next
	}
	return nil, fmt.Errorf("session/list exceeded %d pages", maxPages)
}

func (c *controller) setConnection(phase ConnectionPhase, status string) {
	c.mu.Lock()
	c.connection = phase
	c.status = status
	if phase != ConnectionConnected {
		c.mcpReconnect = c.mcpReconnect && false
		if !c.sessionsLoaded {
			c.sessionsLoading = false
		}
	}
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func (c *controller) setStatus(status string) {
	c.mu.Lock()
	c.status = status
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func (c *controller) setFeatures(features acpAgentFeatures) {
	features.AuthMethods = cloneACPAuthMethods(features.AuthMethods)
	c.mu.Lock()
	c.features = features
	c.mu.Unlock()
}

func (c *controller) setClient(client *acpclient.Client) {
	c.mu.Lock()
	c.client = client
	c.registerAgentClientLocked(ProtonmanAgentID, c.features, client, "")
	c.connection = ConnectionConnected
	c.sessionsLoading = true
	c.sessionsError = ""
	status := "Connected"
	if c.mcpError != "" {
		status = "Connected \u00b7 MCP settings unavailable"
	}
	c.status = status
	c.mcpReconnect = false
	c.revision++
	refreshAuth := c.features.SupportsAuthStatus
	authClient := client
	c.mu.Unlock()
	c.notify()
	c.spawn(c.RefreshProviders)
	c.spawn(c.RefreshPermissionSettings)
	if refreshAuth {
		c.spawn(func() { c.queryAuthStatus(authClient) })
	}
}

func (c *controller) markDisconnected(client *acpclient.Client) {
	c.mu.Lock()
	if c.client != client {
		// Remote agents share the same disconnect path without touching the
		// local connection or its sessions.
		agentID, connectionID, ok := c.unregisterAgentClientLocked(client)
		if !ok {
			c.mu.Unlock()
			return
		}
		c.state = desktopstate.MarkAgentDisconnected(c.state, agentID)
		c.status = "Remote disconnected · " + strings.TrimPrefix(agentID, sshAgentPrefix)
		c.revision++
		sessionIDs := c.sessionIDsForAgentLocked(agentID)
		c.mu.Unlock()
		c.closeAgentTerminals(sessionIDs)
		if connectionID != "" && c.sshConnections != nil {
			_ = c.sshConnections.Disconnect(connectionID)
		}
		c.notify()
		return
	}
	c.client = nil
	c.unregisterAgentClientLocked(client)
	c.features = acpAgentFeatures{}
	c.authState = ""
	c.authAccounts = nil
	c.authBusy = false
	c.authProgress = ""
	c.authError = ""
	c.pendingElicitations = nil
	c.connection = ConnectionReconnecting
	c.status = "Disconnected \u00b7 retrying"
	c.resetTransientSessionStateLocked()
	c.state = desktopstate.MarkAgentDisconnected(c.state, ProtonmanAgentID)
	c.revision++
	c.mu.Unlock()
	c.closeClientTerminals()
	c.notify()
}

func (c *controller) notify() {
	if c.onChange != nil {
		c.onChange()
	}
}

func initializeACPParams() map[string]any {
	return map[string]any{
		"protocolVersion": 1,
		"clientInfo": map[string]any{
			"name":    "protonman-desktop",
			"title":   "Protonman Desktop",
			"version": buildinfo.Version(),
		},
		"clientCapabilities": map[string]any{
			"fs": map[string]any{
				"readTextFile":  true,
				"writeTextFile": true,
			},
			"terminal": true,
			"session": map[string]any{
				"compaction":    map[string]any{},
				"notices":       map[string]any{},
				"configOptions": map[string]any{"boolean": map[string]any{}},
			},
			"plan": map[string]any{},
			"auth": map[string]any{
				"terminal": supportsTerminalAuthentication(),
			},
			"elicitation": map[string]any{
				"form": map[string]any{},
				"url":  map[string]any{},
			},
			// The desktop renders standard subagent_update notifications as
			// delegated-agent status cards.
			"subagents": map[string]any{},
		},
	}
}

func initializeACP(ctx context.Context, client *acpclient.Client) (acpAgentFeatures, error) {
	return initializeACPWithParams(ctx, client, initializeACPParams())
}

// initializeRemoteACPParams omits local filesystem and terminal client
// capabilities so the remote CLI executes workspace tools and shells on the
// remote host instead of falling back to the desktop machine.
func initializeRemoteACPParams() map[string]any {
	params := initializeACPParams()
	caps, _ := params["clientCapabilities"].(map[string]any)
	delete(caps, "fs")
	delete(caps, "terminal")
	if auth, ok := caps["auth"].(map[string]any); ok {
		auth["terminal"] = false
	}
	return params
}

func initializeRemoteACP(ctx context.Context, client *acpclient.Client) (acpAgentFeatures, error) {
	return initializeACPWithParams(ctx, client, initializeRemoteACPParams())
}

func initializeACPWithParams(ctx context.Context, client *acpclient.Client, params map[string]any) (acpAgentFeatures, error) {
	callCtx, cancel := context.WithTimeout(ctx, reconnectRequestTimeout)
	defer cancel()
	var result initializeACPResponse
	err := client.Call(callCtx, "initialize", params, &result)
	if err != nil {
		if errors.Is(err, io.EOF) {
			return acpAgentFeatures{}, errors.New("connection closed unexpectedly (EOF)")
		}
		return acpAgentFeatures{}, err
	}
	if result.ProtocolVersion != 1 {
		return acpAgentFeatures{}, fmt.Errorf("unsupported ACP v%d", result.ProtocolVersion)
	}
	return result.features(), nil
}

func projectSessions(current desktopstate.State, agentID string, remoteSessions []acpSession, defaultWorkspace string) desktopstate.State {
	previous := make(map[string]desktopstate.SessionState, len(current.Sessions))
	for _, session := range current.Sessions {
		if session.AgentID == agentID || session.AgentID == "" && agentID == ProtonmanAgentID {
			previous[session.ID] = session
		}
	}
	sessions := make([]desktopstate.SessionState, 0, len(remoteSessions)+len(current.Sessions))
	for _, session := range current.Sessions {
		if session.AgentID != agentID && !(session.AgentID == "" && agentID == ProtonmanAgentID) {
			sessions = append(sessions, session)
		}
	}
	for _, remote := range remoteSessions {
		if strings.TrimSpace(remote.ID) == "" {
			continue
		}
		session := previous[remote.ID]
		session.ID = remote.ID
		session.AgentID = agentID
		if updatedAt, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(remote.UpdatedAt)); err == nil && updatedAt.After(session.LastActivityAt) {
			session.LastActivityAt = updatedAt
		}
		previousTitle := session.Title
		session.Title = strings.TrimSpace(remote.Title)
		if session.Title == "" {
			session.Title = previousTitle
		}
		if session.Title == "" {
			session.Title = "Session " + shortID(remote.ID)
		}
		previousWorkspace := session.Workspace
		session.Workspace = strings.TrimSpace(remote.Cwd)
		if session.Workspace == "" {
			session.Workspace = previousWorkspace
		}
		if session.Workspace == "" {
			if proj, ok := projectByID(current, remote.WorkspaceKey); ok && len(proj.Folders) > 0 {
				session.Workspace = proj.Folders[0].Path
			}
		}
		if session.Workspace == "" && defaultWorkspace != "" {
			wsKey := sessionWorkspaceKey(defaultWorkspace)
			remoteKey := strings.TrimSpace(remote.WorkspaceKey)
			if remoteKey == "" {
				if parts := strings.Split(remote.ID, "-"); len(parts) >= 2 && len(parts[1]) == 16 && isHexString(parts[1]) {
					remoteKey = parts[1]
				}
			}
			if remoteKey == "" || remoteKey == wsKey || remoteKey == "workspace:"+defaultWorkspace {
				session.Workspace = defaultWorkspace
			}
		}
		if len(remote.AdditionalDirectories) > 0 {
			session.AdditionalDirectories = slices.Clone(remote.AdditionalDirectories)
		}
		previousWorkspaceKey := session.WorkspaceKey
		session.WorkspaceKey = strings.TrimSpace(remote.WorkspaceKey)
		if session.WorkspaceKey == "" {
			session.WorkspaceKey = previousWorkspaceKey
		}
		if session.WorkspaceKey == "" {
			session.WorkspaceKey = workspaceKey(session.Workspace, remote.ID)
		}
		previousWorkspaceName := session.WorkspaceName
		session.WorkspaceName = strings.TrimSpace(remote.WorkspaceName)
		if session.WorkspaceName == "" {
			session.WorkspaceName = previousWorkspaceName
		}
		if session.WorkspaceName == "" {
			session.WorkspaceName = workspaceName(session.Workspace, remote.ID)
		}
		if isSSHAgent(agentID) {
			session.ProjectID = projectIDForAgent(agentID, session.Workspace, remote.ID)
		} else {
			session.ProjectID = session.WorkspaceKey
		}
		if session.Status == "" {
			session.Status = desktopstate.TaskIdle
		}
		sessions = append(sessions, session)
	}

	next := desktopstate.Reduce(current, desktopstate.Event{
		Kind:     desktopstate.EventSessionsReplaced,
		Sessions: sessions,
	})
	next.Projects = deriveProjectsPreserving(current.Projects, sessions)
	if next.ActiveSessionID == "" && len(sessions) > 0 {
		next.ActiveSessionID = sessions[0].ID
		next.ActiveAgentID = sessions[0].AgentID
	}
	for _, session := range sessions {
		if session.ID == next.ActiveSessionID && (next.ActiveAgentID == "" || session.AgentID == next.ActiveAgentID) {
			next.ActiveProjectID = session.ProjectID
			break
		}
	}
	return next
}

func deriveProjects(sessions []desktopstate.SessionState) []desktopstate.ProjectState {
	return deriveProjectsPreserving(nil, sessions)
}

func deriveProjectsPreserving(previous []desktopstate.ProjectState, sessions []desktopstate.SessionState) []desktopstate.ProjectState {
	projects := make([]desktopstate.ProjectState, 0)
	projectIndex := make(map[string]int)
	for _, project := range previous {
		projectIndex[project.ID] = len(projects)
		projects = append(projects, project)
	}
	for _, session := range sessions {
		index, ok := projectIndex[session.ProjectID]
		if !ok {
			projects = append(projects, desktopstate.ProjectState{
				ID:             session.ProjectID,
				Name:           session.WorkspaceName,
				WorkspaceKey:   firstNonEmpty(session.WorkspaceKey, session.ProjectID),
				DefaultAgentID: session.AgentID,
			})
			index = len(projects) - 1
			projectIndex[session.ProjectID] = index
		}
		project := &projects[index]
		if project.Name == "" {
			project.Name = session.WorkspaceName
		}
		if project.WorkspaceKey == "" {
			project.WorkspaceKey = firstNonEmpty(session.WorkspaceKey, session.ProjectID)
		}
		if session.Workspace != "" && !slices.ContainsFunc(project.Folders, func(folder desktopstate.ProjectFolder) bool {
			return folder.Path == session.Workspace
		}) {
			primary := len(project.Folders) == 0
			label := "Folder"
			if primary {
				label = "Workspace"
			}
			project.Folders = append(project.Folders, desktopstate.ProjectFolder{
				Path:    session.Workspace,
				Primary: primary,
				Label:   label,
			})
		}
		if session.AgentID != "" && !slices.Contains(project.AgentIDs, session.AgentID) {
			project.AgentIDs = append(project.AgentIDs, session.AgentID)
		}
		if project.DefaultAgentID == "" {
			project.DefaultAgentID = session.AgentID
		}
	}
	liveProjects := projects[:0]
	for _, project := range projects {
		if len(project.Folders) > 0 || project.DefaultAgentID != "" || len(project.AgentIDs) > 0 {
			liveProjects = append(liveProjects, project)
		}
	}
	projects = liveProjects
	for index := range projects {
		slices.Sort(projects[index].AgentIDs)
	}
	slices.SortFunc(projects, func(left, right desktopstate.ProjectState) int {
		if compared := strings.Compare(left.Name, right.Name); compared != 0 {
			return compared
		}
		return strings.Compare(left.ID, right.ID)
	})
	return projects
}

func addLocalSession(state desktopstate.State, sessionID, workspace, agentID string) desktopstate.State {
	next := desktopstate.CloneState(state)
	for _, session := range next.Sessions {
		if session.ID == sessionID && session.AgentID == agentID {
			return next
		}
	}
	workspace = strings.TrimSpace(workspace)
	next.Sessions = append(next.Sessions, desktopstate.SessionState{
		ID:             sessionID,
		AgentID:        agentID,
		ProjectID:      projectIDForAgent(agentID, workspace, sessionID),
		Title:          "Session " + shortID(sessionID),
		Workspace:      workspace,
		WorkspaceKey:   workspaceKey(workspace, sessionID),
		WorkspaceName:  workspaceName(workspace, sessionID),
		LastActivityAt: time.Now().UTC(),
		Status:         desktopstate.TaskIdle,
	})
	next.Projects = deriveProjectsPreserving(next.Projects, next.Sessions)
	return next
}

// workspaceCandidates returns the active project's configured folder paths.
// Callers snapshot these strings under the controller lock and resolve them
// outside it, because resolution performs filesystem I/O.
func workspaceCandidates(state desktopstate.State, projectID string) []string {
	for _, project := range state.Projects {
		if project.ID != projectID {
			continue
		}
		candidates := make([]string, 0, len(project.Folders))
		for _, folder := range project.Folders {
			if path := strings.TrimSpace(folder.Path); path != "" {
				candidates = append(candidates, path)
			}
		}
		return candidates
	}
	return nil
}

// resolveSessionWorkspace returns the first candidate that still exists, the
// environment override, or the process working directory. It performs filesystem
// I/O and must never be called while holding c.mu.
func resolveSessionWorkspace(candidates []string) (string, error) {
	if override := strings.TrimSpace(os.Getenv("PROTONMAN_GIO_WORKSPACE")); override != "" {
		return existingWorkspaceDirectory(override)
	}
	if len(candidates) == 0 {
		workingDirectory, err := os.Getwd()
		if err != nil {
			return "", err
		}
		candidates = []string{workingDirectory}
	}
	for _, candidate := range candidates {
		if absolute, err := existingWorkspaceDirectory(candidate); err == nil {
			return absolute, nil
		}
	}
	return "", errors.New("choose an existing workspace directory")
}

func newSessionWorkspace(state desktopstate.State) (string, error) {
	project, ok := projectByID(state, state.ActiveProjectID)
	project.Folders = slices.Clone(project.Folders)
	return newSessionWorkspaceForProject(project, ok)
}

// additionalDirectories resolves the project's remaining folders, excluding the
// primary workspace and stale or duplicate paths. It performs filesystem I/O and
// must never be called while holding c.mu.
func additionalDirectories(candidates []string, primary string) []string {
	primary = canonicalWorkspacePath(primary)
	directories := make([]string, 0, 2)
	for _, folder := range candidates {
		candidate := strings.TrimSpace(folder)
		if candidate == "" {
			continue
		}
		// Only directories that still exist are worth authorizing; a stale
		// folder would make the child fail the whole session registration.
		resolved, err := existingWorkspaceDirectory(candidate)
		if err != nil {
			continue
		}
		if resolved == primary || slices.Contains(directories, resolved) {
			continue
		}
		directories = append(directories, resolved)
	}
	return directories
}

func projectByID(state desktopstate.State, projectID string) (desktopstate.ProjectState, bool) {
	return desktopstate.ProjectByID(state, projectID)
}

func cloneProjectStates(projects []desktopstate.ProjectState) []desktopstate.ProjectState {
	out := slices.Clone(projects)
	for index := range out {
		out[index].Folders = slices.Clone(out[index].Folders)
		out[index].AgentIDs = slices.Clone(out[index].AgentIDs)
	}
	return out
}

func existingWorkspaceDirectory(candidate string) (string, error) {
	absolute, err := filepath.Abs(strings.TrimSpace(candidate))
	if err != nil {
		return "", err
	}
	// Match workspace.New: the child's session registry canonicalizes through
	// EvalSymlinks, so the desktop must key on the resolved form too. Otherwise
	// macOS /var -> /private/var aliases hash differently on each side and the
	// child rejects resume with "belongs to another workspace".
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	absolute = filepath.Clean(resolved)
	info, err := os.Stat(absolute)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("workspace path is not a directory")
	}
	return absolute, nil
}

func canonicalWorkspacePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(path)
}

func workspaceKey(workspace, sessionID string) string {
	if workspace = strings.TrimSpace(workspace); workspace != "" {
		return "workspace:" + canonicalWorkspacePath(workspace)
	}
	return "session:" + sessionID
}

func workspaceName(workspace, sessionID string) string {
	if workspace = strings.TrimSpace(workspace); workspace != "" {
		return filepath.Base(filepath.Clean(workspace))
	}
	return "Session " + shortID(sessionID)
}

func sessionWorkspaceKey(workDir string) string {
	workDir = strings.TrimSpace(workDir)
	if workDir == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(filepath.Clean(workDir)))
	return hex.EncodeToString(digest[:8])
}

func sessionWorkspaceKeyFromSession(session desktopstate.SessionState) string {
	key := strings.TrimSpace(session.WorkspaceKey)
	if len(key) == 16 && isHexString(key) {
		return key
	}
	if strings.HasPrefix(session.ID, "workspace-") {
		parts := strings.Split(session.ID, "-")
		if len(parts) >= 2 && len(parts[1]) == 16 && isHexString(parts[1]) {
			return parts[1]
		}
	}
	return ""
}

func isHexString(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func resolveACPBinary() string {
	executable, _ := os.Executable()
	return resolveACPBinaryFor(os.Getenv("PROTONMAN_BINARY"), executable, func(path string) bool {
		info, err := os.Stat(path)
		return err == nil && !info.IsDir()
	})
}

func resolveACPBinaryFor(override, executable string, isFile func(string) bool) string {
	if override = strings.TrimSpace(override); override != "" {
		return override
	}
	if executable = strings.TrimSpace(executable); executable != "" && isFile != nil {
		candidate := filepath.Join(filepath.Dir(executable), "libexec", "protonman")
		if isFile(candidate) {
			return candidate
		}
		sibling := filepath.Join(filepath.Dir(executable), "protonman")
		if isFile(sibling) {
			return sibling
		}
	}
	return "protonman"
}

func isACPMethodNotFound(err error) bool {
	if err == nil {
		return false
	}
	var rpcError *acpclient.RPCError
	if errors.As(err, &rpcError) && rpcError.Code == -32601 {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "-32601") || strings.Contains(msg, "method not found")
}

func waitForReconnect(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func nextReconnectDelay(delay time.Duration) time.Duration {
	delay *= 2
	if delay > reconnectMaxDelay {
		return reconnectMaxDelay
	}
	return delay
}

func compactError(err error) string {
	message := strings.TrimSpace(err.Error())
	runes := []rune(message)
	if len(runes) <= 120 {
		return message
	}
	return string(runes[:117]) + "…"
}

// promptFailurePresentation is the user-facing copy for a failed prompt. When
// empty, Title preserves the compact legacy status-card layout.
type promptFailurePresentation struct {
	Title      string
	Text       string
	Status     string
	StatusLine string
}

// describePromptFailure maps provider/ACP failures onto clean timeline copy.
// Rate-limit and usage-limit errors otherwise arrive wrapped in ACP transport
// text and raw provider payloads, which are too noisy for the conversation card.
func describePromptFailure(err error) promptFailurePresentation {
	if err == nil {
		return promptFailurePresentation{Text: "Prompt failed: unknown error", StatusLine: "Prompt failed · unknown error"}
	}
	if notice, ok := failure.ClassifyRateLimit(err.Error()); ok {
		return promptFailurePresentation{
			Title:      notice.Title,
			Text:       notice.Message,
			Status:     "failed",
			StatusLine: "Prompt failed · " + notice.Title,
		}
	}
	return promptFailurePresentation{
		Text:       "Prompt failed: " + promptFailureDetail(err),
		StatusLine: "Prompt failed · " + compactError(err) + promptFailureHint(err),
	}
}

// promptFailureDetail keeps the full ACP error (including code and server
// detail) in the transcript timeline, where space is less constrained than the
// top-bar status pill.
func promptFailureDetail(err error) string {
	var rpcErr *acpclient.RPCError
	if !errors.As(err, &rpcErr) {
		return strings.TrimSpace(err.Error())
	}
	detail := strings.TrimSpace(rpcErr.Error())
	if len([]rune(detail)) > 500 {
		detail = string([]rune(detail)[:497]) + "…"
	}
	return detail
}

// promptFailureHint appends a short actionable hint for failures the user can
// resolve (re-auth, missing runtime, busy session).
func promptFailureHint(err error) string {
	if isACPReauthenticationRequired(err) {
		return " · sign in again, then resend"
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "session is busy") || strings.Contains(message, "already running"):
		return " · wait for the active turn or stop it first"
	case strings.Contains(message, "no such session"), strings.Contains(message, "session not found"):
		return " · reload the session list, then resend"
	default:
		return ""
	}
}

func shortID(id string) string {
	runes := []rune(id)
	if len(runes) <= 8 {
		return id
	}
	return string(runes[:8])
}

func (c *controller) isCurrentClient(client *acpclient.Client) bool {
	return c.agentIDForClientLocked(client) != ""
}

func (c *controller) clientCurrentCompat(agentID string, client *acpclient.Client) bool {
	if client == nil {
		return false
	}
	if strings.TrimSpace(agentID) == "" {
		return c.isCurrentClient(client)
	}
	return c.clientForAgentLocked(agentID) == client
}

func equalSubagentStates(a, b []desktopstate.SubagentState) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Profile != b[i].Profile || a[i].Task != b[i].Task ||
			a[i].Summary != b[i].Summary || a[i].Status != b[i].Status || !slices.Equal(a[i].Steps, b[i].Steps) {
			return false
		}
	}
	return true
}

func cloneSubagentStates(items []desktopstate.SubagentState) []desktopstate.SubagentState {
	if items == nil {
		return nil
	}
	out := slices.Clone(items)
	for i := range out {
		out[i].Steps = slices.Clone(out[i].Steps)
	}
	return out
}
