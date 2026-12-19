package runtime

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/phongsathornpt/protonman/internal/adapter/in/tui/runtime/paneutil"
	"github.com/phongsathornpt/protonman/internal/adapter/in/tui/runtime/reasoningpolicy"
	"github.com/phongsathornpt/protonman/internal/adapter/in/tui/state/agentui"
	tuihistory "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/history"
	artifactpane "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/pane/artifact"
	panecommon "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/pane/common"
	contextpane "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/pane/context"
	diffpane "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/pane/diff"
	goalplanpane "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/pane/goalplan"
	mcppane "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/pane/mcp"
	permissionpane "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/pane/permission"
	tuistyle "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/textview"
	"github.com/phongsathornpt/protonman/internal/adapter/out/model"
	"github.com/phongsathornpt/protonman/internal/app"
	"github.com/phongsathornpt/protonman/internal/core/permission"
	"github.com/phongsathornpt/protonman/internal/core/tool"
	"github.com/phongsathornpt/protonman/internal/platform/appdirs"
)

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
		shortcutRow(keys.Submit),
		shortcutRow(keys.Newline),
		shortcutRow(keys.ToggleModel),
		shortcutRow(keys.Transcript),
		shortcutRow(keys.ToggleTodo),
		shortcutRow(keys.ToggleSkills),
		shortcutRow(keys.CyclePermission),
		shortcutRow(keys.Quit),
	}
	count := len(rows)
	if ctx.height >= 26 {
		rows = []string{
			tuistyle.FocusStyle.Render(textview.PadRight("/", 12)) + mutedStyle.Render(" Open slash commands"),
			tuistyle.FocusStyle.Render(textview.PadRight("?", 12)) + mutedStyle.Render(" Keyboard shortcuts"),
			shortcutRow(keys.Submit),
			shortcutRow(keys.Newline),
			tuistyle.FocusStyle.Render(textview.PadRight("!", 12)) + mutedStyle.Render(" Workspace shell command"),
			tuistyle.FocusStyle.Render(textview.PadRight("@", 12)) + mutedStyle.Render(" Mention workspace files"),
			tuistyle.FocusStyle.Render(textview.PadRight("tab", 12)) + mutedStyle.Render(" Complete"),
			shortcutRow(keys.CyclePermission),
			shortcutRow(keys.ToggleModel),
			shortcutRow(keys.ToggleSkills),
			shortcutRow(keys.ToggleTodo),
			shortcutRow(keys.Transcript),
			tuistyle.FocusStyle.Render(textview.PadRight("esc", 12)) + mutedStyle.Render(" Go back / close"),
			shortcutRow(keys.Quit),
			tuistyle.FocusStyle.Render(textview.PadRight("pgup/pgdn", 12)) + mutedStyle.Render(" Scroll"),
		}
		count = len(rows)
	}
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
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: shortcutsViewID}}
	}
	return paneKeyResult{handled: true}
}

func (m *bubbleModel) openShortcutsPane() {
	if m.panes.bottom.has(shortcutsViewID) {
		m.panes.bottom.remove(shortcutsViewID)
		m.requestRelayout()
		return
	}
	m.panes.bottom.push(&shortcutsPaneView{})
	m.requestRelayout()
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
	choices := []struct {
		label string
		desc  string
	}{
		{"Auto", "use provider/model recommendation"},
		{"On", "force low concurrency for this model"},
		{"Off", "disable low concurrency"},
	}
	rows := make([]string, 0, len(choices)+1)
	for i, choice := range choices {
		marker := "  "
		style := mutedStyle
		if i == v.index {
			marker = tuistyle.SelectionStyle.Render(glyphPrompt)
			style = tuistyle.SelectionStyle
		}
		rows = append(rows, marker+style.Render(textview.PadRight(choice.label, 6))+" "+mutedStyle.Render(choice.desc))
	}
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
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: lowConcurrencyViewID}}
	case key.Matches(message, paneutil.Keys.Up):
		if v.index > 0 {
			v.index--
		}
		return paneKeyResult{handled: true}
	case key.Matches(message, paneutil.Keys.Down):
		if v.index < 2 {
			v.index++
		}
		return paneKeyResult{handled: true}
	case key.Matches(message, paneutil.Keys.Confirm):
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionSetLowConcurrency, lowConcurrency: model.LowConcurrencySetting(v.index)}}
	default:
		return paneKeyResult{handled: true}
	}
}

func (m *bubbleModel) openLowConcurrencyPane() {
	if m.panes.bottom.has(lowConcurrencyViewID) {
		m.panes.bottom.remove(lowConcurrencyViewID)
		m.requestRelayout()
		return
	}
	m.panes.bottom.push(&lowConcurrencyPaneView{index: int(m.lowConcurrencyMode), effective: m.lowConcurrencyEffective(), modelID: m.activeModel})
	m.requestRelayout()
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
	choices := []struct{ label, desc string }{
		{"Ask", "prompt before guarded calls"},
		{"Plan", "temporary read-only guard · research and plan only"},
		{"Always Approve", "skip interactive prompts; fail-closed policy still applies"},
	}
	rows := make([]string, 0, len(choices)+2)
	for i, choice := range choices {
		marker := "  "
		style := mutedStyle
		if i == v.index {
			marker = tuistyle.SelectionStyle.Render(glyphPrompt)
			style = tuistyle.SelectionStyle
		}
		label := textview.PadRight(choice.label, 16)
		rows = append(rows, marker+style.Render(label)+" "+mutedStyle.Render(choice.desc))
	}
	if layoutModeForHeight(ctx.height) == layoutNormal {
		rows = append(rows, "", mutedStyle.Render("Static rule precedence is deny › ask › allow. Plan mode blocks mutating tools with a read-only CallGuard."))
	}
	help := paneKeyboardHelp(ctx.width-4, "↑/↓", "Navigate", "enter", "Select", "r", "Rules", "esc/q", "Go Back")
	return renderModalRows(ctx, panecommon.ToneColor(panecommon.ToneAssistant), paneSection("Permission Mode", rows, help, "shift+tab cycles", ctx.width))
}

func (v *permissionModePaneView) HandlePaneKey(_ paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	switch {
	case key.Matches(message, paneutil.Keys.Close):
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: permissionModeViewID}}
	case message.String() == "r":
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionOpenPermissionRules}}
	case key.Matches(message, paneutil.Keys.Up):
		if v.index > 0 {
			v.index--
		}
		return paneKeyResult{handled: true}
	case key.Matches(message, paneutil.Keys.Down):
		if v.index < 2 {
			v.index++
		}
		return paneKeyResult{handled: true}
	case key.Matches(message, paneutil.Keys.Confirm):
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionSetPermissionMode, permissionMode: permissionModeChoice(v.index)}}
	default:
		return paneKeyResult{handled: true}
	}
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
	if m.panes.bottom.has(permissionModeViewID) {
		m.panes.bottom.remove(permissionModeViewID)
		m.requestRelayout()
		return
	}
	m.panes.bottom.push(&permissionModePaneView{index: int(currentPermissionModeChoice(m))})
	m.requestRelayout()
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
	mode := strings.TrimSpace(m.service.Mode().String())
	if mode == "always-approve" {
		return "auto"
	}
	if mode == "deny" {
		return "deny"
	}
	return "ask"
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
	items := skillListItems(ctx.skillItems)
	v.picker = paneutil.NewMinimalList(items, skillSetupDelegate{}, skillsListWidth(ctx), skillsListHeight(ctx))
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

func skillsListWidth(ctx paneRenderContext) int {
	return panecommon.PaneContentWidth(ctx.width)
}

func skillsListHeight(ctx paneRenderContext) int {
	return max(4, min(8, ctx.height-6))
}

func (v *skillsPaneView) syncTitle(ctx paneRenderContext) {
	if !v.initialized {
		return
	}
	active := 0
	for _, skill := range ctx.skillItems {
		if skill.active {
			active++
		}
	}
	count := len(v.picker.Items())
	v.picker.Title = fmt.Sprintf("Skills · %d/%d active", active, count)
}

func (v *skillsPaneView) resize(ctx paneRenderContext) {
	if v == nil {
		return
	}
	v.ensurePicker(ctx)
	if !v.initialized {
		return
	}
	v.picker.SetSize(skillsListWidth(ctx), skillsListHeight(ctx))
	v.syncTitle(ctx)
}

func (v *skillsPaneView) Render(ctx paneRenderContext) string {
	if !v.initialized {
		return ""
	}
	active := 0
	for _, skill := range ctx.skillItems {
		if skill.active {
			active++
		}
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
	status := fmt.Sprintf("%d/%d active", active, len(ctx.skillItems))
	if len(items) > end-start {
		status = fmt.Sprintf("%d-%d of %d · %s", start+1, end, len(items), status)
	}
	if selected, ok := v.picker.SelectedItem().(skillListItem); ok {
		status = selected.name + " · " + status
	}
	rows := paneSection("Skills", listRows, help, status, ctx.width)
	return renderModalRows(ctx, panecommon.ToneColor(panecommon.ToneAssistant), rows)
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
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: skillsViewID}}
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
		index := int(message.Text[0] - '1')
		if index < len(v.picker.Items()) {
			v.picker.Select(index)
			v.syncTitle(ctx)
		}
		return paneKeyResult{handled: true}
	case key.Matches(message, paneutil.Keys.Escape):
		if !v.picker.SettingFilter() && !v.picker.IsFiltered() {
			return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: skillsViewID}}
		}
	case message.Text == "q":
		if !v.picker.SettingFilter() {
			return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: skillsViewID}}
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

type sessionResumeDelegate struct{}

func (sessionResumeDelegate) Height() int                                  { return 1 }
func (sessionResumeDelegate) Spacing() int                                 { return 0 }
func (sessionResumeDelegate) Update(tea.Msg, *list.Model) tea.Cmd          { return nil }
func (sessionResumeDelegate) Render(io.Writer, list.Model, int, list.Item) {}

type sessionListItem struct {
	summary   app.SessionSummary
	isCurrent bool
}

func sessionListItemPrimary(item sessionListItem) string {
	if title := strings.TrimSpace(item.summary.Title); title != "" {
		return title
	}
	if preview := strings.TrimSpace(item.summary.Preview); preview != "" {
		return preview
	}
	return "Untitled session"
}

func relativeSessionTimeLabel(updated, now time.Time) string {
	if updated.IsZero() {
		return ""
	}
	if now.IsZero() {
		now = time.Now()
	}
	ago := now.Sub(updated)
	if ago < 0 {
		ago = 0
	}
	switch {
	case ago < time.Minute:
		return "Just now"
	case ago < time.Hour:
		return fmt.Sprintf("%dm ago", max(1, int(ago.Minutes())))
	case ago < 24*time.Hour:
		return fmt.Sprintf("%dh ago", max(1, int(ago.Hours())))
	case ago < 7*24*time.Hour:
		return fmt.Sprintf("%dd ago", max(1, int(ago.Hours()/24)))
	default:
		return updated.Local().Format("Jan 2")
	}
}

func sessionListMeta(item sessionListItem, now time.Time) string {
	summary := item.summary
	workspace := strings.TrimSpace(summary.WorkspaceName)
	if workspace == "" {
		workspace = strings.TrimSpace(summary.WorkspaceKey)
	}
	if workspace == "" {
		workspace = "No workspace"
	}
	parts := []string{workspace}
	if label := relativeSessionTimeLabel(summary.UpdatedAt, now); label != "" {
		parts = append(parts, label)
	}
	profile := strings.TrimSpace(summary.AgentProfile)
	if profile == "" {
		profile = "universal"
	}
	parts = append(parts, profile)
	return strings.Join(parts, " · ")
}

func (s sessionListItem) FilterValue() string {
	return sessionListItemPrimary(s) + " " + s.summary.WorkspaceName + " " + s.summary.WorkspaceKey + " " + s.summary.AgentProfile + " " + s.summary.Preview
}

func (s sessionListItem) Title() string {
	return sessionListItemPrimary(s)
}

func (s sessionListItem) Description() string {
	return strings.TrimSpace(s.summary.Preview)
}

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

const maxSessionResumeRows = 7

func sessionResumeListWidth(ctx paneRenderContext) int {
	return panecommon.PaneContentWidth(ctx.width)
}

func sessionResumeListHeight(ctx paneRenderContext) int {
	return max(4, min(maxSessionResumeRows, ctx.height-6))
}

func (v *sessionResumePaneView) resize(ctx paneRenderContext) {
	if v == nil || !v.initialized || len(v.items) == 0 {
		return
	}
	v.picker.SetSize(sessionResumeListWidth(ctx), sessionResumeListHeight(ctx))
}

func (v *sessionResumePaneView) Render(ctx paneRenderContext) string {
	if v.err != "" {
		contentWidth := panecommon.PaneContentWidth(ctx.width)
		message := truncateWithEllipsis("Could not load sessions: "+v.err, max(10, contentWidth))
		rows := []string{warningStyle.Render(message)}
		help := paneKeyboardHelp(ctx.width-4, "r", "Retry", "esc/q", "Go Back")
		return renderModalRows(ctx, panecommon.ToneColor(panecommon.ToneAssistant), paneSection("Sessions", rows, help, "error", ctx.width))
	}
	if !v.initialized || len(v.items) == 0 {
		rows := []string{mutedStyle.Render("No sessions found.")}
		help := paneKeyboardHelp(ctx.width-4, "esc/q", "Go Back")
		return renderModalRows(ctx, panecommon.ToneColor(panecommon.ToneAssistant), paneSection("Sessions", rows, help, "0 sessions", ctx.width))
	}
	help := paneKeyboardHelp(ctx.width-4, "↑/↓", "Navigate", "enter", "Resume", "/", "Filter", "esc/q", "Close")

	items := v.picker.VisibleItems()
	start, end := paneWindow(len(items), v.picker.Index(), maxSessionResumeRows, layoutModeForHeight(ctx.height))
	listRows := make([]string, 0, end-start+1)
	if v.picker.SettingFilter() || v.picker.IsFiltered() {
		listRows = append(listRows, mutedStyle.Render("Search: ")+userStyle.Render(v.picker.FilterValue()))
	}
	contentWidth := panecommon.PaneContentWidth(ctx.width)
	now := time.Now()
	for index := start; index < end; index++ {
		item, ok := items[index].(sessionListItem)
		if !ok {
			continue
		}
		prefix := "  "
		style := bodyStyle
		if index == v.picker.Index() {
			prefix = tuistyle.SelectionStyle.Render(glyphPrompt)
			style = tuistyle.SelectionStyle
		}
		currentTag := ""
		currentTagPlain := ""
		if item.isCurrent {
			currentTagPlain = " [current]"
			currentTag = " " + successStyle.Render("[current]")
		}
		prefixWidth := max(2, textview.Width(glyphPrompt))
		meta := sessionListMeta(item, now)
		metaBudget := max(10, contentWidth/2)
		meta = truncateWithEllipsis(meta, metaBudget)
		metaWidth := textview.Width(meta)
		currentTagWidth := textview.Width(currentTagPlain)
		titleBudget := contentWidth - prefixWidth - currentTagWidth - metaWidth - 1
		if titleBudget < 8 {
			titleBudget = max(4, contentWidth-currentTagWidth-prefixWidth)
			meta = ""
			metaWidth = 0
		}
		primary := truncateWithEllipsis(sessionListItemPrimary(item), titleBudget)
		primaryWidth := textview.Width(primary)
		gap := max(1, contentWidth-prefixWidth-primaryWidth-currentTagWidth-metaWidth)
		var line strings.Builder
		line.WriteString(prefix)
		line.WriteString(style.Render(primary))
		line.WriteString(currentTag)
		line.WriteString(strings.Repeat(" ", gap))
		if meta != "" {
			line.WriteString(mutedStyle.Render(meta))
		}
		listRows = append(listRows, line.String())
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
			detail = sessionListItemPrimary(selected)
		}
		shortID := truncateWithEllipsis(selected.summary.ID, 32)
		status = shortID + " · " + truncateWithEllipsis(detail, 36)
	}
	rows := paneSection("Sessions", listRows, help, status, ctx.width)
	return renderModalRows(ctx, panecommon.ToneColor(panecommon.ToneAssistant), rows)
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
			return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: sessionResumeViewID}}
		}
		if message.Text == "r" {
			return paneKeyResult{handled: true, action: paneAction{kind: paneActionReloadSessions}}
		}
		return paneKeyResult{handled: true}
	}
	if !v.initialized || len(v.items) == 0 {
		if key.Matches(message, paneutil.Keys.Close, paneutil.Keys.Escape) {
			return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: sessionResumeViewID}}
		}
		return paneKeyResult{handled: true}
	}
	switch {
	case key.Matches(message, paneutil.Keys.Close):
		if !v.picker.SettingFilter() && !v.picker.IsFiltered() {
			return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: sessionResumeViewID}}
		}
	case key.Matches(message, paneutil.Keys.Confirm):
		if !v.picker.SettingFilter() {
			if selected, ok := v.selectedItem(); ok {
				return paneKeyResult{handled: true, action: paneAction{kind: paneActionResumeSession, sessionID: selected.summary.ID}}
			}
			return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: sessionResumeViewID}}
		}
	case key.Matches(message, paneutil.Keys.Escape):
		if !v.picker.SettingFilter() && !v.picker.IsFiltered() {
			return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: sessionResumeViewID}}
		}
	case message.Text == "q":
		if !v.picker.SettingFilter() {
			return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: sessionResumeViewID}}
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
	sort.SliceStable(summaries, func(i, j int) bool {
		if summaries[i].UpdatedAt.Equal(summaries[j].UpdatedAt) {
			return summaries[i].ID > summaries[j].ID
		}
		return summaries[i].UpdatedAt.After(summaries[j].UpdatedAt)
	})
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
	if m.panes.bottom.has(sessionResumeViewID) {
		m.panes.bottom.remove(sessionResumeViewID)
		m.requestRelayout()
		return
	}
	m.panes.bottom.push(m.loadSessionResumePane())
	m.requestRelayout()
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
	reloaded := m.loadSessionResumePane()
	*view = *reloaded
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
		resolved := model.ResolveRemoteMetadata(m.activeProvider, rm)
		if resolved.Profile.ContextWindow > 0 {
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
			if cell == nil {
				return
			}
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
	snap.SystemItems = m.discoverSystemContextItems()
	return snap
}

func (m *bubbleModel) discoverSystemContextItems() []string {
	var items []string
	if wd := strings.TrimSpace(m.workDir); wd != "" {
		if info, err := os.Stat(filepath.Join(wd, "AGENTS.md")); err == nil && !info.IsDir() {
			items = append(items, "AGENTS.md")
		}
		if info, err := os.Stat(appdirs.ProjectConfig(wd)); err == nil && !info.IsDir() {
			cfgLabel := filepath.Join(appdirs.RootDirName, appdirs.ConfigFileName)
			if m.projectTrusted {
				items = append(items, cfgLabel)
			} else {
				items = append(items, cfgLabel+" (untrusted)")
			}
		}
	}
	if dirs, err := appdirs.Resolve(""); err == nil && strings.TrimSpace(dirs.Root) != "" {
		notes := filepath.Join(dirs.Root, "memory", "workspace-notes.md")
		if info, err := os.Stat(notes); err == nil && !info.IsDir() {
			items = append(items, filepath.Join(appdirs.UserMemoryDisplay(), "workspace-notes.md"))
		}
	}
	if m.skills != nil {
		if active := len(m.skills.ActiveSkills()); active > 0 {
			items = append(items, fmt.Sprintf("%s/ (%d active)", appdirs.UserSkillsDisplay(), active))
		}
	}
	if goal := strings.TrimSpace(m.activeGoal); goal != "" {
		items = append(items, "Active goal: "+truncateWithEllipsis(goal, 64))
	}
	if len(items) == 0 {
		items = append(items, "No optional workspace context files detected")
	}
	return items
}

func (v *contextPaneView) Render(ctx paneRenderContext) string {
	return renderModalRows(ctx, panecommon.ToneColor(panecommon.ToneAssistant), contextpane.RenderRows(v.snapshot, ctx.width, ctx.height, v.scrollOffset))
}

func (v *contextPaneView) HandlePaneKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	switch {
	case key.Matches(message, paneutil.Keys.Close, paneutil.Keys.Confirm) || message.String() == "q":
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: contextViewID}}
	case message.String() == "up" || message.String() == "k":
		v.scrollOffset = max(0, v.scrollOffset-1)
		return paneKeyResult{handled: true}
	case message.String() == "down" || message.String() == "j":
		v.scrollOffset++
		return paneKeyResult{handled: true}
	case message.String() == "pgup":
		v.scrollOffset = max(0, v.scrollOffset-max(1, ctx.height/3))
		return paneKeyResult{handled: true}
	case message.String() == "pgdown":
		v.scrollOffset += max(1, ctx.height/3)
		return paneKeyResult{handled: true}
	case message.String() == "home":
		v.scrollOffset = 0
		return paneKeyResult{handled: true}
	}
	return paneKeyResult{handled: true}
}

func (m *bubbleModel) openContextPane() {
	if m.panes.bottom.has(contextViewID) {
		m.panes.bottom.remove(contextViewID)
		m.requestRelayout()
		return
	}
	m.panes.bottom.push(&contextPaneView{snapshot: m.buildContextUsageSnapshot()})
	m.requestRelayout()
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
	byServer := make(map[string][]mcppane.ToolEntry)
	if m.registry != nil {
		for _, def := range m.registry.Definitions() {
			if def.Kind != tool.KindMCP {
				continue
			}
			server, toolName := splitMCPToolName(def.Name)
			safety := "potentially mutating"
			switch def.Mutability {
			case tool.MutabilityReadOnly:
				safety = "read-only"
			case tool.MutabilityMutating:
				safety = "mutating"
			}
			byServer[server] = append(byServer[server], mcppane.ToolEntry{
				Name:        toolName,
				Description: def.Description,
				Safety:      safety,
			})
		}
	}
	savedByName := make(map[string]app.MCPIntegration)
	if m.application.MCPIntegrations.Available() {
		if saved, err := m.application.MCPIntegrations.Load(context.Background()); err == nil {
			if len(saved) > 0 {
				snap.Source = appdirs.UserConfigDisplay()
			}
			for _, item := range saved {
				savedByName[item.Name] = item
			}
		}
	}
	nameSet := make(map[string]struct{}, len(byServer)+len(savedByName))
	for name := range byServer {
		nameSet[name] = struct{}{}
	}
	for name := range savedByName {
		nameSet[name] = struct{}{}
	}
	names := make([]string, 0, len(nameSet))
	for name := range nameSet {
		names = append(names, name)
	}
	sort.Strings(names)
	snap.Servers = make([]mcppane.Server, 0, len(names))
	for _, name := range names {
		tools := byServer[name]
		sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
		status := "enabled"
		cmdLine := ""
		_, isSaved := savedByName[name]
		if item, ok := savedByName[name]; ok {
			cmdLine = strings.TrimSpace(item.Command + " " + strings.Join(item.Args, " "))
		}
		if len(tools) == 0 && isSaved {
			status = "saved"
		}
		snap.Servers = append(snap.Servers, mcppane.Server{
			Name:    name,
			Status:  status,
			Command: cmdLine,
			Saved:   isSaved,
			Tools:   tools,
		})
	}
	return snap
}

func splitMCPToolName(full string) (server, toolName string) {
	trimmed := strings.TrimPrefix(full, "mcp.")
	if server, rest, ok := strings.Cut(trimmed, "."); ok && server != "" && rest != "" {
		return server, rest
	}
	return "mcp", full
}

func (v *mcpPaneView) Render(ctx paneRenderContext) string {
	snap := v.snapshot
	snap.Adding = v.adding
	snap.AddDraft = v.addDraft
	snap.StatusNote = v.statusNote
	snap.ErrorNote = v.errorNote
	return renderWideSettingsCard(ctx, panecommon.ToneColor(panecommon.ToneAssistant), mcppane.RenderRows(snap, ctx.width, ctx.height, v.selected, v.scrollOffset, v.expanded))
}

func (v *mcpPaneView) HandlePaneKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	if v.adding {
		switch message.Code {
		case tea.KeyEscape:
			v.adding = false
			v.addDraft = ""
			v.errorNote = ""
			return paneKeyResult{handled: true}
		case tea.KeyEnter:
			fields := strings.Fields(strings.TrimSpace(v.addDraft))
			if len(fields) < 2 {
				v.errorNote = "enter <name> <command> [args...]"
				return paneKeyResult{handled: true}
			}
			if v.addServer != nil {
				if err := v.addServer(fields[0], fields[1], fields[2:]); err != nil {
					v.errorNote = err.Error()
					return paneKeyResult{handled: true}
				}
			}
			if v.refresh != nil {
				v.snapshot = v.refresh()
			}
			v.adding = false
			v.addDraft = ""
			v.errorNote = ""
			v.statusNote = "Saved MCP server " + fields[0] + " · restart session to connect"
			return paneKeyResult{handled: true}
		case tea.KeyBackspace:
			if r := []rune(v.addDraft); len(r) > 0 {
				v.addDraft = string(r[:len(r)-1])
			}
			return paneKeyResult{handled: true}
		default:
			if message.Text != "" {
				v.addDraft += message.Text
			} else if message.Code == tea.KeySpace {
				v.addDraft += " "
			}
			return paneKeyResult{handled: true}
		}
	}
	switch message.String() {
	case "esc", "q":
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: mcpViewID}}
	case "up", "k":
		if v.selected > 0 {
			v.selected--
		}
		return paneKeyResult{handled: true}
	case "down", "j":
		if v.selected < len(v.snapshot.Servers)-1 {
			v.selected++
		}
		return paneKeyResult{handled: true}
	case "pgup":
		v.scrollOffset = max(0, v.scrollOffset-max(1, ctx.height/3))
		return paneKeyResult{handled: true}
	case "pgdown":
		v.scrollOffset += max(1, ctx.height/3)
		return paneKeyResult{handled: true}
	case "home":
		v.scrollOffset = 0
		return paneKeyResult{handled: true}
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
		return paneKeyResult{handled: true}
	case "a":
		if v.addServer != nil {
			v.adding = true
			v.addDraft = ""
			v.errorNote = ""
			v.statusNote = ""
		}
		return paneKeyResult{handled: true}
	case "d":
		if len(v.snapshot.Servers) == 0 || v.deleteServer == nil {
			return paneKeyResult{handled: true}
		}
		sel := min(max(0, v.selected), len(v.snapshot.Servers)-1)
		target := v.snapshot.Servers[sel]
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
		if v.selected >= len(v.snapshot.Servers) && len(v.snapshot.Servers) > 0 {
			v.selected = len(v.snapshot.Servers) - 1
		} else if len(v.snapshot.Servers) == 0 {
			v.selected = 0
			v.expanded = ""
		}
		v.errorNote = ""
		v.statusNote = "Removed MCP server " + target.Name
		return paneKeyResult{handled: true}
	case "r":
		if v.refresh != nil {
			v.snapshot = v.refresh()
			if len(v.snapshot.Servers) == 0 {
				v.selected = 0
				v.expanded = ""
				v.scrollOffset = 0
			} else if v.selected >= len(v.snapshot.Servers) {
				v.selected = len(v.snapshot.Servers) - 1
			}
		}
		return paneKeyResult{handled: true}
	}
	return paneKeyResult{handled: true}
}

func (m *bubbleModel) openMCPPane() {
	if m.panes.bottom.has(mcpViewID) {
		m.panes.bottom.remove(mcpViewID)
		m.requestRelayout()
		return
	}
	var addFn func(name, command string, args []string) error
	var delFn func(name string) error
	if m.application.MCPIntegrations.Available() {
		addFn = func(name, command string, args []string) error {
			existing, err := m.application.MCPIntegrations.Load(context.Background())
			if err != nil {
				return err
			}
			next := make([]app.MCPIntegration, 0, len(existing)+1)
			for _, item := range existing {
				if item.Name != name {
					next = append(next, item)
				}
			}
			next = append(next, app.MCPIntegration{Name: name, Command: command, Args: args})
			return m.application.MCPIntegrations.Save(context.Background(), next)
		}
		delFn = func(name string) error {
			existing, err := m.application.MCPIntegrations.Load(context.Background())
			if err != nil {
				return err
			}
			next := make([]app.MCPIntegration, 0, len(existing))
			for _, item := range existing {
				if item.Name != name {
					next = append(next, item)
				}
			}
			return m.application.MCPIntegrations.Save(context.Background(), next)
		}
	}
	m.panes.bottom.push(&mcpPaneView{
		snapshot:     m.buildMCPSnapshot(),
		addServer:    addFn,
		deleteServer: delFn,
		refresh:      m.buildMCPSnapshot,
	})
	m.requestRelayout()
}

// --- Permission Rules Editor Pane (/permission rules) ---

const permissionRulesViewID = "permission-rules"

var permissionRuleTabs = []permission.Action{permission.ActionAllow, permission.ActionAsk, permission.ActionDeny}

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

func parseRuleDraft(action permission.Action, draft string) (permission.Rule, error) {
	fields := strings.Fields(strings.TrimSpace(draft))
	if len(fields) == 0 {
		return permission.Rule{}, fmt.Errorf("enter <tool> <pattern>, e.g. bash go test ./...")
	}
	toolKind := permission.ToolKind(strings.ToLower(fields[0]))
	if !permission.ValidToolKind(toolKind) {
		return permission.Rule{}, fmt.Errorf("unknown tool kind %q (use read, edit, bash, grep, git, web, mcp, or *)", fields[0])
	}
	pattern := "*"
	if len(fields) > 1 {
		pattern = strings.TrimSpace(strings.Join(fields[1:], " "))
	}
	mode := permission.PatternModeGlob
	if strings.HasPrefix(strings.ToLower(pattern), "domain:") {
		mode = permission.PatternModeDomain
		pattern = strings.TrimSpace(pattern[len("domain:"):])
	}
	return permission.Rule{
		Action:      action,
		Tool:        toolKind,
		Pattern:     pattern,
		PatternMode: mode,
	}, nil
}

func (v *permissionRulesPaneView) Render(ctx paneRenderContext) string {
	return renderWideSettingsCard(ctx, panecommon.ToneColor(panecommon.ToneAssistant), permissionpane.RenderRulesRows(permissionpane.RulesSnapshot{
		Width:        ctx.width,
		Height:       ctx.height,
		Scope:        v.scope,
		ScopeDetail:  v.scopeDetail,
		ActiveTab:    permissionRuleTabs[v.tabIndex],
		Rules:        v.rules,
		Selected:     v.selected,
		ScrollOffset: v.scrollOffset,
		Adding:       v.adding,
		Editing:      v.editingRule != nil,
		AddDraft:     v.addDraft,
		StatusNote:   v.statusNote,
		ErrorNote:    v.errorNote,
	}))
}

func (v *permissionRulesPaneView) HandlePaneKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	activeAction := permissionRuleTabs[v.tabIndex]
	if v.adding {
		switch message.Code {
		case tea.KeyEscape:
			v.adding = false
			v.editingRule = nil
			v.addDraft = ""
			v.errorNote = ""
			return paneKeyResult{handled: true}
		case tea.KeyEnter:
			rule, err := parseRuleDraft(activeAction, v.addDraft)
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
			v.adding = false
			v.editingRule = nil
			v.addDraft = ""
			v.errorNote = ""
			v.statusNote = fmt.Sprintf("%s %s %s %s", verb, rule.Action.String(), rule.Tool, rule.Pattern)
			return paneKeyResult{handled: true}
		case tea.KeyBackspace:
			if r := []rune(v.addDraft); len(r) > 0 {
				v.addDraft = string(r[:len(r)-1])
			}
			return paneKeyResult{handled: true}
		default:
			if message.Text != "" {
				v.addDraft += message.Text
			} else if message.Code == tea.KeySpace {
				v.addDraft += " "
			}
			return paneKeyResult{handled: true}
		}
	}

	filtered := permissionpane.RulesByAction(v.rules, activeAction)
	switch message.String() {
	case "esc", "q":
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: permissionRulesViewID}}
	case "left", "h":
		v.tabIndex = (v.tabIndex + len(permissionRuleTabs) - 1) % len(permissionRuleTabs)
		v.selected = 0
		v.scrollOffset = 0
		v.statusNote = ""
		v.errorNote = ""
		return paneKeyResult{handled: true}
	case "right", "l", "tab":
		v.tabIndex = (v.tabIndex + 1) % len(permissionRuleTabs)
		v.selected = 0
		v.scrollOffset = 0
		v.statusNote = ""
		v.errorNote = ""
		return paneKeyResult{handled: true}
	case "up", "k":
		if v.selected > 0 {
			v.selected--
		}
		return paneKeyResult{handled: true}
	case "down", "j":
		if v.selected < len(filtered)-1 {
			v.selected++
		}
		return paneKeyResult{handled: true}
	case "pgup":
		v.scrollOffset = max(0, v.scrollOffset-max(1, ctx.height/3))
		return paneKeyResult{handled: true}
	case "pgdown":
		v.scrollOffset += max(1, ctx.height/3)
		return paneKeyResult{handled: true}
	case "a":
		v.adding = true
		v.editingRule = nil
		v.addDraft = ""
		v.errorNote = ""
		v.statusNote = ""
		return paneKeyResult{handled: true}
	case "e":
		if len(filtered) == 0 {
			return paneKeyResult{handled: true}
		}
		sel := min(max(0, v.selected), len(filtered)-1)
		target := filtered[sel]
		pat := target.Pattern
		if strings.TrimSpace(pat) == "" {
			pat = "*"
		}
		if target.PatternMode == permission.PatternModeDomain {
			pat = "domain:" + pat
		}
		v.adding = true
		v.editingRule = &target
		v.addDraft = string(target.Tool) + " " + pat
		v.errorNote = ""
		v.statusNote = ""
		return paneKeyResult{handled: true}
	case "d":
		if len(filtered) == 0 {
			return paneKeyResult{handled: true}
		}
		sel := min(max(0, v.selected), len(filtered)-1)
		target := filtered[sel]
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
		if v.selected >= nextLen && nextLen > 0 {
			v.selected = nextLen - 1
		} else if nextLen == 0 {
			v.selected = 0
		}
		v.errorNote = ""
		v.statusNote = fmt.Sprintf("Deleted %s %s %s", target.Action.String(), target.Tool, target.Pattern)
		return paneKeyResult{handled: true}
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
	if m.panes.bottom.has(permissionRulesViewID) {
		m.panes.bottom.remove(permissionRulesViewID)
		m.requestRelayout()
		return
	}
	scope, detail := "user", "user config · "+appdirs.UserConfigDisplay()
	saveToProject := m.projectTrusted && strings.TrimSpace(m.workDir) != ""
	if saveToProject {
		scope, detail = "project", "project config · trusted workspace"
	}
	m.panes.bottom.push(&permissionRulesPaneView{
		rules:       m.currentPermissionRules(),
		scope:       scope,
		scopeDetail: detail,
		addRule: func(rule permission.Rule) error {
			if saveToProject {
				if err := m.application.Projects.SavePermissionRule(m.workDir, rule); err != nil {
					return err
				}
			} else {
				if err := m.application.UserSettings.SavePermissionRule(rule); err != nil {
					return err
				}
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
			} else {
				if err := m.application.UserSettings.DeletePermissionRule(rule); err != nil {
					return err
				}
			}
			if m.service != nil {
				m.service.RemoveRule(rule)
			}
			return nil
		},
		refresh: m.currentPermissionRules,
	})
	m.requestRelayout()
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

func runReadOnlyGit(workDir string, args ...string) (string, error) {
	if strings.TrimSpace(workDir) == "" {
		return "", fmt.Errorf("workspace directory unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = workDir
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func parseGitNumstat(output string) []diffpane.FileSummary {
	var files []diffpane.FileSummary
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 3 {
			continue
		}
		adds, _ := strconv.Atoi(parts[0])
		dels, _ := strconv.Atoi(parts[1])
		files = append(files, diffpane.FileSummary{
			Status:    "M",
			Path:      parts[2],
			Additions: adds,
			Deletions: dels,
		})
	}
	return files
}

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
				out = append(out, diffpane.FileSummary{
					Status:    "M",
					Path:      path,
					Additions: pc.Additions,
					Deletions: pc.Deletions,
					Patch:     pc.Diff,
				})
			}
		}
		return out, nil
	case diffpane.TabCommits:
		raw, err := runReadOnlyGit(m.workDir, "log", "-n", "8", "--oneline")
		if err != nil {
			return nil, err
		}
		var out []diffpane.FileSummary
		for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
			if line == "" {
				continue
			}
			hash, msg, _ := strings.Cut(line, " ")
			patch, _ := runReadOnlyGit(m.workDir, "show", "--stat", "--no-color", hash)
			out = append(out, diffpane.FileSummary{
				Status: hash[:min(7, len(hash))],
				Path:   msg,
				Patch:  strings.TrimSpace(patch),
			})
		}
		return out, nil
	default:
		raw, err := runReadOnlyGit(m.workDir, "diff", "--numstat", "--no-color")
		if err != nil {
			return nil, err
		}
		files := parseGitNumstat(raw)
		for i := range files {
			if i >= 6 {
				break
			}
			patch, pErr := runReadOnlyGit(m.workDir, "diff", "--no-color", "-U2", "--", files[i].Path)
			if pErr == nil {
				lines := strings.Split(strings.TrimSpace(patch), "\n")
				if len(lines) > 24 {
					lines = lines[:24]
				}
				files[i].Patch = strings.Join(lines, "\n")
			}
		}
		return files, nil
	}
}

func (v *diffPaneView) Render(ctx paneRenderContext) string {
	return renderWideSettingsCard(ctx, panecommon.ToneColor(panecommon.ToneAssistant), diffpane.RenderRows(diffpane.Snapshot{
		Width:        ctx.width,
		Height:       ctx.height,
		ActiveTab:    v.tab,
		Files:        v.files,
		Selected:     v.selected,
		ScrollOffset: v.scrollOffset,
		Commenting:   v.commenting,
		CommentDraft: v.commentDraft,
		StatusNote:   v.statusNote,
		ErrorNote:    v.errorNote,
	}))
}

func (v *diffPaneView) switchTab(next diffpane.Tab) {
	v.tab = next
	v.selected = 0
	v.scrollOffset = 0
	v.statusNote = ""
	v.errorNote = ""
	if v.loadTab != nil {
		files, err := v.loadTab(next)
		if err != nil {
			v.files = nil
			v.errorNote = err.Error()
		} else {
			v.files = files
		}
	}
}

func (v *diffPaneView) HandlePaneKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	if v.commenting {
		switch message.Code {
		case tea.KeyEscape:
			v.commenting = false
			v.commentDraft = ""
			return paneKeyResult{handled: true}
		case tea.KeyEnter:
			text := strings.TrimSpace(v.commentDraft)
			if text != "" && len(v.files) > 0 && v.onComment != nil {
				sel := min(max(0, v.selected), len(v.files)-1)
				v.onComment(v.files[sel].Path, text)
				v.statusNote = "Review comment inserted into composer for " + v.files[sel].Path
			}
			v.commenting = false
			v.commentDraft = ""
			return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: diffViewID}}
		case tea.KeyBackspace:
			if r := []rune(v.commentDraft); len(r) > 0 {
				v.commentDraft = string(r[:len(r)-1])
			}
			return paneKeyResult{handled: true}
		default:
			if message.Text != "" {
				v.commentDraft += message.Text
			} else if message.Code == tea.KeySpace {
				v.commentDraft += " "
			}
			return paneKeyResult{handled: true}
		}
	}
	switch message.String() {
	case "esc", "q":
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: diffViewID}}
	case "left", "h":
		v.switchTab((v.tab + 2) % 3)
		return paneKeyResult{handled: true}
	case "right", "l", "tab":
		v.switchTab((v.tab + 1) % 3)
		return paneKeyResult{handled: true}
	case "up", "k":
		if v.selected > 0 {
			v.selected--
		}
		return paneKeyResult{handled: true}
	case "down", "j":
		if v.selected < len(v.files)-1 {
			v.selected++
		}
		return paneKeyResult{handled: true}
	case "pgup":
		v.scrollOffset = max(0, v.scrollOffset-max(1, ctx.height/3))
		return paneKeyResult{handled: true}
	case "pgdown":
		v.scrollOffset += max(1, ctx.height/3)
		return paneKeyResult{handled: true}
	case "c":
		if len(v.files) > 0 {
			v.commenting = true
			v.commentDraft = ""
		}
		return paneKeyResult{handled: true}
	case "enter":
		if len(v.files) > 0 && v.tab == diffpane.TabWorkingTree && v.loadFullPatch != nil {
			sel := min(max(0, v.selected), len(v.files)-1)
			v.expanded = !v.expanded
			v.scrollOffset = 0
			if v.expanded {
				if full := v.loadFullPatch(v.files[sel].Path); full != "" {
					v.files[sel].Patch = full
				}
				v.statusNote = "Showing full diff for " + v.files[sel].Path + " (enter collapses)"
			} else {
				v.statusNote = ""
			}
		}
		return paneKeyResult{handled: true}
	}
	return paneKeyResult{handled: true}
}

func (m *bubbleModel) openDiffPane() {
	if m.panes.bottom.has(diffViewID) {
		m.panes.bottom.remove(diffViewID)
		m.requestRelayout()
		return
	}
	pv := &diffPaneView{
		loadTab: m.loadDiffTab,
		loadFullPatch: func(path string) string {
			raw, err := runReadOnlyGit(m.workDir, "diff", "--no-color", "-U3", "--", path)
			if err != nil {
				return ""
			}
			lines := strings.Split(strings.TrimSpace(raw), "\n")
			if len(lines) > 160 {
				lines = append(lines[:160], "… (diff truncated at 160 lines)")
			}
			return strings.Join(lines, "\n")
		},
		onComment: func(path, comment string) {
			if m.panes.bottom != nil && m.panes.bottom.prompt() != nil {
				m.panes.bottom.prompt().SetValue(fmt.Sprintf("Review feedback on %s: %s", path, comment))
			}
		},
	}
	pv.switchTab(diffpane.TabWorkingTree)
	m.panes.bottom.push(pv)
	m.requestRelayout()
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

func formatArtifactSize(bytes int64) string {
	if bytes >= 1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(bytes)/(1024*1024))
	}
	if bytes >= 1024 {
		return fmt.Sprintf("%.1f KB", float64(bytes)/1024)
	}
	return fmt.Sprintf("%d B", bytes)
}

func artifactKindLabel(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".html", ".htm":
		return "HTML document"
	case ".md":
		return "Markdown document"
	case ".json":
		return "JSON file"
	case ".png", ".jpg", ".jpeg", ".webp":
		return "Image"
	default:
		return "File"
	}
}

func readArtifactPreview(path string, maxLines int) []string {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".webp" {
		return []string{"(binary image — open in viewer to inspect)"}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	buf := make([]byte, 4096)
	n, _ := f.Read(buf)
	if n == 0 {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(string(buf[:n]), "\r\n", "\n"), "\n")
	out := make([]string, 0, min(len(lines), maxLines))
	for _, line := range lines {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			out = append(out, trimmed)
		}
		if len(out) >= maxLines {
			break
		}
	}
	return out
}

func (m *bubbleModel) discoverArtifacts() []artifactpane.Entry {
	wd := strings.TrimSpace(m.workDir)
	if wd == "" {
		return nil
	}
	root := filepath.Join(wd, "artifacts")
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil
	}
	type rawEntry struct {
		path    string
		rel     string
		name    string
		size    int64
		modTime time.Time
	}
	var found []rawEntry
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, wErr error) error {
		if wErr != nil || d.IsDir() || len(found) >= 24 {
			return nil
		}
		fi, sErr := d.Info()
		if sErr != nil {
			return nil
		}
		rel, _ := filepath.Rel(wd, p)
		found = append(found, rawEntry{
			path:    p,
			rel:     rel,
			name:    d.Name(),
			size:    fi.Size(),
			modTime: fi.ModTime(),
		})
		return nil
	})
	sort.Slice(found, func(i, j int) bool { return found[i].modTime.After(found[j].modTime) })
	now := time.Now()
	entries := make([]artifactpane.Entry, 0, len(found))
	for _, r := range found {
		age := now.Sub(r.modTime)
		ago := "just now"
		switch {
		case age >= 24*time.Hour:
			ago = fmt.Sprintf("updated %dd ago", int(age.Hours()/24))
		case age >= time.Hour:
			ago = fmt.Sprintf("updated %dh ago", int(age.Hours()))
		case age >= time.Minute:
			ago = fmt.Sprintf("updated %dm ago", int(age.Minutes()))
		}
		entries = append(entries, artifactpane.Entry{
			Name:        r.name,
			RelPath:     r.rel,
			KindLabel:   artifactKindLabel(r.name),
			SizeLabel:   formatArtifactSize(r.size),
			UpdatedAgo:  ago,
			PreviewLine: readArtifactPreview(r.path, 8),
		})
	}
	return entries
}

func (v *artifactPaneView) Render(ctx paneRenderContext) string {
	return renderWideSettingsCard(ctx, panecommon.ToneColor(panecommon.ToneAssistant), artifactpane.RenderRows(artifactpane.Snapshot{
		Width:        ctx.width,
		Height:       ctx.height,
		Entries:      v.entries,
		Selected:     v.selected,
		ShowPreview:  v.showPreview,
		ScrollOffset: v.scrollOffset,
		StatusNote:   v.statusNote,
		ErrorNote:    v.errorNote,
	}))
}

func (v *artifactPaneView) HandlePaneKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	switch message.String() {
	case "esc", "q":
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: artifactViewID}}
	case "up", "k":
		if v.selected > 0 {
			v.selected--
		}
		return paneKeyResult{handled: true}
	case "down", "j":
		if v.selected < len(v.entries)-1 {
			v.selected++
		}
		return paneKeyResult{handled: true}
	case "p":
		if len(v.entries) > 0 {
			v.showPreview = !v.showPreview
			v.scrollOffset = 0
		}
		return paneKeyResult{handled: true}
	case "enter":
		if len(v.entries) > 0 && v.openEntry != nil {
			sel := min(max(0, v.selected), len(v.entries)-1)
			entry := v.entries[sel]
			if err := v.openEntry(entry.RelPath); err != nil {
				v.errorNote = err.Error()
				v.statusNote = ""
			} else {
				v.errorNote = ""
				v.statusNote = "Opened " + entry.Name
			}
		}
		return paneKeyResult{handled: true}
	case "pgup":
		v.scrollOffset = max(0, v.scrollOffset-max(1, ctx.height/3))
		return paneKeyResult{handled: true}
	case "pgdown":
		v.scrollOffset += max(1, ctx.height/3)
		return paneKeyResult{handled: true}
	}
	return paneKeyResult{handled: true}
}

func openArtifactFile(workDir, relPath string) error {
	root, err := filepath.EvalSymlinks(filepath.Join(workDir, "artifacts"))
	if err != nil {
		return fmt.Errorf("artifacts directory unavailable: %w", err)
	}
	target, err := filepath.EvalSymlinks(filepath.Join(workDir, relPath))
	if err != nil {
		return fmt.Errorf("artifact unavailable: %w", err)
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("refusing to open path outside artifacts/")
	}
	opener := "xdg-open"
	if goruntime.GOOS == "darwin" {
		opener = "open"
	}
	cmd := exec.Command(opener, target)
	return cmd.Start()
}

func (m *bubbleModel) openArtifactPane() {
	if m.panes.bottom.has(artifactViewID) {
		m.panes.bottom.remove(artifactViewID)
		m.requestRelayout()
		return
	}
	entries := m.discoverArtifacts()
	m.panes.bottom.push(&artifactPaneView{
		entries:     entries,
		showPreview: len(entries) > 0,
		openEntry: func(relPath string) error {
			return openArtifactFile(m.workDir, relPath)
		},
	})
	m.requestRelayout()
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
		Width:        ctx.width,
		Height:       ctx.height,
		Goal:         v.goal,
		PlanMode:     v.planMode,
		TodoRevision: v.todoRevision,
		Tasks:        v.tasks,
		Changes:      v.changes,
		ActionIndex:  v.actionIndex,
		ScrollOffset: v.scrollOffset,
	}))
}

func (v *goalPlanPaneView) HandlePaneKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	switch message.String() {
	case "esc", "q":
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: goalPlanViewID}}
	case "up", "k":
		if v.actionIndex > 0 {
			v.actionIndex--
		}
		return paneKeyResult{handled: true}
	case "down", "j":
		if v.actionIndex < len(goalplanpane.Actions)-1 {
			v.actionIndex++
		}
		return paneKeyResult{handled: true}
	case "pgup":
		v.scrollOffset = max(0, v.scrollOffset-max(1, ctx.height/3))
		return paneKeyResult{handled: true}
	case "pgdown":
		v.scrollOffset += max(1, ctx.height/3)
		return paneKeyResult{handled: true}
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
	if m.panes.bottom.has(goalPlanViewID) {
		m.panes.bottom.remove(goalPlanViewID)
		m.requestRelayout()
		return
	}
	tasks := make([]goalplanpane.TaskLine, 0, len(m.todo))
	for _, item := range m.todo {
		tasks = append(tasks, goalplanpane.TaskLine{
			Done:   string(item.Status) == "completed",
			Text:   item.Text,
			Status: string(item.Status),
		})
	}
	var changes []goalplanpane.ChangeLine
	if raw, err := runReadOnlyGit(m.workDir, "diff", "--numstat", "--no-color"); err == nil {
		for _, f := range parseGitNumstat(raw) {
			if len(changes) >= 4 {
				break
			}
			changes = append(changes, goalplanpane.ChangeLine{
				Verb:      "edit",
				Target:    f.Path,
				Additions: f.Additions,
				Deletions: f.Deletions,
			})
		}
	}
	m.panes.bottom.push(&goalPlanPaneView{
		goal:         m.activeGoal,
		planMode:     m.planMode,
		todoRevision: m.todoRevision,
		tasks:        tasks,
		changes:      changes,
		onAction: func(idx int) tea.Cmd {
			switch idx {
			case 0: // Approve and execute
				m.setPlanEnabled(false)
				if strings.TrimSpace(m.activeGoal) != "" && !m.busy {
					return m.startTurn(m.activeGoal)
				}
				return nil
			case 1: // Approve plan only (stay in plan mode)
				m.setPlanEnabled(true)
				m.appendMuted("plan approved · staying in read-only plan mode")
				return nil
			case 2: // Revise with feedback
				if m.panes.bottom != nil && m.panes.bottom.prompt() != nil {
					m.panes.bottom.prompt().SetValue("Revise plan: ")
				}
				return nil
			default: // Cancel
				return nil
			}
		},
	})
	m.requestRelayout()
}
