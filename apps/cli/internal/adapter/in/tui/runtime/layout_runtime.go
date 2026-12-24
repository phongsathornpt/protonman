package runtime

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/reasoningpolicy"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/state/runtimeui"
	tuihistory "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/history"
	panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
)

func (m *bubbleModel) windowTitle() string {
	ws := strings.TrimSpace(m.sessionHeaderCache.rWorkspace)
	if ws == "" {
		ws = strings.TrimSpace(m.workDir)
	}
	if ws == "" {
		return "protonman"
	}
	return "protonman — " + ws
}

func (m *bubbleModel) View() tea.View {
	if m.layout.width == 0 || m.layout.height == 0 {
		view := tea.NewView("Starting Protonman…")
		view.WindowTitle = m.windowTitle()
		return view
	}
	var base string
	if m.panes.showTranscript {
		base = m.transcriptOverlayView()
	} else {
		base = m.liveView()
	}
	view := tea.NewView(base)
	view.WindowTitle = m.windowTitle()
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	return view
}

// renderedViewport returns the memoized viewport text. It is side-effect
// free: when the cache is stale it recomputes without storing, and the
// Update boundary (primeViewCaches) performs the actual refresh.
func (m *bubbleModel) renderedViewport() string {
	if m == nil {
		return ""
	}
	if !m.viewportViewCacheFresh() {
		return m.renderViewportContent()
	}
	return m.viewportViewCache.content
}

// renderViewportContent renders the visible viewport rows from the cached
// content lines instead of asking bubbles/viewport to wrap and pad the whole
// visible block through lipgloss. Lines are already laid out to the viewport
// width, so this only slices the visible window and normalizes each row.
func (m *bubbleModel) renderViewportContent() string {
	width := m.viewport.Width()
	height := m.viewport.Height()
	if width <= 0 || height <= 0 {
		return textview.FitLines(m.viewport.View(), width)
	}
	lines := m.conversationViewport.lines
	if len(lines) == 0 && m.viewport.TotalLineCount() > 0 {
		// Fallback for callers that populated bubbles/viewport directly.
		return textview.FitLines(m.viewport.View(), width)
	}
	if len(lines) == 0 && !m.busy && (m.panes.bottom == nil || m.panes.bottom.top() == nil) && height >= 12 && width >= 44 {
		if m.panes.bottom != nil && m.panes.bottom.bashMode() {
			return textview.FitLineGrid(bashModeWelcomeLines(width), width, height)
		}
		return textview.FitLineGrid(m.homeWelcomeLines(width), width, height)
	}
	start := min(m.viewport.YOffset(), len(lines))
	if start < 0 {
		start = 0
	}
	end := min(start+height, len(lines))
	return textview.FitLineGrid(lines[start:end], width, height)
}

func bashModeWelcomeLines(width int) []string {
	return []string{
		"",
		truncateWithEllipsis("  "+mutedStyle.Render("! toggles workspace shell mode. Backspace on an empty prompt returns to chat."), width),
		truncateWithEllipsis("  "+mutedStyle.Render("Shell commands still pass through the permission service before execution."), width),
	}
}

func (m *bubbleModel) homeWelcomeLines(width int) []string {
	icons := tuistyle.OrUnicodeIcons(m.icons)
	trust := "Workspace untrusted"
	if m.projectTrusted {
		trust = "Workspace trusted"
	}
	prof := strings.TrimSpace(m.agentProfile)
	if prof == "" {
		prof = "universal"
	}
	perm := m.permissionModeLabel()
	brand := strings.TrimSpace(icons.Brand)
	if brand == "" {
		brand = "◆"
	}
	lines := []string{
		"",
		"  " + brandStyle.Bold(true).Render(brand+" Ready"),
		"  " + brandStyle.Render("└") + "  " + mutedStyle.Render(trust+" · permission ") + warningStyle.Render(perm),
		"  " + brandStyle.Render("└") + "  " + mutedStyle.Render("New session · ") + systemStyle.Render(prof) + mutedStyle.Render(" profile · goal and task state stay session-owned"),
		"",
		"  " + tuistyle.PaneTitleStyle.Render("Quick start"),
	}
	entries := [][2]string{
		{"/model", "open model setup or select active model"},
		{"/provider", "select or configure model providers"},
		{"/permission", "select permission mode"},
		{"/goal", "show, set, and execute the active goal"},
		{"/todo", "show the task pane"},
		{"/resume", "resume a previous session or open session picker"},
		{"?", "keyboard shortcuts"},
	}
	for _, entry := range entries {
		keyText := textview.PadRight(entry[0], 14)
		row := "  " + tuistyle.FocusStyle.Bold(true).Render(keyText) + mutedStyle.Render(entry[1])
		lines = append(lines, truncateWithEllipsis(row, width))
	}
	return lines
}

func (m *bubbleModel) viewportViewCacheFresh() bool {
	if len(m.conversationViewport.lines) == 0 && m.viewport.TotalLineCount() == 0 {
		return false
	}
	cache := &m.viewportViewCache
	return cache.valid && cache.width == m.viewport.Width() && cache.height == m.viewport.Height() &&
		cache.yOffset == m.viewport.YOffset() && cache.lineCount == m.viewport.TotalLineCount()
}

func (m *bubbleModel) liveView() string {
	if m.liveViewCacheValid {
		return m.liveViewCache
	}
	return m.computeLiveView()
}

func (m *bubbleModel) computeLiveView() string {
	frame := m.layout.frame
	parts := make([]string, 0, 7)
	if frame.header != "" {
		parts = append(parts, frame.header)
	}
	parts = append(parts, m.renderedViewport())
	if frame.divider != "" {
		parts = append(parts, frame.divider)
	}
	if frame.status != "" {
		parts = append(parts, frame.status)
	}
	if frame.tip != "" {
		parts = append(parts, frame.tip)
	}
	if frame.queueBar != "" {
		parts = append(parts, frame.queueBar)
	}
	top := m.panes.bottom.top()
	topAnchored := top != nil && top.PresentationMode() == paneBelowComposer && top.ID() != slashViewID && top.ID() != mentionViewID
	if topAnchored {
		// Pin non-completion panels directly below the header/composer so
		// pickers and settings use the full lower canvas instead of sitting
		// compressed under blank transcript rows.
		parts = make([]string, 0, 8)
		if frame.header != "" {
			parts = append(parts, frame.header)
		}
		if frame.divider != "" {
			parts = append(parts, frame.divider)
		}
		if frame.status != "" {
			parts = append(parts, frame.status)
		}
		if frame.composer != "" {
			parts = append(parts, frame.composer)
		}
		if frame.top != "" {
			if frame.paneGap {
				parts = append(parts, "")
			}
			topText := frame.top
			if m.layout.height > 0 {
				used := 0
				for _, p := range parts {
					used += strings.Count(p, "\n") + 1
				}
				footerReserve := 0
				if frame.footer != "" {
					footerReserve = strings.Count(frame.footer, "\n") + 1
				}
				topText = pinPaneFooterToBottom(topText, max(1, m.layout.height-used-footerReserve))
			}
			parts = append(parts, topText)
		}
		if frame.footer != "" {
			parts = append(parts, frame.footer)
		}
		result := strings.Join(parts, "\n")
		if m.layout.height > 0 && m.layout.width > 0 {
			lines := strings.Split(result, "\n")
			if len(lines) > m.layout.height {
				// Keep the header/composer top and footer bottom when clamping short terminals.
				if frame.footer != "" && m.layout.height >= 2 {
					footerLines := strings.Split(frame.footer, "\n")
					keepTop := max(0, m.layout.height-len(footerLines))
					lines = append(lines[:keepTop], footerLines...)
				} else {
					lines = lines[:m.layout.height]
				}
			}
			// Normalize width and fill height so stale cells from prior frames are cleared.
			return textview.FitLineGrid(lines, m.layout.width, m.layout.height)
		}
		return result
	}
	if top != nil && (top.ID() == providerViewID || top.ID() == questionViewID) && m.layout.height > 0 && m.layout.width > 0 {
		// Keep provider editor and question blocking (swallow shortcuts/hide composer)
		// while anchoring them left-aligned below the header and pinning their footer.
		parts = make([]string, 0, 5)
		if frame.header != "" {
			parts = append(parts, frame.header)
		}
		if frame.divider != "" {
			parts = append(parts, frame.divider)
		}
		if frame.top != "" {
			used := 0
			for _, p := range parts {
				used += strings.Count(p, "\n") + 1
			}
			// Leave one calm breathing row below the header rule when space permits.
			if m.layout.height-used > 6 {
				parts = append(parts, "")
				used++
			}
			parts = append(parts, pinPaneFooterToBottom(frame.top, max(1, m.layout.height-used)))
		}
		lines := strings.Split(strings.Join(parts, "\n"), "\n")
		if len(lines) > m.layout.height {
			lines = lines[:m.layout.height]
		}
		return textview.FitLineGrid(lines, m.layout.width, m.layout.height)
	}
	if top != nil && top.PresentationMode() == paneBelowComposer {
		if frame.composer != "" {
			parts = append(parts, frame.composer)
		}
		if frame.top != "" {
			if frame.paneGap {
				parts = append(parts, "")
			}
			parts = append(parts, frame.top)
		}
	} else {
		for _, part := range []string{frame.top, frame.composer} {
			if part != "" {
				parts = append(parts, part)
			}
		}
	}
	if frame.footer != "" {
		parts = append(parts, frame.footer)
	}
	return strings.Join(parts, "\n")
}

func pinPaneFooterToBottom(top string, availableRows int) string {
	lines := strings.Split(top, "\n")
	for len(lines) > 0 && strings.TrimSpace(ansi.Strip(lines[len(lines)-1])) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) < 2 || availableRows <= len(lines) {
		return strings.Join(lines, "\n")
	}
	last := lines[len(lines)-1]
	body := lines[:len(lines)-1]
	out := make([]string, 0, availableRows)
	out = append(out, body...)
	for len(out) < availableRows-1 {
		out = append(out, "")
	}
	out = append(out, last)
	return strings.Join(out, "\n")
}

func (m *bubbleModel) invalidateViewportView() {
	m.viewportViewCache.valid = false
	m.liveViewCacheValid = false
}

func (m *bubbleModel) invalidateLiveView() {
	m.liveViewCacheValid = false
}

// primeViewCaches refreshes memoized view content on the Update boundary so
// View and pane Render methods stay read-only (AGENTS TUI rendering
// contract). Caches start invalid; View falls back to pure computation until
// this has run at least once.
func (m *bubbleModel) primeViewCaches() {
	if m == nil {
		return
	}
	if !m.viewportViewCacheFresh() {
		cache := &m.viewportViewCache
		cache.content = m.renderViewportContent()
		cache.width = m.viewport.Width()
		cache.height = m.viewport.Height()
		cache.yOffset = m.viewport.YOffset()
		cache.lineCount = m.viewport.TotalLineCount()
		cache.valid = true
	}
	if !m.idleFooterValid || m.idleFooterKey != m.idleFooterCacheKeyNow() {
		key := m.idleFooterCacheKeyNow()
		m.idleFooterKey = key
		m.idleFooterVal = m.computeIdleContextFooter(key)
		m.idleFooterValid = true
	}
	if !m.liveViewCacheValid {
		m.liveViewCache = m.computeLiveView()
		m.liveViewCacheValid = true
	}
}

func (m *bubbleModel) footerView() string {
	if m == nil || m.panes.bottom == nil {
		return ""
	}
	if top := m.panes.bottom.top(); top != nil {
		// Any open pane owns keyboard focus: blocking panes swallow global
		// shortcuts, and overlay panes render their own contextual help while
		// the composer stays visible for continuity. Never show send/newline
		// hints here — they are inactive (and often wrong) while a pane is open.
		return ""
	}
	if !m.panes.bottom.composerVisible() {
		return ""
	}
	if !m.conversationViewport.following() || m.permissionView() != nil {
		return m.shortcutHint()
	}
	return m.idleContextFooter()
}

func (m *bubbleModel) idleFooterCacheKeyNow() idleFooterCacheKey {
	width := max(1, m.layoutProfile().ContentWidth(m.layout.width)-1)
	busy := m.busy
	return idleFooterCacheKey{
		width:      width,
		busy:       busy,
		canceling:  busy && runtimeui.IsCanceling(m.activity),
		bashMode:   m.panes.bottom != nil && m.panes.bottom.bashMode(),
		permission: m.permissionModeLabel(),
		reasoning:  reasoningpolicy.EffortLabel(m.reasoningEffort),
		model:      m.activeModel,
		showHeader: m.layoutProfile().ShowHeader,
	}
}

// idleContextFooter is read-only so View() stays side-effect free.
// primeViewCaches refreshes the memoized footer string on the Update boundary.
func (m *bubbleModel) idleContextFooter() string {
	footerKey := m.idleFooterCacheKeyNow()
	if m.idleFooterValid && m.idleFooterKey == footerKey {
		return m.idleFooterVal
	}
	return m.computeIdleContextFooter(footerKey)
}

func (m *bubbleModel) computeIdleContextFooter(footerKey idleFooterCacheKey) string {
	const inset = " "
	width := footerKey.width
	permission := footerKey.permission
	reasoning := footerKey.reasoning
	bashMode := footerKey.bashMode
	busy := footerKey.busy
	canceling := footerKey.canceling
	rightCandidates := []string{permission}
	if reasoning != "" && reasoning != permission {
		rightCandidates = append([]string{reasoning + " · " + permission}, rightCandidates...)
	}
	if bashMode {
		rightCandidates = []string{"bash · " + rightCandidates[0], "bash · " + permission, "bash"}
	}
	if !bashMode && !footerKey.showHeader && width >= 72 && strings.TrimSpace(footerKey.model) != "" {
		rightCandidates = []string{modelFooterLabel(footerKey.model)}
		if reasoning != "" {
			rightCandidates[0] += " · " + reasoning
		}
	}

	var leftCandidates []string
	switch {
	case bashMode:
		leftCandidates = []string{
			"enter run command · ! back to chat",
			"enter run · ! chat",
			"! chat",
			"",
		}
	case canceling:
		leftCandidates = []string{"canceling…", ""}
	case busy:
		leftCandidates = []string{
			"ctrl+c cancel turn",
			"ctrl+c cancel",
			"ctrl+c",
			"",
		}
	default:
		leftCandidates = []string{"? for shortcuts", "? shortcuts", "?", ""}
	}
	for _, left := range leftCandidates {
		for _, right := range rightCandidates {
			available := width - textview.Width(left)
			if left != "" {
				available--
			}
			if available <= 0 || textview.Width(right) > available {
				continue
			}
			if left == "" {
				return inset + mutedStyle.Render(right)
			}
			spaces := strings.Repeat(" ", max(1, width-textview.Width(left)-textview.Width(right)))
			return inset + renderIdleFooter(left, spaces, right, bashMode, busy, canceling)
		}
	}
	return inset + mutedStyle.Render(truncateWithEllipsis(permission, width))
}

func renderIdleFooter(left, spaces, right string, bashMode, busy, canceling bool) string {
	keyStyle := brandStyle.Bold(true)
	var leftView string
	switch {
	case bashMode && left == "enter run command · ! back to chat":
		leftView = keyStyle.Render("enter") + mutedStyle.Render(" run command · ") + keyStyle.Render("!") + mutedStyle.Render(" back to chat")
	case bashMode && left == "enter run · ! chat":
		leftView = keyStyle.Render("enter") + mutedStyle.Render(" run · ") + keyStyle.Render("!") + mutedStyle.Render(" chat")
	case canceling:
		leftView = warningStyle.Render(left)
	case busy && strings.HasPrefix(left, "ctrl+c"):
		leftView = keyStyle.Render("ctrl+c") + mutedStyle.Render(strings.TrimPrefix(left, "ctrl+c"))
	case strings.HasPrefix(left, "?"):
		leftView = keyStyle.Render("?") + mutedStyle.Render(strings.TrimPrefix(left, "?"))
	default:
		leftView = mutedStyle.Render(left)
	}
	modeSuffix := right
	if idx := strings.LastIndex(right, " · "); idx >= 0 {
		modeSuffix = mutedStyle.Render(right[:idx+3]) + brandStyle.Render(right[idx+3:])
	} else if right != "" {
		modeSuffix = brandStyle.Render(right)
	}
	return leftView + spaces + modeSuffix
}

func modelFooterLabel(modelID string) string {
	parts := strings.FieldsFunc(strings.TrimSpace(modelID), func(r rune) bool {
		return r == '-' || r == '_'
	})
	for index, part := range parts {
		if part == "" {
			continue
		}
		runes := []rune(part)
		runes[0] = unicode.ToUpper(runes[0])
		parts[index] = string(runes)
	}
	return strings.Join(parts, " ")
}

func (m *bubbleModel) resize(width int, height int) {
	if width <= 0 {
		width = defaultBubbleWidth
	}
	if height <= 0 {
		height = defaultBubbleHeight
	}
	// Resolve branch/vision metadata before any frame build in this resize.
	m.primeSessionHeaderCache()
	m.layout.width = width
	m.layout.height = height
	profile := m.layoutProfile()
	m.help.SetWidth(profile.ContentWidth(width))
	prompt := m.panes.bottom.prompt()
	prompt.SetWidth(composerUsableWidth(width))
	m.panes.transcript.SetWidth(max(1, width-4))
	m.panes.transcript.SetHeight(max(1, height-4))
	if view, _ := m.panes.bottom.find(modelSetupViewID).(*modelSetupPaneView); view != nil {
		view.resize(width, height)
	}
	if view, _ := m.panes.bottom.find(providerViewID).(*providerPaneView); view != nil {
		view.resize(width, height)
	}
	if view, _ := m.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView); view != nil {
		view.resize(width, height)
	}
	ctx := newPaneRenderContext(m)
	if view, _ := m.panes.bottom.find(skillsViewID).(*skillsPaneView); view != nil {
		view.resize(ctx)
	}
	if view, _ := m.panes.bottom.find(todoInspectViewID).(*todoPaneView); view != nil {
		view.resize(ctx)
	}
	if view, _ := m.panes.bottom.find(sessionResumeViewID).(*sessionResumePaneView); view != nil {
		view.resize(ctx)
	}
	if m.historyState != nil {
		m.historyState.SetWidth(width)
	}
	m.requestRelayout()
	m.reconcileLayout()
	if m.panes.showTranscript {
		m.refreshTranscriptViewport(false)
	}
}

type layoutState struct {
	width        int
	height       int
	frame        frameLayout
	geometry     panecommon.FrameGeometry
	generation   uint64
	dirty        bool
	topDirty     bool
	dividerWidth int
	dividerText  string
	dividerValid bool
}

type frameLayout struct {
	generation uint64
	header     string
	divider    string
	status     string
	tip        string
	queueBar   string
	top        string
	composer   string
	footer     string
	paneGap    bool
	height     int
}

func (m *bubbleModel) layoutProfile() panecommon.Profile {
	if m == nil {
		return panecommon.ResolveProfile(defaultBubbleWidth, defaultBubbleHeight, false)
	}
	hasBottomView := m.panes.bottom != nil && m.panes.bottom.top() != nil
	return panecommon.ResolveProfile(m.layout.width, m.layout.height, hasBottomView)
}

func (m *bubbleModel) paneComposerGap(frame frameLayout) bool {
	if m == nil || m.panes.bottom == nil || !m.panes.bottom.composerVisible() {
		return false
	}
	if frame.top == "" || frame.composer == "" {
		return false
	}
	if panecommon.ModeForSize(m.layout.width, m.layout.height) == panecommon.LayoutTiny || m.layout.width < 24 {
		return false
	}
	top := m.panes.bottom.top()
	return top != nil && top.PresentationMode() == paneBelowComposer
}

func (m *bubbleModel) buildFrameLayout() frameLayout {
	frame := frameLayout{}
	profile := m.layoutProfile()
	if profile.ShowHeader {
		if header := m.sessionHeaderView(); header != "" {
			frame.header = header + "\n" + m.divider()
		}
	}
	frame.status = m.statusView()
	frame.tip = m.busyTipView()
	frame.queueBar = m.queueBarView()
	frame.top = m.panes.bottom.renderTop(m)
	frame.footer = m.footerView()
	if m.panes.bottom.composerVisible() {
		m.syncPromptPlaceholder()
		if profile.Mode == panecommon.LayoutTiny || m.layout.width < 24 {
			frame.divider = m.divider()
			frame.composer = m.promptView()
		} else {
			topAbove := false
			if top := m.panes.bottom.top(); top != nil && top.PresentationMode() != paneBelowComposer {
				topAbove = true
			}
			if frame.top != "" && topAbove {
				frame.divider = m.divider()
			}
			frame.composer = m.promptView()
		}
	}
	for _, part := range []string{frame.header, frame.divider, frame.status, frame.tip, frame.queueBar, frame.top, frame.composer} {
		if part != "" {
			frame.height += lipgloss.Height(part)
		}
	}
	// Reserve the separator row only when a transcript row still fits;
	// compact terminals otherwise overflow by one row.
	if m.paneComposerGap(frame) && frame.height+2 <= m.layout.height {
		frame.paneGap = true
		frame.height++
	}
	if frame.footer != "" {
		frame.height += lipgloss.Height(frame.footer)
	}
	return frame
}

func chromeDivider(width int) string {
	return mutedStyle.Render(strings.Repeat("─", max(1, width)))
}

// divider returns the memoized chrome divider for the current layout width.
func (m *bubbleModel) divider() string {
	if m.layout.dividerValid && m.layout.dividerWidth == m.layout.width {
		return m.layout.dividerText
	}
	text := chromeDivider(m.layout.width)
	m.layout.dividerWidth = m.layout.width
	m.layout.dividerText = text
	m.layout.dividerValid = true
	return text
}

type viewportScrollSnapshot struct {
	follow      bool
	yOffset     int
	anchor      tuihistory.ScrollAnchor
	anchorValid bool
}

func (m *bubbleModel) requestRelayout() {
	m.layout.dirty = true
}

// invalidateWidthDependentCaches drops memoized rows and transcript renders
// that were measured with the previous terminal width method.
func (m *bubbleModel) invalidateWidthDependentCaches() {
	if m == nil {
		return
	}
	if m.historyState != nil {
		m.historyState.InvalidateTextMetrics()
	}
	m.sessionHeaderCache.renderedValid = false
	m.composerTopValid = false
	m.composerBottomValid = false
	m.idleFooterValid = false
	m.layout.dividerValid = false
	m.invalidateViewportView()
	m.requestRelayout()
}

// requestPaneRefresh marks only the top pane slot dirty. Content-only pane
// updates (filtering, selection) refresh the top pane and escalate to a full
// relayout only when the rendered height changes.
func (m *bubbleModel) requestPaneRefresh() {
	m.layout.topDirty = true
}

func (m *bubbleModel) reconcileLayout() {
	if m == nil {
		return
	}
	if !m.layout.dirty {
		if !m.layout.topDirty {
			return
		}
		m.reconcileTopPane()
		if !m.layout.dirty {
			return
		}
	}
	m.layout.dirty = false
	m.layout.topDirty = false
	m.preparePaneViews()
	frame, reusable := m.updateComposerHeightLimit()
	if !reusable {
		frame = m.buildFrameLayout()
	}
	scroll := m.captureViewportScroll()
	m.applyFrameLayout(scroll, frame)
}

func (m *bubbleModel) reconcileTopPane() {
	m.layout.topDirty = false
	if m == nil || m.panes.bottom == nil {
		return
	}
	top := m.panes.bottom.top()
	newTop := ""
	if top != nil {
		newTop = top.Render(m.paneRenderContextForRender(top))
	}
	oldHeight := 0
	if m.layout.frame.top != "" {
		oldHeight = lipgloss.Height(m.layout.frame.top)
	}
	newHeight := 0
	if newTop != "" {
		newHeight = lipgloss.Height(newTop)
	}
	if oldHeight != newHeight {
		m.requestRelayout()
		return
	}
	if m.layout.frame.top == newTop {
		return
	}
	m.layout.generation++
	m.layout.frame.generation = m.layout.generation
	m.layout.frame.top = newTop
	m.invalidateLiveView()
}

// updateComposerHeightLimit derives the composer's row cap from the space left
// by the rest of the frame. It returns the frame it measured along with whether
// that frame is still valid: changing MaxHeight alters prompt height, so a
// frame built at the old cap must be rebuilt by the caller.
func (m *bubbleModel) updateComposerHeightLimit() (frameLayout, bool) {
	if m == nil || m.layout.width <= 0 || m.layout.height <= 0 || m.panes.bottom == nil || !m.panes.bottom.composerVisible() {
		return frameLayout{}, false
	}
	prompt := m.panes.bottom.prompt()
	if prompt == nil {
		return frameLayout{}, false
	}

	frame := m.buildFrameLayout()
	fixedHeight := frame.height - prompt.Height()
	availableRows := m.layout.height - minTranscriptViewportRows - fixedHeight
	maxRows := min(maxComposerVisibleRows, max(1, availableRows))
	if prompt.MaxHeight == maxRows {
		return frame, true
	}

	prompt.MaxHeight = maxRows
	prompt.SetWidth(composerUsableWidth(m.layout.width))
	return frameLayout{}, false
}

func (m *bubbleModel) preparePaneViews() {
	if m == nil || m.panes.bottom == nil {
		return
	}
	top := m.panes.bottom.top()
	ctx := m.paneRenderContextForRender(top)
	switch view := top.(type) {
	case *skillsPaneView:
		view.resize(ctx)
	case *todoPaneView:
		view.resize(ctx)
	case *sessionResumePaneView:
		view.resize(ctx)
	case *modelSetupPaneView:
		view.resize(m.layout.width, m.layout.height)
	case *providerPaneView:
		view.resize(m.layout.width, m.layout.height)
	case *providerSelectPaneView:
		view.resize(m.layout.width, m.layout.height)
	}
}

func (m *bubbleModel) applyFrameLayout(scroll viewportScrollSnapshot, frame frameLayout) {
	m.layout.generation++
	frame.generation = m.layout.generation
	m.layout.frame = frame
	m.layout.geometry = panecommon.ResolveFrameGeometry(m.layout.width, m.layout.height, frame.height)
	viewportHeight := m.layout.geometry.ViewportHeight
	sizeChanged := m.viewport.Width() != m.layout.width || m.viewport.Height() != viewportHeight
	if sizeChanged {
		m.viewport.SetWidth(m.layout.width)
		m.viewport.SetHeight(viewportHeight)
		m.invalidateViewportView()
	} else {
		m.invalidateLiveView()
	}

	historyChanged := false
	if m.historyState != nil {
		committedRev, activeRev := m.historyState.Revisions()
		historyChanged = committedRev != m.conversationViewport.committedRevision ||
			activeRev != m.conversationViewport.activeRevision
	}

	if sizeChanged || historyChanged {
		m.refreshViewportWithScroll(scroll)
	}
}

func (m *bubbleModel) refreshFrameLayout() {
	if m == nil {
		return
	}
	m.preparePaneViews()
	frame := m.buildFrameLayout()
	if frame.height != m.layout.frame.height {
		m.requestRelayout()
		return
	}
	m.layout.generation++
	frame.generation = m.layout.generation
	m.layout.frame = frame
	m.invalidateLiveView()
	m.layout.geometry = panecommon.ResolveFrameGeometry(m.layout.width, m.layout.height, frame.height)
}

func (m *bubbleModel) refreshStatusFrame() {
	if m == nil {
		return
	}
	newStatus := m.statusView()
	oldStatusHeight := 0
	if m.layout.frame.status != "" {
		oldStatusHeight = lipgloss.Height(m.layout.frame.status)
	}
	newStatusHeight := 0
	if newStatus != "" {
		newStatusHeight = lipgloss.Height(newStatus)
	}
	if oldStatusHeight != newStatusHeight {
		m.requestRelayout()
		return
	}
	m.layout.generation++
	m.layout.frame.generation = m.layout.generation
	m.layout.frame.status = newStatus
	m.invalidateLiveView()
}

func (m *bubbleModel) refreshComposerFrame() {
	if m == nil {
		return
	}
	if !m.panes.bottom.composerVisible() {
		return
	}
	m.syncPromptPlaceholder()
	newComposer := m.promptView()
	oldComposerHeight := 0
	if m.layout.frame.composer != "" {
		oldComposerHeight = lipgloss.Height(m.layout.frame.composer)
	}
	newComposerHeight := 0
	if newComposer != "" {
		newComposerHeight = lipgloss.Height(newComposer)
	}
	if oldComposerHeight != newComposerHeight {
		m.requestRelayout()
		return
	}
	m.layout.generation++
	m.layout.frame.generation = m.layout.generation
	m.layout.frame.composer = newComposer
	m.invalidateLiveView()
}

func (m *bubbleModel) refreshViewport() {
	m.refreshViewportWithScroll(m.captureViewportScroll())
}
