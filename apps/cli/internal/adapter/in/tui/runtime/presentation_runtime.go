package runtime

import (
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/convstate"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/permissionpolicy"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/transcriptutil"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/state/agentui"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/state/runtimeui"
	tuihistory "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/history"
	agentpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/agent"
	panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/agentprofile"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelcatalog"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelprofile"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
	"github.com/phongsathornpt/protonman/packages/shared/buildinfo"
)

func promptPlaceholder(hasRunner bool) string {
	if !hasRunner {
		return "Message or /command…"
	}
	return "Ask universal to build, test, or type / for commands…"
}

func (m *bubbleModel) resetTranscript() {
	history := m.ensureHistoryState()
	history.Reset()
	m.conversationViewport.setFollowing(true)
	if m.panes.showTranscript {
		m.refreshTranscriptViewport(true)
		return
	}
	// A hidden transcript overlay must not materialize the full rendered
	// transcript or hold a stale copy of the cleared conversation.
	m.panes.transcriptTailOnly = false
	m.panes.transcriptTailStale = false
	m.panes.transcript.SetContent("")
	history.ReleaseAlternateRenderCache()
	history.ReleaseRawTextCache()
}

func composerUsableWidth(terminalWidth int) int {
	return max(1, terminalWidth)
}

func (m *bubbleModel) promptView() string {
	if m.panes.bottom == nil || m.panes.bottom.prompt() == nil {
		return ""
	}
	profile := m.layoutProfile()
	if profile.Mode == panecommon.LayoutTiny || m.layout.width < 24 {
		width := composerUsableWidth(m.layout.width)
		lines := normalizePromptLines(m.panes.bottom.prompt().View(), width)
		for index, line := range lines {
			lines[index] = textview.FitLines(line, width)
		}
		return strings.Join(lines, "\n")
	}
	return m.renderComposerCard()
}

func (m *bubbleModel) renderComposerCard() string {
	totalWidth := m.layout.width
	if totalWidth <= 0 {
		totalWidth = defaultBubbleWidth
	}
	innerUsableWidth := composerUsableWidth(totalWidth)
	icons := tuistyle.OrUnicodeIcons(m.icons)
	prompt := m.panes.bottom.prompt()
	focused := prompt.Focused()
	bashMode := m.panes.bottom.bashMode()

	borderStyle := tuistyle.ComposerBorderNormal
	borderID := 0
	switch {
	case m.permissionView() != nil:
		borderStyle = tuistyle.ComposerBorderWarning
		borderID = 1
	case m.service != nil && m.service.Mode() == permission.ModeDeny:
		borderStyle = tuistyle.ComposerBorderError
		borderID = 2
	case bashMode:
		borderStyle = tuistyle.ComposerBorderBash
		borderID = 3
	case m.planMode:
		borderStyle = tuistyle.ComposerBorderPlan
		borderID = 4
	case focused:
		borderStyle = tuistyle.ComposerBorderFocused
		borderID = 5
	}

	railKey := composerRailCacheKey{
		width:      totalWidth,
		borderID:   borderID,
		bashMode:   bashMode,
		planMode:   m.planMode,
		showHeader: m.layoutProfile().ShowHeader,
		profile:    m.agentProfile,
		model:      m.activeModel,
		reasoning:  string(m.reasoningEffort),
		permission: m.permissionModeLabel(),
		submitKey:  m.keys.Submit.Help().Key,
		newlineKey: m.keys.Newline.Help().Key,
		icons:      icons,
	}
	var topBorder, bottomBorder string
	if m.composerTopValid && m.composerTopKey == railKey {
		topBorder = m.composerTopVal
	} else {
		topBorder = m.buildComposerTopRail(totalWidth, borderStyle, icons)
		m.composerTopKey = railKey
		m.composerTopVal = topBorder
		m.composerTopValid = true
	}
	if m.composerBottomValid && m.composerBottomKey == railKey {
		bottomBorder = m.composerBottomVal
	} else {
		bottomBorder = m.buildComposerBottomRail(totalWidth, borderStyle, icons)
		m.composerBottomKey = railKey
		m.composerBottomVal = bottomBorder
		m.composerBottomValid = true
	}

	rows := make([]string, 0, 8)
	rows = append(rows, topBorder)

	// Attachments strip (if any)
	if m.panes.bottom.composer.attachments.Len() > 0 {
		chips := m.panes.bottom.composer.attachments.RenderChips(innerUsableWidth, icons)
		if chips != "" {
			rows = append(rows, m.formatComposerCardRow(chips, innerUsableWidth, borderStyle, icons))
		}
	}

	// Textarea lines. Bubbles computes its wrap width and row padding with
	// grapheme-width helpers, so trim that padding and re-wrap with the same
	// wcwidth accounting as the Bubble Tea renderer.
	promptLines := normalizePromptLines(prompt.View(), innerUsableWidth)
	for _, line := range promptLines {
		rows = append(rows, m.formatComposerCardRow(line, innerUsableWidth, borderStyle, icons))
	}

	rows = append(rows, bottomBorder)
	return strings.Join(rows, "\n")
}

func normalizePromptLines(view string, width int) []string {
	lines := make([]string, 0, strings.Count(view, "\n")+1)
	for _, raw := range strings.Split(view, "\n") {
		// Bubbles pads each rendered row with plain trailing spaces. Styled
		// spaces (cursor blocks, selection) close with an escape sequence and
		// are therefore preserved by trimming only raw ASCII spaces.
		raw = strings.TrimRight(raw, " ")
		// Keep HardWrapLines here rather than Thai word-boundary wrapping so
		// rendered rows stay aligned with live bubbles/v2/textarea cursor math.
		lines = append(lines, textview.HardWrapLines(raw, width)...)
	}
	return lines
}

func (m *bubbleModel) formatComposerCardRow(content string, innerWidth int, _ lipgloss.Style, _ tuistyle.IconSet) string {
	contentWidth := textview.Width(content)
	if contentWidth < innerWidth {
		content += strings.Repeat(" ", innerWidth-contentWidth)
	} else if contentWidth > innerWidth {
		content = textview.Truncate(content, innerWidth)
	}
	return content
}

func (m *bubbleModel) buildComposerTopRail(totalWidth int, borderStyle lipgloss.Style, icons tuistyle.IconSet) string {
	if totalWidth <= 0 {
		return ""
	}

	bashMode := m.panes.bottom.bashMode()
	var leftBadge string
	switch {
	case bashMode:
		leftBadge = tuistyle.ComposerBadgeBashStyle.Render(icons.Bash+"bash direct") + " "
	case m.planMode:
		leftBadge = tuistyle.ComposerBadgePlanStyle.Render(icons.Plan+"plan · read-only") + " "
	default:
		prof, err := agentprofile.ParseProfile(strings.TrimSpace(m.agentProfile))
		if err != nil || !prof.Valid() {
			prof = agentprofile.ProfileUniversal
		}
		brandGlyph := icons.Brand
		if brandGlyph != "" {
			brandGlyph += " "
		}
		profBadge := tuistyle.ComposerBadgeActiveStyle.Render(fmt.Sprintf("%s%s", brandGlyph, string(prof)))
		leftBadge = profBadge + " "
	}

	modelName := modelFooterLabel(m.activeModel)
	var rightBadge string
	if totalWidth >= 70 && strings.TrimSpace(modelName) != "" && !bashMode && !m.layoutProfile().ShowHeader {
		rightBadge = " " + tuistyle.ComposerBadgeStyle.Render(modelName)
	}

	leftW := textview.Width(leftBadge)
	rightW := textview.Width(rightBadge)
	fillWidth := totalWidth - leftW - rightW

	if fillWidth < 1 && rightBadge != "" {
		rightBadge = ""
		fillWidth = totalWidth - leftW
	}
	if fillWidth < 1 && leftBadge != "" {
		leftBadge = ""
		fillWidth = totalWidth
	}

	var middleRail string
	if fillWidth > 0 {
		middleRail = borderStyle.Render(strings.Repeat(icons.CardHorizontal, fillWidth))
	}

	return leftBadge + middleRail + rightBadge
}

func (m *bubbleModel) buildComposerBottomRail(totalWidth int, borderStyle lipgloss.Style, icons tuistyle.IconSet) string {
	if totalWidth <= 0 {
		return ""
	}
	return borderStyle.Render(strings.Repeat(icons.CardHorizontal, totalWidth))
}

func (m *bubbleModel) modeChip() string {
	mode := permission.ModeAsk
	if m.service != nil {
		mode = m.service.Mode()
	}
	return m.modeChipFor(mode)
}

func (m *bubbleModel) modeChipFor(mode permission.Mode) string {
	if m.planMode {
		return planStyle.Render("mode: plan · read-only")
	}
	if m.layoutProfile().Mode != layoutNormal {
		switch mode {
		case permission.ModeAlwaysApprove:
			return warningStyle.Render("auto")
		case permission.ModeDeny:
			return errorStyle.Render("deny")
		default:
			return mutedStyle.Render("ask")
		}
	}
	switch mode {
	case permission.ModeAlwaysApprove:
		return warningStyle.Render("mode: auto-approve")
	case permission.ModeDeny:
		return errorStyle.Render("mode: deny")
	default:
		return mutedStyle.Render("mode: ask")
	}
}

type contextualHelp []key.Binding

func (h contextualHelp) ShortHelp() []key.Binding  { return h }
func (h contextualHelp) FullHelp() [][]key.Binding { return [][]key.Binding{h} }

func (m *bubbleModel) shortcutHint() string {
	if view := m.permissionView(); view != nil {
		return m.infoView()
	}
	contentWidth := m.layoutProfile().ContentWidth(m.layout.width)
	// bubbles/help measures items with lipgloss (grapheme width). Clamp the
	// rendered line with the active renderer width method so a help row never
	// exceeds the content width under wcwidth accounting.
	clamp := func(rendered string) string {
		if textview.Width(rendered) > contentWidth {
			return textview.Truncate(rendered, contentWidth)
		}
		return rendered
	}
	helpView := m.help
	helpView.ShowAll = false
	helpView.SetWidth(contentWidth)
	if m.slashOpen() {
		return clamp(helpView.View(contextualHelp{
			key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "accept")),
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "run")),
			key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑↓", "move")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "close")),
		}))
	}
	if m.panes.bottom != nil && m.panes.bottom.has(todoInspectViewID) {
		return clamp(helpView.View(contextualHelp{
			key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑↓", "move")),
			key.NewBinding(key.WithKeys("enter", "esc"), key.WithHelp("enter/esc", "close")),
		}))
	}
	if !m.conversationViewport.following() {
		return clamp(helpView.View(contextualHelp{
			m.keys.Submit,
			m.keys.PageDown,
		}))
	}
	return clamp(helpView.View(contextualHelp{
		m.keys.Submit,
		m.keys.Newline,
	}))
}

func (m *bubbleModel) cyclePermission() {
	mode := m.service.Mode()
	var err error
	switch {
	case m.planMode:
		m.setPlanEnabled(false)
		err = m.setPermissionMode(permission.ModeAlwaysApprove)
	case mode == permission.ModeAlwaysApprove:
		err = m.setPermissionMode(permission.ModeAsk)
	default:
		if mode != permission.ModeAsk && mode != permission.ModeAuto {
			err = m.setPermissionMode(permission.ModeAsk)
		}
		m.setPlanEnabled(true)
	}
	if err != nil {
		m.appendError(fmt.Sprintf("failed to update permission mode: %v", err))
	}
	m.syncPermissionModePane()
	m.requestRelayout()
}

func (m *bubbleModel) setPlanEnabled(enabled bool) {
	m.planMode = enabled
	m.planModeFlag.Store(enabled)
	m.syncPromptPlaceholder()
	if !enabled {
		m.service.SetCallGuard(nil)
		m.agents.SetCallGuard(nil)
		return
	}
	guard := permissionpolicy.NewPlanModeGuard(func() bool {
		return m != nil && m.planModeFlag.Load()
	})
	m.service.SetCallGuard(guard)
	m.agents.SetCallGuard(guard)
}

func (m *bubbleModel) runtimeStatusState(now time.Time) runtimeui.State {
	agentSnapshot := m.turnAgentSnapshot()
	activeAgents, _, _, _ := agentActivityCounts(agentSnapshot)
	agentActivity := ""
	if activeAgents > 0 {
		agentActivity = dominantAgentActivity(agentSnapshot, m.agentActivity)
		if runtimeui.IsCanceling(m.activity) {
			agentActivity = agentui.ActivityRetreating.Label()
		}
	}

	runningTool := ""
	if running, ok := m.ensureHistoryState().LastRunningTool(); ok {
		runningTool = tool.DisplayName(strings.TrimSpace(running.Name))
		if target := strings.TrimSpace(running.Target); target != "" {
			runningTool += " " + target
		}
	}

	_, streaming := m.ensureHistoryState().Active().(*tuihistory.AssistantCell)
	return runtimeui.Project(runtimeui.Input{
		Busy:              m.busy,
		PermissionPending: m.hasPermissionView(),
		QuestionPending:   m.questionView() != nil,
		Canceling:         runtimeui.IsCanceling(m.activity),
		Streaming:         streaming,
		Retry:             m.turnProgress.Retry,
		Round:             m.turnProgress.Round,
		RunningTool:       runningTool,
		ExplicitActivity:  m.activity,
		FallbackActivity:  m.rootActivityLabel(),
		AgentActivity:     agentActivity,
		ActiveAgents:      activeAgents,
		ToolCalls:         m.turnProgress.ToolCalls,
		StartedAt:         m.busyStarted,
		Now:               now,
	})
}

func (m *bubbleModel) statusView() string {
	profile := m.layoutProfile()
	maxWidth := profile.ContentWidth(m.layout.width)
	state := m.runtimeStatusState(time.Now())
	if state.Phase == runtimeui.PhaseIdle {
		return ""
	}

	meta := state.MetaText()
	if state.Phase == runtimeui.PhaseWaitingForInput {
		line := state.Activity
		if meta != "" {
			line += " · " + meta
		}
		return warningStyle.Render(truncateWithEllipsis(line, max(1, maxWidth)))
	}

	icons := tuistyle.OrUnicodeIcons(m.icons)
	indicator := brandMarkStyle.Render(icons.Status)
	if spin := m.spinnerIndicator(); spin != "" {
		indicator = spin
	}
	prefix := indicator + " "
	prefixWidth := textview.Width(prefix)

	activityText := state.Activity
	if (state.Phase == runtimeui.PhaseDelegating || state.Phase == runtimeui.PhaseCanceling) && len(state.Meta) > 0 {
		agentMeta := state.Meta[0]
		if strings.HasSuffix(agentMeta, " agent") || strings.HasSuffix(agentMeta, " agents") {
			activityText += " · " + agentMeta
			state.Meta = state.Meta[1:]
			meta = state.MetaText()
		}
	}

	suffix := ""
	if meta != "" {
		const minimumActivityWidth = 8
		metaBudget := max(0, maxWidth-prefixWidth-minimumActivityWidth-3)
		if metaBudget > 0 {
			meta = truncateWithEllipsis(meta, metaBudget)
			suffix = " · " + meta
		}
	}
	contentWidth := max(1, maxWidth-prefixWidth-textview.Width(suffix))
	activity := truncateWithEllipsis(activityText, contentWidth)
	activityStyle := systemStyle
	if state.Phase == runtimeui.PhaseRetryWaiting || state.Phase == runtimeui.PhaseCanceling {
		activityStyle = warningStyle
		if spin := m.spinnerIndicator(); spin != "" {
			prefix = warningStyle.Render(spin) + " "
		} else {
			prefix = warningStyle.Render(icons.Status) + " "
		}
	}
	return prefix + activityStyle.Render(activity) + mutedStyle.Render(suffix)
}

// busyTipView renders one muted contextual hint directly below the live status
// row on roomy terminals (height >= 26) when no pane owns the bottom region.
func (m *bubbleModel) busyTipView() string {
	if m == nil || !m.busy || m.layout.height < 26 {
		return ""
	}
	if m.conversation != nil && m.conversation.QueueLen() > 0 {
		return ""
	}
	if m.panes.bottom != nil && m.panes.bottom.top() != nil {
		return ""
	}
	state := m.runtimeStatusState(time.Now())
	if state.Phase == runtimeui.PhaseIdle || state.Phase == runtimeui.PhaseWaitingForInput {
		return ""
	}
	var tip string
	switch state.Phase {
	case runtimeui.PhaseRetryWaiting:
		tip = "Retry backoff is bounded; press ctrl+c to cancel the turn instead of waiting."
	case runtimeui.PhaseCanceling:
		tip = "Cancellation stops live children owned by this turn; retained results stay inspectable."
	case runtimeui.PhaseStreaming:
		tip = "Tokens stream in place; press ctrl+c to cancel the turn."
	case runtimeui.PhaseDelegating:
		tip = "ctrl+t expands tool output · background results arrive automatically."
	default:
		tip = "ctrl+t expands tool output · ctrl+c cancels the turn."
	}
	maxWidth := m.layoutProfile().ContentWidth(m.layout.width)
	return mutedStyle.Render(truncateWithEllipsis("└ Tip: "+tip, max(1, maxWidth)))
}

// queueBarView pins a persistent 1-row queued-input indicator directly above
// the composer whenever follow-up prompts wait behind an active turn.
func (m *bubbleModel) queueBarView() string {
	if m == nil || !m.busy || m.conversation == nil {
		return ""
	}
	count := m.conversation.QueueLen()
	if count == 0 {
		return ""
	}
	inputs := m.conversation.QueuedInputs()
	preview := ""
	if len(inputs) > 0 {
		preview = convstate.QueuePreview(submissionDisplayText(inputs[0]), convstate.DefaultMaxQueuePreviewRunes)
	}
	width := max(1, m.layoutProfile().ContentWidth(m.layout.width))
	chipPlain := fmt.Sprintf("%d queued", count)
	chip := brandStyle.Bold(true).Render(chipPlain)
	rightPlain := "enter queues for next turn"
	right := brandStyle.Bold(true).Render("enter") + mutedStyle.Render(" queues for next turn")
	rightW := textview.Width(rightPlain)
	if width < textview.Width(chipPlain)+rightW+4 {
		line := chip
		if preview != "" {
			avail := max(0, width-textview.Width(chipPlain)-3)
			if avail > 3 {
				line += " " + systemStyle.Render(`"`+truncateWithEllipsis(preview, avail)+`"`)
			}
		}
		return line
	}
	left := chip
	leftPlain := chipPlain
	if preview != "" {
		avail := max(0, width-textview.Width(chipPlain)-rightW-4)
		if avail > 3 {
			quoted := `"` + truncateWithEllipsis(preview, avail) + `"`
			left += " " + systemStyle.Render(quoted)
			leftPlain += " " + quoted
		}
	}
	gap := max(1, width-textview.Width(leftPlain)-rightW)
	return left + strings.Repeat(" ", gap) + right
}

type sessionHeaderCache struct {
	workDir     string
	branch      string
	branchValid bool
	visionModel string
	visionProv  string
	vision      bool
	visionValid bool

	// Rendered header memo: keyed by every input renderSessionHeader reads,
	// so steady-state frames skip the lipgloss layout work.
	rendered      string
	renderedValid bool
	rWidth        int
	rVersion      string
	rProfile      string
	rProvider     string
	rModel        string
	rBranch       string
	rWorkspace    string
	rVision       bool
	rLow          bool
	rGoal         bool
	rCompact      bool
	rMinimal      bool
	rIcons        tuistyle.IconSet
}

func (m *bubbleModel) sessionHeaderView() string {
	if m == nil {
		return ""
	}
	profile := m.layoutProfile()
	if !profile.ShowHeader {
		return ""
	}
	agentProf := strings.TrimSpace(m.agentProfile)
	if agentProf == "" {
		agentProf = string(agentprofile.ProfileUniversal)
	}
	hdr := sessionHeaderModel{
		Width:          profile.ContentWidth(m.layout.width),
		Version:        buildinfo.Version(),
		Profile:        agentProf,
		Provider:       strings.TrimSpace(m.activeProvider),
		Model:          m.activeModel,
		Vision:         m.activeModelSupportsVision(),
		LowConcurrency: m.lowConcurrencyEffective(),
		GoalActive:     strings.TrimSpace(m.activeGoal) != "",
		Branch:         m.sessionHeaderBranch(),
		Workspace:      transcriptutil.FormatWorkspaceDisplay(m.workDir),
		Compact:        profile.CompactHeader(),
		Minimal:        profile.MinimalHeader(),
		Icons:          m.icons,
	}
	cache := &m.sessionHeaderCache
	if cache.renderedValid && cache.rWidth == hdr.Width &&
		cache.rVersion == hdr.Version && cache.rProfile == hdr.Profile && cache.rProvider == hdr.Provider &&
		cache.rModel == hdr.Model &&
		cache.rBranch == hdr.Branch && cache.rWorkspace == hdr.Workspace &&
		cache.rVision == hdr.Vision && cache.rLow == hdr.LowConcurrency &&
		cache.rGoal == hdr.GoalActive && cache.rCompact == hdr.Compact &&
		cache.rMinimal == hdr.Minimal && cache.rIcons == hdr.Icons {
		return cache.rendered
	}
	rendered := renderSessionHeader(hdr)
	cache.rendered = rendered
	cache.renderedValid = true
	cache.rWidth = hdr.Width
	cache.rVersion = hdr.Version
	cache.rProfile = hdr.Profile
	cache.rProvider = hdr.Provider
	cache.rModel = hdr.Model
	cache.rBranch = hdr.Branch
	cache.rWorkspace = hdr.Workspace
	cache.rVision = hdr.Vision
	cache.rLow = hdr.LowConcurrency
	cache.rGoal = hdr.GoalActive
	cache.rCompact = hdr.Compact
	cache.rMinimal = hdr.Minimal
	cache.rIcons = hdr.Icons
	return rendered
}

// activeModelSupportsVision reads primed vision capability state; profile
// resolution runs in primeSessionHeaderCache at the Update boundary.
func (m *bubbleModel) activeModelSupportsVision() bool {
	if m == nil || strings.TrimSpace(m.activeModel) == "" {
		return false
	}
	cache := &m.sessionHeaderCache
	if cache.visionValid && cache.visionModel == m.activeModel && cache.visionProv == m.activeProvider {
		return cache.vision
	}
	return false
}

// sessionHeaderBranch returns the primed branch without touching disk;
// primeSessionHeaderCache owns the git probe at the Update boundary.
func (m *bubbleModel) sessionHeaderBranch() string {
	if m == nil || m.sessionHeaderCache.workDir != m.workDir || !m.sessionHeaderCache.branchValid {
		return ""
	}
	return m.sessionHeaderCache.branch
}

// primeSessionHeaderCache resolves header metadata that needs filesystem or
// profile lookups — git branch and model vision capability — so the header
// helpers stay pure reads. It runs at the Update boundary (resize and after
// every Update) and requests a relayout when a resolved value changes.
func (m *bubbleModel) primeSessionHeaderCache() {
	if m == nil {
		return
	}
	cache := &m.sessionHeaderCache
	if cache.workDir != m.workDir {
		*cache = sessionHeaderCache{workDir: m.workDir}
	}
	dirty := false
	if !cache.branchValid {
		branch := transcriptutil.DetectGitBranch(m.workDir)
		if branch != cache.branch {
			dirty = true
		}
		cache.branch = branch
		cache.branchValid = true
	}
	if strings.TrimSpace(m.activeModel) != "" &&
		(!cache.visionValid || cache.visionModel != m.activeModel || cache.visionProv != m.activeProvider) {
		profile := modelcatalog.ResolveModelProfile(m.activeProvider, m.activeModel, nil)
		vision := profile.Capabilities.Vision == modelprofile.SupportYes
		if vision != cache.vision {
			dirty = true
		}
		cache.vision = vision
		cache.visionModel = m.activeModel
		cache.visionProv = m.activeProvider
		cache.visionValid = true
	}
	if dirty {
		m.requestRelayout()
	}
}

func (m *bubbleModel) invalidateSessionHeaderBranch() {
	if m == nil {
		return
	}
	m.sessionHeaderCache.branchValid = false
}

// rootActivityLabel is the deterministic busy label for the primary agent when
// no tool, retry, or explicit activity is available. It comes from the active
// profile's activity vocabulary rather than a generic assistant word.
func (m *bubbleModel) rootActivityLabel() string {
	profile, err := agentprofile.ParseProfile(strings.TrimSpace(m.agentProfile))
	if err != nil || !profile.Valid() {
		profile = agentprofile.ProfileUniversal
	}
	return agentui.ActivityForState(profile, agent.StateRunning).String()
}

func dominantAgentActivity(snapshot []agent.AgentStatus, activities map[string]AgentActivity) string {
	type ranked struct {
		label string
		rank  int
	}
	best := ranked{label: agentui.ActivityWaiting.Label(), rank: 0}
	for _, st := range snapshot {
		if st.State.Terminal() {
			continue
		}
		a := activities[st.ID]
		if a.String() == "" {
			a = agentui.ActivityForState(st.Profile, st.State)
		}
		rank := agentActivityRank(a.Intent)
		if rank > best.rank {
			best = ranked{label: a.Intent.Label(), rank: rank}
		}
	}
	if strings.TrimSpace(best.label) == "" {
		return agentui.ActivityRoaming.Label()
	}
	return best.label
}

func agentActivityRank(intent agentui.ActivityIntent) int {
	switch intent {
	case agentui.ActivityRetreating:
		return 90
	case agentui.ActivityCare:
		return 80
	case agentui.ActivityDefending:
		return 70
	case agentui.ActivityPushing:
		return 60
	case agentui.ActivityGanking:
		return 50
	case agentui.ActivitySticking, agentui.ActivityIntegrated:
		return 45
	case agentui.ActivitySkilling:
		return 40
	case agentui.ActivityFarming:
		return 30
	case agentui.ActivityRoaming:
		return 20
	case agentui.ActivityWaiting:
		return 10
	default:
		return 0
	}
}

func (m *bubbleModel) turnAgentSnapshot() []agent.AgentStatus {
	if m.activeTurnOwner == "" {
		return m.agentSnapshot
	}
	// The filtered slice only changes when the underlying snapshot does;
	// memoize it instead of allocating a copy on every status render.
	if m.filteredSnapshotGen == m.agentSnapshotGen && m.filteredSnapshotOwner == m.activeTurnOwner {
		return m.filteredSnapshot
	}
	out := make([]agent.AgentStatus, 0, len(m.agentSnapshot))
	for _, st := range m.agentSnapshot {
		if st.ParentID == m.activeTurnOwner {
			out = append(out, st)
		}
	}
	m.filteredSnapshot = out
	m.filteredSnapshotOwner = m.activeTurnOwner
	m.filteredSnapshotGen = m.agentSnapshotGen
	return out
}

func agentActivityCounts(snapshot []agent.AgentStatus) (active, running, queued, canceling int) {
	for _, st := range snapshot {
		switch st.State {
		case agent.StateRunning:
			running++
		case agent.StateQueued:
			queued++
		case agent.StateCanceling:
			canceling++
		}
	}
	active = running + queued + canceling
	return active, running, queued, canceling
}

func (m *bubbleModel) infoView() string {
	width := m.layoutProfile().ContentWidth(m.layout.width)
	if view := m.permissionView(); view != nil {
		if view.parked {
			return paneKeyboardHelp(width, "tab", "Review", "y", "Once", "s", "Session", "n", "Deny")
		}
		return paneKeyboardHelp(width, "y", "Once", "s", "Session", "n", "Deny", "esc", "Review")
	}
	if m.planMode {
		return planStyle.Render("plan · read-only")
	}
	if m.service != nil {
		switch m.service.Mode() {
		case permission.ModeAlwaysApprove:
			return warningStyle.Render("auto")
		case permission.ModeDeny:
			return errorStyle.Render("deny")
		}
	}
	return ""
}

func formatElapsed(duration time.Duration) string {
	return agentpane.FormatElapsed(duration)
}
