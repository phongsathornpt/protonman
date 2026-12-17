package runtime

import (
	"fmt"
	"github.com/phongsathornpt/protonman/internal/adapter/in/tui/runtime/paneutil"
	"io"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	providerdomain "github.com/phongsathornpt/protonman/internal/adapter/in/tui/runtime/provider"
	panecommon "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/pane/common"
	tuistyle "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/internal/app"
)

const providerSelectViewID = "provider-select"

const maxProviderListRows = 6

type providerActiveSelectedMsg struct {
	operationID     asyncOperationID
	providerName    string
	reconciledModel string
	err             error
}

type providerDeletedMsg struct {
	operationID  asyncOperationID
	providerName string
	err          error
}

type providerItemKind int

// providerItemKind mirrors provider.SelectionKind values via cast below;
// blanks preserve iota positions for the kinds not used in this pane.
const (
	_ providerItemKind = iota
	providerItemPreset
	_
)

type providerSelectItem struct {
	kind         providerItemKind
	name         string
	displayName  string
	baseURL      string
	apiKey       string
	description  string
	presetID     string
	isConfigured bool
	isActive     bool
	isFree       bool
	needsKey     bool

	filterValue string
	titleText   string
	descText    string
	rowLabel    string
	markerText  string
}

func (i providerSelectItem) selectionEntry() providerdomain.SelectionEntry {
	return providerdomain.SelectionEntry{
		Kind: providerdomain.SelectionKind(i.kind), Name: i.name, DisplayName: i.displayName,
		BaseURL: i.baseURL, APIKey: i.apiKey, Description: i.description, PresetID: i.presetID,
		IsConfigured: i.isConfigured, IsActive: i.isActive, IsFree: i.isFree, NeedsKey: i.needsKey,
	}
}

func newProviderSelectItem(entry providerdomain.SelectionEntry) providerSelectItem {
	return providerSelectItem{
		kind: providerItemKind(entry.Kind), name: entry.Name, displayName: entry.DisplayName,
		baseURL: entry.BaseURL, apiKey: entry.APIKey, description: entry.Description,
		presetID: entry.PresetID, isConfigured: entry.IsConfigured,
		isActive: entry.IsActive, isFree: entry.IsFree, needsKey: entry.NeedsKey,
		filterValue: providerdomain.FilterValue(entry),
		titleText:   providerdomain.Title(entry),
		descText:    providerdomain.Description(entry),
		rowLabel:    providerdomain.RowLabel(entry),
		markerText:  providerdomain.Marker(entry),
	}
}

func (i providerSelectItem) FilterValue() string {
	if i.filterValue != "" {
		return i.filterValue
	}
	return providerdomain.FilterValue(i.selectionEntry())
}
func (i providerSelectItem) Title() string {
	if i.titleText != "" {
		return i.titleText
	}
	return providerdomain.Title(i.selectionEntry())
}
func (i providerSelectItem) Description() string {
	if i.descText != "" {
		return i.descText
	}
	return providerdomain.Description(i.selectionEntry())
}
func (i providerSelectItem) rowLabelText() string {
	if i.rowLabel != "" {
		return i.rowLabel
	}
	return providerdomain.RowLabel(i.selectionEntry())
}
func (i providerSelectItem) markerLabel() string {
	if i.markerText != "" {
		return i.markerText
	}
	return providerdomain.Marker(i.selectionEntry())
}

type providerSelectDelegate struct{}

func (providerSelectDelegate) Height() int                         { return 1 }
func (providerSelectDelegate) Spacing() int                        { return 0 }
func (providerSelectDelegate) Update(tea.Msg, *list.Model) tea.Cmd { return nil }
func renderProviderSelectRow(row string, marker string, selected bool, lineWidth int) string {
	prefix := "  "
	textStyle := bodyStyle
	if selected {
		prefix = tuistyle.SelectionStyle.Render(glyphPrompt)
		textStyle = tuistyle.SelectionStyle
	}
	width := max(1, lineWidth)
	if marker != "" {
		markerWidth := len([]rune(marker))
		row = truncateWithEllipsis(row, max(1, width-markerWidth-2))
		gap := max(2, width-len([]rune(row))-markerWidth)
		return prefix + textStyle.Render(row) + strings.Repeat(" ", gap) + mutedStyle.Render(marker)
	}
	return prefix + textStyle.Render(truncateWithEllipsis(row, width))
}

func (providerSelectDelegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	entry, ok := item.(providerSelectItem)
	if !ok {
		return
	}
	_, _ = fmt.Fprint(w, renderProviderSelectRow(
		entry.rowLabelText(),
		entry.markerLabel(),
		index == m.Index(),
		max(1, m.Width()-2),
	))
}

type providerSelectPaneView struct {
	picker        list.Model
	pickerReady   bool
	items         []providerSelectItem
	deleteConfirm bool
}

func (v *providerSelectPaneView) initPicker() {
	if v == nil || v.pickerReady {
		return
	}
	items := make([]list.Item, 0, len(v.items))
	for _, item := range v.items {
		items = append(items, item)
	}
	v.picker = paneutil.NewMinimalList(items, providerSelectDelegate{}, defaultBubbleWidth-8, defaultBubbleHeight-8)
	v.picker.SetStatusBarItemName("provider", "providers")
	v.picker.FilterInput.Prompt = "Search: "
	v.picker.InfiniteScrolling = false
	v.picker.AdditionalShortHelpKeys = func() []key.Binding {
		return []key.Binding{
			key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "select")),
			key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit")),
			key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "models")),
			key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "remove")),
		}
	}
	v.pickerReady = true
}

func newProviderSelectPaneView(m *bubbleModel) *providerSelectPaneView {
	if m != nil {
		m.activeProviderSelect = 0
		m.activeProviderDelete = 0
		m.configMutationGate.invalidate()
	}
	providers := map[string]config.ProviderConfig(nil)
	activeProvider := ""
	if m != nil {
		providers = m.providers
		activeProvider = m.activeProvider
	}
	entries := providerdomain.BuildSelectionEntries(providers, activeProvider)
	items := make([]providerSelectItem, 0, len(entries))
	for _, entry := range entries {
		items = append(items, newProviderSelectItem(entry))
	}
	view := &providerSelectPaneView{items: items}
	view.initPicker()
	view.picker.Select(providerdomain.ActiveSelectionIndex(entries))
	view.resize(defaultBubbleWidth, defaultBubbleHeight)
	return view
}

func (*providerSelectPaneView) ID() string {
	return providerSelectViewID
}

func (*providerSelectPaneView) PresentationMode() panePresentationMode {
	return paneBelowComposer
}

func (v *providerSelectPaneView) selectedItem() (providerSelectItem, bool) {
	if v == nil || !v.pickerReady {
		return providerSelectItem{}, false
	}
	item, ok := v.picker.SelectedItem().(providerSelectItem)
	return item, ok
}

func (v *providerSelectPaneView) resize(width, height int) {
	if v == nil {
		return
	}
	v.initPicker()
	v.picker.SetSize(panecommon.PaneContentWidth(width), max(1, min(maxProviderListRows, height-6)))
}

func (v *providerSelectPaneView) Render(ctx paneRenderContext) string {
	if v.deleteConfirm {
		item, ok := v.selectedItem()
		if ok && item.isConfigured {
			rows := []string{item.displayName, mutedStyle.Render(item.baseURL)}
			if item.isActive {
				rows = append(rows, warningStyle.Render("This is the active provider."))
			}
			help := paneKeyboardHelp(ctx.width-4, "enter", "Remove", "esc", "Cancel")
			return renderProviderModal(ctx, panecommon.ToneColor(panecommon.ToneWarning), paneSection("Remove Provider?", rows, help, "", ctx.width))
		}
	}
	help := ""
	if layoutModeForHeight(ctx.height) != layoutTiny {
		help = paneKeyboardHelp(ctx.width-4, "↑/↓", "Navigate", "enter", "Select", "e", "Edit", "m", "Models", "d", "Remove", "a", "Custom", "esc", "Back")
	}
	status := ""
	if item, ok := v.selectedItem(); ok {
		status = item.rowLabelText()
		if item.isActive {
			status += " · current"
			if m_active_model := ctx.activeModel; m_active_model != "" {
				status += " · " + m_active_model
			}
		} else if item.isConfigured {
			status += " · saved"
			if item.needsKey {
				status += " · needs key"
			}
		} else if item.needsKey {
			status += " · setup needs key"
		}
	}
	items := v.picker.VisibleItems()
	start, end := paneWindow(len(items), v.picker.Index(), maxProviderListRows, layoutModeForHeight(ctx.height))
	if len(items) > end-start {
		if status != "" {
			status = fmt.Sprintf("%d-%d of %d · %s", start+1, end, len(items), status)
		} else {
			status = fmt.Sprintf("%d-%d of %d", start+1, end, len(items))
		}
	}
	listRows := make([]string, 0, end-start+1)
	if v.picker.SettingFilter() || v.picker.IsFiltered() {
		listRows = append(listRows, mutedStyle.Render("Search: ")+userStyle.Render(v.picker.FilterValue()))
	}
	for index := start; index < end; index++ {
		item, ok := items[index].(providerSelectItem)
		if !ok {
			continue
		}
		listRows = append(listRows, renderProviderSelectRow(
			item.rowLabelText(),
			item.markerLabel(),
			index == v.picker.Index(),
			max(1, providerModalContentWidth(ctx)-2),
		))
	}
	return renderProviderModal(ctx, panecommon.ToneColor(panecommon.ToneAssistant), paneSection("Providers", listRows, help, status, providerModalContentWidth(ctx)+4))
}

var providerSelectKeys = struct {
	Add, Models, Edit, Delete, Filter key.Binding
}{
	Add:    key.NewBinding(key.WithKeys("a", "c")),
	Models: key.NewBinding(key.WithKeys("m")),
	Edit:   key.NewBinding(key.WithKeys("e")),
	Delete: key.NewBinding(key.WithKeys("d")),
	Filter: key.NewBinding(key.WithKeys("/")),
}

func (v *providerSelectPaneView) HandlePaneMsg(_ paneRenderContext, msg tea.Msg) paneKeyResult {
	if v == nil {
		return paneKeyResult{}
	}
	v.initPicker()
	if _, ok := msg.(list.FilterMatchesMsg); ok {
		updated, cmd := v.picker.Update(msg)
		v.picker = updated
		return paneKeyResult{handled: true, cmd: cmd}
	}
	return paneKeyResult{}
}

func (v *providerSelectPaneView) HandlePaneKey(_ paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	v.initPicker()
	if v.deleteConfirm {
		item, ok := v.selectedItem()
		if !ok || !item.isConfigured {
			v.deleteConfirm = false
		}
	}
	if v.picker.SettingFilter() {
		updated, cmd := v.picker.Update(message)
		v.picker = updated
		return paneKeyResult{handled: true, cmd: cmd}
	}
	if v.deleteConfirm {
		switch {
		case key.Matches(message, paneutil.Keys.Confirm):
			item, ok := v.selectedItem()
			v.deleteConfirm = false
			if !ok {
				return paneKeyResult{handled: true}
			}
			return paneKeyResult{handled: true, action: paneAction{kind: paneActionProviderDelete, providerItem: item}}
		case key.Matches(message, paneutil.Keys.Escape):
			v.deleteConfirm = false
			return paneKeyResult{handled: true}
		default:
			return paneKeyResult{handled: true}
		}
	}
	switch {
	case key.Matches(message, paneutil.Keys.Close):
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: providerSelectViewID}}
	case key.Matches(message, providerSelectKeys.Add):
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionOpenProviderEditor}}
	case key.Matches(message, providerSelectKeys.Models):
		if item, ok := v.selectedItem(); ok {
			if item.isConfigured {
				return paneKeyResult{handled: true, action: paneAction{kind: paneActionProviderModels, providerItem: item}}
			}
			if item.kind == providerItemPreset {
				return paneKeyResult{handled: true, action: paneAction{kind: paneActionProviderEdit, providerItem: item}}
			}
		}
		return paneKeyResult{handled: true}
	case key.Matches(message, providerSelectKeys.Edit):
		if item, ok := v.selectedItem(); ok {
			return paneKeyResult{handled: true, action: paneAction{kind: paneActionProviderEdit, providerItem: item}}
		}
		return paneKeyResult{handled: true}
	case key.Matches(message, providerSelectKeys.Delete):
		if item, ok := v.selectedItem(); ok && item.isConfigured {
			v.deleteConfirm = true
		}
		return paneKeyResult{handled: true}
	case key.Matches(message, providerSelectKeys.Filter):
		v.picker.SetFilterState(list.Filtering)
		return paneKeyResult{handled: true}
	case key.Matches(message, paneutil.Keys.Nav):
		updated, cmd := v.picker.Update(message)
		v.picker = updated
		return paneKeyResult{handled: true, cmd: cmd}
	case message.Text >= "1" && message.Text <= "9":
		items := v.picker.VisibleItems()
		pageStart := v.picker.Paginator.Page * v.picker.Paginator.PerPage
		target := pageStart + int(message.Text[0]-'1')
		if target >= pageStart && target < pageStart+v.picker.Paginator.PerPage && target < len(items) {
			if _, ok := items[target].(providerSelectItem); ok {
				v.picker.Select(target)
			}
		}
		return paneKeyResult{handled: true}
	case key.Matches(message, paneutil.Keys.Confirm):
		item, ok := v.selectedItem()
		if !ok {
			return paneKeyResult{handled: true}
		}
		if item.isConfigured {
			return paneKeyResult{handled: true, action: paneAction{kind: paneActionProviderActivate, providerItem: item}}
		}
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionProviderEdit, providerItem: item}}
	default:
		return paneKeyResult{}
	}
}

func saveActiveProviderCmd(providers app.Providers, operationID asyncOperationID, gate *asyncOperationGate, providerName, reconciledModel string) tea.Cmd {
	return func() tea.Msg {
		if !gate.current(operationID) {
			return providerActiveSelectedMsg{operationID: operationID, providerName: providerName, reconciledModel: reconciledModel, err: errStaleConfigMutation}
		}
		err := providers.Activate(providerName, reconciledModel)
		return providerActiveSelectedMsg{operationID: operationID, providerName: providerName, reconciledModel: reconciledModel, err: err}
	}
}

func deleteProviderCmd(providers app.Providers, operationID asyncOperationID, gate *asyncOperationGate, providerName string) tea.Cmd {
	return func() tea.Msg {
		if !gate.current(operationID) {
			return providerDeletedMsg{operationID: operationID, providerName: providerName, err: errStaleConfigMutation}
		}
		err := providers.Delete(providerName)
		return providerDeletedMsg{operationID: operationID, providerName: providerName, err: err}
	}
}
