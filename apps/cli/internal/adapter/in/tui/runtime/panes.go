package runtime

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	difflogic "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/panes/diff"
	mcplogic "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/panes/mcp"
	ruleslogic "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/panes/rules"
	sessionlogic "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/panes/session"
	staticpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/panes/static"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/paneutil"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/reasoningpolicy"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/workspaceio"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/state/agentui"
	tuihistory "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/history"
	artifactpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/artifact"
	panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"
	contextpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/context"
	diffpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/diff"
	goalplanpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/goalplan"
	mcppane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/mcp"
	permissionpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/permission"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelcatalog"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

func (m *bubbleModel) toggleBottomPane(id string, build func() bottomPaneView) {
	if m.panes.bottom.has(id) {
		m.panes.bottom.remove(id)
		m.requestRelayout()
		return
	}
	m.panes.bottom.push(build())
	m.requestRelayout()
}

func renderChoiceRows(choices []staticpane.Choice, selected, labelWidth int) []string {
	rows := make([]string, 0, len(choices)+2)
	for i, choice := range choices {
		marker := "  "
		style := mutedStyle
		if i == selected {
			marker = tuistyle.SelectionStyle.Render(glyphPrompt)
			style = tuistyle.SelectionStyle
		}
		rows = append(rows, marker+style.Render(textview.PadRight(choice.Label, labelWidth))+" "+mutedStyle.Render(choice.Desc))
	}
	return rows
}

func closeResult(paneID string) paneKeyResult {
	return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: paneID}}
}

// --- Shortcuts Pane ---

const shortcutsViewID = "shortcuts"

type shortcutsPaneView struct{}

func (*shortcutsPaneView) ID() string                             { return shortcutsViewID }
func (*shortcutsPaneView) PresentationMode() panePresentationMode { return paneBelowComposer }

func shortcutRow(binding key.Binding) string {
	help := binding.Help()
	desc := help.Desc
	if desc != "" {
		desc = strings.ToUpper(desc[:1]) + desc[1:]
	}
	return tuistyle.FocusStyle.Render(textview.PadRight(help.Key, 12)) + mutedStyle.Render(" "+desc)
}

func (*shortcutsPaneView) Render(ctx paneRenderContext) string {
	keys := newBubbleKeyMap()
	setComposerNewlineHelp(&keys.Newline, ctx.keyboardCapability)
	rows := []string{
		shortcutRow(keys.Submit), shortcutRow(keys.Newline), shortcutRow(keys.ToggleModel),
		shortcutRow(keys.Transcript), shortcutRow(keys.ToggleTodo), shortcutRow(keys.ToggleSkills),
		shortcutRow(keys.CyclePermission), shortcutRow(keys.Quit),
	}
	if ctx.height >= 26 {
		rows = []string{
			tuistyle.FocusStyle.Render(textview.PadRight("/", 12)) + mutedStyle.Render(" Open slash commands"),
			tuistyle.FocusStyle.Render(textview.PadRight("?", 12)) + mutedStyle.Render(" Keyboard shortcuts"),
			shortcutRow(keys.Submit), shortcutRow(keys.Newline),
			tuistyle.FocusStyle.Render(textview.PadRight("!", 12)) + mutedStyle.Render(" Workspace shell command"),
			tuistyle.FocusStyle.Render(textview.PadRight("@", 12)) + mutedStyle.Render(" Mention workspace files"),
			tuistyle.FocusStyle.Render(textview.PadRight("tab", 12)) + mutedStyle.Render(" Complete"),
			shortcutRow(keys.CyclePermission), shortcutRow(keys.ToggleModel), shortcutRow(keys.ToggleSkills),
			shortcutRow(keys.ToggleTodo), shortcutRow(keys.Transcript),
			tuistyle.FocusStyle.Render(textview.PadRight("esc", 12)) + mutedStyle.Render(" Go back / close"),
			shortcutRow(keys.Quit),
			tuistyle.FocusStyle.Render(textview.PadRight("pgup/pgdn", 12)) + mutedStyle.Render(" Scroll"),
		}
	}
	count := len(rows)
	if ctx.height >= 26 && layoutModeForHeight(ctx.height) == layoutNormal && ctx.subagentsEnabled {
		rows = append(rows, "")
		for _, line := range textview.WrapLines("Status: "+agentui.LegendCompact(), panecommon.PaneContentWidth(ctx.width)) {
			rows = append(rows, mutedStyle.Render(line))
		}
	}
	help := paneKeyboardHelp(ctx.width-4, "esc/?", "Go Back")
	return renderModalRows(ctx, panecommon.ToneColor(panecommon.ToneAssistant), paneSection("Shortcuts", rows, help, fmt.Sprintf("%d shortcuts", count), ctx.width))
}

func (*shortcutsPaneView) HandlePaneKey(_ paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	if key.Matches(message, paneutil.Keys.Close, paneutil.Keys.Confirm) || message.Text == "?" {
		return closeResult(shortcutsViewID)
	}
	return paneKeyResult{handled: true}
}

func (m *bubbleModel) openShortcutsPane() {
	m.toggleBottomPane(shortcutsViewID, func() bottomPaneView { return &shortcutsPaneView{} })
}

// --- Low Concurrency Pane ---

const lowConcurrencyViewID = "low-concurrency"

type lowConcurrencyPaneView struct {
	index     int
	effective bool
	modelID   string
}

func (*lowConcurrencyPaneView) ID() string                             { return lowConcurrencyViewID }
func (*lowConcurrencyPaneView) PresentationMode() panePresentationMode { return paneBelowComposer }

func (v *lowConcurrencyPaneView) Render(ctx paneRenderContext) string {
	rows := renderChoiceRows(staticpane.LowConcurrencyChoices(), v.index, 6)
	state := "off"
	if v.effective {
		state = "on"
	}
	if v.modelID != "" {
		rows = append(rows, "", mutedStyle.Render(fmt.Sprintf("Effective  %s · %s", state, v.modelID)))
	} else {
		rows = append(rows, "", mutedStyle.Render("Effective  off · no active model"))
	}
	if layoutModeForHeight(ctx.height) == layoutNormal {
		rows = append(rows, mutedStyle.Render("Setting is session-scoped and cannot change while a turn is running."))
	}
	help := paneKeyboardHelp(ctx.width-4, "↑/↓", "Navigate", "enter", "Apply", "esc/q", "Go Back")
	return renderModalRows(ctx, panecommon.ToneColor(panecommon.ToneAssistant), paneSection("Low Concurrency", rows, help, v.modelID, ctx.width))
}

func (v *lowConcurrencyPaneView) HandlePaneKey(_ paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	switch {
	case key.Matches(message, paneutil.Keys.Close):
		return closeResult(lowConcurrencyViewID)
	case key.Matches(message, paneutil.Keys.Up):
		v.index = staticpane.ClampStep(v.index, -1, 3)
	case key.Matches(message, paneutil.Keys.Down):
		v.index = staticpane.ClampStep(v.index, 1, 3)
	case key.Matches(message, paneutil.Keys.Confirm):
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionSetLowConcurrency, lowConcurrency: modelconfig.LowConcurrencySetting(v.index)}}
	}
	return paneKeyResult{handled: true}
}

func (m *bubbleModel) openLowConcurrencyPane() {
	m.toggleBottomPane(lowConcurrencyViewID, func() bottomPaneView {
		return &lowConcurrencyPaneView{index: int(m.lowConcurrencyMode), effective: m.lowConcurrencyEffective(), modelID: m.activeModel}
	})
}

// --- Permission Mode Pane ---

const permissionModeViewID = "permission-mode"

type permissionModeChoice uint8

const (
	permissionModeAsk permissionModeChoice = iota
	permissionModePlan
	permissionModeAlwaysApprove
)

type permissionModePaneView struct{ index int }

func (*permissionModePaneView) ID() string                             { return permissionModeViewID }
func (*permissionModePaneView) PresentationMode() panePresentationMode { return paneBelowComposer }

func (v *permissionModePaneView) Render(ctx paneRenderContext) string {
	rows := renderChoiceRows(staticpane.PermissionModeChoices(), v.index, 16)
	if layoutModeForHeight(ctx.height) == layoutNormal {
		rows = append(rows, "", mutedStyle.Render("Static rule precedence is deny › ask › allow. Plan mode blocks mutating tools with a read-only CallGuard."))
	}
	help := paneKeyboardHelp(ctx.width-4, "↑/↓", "Navigate", "enter", "Select", "r", "Rules", "esc/q", "Go Back")
	return renderModalRows(ctx, panecommon.ToneColor(panecommon.ToneAssistant), paneSection("Permission Mode", rows, help, "shift+tab cycles", ctx.width))
}

func (v *permissionModePaneView) HandlePaneKey(_ paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	switch {
	case key.Matches(message, paneutil.Keys.Close):
		return closeResult(permissionModeViewID)
	case message.String() == "r":
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionOpenPermissionRules}}
	case key.Matches(message, paneutil.Keys.Up):
		v.index = staticpane.ClampStep(v.index, -1, 3)
	case key.Matches(message, paneutil.Keys.Down):
		v.index = staticpane.ClampStep(v.index, 1, 3)
	case key.Matches(message, paneutil.Keys.Confirm):
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionSetPermissionMode, permissionMode: permissionModeChoice(v.index)}}
	}
	return paneKeyResult{handled: true}
}

func currentPermissionModeChoice(m *bubbleModel) permissionModeChoice {
	if m != nil && m.planMode {
		return permissionModePlan
	}
	if m != nil && m.service != nil && m.service.Mode() == permission.ModeAlwaysApprove {
		return permissionModeAlwaysApprove
	}
	return permissionModeAsk
}

func (m *bubbleModel) syncPermissionModePane() {
	if view, _ := m.panes.bottom.find(permissionModeViewID).(*permissionModePaneView); view != nil {
		view.index = int(currentPermissionModeChoice(m))
	}
}

func (m *bubbleModel) openPermissionModePane() {
	m.toggleBottomPane(permissionModeViewID, func() bottomPaneView {
		return &permissionModePaneView{index: int(currentPermissionModeChoice(m))}
	})
}

func (m *bubbleModel) applyPermissionModeChoice(choice permissionModeChoice) {
	m.setPlanEnabled(false)
	var modeErr error
	switch choice {
	case permissionModePlan:
		modeErr = m.setPermissionMode(permission.ModeAsk)
		m.setPlanEnabled(true)
	case permissionModeAlwaysApprove:
		modeErr = m.setPermissionMode(permission.ModeAlwaysApprove)
	default:
		modeErr = m.setPermissionMode(permission.ModeAsk)
	}
	if modeErr != nil {
		m.appendError(fmt.Sprintf("failed to update permission mode: %v", modeErr))
	}
	m.syncPermissionModePane()
	m.requestRelayout()
}

func (m *bubbleModel) permissionModeLabel() string {
	if m.planMode {
		return "plan"
	}
	if m.service == nil {
		return "ask"
	}
	switch strings.TrimSpace(m.service.Mode().String()) {
	case "always-approve":
		return "auto"
	case "deny":
		return "deny"
	default:
		return "ask"
	}
}

// --- Skills Pane ---

const skillsViewID = "skills"

var skillPaneToggleKey = key.NewBinding(key.WithKeys("space", "t"))

type skillListItem struct {
	name        string
	description string
	scope       string
	active      bool
}

func (i skillListItem) FilterValue() string {
	if i.description != "" {
		return i.name + " " + i.description
	}
	return i.name
}
func (i skillListItem) Description() string { return i.description }
func (i skillListItem) Title() string {
	if i.active {
		return "[x] " + i.name
	}
	return "[ ] " + i.name
}

type skillSetupDelegate struct{}

func (skillSetupDelegate) Height() int                         { return 1 }
func (skillSetupDelegate) Spacing() int                        { return 0 }
func (skillSetupDelegate) Update(tea.Msg, *list.Model) tea.Cmd { return nil }
func (skillSetupDelegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	entry, ok := item.(skillListItem)
	if !ok {
		return
	}
	prefix := "  "
	style := bodyStyle
	if index == m.Index() {
		prefix = tuistyle.SelectionStyle.Render(glyphPrompt)
		style = tuistyle.SelectionStyle
	}
	prefixWidth := max(2, textview.Width(glyphPrompt))
	_, _ = fmt.Fprint(w, prefix+style.Render(truncateWithEllipsis(entry.Title(), max(1, m.Width()-prefixWidth))))
}

type skillsPaneView struct {
	picker      list.Model
	initialized bool
}

func (*skillsPaneView) ID() string                             { return skillsViewID }
func (*skillsPaneView) PresentationMode() panePresentationMode { return paneBelowComposer }

func (v *skillsPaneView) ensurePicker(ctx paneRenderContext) {
	if v.initialized {
		return
	}
	v.picker = paneutil.NewMinimalList(skillListItems(ctx.skillItems), skillSetupDelegate{}, panecommon.PaneContentWidth(ctx.width), max(4, min(8, ctx.height-6)))
	v.picker.InfiniteScrolling = true
	v.picker.SetStatusBarItemName("skill", "skills")
	v.picker.AdditionalShortHelpKeys = func() []key.Binding {
		return []key.Binding{
			key.NewBinding(key.WithKeys("enter", "space"), key.WithHelp("enter/space", "toggle")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "close")),
		}
	}
	v.initialized = true
	v.syncTitle(ctx)
}

func skillListItems(items []skillListItem) []list.Item {
	out := make([]list.Item, 0, len(items))
	for _, item := range items {
		out = append(out, item)
	}
	return out
}

func countActiveSkills(items []skillListItem) int {
	active := 0
	for _, skill := range items {
		if skill.active {
			active++
		}
	}
	return active
}

func (v *skillsPaneView) syncTitle(ctx paneRenderContext) {
	if !v.initialized {
		return
	}
	v.picker.Title = fmt.Sprintf("Skills · %d/%d active", countActiveSkills(ctx.skillItems), len(v.picker.Items()))
}

func (v *skillsPaneView) resize(ctx paneRenderContext) {
	if v == nil {
		return
	}
	v.ensurePicker(ctx)
	if !v.initialized {
		return
	}
	v.picker.SetSize(panecommon.PaneContentWidth(ctx.width), max(4, min(8, ctx.height-6)))
	v.syncTitle(ctx)
}

func (v *skillsPaneView) Render(ctx paneRenderContext) string {
	if !v.initialized {
		return ""
	}
	help := ""
	if layoutModeForHeight(ctx.height) != layoutTiny {
		help = paneKeyboardHelp(ctx.width-4, "↑/↓", "Navigate", "enter/space", "Toggle", "/", "Filter", "esc", "Close")
	}
	items := v.picker.VisibleItems()
	maxVisible := max(3, min(8, ctx.height-6))
	if layoutModeForHeight(ctx.height) == layoutTiny {
		maxVisible = min(2, maxVisible)
	}
	start, end := paneWindow(len(items), v.picker.Index(), maxVisible, layoutModeForHeight(ctx.height))
	listRows := make([]string, 0, end-start+1)
	if v.picker.SettingFilter() || v.picker.IsFiltered() {
		listRows = append(listRows, mutedStyle.Render("Search: ")+userStyle.Render(v.picker.FilterValue()))
	}
	for index := start; index < end; index++ {
		item, ok := items[index].(skillListItem)
		if !ok {
			continue
		}
		prefix := "  "
		style := bodyStyle
		if index == v.picker.Index() {
			prefix = tuistyle.SelectionStyle.Render(glyphPrompt)
			style = tuistyle.SelectionStyle
		}
		titleBudget := max(1, panecommon.PaneContentWidth(ctx.width)-max(2, textview.Width(glyphPrompt)))
		listRows = append(listRows, prefix+style.Render(truncateWithEllipsis(item.Title(), titleBudget)))
	}
	status := fmt.Sprintf("%d/%d active", countActiveSkills(ctx.skillItems), len(ctx.skillItems))
	if len(items) > end-start {
		status = fmt.Sprintf("%d-%d of %d · %s", start+1, end, len(items), status)
	}
	if selected, ok := v.picker.SelectedItem().(skillListItem); ok {
		status = selected.name + " · " + status
	}
	return renderModalRows(ctx, panecommon.ToneColor(panecommon.ToneAssistant), paneSection("Skills", listRows, help, status, ctx.width))
}

func (v *skillsPaneView) HandlePaneMsg(ctx paneRenderContext, msg tea.Msg) paneKeyResult {
	if v == nil {
		return paneKeyResult{}
	}
	v.ensurePicker(ctx)
	if _, ok := msg.(list.FilterMatchesMsg); ok {
		updated, cmd := v.picker.Update(msg)
		v.picker = updated
		v.syncTitle(ctx)
		return paneKeyResult{handled: true, cmd: cmd}
	}
	return paneKeyResult{}
}

func (v *skillsPaneView) HandlePaneKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	v.ensurePicker(ctx)
	if !v.initialized || len(ctx.skillItems) == 0 {
		return closeResult(skillsViewID)
	}
	switch {
	case key.Matches(message, skillPaneToggleKey, paneutil.Keys.Confirm):
		if !v.picker.SettingFilter() {
			selected, ok := v.picker.SelectedItem().(skillListItem)
			if !ok {
				return paneKeyResult{handled: true}
			}
			return paneKeyResult{handled: true, action: paneAction{kind: paneActionToggleSkill, skillName: selected.name}}
		}
	case message.Text >= "1" && message.Text <= "9":
		if index := int(message.Text[0] - '1'); index < len(v.picker.Items()) {
			v.picker.Select(index)
			v.syncTitle(ctx)
		}
		return paneKeyResult{handled: true}
	case key.Matches(message, paneutil.Keys.Escape):
		if !v.picker.SettingFilter() && !v.picker.IsFiltered() {
			return closeResult(skillsViewID)
		}
	case message.Text == "q":
		if !v.picker.SettingFilter() {
			return closeResult(skillsViewID)
		}
	}
	updated, cmd := v.picker.Update(message)
	v.picker = updated
	v.syncTitle(ctx)
	return paneKeyResult{handled: true, cmd: cmd}
}

func (v *skillsPaneView) refreshItems(ctx paneRenderContext) tea.Cmd {
	cmd := v.picker.SetItems(skillListItems(ctx.skillItems))
	v.syncTitle(ctx)
	return cmd
}

// --- Session Resume Pane ---

const sessionResumeViewID = "session-resume"
const maxSessionResumeRows = 7

type sessionResumeDelegate struct{}

func (sessionResumeDelegate) Height() int                                  { return 1 }
func (sessionResumeDelegate) Spacing() int                                 { return 0 }
func (sessionResumeDelegate) Update(tea.Msg, *list.Model) tea.Cmd          { return nil }
func (sessionResumeDelegate) Render(io.Writer, list.Model, int, list.Item) {}

type sessionListItem struct {
	summary   app.SessionSummary
	isCurrent bool
}

func (s sessionListItem) FilterValue() string {
	return sessionlogic.ItemPrimary(s.summary) + " " + s.summary.WorkspaceName + " " + s.summary.WorkspaceKey + " " + s.summary.AgentProfile + " " + s.summary.Preview
}
func (s sessionListItem) Title() string       { return sessionlogic.ItemPrimary(s.summary) }
func (s sessionListItem) Description() string { return strings.TrimSpace(s.summary.Preview) }

type sessionResumePaneView struct {
	picker      list.Model
	items       []sessionListItem
	initialized bool
	err         string
}

func (*sessionResumePaneView) ID() string                             { return sessionResumeViewID }
func (*sessionResumePaneView) PresentationMode() panePresentationMode { return paneBelowComposer }

func (v *sessionResumePaneView) selectedItem() (sessionListItem, bool) {
	if v == nil || !v.initialized || len(v.items) == 0 {
		return sessionListItem{}, false
	}
	item, ok := v.picker.SelectedItem().(sessionListItem)
	return item, ok
}

func (v *sessionResumePaneView) resize(ctx paneRenderContext) {
	if v == nil || !v.initialized || len(v.items) == 0 {
		return
	}
	v.picker.SetSize(panecommon.PaneContentWidth(ctx.width), max(4, min(maxSessionResumeRows, ctx.height-6)))
}

func (v *sessionResumePaneView) Render(ctx paneRenderContext) string {
	contentWidth := panecommon.PaneContentWidth(ctx.width)
	if v.err != "" {
		message := truncateWithEllipsis("Could not load sessions: "+v.err, max(10, contentWidth))
		help := paneKeyboardHelp(ctx.width-4, "r", "Retry", "esc/q", "Go Back")
		return renderModalRows(ctx, panecommon.ToneColor(panecommon.ToneAssistant), paneSection("Sessions", []string{warningStyle.Render(message)}, help, "error", ctx.width))
	}
	if !v.initialized || len(v.items) == 0 {
		help := paneKeyboardHelp(ctx.width-4, "esc/q", "Go Back")
		return renderModalRows(ctx, panecommon.ToneColor(panecommon.ToneAssistant), paneSection("Sessions", []string{mutedStyle.Render("No sessions found.")}, help, "0 sessions", ctx.width))
	}
	help := paneKeyboardHelp(ctx.width-4, "↑/↓", "Navigate", "enter", "Resume", "/", "Filter", "esc/q", "Close")
	items := v.picker.VisibleItems()
	start, end := paneWindow(len(items), v.picker.Index(), maxSessionResumeRows, layoutModeForHeight(ctx.height))
	listRows := make([]string, 0, end-start+1)
	if v.picker.SettingFilter() || v.picker.IsFiltered() {
		listRows = append(listRows, mutedStyle.Render("Search: ")+userStyle.Render(v.picker.FilterValue()))
	}
	now := time.Now()
	for index := start; index < end; index++ {
		item, ok := items[index].(sessionListItem)
		if !ok {
			continue
		}
		prefix, style := "  ", bodyStyle
		if index == v.picker.Index() {
			prefix, style = tuistyle.SelectionStyle.Render(glyphPrompt), tuistyle.SelectionStyle
		}
		currentTag, currentTagPlain := "", ""
		if item.isCurrent {
			currentTagPlain, currentTag = " [current]", " "+successStyle.Render("[current]")
		}
		prefixWidth := max(2, textview.Width(glyphPrompt))
		meta := truncateWithEllipsis(sessionlogic.Meta(item.summary, now), max(10, contentWidth/2))
		metaWidth, currentTagWidth := textview.Width(meta), textview.Width(currentTagPlain)
		titleBudget := contentWidth - prefixWidth - currentTagWidth - metaWidth - 1
		if titleBudget < 8 {
			titleBudget = max(4, contentWidth-currentTagWidth-prefixWidth)
			meta, metaWidth = "", 0
		}
		primary := truncateWithEllipsis(sessionlogic.ItemPrimary(item.summary), titleBudget)
		gap := max(1, contentWidth-prefixWidth-textview.Width(primary)-currentTagWidth-metaWidth)
		row := prefix + style.Render(primary) + currentTag + strings.Repeat(" ", gap)
		if meta != "" {
			row += mutedStyle.Render(meta)
		}
		listRows = append(listRows, row)
	}
	if v.picker.IsFiltered() && len(items) == 0 {
		listRows = append(listRows,
			mutedStyle.Render("No sessions found."),
			mutedStyle.Render("Clear the search with esc, then filter by title, workspace, profile, or preview."),
		)
	}
	status := fmt.Sprintf("%d sessions", len(v.items))
	if len(items) > end-start {
		status = fmt.Sprintf("%d-%d of %d · %s", start+1, end, len(items), status)
	}
	if selected, ok := v.selectedItem(); ok {
		detail := strings.TrimSpace(selected.summary.Preview)
		if detail == "" {
			detail = sessionlogic.ItemPrimary(selected.summary)
		}
		status = truncateWithEllipsis(selected.summary.ID, 32) + " · " + truncateWithEllipsis(detail, 36)
	}
	return renderModalRows(ctx, panecommon.ToneColor(panecommon.ToneAssistant), paneSection("Sessions", listRows, help, status, ctx.width))
}

func (v *sessionResumePaneView) HandlePaneMsg(_ paneRenderContext, msg tea.Msg) paneKeyResult {
	if v == nil {
		return paneKeyResult{}
	}
	if _, ok := msg.(list.FilterMatchesMsg); ok {
		updated, cmd := v.picker.Update(msg)
		v.picker = updated
		return paneKeyResult{handled: true, cmd: cmd}
	}
	return paneKeyResult{}
}

func (v *sessionResumePaneView) HandlePaneKey(_ paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	if v == nil {
		return paneKeyResult{}
	}
	if v.err != "" {
		if key.Matches(message, paneutil.Keys.Close, paneutil.Keys.Escape) {
			return closeResult(sessionResumeViewID)
		}
		if message.Text == "r" {
			return paneKeyResult{handled: true, action: paneAction{kind: paneActionReloadSessions}}
		}
		return paneKeyResult{handled: true}
	}
	if !v.initialized || len(v.items) == 0 {
		if key.Matches(message, paneutil.Keys.Close, paneutil.Keys.Escape) {
			return closeResult(sessionResumeViewID)
		}
		return paneKeyResult{handled: true}
	}
	switch {
	case key.Matches(message, paneutil.Keys.Close, paneutil.Keys.Escape):
		if !v.picker.SettingFilter() && !v.picker.IsFiltered() {
			return closeResult(sessionResumeViewID)
		}
	case key.Matches(message, paneutil.Keys.Confirm):
		if !v.picker.SettingFilter() {
			if selected, ok := v.selectedItem(); ok {
				return paneKeyResult{handled: true, action: paneAction{kind: paneActionResumeSession, sessionID: selected.summary.ID}}
			}
			return closeResult(sessionResumeViewID)
		}
	case message.Text == "q":
		if !v.picker.SettingFilter() {
			return closeResult(sessionResumeViewID)
		}
	}
	updated, cmd := v.picker.Update(message)
	v.picker = updated
	return paneKeyResult{handled: true, cmd: cmd}
}

func (m *bubbleModel) loadSessionResumePane() *sessionResumePaneView {
	view := &sessionResumePaneView{initialized: true}
	if m == nil || m.sessions == nil {
		view.err = "session service is unavailable"
		return view
	}
	summaries, err := m.sessions.ListSummaries(m.ctx, app.SessionListOptions{Limit: 0})
	if err != nil {
		view.err = err.Error()
		return view
	}
	sessionlogic.SortSummaries(summaries)
	items := make([]sessionListItem, 0, len(summaries))
	initialIndex := 0
	for _, s := range summaries {
		isCurrent := m.sessionID != "" && s.ID == m.sessionID
		if isCurrent {
			initialIndex = len(items)
		}
		items = append(items, sessionListItem{summary: s, isCurrent: isCurrent})
	}
	view.items = items
	if len(items) == 0 {
		return view
	}
	listItems := make([]list.Item, 0, len(items))
	for _, item := range items {
		listItems = append(listItems, item)
	}
	picker := paneutil.NewMinimalList(listItems, sessionResumeDelegate{}, defaultBubbleWidth-8, 7)
	picker.InfiniteScrolling = true
	picker.Select(initialIndex)
	view.picker = picker
	return view
}

func (m *bubbleModel) openSessionResumePane() {
	if m == nil {
		return
	}
	m.toggleBottomPane(sessionResumeViewID, func() bottomPaneView { return m.loadSessionResumePane() })
}

func (m *bubbleModel) reloadSessionResumePane() {
	if m == nil {
		return
	}
	view, _ := m.panes.bottom.find(sessionResumeViewID).(*sessionResumePaneView)
	if view == nil {
		m.openSessionResumePane()
		return
	}
	*view = *m.loadSessionResumePane()
	m.requestRelayout()
}

// --- Context Usage Pane (/context) ---

const contextViewID = "context"

type contextPaneView struct {
	snapshot     contextpane.Snapshot
	scrollOffset int
}

func (*contextPaneView) ID() string                             { return contextViewID }
func (*contextPaneView) PresentationMode() panePresentationMode { return paneBelowComposer }

func (m *bubbleModel) activeContextWindow() int {
	if m == nil {
		return 0
	}
	if m.runner != nil {
		if w := app.ModelContextWindow(m.runner); w > 0 {
			return w
		}
	}
	if rm, ok := m.activeRemoteModel(); ok {
		if resolved := modelcatalog.ResolveRemoteMetadata(m.activeProvider, rm); resolved.Profile.ContextWindow > 0 {
			return resolved.Profile.ContextWindow
		}
	}
	return 0
}

func (m *bubbleModel) buildContextUsageSnapshot() contextpane.Snapshot {
	snap := contextpane.Snapshot{
		ModelLabel:     strings.TrimSpace(m.activeModel),
		ReasoningLabel: reasoningpolicy.EffortLabel(m.reasoningEffort),
		WindowTokens:   m.activeContextWindow(),
	}
	if snap.ModelLabel == "" {
		snap.ModelLabel = "unconfigured model"
	}
	if snap.WindowTokens > 0 {
		snap.CompactThreshold = (snap.WindowTokens * contextpane.CompactPct) / 100
	}
	if m.historyState != nil {
		accumulate := func(cell tuihistory.HistoryCell) {
			switch c := cell.(type) {
			case *tuihistory.UserCell:
				snap.UserTokens += contextpane.EstimateTokens(c.Text)
			case tuihistory.UserCell:
				snap.UserTokens += contextpane.EstimateTokens(c.Text)
			case *tuihistory.AssistantCell:
				snap.AssistantTokens += contextpane.EstimateTokens(c.Text)
			case *tuihistory.ReasoningCell:
				if c.TokenCount > 0 {
					snap.AssistantTokens += c.TokenCount
				} else {
					snap.AssistantTokens += contextpane.EstimateTokens(c.Content)
				}
			case *tuihistory.ToolCell:
				snap.ToolTokens += contextpane.EstimateTokens(c.Name) + contextpane.EstimateTokens(c.Body) + contextpane.EstimateTokens(c.Stdout) + contextpane.EstimateTokens(c.Stderr)
			case *tuihistory.HistoricalToolCell:
				snap.ToolTokens += contextpane.EstimateTokens(c.Name) + contextpane.EstimateTokens(c.Text)
			case *tuihistory.ExecCell:
				snap.ToolTokens += contextpane.EstimateTokens(c.Command) + contextpane.EstimateTokens(c.Body) + contextpane.EstimateTokens(c.Stdout) + contextpane.EstimateTokens(c.Stderr)
			case *tuihistory.PatchCell:
				snap.ToolTokens += contextpane.EstimateTokens(c.Summary) + contextpane.EstimateTokens(c.Body) + contextpane.EstimateTokens(c.Diff)
			case *tuihistory.AgentRunCell:
				snap.ToolTokens += contextpane.EstimateTokens(c.Task) + contextpane.EstimateTokens(c.Summary)
			}
		}
		for _, cell := range m.historyState.Cells() {
			accumulate(cell)
		}
		accumulate(m.historyState.Active())
	}
	snap.UsedTokens = snap.UserTokens + snap.AssistantTokens + snap.ToolTokens
	if snap.WindowTokens > 0 {
		snap.FreeTokens = max(0, snap.WindowTokens-snap.UsedTokens)
	}
	activeSkills := 0
	if m.skills != nil {
		activeSkills = len(m.skills.ActiveSkills())
	}
	snap.SystemItems = workspaceio.DiscoverSystemContextItems(workspaceio.ContextProbe{
		WorkDir:        m.workDir,
		ProjectTrusted: m.projectTrusted,
		ActiveSkills:   activeSkills,
		ActiveGoal:     m.activeGoal,
		TruncateGoal:   truncateWithEllipsis,
	})
	return snap
}

func (v *contextPaneView) Render(ctx paneRenderContext) string {
	return renderModalRows(ctx, panecommon.ToneColor(panecommon.ToneAssistant), contextpane.RenderRows(v.snapshot, ctx.width, ctx.height, v.scrollOffset))
}

func (v *contextPaneView) HandlePaneKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	switch {
	case key.Matches(message, paneutil.Keys.Close, paneutil.Keys.Confirm) || message.String() == "q":
		return closeResult(contextViewID)
	case message.String() == "up" || message.String() == "k":
		v.scrollOffset = max(0, v.scrollOffset-1)
	case message.String() == "down" || message.String() == "j":
		v.scrollOffset++
	case message.String() == "pgup":
		v.scrollOffset = max(0, v.scrollOffset-max(1, ctx.height/3))
	case message.String() == "pgdown":
		v.scrollOffset += max(1, ctx.height/3)
	case message.String() == "home":
		v.scrollOffset = 0
	}
	return paneKeyResult{handled: true}
}

func (m *bubbleModel) openContextPane() {
	m.toggleBottomPane(contextViewID, func() bottomPaneView { return &contextPaneView{snapshot: m.buildContextUsageSnapshot()} })
}

// --- MCP Servers Pane (/mcp) ---

const mcpViewID = "mcp"

type mcpPaneView struct {
	snapshot     mcppane.Snapshot
	selected     int
	scrollOffset int
	expanded     string
	adding       bool
	addDraft     string
	statusNote   string
	errorNote    string
	addServer    func(name, command string, args []string) error
	deleteServer func(name string) error
	refresh      func() mcppane.Snapshot
}

func (*mcpPaneView) ID() string                             { return mcpViewID }
func (*mcpPaneView) PresentationMode() panePresentationMode { return paneBelowComposer }

func (m *bubbleModel) buildMCPSnapshot() mcppane.Snapshot {
	snap := mcppane.Snapshot{Source: "active session registry"}
	if m == nil {
		return snap
	}
	var defs []tool.Definition
	if m.registry != nil {
		defs = m.registry.Definitions()
	}
	servers, hasSaved := mcplogic.BuildServers(context.Background(), defs, m.application.MCPIntegrations)
	if hasSaved {
		snap.Source = app.DefaultDisplayPaths().UserConfig
	}
	snap.Servers = make([]mcppane.Server, 0, len(servers))
	for _, srv := range servers {
		tools := make([]mcppane.ToolEntry, 0, len(srv.Tools))
		for _, t := range srv.Tools {
			tools = append(tools, mcppane.ToolEntry{Name: t.Name, Description: t.Description, Safety: t.Safety})
		}
		snap.Servers = append(snap.Servers, mcppane.Server{Name: srv.Name, Status: srv.Status, Command: srv.Command, Saved: srv.Saved, Tools: tools})
	}
	return snap
}

func (v *mcpPaneView) Render(ctx paneRenderContext) string {
	snap := v.snapshot
	snap.Adding, snap.AddDraft, snap.StatusNote, snap.ErrorNote = v.adding, v.addDraft, v.statusNote, v.errorNote
	return renderWideSettingsCard(ctx, panecommon.ToneColor(panecommon.ToneAssistant), mcppane.RenderRows(snap, ctx.width, ctx.height, v.selected, v.scrollOffset, v.expanded))
}

func (v *mcpPaneView) HandlePaneKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	if v.adding {
		next, act := paneutil.ApplyDraftKey(v.addDraft, message)
		switch act {
		case paneutil.DraftCancel:
			v.adding, v.addDraft, v.errorNote = false, "", ""
		case paneutil.DraftSubmit:
			name, command, args, err := mcplogic.ParseAddDraft(v.addDraft)
			if err != nil {
				v.errorNote = err.Error()
				return paneKeyResult{handled: true}
			}
			if v.addServer != nil {
				if err := v.addServer(name, command, args); err != nil {
					v.errorNote = err.Error()
					return paneKeyResult{handled: true}
				}
			}
			if v.refresh != nil {
				v.snapshot = v.refresh()
			}
			v.adding, v.addDraft, v.errorNote = false, "", ""
			v.statusNote = "Saved MCP server " + name + " · restart session to connect"
		default:
			v.addDraft = next
		}
		return paneKeyResult{handled: true}
	}
	switch message.String() {
	case "esc", "q":
		return closeResult(mcpViewID)
	case "up", "k":
		v.selected = staticpane.ClampStep(v.selected, -1, len(v.snapshot.Servers))
	case "down", "j":
		v.selected = staticpane.ClampStep(v.selected, 1, len(v.snapshot.Servers))
	case "pgup":
		v.scrollOffset = max(0, v.scrollOffset-max(1, ctx.height/3))
	case "pgdown":
		v.scrollOffset += max(1, ctx.height/3)
	case "home":
		v.scrollOffset = 0
	case "enter":
		if v.selected >= 0 && v.selected < len(v.snapshot.Servers) {
			name := v.snapshot.Servers[v.selected].Name
			if v.expanded == name {
				v.expanded = ""
			} else {
				v.expanded = name
			}
			v.scrollOffset = 0
		}
	case "a":
		if v.addServer != nil {
			v.adding, v.addDraft, v.errorNote, v.statusNote = true, "", "", ""
		}
	case "d":
		if len(v.snapshot.Servers) == 0 || v.deleteServer == nil {
			return paneKeyResult{handled: true}
		}
		target := v.snapshot.Servers[min(max(0, v.selected), len(v.snapshot.Servers)-1)]
		if !target.Saved {
			v.errorNote = target.Name + " is not a saved user integration"
			return paneKeyResult{handled: true}
		}
		if err := v.deleteServer(target.Name); err != nil {
			v.errorNote = err.Error()
			return paneKeyResult{handled: true}
		}
		if v.refresh != nil {
			v.snapshot = v.refresh()
		}
		v.clampSelection()
		v.errorNote = ""
		v.statusNote = "Removed MCP server " + target.Name
	case "r":
		if v.refresh != nil {
			v.snapshot = v.refresh()
			v.clampSelection()
		}
	}
	return paneKeyResult{handled: true}
}

func (v *mcpPaneView) clampSelection() {
	if len(v.snapshot.Servers) == 0 {
		v.selected, v.expanded, v.scrollOffset = 0, "", 0
	} else if v.selected >= len(v.snapshot.Servers) {
		v.selected = len(v.snapshot.Servers) - 1
	}
}

func (m *bubbleModel) openMCPPane() {
	m.toggleBottomPane(mcpViewID, func() bottomPaneView {
		var addFn func(name, command string, args []string) error
		var delFn func(name string) error
		if m.application.MCPIntegrations.Available() {
			addFn = func(name, command string, args []string) error {
				return mcplogic.UpsertServer(context.Background(), m.application.MCPIntegrations, name, command, args)
			}
			delFn = func(name string) error {
				return mcplogic.DeleteServer(context.Background(), m.application.MCPIntegrations, name)
			}
		}
		return &mcpPaneView{snapshot: m.buildMCPSnapshot(), addServer: addFn, deleteServer: delFn, refresh: m.buildMCPSnapshot}
	})
}

// --- Permission Rules Editor Pane (/permission rules) ---

const permissionRulesViewID = "permission-rules"

type permissionRulesPaneView struct {
	rules        []permission.Rule
	scope        string
	scopeDetail  string
	tabIndex     int
	selected     int
	scrollOffset int
	adding       bool
	editingRule  *permission.Rule
	addDraft     string
	statusNote   string
	errorNote    string
	addRule      func(permission.Rule) error
	deleteRule   func(permission.Rule) error
	refresh      func() []permission.Rule
}

func (*permissionRulesPaneView) ID() string                             { return permissionRulesViewID }
func (*permissionRulesPaneView) PresentationMode() panePresentationMode { return paneBelowComposer }

func (v *permissionRulesPaneView) Render(ctx paneRenderContext) string {
	return renderWideSettingsCard(ctx, panecommon.ToneColor(panecommon.ToneAssistant), permissionpane.RenderRulesRows(permissionpane.RulesSnapshot{
		Width: ctx.width, Height: ctx.height, Scope: v.scope, ScopeDetail: v.scopeDetail,
		ActiveTab: ruleslogic.Tabs[v.tabIndex], Rules: v.rules, Selected: v.selected,
		ScrollOffset: v.scrollOffset, Adding: v.adding, Editing: v.editingRule != nil,
		AddDraft: v.addDraft, StatusNote: v.statusNote, ErrorNote: v.errorNote,
	}))
}

func (v *permissionRulesPaneView) HandlePaneKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	activeAction := ruleslogic.Tabs[v.tabIndex]
	if v.adding {
		next, act := paneutil.ApplyDraftKey(v.addDraft, message)
		switch act {
		case paneutil.DraftCancel:
			v.adding, v.editingRule, v.addDraft, v.errorNote = false, nil, "", ""
		case paneutil.DraftSubmit:
			rule, err := ruleslogic.ParseDraft(activeAction, v.addDraft)
			if err != nil {
				v.errorNote = err.Error()
				return paneKeyResult{handled: true}
			}
			prev := v.editingRule
			if v.addRule != nil {
				if err := v.addRule(rule); err != nil {
					v.errorNote = err.Error()
					return paneKeyResult{handled: true}
				}
			}
			// Fail-safe edit: remove the old rule only after saving the replacement succeeds.
			if prev != nil && *prev != rule && v.deleteRule != nil {
				if err := v.deleteRule(*prev); err != nil {
					v.errorNote = err.Error()
					return paneKeyResult{handled: true}
				}
			}
			if v.refresh != nil {
				v.rules = v.refresh()
			}
			verb := "Added"
			if prev != nil {
				verb = "Updated"
			}
			v.adding, v.editingRule, v.addDraft, v.errorNote = false, nil, "", ""
			v.statusNote = fmt.Sprintf("%s %s %s %s", verb, rule.Action.String(), rule.Tool, rule.Pattern)
		default:
			v.addDraft = next
		}
		return paneKeyResult{handled: true}
	}

	filtered := permissionpane.RulesByAction(v.rules, activeAction)
	switch message.String() {
	case "esc", "q":
		return closeResult(permissionRulesViewID)
	case "left", "h":
		v.tabIndex = (v.tabIndex + len(ruleslogic.Tabs) - 1) % len(ruleslogic.Tabs)
		v.selected, v.scrollOffset, v.statusNote, v.errorNote = 0, 0, "", ""
	case "right", "l", "tab":
		v.tabIndex = (v.tabIndex + 1) % len(ruleslogic.Tabs)
		v.selected, v.scrollOffset, v.statusNote, v.errorNote = 0, 0, "", ""
	case "up", "k":
		v.selected = staticpane.ClampStep(v.selected, -1, len(filtered))
	case "down", "j":
		v.selected = staticpane.ClampStep(v.selected, 1, len(filtered))
	case "pgup":
		v.scrollOffset = max(0, v.scrollOffset-max(1, ctx.height/3))
	case "pgdown":
		v.scrollOffset += max(1, ctx.height/3)
	case "a":
		v.adding, v.editingRule, v.addDraft, v.errorNote, v.statusNote = true, nil, "", "", ""
	case "e":
		if len(filtered) > 0 {
			target := filtered[min(max(0, v.selected), len(filtered)-1)]
			v.adding, v.editingRule, v.addDraft, v.errorNote, v.statusNote = true, &target, ruleslogic.FormatDraft(target), "", ""
		}
	case "d":
		if len(filtered) == 0 {
			return paneKeyResult{handled: true}
		}
		target := filtered[min(max(0, v.selected), len(filtered)-1)]
		if v.deleteRule != nil {
			if err := v.deleteRule(target); err != nil {
				v.errorNote = err.Error()
				return paneKeyResult{handled: true}
			}
		}
		if v.refresh != nil {
			v.rules = v.refresh()
		}
		nextLen := len(permissionpane.RulesByAction(v.rules, activeAction))
		v.selected = staticpane.ClampStep(v.selected, 0, nextLen)
		v.errorNote = ""
		v.statusNote = fmt.Sprintf("Deleted %s %s %s", target.Action.String(), target.Tool, target.Pattern)
	}
	return paneKeyResult{handled: true}
}

func (m *bubbleModel) currentPermissionRules() []permission.Rule {
	if m == nil || m.service == nil || m.service.Policy() == nil {
		return nil
	}
	return m.service.Policy().Rules()
}

func (m *bubbleModel) openPermissionRulesPane() {
	m.toggleBottomPane(permissionRulesViewID, func() bottomPaneView {
		scope, detail := "user", "user config · "+app.DefaultDisplayPaths().UserConfig
		saveToProject := m.projectTrusted && strings.TrimSpace(m.workDir) != ""
		if saveToProject {
			scope, detail = "project", "project config · trusted workspace"
		}
		return &permissionRulesPaneView{
			rules: m.currentPermissionRules(), scope: scope, scopeDetail: detail,
			addRule: func(rule permission.Rule) error {
				if saveToProject {
					if err := m.application.Projects.SavePermissionRule(m.workDir, rule); err != nil {
						return err
					}
				} else if err := m.application.UserSettings.SavePermissionRule(rule); err != nil {
					return err
				}
				if m.service != nil {
					return m.service.AddRule(rule)
				}
				return nil
			},
			deleteRule: func(rule permission.Rule) error {
				if saveToProject {
					if err := m.application.Projects.DeletePermissionRule(m.workDir, rule); err != nil {
						return err
					}
				} else if err := m.application.UserSettings.DeletePermissionRule(rule); err != nil {
					return err
				}
				if m.service != nil {
					m.service.RemoveRule(rule)
				}
				return nil
			},
			refresh: m.currentPermissionRules,
		}
	})
}

// --- Diff Review Pane (/diff) ---

const diffViewID = "diff"

type diffPaneView struct {
	tab           diffpane.Tab
	files         []diffpane.FileSummary
	selected      int
	scrollOffset  int
	expanded      bool
	commenting    bool
	commentDraft  string
	statusNote    string
	errorNote     string
	loadTab       func(diffpane.Tab) ([]diffpane.FileSummary, error)
	loadFullPatch func(path string) string
	onComment     func(path, comment string)
}

func (*diffPaneView) ID() string                             { return diffViewID }
func (*diffPaneView) PresentationMode() panePresentationMode { return paneBelowComposer }

func (m *bubbleModel) loadDiffTab(tab diffpane.Tab) ([]diffpane.FileSummary, error) {
	switch tab {
	case diffpane.TabPerTurn:
		if m.historyState == nil {
			return nil, nil
		}
		var out []diffpane.FileSummary
		for _, cell := range m.historyState.Cells() {
			if pc, ok := cell.(*tuihistory.PatchCell); ok && pc != nil {
				path := pc.Summary
				if len(pc.Paths) > 0 {
					path = pc.Paths[0]
				}
				out = append(out, diffpane.FileSummary{Status: "M", Path: path, Additions: pc.Additions, Deletions: pc.Deletions, Patch: pc.Diff})
			}
		}
		return out, nil
	case diffpane.TabCommits:
		entries, err := difflogic.LoadCommits(workspaceio.OSGitRunner{}, m.workDir, 8)
		if err != nil {
			return nil, err
		}
		out := make([]diffpane.FileSummary, 0, len(entries))
		for _, e := range entries {
			out = append(out, diffpane.FileSummary{Status: e.ShortHash, Path: e.Message, Patch: e.Stat})
		}
		return out, nil
	default:
		entries, err := difflogic.LoadWorkingTree(workspaceio.OSGitRunner{}, m.workDir, 6, 24)
		if err != nil {
			return nil, err
		}
		out := make([]diffpane.FileSummary, 0, len(entries))
		for _, e := range entries {
			out = append(out, diffpane.FileSummary{Status: "M", Path: e.Path, Additions: e.Additions, Deletions: e.Deletions, Patch: e.Patch})
		}
		return out, nil
	}
}

func (v *diffPaneView) Render(ctx paneRenderContext) string {
	return renderWideSettingsCard(ctx, panecommon.ToneColor(panecommon.ToneAssistant), diffpane.RenderRows(diffpane.Snapshot{
		Width: ctx.width, Height: ctx.height, ActiveTab: v.tab, Files: v.files,
		Selected: v.selected, ScrollOffset: v.scrollOffset, Commenting: v.commenting,
		CommentDraft: v.commentDraft, StatusNote: v.statusNote, ErrorNote: v.errorNote,
	}))
}

func (v *diffPaneView) switchTab(next diffpane.Tab) {
	v.tab, v.selected, v.scrollOffset, v.statusNote, v.errorNote = next, 0, 0, "", ""
	if v.loadTab == nil {
		return
	}
	files, err := v.loadTab(next)
	if err != nil {
		v.files, v.errorNote = nil, err.Error()
		return
	}
	v.files = files
}

func (v *diffPaneView) HandlePaneKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	if v.commenting {
		next, act := paneutil.ApplyDraftKey(v.commentDraft, message)
		switch act {
		case paneutil.DraftCancel:
			v.commenting, v.commentDraft = false, ""
		case paneutil.DraftSubmit:
			text := strings.TrimSpace(v.commentDraft)
			if text != "" && len(v.files) > 0 && v.onComment != nil {
				sel := min(max(0, v.selected), len(v.files)-1)
				v.onComment(v.files[sel].Path, text)
				v.statusNote = "Review comment inserted into composer for " + v.files[sel].Path
			}
			v.commenting, v.commentDraft = false, ""
			return closeResult(diffViewID)
		default:
			v.commentDraft = next
		}
		return paneKeyResult{handled: true}
	}
	switch message.String() {
	case "esc", "q":
		return closeResult(diffViewID)
	case "left", "h":
		v.switchTab((v.tab + 2) % 3)
	case "right", "l", "tab":
		v.switchTab((v.tab + 1) % 3)
	case "up", "k":
		v.selected = staticpane.ClampStep(v.selected, -1, len(v.files))
	case "down", "j":
		v.selected = staticpane.ClampStep(v.selected, 1, len(v.files))
	case "pgup":
		v.scrollOffset = max(0, v.scrollOffset-max(1, ctx.height/3))
	case "pgdown":
		v.scrollOffset += max(1, ctx.height/3)
	case "c":
		if len(v.files) > 0 {
			v.commenting, v.commentDraft = true, ""
		}
	case "enter":
		if len(v.files) > 0 && v.tab == diffpane.TabWorkingTree && v.loadFullPatch != nil {
			sel := min(max(0, v.selected), len(v.files)-1)
			v.expanded, v.scrollOffset = !v.expanded, 0
			if v.expanded {
				if full := v.loadFullPatch(v.files[sel].Path); full != "" {
					v.files[sel].Patch = full
				}
				v.statusNote = "Showing full diff for " + v.files[sel].Path + " (enter collapses)"
			} else {
				v.statusNote = ""
			}
		}
	}
	return paneKeyResult{handled: true}
}

func (m *bubbleModel) openDiffPane() {
	m.toggleBottomPane(diffViewID, func() bottomPaneView {
		pv := &diffPaneView{
			loadTab: m.loadDiffTab,
			loadFullPatch: func(path string) string {
				raw, err := (workspaceio.OSGitRunner{}).Run(m.workDir, "diff", "--no-color", "-U3", "--", path)
				if err != nil {
					return ""
				}
				return difflogic.ClipLines(raw, 160, "… (diff truncated at 160 lines)")
			},
			onComment: func(path, comment string) {
				if m.panes.bottom != nil && m.panes.bottom.prompt() != nil {
					m.panes.bottom.prompt().SetValue(fmt.Sprintf("Review feedback on %s: %s", path, comment))
				}
			},
		}
		pv.switchTab(diffpane.TabWorkingTree)
		return pv
	})
}

// --- Generated Files Review Pane (/artifact) ---

const artifactViewID = "artifact"

type artifactPaneView struct {
	entries      []artifactpane.Entry
	selected     int
	showPreview  bool
	scrollOffset int
	statusNote   string
	errorNote    string
	openEntry    func(relPath string) error
}

func (*artifactPaneView) ID() string                             { return artifactViewID }
func (*artifactPaneView) PresentationMode() panePresentationMode { return paneBelowComposer }

func (v *artifactPaneView) Render(ctx paneRenderContext) string {
	return renderWideSettingsCard(ctx, panecommon.ToneColor(panecommon.ToneAssistant), artifactpane.RenderRows(artifactpane.Snapshot{
		Width: ctx.width, Height: ctx.height, Entries: v.entries, Selected: v.selected,
		ShowPreview: v.showPreview, ScrollOffset: v.scrollOffset, StatusNote: v.statusNote, ErrorNote: v.errorNote,
	}))
}

func (v *artifactPaneView) HandlePaneKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	switch message.String() {
	case "esc", "q":
		return closeResult(artifactViewID)
	case "up", "k":
		v.selected = staticpane.ClampStep(v.selected, -1, len(v.entries))
	case "down", "j":
		v.selected = staticpane.ClampStep(v.selected, 1, len(v.entries))
	case "p":
		if len(v.entries) > 0 {
			v.showPreview, v.scrollOffset = !v.showPreview, 0
		}
	case "enter":
		if len(v.entries) > 0 && v.openEntry != nil {
			entry := v.entries[min(max(0, v.selected), len(v.entries)-1)]
			if err := v.openEntry(entry.RelPath); err != nil {
				v.errorNote, v.statusNote = err.Error(), ""
			} else {
				v.errorNote, v.statusNote = "", "Opened "+entry.Name
			}
		}
	case "pgup":
		v.scrollOffset = max(0, v.scrollOffset-max(1, ctx.height/3))
	case "pgdown":
		v.scrollOffset += max(1, ctx.height/3)
	}
	return paneKeyResult{handled: true}
}

func (m *bubbleModel) openArtifactPane() {
	m.toggleBottomPane(artifactViewID, func() bottomPaneView {
		found := workspaceio.DiscoverArtifacts(m.workDir, time.Now())
		entries := make([]artifactpane.Entry, 0, len(found))
		for _, f := range found {
			entries = append(entries, artifactpane.Entry{
				Name: f.Name, RelPath: f.RelPath, KindLabel: f.KindLabel,
				SizeLabel: f.SizeLabel, UpdatedAgo: f.UpdatedAgo, PreviewLine: f.PreviewLine,
			})
		}
		return &artifactPaneView{
			entries:     entries,
			showPreview: len(entries) > 0,
			openEntry:   func(relPath string) error { return workspaceio.OpenArtifactFile(m.workDir, relPath) },
		}
	})
}

// --- Goal & Plan Review Pane (/goal review) ---

const goalPlanViewID = "goal-plan"

type goalPlanPaneView struct {
	goal         string
	planMode     bool
	todoRevision uint64
	tasks        []goalplanpane.TaskLine
	changes      []goalplanpane.ChangeLine
	actionIndex  int
	scrollOffset int
	onAction     func(idx int) tea.Cmd
}

func (*goalPlanPaneView) ID() string                             { return goalPlanViewID }
func (*goalPlanPaneView) PresentationMode() panePresentationMode { return paneBelowComposer }

func (v *goalPlanPaneView) Render(ctx paneRenderContext) string {
	return renderWideSettingsCard(ctx, panecommon.ToneColor(panecommon.ToneAssistant), goalplanpane.RenderRows(goalplanpane.Snapshot{
		Width: ctx.width, Height: ctx.height, Goal: v.goal, PlanMode: v.planMode,
		TodoRevision: v.todoRevision, Tasks: v.tasks, Changes: v.changes,
		ActionIndex: v.actionIndex, ScrollOffset: v.scrollOffset,
	}))
}

func (v *goalPlanPaneView) HandlePaneKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	switch message.String() {
	case "esc", "q":
		return closeResult(goalPlanViewID)
	case "up", "k":
		v.actionIndex = staticpane.ClampStep(v.actionIndex, -1, len(goalplanpane.Actions))
	case "down", "j":
		v.actionIndex = staticpane.ClampStep(v.actionIndex, 1, len(goalplanpane.Actions))
	case "pgup":
		v.scrollOffset = max(0, v.scrollOffset-max(1, ctx.height/3))
	case "pgdown":
		v.scrollOffset += max(1, ctx.height/3)
	case "enter":
		var cmd tea.Cmd
		if v.onAction != nil {
			cmd = v.onAction(v.actionIndex)
		}
		return paneKeyResult{handled: true, cmd: cmd, action: paneAction{kind: paneActionClose, paneID: goalPlanViewID}}
	}
	return paneKeyResult{handled: true}
}

func (m *bubbleModel) openGoalPlanPane() {
	m.toggleBottomPane(goalPlanViewID, func() bottomPaneView {
		tasks := make([]goalplanpane.TaskLine, 0, len(m.todo))
		for _, item := range m.todo {
			tasks = append(tasks, goalplanpane.TaskLine{Done: string(item.Status) == "completed", Text: item.Text, Status: string(item.Status)})
		}
		var changes []goalplanpane.ChangeLine
		if raw, err := (workspaceio.OSGitRunner{}).Run(m.workDir, "diff", "--numstat", "--no-color"); err == nil {
			for _, f := range workspaceio.ParseGitNumstat(raw) {
				if len(changes) >= 4 {
					break
				}
				changes = append(changes, goalplanpane.ChangeLine{Verb: "edit", Target: f.Path, Additions: f.Additions, Deletions: f.Deletions})
			}
		}
		return &goalPlanPaneView{
			goal: m.activeGoal, planMode: m.planMode, todoRevision: m.todoRevision, tasks: tasks, changes: changes,
			onAction: func(idx int) tea.Cmd {
				switch idx {
				case 0:
					m.setPlanEnabled(false)
					if strings.TrimSpace(m.activeGoal) != "" && !m.busy {
						return m.startTurn(m.activeGoal)
					}
				case 1:
					m.setPlanEnabled(true)
					m.appendMuted("plan approved · staying in read-only plan mode")
				case 2:
					if m.panes.bottom != nil && m.panes.bottom.prompt() != nil {
						m.panes.bottom.prompt().SetValue("Revise plan: ")
					}
				}
				return nil
			},
		}
	})
}
