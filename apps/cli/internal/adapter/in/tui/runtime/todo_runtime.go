package runtime

import (
	"fmt"
	"io"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/paneutil"
	panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	tododomain "github.com/phongsathornpt/protonman/apps/cli/internal/feature/todo"
	"slices"
)

// domain package rather than the terminal adapter.

type todoLifecycleState struct {
	CompletionFresh     bool
	CompletionDismissed bool
}

type todoReloadedMsg struct {
	sessionID string
	store     tododomain.Repository
	snapshot  tododomain.Snapshot
	err       error
}

func (m *bubbleModel) applyTodoSnapshot(snapshot tododomain.Snapshot) bool {
	if snapshot.Revision == m.todoRevision && slices.Equal(snapshot.Items, m.todo) {
		return false
	}
	wasComplete := allTodoCompleted(m.todo)
	m.todo = tododomain.CloneItems(snapshot.Items)
	m.todoRevision = snapshot.Revision
	isComplete := allTodoCompleted(m.todo)
	if isComplete && !wasComplete {
		m.todoLifecycle.CompletionFresh = true
		m.todoLifecycle.CompletionDismissed = false
	} else if !isComplete {
		m.todoLifecycle.CompletionFresh = false
		m.todoLifecycle.CompletionDismissed = false
	}
	if m.panes.bottom != nil {
		if v, _ := m.panes.bottom.find(todoInspectViewID).(*todoPaneView); v != nil {
			_ = v.refreshItems(newPaneRenderContext(m))
		}
	}
	return true
}

func (m *bubbleModel) syncTodoSnapshot() bool {
	if m == nil || m.todoStore == nil {
		return false
	}
	return m.applyTodoSnapshot(m.todoStore.Snapshot())
}

func (m *bubbleModel) reloadTodoSnapshotCmd() tea.Cmd {
	if m == nil || m.todoStore == nil {
		return nil
	}
	reloader, ok := m.todoStore.(tododomain.ReloadableRepository)
	if !ok {
		return nil
	}
	ctx := m.ctx
	sessionID := m.sessionID
	store := m.todoStore
	return func() tea.Msg {
		snapshot, err := reloader.Reload(ctx)
		return todoReloadedMsg{sessionID: sessionID, store: store, snapshot: snapshot, err: err}
	}
}

func (m *bubbleModel) updateTodoReloaded(message todoReloadedMsg) tea.Cmd {
	if message.sessionID != m.sessionID || message.store != m.todoStore {
		return nil
	}
	if message.err != nil {
		m.appendError("refresh tasks: " + message.err.Error())
		m.refreshViewport()
		return nil
	}
	if m.applyTodoSnapshot(message.snapshot) {
		m.requestRelayout()
	}
	return nil
}

func allTodoCompleted(items []tododomain.Item) bool {
	if len(items) == 0 {
		return false
	}
	for _, item := range items {
		if item.Status != tododomain.StatusCompleted {
			return false
		}
	}
	return true
}

func (m *bubbleModel) retireCompletedTodoForNextTurn() {
	if m == nil || !m.todoLifecycle.CompletionFresh || !allTodoCompleted(m.todo) {
		return
	}
	m.todoLifecycle.CompletionFresh = false
	m.todoLifecycle.CompletionDismissed = true
}

const todoInspectViewID = "todo-inspect"

type todoListItem struct {
	item  tododomain.Item
	icons tuistyle.IconSet
}

func (i todoListItem) FilterValue() string { return i.item.Text + " " + i.item.ID }
func (i todoListItem) Description() string { return "id: " + strings.TrimSpace(i.item.ID) }
func (i todoListItem) Title() string {
	icons := tuistyle.OrUnicodeIcons(i.icons)
	glyph := icons.TodoPending
	switch i.item.Status {
	case tododomain.StatusInProgress:
		glyph = icons.TodoActive
	case tododomain.StatusCompleted:
		glyph = icons.ToolSuccess
	}
	return glyph + i.item.Text
}

func todoStatusGlyph(status tododomain.Status, icons tuistyle.IconSet) string {
	icons = tuistyle.OrUnicodeIcons(icons)
	switch status {
	case tododomain.StatusCompleted:
		return tuistyle.TodoCompletedStyle.Render(icons.ToolSuccess)
	case tododomain.StatusInProgress:
		return tuistyle.TodoActiveStyle.Render(icons.TodoActive)
	default:
		return tuistyle.TodoPendingStyle.Render(icons.TodoPending)
	}
}

type todoSetupDelegate struct{}

func (todoSetupDelegate) Height() int                         { return 1 }
func (todoSetupDelegate) Spacing() int                        { return 0 }
func (todoSetupDelegate) Update(tea.Msg, *list.Model) tea.Cmd { return nil }
func (todoSetupDelegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	entry, ok := item.(todoListItem)
	if !ok {
		return
	}
	icons := tuistyle.OrUnicodeIcons(entry.icons)
	prefix := "  "
	textStyle := bodyStyle
	if index == m.Index() {
		prefix = tuistyle.SelectionStyle.Render(icons.Prompt)
		textStyle = tuistyle.TodoSelectedStyle
	}
	glyph := todoStatusGlyph(entry.item.Status, icons)
	availWidth := max(1, m.Width()-4)
	text := textStyle.Render(truncateWithEllipsis(entry.item.Text, availWidth))
	_, _ = fmt.Fprint(w, prefix+glyph+text)
}

type todoPaneView struct {
	picker      list.Model
	initialized bool
	lastItems   []tododomain.Item
	icons       tuistyle.IconSet
}

func (*todoPaneView) ID() string                             { return todoInspectViewID }
func (*todoPaneView) PresentationMode() panePresentationMode { return paneBelowComposer }

func (v *todoPaneView) ensurePicker(ctx paneRenderContext) {
	if v.initialized {
		return
	}
	v.icons = tuistyle.OrUnicodeIcons(v.icons)
	v.picker = paneutil.NewMinimalList(todoListItems(ctx.todos, v.icons), todoSetupDelegate{}, panecommon.PaneContentWidth(ctx.width), max(1, min(14, ctx.height-4)))
	v.picker.SetFilteringEnabled(false)
	v.picker.SetStatusBarItemName("task", "tasks")
	v.lastItems = tododomain.CloneItems(ctx.todos)
	v.initialized = true
	v.syncTitle(ctx)
}

func (v *todoPaneView) refreshItems(ctx paneRenderContext) tea.Cmd {
	if !v.initialized {
		return nil
	}
	v.icons = tuistyle.OrUnicodeIcons(v.icons)
	v.lastItems = tododomain.CloneItems(ctx.todos)
	cmd := v.picker.SetItems(todoListItems(ctx.todos, v.icons))
	v.syncTitle(ctx)
	return cmd
}

func todoListItems(items []tododomain.Item, icons tuistyle.IconSet) []list.Item {
	icons = tuistyle.OrUnicodeIcons(icons)
	ordered := tododomain.CloneItems(items)
	slices.SortStableFunc(ordered, func(a, b tododomain.Item) int {
		return todoStatusPriority(a.Status) - todoStatusPriority(b.Status)
	})
	out := make([]list.Item, 0, len(ordered))
	for _, item := range ordered {
		out = append(out, todoListItem{item: item, icons: icons})
	}
	return out
}

func todoStatusPriority(status tododomain.Status) int {
	switch status {
	case tododomain.StatusInProgress:
		return 0
	case tododomain.StatusPending:
		return 1
	default:
		return 2
	}
}

func todoCounts(items []tododomain.Item) (completed, active, pending int) {
	for _, item := range items {
		switch item.Status {
		case tododomain.StatusCompleted:
			completed++
		case tododomain.StatusInProgress:
			active++
		case tododomain.StatusPending:
			pending++
		}
	}
	return completed, active, pending
}

func (v *todoPaneView) syncTitle(ctx paneRenderContext) {
	if !v.initialized {
		return
	}
	completed, _, _ := todoCounts(ctx.todos)
	v.picker.Title = fmt.Sprintf("Tasks · %d/%d done", completed, len(ctx.todos))
}

func (v *todoPaneView) resize(ctx paneRenderContext) {
	if v == nil {
		return
	}
	v.ensurePicker(ctx)
	if !v.initialized {
		return
	}
	v.picker.SetSize(panecommon.PaneContentWidth(ctx.width), max(1, min(8, ctx.height-6)))
	v.syncTitle(ctx)
}

func (v *todoPaneView) HandlePaneKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	v.ensurePicker(ctx)
	if key.Matches(message, paneutil.Keys.Close, paneutil.Keys.Confirm) {
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: todoInspectViewID}}
	}
	updated, cmd := v.picker.Update(message)
	v.picker = updated
	return paneKeyResult{handled: true, cmd: cmd}
}

func (v *todoPaneView) Render(ctx paneRenderContext) string {
	if !v.initialized {
		return ""
	}
	completed, _, _ := todoCounts(ctx.todos)
	help := ""
	if layoutModeForHeight(ctx.height) != layoutTiny {
		help = paneKeyboardHelp(ctx.width-4, "↑/↓", "Navigate", "esc/enter", "Close")
	}
	items := v.picker.VisibleItems()
	maxVisible := max(3, min(10, ctx.height-6))
	if layoutModeForHeight(ctx.height) == layoutTiny {
		maxVisible = min(2, maxVisible)
	}
	start, end := paneWindow(len(items), v.picker.Index(), maxVisible, layoutModeForHeight(ctx.height))
	listRows := make([]string, 0, end-start)
	availTextWidth := max(1, ctx.width-10)
	for index := start; index < end; index++ {
		item, ok := items[index].(todoListItem)
		if !ok {
			continue
		}
		icons := tuistyle.OrUnicodeIcons(item.icons)
		prefix := "  "
		textStyle := bodyStyle
		if index == v.picker.Index() {
			prefix = tuistyle.SelectionStyle.Render(icons.Prompt)
			textStyle = tuistyle.TodoSelectedStyle
		}
		glyph := todoStatusGlyph(item.item.Status, icons)
		text := textStyle.Render(truncateWithEllipsis(item.item.Text, availTextWidth))
		listRows = append(listRows, prefix+glyph+text)
	}
	footer := ""
	if len(ctx.todos) == 0 {
		listRows = []string{
			mutedStyle.Render("No tasks in this session."),
			mutedStyle.Render("Tasks appear here as Universal plans multi-step work."),
		}
		footer = paneKeyboardHelp(ctx.width-4, "esc/q", "Go Back")
	} else {
		if layoutModeForHeight(ctx.height) == layoutNormal {
			listRows = append(listRows, "")
			if ctx.activeGoal != "" {
				listRows = append(listRows, mutedStyle.Render("Bound to goal: "+truncateWithEllipsis(ctx.activeGoal, max(10, ctx.width-20))))
			}
			listRows = append(listRows, mutedStyle.Render("Task metadata is coordination state, not evidence that code changed or tests passed."))
		}
		status := fmt.Sprintf("%d/%d done", completed, len(ctx.todos))
		if ctx.todoRevision > 0 {
			status += fmt.Sprintf(" · revision %d", ctx.todoRevision)
		}
		if len(items) > end-start {
			status = fmt.Sprintf("%d-%d of %d · %s", start+1, end, len(items), status)
		}
		if selected, ok := v.picker.SelectedItem().(todoListItem); ok {
			status = "id: " + selected.item.ID + " · " + status
		}
		if layoutModeForHeight(ctx.height) != layoutTiny {
			footer = paneHelpStatusLine(panecommon.PaneHelpWidth(ctx.width), help, status)
		} else if status != "" {
			footer = paneRightStatus(ctx.width, status)
		}
	}
	rows := paneSection("Tasks", listRows, footer, "", ctx.width)
	return renderModalRows(ctx, panecommon.ToneColor(panecommon.ToneAssistant), rows)
}

func (m *bubbleModel) openTodoPane() tea.Cmd {
	if !m.panes.bottom.has(todoInspectViewID) {
		m.panes.bottom.push(&todoPaneView{icons: m.icons})
	}
	m.requestRelayout()
	return m.reloadTodoSnapshotCmd()
}

func (m *bubbleModel) toggleTodoPane() tea.Cmd {
	if m.panes.bottom.has(todoInspectViewID) {
		m.panes.bottom.remove(todoInspectViewID)
		m.requestRelayout()
		return nil
	}
	return m.openTodoPane()
}
