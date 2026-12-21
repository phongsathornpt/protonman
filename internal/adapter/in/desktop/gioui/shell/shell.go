//go:build desktop || desktop_gio

package shell

import (
	"fmt"
	"image"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/font"
	"gioui.org/gesture"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/x/markdown"

	conversationcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/conversation"
	imageviewercomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/imageviewer"
	inspectorcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/inspector"
	projectsettingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/projectsettings"
	rightbarcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/rightbar"
	runtimecomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/runtime"
	settingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/settings"
	sidebarcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/sidebar"
	sshconnectcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/sshconnect"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
)

// Shell is the Gio desktop host: it owns the window layout, the widget trees it
// renders into, and the per-frame caches. It holds no application logic; every
// user action leaves through Bindings.
type Shell struct {
	theme        *theme
	systemDark   bool
	windowChrome WindowChromeStyle
	maximized    bool

	// bind carries the application actions the Shell invokes. It is supplied by
	// the composition root and defaults to no-ops so a partially wired Shell is
	// still safe to render.
	bind Bindings

	// onSetThemeNow re-points derived render state (the markdown renderer) at a
	// replacement palette. Set once during construction.
	onSetThemeNow func(*Theme)

	sidebarData                  *sidebarcomponent.Component
	windowMinimizeButton         widget.Clickable
	windowMaximizeButton         widget.Clickable
	windowCloseButton            widget.Clickable
	windowTitleClick             gesture.Click
	emptyNewSessionButton        widget.Clickable
	conversationUI               *conversationcomponent.Component
	sessionScrollPositions       uikit.BoundedCache[desktopstate.SessionRef, layout.Position]
	conversationMarkdown         *markdown.Renderer
	conversationCache            map[conversationCacheKey]conversationMarkdownCache
	conversationCacheBytes       int
	conversationCacheOrder       []conversationCacheKey
	conversationCodeCache        map[conversationCacheKey]conversationCodeCache
	conversationCodeCacheBytes   int
	conversationCodeCacheOrder   []conversationCacheKey
	conversationResponseCache    map[conversationCacheKey]conversationResponseCache
	conversationResponseBytes    int
	conversationResponseOrder    []conversationCacheKey
	conversationExpanded         map[conversationCacheKey]bool
	conversationPage             map[conversationCacheKey]int
	conversationExpandButtons    map[conversationCacheKey]*conversationDisclosureButtons
	toolOutputPages              map[conversationCacheKey]*toolOutputPageButtons
	expansionOrder               uikit.BoundedCache[conversationCacheKey, struct{}]
	conversationDescriptions     uikit.BoundedCache[conversationCacheKey, descriptionCacheEntry]
	conversationThinkingExpanded map[conversationCacheKey]bool
	conversationThinkingButtons  map[conversationCacheKey]*widget.Clickable
	activityExpanded             map[string]bool
	activityButtons              map[string]*widget.Clickable
	activityPageAll              map[string]bool
	subagentExpanded             map[string]bool
	subagentButtons              map[string]*widget.Clickable
	transcriptCache              transcriptRowsCache
	conversationThinkingCache    uikit.BoundedCache[conversationCacheKey, thinkingParseCacheEntry]
	toolDiffCache                uikit.BoundedCache[string, toolDiffCacheEntry]
	rightBarToolCache            uikit.BoundedCache[rightBarToolCacheKey, rightBarToolProjection]
	numberedTextCache            uikit.BoundedCache[conversationCacheKey, toolTextCacheEntry]
	inspectorComponent           *inspectorcomponent.Component
	rightBarComponent            *rightbarcomponent.Component
	rightBarSessionKey           string
	rightBarAgentID              string
	rightBarSessionID            string
	rightBarToolCount            map[string]int
	rightBarWidthDirty           bool
	rightBarWidthDirtyAt         time.Time
	authSignInButton             widget.Clickable
	composerError                string
	composerErrorDismiss         widget.Clickable
	focusComposerPending         bool
	composerTextCached           string
	composerTextValid            bool
	composerMentionsCached       []controller.AgentMention
	composerMentionsValid        bool
	activeWorkspace              string
	mentionActive                bool
	mentionDismissed             bool
	mentionDismissedQuery        string
	mentionContext               conversationcomponent.MentionContext
	mentionStateDirty            bool
	mentionWorkspace             string
	skillPopoverVisible          bool
	skillChipButton              widget.Clickable
	skillCloseButton             widget.Clickable
	skillToggleButtons           map[string]*widget.Clickable
	skillToggleList              layout.List
	agentChipButtons             [3]widget.Clickable
	composerImages               []composerImageAttachment
	imageRemoveButtons           [maxComposerImages]widget.Clickable
	composerImageOpenButtons     [maxComposerImages]widget.Clickable
	attachImageButton            widget.Clickable
	composerImageDrafts          map[string][]composerImageAttachment
	composerImageDraftOrder      []string
	imageJobs                    []composerImageJob
	imageTaskPending             bool
	imageTaskResult              chan composerImageTaskResult
	pickImageFiles               func() ([]string, error)
	readClipboardImage           func() (string, bool, error)
	readClipboardFilePaths       func() ([]string, error)
	readClipboardText            func() string
	readClipboardContent         func() composerClipboardContent
	composerPasteTag             int
	composerDropTag              int
	transcriptDropTag            int
	externalDropEnabled          bool
	externalDropActive           bool
	externalDropHoverZone        externalDropZone
	externalDropTransition       externalDropTransitionState
	animEpoch                    time.Time
	animFrameScheduledFor        time.Time
	externalDropSnapshot         atomic.Pointer[externalDropZoneSnapshot]
	mentionItems                 []conversationcomponent.MentionItem
	mentionSelectedIndex         int
	mentionCache                 workspaceMentionCache
	codeCopyButtons              map[string]*widget.Clickable
	codeCopiedAt                 map[string]time.Time
	messageCopyButtons           map[string]*widget.Clickable
	messageCopiedAt              map[string]time.Time
	userRetryButtons             map[string]*widget.Clickable
	toolExpanded                 map[string]bool
	toolExpandButtons            map[string]*widget.Clickable
	permissionButtons            map[string]map[string]*widget.Clickable
	permissionButtonLive         map[string]struct{}
	permissionButtonRevision     uint64
	permissionButtonRevisionSet  bool
	permissionRawToggles         map[string]bool
	permissionRawClickable       map[string]*widget.Clickable
	permissionCopyButtons        map[string]*widget.Clickable
	permissionCopiedAt           map[string]time.Time
	questionStates               map[string]*questionInteractionState
	activeQuestionRequestID      string
	activeSessionID              string
	activeSessionAgentID         string
	syncRevision                 uint64

	// User-draggable pane preferences in dp. Zero selects the responsive
	// defaults; effective widths are resolved per frame against window space.
	sidebarWidth     unit.Dp
	inspectorWidth   unit.Dp
	sidebarResizer   paneResizer
	inspectorResizer paneResizer
	// Revision-keyed caches for snapshot conversions that Layout would
	// otherwise rebuild (and allocate) on every frame before the callee's
	// own revision gate can early-out.
	mcpSyncRevision         uint64
	mcpSyncSet              bool
	providerItemsRevision   uint64
	providerItemsSet        bool
	cachedProviderItems     []settingscomponent.ProviderItem
	permissionDraftRevision uint64
	permissionDraftSet      bool
	cachedPermissionDraft   settingscomponent.PermissionsDraft
	sshProfilesRevision     uint64
	sshProfilesSet          bool
	cachedSSHProfiles       []sshconnectcomponent.Profile
	chromeCache             uikit.Chrome
	chromeCacheTheme        *Theme

	settingsComponent           *settingscomponent.Component
	projectSettingsComponent    *projectsettingscomponent.Component
	projectSettingsOpen         bool
	projectSettingsProjectID    string
	projectSettingsFocusPending bool
	runtimeComponent            *runtimecomponent.Component

	sshConnectComponent         *sshconnectcomponent.Component
	sshConnectActiveID          string
	shellRemoteConnectionButton widget.Clickable
	browsePrivateKey            func() (string, error)

	imageViewerComponent       *imageviewercomponent.Component
	imageViewerOpen            bool
	imageViewerOwner           string
	imageViewerItems           []imageviewercomponent.Item
	imageViewerIndex           int
	imageViewerZoom            float64
	imageViewerFit             bool
	imageViewerRotation        int
	imageViewerImageCache      map[string]viewerImageCacheEntry
	imageViewerImageOrder      []string
	imageViewerImageCacheBytes int64
	viewerAttachmentButtons    map[string]*widget.Clickable
	openSystemPath             func(string)
	activeSessionTitle         string

	tailFollowBeforeOverlay bool

	// Shell chrome state
	shellProjectButtons         map[string]*widget.Clickable
	shellProjectSettingsButtons map[string]*widget.Clickable
	shellPluginsButton          widget.Clickable
	shellProjectsToggle         widget.Clickable
	shellSessionsToggle         widget.Clickable
	shellProjectsCollapsed      bool
	shellSessionsCollapsed      bool
	shellSessionList            layout.List
	conversationLayoutButton    widget.Clickable

	// Antigravity-style host switcher and remote folder picker state
	shellHostFilter         string
	shellHostMenuOpen       bool
	shellHostTriggerButton  widget.Clickable
	shellHostMenuBackdrop   widget.Clickable
	shellHostNoticeBtn      widget.Clickable
	shellHostButtons        map[string]*widget.Clickable
	shellHostManageButton   widget.Clickable
	shellHostAddProjectBtn  widget.Clickable
	shellExpandedProjectID  string
	shellShowAllSessions    bool
	shellShowAllButton      widget.Clickable
	remotePickerMu          sync.Mutex
	remotePickerOpen        bool
	remotePickerAgentID     string
	remotePickerHostLabel   string
	remotePickerPath        string
	remotePickerParent      string
	remotePickerEntries     []controller.RemoteDirEntry
	remotePickerSelected    string
	remotePickerLoading     bool
	remotePickerError       string
	remotePickerCallback    func(string)
	remotePickerConfirmText string
	remotePickerCloseBtn    widget.Clickable
	remotePickerCancelBtn   widget.Clickable
	remotePickerConfirmBtn  widget.Clickable
	remotePickerUpBtn       widget.Clickable
	remotePickerList        layout.List
	remotePickerPendingHost string
	remotePickerRowBtns     map[string]*widget.Clickable
	remotePickerBackdrop    widget.Clickable

	// Settings Providers tab widgets
	backgroundAttentionButton widget.Clickable
}

// New builds the Shell for a resolved theme and a set of application actions.
// Bindings are defaulted to no-ops, so a caller that wires only some actions
// still gets a Shell that renders and handles input safely.
func New(theme *Theme, bind Bindings) *Shell {
	shell := &Shell{
		theme:                        theme,
		bind:                         bind.withDefaults(),
		sidebarData:                  sidebarcomponent.New(),
		conversationUI:               conversationcomponent.New(maxComposerDrafts),
		sessionScrollPositions:       uikit.NewBoundedCache[desktopstate.SessionRef, layout.Position](maxComposerDrafts),
		inspectorComponent:           inspectorcomponent.New(),
		rightBarComponent:            rightbarcomponent.New(),
		rightBarToolCount:            make(map[string]int),
		settingsComponent:            settingscomponent.New(),
		projectSettingsComponent:     projectsettingscomponent.New(),
		sshConnectComponent:          sshconnectcomponent.New(),
		browsePrivateKey:             defaultBrowsePrivateKey,
		imageViewerComponent:         imageviewercomponent.New(),
		imageViewerImageCache:        make(map[string]viewerImageCacheEntry),
		openSystemPath:               defaultOpenSystemPath,
		runtimeComponent:             runtimecomponent.New(),
		conversationMarkdown:         newMarkdownRenderer(theme),
		conversationCache:            make(map[conversationCacheKey]conversationMarkdownCache),
		conversationCodeCache:        make(map[conversationCacheKey]conversationCodeCache),
		conversationResponseCache:    make(map[conversationCacheKey]conversationResponseCache),
		focusComposerPending:         true,
		mentionStateDirty:            true,
		skillToggleButtons:           make(map[string]*widget.Clickable),
		skillToggleList:              layout.List{Axis: layout.Vertical},
		composerImageDrafts:          make(map[string][]composerImageAttachment),
		pickImageFiles:               defaultPickImageFiles,
		conversationExpanded:         make(map[conversationCacheKey]bool),
		conversationPage:             make(map[conversationCacheKey]int),
		conversationExpandButtons:    make(map[conversationCacheKey]*conversationDisclosureButtons),
		expansionOrder:               uikit.NewBoundedCache[conversationCacheKey, struct{}](maxConversationExpansionKeys),
		conversationThinkingExpanded: make(map[conversationCacheKey]bool),
		conversationThinkingButtons:  make(map[conversationCacheKey]*widget.Clickable),
		conversationThinkingCache:    uikit.NewBoundedCache[conversationCacheKey, thinkingParseCacheEntry](maxThinkingParseCacheEntries),
		toolDiffCache:                uikit.NewBoundedCache[string, toolDiffCacheEntry](maxToolDiffCacheEntries),
		rightBarToolCache:            uikit.NewBoundedCache[rightBarToolCacheKey, rightBarToolProjection](maxRightBarToolCacheEntries),
		numberedTextCache:            uikit.NewBoundedCache[conversationCacheKey, toolTextCacheEntry](maxToolDiffCacheEntries),
		conversationDescriptions:     uikit.NewBoundedCache[conversationCacheKey, descriptionCacheEntry](maxConversationDescriptionCacheEntries),
		permissionButtons:            make(map[string]map[string]*widget.Clickable),
		permissionButtonLive:         make(map[string]struct{}),
		permissionRawToggles:         make(map[string]bool),
		permissionRawClickable:       make(map[string]*widget.Clickable),
		permissionCopyButtons:        make(map[string]*widget.Clickable),
		permissionCopiedAt:           make(map[string]time.Time),
		questionStates:               make(map[string]*questionInteractionState),
		codeCopyButtons:              make(map[string]*widget.Clickable),
		codeCopiedAt:                 make(map[string]time.Time),
		shellProjectButtons:          make(map[string]*widget.Clickable),
		shellProjectSettingsButtons:  make(map[string]*widget.Clickable),
		shellSessionList:             layout.List{Axis: layout.Vertical},
	}
	shell.inspectorComponent.SetVisible(true)
	shell.rightBarComponent.SetChangeHandler(shell.handleRightBarStateChange)
	shell.settingsComponent.SetRemoteHooks(settingscomponent.RemoteHooks{
		Dirty:       shell.sshConnectComponent.Dirty,
		Discard:     shell.sshConnectComponent.Discard,
		OnEscape:    shell.sshConnectComponent.HandleEscape,
		InDetail:    shell.sshConnectComponent.InDetail,
		BackToList:  shell.sshConnectComponent.OpenList,
		InlineGuard: true,
	})
	shell.onSetThemeNow = func(next *Theme) {
		shell.conversationMarkdown.Config.DefaultFont = next.TextFont(font.Normal)
		shell.conversationMarkdown.Config.DefaultColor = next.Colors.OnSurface
		shell.conversationMarkdown.Config.InteractiveColor = next.Colors.Primary
	}
	return shell
}

// newMarkdownRenderer builds the transcript renderer bound to a palette.
func newMarkdownRenderer(theme *Theme) *markdown.Renderer {
	renderer := markdown.NewRenderer()
	renderer.Config.DefaultFont = theme.TextFont(font.Normal)
	renderer.Config.MonospaceFont = theme.MonoFont(font.Normal)
	renderer.Config.DefaultSize = textChatBody
	renderer.Config.H1Size = 18
	renderer.Config.H2Size = 16
	renderer.Config.H3Size = 15
	renderer.Config.H4Size = 15
	renderer.Config.H5Size = 15
	renderer.Config.H6Size = textChatBody
	renderer.Config.DefaultColor = theme.Colors.OnSurface
	renderer.Config.InteractiveColor = theme.Colors.Secondary
	return renderer
}

func (s *Shell) handleGlobalShortcuts(gtx layout.Context, snapshot controller.Snapshot) {
	if s.imageViewerOpen {
		for {
			event, ok := gtx.Event(
				key.Filter{Name: key.NameEscape},
				key.Filter{Name: key.NameLeftArrow},
				key.Filter{Name: key.NameRightArrow},
			)
			if !ok {
				break
			}
			ev, ok := event.(key.Event)
			if !ok || ev.State != key.Press {
				continue
			}
			switch ev.Name {
			case key.NameEscape:
				s.closeImageViewer()
				gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
			case key.NameLeftArrow:
				s.imageViewerPrev()
			case key.NameRightArrow:
				s.imageViewerNext()
			}
		}
		return
	}
	if s.rightBarComponent != nil && s.rightBarComponent.TerminalFocused() {
		return
	}
	for {
		event, ok := gtx.Event(
			key.Filter{Name: "B", Required: key.ModShortcut},
			key.Filter{Name: "I", Required: key.ModShortcut},
			key.Filter{Name: "N", Required: key.ModShortcut},
			key.Filter{Name: "K", Required: key.ModShortcut},
			key.Filter{Name: "F", Required: key.ModShortcut},
			key.Filter{Name: "F", Required: key.ModShortcut | key.ModCtrl},
			key.Filter{Name: ",", Required: key.ModShortcut},
			key.Filter{Name: "M", Required: key.ModAlt},
			key.Filter{Name: "R", Required: key.ModAlt},
			key.Filter{Name: "P", Required: key.ModAlt},
			key.Filter{Name: "P", Required: key.ModShortcut | key.ModShift},
			key.Filter{Name: key.NameF2},
			key.Filter{Name: key.NameDeleteBackward, Required: key.ModShortcut},
			key.Filter{Name: key.NameEscape},
		)
		if !ok {
			break
		}
		if ev, ok := event.(key.Event); ok && ev.State == key.Press {
			if s.isRemotePickerOpen() {
				if ev.Name == key.NameEscape {
					s.closeRemoteFolderPicker()
				}
				continue
			}
			if s.projectSettingsOpen {
				if ev.Name == key.NameEscape {
					s.closeProjectSettings()
				}
				continue
			}
			if s.settingsComponent.IsOpen() && ev.Name != "," && ev.Name != key.NameEscape {
				continue
			}

			switch ev.Name {
			case "B":
				s.sidebarData.ToggleVisible()
			case "I":
				s.toggleRightBar(windowWidthDp(gtx))
			case "N":
				if snapshot.Connection == controller.ConnectionConnected && !snapshot.CreatingSession {
					s.bind.NewSession()
				}
			case "K", "F":
				if ev.Name == "F" && ev.Modifiers.Contain(key.ModShortcut) && ev.Modifiers.Contain(key.ModCtrl) {
					s.bind.Window.ToggleMaximize(s.maximized)
					break
				}
				s.sidebarData.SetVisible(true)
				s.sidebarData.FocusSearch(gtx)
			case ",":
				if s.settingsComponent.IsOpen() {
					s.settingsComponent.RequestClose(func() {
						gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
					})
				} else {
					s.openSettingsModal()
					gtx.Execute(key.FocusCmd{Tag: nil})
				}
			case "M":
				if s.runtimeComponent.Widgets().ModelPopoverVisible {
					s.closePopovers()
					gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
				} else if session, ok := selectedSession(snapshot.State); ok && s.composerEditable(session, snapshot) {
					s.openModelPopover()
				}
			case "R":
				if s.runtimeComponent.Widgets().ReasoningPopoverVisible {
					s.closePopovers()
					gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
				} else if session, ok := selectedSession(snapshot.State); ok && s.composerEditable(session, snapshot) {
					s.openReasoningPopover()
				}
			case "P":
				if ev.Modifiers.Contain(key.ModShortcut) && ev.Modifiers.Contain(key.ModShift) {
					if session, ok := selectedSession(snapshot.State); ok {
						s.bind.TogglePinSession(session.AgentID, session.ID)
					}
					break
				}
				if s.runtimeComponent.Widgets().PermissionModePopoverVisible {
					s.closePopovers()
					gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
				} else if session, ok := selectedSession(snapshot.State); ok && s.composerEditable(session, snapshot) {
					s.openPermissionModePopover()
				}
			case key.NameF2:
				if session, ok := selectedSession(snapshot.State); ok {
					s.sidebarData.SetVisible(true)
					s.sidebarData.BeginRename(gtx, session.AgentID, session.ID, sidebarSessionTitle(snapshot, session))
				}
			case key.NameDeleteBackward:
				if ev.Modifiers.Contain(key.ModShortcut) {
					if session, ok := selectedSession(snapshot.State); ok {
						s.sidebarData.RequestDelete(session.AgentID, session.ID, sidebarSessionTitle(snapshot, session))
					}
				}
			case key.NameEscape:
				if s.mentionActive {
					s.mentionDismissed = true
					s.mentionDismissedQuery = s.mentionContext.Query
					s.mentionActive = false
					break
				}
				if s.settingsComponent.IsOpen() {
					s.settingsComponent.HandleEscape(func() {
						gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
					})
					break
				}
				if s.shellHostMenuOpen {
					s.shellHostMenuOpen = false
					break
				}
				if s.hasRuntimePopoverOpen() {
					s.closePopovers()
					gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
					break
				}
				if s.sidebarData.EditingSessionID() != "" {
					s.sidebarData.ClearRename()
					gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
					break
				}
				if s.sidebarData.SearchExpanded() {
					s.sidebarData.CloseSearch()
					gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
				}
			}
		}
	}
}

func sidebarSessionTitle(snapshot controller.Snapshot, session desktopstate.SessionState) string {
	title := strings.TrimSpace(session.Title)
	key := sidebarcomponent.SessionWidgetKey(session.ID, session.AgentID)
	if custom := strings.TrimSpace(snapshot.CustomTitles[key]); custom != "" {
		title = custom
	}
	if title == "" {
		title = "Untitled conversation"
	}
	return title
}

// SetSystemDark records the last observed OS appearance so render paths can
// display the "System" theme without probing the OS themselves. It is updated
// from the Gio event-loop goroutine alongside SetTheme.
func (s *Shell) SetSystemDark(dark bool) {
	s.systemDark = dark
}

// SetWindowChromeStyle selects the platform-specific window chrome layout.
// It must be set once by the composition root before the first frame.
func (s *Shell) SetWindowChromeStyle(style WindowChromeStyle) {
	s.windowChrome = style
}

// SetMaximized records the OS window mode so the custom title-bar control can
// switch between maximize and restore glyphs. It reports whether the state
// changed so the caller can request a repaint. Updated from the Gio event loop.
func (s *Shell) SetMaximized(maximized bool) bool {
	if s.maximized == maximized {
		return false
	}
	s.maximized = maximized
	return true
}

// SetTheme swaps the resolved palette and discards render state that was
// measured against the old one, so the next frame is laid out from scratch.
func (s *Shell) SetTheme(theme *Theme) {
	if theme == nil || theme == s.theme {
		return
	}
	s.theme = theme
	// Cached spans embed the renderer palette, so they cannot survive a theme
	// change. Clear the entries and reset the accounting together; resetting
	// only the byte counters would leave the old spans outside the budget.
	clear(s.conversationCache)
	clear(s.conversationCodeCache)
	clear(s.conversationResponseCache)
	s.conversationCacheOrder = s.conversationCacheOrder[:0]
	s.conversationCodeCacheOrder = s.conversationCodeCacheOrder[:0]
	s.conversationResponseOrder = s.conversationResponseOrder[:0]
	s.conversationCacheBytes = 0
	s.conversationCodeCacheBytes = 0
	s.conversationResponseBytes = 0
	s.conversationThinkingCache.Reset()
	s.conversationDescriptions.Reset()
	s.numberedTextCache.Reset()
	s.toolDiffCache.Reset()
	s.rightBarToolCache.Reset()
	s.onSetThemeNow(theme)
}

// Layout renders one frame from the controller snapshot.
func (s *Shell) Layout(gtx layout.Context, snapshot controller.Snapshot) layout.Dimensions {
	s.externalDropEnabled = false
	s.syncRevision = snapshot.Revision
	s.syncSessionButtons(snapshot)
	s.syncConversation(snapshot.State)
	s.syncRightBar(snapshot)
	s.syncRuntimeEditors(snapshot.State)
	s.syncMCPIntegrationEditors(snapshot.State)
	if s.focusComposerPending && !s.settingsComponent.IsOpen() && !s.projectSettingsOpen {
		s.focusComposerPending = false
		gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
	}
	if s.projectSettingsOpen && s.projectSettingsFocusPending && s.projectSettingsComponent != nil {
		s.projectSettingsFocusPending = false
		gtx.Execute(key.FocusCmd{Tag: s.projectSettingsComponent.NameEditor()})
	}
	s.handleGlobalShortcuts(gtx, snapshot)
	paint.Fill(gtx.Ops, s.theme.Colors.Surface)
	windowWidth := windowWidthDp(gtx)
	panes := s.resolvePanes(windowWidth)

	workspace := func(gtx layout.Context) layout.Dimensions {
		mainWorkspace := func(gtx layout.Context) layout.Dimensions {
			children := make([]layout.FlexChild, 0, 3)
			if s.sidebarData.Visible() {
				children = append(children,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X = gtx.Dp(panes.sidebarWidth)
						gtx.Constraints.Max.X = gtx.Dp(panes.sidebarWidth)
						return s.layoutReferenceSidebar(gtx, snapshot, panes.sidebarWidth)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return s.layoutVerticalDivider(gtx)
					}),
				)
			}
			children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return s.layoutMainWithPanes(gtx, snapshot, windowWidth, panes)
			}))
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, children...)
		}
		if s.projectSettingsOpen {
			return layout.Stack{Alignment: layout.NW}.Layout(gtx,
				layout.Stacked(mainWorkspace),
				layout.Stacked(func(gtx layout.Context) layout.Dimensions {
					return s.layoutProjectSettingsModal(gtx, snapshot)
				}),
			)
		}
		return mainWorkspace(gtx)
	}
	dims := layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutMainTitleBar(gtx, snapshot, windowWidth)
		}),
		layout.Flexed(1, workspace),
	)
	if !s.settingsComponent.IsOpen() && !s.projectSettingsOpen && !s.sidebarData.HasDeleteTarget() && !s.isRemotePickerOpen() {
		s.layoutSidebarResizer(gtx, panes, windowWidth, dims.Size.Y)
	}
	s.maybePersistRightBarWidth(gtx)
	if s.sidebarData.HasDeleteTarget() {
		s.sidebarData.LayoutDeleteModal(gtx, s.sidebarViewInput(snapshot, panes.sidebarWidth))
	}
	if s.settingsComponent.IsOpen() {
		s.layoutSettingsModal(gtx, snapshot)
	}
	s.layoutRemoteFolderPickerModal(gtx)
	if s.windowChrome == WindowChromeMacOS {
		s.layoutMacOSTrafficLightsOverlay(gtx)
	}
	s.RefreshExternalDropZones(gtx.Source)
	return dims
}

// windowWidthDp converts the full window width from pixels to dp. Gio
// constraints are in pixels, so a raw unit.Dp cast is only correct at
// PxPerDp == 1 and diverges on HiDPI displays.
func windowWidthDp(gtx layout.Context) unit.Dp {
	if gtx.Constraints.Max.X <= 0 {
		return 0
	}
	return gtx.Metric.PxToDp(gtx.Constraints.Max.X)
}

func (s *Shell) layoutVerticalDivider(gtx layout.Context) layout.Dimensions {
	gtx.Constraints.Min.X = gtx.Dp(1)
	gtx.Constraints.Max.X = gtx.Dp(1)
	paint.FillShape(gtx.Ops, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.72), clip.Rect{
		Max: image.Pt(gtx.Dp(1), gtx.Constraints.Max.Y),
	}.Op())
	return layout.Dimensions{Size: image.Pt(gtx.Dp(1), gtx.Constraints.Max.Y)}
}

func (s *Shell) layoutHorizontalDivider(gtx layout.Context) layout.Dimensions {
	gtx.Constraints.Min.Y = gtx.Dp(1)
	gtx.Constraints.Max.Y = gtx.Dp(1)
	paint.FillShape(gtx.Ops, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.72), clip.Rect{
		Max: image.Pt(gtx.Constraints.Max.X, gtx.Dp(1)),
	}.Op())
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, gtx.Dp(1))}
}

func (s *Shell) layoutMain(gtx layout.Context, snapshot controller.Snapshot, windowWidth unit.Dp) layout.Dimensions {
	return s.layoutMainWithPanes(gtx, snapshot, windowWidth, s.resolvePanes(windowWidth))
}

func (s *Shell) layoutMainWithPanes(gtx layout.Context, snapshot controller.Snapshot, windowWidth unit.Dp, panes paneLayoutState) layout.Dimensions {
	if !s.imageViewerOpen {
		return s.layoutMainWithPanesContent(gtx, snapshot, windowWidth, panes)
	}
	return layout.Stack{Alignment: layout.NW}.Layout(gtx,
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return s.layoutMainWithPanesContent(gtx, snapshot, windowWidth, panes)
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return s.layoutImageViewer(gtx, snapshot)
		}),
	)
}

func (s *Shell) layoutMainWithPanesContent(gtx layout.Context, snapshot controller.Snapshot, windowWidth unit.Dp, panes paneLayoutState) layout.Dimensions {
	session, ok := selectedSession(snapshot.State)
	if !ok {
		return s.roundedSurface(gtx, shapeNone, s.theme.Colors.Surface, func(gtx layout.Context) layout.Dimensions {
			return s.layoutMainEmptyState(gtx, snapshot)
		})
	}
	if panes.showInspector && (s.rightBarComponent.Expanded() || !panes.inspectorDocked) {
		return s.layoutRightBar(gtx, session, snapshot, true)
	}
	if !panes.showInspector {
		return s.layoutConversationPane(gtx, session, snapshot)
	}
	rightBarWidth := panes.inspectorWidth
	if rightBarWidth <= 0 {
		rightBarWidth = rightbarcomponent.PanelWidth
	}
	dims := layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return s.layoutConversationPane(gtx, session, snapshot)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutVerticalDivider(gtx)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutRightBarFixed(gtx, session, snapshot, rightBarWidth, false)
		}),
	)
	if !s.settingsComponent.IsOpen() && !s.projectSettingsOpen && !s.sidebarData.HasDeleteTarget() {
		s.layoutInspectorResizer(gtx, panes, windowWidth, dims.Size.Y)
	}
	return dims
}

func (s *Shell) layoutConversationPane(gtx layout.Context, session desktopstate.SessionState, snapshot controller.Snapshot) layout.Dimensions {
	dropProgress := s.externalDropOverlayProgress(gtx)
	children := make([]layout.FlexChild, 0, 5)
	// Resolve drop enablement before laying out the transcript so the timeline
	// and composer publish consistent hit-test state in the same frame.
	s.externalDropEnabled = s.composerEditable(session, snapshot)
	if !s.externalDropEnabled {
		s.ClearExternalDropHover()
	}

	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return s.layoutConversationHeader(gtx, session, snapshot)
	}))

	if target := backgroundAttentionTarget(snapshot.State, session.AgentID, session.ID); target != nil {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutBackgroundAttentionBanner(gtx, *target)
		}))
	}

	children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		return s.layoutConversationWithSnapshot(gtx, session, snapshot)
	}))

	if permission := activePermission(snapshot.State, session.ID, session.AgentID); permission != nil {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			return layout.Stack{Alignment: layout.Center}.Layout(gtx, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min = image.Point{}
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(uikit.ComposerMaxWidth))
				return uikit.Inset{Top: 4, Bottom: 4, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutPermissionPanel(gtx, snapshot.State, *permission)
				})
			}))
		}))
	}

	question := activeQuestion(snapshot.State, session.ID, session.AgentID)
	if question == nil {
		if s.activeQuestionRequestID != "" {
			delete(s.questionStates, s.activeQuestionRequestID)
			s.activeQuestionRequestID = ""
		}
	} else {
		s.activeQuestionRequestID = question.RequestID
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			return layout.Stack{Alignment: layout.Center}.Layout(gtx, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min = image.Point{}
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(uikit.ComposerMaxWidth))
				return uikit.Inset{Top: 4, Bottom: 4, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutQuestionPanel(gtx, snapshot.State, *question)
				})
			}))
		}))
	}

	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return s.layoutComposerWithDrop(gtx, session, snapshot, dropProgress)
	}))

	// Record and replay the content with the original full-width constraints
	// instead of wrapping it in layout.Stack: Stack clears Constraints.Min,
	// which would collapse the Flex to its widest child and left-anchor the
	// conversation column on wide windows.
	macro := op.Record(gtx.Ops)
	dims := layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, children...)
	content := macro.Stop()
	content.Add(gtx.Ops)
	if dropProgress > 0 {
		s.layoutConversationDropTint(gtx, dropProgress)
	}
	return dims
}

// backgroundAttentionTarget resolves which foreign session is waiting for the
// user, or nil when nothing needs attention. It performs no layout and emits
// no input operations, so layoutConversationPane can decide cheaply whether
// to append the banner child without laying anything out twice.
type backgroundAttention struct {
	agentID   string
	sessionID string
	title     string
	kind      string
}

func backgroundAttentionTarget(state desktopstate.State, currentAgentID, currentSessionID string) *backgroundAttention {
	var targetAgentID, targetSessionID, targetTitle, targetKind string
	for _, p := range state.PermissionInbox {
		if p.SessionID != currentSessionID || p.AgentID != "" && p.AgentID != currentAgentID {
			targetAgentID = p.AgentID
			targetSessionID = p.SessionID
			targetTitle = p.Title
			targetKind = "permission"
			break
		}
	}
	if targetSessionID == "" {
		for _, q := range state.QuestionInbox {
			if q.SessionID != currentSessionID || q.AgentID != "" && q.AgentID != currentAgentID {
				targetAgentID = q.AgentID
				targetSessionID = q.SessionID
				if len(q.Questions) > 0 {
					targetTitle = q.Questions[0].Question
				} else {
					targetTitle = "question"
				}
				targetKind = "question"
				break
			}
		}
	}
	if targetSessionID == "" {
		return nil
	}
	if targetAgentID == "" {
		if session, ok := controller.SessionByID(state, targetSessionID); ok {
			targetAgentID = session.AgentID
		}
	}
	sessionName := controller.SessionTitle(state, targetSessionID)
	return &backgroundAttention{
		agentID:   targetAgentID,
		sessionID: targetSessionID,
		title:     fmt.Sprintf("%s %q is waiting for %s: %s", "⚠️", sessionName, targetKind, targetTitle),
		kind:      targetKind,
	}
}

func (s *Shell) layoutBackgroundAttentionBanner(gtx layout.Context, target backgroundAttention) layout.Dimensions {
	if target.sessionID == "" {
		return layout.Dimensions{}
	}
	if s.backgroundAttentionButton.Clicked(gtx) {
		s.bind.SelectSession(target.agentID, target.sessionID)
	}

	return layout.Stack{Alignment: layout.Center}.Layout(gtx, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = 0
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(uikit.ConversationContentMaxWidth))
		return uikit.Inset{Top: 6, Bottom: 4, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return s.roundedBorderSurface(gtx, shapeSmall, s.theme.Colors.WarningContainer, s.theme.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 6, Bottom: 6, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return s.layoutLabel(gtx, target.title, textBodySmall, font.Medium, s.theme.Colors.OnWarningContainer, 1)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								target := target
								return s.layoutButton(gtx, &s.backgroundAttentionButton, "Jump to session", true, func() {
									s.bind.SelectSession(target.agentID, target.sessionID)
								})
							})
						}),
					)
				})
			})
		})
	}))
}

func (s *Shell) layoutMainEmptyState(gtx layout.Context, snapshot controller.Snapshot) layout.Dimensions {
	title, body, ready := mainEmptyStateCopy(snapshot.State)
	return s.layoutCenteredCard(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return s.layoutLabel(gtx, title, textDisplaySmall, font.SemiBold, s.theme.Colors.OnSurface, 2)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.UniformInset(10).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutLabel(gtx, body, textBodyLarge, font.Normal, s.theme.Colors.OnSurfaceVariant, 5)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if len(snapshot.State.Sessions) != 0 {
					return layout.Dimensions{}
				}
				label := "New conversation"
				if snapshot.CreatingSession {
					label = "Creating…"
				}
				return uikit.UniformInset(10).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutPrimaryButton(gtx, &s.emptyNewSessionButton, label, ready && snapshot.Connection == controller.ConnectionConnected && !snapshot.CreatingSession, s.bind.NewSession)
				})
			}),
		)
	})
}

func mainEmptyStateCopy(state desktopstate.State) (title, body string, ready bool) {
	if len(state.Projects) == 0 {
		return "Start with a project", "Choose an existing project from the sidebar to begin. Projects are created from workspace conversations; adding a new project or folder isn’t available in this screen yet.", false
	}
	if state.ActiveProjectID == "" {
		return "Select a project", "1. Choose a project in the sidebar.\n2. Start a conversation to begin working. Your conversations stay with the agent that started them.", false
	}
	return "Your workspace is ready", "Start a conversation to begin working. Your conversations stay with the agent that started them.", true
}

func selectedSession(state desktopstate.State) (desktopstate.SessionState, bool) {
	for _, session := range state.Sessions {
		if session.ID == state.ActiveSessionID {
			return session, true
		}
	}
	return desktopstate.SessionState{}, false
}
