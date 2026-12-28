package runtime

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/catalogcache"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/convstate"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/permissionbridge"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/questionbridge"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/state/agentui"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/state/runtimeui"
	tuihistory "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/history"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/base/runtimepolicy"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/appconfig"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/conversation"
	corememory "github.com/phongsathornpt/protonman/apps/cli/internal/core/memory"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelcatalog"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/skill"
	tododomain "github.com/phongsathornpt/protonman/apps/cli/internal/feature/todo"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/shared/envconfig"
)

const (
	defaultBubbleWidth      = 80
	defaultBubbleHeight     = 24
	composerNewlineEnhanced = "ctrl+enter"
	composerNewlineFallback = "ctrl+j"
)

type keyboardCapability uint8

const (
	keyboardCapabilityUnknown keyboardCapability = iota
	keyboardCapabilityLegacy
	keyboardCapabilityDisambiguated
)

func composerNewlineKeyNames() []string {
	return []string{composerNewlineEnhanced, composerNewlineFallback}
}

type agentLifecycleMsg struct{ event agent.Event }
type memoryActivityMsg struct{ activity corememory.Activity }

type turnProgress struct {
	Round     int
	ToolCalls int
	Retry     domain.RetryEvent
}

type reasoningPreferenceSource uint8

const (
	reasoningPreferenceConfig reasoningPreferenceSource = iota
	reasoningPreferenceSession
)

type agentModelState struct {
	agents                         app.Agents
	agentEvents                    <-chan agent.Event
	agentSnapshot                  []agent.AgentStatus
	agentSnapshotGen               uint64
	filteredSnapshot               []agent.AgentStatus
	filteredSnapshotOwner          string
	filteredSnapshotGen            uint64
	agentActivity                  map[string]AgentActivity
	agentHistory                   agentui.Tracker
	agentProfile                   string
	subagentsEnabled               bool
	reasoningEffort                domain.ReasoningEffort
	reasoningPreference            domain.ReasoningEffort
	reasoningPreferenceSet         bool
	reasoningPreferenceSource      reasoningPreferenceSource
	reasoningCompatibilityFallback bool
}

type turnModelState struct {
	turnProgress       turnProgress
	activeTurnOwner    string
	busy               bool
	imagePreparing     bool
	imagePreparationID uint64
	pendingImageInput  *convstate.QueuedInput
	activity           string
	pendingActivity    string
	pendingPermissions []permissionRequest
	pendingQuestions   []questionRequest
	busyStarted        time.Time
	lastStreamRefresh  time.Time
	spinnerActive      bool
	turnCancel         context.CancelFunc
	turnEvents         <-chan tea.Msg
}

type modelSetupState struct {
	activeModel          string
	activeProvider       string
	providers            map[string]modelconfig.Provider
	modelCatalogs        catalogcache.State
	activeProviderSave   asyncOperationID
	activeProviderSelect asyncOperationID
	activeProviderDelete asyncOperationID
	activeModelSetup     asyncOperationID
	configMutationGate   *asyncOperationGate
}

type conversationModelState struct {
	historyState         *tuihistory.HistoryState
	conversationViewport conversationViewportState
	conversation         *convstate.State
	activeGoal           string
}

type todoModelState struct {
	todo               []tododomain.Item
	todoStore          tododomain.Repository
	todoHandlerFactory TodoHandlerFactory
	todoRevision       uint64
	todoLifecycle      todoLifecycleState
}

type sessionModelState struct {
	sessionID    string
	sessions     *app.Sessions
	workspaceKey string
}

type projectModelState struct {
	workDir                 string
	readResolver            ReadResolver
	projectTrusted          bool
	projectConfigSources    []string
	projectConfigProvenance map[string]appconfig.ValueSource
}

type executionPolicyState struct {
	maxToolCalls       int
	runtimeConfig      appconfig.RuntimeConfig
	lowConcurrencyMode modelconfig.LowConcurrencySetting
}

type presentationModelState struct {
	viewport            viewport.Model
	spinner             spinner.Model
	help                help.Model
	keys                bubbleKeyMap
	planMode            bool
	planModeFlag        atomic.Bool
	reducedMotion       bool
	icons               tuistyle.IconSet
	widthMode           textview.WidthMode
	panes               paneState
	mentionCache        workspaceFileCache
	nextID              uint64
	layout              layoutState
	viewportViewCache   viewportViewCache
	liveViewCache       string
	liveViewCacheValid  bool
	sessionHeaderCache  sessionHeaderCache
	composerTopKey      composerRailCacheKey
	composerTopVal      string
	composerTopValid    bool
	composerBottomKey   composerRailCacheKey
	composerBottomVal   string
	composerBottomValid bool
	idleFooterKey       idleFooterCacheKey
	idleFooterVal       string
	idleFooterValid     bool
	keyboardCapability  keyboardCapability
	transientNotice     string
	transientNoticeID   uint64
	memoryActivities    chan corememory.Activity
	navMode             bool
	focusedCellIndex    int
}

// composerRailCacheKey captures every input the composer top/bottom rail
// builders read, plus the resolved border variant, so steady-state frames
// reuse the rendered rails instead of re-running lipgloss per badge.
type composerRailCacheKey struct {
	width      int
	borderID   int
	bashMode   bool
	planMode   bool
	showHeader bool
	profile    string
	model      string
	reasoning  string
	permission string
	submitKey  string
	newlineKey string
	icons      tuistyle.IconSet
}

type idleFooterCacheKey struct {
	width      int
	busy       bool
	canceling  bool
	bashMode   bool
	permission string
	reasoning  string
	model      string
	showHeader bool
}

type viewportViewCache struct {
	valid     bool
	content   string
	width     int
	height    int
	yOffset   int
	lineCount int
}

type bubbleModel struct {
	ctx            context.Context
	service        app.ToolService
	registry       tool.Registry
	skills         *skill.Registry
	runner         app.Conversation
	application    app.Services
	bridge         *permissionbridge.Bridge
	questionBridge *questionbridge.Bridge
	agentModelState
	turnModelState
	modelSetupState
	sessionModelState
	projectModelState
	conversationModelState
	todoModelState
	presentationModelState
	executionPolicyState
}

type bubbleKeyMap struct {
	Submit          key.Binding
	Newline         key.Binding
	Quit            key.Binding
	PageUp          key.Binding
	PageDown        key.Binding
	ToggleTodo      key.Binding
	Transcript      key.Binding
	CyclePermission key.Binding
	ToggleSkills    key.Binding
	ToggleModel     key.Binding
}

func newBubbleModel(ctx context.Context, service app.ToolService, registry tool.Registry, todo []tododomain.Item, runner app.Conversation, bridge *permissionbridge.Bridge, workDir string, initialMessages ...[]domain.Message) *bubbleModel {
	// Every Bubble Tea renderer starts in wcwidth accounting and only switches
	// after DEC mode 2027 is negotiated unless PROTONMAN_WIDTH_METHOD pins a mode.
	widthMode, widthErr := textview.ParseWidthMode(envconfig.Value(envconfig.WidthMethod))
	if widthErr != nil {
		widthMode = textview.WidthModeAuto
	}
	if widthMode == textview.WidthModeGrapheme {
		textview.SetWidthMethod(ansi.GraphemeWidth)
	} else {
		textview.SetWidthMethod(ansi.WcWidth)
	}
	spin := spinner.New()
	spin.Spinner = spinner.Dot
	spin.Style = brandStyle
	reducedMotion := envconfig.Bool(envconfig.ReducedMotion)
	iconMode, err := tuistyle.ParseIconMode(envconfig.Value(envconfig.Icons))
	if err != nil {
		iconMode = tuistyle.IconModeAuto
	}
	icons := tuistyle.ResolveIcons(iconMode, true)
	spinnerStyle := spinner.Dot
	if icons == tuistyle.ASCIIIcons {
		spinnerStyle = spinner.Line
	}
	spin.Spinner = spinnerStyle
	pane := viewport.New(viewport.WithWidth(defaultBubbleWidth), viewport.WithHeight(defaultBubbleHeight-6))
	disableViewportKeys(&pane)
	transcriptPane := viewport.New(viewport.WithWidth(defaultBubbleWidth-8), viewport.WithHeight(defaultBubbleHeight-8))
	disableViewportKeys(&transcriptPane)
	bottom := newBottomPane(runner != nil, reducedMotion)
	bottom.setIcons(icons)
	helpView := help.New()
	helpView.SetWidth(defaultBubbleWidth - 2)
	helpView.ShortSeparator = glyphSep
	helpView.Styles.ShortKey = tuistyle.FocusStyle
	helpView.Styles.ShortDesc = tuistyle.MutedStyle
	helpView.Styles.ShortSeparator = tuistyle.MutedStyle
	helpView.Styles.Ellipsis = tuistyle.MutedStyle
	retention := conversation.DefaultRetentionPolicy()
	ui := &bubbleModel{
		ctx:      ctx,
		service:  service,
		registry: registry,
		runner:   runner,
		bridge:   bridge,
		projectModelState: projectModelState{
			workDir: workDir,
		},
		presentationModelState: presentationModelState{
			viewport:         pane,
			spinner:          spin,
			help:             helpView,
			keys:             newBubbleKeyMap(),
			panes:            paneState{bottom: bottom, transcript: transcriptPane},
			reducedMotion:    reducedMotion,
			memoryActivities: make(chan corememory.Activity, 32),
			icons:            icons,
			widthMode:        widthMode,
			layout:           layoutState{width: defaultBubbleWidth, height: defaultBubbleHeight},
		},
		conversationModelState: conversationModelState{
			historyState:         tuihistory.NewHistoryState(maxBubbleScrollback),
			conversationViewport: conversationViewportState{mode: viewportFollowing},
			conversation:         convstate.NewState(retention, initialMessages...),
		},
		todoModelState: todoModelState{
			todo: append([]tododomain.Item{}, todo...),
		},
		executionPolicyState: executionPolicyState{
			maxToolCalls:  runtimepolicy.TurnMaxToolCalls,
			runtimeConfig: appconfig.DefaultRuntimeConfig(),
		},
		agentModelState: agentModelState{
			subagentsEnabled: true,
			agentActivity:    make(map[string]AgentActivity),
		},
		turnModelState:  turnModelState{activity: runtimeui.ActivityReady},
		modelSetupState: modelSetupState{configMutationGate: &asyncOperationGate{}},
	}

	if allTodoCompleted(ui.todo) {
		ui.todoLifecycle.CompletionFresh = true
	}
	ui.loadInitialMessages(ui.conversation.Messages())
	ui.syncPromptPlaceholder()
	ui.requestRelayout()
	ui.reconcileLayout()
	return ui
}

func disableViewportKeys(pane *viewport.Model) {
	// Keep page navigation owned by bubbles/viewport. Prompt-oriented arrows and
	// half-page bindings remain disabled so they cannot compete with textarea
	// cursor/history behavior.
	pane.KeyMap.HalfPageUp.SetEnabled(false)
	pane.KeyMap.HalfPageDown.SetEnabled(false)
	pane.KeyMap.Up.SetEnabled(false)
	pane.KeyMap.Down.SetEnabled(false)
	pane.KeyMap.Left.SetEnabled(false)
	pane.KeyMap.Right.SetEnabled(false)
}

func newBubbleKeyMap() bubbleKeyMap {
	return bubbleKeyMap{Submit: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "send message")), Newline: newComposerNewlineBinding(keyboardCapabilityUnknown), Quit: key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "cancel or quit")), PageUp: key.NewBinding(key.WithKeys("pgup"), key.WithHelp("pgup", "scroll")), PageDown: key.NewBinding(key.WithKeys("pgdown"), key.WithHelp("pgdn", "scroll")), ToggleTodo: key.NewBinding(key.WithKeys("ctrl+o"), key.WithHelp("ctrl+o", "tasks")), Transcript: key.NewBinding(key.WithKeys("ctrl+t"), key.WithHelp("ctrl+t", "transcript")), CyclePermission: key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("shift+tab", "cycle permission")), ToggleSkills: key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "skills")), ToggleModel: key.NewBinding(key.WithKeys("ctrl+p"), key.WithHelp("ctrl+p", "switch model"))}
}

func setComposerNewlineHelp(binding *key.Binding, capability keyboardCapability) {
	if binding == nil {
		return
	}
	if capability == keyboardCapabilityDisambiguated {
		binding.SetHelp(composerNewlineEnhanced, "new line")
		return
	}
	binding.SetHelp(composerNewlineFallback, "new line")
}

func (k bubbleKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Submit, k.Newline, k.ToggleModel, k.Quit}
}

func (k bubbleKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Submit, k.Newline, k.Quit}, {k.PageUp, k.PageDown, k.ToggleTodo, k.Transcript}, {k.CyclePermission, k.ToggleSkills, k.ToggleModel}}
}

func (m *bubbleModel) Init() tea.Cmd {
	commands := []tea.Cmd{m.bridge.Next()}
	if m.questionBridge != nil {
		commands = append(commands, m.questionBridge.Next())
	}
	// Reduced motion keeps the caret steady, so the blink loop never starts.
	if !m.reducedMotion {
		commands = append(commands, textarea.Blink)
	}
	commands = append(commands, m.nextAgentEvent())
	commands = append(commands, m.nextMemoryActivity())
	return tea.Batch(commands...)
}

func (m *bubbleModel) nextMemoryActivity() tea.Cmd {
	if m == nil || m.memoryActivities == nil {
		return nil
	}
	activities := m.memoryActivities
	ctx := m.ctx
	return func() tea.Msg {
		if ctx == nil {
			return memoryActivityMsg{activity: <-activities}
		}
		select {
		case activity := <-activities:
			return memoryActivityMsg{activity: activity}
		case <-ctx.Done():
			return nil
		}
	}
}

// spinnerIndicator returns the animated busy frame, or an empty string when
// reduced motion is requested so callers fall back to the static brand mark.
func (m *bubbleModel) spinnerIndicator() string {
	if m == nil || m.reducedMotion {
		return ""
	}
	return m.spinner.View()
}

func (m *bubbleModel) nextAgentEvent() tea.Cmd {
	if m.agentEvents == nil {
		return nil
	}
	events := m.agentEvents
	return func() tea.Msg {
		ev, ok := <-events
		if !ok {
			return nil
		}
		return agentLifecycleMsg{event: ev}
	}
}

func (m *bubbleModel) syncAgentSnapshot() {
	m.agentSnapshotGen++
	if !m.agents.Available() {
		m.agentSnapshot = nil
		m.filteredSnapshot = nil
		m.filteredSnapshotOwner = ""
		m.filteredSnapshotGen = 0
		clear(m.agentActivity)
		return
	}
	m.agentSnapshot = m.agents.List()
	if len(m.agentActivity) == 0 {
		return
	}
	retained := make(map[string]struct{}, len(m.agentSnapshot))
	for _, status := range m.agentSnapshot {
		retained[status.ID] = struct{}{}
	}
	for id := range m.agentActivity {
		if _, ok := retained[id]; !ok {
			delete(m.agentActivity, id)
		}
	}
}

func (m *bubbleModel) modelIDKnown(provider, modelID string) bool {
	if m == nil {
		return false
	}
	for _, candidate := range m.modelCatalogs.Models(provider) {
		if strings.EqualFold(strings.TrimSpace(candidate.ID), strings.TrimSpace(modelID)) {
			return true
		}
	}
	return false
}

func (m *bubbleModel) activeRemoteModel() (modelcatalog.RemoteModel, bool) {
	if m == nil {
		return modelcatalog.RemoteModel{}, false
	}
	for _, candidate := range m.modelCatalogs.Models(m.activeProvider) {
		if strings.EqualFold(strings.TrimSpace(candidate.ID), strings.TrimSpace(m.activeModel)) {
			return candidate, true
		}
	}
	return modelcatalog.RemoteModel{}, false
}
