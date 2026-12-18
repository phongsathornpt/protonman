//go:build desktop || desktop_gio

// Package sidebar owns the desktop sidebar's row projection, Gio state, and
// rendering. The shell supplies immutable frame snapshots, actions, and shared
// visual primitives at the layout boundary.
package sidebar

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"gioui.org/gesture"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

type RowKind uint8

const (
	SessionRow RowKind = iota
	PinnedHeaderRow
)

// Row is the render-ready sidebar representation of a session or the pinned
// section heading. The sidebar lists one flat session list scoped to the
// active project; search expands that scope across all projects.
type Row struct {
	Kind        RowKind
	ProjectID   string
	ProjectName string
	SessionID   string
	SessionKey  string
	AgentID     string
	Title       string
	Subtitle    string
	Status      string
	// StatusText is StatusLabel(Status) precomputed at row build: status is
	// part of the rows-cache identity, so it cannot go stale between rebuilds.
	StatusText     string
	SessionCount   int
	LastActivityAt time.Time
	Pinned         bool
	ShowProject    bool
	Nested         bool
}

type projectCacheEntry struct {
	id   string
	name string
}

type sessionCacheEntry struct {
	id             string
	key            string
	projectID      string
	projectName    string
	agentID        string
	title          string
	subtitle       string
	status         string
	lastActivityAt time.Time
}

type RowsCache struct {
	valid    bool
	revision uint64
	rows     []Row
	projects []projectCacheEntry
	sessions []sessionCacheEntry
	pinned   []string
}

type displayCache struct {
	valid            bool
	rows             []Row
	generation       uint64
	collapseRevision uint64
	query            string
	filterMode       string
	activeProjectID  string
	pinnedCollapsed  bool
}

// InteractionState stores transient navigation, rename, menu, and delete
// targets owned by the sidebar. Application actions remain callback-driven.
type InteractionState struct {
	EditingSessionID     string
	EditingAgentID       string
	DeletingSessionID    string
	DeletingAgentID      string
	DeletingSessionTitle string
	MenuSessionID        string
	MenuAgentID          string
	MenuSessionTitle     string
	MenuPinned           bool
}

// Model is the immutable input used to build the row projection.
type Model struct {
	State        desktopstate.State
	Pinned       []string
	CustomTitles map[string]string
	Revision     uint64

	// sessionSortAt maps session keys to their sort timestamps. This keeps
	// the active session in place when its activity updates, prevents
	// session positions from swapping when clicked, and allows non-active
	// sessions to re-sort when they receive background activity.
	sessionSortAt map[string]time.Time
}

// Snapshot is the immutable desktop state needed to render the sidebar.
type Snapshot struct {
	State           desktopstate.State
	PinnedSessions  []string
	CustomTitles    map[string]string
	FilterMode      string
	Revision        uint64
	Connection      string
	Status          string
	CreatingSession bool
	SessionsLoading bool
	SessionsError   string
}

// Actions are shell-owned application operations. The component decides when
// an interaction occurs; the shell supplies the operation that handles it.
type Actions struct {
	SelectSession   func(agentID, sessionID string)
	SelectProject   func(projectID string)
	NewSession      func()
	DeleteSession   func(agentID, sessionID string)
	RenameSession   func(agentID, sessionID, title string)
	TogglePin       func(agentID, sessionID string)
	SetFilterMode   func(mode string)
	RefreshSessions func()
	OpenSettings    func()
}

func withDefaultActions(actions Actions) Actions {
	if actions.SelectSession == nil {
		actions.SelectSession = func(string, string) {}
	}
	if actions.SelectProject == nil {
		actions.SelectProject = func(string) {}
	}
	if actions.NewSession == nil {
		actions.NewSession = func() {}
	}
	if actions.DeleteSession == nil {
		actions.DeleteSession = func(string, string) {}
	}
	if actions.RenameSession == nil {
		actions.RenameSession = func(string, string, string) {}
	}
	if actions.TogglePin == nil {
		actions.TogglePin = func(string, string) {}
	}
	if actions.SetFilterMode == nil {
		actions.SetFilterMode = func(string) {}
	}
	if actions.RefreshSessions == nil {
		actions.RefreshSessions = func() {}
	}
	if actions.OpenSettings == nil {
		actions.OpenSettings = func() {}
	}
	return actions
}

// Chrome is the shared uikit visual surface; the sidebar needs no extra
// domain-specific primitives.
type Chrome = uikit.Chrome

// ViewInput binds a frame snapshot and shell-provided actions/chrome for one
// layout pass.
type ViewInput struct {
	Snapshot Snapshot
	Actions  Actions
	Chrome   Chrome
	// Width optionally pins the sidebar allocation in dp. Zero keeps the
	// responsive default width.
	Width unit.Dp
	// WindowChromeHeight reserves a draggable top strip for host window chrome.
	// WindowControlsWidth keeps the leading area interactive for host controls.
	WindowChromeHeight       unit.Dp
	WindowControlsWidth      unit.Dp
	OnWindowTitleDoubleClick func()
}

// Component owns sidebar projection caches, Gio widgets, interaction state,
// and rendering-local caches.
type Component struct {
	rowsCache RowsCache
	// rowsGeneration advances only when Rows actually rebuilds (never on a
	// matches() hit). DisplayRows and SyncSessionButtons key on it instead of
	// the controller's global revision, which bumps on every streaming flush
	// regardless of sidebar-relevant change.
	rowsGeneration        uint64
	displayCache          displayCache
	activityLabelMemo     map[string]activityLabelMemo
	pinnedCollapsed       bool
	collapseRevision      uint64
	list                  layout.List
	projectMenuList       layout.List
	searchEditor          widget.Editor
	sessionButtons        map[string]*widget.Clickable
	menuButtons           map[string]*widget.Clickable
	pinButtons            map[string]*widget.Clickable
	projectMenuButtons    map[string]*widget.Clickable
	rowPointerTags        map[string]*rowPointerTag
	sessionButtonLive     map[string]struct{}
	projectMenuButtonLive map[string]struct{}
	projectOrder          []projectCacheEntry
	buttonGeneration      uint64
	buttonGenerationSet   bool
	pinnedButton          widget.Clickable
	toggleButton          widget.Clickable
	visible               bool
	interaction           InteractionState
	searchClearButton     widget.Clickable
	searchToggleButton    widget.Clickable
	clearFilterButton     widget.Clickable
	windowDragClick       gesture.Click
	newSessionButton      widget.Clickable
	emptyNewSessionButton widget.Clickable
	homeButton            widget.Clickable
	settingsButton        widget.Clickable
	filterButton          widget.Clickable
	filterOptionButtons   map[string]*widget.Clickable
	projectSwitcherButton widget.Clickable
	projectMenuOpen       bool
	filterMenuOpen        bool
	searchExpanded        bool
	sessionsLoadingSince  time.Time
	retryButton           widget.Clickable
	contextPointerTag     struct{}
	renameEditor          widget.Editor
	renameConfirm         widget.Clickable
	renameCancel          widget.Clickable
	actionMenuScrim       widget.Clickable
	actionMenuPin         widget.Clickable
	actionMenuRename      widget.Clickable
	actionMenuDelete      widget.Clickable
	deleteScrim           widget.Clickable
	deleteCancel          widget.Clickable
	deleteConfirm         widget.Clickable
	view                  ViewInput
	actionMenuTop         int
	sessionSortAt         map[string]time.Time
	lastKnownActivity     map[string]time.Time
	lastEnsuredSessionID  string
	transitions           map[string]*FloatTransition
}

type FloatTransition struct {
	Value     float32
	Target    float32
	StartTime time.Time
	FromValue float32
}

func New() *Component {
	return &Component{
		list:                  layout.List{Axis: layout.Vertical},
		projectMenuList:       layout.List{Axis: layout.Vertical},
		searchEditor:          widget.Editor{SingleLine: true, MaxLen: 128},
		sessionButtons:        make(map[string]*widget.Clickable),
		menuButtons:           make(map[string]*widget.Clickable),
		pinButtons:            make(map[string]*widget.Clickable),
		projectMenuButtons:    make(map[string]*widget.Clickable),
		rowPointerTags:        make(map[string]*rowPointerTag),
		filterOptionButtons:   make(map[string]*widget.Clickable),
		sessionButtonLive:     make(map[string]struct{}),
		projectMenuButtonLive: make(map[string]struct{}),
		sessionSortAt:         make(map[string]time.Time),
		lastKnownActivity:     make(map[string]time.Time),
		transitions:           make(map[string]*FloatTransition),
		visible:               true,
		renameEditor:          widget.Editor{SingleLine: true, MaxLen: 256},
	}
}

func (c *Component) SearchQuery() string { return c.searchEditor.Text() }

// SearchEditor returns the shared sidebar session filter editor.
func (c *Component) SearchEditor() *widget.Editor { return &c.searchEditor }

// CloseSearch clears the filter query and collapses the search input.
func (c *Component) CloseSearch() {
	c.searchEditor.SetText("")
	c.searchExpanded = false
}

func (c *Component) ScrollPosition() layout.Position { return c.list.Position }

func (c *Component) ScrollTo(index int) {
	c.list.Position = layout.Position{First: max(0, index)}
}

func (c *Component) PinnedButton() *widget.Clickable { return &c.pinnedButton }

func (c *Component) ToggleButton() *widget.Clickable { return &c.toggleButton }

func (c *Component) Visible() bool { return c.visible }

func (c *Component) SetVisible(visible bool) { c.visible = visible }

func (c *Component) ToggleVisible() { c.visible = !c.visible }

func (c *Component) SearchClearButton() *widget.Clickable { return &c.searchClearButton }

func (c *Component) SearchToggleButton() *widget.Clickable { return &c.searchToggleButton }

func (c *Component) SearchExpanded() bool { return c.searchExpanded }

func (c *Component) ClearFilterButton() *widget.Clickable { return &c.clearFilterButton }

func (c *Component) NewSessionButton() *widget.Clickable { return &c.newSessionButton }

func (c *Component) HomeButton() *widget.Clickable { return &c.homeButton }

func (c *Component) SettingsButton() *widget.Clickable { return &c.settingsButton }

func (c *Component) FilterButton() *widget.Clickable { return &c.filterButton }

func (c *Component) FilterMenuOpen() bool { return c.filterMenuOpen }

func (c *Component) FilterOptionButton(mode string) *widget.Clickable {
	mode = normalizeFilterMode(mode)
	if c.filterOptionButtons[mode] == nil {
		c.filterOptionButtons[mode] = new(widget.Clickable)
	}
	return c.filterOptionButtons[mode]
}

func (c *Component) ProjectSwitcherButton() *widget.Clickable { return &c.projectSwitcherButton }

func (c *Component) ProjectMenuOpen() bool { return c.projectMenuOpen }

func (c *Component) ProjectMenuButton(projectID string) *widget.Clickable {
	if c.projectMenuButtons[projectID] == nil {
		c.projectMenuButtons[projectID] = new(widget.Clickable)
	}
	return c.projectMenuButtons[projectID]
}

func (c *Component) RetryButton() *widget.Clickable { return &c.retryButton }

func (c *Component) RenameEditor() *widget.Editor { return &c.renameEditor }

func (c *Component) RenameConfirmButton() *widget.Clickable { return &c.renameConfirm }

func (c *Component) RenameCancelButton() *widget.Clickable { return &c.renameCancel }

func (c *Component) ActionMenuRenameButton() *widget.Clickable { return &c.actionMenuRename }

func (c *Component) ActionMenuDeleteButton() *widget.Clickable { return &c.actionMenuDelete }

func (c *Component) ActionMenuPinButton() *widget.Clickable { return &c.actionMenuPin }

func (c *Component) ActionMenuScrim() *widget.Clickable { return &c.actionMenuScrim }

func (c *Component) DeleteScrim() *widget.Clickable { return &c.deleteScrim }

func (c *Component) DeleteCancelButton() *widget.Clickable { return &c.deleteCancel }

func (c *Component) DeleteConfirmButton() *widget.Clickable { return &c.deleteConfirm }

func (c *Component) HasDeleteTarget() bool { return c.interaction.DeletingSessionID != "" }

func (c *Component) HasActionMenu() bool { return c.interaction.MenuSessionID != "" }

// BeginRename opens the inline title editor for a session row. Shell-level
// keyboard shortcuts call this so rename stays available without a pointer.
func (c *Component) BeginRename(gtx layout.Context, agentID, sessionID, title string) {
	if strings.TrimSpace(sessionID) == "" {
		return
	}
	c.closeActionMenu()
	c.projectMenuOpen = false
	c.filterMenuOpen = false
	c.interaction.EditingSessionID = sessionID
	c.interaction.EditingAgentID = agentID
	c.RenameEditor().SetText(title)
	c.RenameEditor().SetCaret(len(title), len(title))
	gtx.Execute(key.FocusCmd{Tag: c.RenameEditor()})
}

// EditingSessionID reports which session row is currently being renamed.
func (c *Component) EditingSessionID() string { return c.interaction.EditingSessionID }

// EditingAgentID reports the agent owning the session currently being renamed.
func (c *Component) EditingAgentID() string { return c.interaction.EditingAgentID }

// ClearRename exits inline session rename mode without saving.
func (c *Component) ClearRename() {
	c.interaction.EditingSessionID = ""
	c.interaction.EditingAgentID = ""
}

// RequestDelete opens the delete confirmation modal for a session row.
func (c *Component) RequestDelete(agentID, sessionID, title string) {
	if strings.TrimSpace(sessionID) == "" {
		return
	}
	c.closeActionMenu()
	c.interaction.DeletingSessionID = sessionID
	c.interaction.DeletingAgentID = agentID
	c.interaction.DeletingSessionTitle = title
}

func (c *Component) SessionButton(sessionKey string) *widget.Clickable {
	if c.sessionButtons[sessionKey] == nil {
		c.sessionButtons[sessionKey] = new(widget.Clickable)
	}
	return c.sessionButtons[sessionKey]
}

func (c *Component) PinButton(sessionID string, agentID ...string) *widget.Clickable {
	return c.actionButton(c.pinButtons, sessionID, agentID...)
}

func (c *Component) MenuButton(sessionID string, agentID ...string) *widget.Clickable {
	return c.actionButton(c.menuButtons, sessionID, agentID...)
}

// rowPointerTag marks one session row for secondary-button pointer input.
type rowPointerTag struct{}

func (c *Component) rowPointerTag(key string) *rowPointerTag {
	if c.rowPointerTags == nil {
		c.rowPointerTags = make(map[string]*rowPointerTag)
	}
	tag := c.rowPointerTags[key]
	if tag == nil {
		tag = &rowPointerTag{}
		c.rowPointerTags[key] = tag
	}
	return tag
}

func (c *Component) actionButton(buttons map[string]*widget.Clickable, sessionID string, agentIDs ...string) *widget.Clickable {
	key := sessionID
	if len(agentIDs) > 0 {
		key = SessionWidgetKey(sessionID, agentIDs[0])
	}
	if buttons[key] == nil {
		buttons[key] = new(widget.Clickable)
	}
	return buttons[key]
}

func (c *Component) HasPinButton(key string) bool { return c.pinButtons[key] != nil }

func (c *Component) HasMenuButton(key string) bool { return c.menuButtons[key] != nil }

func (c *Component) HasSessionButton(key string) bool { return c.sessionButtons[key] != nil }

func (c *Component) HasProjectMenuButton(projectID string) bool {
	return c.projectMenuButtons[projectID] != nil
}

// SyncSessionButtons reconciles button maps with the live session set. The
// generation token should come from RowsGeneration (post-Rows): it advances
// only when rows rebuild, so per-flush revision bumps skip the rebuild.
// A zero generation always syncs (no Rows call has happened yet).
func (c *Component) SyncSessionButtons(state desktopstate.State, generation uint64) {
	if generation != 0 && c.buttonGenerationSet && c.buttonGeneration == generation {
		return
	}
	clear(c.projectMenuButtonLive)
	for _, project := range state.Projects {
		c.projectMenuButtonLive[project.ID] = struct{}{}
		c.ProjectMenuButton(project.ID)
	}
	for projectID := range c.projectMenuButtons {
		if _, ok := c.projectMenuButtonLive[projectID]; !ok {
			delete(c.projectMenuButtons, projectID)
		}
	}
	clear(c.sessionButtonLive)
	for _, session := range state.Sessions {
		key := SessionWidgetKey(session.ID, session.AgentID)
		c.sessionButtonLive[key] = struct{}{}
		c.SessionButton(key)
		c.PinButton(key)
		c.MenuButton(key)
	}
	pruneButtons := func(buttons map[string]*widget.Clickable) {
		for key := range buttons {
			if _, ok := c.sessionButtonLive[key]; !ok {
				delete(buttons, key)
			}
		}
	}
	pruneButtons(c.sessionButtons)
	pruneButtons(c.pinButtons)
	pruneButtons(c.menuButtons)
	for key := range c.rowPointerTags {
		if _, ok := c.sessionButtonLive[key]; !ok {
			delete(c.rowPointerTags, key)
		}
	}
	for key := range c.activityLabelMemo {
		if _, ok := c.sessionButtonLive[key]; !ok {
			delete(c.activityLabelMemo, key)
		}
	}
	for key := range c.transitions {
		if strings.HasPrefix(key, "chip_") {
			continue
		}
		baseKey := strings.TrimPrefix(key, "hover:")
		baseKey = strings.TrimPrefix(baseKey, "active:")
		if _, ok := c.sessionButtonLive[baseKey]; !ok {
			delete(c.transitions, key)
		}
	}
	if generation != 0 {
		c.buttonGeneration = generation
		c.buttonGenerationSet = true
	}
}

// Transition smoothly interpolates a float value towards target over duration.
// It requests frame invalidation while animating and stops when target is reached.
func (c *Component) Transition(gtx layout.Context, key string, target float32, duration time.Duration) float32 {
	if c.transitions == nil {
		c.transitions = make(map[string]*FloatTransition)
	}
	t, ok := c.transitions[key]
	if !ok {
		c.transitions[key] = &FloatTransition{Value: target, Target: target, FromValue: target}
		return target
	}
	if gtx.Now.IsZero() || duration <= 0 {
		t.Value = target
		t.Target = target
		t.FromValue = target
		return target
	}
	if target != t.Target {
		t.FromValue = t.Value
		t.Target = target
		t.StartTime = gtx.Now
	}
	if t.Value == t.Target {
		return t.Value
	}
	if gtx.Now.Sub(t.StartTime) >= duration {
		t.Value = t.Target
		return t.Value
	}
	elapsed := float32(gtx.Now.Sub(t.StartTime)) / float32(duration)
	if elapsed < 0 {
		elapsed = 0
	} else if elapsed > 1 {
		elapsed = 1
	}
	progress := uikit.EaseOutCubic(elapsed)
	t.Value = t.FromValue + (t.Target-t.FromValue)*progress
	gtx.Execute(op.InvalidateCmd{})
	return t.Value
}

func SessionWidgetKey(sessionID string, agentID ...string) string {
	owner := ""
	if len(agentID) > 0 {
		owner = agentID[0]
	}
	return sessionRefStorageKey(desktopstate.SessionRef{AgentID: owner, SessionID: sessionID})
}

// EnsureVisible adjusts the scroll position so that the specified session is within view.
func (c *Component) EnsureVisible(sessionID string, rows []Row) {
	if sessionID == "" {
		return
	}
	targetIdx := -1
	for i, r := range rows {
		if r.Kind == SessionRow && r.SessionID == sessionID {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		return
	}
	if targetIdx < c.list.Position.First {
		c.list.Position.First = targetIdx
		c.list.Position.Offset = 0
		return
	}
	const estimatedVisible = 8
	if targetIdx >= c.list.Position.First+estimatedVisible {
		c.list.Position.First = max(0, targetIdx-estimatedVisible+1)
		c.list.Position.Offset = 0
	}
}

// Rows returns the cached sidebar row projection for model.
func (c *Component) Rows(model Model) []Row {
	// Hit check first: an unchanged revision means unchanged state (controller
	// contract), so the sort-at maintenance below would only re-derive what the
	// cached rows already encode — at O(sessions) string-key allocations per
	// frame. Maintenance runs on the miss path, before matches/buildRows.
	if model.Revision != 0 && c.rowsCache.valid && c.rowsCache.revision == model.Revision {
		c.projectOrder = c.rowsCache.projects
		return c.rowsCache.rows
	}
	if c.sessionSortAt == nil {
		c.sessionSortAt = make(map[string]time.Time)
		c.lastKnownActivity = make(map[string]time.Time)
	}
	liveKeys := make(map[string]struct{}, len(model.State.Sessions))
	for _, s := range model.State.Sessions {
		key := SessionWidgetKey(s.ID, s.AgentID)
		liveKeys[key] = struct{}{}
		prevActivity, known := c.lastKnownActivity[key]
		c.lastKnownActivity[key] = s.LastActivityAt

		if !known || c.sessionSortAt[key].IsZero() {
			c.sessionSortAt[key] = s.LastActivityAt
		} else if s.ID == model.State.ActiveSessionID && (model.State.ActiveAgentID == "" || s.AgentID == model.State.ActiveAgentID) {
			// Active session keeps its established sort timestamp so it does not
			// jump or shuffle under the cursor while prompting or typing.
		} else if !s.LastActivityAt.Equal(prevActivity) {
			// Non-active session received new activity: update sort timestamp so
			// it re-sorts by recency.
			c.sessionSortAt[key] = s.LastActivityAt
		}
	}
	for key := range c.sessionSortAt {
		if _, ok := liveKeys[key]; !ok {
			delete(c.sessionSortAt, key)
			delete(c.lastKnownActivity, key)
		}
	}
	if model.sessionSortAt == nil {
		model.sessionSortAt = c.sessionSortAt
	}

	if c.rowsCache.valid && c.rowsCache.matches(model) {
		c.rowsCache.revision = model.Revision
		c.projectOrder = c.rowsCache.projects
		return c.rowsCache.rows
	}
	c.rowsCache = BuildRows(model)
	c.rowsCache.revision = model.Revision
	c.projectOrder = c.rowsCache.projects
	c.rowsGeneration++
	return c.rowsCache.rows
}

// RowsGeneration returns the count of actual row rebuilds so far. It is the
// stable token DisplayRows/SyncSessionButtons consumers should gate on;
// unlike the controller revision it does not advance on streaming flushes
// that leave sidebar rows unchanged (matches() hits).
func (c *Component) RowsGeneration() uint64 {
	return c.rowsGeneration
}

// DisplayRows builds the active-project session list. Normal mode shows the
// Pinned section for the active project followed by remaining sessions in
// recency order. Search expands across every project; filters stay scoped to
// the active project unless a search query is present. The returned slice is
// reused while presentation inputs are unchanged.
func (c *Component) DisplayRows(rows []Row, query, filterMode, activeProjectID string) []Row {
	query = strings.ToLower(strings.TrimSpace(query))
	filterMode = normalizeFilterMode(filterMode)
	activeProjectID = strings.TrimSpace(activeProjectID)
	cache := &c.displayCache
	if cache.valid && cache.generation == c.rowsGeneration && cache.collapseRevision == c.collapseRevision &&
		cache.query == query && cache.filterMode == filterMode &&
		cache.activeProjectID == activeProjectID && cache.pinnedCollapsed == c.pinnedCollapsed {
		return cache.rows
	}

	searching := query != ""
	filtered := filterMode != "all"
	display := make([]Row, 0, len(rows)+1)
	if searching || filtered {
		for _, row := range rows {
			if row.Kind != SessionRow {
				continue
			}
			if searching {
				if !matchesQuery(row, query) || !matchesFilter(row, filterMode) {
					continue
				}
				row.ShowProject = true
			} else {
				if row.ProjectID != activeProjectID || !matchesFilter(row, filterMode) {
					continue
				}
				row.ShowProject = false
			}
			row.Nested = false
			display = append(display, row)
		}
	} else {
		pinned := make([]Row, 0)
		regular := make([]Row, 0, len(rows))
		for _, row := range rows {
			if row.Kind != SessionRow || row.ProjectID != activeProjectID {
				continue
			}
			row.ShowProject = false
			row.Nested = false
			if row.Pinned {
				pinned = append(pinned, row)
			} else {
				regular = append(regular, row)
			}
		}
		if len(pinned) > 0 {
			display = append(display, Row{Kind: PinnedHeaderRow, Title: "Pinned", SessionCount: len(pinned)})
			if !c.pinnedCollapsed {
				display = append(display, pinned...)
			}
		}
		display = append(display, regular...)
	}

	*cache = displayCache{
		valid: true, rows: display, generation: c.rowsGeneration,
		collapseRevision: c.collapseRevision, query: query,
		filterMode: filterMode, activeProjectID: activeProjectID,
		pinnedCollapsed: c.pinnedCollapsed,
	}
	return display
}

func (c *Component) PinnedCollapsed() bool { return c.pinnedCollapsed }

func (c *Component) SetPinnedCollapsed(collapsed bool) {
	if c.pinnedCollapsed != collapsed {
		c.pinnedCollapsed = collapsed
		c.collapseRevision++
	}
}

func (c *Component) TogglePinned() {
	c.pinnedCollapsed = !c.pinnedCollapsed
	c.collapseRevision++
}

// BuildRows derives the sidebar row projection for model. It is exposed for
// callers and tests that manage their own RowsCache lifecycle; callers holding
// a Component should normally use Rows instead.
func BuildRows(model Model) RowsCache {
	return buildRows(model)
}

func (cache RowsCache) Rows() []Row { return cache.rows }

func (cache RowsCache) Matches(model Model) bool { return cache.matches(model) }

func buildRows(model Model) RowsCache {
	state := model.State
	projectNames := make(map[string]string, len(state.Projects))
	projects := make([]projectCacheEntry, 0, len(state.Projects))
	for _, project := range state.Projects {
		projects = append(projects, projectCacheEntry{id: project.ID, name: project.Name})
		projectNames[project.ID] = project.Name
	}
	rows := make([]Row, 0, len(state.Sessions))
	sessions := make([]sessionCacheEntry, 0, len(state.Sessions))
	pinnedMap := make(map[string]bool, len(model.Pinned))
	for _, id := range model.Pinned {
		pinnedMap[id] = true
	}
	subtitleFor := func(agentID string) string {
		return "Protonman"
	}

	for _, session := range state.Sessions {
		storageKey := sessionRefStorageKey(session.Ref())
		title := strings.TrimSpace(session.Title)
		if custom := customTitle(model.CustomTitles, storageKey, session.ID); custom != "" {
			title = custom
		}
		if title == "" {
			title = "Untitled conversation"
		}
		pinned := pinnedMap[storageKey] || pinnedMap[session.ID]
		subtitle := subtitleFor(session.AgentID)
		projectName := projectNames[session.ProjectID]
		sessions = append(sessions, sessionCacheEntry{
			id: session.ID, key: storageKey, projectID: session.ProjectID, projectName: projectName,
			agentID: session.AgentID, title: title, subtitle: subtitle,
			status: string(session.Status), lastActivityAt: session.LastActivityAt,
		})
		rows = append(rows, Row{
			Kind: SessionRow, ProjectID: session.ProjectID, ProjectName: projectName,
			SessionID: session.ID, SessionKey: storageKey, AgentID: session.AgentID,
			Title: title, Subtitle: subtitle, Status: string(session.Status), StatusText: StatusLabel(string(session.Status)),
			LastActivityAt: session.LastActivityAt, Pinned: pinned,
		})
	}

	sortKey := func(row Row) time.Time {
		if model.sessionSortAt != nil {
			key := SessionWidgetKey(row.SessionID, row.AgentID)
			if t, ok := model.sessionSortAt[key]; ok {
				return t
			}
			if t, ok := model.sessionSortAt[row.SessionID]; ok {
				return t
			}
		}
		return row.LastActivityAt
	}
	sort.SliceStable(rows, func(i, j int) bool {
		left, right := sortKey(rows[i]), sortKey(rows[j])
		if left.IsZero() && !right.IsZero() {
			return false
		}
		if !left.IsZero() && right.IsZero() {
			return true
		}
		if !left.Equal(right) {
			return left.After(right)
		}
		if rows[i].SessionID != rows[j].SessionID {
			return rows[i].SessionID < rows[j].SessionID
		}
		return rows[i].AgentID < rows[j].AgentID
	})
	return RowsCache{
		valid:    true,
		rows:     rows,
		projects: projects,
		sessions: sessions,
		pinned:   slices.Clone(model.Pinned),
	}
}

func (cache RowsCache) matches(model Model) bool {
	if !slices.Equal(cache.pinned, model.Pinned) ||
		len(cache.projects) != len(model.State.Projects) || len(cache.sessions) != len(model.State.Sessions) {
		return false
	}
	for index, project := range model.State.Projects {
		cached := cache.projects[index]
		if cached.id != project.ID || cached.name != project.Name {
			return false
		}
	}
	displayNames := make(map[string]string)
	for index, session := range model.State.Sessions {
		cached := cache.sessions[index]
		storageKey := cached.key
		expectedTitle := strings.TrimSpace(session.Title)
		if custom := customTitle(model.CustomTitles, storageKey, session.ID); custom != "" {
			expectedTitle = custom
		}
		if expectedTitle == "" {
			expectedTitle = "Untitled conversation"
		}
		subtitle, ok := displayNames[session.AgentID]
		if !ok {
			subtitle = "Protonman"
			displayNames[session.AgentID] = subtitle
		}
		if cached.id != session.ID || cached.projectID != session.ProjectID || cached.agentID != session.AgentID ||
			cached.title != expectedTitle || cached.subtitle != subtitle || cached.status != string(session.Status) ||
			!cached.lastActivityAt.Equal(session.LastActivityAt) {
			return false
		}
	}
	return true
}

func normalizeFilterMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "pinned":
		return "pinned"
	case "running":
		return "running"
	default:
		return "all"
	}
}

func matchesFilter(row Row, filterMode string) bool {
	switch normalizeFilterMode(filterMode) {
	case "running":
		status := strings.ToLower(row.Status)
		return strings.Contains(status, "running") || strings.Contains(status, "queued") ||
			strings.Contains(status, "waiting") || strings.Contains(status, "permission") || strings.Contains(status, "approval")
	case "pinned":
		return row.Pinned
	default:
		return true
	}
}

func matchesQuery(row Row, query string) bool {
	if query == "" {
		return true
	}
	return strings.Contains(strings.ToLower(row.Title), query) ||
		strings.Contains(strings.ToLower(row.Subtitle), query) ||
		strings.Contains(strings.ToLower(row.ProjectName), query) ||
		strings.Contains(strings.ToLower(row.SessionID), query) ||
		strings.Contains(strings.ToLower(row.ProjectID), query)
}

// activeProjectID resolves the project whose sessions the sidebar lists. An
// explicit selection wins; otherwise it follows the active session, then the
// first known project.
func activeProjectID(state desktopstate.State) string {
	if id := strings.TrimSpace(state.ActiveProjectID); id != "" {
		return id
	}
	if state.ActiveSessionID != "" {
		for _, session := range state.Sessions {
			if session.ID == state.ActiveSessionID {
				return session.ProjectID
			}
		}
	}
	if len(state.Projects) > 0 {
		return state.Projects[0].ID
	}
	return ""
}

func projectByID(state desktopstate.State, projectID string) (desktopstate.ProjectState, bool) {
	for _, project := range state.Projects {
		if project.ID == projectID {
			return project, true
		}
	}
	return desktopstate.ProjectState{}, false
}

func projectSessionCount(state desktopstate.State, projectID string) int {
	count := 0
	for _, session := range state.Sessions {
		if session.ProjectID == projectID {
			count++
		}
	}
	return count
}

func projectWorkspacePath(project desktopstate.ProjectState) string {
	for _, folder := range project.Folders {
		if path := strings.TrimSpace(folder.Path); path != "" {
			return compactWorkspacePath(path)
		}
	}
	return "No workspace folder"
}

func compactWorkspacePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return "No workspace folder"
	}
	home := strings.TrimSpace(os.Getenv("HOME"))
	if home == "" {
		if resolved, err := os.UserHomeDir(); err == nil {
			home = resolved
		}
	}
	home = strings.TrimRight(home, string(filepath.Separator))
	if home == "" {
		return path
	}
	if path == home {
		return "~"
	}
	prefix := home + string(filepath.Separator)
	if strings.HasPrefix(path, prefix) {
		return "~" + string(filepath.Separator) + strings.TrimPrefix(path, prefix)
	}
	return path
}

// customTitle resolves a user-assigned session title, preferring the
// agent-scoped storage key and falling back to the bare session ID.
func customTitle(titles map[string]string, storageKey, sessionID string) string {
	custom, ok := titles[storageKey]
	if !ok && storageKey != sessionID {
		custom = titles[sessionID]
	}
	return strings.TrimSpace(custom)
}

func sessionRefStorageKey(ref desktopstate.SessionRef) string {
	if ref.AgentID == "" {
		return ref.SessionID
	}
	key := make([]byte, 0, len(ref.AgentID)+len(ref.SessionID)+42)
	key = strconv.AppendInt(key, int64(len(ref.AgentID)), 10)
	key = append(key, ':')
	key = append(key, ref.AgentID...)
	key = strconv.AppendInt(key, int64(len(ref.SessionID)), 10)
	key = append(key, ':')
	key = append(key, ref.SessionID...)
	return string(key)
}

func normalizedTaskStatus(status string) desktopstate.TaskStatus {
	normalized := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(status)), " ", "_")
	return desktopstate.TaskStatus(normalized)
}

// StatusLabel maps internal lifecycle values to the compact attention label
// shown beside a session row. Idle/completed/paused states stay dot-only.
func StatusLabel(status string) string {
	switch normalizedTaskStatus(status) {
	case desktopstate.TaskRunning:
		return "Running"
	case desktopstate.TaskWaitingPermission, desktopstate.TaskWaitingUser:
		return "Needs input"
	case desktopstate.TaskFailed:
		return "Failed"
	default:
		return ""
	}
}

// activityLabelMemo caches per-session relative-time labels and semantic
// descriptions, which otherwise re-run Sprintf/concat per visible row per
// frame. Entries key on the session storage key (same encoding as
// SessionWidgetKey, so SyncSessionButtons can-bundle-prune them) and expire
// by minute bucket: the label only changes when the displayed bucket does.
type activityLabelMemo struct {
	activityUnix int64
	minuteUnix   int64
	subtitle     string
	title        string
	statusText   string
	description  string
}

func activityMemoKey(row Row) string {
	if row.SessionKey != "" {
		return row.SessionKey
	}
	return SessionWidgetKey(row.SessionID, row.AgentID)
}

func (c *Component) rowSubtitle(row Row, now time.Time) string {
	if row.LastActivityAt.IsZero() {
		return ""
	}
	if c.activityLabelMemo == nil {
		c.activityLabelMemo = make(map[string]activityLabelMemo)
	}
	key := activityMemoKey(row)
	activityUnix := row.LastActivityAt.Unix()
	minuteUnix := now.Truncate(time.Minute).Unix()
	memo, ok := c.activityLabelMemo[key]
	if !ok || memo.activityUnix != activityUnix || memo.minuteUnix != minuteUnix {
		memo.activityUnix = activityUnix
		memo.minuteUnix = minuteUnix
		memo.subtitle = ActivityLabel(row.LastActivityAt, now)
		memo.description = ""
		c.activityLabelMemo[key] = memo
	}
	return memo.subtitle
}

func (c *Component) rowDescription(row Row, subtitle, statusLabel string) string {
	if c.activityLabelMemo == nil {
		c.activityLabelMemo = make(map[string]activityLabelMemo)
	}
	key := activityMemoKey(row)
	memo := c.activityLabelMemo[key]
	if memo.description != "" && memo.title == row.Title && memo.statusText == statusLabel && memo.subtitle == subtitle {
		return memo.description
	}
	description := row.Title
	if subtitle != "" {
		description += ", " + subtitle
	}
	if statusLabel != "" {
		description += ", " + statusLabel
	}
	memo.title = row.Title
	memo.statusText = statusLabel
	memo.subtitle = subtitle
	memo.description = description
	c.activityLabelMemo[key] = memo
	return description
}

// SessionSubtitle returns the relative activity label for a row if recorded.
func SessionSubtitle(row Row, now time.Time) string {
	if !row.LastActivityAt.IsZero() {
		return ActivityLabel(row.LastActivityAt, now)
	}
	return ""
}

func ActivityLabel(activity, now time.Time) string {
	ago := now.Sub(activity)
	if ago < time.Minute {
		return "now"
	}
	if ago < time.Hour {
		return fmt.Sprintf("%dm", max(1, int(ago.Minutes())))
	}
	if ago < 24*time.Hour {
		return fmt.Sprintf("%dh", max(1, int(ago.Hours())))
	}
	if ago < 7*24*time.Hour {
		return fmt.Sprintf("%dd", max(1, int(ago.Hours()/24)))
	}
	return activity.Local().Format("Jan 2")
}
