//go:build desktop_wails

package controller

import (
	"context"
	"errors"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshservice"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/updateservice"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
	"log"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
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
	ExpandedProjects              []string
	ExpandedProjectsSet           bool
	CustomTitles                  map[string]string
	FilterMode                    string
	Theme                         string
	AgentDefaultModels            map[string]string
	AgentAvailableModels          map[string][]string
	AgentModelsLoading            map[string]bool
	AgentModelsError              map[string]string
	AgentProfileModels            map[string]string
	Providers                     []desktopstate.ProviderState
	ActiveProvider                string
	ActiveModel                   string
	ProviderModels                map[string][]string
	ProviderModelsLoading         map[string]bool
	ProviderUpdating              bool
	ProviderError                 string
	RightBarStates                map[string]preferences.DesktopRightBarState
	ProjectSettingsError          string
	PermissionSettings            PermissionSettingsSnapshot
	PermissionSettingsLoaded      bool
	PermissionSettingsSaving      bool
	PermissionSettingsUnsupported bool
	PermissionSettingsError       string
	ProfileSettings               ProfileSettingsSnapshot
	ProfileSettingsLoaded         bool
	ProfileSettingsSaving         bool
	ProfileSettingsUnsupported    bool
	ProfileSettingsError          string
	SSHConnections                []SSHConnectionSnapshot
	CLIAgents                     []CLIAgentSnapshot
	SelectedAgentID               string
	Terminals                     []terminalservice.TerminalSnapshot
	TerminalActiveID              string
	TerminalError                 string
	Updates                       updateservice.Snapshot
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
	client       agentTransport
	features     acpAgentFeatures
	connection   ConnectionPhase
	// Multi-client registry: the local CLI agent plus one ACP client per
	// active SSH remote connection, keyed by agent identity.
	agentClients     map[string]agentTransport
	clientAgents     map[agentTransport]string
	agentFeatures    map[string]acpAgentFeatures
	agentConnections map[string]string
	cliAgents        map[string]*cliAgentRuntime
	cliAgentOrder    []string
	selectedAgentID  string
	status           string

	preferences                   *preferences.DesktopPreferences
	projectSettings               userstores.ProjectSettings
	projectSettingsValues         map[string]userstores.ProjectWorkspaceSettings
	projectSettingsError          string
	projectSettingsSaveMu         sync.Mutex
	permissionSettings            PermissionSettingsSnapshot
	permissionSettingsLoaded      bool
	permissionSettingsSaving      bool
	permissionSettingsUnsupported bool
	permissionSettingsError       string
	profileSettings               ProfileSettingsSnapshot
	profileSettingsLoaded         bool
	profileSettingsSaving         bool
	profileSettingsUnsupported    bool
	profileSettingsError          string
	sshConnections                *sshservice.SSHConnections
	updates                       *updateservice.Service
	rightBarStates                map[string]preferences.DesktopRightBarState
	worktreeBaseDir               string
	userTerminals                 *terminalservice.Terminals
	terminalActive                map[string]string
	terminalError                 string
	pinnedSessions                []string
	expandedProjects              []string
	expandedProjectsSet           bool
	customTitles                  map[string]string
	agentDefaultModels            map[string]string
	agentAvailableModels          map[string][]string
	agentModelsLoading            map[string]bool
	agentModelsError              map[string]string
	agentProfileModels            map[string]string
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
	delegatedRuns           map[string]*delegatedSubagentRun
	delegatedBySession      map[string]string
	meshSched               *meshScheduler
	meshCollectors          map[string]*meshTurnCollector
	compactionSummaries     map[string]compactionSummaryState
	servicesMu              sync.Mutex
	terminals               map[string]*desktopTerminal
	terminalSeq             atomic.Uint64
	contextRefresh          *sessionRefreshTracker
	memoryRefresh           *sessionRefreshTracker
	runtimeRefresh          *sessionRefreshTracker
	skillsRefresh           *sessionRefreshTracker
	runtimeMutation         string

	mcpIntegrations userstores.MCPIntegrations
	mcpMutation     bool
	mcpReconnect    bool
	mcpError        string

	authState            string
	authAccounts         []ACPAuthAccount
	authBusy             bool
	authProgress         string
	authError            string
	authSeq              uint64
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

func New(parent context.Context, onChange func(), integrations userstores.MCPIntegrations, prefs *preferences.DesktopPreferences, terminalServices ...*terminalservice.Terminals) *controller {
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
		preferences:             prefs,
		permissionSettings:      defaultPermissionSettingsSnapshot(),
		profileSettings:         defaultProfileSettingsSnapshot(),
		agentClients:            make(map[string]agentTransport),
		clientAgents:            make(map[agentTransport]string),
		agentFeatures:           make(map[string]acpAgentFeatures),
		agentConnections:        make(map[string]string),
		cliAgents:               make(map[string]*cliAgentRuntime),
		selectedAgentID:         ProtonmanAgentID,
		rightBarStates:          make(map[string]preferences.DesktopRightBarState),
		terminalActive:          make(map[string]string),
		pinnedSessions:          make([]string, 0),
		customTitles:            make(map[string]string),
		agentDefaultModels:      make(map[string]string),
		agentAvailableModels:    make(map[string][]string),
		agentModelsLoading:      make(map[string]bool),
		agentModelsError:        make(map[string]string),
		agentProfileModels:      make(map[string]string),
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
	if prefs != nil && prefs.Available() {
		instance.loadPreferences()
	}
	instance.mu.Lock()
	instance.ensureCLIAgentsLocked()
	instance.applyEnvACPAgentsLocked()
	instance.mu.Unlock()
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
	c.expandedProjects = slices.Clone(state.ExpandedProjects)
	c.expandedProjectsSet = state.ExpandedProjectsSet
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
	if len(state.AgentProfileModels) > 0 {
		c.agentProfileModels = make(map[string]string, len(state.AgentProfileModels))
		for k, v := range state.AgentProfileModels {
			c.agentProfileModels[k] = v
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
			c.rightBarStates = make(map[string]preferences.DesktopRightBarState, len(state.RightBar))
		}
		for key, value := range state.RightBar {
			c.rightBarStates[key] = preferences.NormalizeDesktopRightBarState(value)
		}
	}
	if len(state.ACPAgents) > 0 {
		c.applyAgentConfigsLocked(state.ACPAgents)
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

func cloneRightBarStates(src map[string]preferences.DesktopRightBarState) map[string]preferences.DesktopRightBarState {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]preferences.DesktopRightBarState, len(src))
	for key, value := range src {
		out[key] = preferences.NormalizeDesktopRightBarState(value)
	}
	return out
}

// SetRightBarState updates and persists the activity-bar layout for a session.
func (c *controller) SetRightBarState(agentID, sessionID string, state preferences.DesktopRightBarState) {
	if c == nil {
		return
	}
	state = preferences.NormalizeDesktopRightBarState(state)
	c.mu.Lock()
	session, ok := SessionByID(c.state, sessionID, agentID)
	if !ok {
		c.mu.Unlock()
		return
	}
	storageKey := desktopSessionStorageKey(c.state, session.Ref())
	if c.rightBarStates == nil {
		c.rightBarStates = make(map[string]preferences.DesktopRightBarState)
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
	clients := make([]agentTransport, 0, 1+len(c.agentClients))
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
	var localClient agentTransport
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
	for _, rt := range c.cliAgents {
		if rt != nil && rt.cancel != nil {
			rt.cancel()
			rt.cancel = nil
		}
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
	updatesSvc := c.updates
	c.updates = nil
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
	if updatesSvc != nil {
		updatesSvc.Close()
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
		ExpandedProjects:              slices.Clone(c.expandedProjects),
		ExpandedProjectsSet:           c.expandedProjectsSet,
		CustomTitles:                  cloneCustomTitles(c.customTitles),
		FilterMode:                    c.filterMode,
		Theme:                         c.theme,
		AgentDefaultModels:            make(map[string]string, len(c.agentDefaultModels)),
		AgentAvailableModels:          make(map[string][]string, len(c.agentAvailableModels)),
		AgentModelsLoading:            cloneBoolMap(c.agentModelsLoading),
		AgentModelsError:              cloneStringMap(c.agentModelsError),
		AgentProfileModels:            make(map[string]string, len(c.agentProfileModels)),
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
		ProfileSettings:               cloneProfileSettingsSnapshot(c.profileSettings),
		ProfileSettingsLoaded:         c.profileSettingsLoaded,
		ProfileSettingsSaving:         c.profileSettingsSaving,
		ProfileSettingsUnsupported:    c.profileSettingsUnsupported,
		ProfileSettingsError:          c.profileSettingsError,
		SSHConnections:                c.sshConnectionSnapshotsLocked(),
		CLIAgents:                     c.cliAgentSnapshotsLocked(),
		SelectedAgentID:               c.selectedAgentID,
		TerminalError:                 c.terminalError,
		TerminalActiveID:              c.terminalActive[activeStorageKey],
		Updates:                       c.updates.Snapshot(),
	}
	for agentID, model := range c.agentDefaultModels {
		snapshot.AgentDefaultModels[agentID] = model
	}
	for agentID, models := range c.agentAvailableModels {
		snapshot.AgentAvailableModels[agentID] = slices.Clone(models)
	}
	for profile, model := range c.agentProfileModels {
		snapshot.AgentProfileModels[profile] = model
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
			left.ToolKind == right.ToolKind &&
			left.RawInput == right.RawInput &&
			left.RawOutput == right.RawOutput &&
			len(left.Text) == len(right.Text) &&
			left.StartedAt.Equal(right.StartedAt) &&
			left.FinishedAt.Equal(right.FinishedAt) &&
			slices.Equal(left.Attachments, right.Attachments) &&
			slices.Equal(left.Locations, right.Locations)
	}
	return left.Kind == right.Kind &&
		left.ID == right.ID &&
		left.Title == right.Title &&
		left.Text == right.Text &&
		left.Status == right.Status &&
		left.Streaming == right.Streaming &&
		left.Rev == right.Rev &&
		left.Historical == right.Historical &&
		left.ToolKind == right.ToolKind &&
		left.RawInput == right.RawInput &&
		left.RawOutput == right.RawOutput &&
		left.StartedAt.Equal(right.StartedAt) &&
		left.FinishedAt.Equal(right.FinishedAt) &&
		slices.Equal(left.Attachments, right.Attachments) &&
		slices.Equal(left.Locations, right.Locations)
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
