//go:build desktop || desktop_gio

// Package rightbar owns the desktop activity bar: a quiet, collapsible panel
// containing Tools, Terminal, and Inspector sections plus focused view modes.
// It is presentation-only; the shell supplies snapshots and actions.
package rightbar

import (
	"image"
	"image/color"
	"io"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/app"
)

const (
	// PanelWidth is the default activity-bar width.
	PanelWidth unit.Dp = 360
	// compactHeaderBreakpoint collapses labeled header actions to icons so the
	// terminal selector keeps usable width at the 280dp minimum panel size.
	compactHeaderBreakpoint unit.Dp = 304
)

type menuButtonKind uint8

const (
	menuButtonToolsFilter menuButtonKind = iota + 1
	menuButtonTerminalSelect
	menuButtonTerminalAction
	menuButtonInspectorTab
)

// menuButtonKey keeps widget identity structured instead of concatenating
// strings every frame.
type menuButtonKey struct {
	kind   menuButtonKind
	target string
	action string
}

type overviewButtonKind uint8

const (
	overviewButtonAction overviewButtonKind = iota + 1
	overviewButtonPreview
)

type overviewButtonKey struct {
	kind    overviewButtonKind
	action  string
	section int
	tab     int
	title   string
}

type toolButtonKey struct {
	id     string
	name   string
	target string
}

func toolKeyFor(tool ToolItem) toolButtonKey {
	if tool.ID != "" {
		return toolButtonKey{id: tool.ID}
	}
	return toolButtonKey{name: tool.Name, target: tool.Target}
}

// View modes inside the panel.
const (
	ModeOverview  = "overview"
	ModeTools     = "tools"
	ModeTerminal  = "terminal"
	ModeInspector = "inspector"
)

// Sections in the overview.
const (
	SectionTools = iota
	SectionTerminal
	SectionInspector
	sectionCount
)

// Tool filter values.
const (
	FilterAll     = "all"
	FilterRunning = "running"
	FilterFailed  = "failed"
)

// Inspector tab values.
const (
	InspectorPlan = iota
	InspectorMemory
	InspectorSkills
)

// State is the per-session persisted layout state owned by the panel.
type State struct {
	Open               bool
	WidthDp            float32
	ViewMode           string
	ToolsFilter        string
	InspectorTab       int
	ToolsCollapsed     bool
	TerminalCollapsed  bool
	InspectorCollapsed bool
	ToolsHidden        bool
	TerminalHidden     bool
	InspectorHidden    bool
	ActiveTerminalID   string
	ExpandedToolIDs    []string
	ToolActivitySeen   bool
	UserClosed         bool
	// Expanded is a transient maximize toggle, never persisted.
	Expanded bool
}

// NormalizeState validates and clones a state value.
func NormalizeState(state State) State {
	switch strings.ToLower(strings.TrimSpace(state.ViewMode)) {
	case ModeTools, ModeTerminal, ModeInspector:
		state.ViewMode = strings.ToLower(strings.TrimSpace(state.ViewMode))
	default:
		state.ViewMode = ModeOverview
	}
	switch strings.ToLower(strings.TrimSpace(state.ToolsFilter)) {
	case FilterRunning, FilterFailed:
		state.ToolsFilter = strings.ToLower(strings.TrimSpace(state.ToolsFilter))
	default:
		state.ToolsFilter = FilterAll
	}
	state.InspectorTab = max(0, min(state.InspectorTab, 2))
	if state.WidthDp < 0 || state.WidthDp != state.WidthDp {
		state.WidthDp = 0
	}
	if state.WidthDp > 800 {
		state.WidthDp = 800
	}
	state.ActiveTerminalID = strings.TrimSpace(state.ActiveTerminalID)
	expanded := make([]string, 0, min(len(state.ExpandedToolIDs), 64))
	seen := make(map[string]struct{}, cap(expanded))
	for _, id := range state.ExpandedToolIDs {
		id = strings.TrimSpace(id)
		if id == "" || len(id) > 128 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		expanded = append(expanded, id)
		if len(expanded) == 64 {
			break
		}
	}
	state.ExpandedToolIDs = expanded
	if state.Open {
		state.UserClosed = false
	}
	return state
}

func (s State) toolExpanded(id string) bool {
	for _, candidate := range s.ExpandedToolIDs {
		if candidate == id {
			return true
		}
	}
	return false
}

func (s State) withToolExpanded(id string, expanded bool) State {
	if id == "" {
		return s
	}
	next := make([]string, 0, len(s.ExpandedToolIDs)+1)
	found := false
	for _, candidate := range s.ExpandedToolIDs {
		if candidate == id {
			found = true
			if expanded && len(next) < 64 {
				next = append(next, candidate)
			}
			continue
		}
		if len(next) < 64 {
			next = append(next, candidate)
		}
	}
	if expanded && !found && len(next) < 64 {
		next = append(next, id)
	}
	s.ExpandedToolIDs = next
	return s
}

func (s State) sectionHidden(section int) bool {
	switch section {
	case SectionTools:
		return s.ToolsHidden
	case SectionTerminal:
		return s.TerminalHidden
	case SectionInspector:
		return s.InspectorHidden
	default:
		return false
	}
}

func (s State) withSectionHidden(section int, hidden bool) State {
	switch section {
	case SectionTools:
		s.ToolsHidden = hidden
	case SectionTerminal:
		s.TerminalHidden = hidden
	case SectionInspector:
		s.InspectorHidden = hidden
	}
	return s
}

func (s State) sectionCollapsed(section int) bool {
	switch section {
	case SectionTools:
		return s.ToolsCollapsed
	case SectionTerminal:
		return s.TerminalCollapsed
	case SectionInspector:
		return s.InspectorCollapsed
	default:
		return false
	}
}

func (s State) withSectionCollapsed(section int, collapsed bool) State {
	switch section {
	case SectionTools:
		s.ToolsCollapsed = collapsed
	case SectionTerminal:
		s.TerminalCollapsed = collapsed
	case SectionInspector:
		s.InspectorCollapsed = collapsed
	}
	return s
}

// ToolItem is the view-ready projection of one timeline tool call.
type ToolItem struct {
	ID          string
	Name        string
	Target      string
	Icon        uikit.IconKind
	Status      string // normalized: running, failed, completed, canceled, unknown
	StatusLabel string
	Duration    string
	Output      string
	IsDiff      bool
	Additions   int
	Deletions   int
	Omitted     int
}

// InspectorSummary carries the compact overview preview and inspector header.
type InspectorSummary struct {
	Connected       bool
	AgentName       string
	Goal            string
	Model           string
	Reasoning       string
	PermissionMode  string
	TodoCompleted   int
	TodoTotal       int
	MemoryWorkspace int
	MemoryGlobal    int
	SkillsActive    int
	SkillsTotal     int
}

// Snapshot is the immutable frame input for the activity bar.
type Snapshot struct {
	SessionKey       string
	Ready            bool
	Tools            []ToolItem
	Terminals        []app.TerminalSnapshot
	TerminalError    string
	ActiveTerminalID string
	Inspector        InspectorSummary
}

// Actions are shell-owned callbacks invoked by the panel.
type Actions struct {
	StartTerminal    func()
	WriteTerminal    func(id string, data []byte)
	ResizeTerminal   func(id string, cols, rows int)
	KillTerminal     func(id string)
	ClearTerminal    func(id string)
	CloseTerminal    func(id string)
	ShowInTranscript func(toolID string)
	OpenPlugins      func()
	OnStateChange    func(State)
}

func withDefaultActions(actions Actions) Actions {
	if actions.StartTerminal == nil {
		actions.StartTerminal = func() {}
	}
	if actions.WriteTerminal == nil {
		actions.WriteTerminal = func(string, []byte) {}
	}
	if actions.ResizeTerminal == nil {
		actions.ResizeTerminal = func(string, int, int) {}
	}
	if actions.KillTerminal == nil {
		actions.KillTerminal = func(string) {}
	}
	if actions.ClearTerminal == nil {
		actions.ClearTerminal = func(string) {}
	}
	if actions.CloseTerminal == nil {
		actions.CloseTerminal = func(string) {}
	}
	if actions.ShowInTranscript == nil {
		actions.ShowInTranscript = func(string) {}
	}
	if actions.OpenPlugins == nil {
		actions.OpenPlugins = func() {}
	}
	if actions.OnStateChange == nil {
		actions.OnStateChange = func(State) {}
	}
	return actions
}

// ViewInput binds one frame's snapshot, chrome, and callbacks.
type ViewInput struct {
	Snapshot Snapshot
	Chrome   Chrome
	Width    unit.Dp
	Compact  bool
	// RenderInspector draws one embedded inspector panel. The shell owns the
	// actual Plan/Memory/Skills renderers.
	RenderInspector func(gtx layout.Context, tab, index int) layout.Dimensions
	Actions         Actions
}

// Chrome is the shared uikit surface.
type Chrome = uikit.Chrome

// Component owns panel interactions, widgets, and scroll state.
type Component struct {
	state      State
	sessionKey string
	actions    Actions
	chrome     Chrome
	snapshot   Snapshot
	onChange   func(State)
	changeHook func(State)
	width      unit.Dp
	compact    bool
	hasPanels  bool

	overviewBackButton     widget.Clickable
	closeButton            widget.Clickable
	expandButton           widget.Clickable
	menuButton             widget.Clickable
	menuItemButtons        [sectionCount]widget.Clickable
	toolsFilterButton      widget.Clickable
	terminalSelectorButton widget.Clickable
	terminalActionsButton  widget.Clickable
	inspectorTabButton     widget.Clickable
	quickButtons           [4]widget.Clickable
	sectionButtons         [sectionCount]widget.Clickable
	overviewList           layout.List
	toolsList              layout.List
	inspectorList          layout.List
	inspectorMemoryList    layout.List
	inspectorSkillsList    layout.List

	menuOpen              bool
	toolsFilterMenuOpen   bool
	terminalSelectorOpen  bool
	terminalActionsOpen   bool
	inspectorMenuOpen     bool
	toolRowButtons        map[toolButtonKey]*widget.Clickable
	toolCopyButtons       map[toolButtonKey]*widget.Clickable
	toolTranscriptButtons map[toolButtonKey]*widget.Clickable
	terminalRowButtons    map[string]*widget.Clickable
	terminalButtons       map[string]*widget.Clickable
	menuButtons           map[menuButtonKey]*widget.Clickable
	terminalClick         widget.Clickable
	actionButtons         map[overviewButtonKey]*widget.Clickable
	copiedAt              map[toolButtonKey]time.Time
	lastToolCount         int
	toolsFollowSet        bool
	terminal              terminalState
	// Frame scratch buffers reused while laying out one snapshot.
	toolScratch     []ToolItem
	overviewScratch []overviewBlock
}

// New constructs an empty activity-bar component.
func New() *Component {
	c := &Component{
		state:                 NormalizeState(State{}),
		overviewList:          layout.List{Axis: layout.Vertical},
		toolsList:             layout.List{Axis: layout.Vertical},
		inspectorList:         layout.List{Axis: layout.Vertical},
		toolRowButtons:        make(map[toolButtonKey]*widget.Clickable),
		toolCopyButtons:       make(map[toolButtonKey]*widget.Clickable),
		toolTranscriptButtons: make(map[toolButtonKey]*widget.Clickable),
		terminalRowButtons:    make(map[string]*widget.Clickable),
		terminalButtons:       make(map[string]*widget.Clickable),
		menuButtons:           make(map[menuButtonKey]*widget.Clickable),
		actionButtons:         make(map[overviewButtonKey]*widget.Clickable),
		copiedAt:              make(map[toolButtonKey]time.Time),
	}
	c.initTerminalState()
	return c
}

// SetChangeHandler installs a persistent state-change callback that is used
// even before the panel has been laid out (for example when the top bar opens
// a previously hidden panel).
func (c *Component) SetChangeHandler(fn func(State)) { c.changeHook = fn }

// State returns a copy of the current panel state.
func (c *Component) State() State {
	state := c.state
	state.ExpandedToolIDs = append([]string(nil), state.ExpandedToolIDs...)
	return state
}

// Open reports whether the activity bar is currently visible.
func (c *Component) Open() bool { return c.state.Open }

// Expanded reports whether the user maximized the bar.
func (c *Component) Expanded() bool { return c.state.Expanded }

// TerminalFocused reports whether keyboard input is currently routed to a
// terminal viewport. The shell uses this to keep global shortcuts from
// stealing terminal keys.
func (c *Component) TerminalFocused() bool {
	return c.state.Open && c.state.ViewMode == ModeTerminal && c.terminal.focused
}

// LoadState replaces the panel state, e.g. when switching sessions or restoring
// persisted layout. It never invokes the persistence callback.
func (c *Component) LoadState(sessionKey string, state State) {
	c.sessionKey = strings.TrimSpace(sessionKey)
	c.state = NormalizeState(state)
	// Widget maps are keyed by session-scoped tool/terminal identities; drop
	// them so a new session does not inherit stale click state or retain maps
	// from the previous session.
	clear(c.copiedAt)
	clear(c.toolRowButtons)
	clear(c.toolCopyButtons)
	clear(c.toolTranscriptButtons)
	clear(c.terminalRowButtons)
	clear(c.terminalButtons)
	clear(c.menuButtons)
	clear(c.actionButtons)
	c.overviewList.Position = layout.Position{}
	c.toolsList.Position = layout.Position{}
	c.inspectorList.Position = layout.Position{}
	c.inspectorMemoryList.Position = layout.Position{}
	c.inspectorSkillsList.Position = layout.Position{}
	c.resetMenus()
	c.resetToolsFollow()
	c.toolScratch = nil
	c.overviewScratch = nil
	c.terminal = terminalState{}
}

func (c *Component) resetMenus() {
	c.menuOpen = false
	c.toolsFilterMenuOpen = false
	c.terminalSelectorOpen = false
	c.terminalActionsOpen = false
	c.inspectorMenuOpen = false
}

// SetOpen updates visibility and records explicit user intent.
func (c *Component) SetOpen(open bool) {
	if open {
		c.state.Open = true
		c.state.UserClosed = false
	} else {
		c.state.Open = false
		c.state.UserClosed = true
		c.state.Expanded = false
		c.terminal.focused = false
		c.resetMenus()
		c.resetToolsFollow()
	}
	c.emitChange()
}

// ToggleOpen flips visibility.
func (c *Component) ToggleOpen() { c.SetOpen(!c.state.Open) }

// AutoOpenForToolActivity opens the bar for the first live tool activity in a
// session unless the user explicitly closed it.
func (c *Component) AutoOpenForToolActivity() bool {
	if c.state.Open || c.state.UserClosed || c.state.ToolActivitySeen {
		return false
	}
	c.state.ToolActivitySeen = true
	c.state.Open = true
	c.state.ViewMode = ModeOverview
	c.resetToolsFollow()
	c.emitChange()
	return true
}

// MarkToolActivitySeen records observed tool history without opening the bar.
func (c *Component) MarkToolActivitySeen() {
	if c.state.ToolActivitySeen {
		return
	}
	c.state.ToolActivitySeen = true
}

func (c *Component) emitChange() {
	state := c.State()
	if c.changeHook != nil {
		c.changeHook(state)
		return
	}
	if c.onChange != nil {
		c.onChange(state)
	}
}

func (c *Component) setMode(mode string) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case ModeTools, ModeTerminal, ModeInspector:
	default:
		mode = ModeOverview
	}
	c.resetMenus()
	if c.state.ViewMode == mode {
		return
	}
	c.state.ViewMode = mode
	// Re-entering Review must not inherit the previous visit's tool count and
	// mistake tools that arrived while away for a live tail update.
	c.resetToolsFollow()
	c.terminal.focused = false
	c.emitChange()
}

// resetToolsFollow clears transient Review auto-follow state so a freshly
// opened Review view starts from its own scroll position instead of jumping to
// the tail because tools arrived while the view was hidden.
func (c *Component) resetToolsFollow() {
	c.lastToolCount = 0
	c.toolsFollowSet = false
	c.toolsList.ScrollToEnd = false
}

func buttonFor[K comparable](m *map[K]*widget.Clickable, key K) *widget.Clickable {
	if *m == nil {
		*m = make(map[K]*widget.Clickable)
	}
	btn := (*m)[key]
	if btn == nil {
		btn = new(widget.Clickable)
		(*m)[key] = btn
	}
	return btn
}

// flexSpacer consumes the remaining space in a layout.Flex. Gio positions
// Flexed children by their returned dimensions, not by the allocated share, so
// returning an empty Dimensions leaves trailing controls unpushed; echoing the
// exact constraint does.
func flexSpacer(gtx layout.Context) layout.Dimensions {
	return layout.Dimensions{Size: gtx.Constraints.Min}
}

// centerVertically lays out content without the incoming minimum height, then
// centers it inside that height. Gio Flex forwards its cross-axis minimum to
// every child; widget.Label stretches to that minimum but paints its glyphs at
// the top, so a bare label in a row-height Flex rides up relative to icons and
// controls. Measuring without Min.Y and offsetting keeps text optically
// centered while preserving horizontal fill and width.
func centerVertically(gtx layout.Context, content layout.Widget) layout.Dimensions {
	height := gtx.Constraints.Min.Y
	inner := gtx
	inner.Constraints.Min.Y = 0
	macro := op.Record(gtx.Ops)
	dims := content(inner)
	call := macro.Stop()
	if dims.Size.Y >= height {
		call.Add(gtx.Ops)
		return dims
	}
	offset := (height - dims.Size.Y) / 2
	trans := op.Offset(image.Pt(0, offset)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	trans.Pop()
	width := max(gtx.Constraints.Min.X, dims.Size.X)
	return layout.Dimensions{Size: image.Pt(width, height), Baseline: dims.Baseline + offset}
}

func (c *Component) compactHeader() bool {
	return c.width > 0 && c.width < compactHeaderBreakpoint
}

func (c *Component) pruneSnapshotWidgets(snapshot Snapshot) {
	if len(c.copiedAt) > 0 {
		now := time.Now()
		for key, at := range c.copiedAt {
			if now.Sub(at) >= toolCopiedFeedbackDuration {
				delete(c.copiedAt, key)
			}
		}
	}
	liveTools := len(snapshot.Tools)
	if len(c.toolRowButtons) > liveTools+64 ||
		len(c.toolCopyButtons) > liveTools+64 ||
		len(c.toolTranscriptButtons) > liveTools+64 {
		live := make(map[toolButtonKey]struct{}, liveTools)
		for _, tool := range snapshot.Tools {
			live[toolKeyFor(tool)] = struct{}{}
		}
		for key := range c.toolRowButtons {
			if _, ok := live[key]; !ok {
				delete(c.toolRowButtons, key)
			}
		}
		for key := range c.toolCopyButtons {
			if _, ok := live[key]; !ok {
				delete(c.toolCopyButtons, key)
			}
		}
		for key := range c.toolTranscriptButtons {
			if _, ok := live[key]; !ok {
				delete(c.toolTranscriptButtons, key)
			}
		}
	}
	liveTerminals := len(snapshot.Terminals)
	if len(c.terminalRowButtons) > liveTerminals+16 || len(c.menuButtons) > liveTerminals+16 {
		live := make(map[string]struct{}, liveTerminals)
		for _, term := range snapshot.Terminals {
			live[term.ID] = struct{}{}
		}
		if len(c.terminalRowButtons) > liveTerminals+16 {
			for id := range c.terminalRowButtons {
				if _, ok := live[id]; !ok {
					delete(c.terminalRowButtons, id)
				}
			}
		}
		if len(c.menuButtons) > liveTerminals+16 {
			for key := range c.menuButtons {
				if key.kind != menuButtonTerminalSelect && key.kind != menuButtonTerminalAction {
					continue
				}
				if _, ok := live[key.target]; !ok {
					delete(c.menuButtons, key)
				}
			}
		}
	}
	// These maps are keyed by fixed chrome identities or bounded labels, so
	// any growth past their expected sizes indicates stale state.
	if len(c.terminalButtons) > 16 {
		clear(c.terminalButtons)
	}
	if len(c.actionButtons) > 128 {
		clear(c.actionButtons)
	}
}

func (c *Component) Layout(gtx layout.Context, input ViewInput) layout.Dimensions {
	input.Actions = withDefaultActions(input.Actions)
	c.actions = input.Actions
	c.onChange = input.Actions.OnStateChange
	c.chrome = input.Chrome
	c.snapshot = input.Snapshot
	c.pruneSnapshotWidgets(input.Snapshot)
	c.width = input.Width
	if c.width <= 0 {
		c.width = PanelWidth
	}
	c.compact = input.Compact
	c.hasPanels = input.RenderInspector != nil
	if !input.Compact {
		gtx.Constraints.Min.X = gtx.Dp(c.width)
		gtx.Constraints.Max.X = gtx.Dp(c.width)
	}
	// The side panel sits flush against the window edge like Antigravity's
	// right panel; the shell supplies the 1dp divider separating it from the
	// conversation pane, so no outer card radius or inset is drawn here.
	paint.FillShape(gtx.Ops, input.Chrome.Colors.Surface, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.Y)}.Op())
	return c.layoutPanel(gtx, input)
}

func (c *Component) layoutPanel(gtx layout.Context, input ViewInput) layout.Dimensions {
	chrome := input.Chrome
	children := make([]layout.FlexChild, 0, 2)
	if c.state.ViewMode == ModeOverview {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutOverviewHeader(gtx, chrome)
		}))
		if c.menuOpen {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return c.layoutCustomizeMenu(gtx, chrome)
			}))
		}
	}
	children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		switch c.state.ViewMode {
		case ModeTools:
			return c.layoutToolsView(gtx, input)
		case ModeTerminal:
			return c.layoutTerminalView(gtx, input)
		case ModeInspector:
			return c.layoutInspectorView(gtx, input)
		default:
			return c.layoutOverview(gtx, input)
		}
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) layoutOverviewHeader(gtx layout.Context, chrome Chrome) layout.Dimensions {
	return c.layoutHeaderRow(gtx, chrome,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, "Overview", uikit.TextLabelSmall, font.SemiBold, chrome.Colors.OnSurface, 1)
				})
			})
		}),
		layout.Flexed(1, flexSpacer),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutIconButton(gtx, chrome, &c.menuButton, uikit.KindKebab, "Customize sections", func() {
				c.menuOpen = !c.menuOpen
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutExpandButton(gtx, chrome)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutCloseButton(gtx, chrome)
		}),
	)
}

// layoutHeaderRow places one chrome row at the top of the panel, matching the
// conversation header height (48dp including inset) so dividers align across panes.
func (c *Component) layoutHeaderRow(gtx layout.Context, chrome Chrome, children ...layout.FlexChild) layout.Dimensions {
	height := gtx.Dp(44)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return uikit.Inset{Top: 2, Bottom: 2, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
		})
	})
}

// layoutOverviewBackButton is the leftmost control of every focused view; it
// returns to the Overview page without any persistent tab strip above.
func (c *Component) layoutOverviewBackButton(gtx layout.Context, chrome Chrome) layout.Dimensions {
	if c.overviewBackButton.Clicked(gtx) {
		c.setMode(ModeOverview)
		gtx.Execute(op.InvalidateCmd{})
	}
	height := gtx.Dp(26)
	gtx.Constraints.Min.Y = height
	compact := c.compactHeader()
	if compact {
		size := gtx.Dp(26)
		gtx.Constraints.Min.X = size
		gtx.Constraints.Max.X = size
	}
	fg := chrome.Colors.OnSurfaceVariant
	bg := color.NRGBA{}
	if c.overviewBackButton.Pressed() {
		bg = chrome.Colors.SurfaceContainerHigh
		fg = chrome.Colors.OnSurface
	} else if c.overviewBackButton.Hovered() {
		bg = chrome.Colors.SurfaceContainerLow
		fg = chrome.Colors.OnSurface
	}
	return c.overviewBackButton.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.Button.Add(gtx.Ops)
		semantic.DescriptionOp("Back to Overview").Add(gtx.Ops)
		return chrome.RoundedSurface(gtx, uikit.ShapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
			if compact {
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return uikit.LayoutActionIcon(gtx, uikit.KindChevronLeft, 14, fg)
				})
			}
			return uikit.Inset{Top: 4, Bottom: 4, Left: 4, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.LayoutActionIcon(gtx, uikit.KindChevronLeft, 12, fg)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, "Overview", uikit.TextLabelSmall, font.Medium, fg, 1)
							})
						})
					}),
				)
			})
		})
	})
}

func expandButtonIcon(expanded bool) (uikit.IconKind, string) {
	if expanded {
		return uikit.KindRestore, "Restore panel"
	}
	return uikit.KindMaximize, "Maximize panel"
}

func (c *Component) layoutExpandButton(gtx layout.Context, chrome Chrome) layout.Dimensions {
	icon, tip := expandButtonIcon(c.state.Expanded)
	return c.layoutIconButton(gtx, chrome, &c.expandButton, icon, tip, func() {
		c.state.Expanded = !c.state.Expanded
	})
}

func (c *Component) layoutCloseButton(gtx layout.Context, chrome Chrome) layout.Dimensions {
	return c.layoutIconButton(gtx, chrome, &c.closeButton, uikit.KindClose, "Close panel", func() {
		c.SetOpen(false)
	})
}

// layoutDropdownButton renders the compact selector control used by focused
// view headers (terminal instance selector, review filter, inspector tab).
func (c *Component) layoutDropdownButton(gtx layout.Context, chrome Chrome, button *widget.Clickable, label, tip string, disabled bool, action func()) layout.Dimensions {
	if !disabled && button.Clicked(gtx) && action != nil {
		action()
		gtx.Execute(op.InvalidateCmd{})
	}
	height := gtx.Dp(26)
	gtx.Constraints.Min.Y = height
	fg := chrome.Colors.OnSurface
	bg := chrome.Colors.SurfaceContainerLow
	if disabled {
		fg = uikit.WithAlpha(chrome.Colors.OnSurfaceVariant, 0.65)
		bg = color.NRGBA{}
	} else if button.Pressed() {
		bg = chrome.Colors.SurfaceContainerHigh
	} else if button.Hovered() {
		bg = chrome.Colors.SurfaceContainerHigh
	}
	return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if !disabled {
			semantic.Button.Add(gtx.Ops)
		}
		semantic.DescriptionOp(tip).Add(gtx.Ops)
		return chrome.RoundedSurface(gtx, uikit.ShapeMedium, bg, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 4, Bottom: 4, Left: 8, Right: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, label, uikit.TextLabelSmall, font.Medium, fg, 1)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return uikit.LayoutActionIcon(gtx, uikit.KindChevronDown, 10, chrome.Colors.OnSurfaceVariant)
						})
					}),
				)
			})
		})
	})
}

type menuEntry struct {
	key      menuButtonKey
	label    string
	detail   string
	selected bool
	disabled bool
	action   func()
}

// layoutMenuPanel renders a compact inline dropdown list under a view header.
// It stays in flow so narrow panels never need overlay positioning.
func (c *Component) layoutMenuPanel(gtx layout.Context, chrome Chrome, heading string, entries []menuEntry) layout.Dimensions {
	return uikit.Inset{Top: 0, Bottom: 4, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainerLow, chrome.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 6, Bottom: 6, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				children := make([]layout.FlexChild, 0, len(entries)+1)
				if heading != "" {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 2, Bottom: 4, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, heading, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
						})
					}))
				}
				for _, entry := range entries {
					entry := entry
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						btn := buttonFor(&c.menuButtons, entry.key)
						if !entry.disabled && btn.Clicked(gtx) && entry.action != nil {
							entry.action()
							gtx.Execute(op.InvalidateCmd{})
						}
						fg := chrome.Colors.OnSurface
						if entry.disabled {
							fg = uikit.WithAlpha(chrome.Colors.OnSurfaceVariant, 0.65)
						}
						bg := color.NRGBA{}
						if !entry.disabled && btn.Pressed() {
							bg = chrome.Colors.SurfaceContainerHighest
						} else if !entry.disabled && btn.Hovered() {
							bg = chrome.Colors.SurfaceContainerHigh
						}
						return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							if !entry.disabled {
								semantic.Button.Add(gtx.Ops)
							}
							desc := entry.label
							if entry.detail != "" {
								desc += ", " + entry.detail
							}
							if entry.disabled {
								desc += ", disabled"
							}
							semantic.DescriptionOp(desc).Add(gtx.Ops)
							return chrome.RoundedSurface(gtx, uikit.ShapeMedium, bg, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 5, Bottom: 5, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									row := []layout.FlexChild{
										layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
											return chrome.Label(gtx, entry.label, uikit.TextLabelSmall, font.Normal, fg, 1)
										}),
									}
									if entry.detail != "" {
										row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return chrome.Label(gtx, entry.detail, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
											})
										}))
									}
									if entry.selected {
										row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return uikit.LayoutActionIcon(gtx, uikit.KindCheck, 12, fg)
											})
										}))
									}
									return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, row...)
								})
							})
						})
					}))
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
			})
		})
	})
}

func (c *Component) layoutCustomizeMenu(gtx layout.Context, chrome Chrome) layout.Dimensions {
	items := []struct {
		section int
		label   string
	}{
		{SectionTools, "Tools"},
		{SectionTerminal, "Terminal"},
		{SectionInspector, "Inspector"},
	}
	return uikit.Inset{Top: 0, Bottom: 4, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainerLow, chrome.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 6, Bottom: 6, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				children := []layout.FlexChild{
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 2, Bottom: 4, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "Customize Sections", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
						})
					}),
				}
				for i, item := range items {
					i, item := i, item
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						btn := &c.menuItemButtons[i]
						if btn.Clicked(gtx) {
							c.state = c.state.withSectionHidden(item.section, !c.state.sectionHidden(item.section))
							c.emitChange()
							gtx.Execute(op.InvalidateCmd{})
						}
						fg := chrome.Colors.OnSurface
						bg := color.NRGBA{}
						if btn.Pressed() {
							bg = chrome.Colors.SurfaceContainerHighest
						} else if btn.Hovered() {
							bg = chrome.Colors.SurfaceContainerHigh
						}
						return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							semantic.Button.Add(gtx.Ops)
							shown := !c.state.sectionHidden(item.section)
							desc := item.label + ", hidden"
							if shown {
								desc = item.label + ", shown"
							}
							semantic.DescriptionOp(desc).Add(gtx.Ops)
							return chrome.RoundedSurface(gtx, uikit.ShapeMedium, bg, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 5, Bottom: 5, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									row := []layout.FlexChild{
										layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
											return chrome.Label(gtx, item.label, uikit.TextLabelSmall, font.Normal, fg, 1)
										}),
									}
									if shown {
										row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return uikit.LayoutActionIcon(gtx, uikit.KindCheck, 12, fg)
										}))
									}
									return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, row...)
								})
							})
						})
					}))
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
			})
		})
	})
}

func (c *Component) layoutIconButton(gtx layout.Context, chrome Chrome, button *widget.Clickable, icon uikit.IconKind, tip string, action func()) layout.Dimensions {
	if button.Clicked(gtx) && action != nil {
		action()
		gtx.Execute(op.InvalidateCmd{})
	}
	size := gtx.Dp(26)
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(tip).Add(gtx.Ops)
	fg := chrome.Colors.OnSurfaceVariant
	bg := color.NRGBA{}
	if button.Pressed() {
		bg = chrome.Colors.SurfaceContainerHigh
		fg = chrome.Colors.OnSurface
	} else if button.Hovered() {
		bg = chrome.Colors.SurfaceContainerLow
		fg = chrome.Colors.OnSurface
	}
	return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return chrome.RoundedSurface(gtx, uikit.ShapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return uikit.LayoutActionIcon(gtx, icon, 14, fg)
			})
		})
	})
}

// helper to display bounded text safely.
func boundedText(text string, maxRunes int) string {
	if strings.IndexByte(text, '\r') >= 0 {
		text = strings.ReplaceAll(text, "\r\n", "\n")
		text = strings.ReplaceAll(text, "\r", "\n")
	}
	if strings.IndexByte(text, '\t') >= 0 {
		text = strings.ReplaceAll(text, "\t", "    ")
	}
	if maxRunes <= 0 {
		return text
	}
	count := 0
	for index := range text {
		if count == maxRunes {
			return text[:index] + "…"
		}
		count++
	}
	return text
}

func copyToClipboard(gtx layout.Context, value string) {
	if value == "" {
		return
	}
	gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(value))})
}
