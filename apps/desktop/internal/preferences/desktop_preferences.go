package preferences

import (
	"context"
	"slices"
	"strings"
	"sync"
)

// DesktopRightBarState is the per-session layout persistence for the right
// activity bar. Zero values mean a fresh, closed bar with expanded sections;
// UserClosed distinguishes an explicit close from a session that never opened.
type DesktopRightBarState struct {
	Open               bool     `json:"open,omitempty"`
	WidthDp            float32  `json:"widthDp,omitempty"`
	ViewMode           string   `json:"viewMode,omitempty"`
	ToolsFilter        string   `json:"toolsFilter,omitempty"`
	InspectorTab       int      `json:"inspectorTab,omitempty"`
	ToolsCollapsed     bool     `json:"toolsCollapsed,omitempty"`
	TerminalCollapsed  bool     `json:"terminalCollapsed,omitempty"`
	InspectorCollapsed bool     `json:"inspectorCollapsed,omitempty"`
	ToolsHidden        bool     `json:"toolsHidden,omitempty"`
	TerminalHidden     bool     `json:"terminalHidden,omitempty"`
	InspectorHidden    bool     `json:"inspectorHidden,omitempty"`
	ActiveTerminalID   string   `json:"activeTerminalId,omitempty"`
	ExpandedToolIDs    []string `json:"expandedToolIds,omitempty"`
	ToolActivitySeen   bool     `json:"toolActivitySeen,omitempty"`
	UserClosed         bool     `json:"userClosed,omitempty"`
}

// RightBar persistence bounds keep the desktop preference document small even
// across long-lived workspaces with many sessions and expanded tool rows.
const (
	maxPersistedRightBarSessions = 128
	maxPersistedExpandedTools    = 64
	maxPersistedExpandedProjects = 64
	maxPersistedIDBytes          = 128
)

// NormalizeDesktopRightBarState bounds, validates, and clones a right bar state
// before it is persisted or returned to a caller.
func NormalizeDesktopRightBarState(state DesktopRightBarState) DesktopRightBarState {
	switch strings.ToLower(strings.TrimSpace(state.ViewMode)) {
	case "tools", "terminal", "inspector":
		state.ViewMode = strings.ToLower(strings.TrimSpace(state.ViewMode))
	default:
		state.ViewMode = "overview"
	}
	switch strings.ToLower(strings.TrimSpace(state.ToolsFilter)) {
	case "running", "failed":
		state.ToolsFilter = strings.ToLower(strings.TrimSpace(state.ToolsFilter))
	default:
		state.ToolsFilter = "all"
	}
	state.InspectorTab = max(0, min(state.InspectorTab, 2))
	if state.WidthDp < 0 || state.WidthDp != state.WidthDp {
		state.WidthDp = 0
	}
	if state.WidthDp > 800 {
		state.WidthDp = 800
	}
	state.ActiveTerminalID = strings.TrimSpace(state.ActiveTerminalID)
	if len(state.ActiveTerminalID) > maxPersistedIDBytes {
		state.ActiveTerminalID = state.ActiveTerminalID[:maxPersistedIDBytes]
	}
	expanded := make([]string, 0, min(len(state.ExpandedToolIDs), maxPersistedExpandedTools))
	seen := make(map[string]struct{}, cap(expanded))
	for _, id := range state.ExpandedToolIDs {
		id = strings.TrimSpace(id)
		if id == "" || len(id) > maxPersistedIDBytes {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		expanded = append(expanded, id)
		if len(expanded) == maxPersistedExpandedTools {
			break
		}
	}
	state.ExpandedToolIDs = expanded
	if state.Open {
		state.UserClosed = false
	}
	return state
}

// ACPAgentConfig persists user configuration for built-in and custom CLI ACP
// agents (without storing credentials).
type ACPAgentConfig struct {
	ID                  string   `json:"id"`
	DisplayName         string   `json:"displayName,omitempty"`
	Command             string   `json:"command,omitempty"`
	Args                []string `json:"args,omitempty"`
	Env                 []string `json:"env,omitempty"`
	Enabled             bool     `json:"enabled"`
	AutoStart           bool     `json:"autoStart,omitempty"`
	PreferredAuthMethod string   `json:"preferredAuthMethod,omitempty"`
	Custom              bool     `json:"custom,omitempty"`
}

// DesktopUpdatesPreferences persists user preferences for desktop OTA updates.
type DesktopUpdatesPreferences struct {
	AutoCheck      *bool  `json:"autoCheck,omitempty"`
	AutoDownload   bool   `json:"autoDownload,omitempty"`
	Channel        string `json:"channel,omitempty"`
	SkippedVersion string `json:"skippedVersion,omitempty"`
	LastCheckedAt  string `json:"lastCheckedAt,omitempty"`
	LastETag       string `json:"lastETag,omitempty"`
}

// DesktopPreferencesState holds desktop UI preferences such as pinned sessions,
// custom session titles, active sidebar filter mode, and CLI ACP agent configs.
type DesktopPreferencesState struct {
	PinnedSessions       []string                        `json:"pinnedSessions,omitempty"`
	ExpandedProjects     []string                        `json:"expandedProjects,omitempty"`
	ExpandedProjectsSet  bool                            `json:"expandedProjectsSet,omitempty"`
	CustomTitles         map[string]string               `json:"customTitles,omitempty"`
	FilterMode           string                          `json:"filterMode,omitempty"`
	Theme                string                          `json:"theme,omitempty"`
	AgentDefaultModels   map[string]string               `json:"agentDefaultModels,omitempty"`
	AgentAvailableModels map[string][]string             `json:"agentAvailableModels,omitempty"`
	AgentProfileModels   map[string]string               `json:"agentProfileModels,omitempty"`
	ACPAgents            []ACPAgentConfig                `json:"acpAgents,omitempty"`
	RightBar             map[string]DesktopRightBarState `json:"rightBar,omitempty"`
	Updates              DesktopUpdatesPreferences       `json:"updates,omitempty"`
}

func normalizeExpandedProjects(ids []string) []string {
	if len(ids) == 0 {
		return nil
	}
	out := make([]string, 0, min(len(ids), maxPersistedExpandedProjects))
	seen := make(map[string]struct{}, cap(out))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" || len(id) > maxPersistedIDBytes {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
		if len(out) >= maxPersistedExpandedProjects {
			break
		}
	}
	return out
}

// DesktopPreferencesRepository is the outbound port for persisting desktop preferences.
type DesktopPreferencesRepository interface {
	Load(context.Context) (DesktopPreferencesState, error)
	Save(context.Context, DesktopPreferencesState) error
}

// DesktopPreferences provides thread-safe in-memory caching and persistent updates
// for desktop client preferences.
type DesktopPreferences struct {
	repository DesktopPreferencesRepository
	mu         sync.RWMutex
	saveMu     sync.Mutex
	state      DesktopPreferencesState
	loaded     bool
}

func NewDesktopPreferences(repository DesktopPreferencesRepository) *DesktopPreferences {
	return &DesktopPreferences{
		repository: repository,
		state: DesktopPreferencesState{
			PinnedSessions:       make([]string, 0),
			CustomTitles:         make(map[string]string),
			FilterMode:           "all",
			Theme:                "system",
			AgentDefaultModels:   make(map[string]string),
			AgentAvailableModels: make(map[string][]string),
			AgentProfileModels:   make(map[string]string),
			RightBar:             make(map[string]DesktopRightBarState),
		},
	}
}

func (p *DesktopPreferences) Available() bool {
	return p != nil && p.repository != nil
}

// Load ensures preferences are loaded from the repository into memory.
func (p *DesktopPreferences) Load(ctx context.Context) (DesktopPreferencesState, error) {
	if p == nil {
		return DesktopPreferencesState{}, nil
	}
	p.saveMu.Lock()
	defer p.saveMu.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.loaded || p.repository == nil {
		return p.cloneStateLocked(), nil
	}
	state, err := p.repository.Load(ctx)
	if err != nil {
		return p.cloneStateLocked(), err
	}
	if state.CustomTitles == nil {
		state.CustomTitles = make(map[string]string)
	}
	if state.AgentDefaultModels == nil {
		state.AgentDefaultModels = make(map[string]string)
	}
	if state.FilterMode == "" {
		state.FilterMode = "all"
	}
	state.ExpandedProjects = normalizeExpandedProjects(state.ExpandedProjects)
	if state.RightBar == nil {
		state.RightBar = make(map[string]DesktopRightBarState)
	} else {
		normalized := make(map[string]DesktopRightBarState, min(len(state.RightBar), maxPersistedRightBarSessions))
		keys := make([]string, 0, len(state.RightBar))
		for key := range state.RightBar {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		if len(keys) > maxPersistedRightBarSessions {
			keys = keys[len(keys)-maxPersistedRightBarSessions:]
		}
		for _, key := range keys {
			key = strings.TrimSpace(key)
			if key == "" || len(key) > 256 {
				continue
			}
			normalized[key] = NormalizeDesktopRightBarState(state.RightBar[key])
		}
		state.RightBar = normalized
	}
	p.state = state
	p.loaded = true
	return p.cloneStateLocked(), nil
}

// Snapshot returns the current in-memory preferences without blocking on I/O.
func (p *DesktopPreferences) Snapshot() DesktopPreferencesState {
	if p == nil {
		return DesktopPreferencesState{}
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.cloneStateLocked()
}

func (p *DesktopPreferences) save(ctx context.Context) error {
	p.saveMu.Lock()
	defer p.saveMu.Unlock()
	if p.repository == nil {
		return nil
	}
	return p.repository.Save(ctx, p.Snapshot())
}

// TogglePin toggles the pinned status of a session and saves the change.
func (p *DesktopPreferences) TogglePin(ctx context.Context, sessionID string) (bool, error) {
	if p == nil {
		return false, nil
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return false, nil
	}

	p.mu.Lock()
	var pinned bool
	idx := slices.Index(p.state.PinnedSessions, sessionID)
	if idx >= 0 {
		p.state.PinnedSessions = slices.Delete(p.state.PinnedSessions, idx, idx+1)
		pinned = false
	} else {
		p.state.PinnedSessions = append(p.state.PinnedSessions, sessionID)
		pinned = true
	}
	p.mu.Unlock()

	return pinned, p.save(ctx)
}

// SetCustomTitle updates or deletes a custom title for a session and saves the change.
func (p *DesktopPreferences) SetCustomTitle(ctx context.Context, sessionID, title string) error {
	if p == nil {
		return nil
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil
	}
	title = strings.TrimSpace(title)

	p.mu.Lock()
	if p.state.CustomTitles == nil {
		p.state.CustomTitles = make(map[string]string)
	}
	if title == "" {
		delete(p.state.CustomTitles, sessionID)
	} else {
		p.state.CustomTitles[sessionID] = title
	}
	p.mu.Unlock()

	return p.save(ctx)
}

// SetExpandedProjects persists the set of expanded sidebar project IDs.
func (p *DesktopPreferences) SetExpandedProjects(ctx context.Context, ids []string) error {
	if p == nil {
		return nil
	}
	normalized := normalizeExpandedProjects(ids)

	p.mu.Lock()
	p.state.ExpandedProjects = normalized
	p.state.ExpandedProjectsSet = true
	p.mu.Unlock()

	return p.save(ctx)
}

// SetFilterMode updates the current filter mode (all, running, pinned) and saves the change.
func (p *DesktopPreferences) SetFilterMode(ctx context.Context, mode string) error {
	if p == nil {
		return nil
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "running" && mode != "pinned" {
		mode = "all"
	}

	p.mu.Lock()
	p.state.FilterMode = mode
	p.mu.Unlock()

	return p.save(ctx)
}

// SetTheme updates the UI theme (dark, light, slate-dark, slate-light) and saves the change.
func (p *DesktopPreferences) SetTheme(ctx context.Context, theme string) error {
	if p == nil {
		return nil
	}
	theme = strings.ToLower(strings.TrimSpace(theme))

	p.mu.Lock()
	p.state.Theme = theme
	p.mu.Unlock()

	return p.save(ctx)
}

// SetRightBarState persists the layout state for one session. The map is
// bounded and validated so malformed or stale entries cannot grow forever.
func (p *DesktopPreferences) SetRightBarState(ctx context.Context, sessionKey string, state DesktopRightBarState) error {
	if p == nil {
		return nil
	}
	sessionKey = strings.TrimSpace(sessionKey)
	if sessionKey == "" {
		return nil
	}
	if len(sessionKey) > 256 {
		sessionKey = sessionKey[:256]
	}
	state = NormalizeDesktopRightBarState(state)

	p.mu.Lock()
	if p.state.RightBar == nil {
		p.state.RightBar = make(map[string]DesktopRightBarState)
	}
	if _, exists := p.state.RightBar[sessionKey]; !exists && len(p.state.RightBar) >= maxPersistedRightBarSessions {
		keys := make([]string, 0, len(p.state.RightBar))
		for key := range p.state.RightBar {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for len(p.state.RightBar) >= maxPersistedRightBarSessions && len(keys) > 0 {
			delete(p.state.RightBar, keys[0])
			keys = keys[1:]
		}
	}
	p.state.RightBar[sessionKey] = state
	p.mu.Unlock()

	return p.save(ctx)
}

// RemoveSession cleans up any pinned state or custom title when a session is deleted.
func (p *DesktopPreferences) RemoveSession(ctx context.Context, sessionID string) error {
	if p == nil {
		return nil
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil
	}

	p.mu.Lock()
	changed := false
	if idx := slices.Index(p.state.PinnedSessions, sessionID); idx >= 0 {
		p.state.PinnedSessions = slices.Delete(p.state.PinnedSessions, idx, idx+1)
		changed = true
	}
	if p.state.CustomTitles != nil {
		if _, exists := p.state.CustomTitles[sessionID]; exists {
			delete(p.state.CustomTitles, sessionID)
			changed = true
		}
	}
	if p.state.RightBar != nil {
		if _, exists := p.state.RightBar[sessionID]; exists {
			delete(p.state.RightBar, sessionID)
			changed = true
		}
	}
	p.mu.Unlock()

	if !changed {
		return nil
	}
	return p.save(ctx)
}

// SetAgentDefaultModel updates or clears the preferred default model for an agent and saves the change.
func (p *DesktopPreferences) SetAgentDefaultModel(ctx context.Context, agentID, model string) error {
	if p == nil {
		return nil
	}
	agentID = strings.ToLower(strings.TrimSpace(agentID))
	model = strings.TrimSpace(model)
	if agentID == "" {
		return nil
	}

	p.mu.Lock()
	if model == "" {
		delete(p.state.AgentDefaultModels, agentID)
	} else {
		if p.state.AgentDefaultModels == nil {
			p.state.AgentDefaultModels = make(map[string]string)
		}
		p.state.AgentDefaultModels[agentID] = model
	}
	p.mu.Unlock()

	return p.save(ctx)
}

// SetAgentProfileModel updates or clears the preferred model override for a
// subagent profile running on an external ACP runtime.
func (p *DesktopPreferences) SetAgentProfileModel(ctx context.Context, profile, model string) error {
	if p == nil {
		return nil
	}
	profile = strings.ToLower(strings.TrimSpace(profile))
	model = strings.TrimSpace(model)
	if profile == "" {
		return nil
	}

	p.mu.Lock()
	if model == "" {
		delete(p.state.AgentProfileModels, profile)
	} else {
		if p.state.AgentProfileModels == nil {
			p.state.AgentProfileModels = make(map[string]string)
		}
		p.state.AgentProfileModels[profile] = model
	}
	p.mu.Unlock()

	return p.save(ctx)
}

// SetAgentAvailableModels updates the cached available models for an agent and saves the change.
func (p *DesktopPreferences) SetAgentAvailableModels(ctx context.Context, agentID string, models []string) error {
	if p == nil {
		return nil
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" || len(models) == 0 {
		return nil
	}

	p.mu.Lock()
	if p.state.AgentAvailableModels == nil {
		p.state.AgentAvailableModels = make(map[string][]string)
	}
	p.state.AgentAvailableModels[agentID] = slices.Clone(models)
	p.mu.Unlock()

	return p.save(ctx)
}

// SetACPAgents replaces the persisted CLI ACP agent configs and saves them.
func (p *DesktopPreferences) SetACPAgents(ctx context.Context, agents []ACPAgentConfig) error {
	if p == nil {
		return nil
	}
	const maxACPAgents = 32
	out := make([]ACPAgentConfig, 0, min(len(agents), maxACPAgents))
	seen := make(map[string]struct{}, len(agents))
	for _, raw := range agents {
		id := strings.ToLower(strings.TrimSpace(raw.ID))
		if id == "" || len(id) > maxPersistedIDBytes {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, ACPAgentConfig{
			ID:                  id,
			DisplayName:         strings.TrimSpace(raw.DisplayName),
			Command:             strings.TrimSpace(raw.Command),
			Args:                slices.Clone(raw.Args),
			Env:                 slices.Clone(raw.Env),
			Enabled:             raw.Enabled,
			AutoStart:           raw.AutoStart,
			PreferredAuthMethod: strings.TrimSpace(raw.PreferredAuthMethod),
			Custom:              raw.Custom,
		})
		if len(out) >= maxACPAgents {
			break
		}
	}
	p.mu.Lock()
	p.state.ACPAgents = out
	p.mu.Unlock()
	return p.save(ctx)
}

// SetUpdates persists desktop OTA update preferences and state metadata.
func (p *DesktopPreferences) SetUpdates(ctx context.Context, updates DesktopUpdatesPreferences) error {
	if p == nil {
		return nil
	}
	ch := strings.ToLower(strings.TrimSpace(updates.Channel))
	if ch != "prerelease" {
		ch = "stable"
	}
	updates.Channel = ch
	updates.SkippedVersion = strings.TrimSpace(updates.SkippedVersion)
	updates.LastCheckedAt = strings.TrimSpace(updates.LastCheckedAt)
	updates.LastETag = strings.TrimSpace(updates.LastETag)
	p.mu.Lock()
	p.state.Updates = updates
	p.mu.Unlock()
	return p.save(ctx)
}

func (p *DesktopPreferences) cloneStateLocked() DesktopPreferencesState {
	var autoCheckCopy *bool
	if p.state.Updates.AutoCheck != nil {
		v := *p.state.Updates.AutoCheck
		autoCheckCopy = &v
	}
	cloned := DesktopPreferencesState{
		PinnedSessions:       append([]string(nil), p.state.PinnedSessions...),
		ExpandedProjects:     normalizeExpandedProjects(p.state.ExpandedProjects),
		ExpandedProjectsSet:  p.state.ExpandedProjectsSet,
		CustomTitles:         make(map[string]string, len(p.state.CustomTitles)),
		FilterMode:           p.state.FilterMode,
		Theme:                p.state.Theme,
		AgentDefaultModels:   make(map[string]string, len(p.state.AgentDefaultModels)),
		AgentAvailableModels: make(map[string][]string, len(p.state.AgentAvailableModels)),
		AgentProfileModels:   make(map[string]string, len(p.state.AgentProfileModels)),
		ACPAgents:            make([]ACPAgentConfig, 0, len(p.state.ACPAgents)),
		RightBar:             make(map[string]DesktopRightBarState, len(p.state.RightBar)),
		Updates: DesktopUpdatesPreferences{
			AutoCheck:      autoCheckCopy,
			AutoDownload:   p.state.Updates.AutoDownload,
			Channel:        p.state.Updates.Channel,
			SkippedVersion: p.state.Updates.SkippedVersion,
			LastCheckedAt:  p.state.Updates.LastCheckedAt,
			LastETag:       p.state.Updates.LastETag,
		},
	}
	for _, a := range p.state.ACPAgents {
		cloned.ACPAgents = append(cloned.ACPAgents, ACPAgentConfig{
			ID:                  a.ID,
			DisplayName:         a.DisplayName,
			Command:             a.Command,
			Args:                slices.Clone(a.Args),
			Env:                 slices.Clone(a.Env),
			Enabled:             a.Enabled,
			AutoStart:           a.AutoStart,
			PreferredAuthMethod: a.PreferredAuthMethod,
			Custom:              a.Custom,
		})
	}
	for k, v := range p.state.CustomTitles {
		cloned.CustomTitles[k] = v
	}
	for k, v := range p.state.AgentDefaultModels {
		cloned.AgentDefaultModels[k] = v
	}
	for k, v := range p.state.AgentAvailableModels {
		cloned.AgentAvailableModels[k] = slices.Clone(v)
	}
	for k, v := range p.state.AgentProfileModels {
		cloned.AgentProfileModels[k] = v
	}
	for k, v := range p.state.RightBar {
		cloned.RightBar[k] = NormalizeDesktopRightBarState(v)
	}
	if cloned.FilterMode == "" {
		cloned.FilterMode = "all"
	}
	return cloned
}
