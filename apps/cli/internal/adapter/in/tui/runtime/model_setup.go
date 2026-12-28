package runtime

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/catalogcache"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/modelpicker"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/modelsetup"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/paneutil"
	providerdomain "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/provider"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/reasoningpolicy"
	panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/base/runtimepolicy"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelcatalog"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

const modelSetupViewID = "model-setup"
const maxModelSetupRows = 6

func modelSetupVisibleRows(height int) int {
	switch {
	case height < 14:
		return 2
	case height < 20:
		return 3
	case height < 30:
		return 4
	default:
		return maxModelSetupRows
	}
}

type modelSetupAppliedMsg struct {
	operationID  asyncOperationID
	providerName string
	modelID      string
	reasoning    domain.ReasoningEffort
	unverified   bool
	err          error
}

type modelSetupPaneView struct {
	picker              list.Model
	pickerReady         bool
	models              []modelcatalog.RemoteModel
	allModels           []modelcatalog.RemoteModel
	providerName        string
	fetchRequestID      asyncOperationID
	fetchCancel         context.CancelFunc
	loading             bool
	err                 error
	missingAuth         bool
	unconfigured        bool
	reasoningChoices    []domain.ReasoningEffort
	reasoningIndex      int
	reasoningPreference domain.ReasoningEffort
	layoutWidth         int
	layoutHeight        int
}

func newModelSetupPaneView(m *bubbleModel) *modelSetupPaneView {
	targetProvider := ""
	if m != nil {
		targetProvider = m.activeProvider
	}
	return newModelSetupPaneViewForProvider(m, targetProvider)
}

func newModelSetupPaneViewForProvider(m *bubbleModel, targetProvider string) *modelSetupPaneView {
	if m != nil {
		m.activeModelSetup = 0
		m.configMutationGate.invalidate()
	}
	providerName := modelsetup.ResolveProviderName(targetProvider)
	var modelsList []modelcatalog.RemoteModel
	hasFreshCatalog := false
	missingAuth := false
	unconfigured := true
	if m != nil {
		modelsList, hasFreshCatalog = m.modelCatalogs.FreshModels(providerName, time.Now(), m.runtimeConfig.ModelCatalogTTL)
		if cfg, ok := m.providers[catalogcache.NormalizeProviderKey(providerName)]; ok {
			unconfigured = false
			if len(modelsList) == 0 && !modelconfig.ProviderHasUsableAuth(providerName, cfg.BaseURL, cfg.APIKey) {
				missingAuth = true
			}
		} else if hasFreshCatalog && len(modelsList) > 0 {
			unconfigured = false
		}
	}
	if !hasFreshCatalog {
		modelsList = nil
	}
	view := &modelSetupPaneView{
		providerName: providerName,
		missingAuth:  missingAuth,
		unconfigured: unconfigured,
	}
	if m != nil {
		view.reasoningPreference = m.reasoningPreferenceValue()
	}
	view.initPicker()
	activeModel := ""
	activeProvider := ""
	if m != nil {
		activeModel = m.activeModel
		activeProvider = m.activeProvider
	}
	view.setModels(modelsList, activeProvider, activeModel)
	view.syncReasoningForSelection(view.reasoningPreference)
	if m != nil {
		view.resize(m.layout.width, m.layout.height)
	}
	return view
}

type lazyModelPresentation struct {
	once           sync.Once
	providerName   string
	activeProvider string
	activeModel    string
	model          modelcatalog.RemoteModel
	value          modelsetup.Presentation
}

func (l *lazyModelPresentation) get() modelsetup.Presentation {
	if l == nil {
		return modelsetup.Presentation{}
	}
	l.once.Do(func() {
		l.value = modelsetup.Present(l.providerName, l.activeProvider, l.activeModel, l.model)
	})
	return l.value
}

type modelListItem struct {
	model        modelcatalog.RemoteModel
	providerName string
	current      bool
	presentation *lazyModelPresentation
}

func newModelListItem(md modelcatalog.RemoteModel, providerName, activeProvider, activeModel string) modelListItem {
	current := strings.EqualFold(providerName, activeProvider) && strings.EqualFold(md.ID, activeModel)
	return modelListItem{
		model:        md,
		providerName: providerName,
		current:      current,
		presentation: &lazyModelPresentation{
			providerName:   providerName,
			activeProvider: activeProvider,
			activeModel:    activeModel,
			model:          md,
		},
	}
}

func (i modelListItem) projection() modelsetup.Projection {
	return modelsetup.Projection{Model: i.model, ProviderName: i.providerName, Current: i.current}
}

func (i modelListItem) FilterValue() string {
	if i.presentation == nil {
		return modelsetup.FilterValue(i.projection())
	}
	return i.presentation.get().FilterValue
}
func (i modelListItem) Title() string {
	if i.presentation == nil {
		return modelsetup.Title(i.projection())
	}
	return i.presentation.get().Title
}
func (i modelListItem) Metadata() []string {
	if i.presentation == nil {
		return modelsetup.Metadata(i.projection())
	}
	return i.presentation.get().Metadata
}

type modelSetupDelegate struct{}

func (modelSetupDelegate) Height() int                         { return 1 }
func (modelSetupDelegate) Spacing() int                        { return 0 }
func (modelSetupDelegate) Update(tea.Msg, *list.Model) tea.Cmd { return nil }
func (modelSetupDelegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	entry, ok := item.(modelListItem)
	if !ok {
		return
	}
	prefix := "  "
	style := bodyStyle
	if index == m.Index() {
		prefix = brandStyle.Render(glyphPrompt)
		style = bodyStyle.Bold(true)
	}
	width := max(1, m.Width()-2)
	label := truncateWithEllipsis(entry.Title(), width)
	if entry.current {
		const marker = "(current)"
		markerWidth := textview.Width(marker)
		labelWidth := textview.Width(label)
		if gap := width - labelWidth - markerWidth; gap >= 2 {
			label += strings.Repeat(" ", gap) + mutedStyle.Render(marker)
		} else {
			label = truncateWithEllipsis(label, max(1, width-markerWidth-2)) + "  " + mutedStyle.Render(marker)
		}
	}
	_, _ = fmt.Fprint(w, prefix+style.Render(label))
}

func (i modelListItem) Description() string {
	if i.presentation == nil {
		return modelsetup.Description(i.projection())
	}
	return i.presentation.get().Description
}

func (i modelListItem) reasoningChoices(providerName string) []domain.ReasoningEffort {
	if i.presentation != nil {
		if choices := i.presentation.get().ReasoningChoices; len(choices) > 0 {
			return choices
		}
	}
	return modelsetup.ReasoningChoices(providerName, i.model)
}

func (v *modelSetupPaneView) initPicker() {
	if v == nil || v.pickerReady {
		return
	}
	v.picker = paneutil.NewMinimalList(nil, modelSetupDelegate{}, defaultBubbleWidth-8, maxModelSetupRows)
	v.picker.SetStatusBarItemName("model", "models")
	v.picker.FilterInput.Prompt = "Search: "
	v.picker.SetShowFilter(false)
	v.picker.AdditionalShortHelpKeys = func() []key.Binding {
		return []key.Binding{
			key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter")),
			key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "provider")),
			key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "close")),
		}
	}
	v.pickerReady = true
}

func (*modelSetupPaneView) ID() string {
	return modelSetupViewID
}

func (*modelSetupPaneView) PresentationMode() panePresentationMode {
	return paneBelowComposer
}

func (v *modelSetupPaneView) resize(width, height int) {
	if v == nil {
		return
	}
	v.initPicker()
	v.layoutWidth = width
	v.layoutHeight = height
	v.picker.SetShowTitle(false)
	v.picker.SetShowFilter(v.picker.SettingFilter())
	v.picker.SetShowStatusBar(false)
	v.picker.SetShowPagination(false)
	v.picker.SetShowHelp(false)
	visibleRows := max(1, min(modelSetupVisibleRows(height), len(v.picker.VisibleItems())))
	if v.picker.SettingFilter() {
		visibleRows++
	}
	v.picker.SetSize(panecommon.PaneContentWidth(width), visibleRows)
}

func (v *modelSetupPaneView) setModels(models []modelcatalog.RemoteModel, activeProvider, activeModel string) {
	if v == nil {
		return
	}
	v.initPicker()
	v.allModels = append([]modelcatalog.RemoteModel(nil), models...)
	providerName := v.activeProviderName()
	items := buildModelListItems(v.allModels, providerName, activeProvider, activeModel)
	filterValue := v.picker.FilterValue()
	filtering := v.picker.SettingFilter()
	_ = v.picker.SetItems(items)
	if strings.TrimSpace(filterValue) != "" {
		v.picker.SetFilterText(filterValue)
		if filtering {
			v.picker.SetFilterState(list.Filtering)
		}
	}
	if strings.EqualFold(providerName, activeProvider) {
		v.resetSelection(activeModel)
	} else {
		v.resetSelection("")
	}
	if v.layoutWidth > 0 && v.layoutHeight > 0 {
		v.resize(v.layoutWidth, v.layoutHeight)
	}
}

func buildModelListItems(models []modelcatalog.RemoteModel, providerName, activeProvider, activeModel string) []list.Item {
	items := make([]list.Item, 0, len(models))
	for _, md := range models {
		items = append(items, newModelListItem(md, providerName, activeProvider, activeModel))
	}
	return items
}

func (v *modelSetupPaneView) resetSelection(activeModel string) {
	if v == nil {
		return
	}
	if !v.pickerReady {
		source := v.allModels
		if len(source) == 0 {
			source = v.models
		}
		v.initPicker()
		providerName := v.activeProviderName()
		items := buildModelListItems(source, providerName, providerName, activeModel)
		_ = v.picker.SetItems(items)
	}
	v.picker.GoToStart()
	models := make([]modelcatalog.RemoteModel, 0, len(v.picker.VisibleItems()))
	for _, item := range v.picker.VisibleItems() {
		if md, ok := item.(modelListItem); ok {
			models = append(models, md.model)
		}
	}
	v.picker.Select(modelpicker.ActiveModelIndex(models, activeModel))
	v.syncPickerProjection()
}

func (v *modelSetupPaneView) syncPickerProjection() {
	if v == nil {
		return
	}
	visible := v.picker.VisibleItems()
	v.models = make([]modelcatalog.RemoteModel, 0, len(visible))
	for _, item := range visible {
		if md, ok := item.(modelListItem); ok {
			v.models = append(v.models, md.model)
		}
	}
}

func (v *modelSetupPaneView) activeProviderName() string {
	if v == nil {
		return modelconfig.DefaultOpenCodeName
	}
	return modelsetup.ResolveProviderName(v.providerName)
}

func (v *modelSetupPaneView) selectedRemoteModel() (modelcatalog.RemoteModel, bool) {
	if v == nil {
		return modelcatalog.RemoteModel{}, false
	}
	item, ok := v.picker.SelectedItem().(modelListItem)
	if !ok {
		return modelcatalog.RemoteModel{}, false
	}
	return item.model, true
}

func (v *modelSetupPaneView) syncReasoningForSelection(desired domain.ReasoningEffort) {
	if v == nil {
		return
	}
	item, ok := v.picker.SelectedItem().(modelListItem)
	if !ok {
		v.reasoningChoices = []domain.ReasoningEffort{domain.ReasoningDefault}
		v.reasoningIndex = 0
		return
	}
	choices := item.reasoningChoices(v.activeProviderName())
	if len(choices) == 0 {
		choices = []domain.ReasoningEffort{domain.ReasoningDefault}
	}
	v.reasoningChoices = choices
	v.reasoningIndex = modelsetup.ReasoningIndex(choices, desired)
}

func (v *modelSetupPaneView) selectedReasoning() domain.ReasoningEffort {
	if v == nil {
		return domain.ReasoningDefault
	}
	return modelsetup.SelectedReasoning(v.reasoningChoices, v.reasoningIndex)
}

func (v *modelSetupPaneView) moveReasoning(delta int) {
	if v == nil {
		return
	}
	v.reasoningIndex, v.reasoningPreference = modelsetup.MoveReasoning(v.reasoningChoices, v.reasoningIndex, delta)
}

var modelSetupKeys = struct {
	Filter, ClearFilter, ReasoningLeft, ReasoningRight key.Binding
	Escape, Quit, Providers, AddProvider, Reload       key.Binding
}{
	Filter:         key.NewBinding(key.WithKeys("/")),
	ClearFilter:    key.NewBinding(key.WithKeys("ctrl+u")),
	ReasoningLeft:  key.NewBinding(key.WithKeys("left", "h")),
	ReasoningRight: key.NewBinding(key.WithKeys("right", "l")),
	Escape:         key.NewBinding(key.WithKeys("esc")),
	Quit:           key.NewBinding(key.WithKeys("q")),
	Providers:      key.NewBinding(key.WithKeys("p")),
	AddProvider:    key.NewBinding(key.WithKeys("a")),
	Reload:         key.NewBinding(key.WithKeys("r")),
}

func (v *modelSetupPaneView) Render(ctx paneRenderContext) string {
	mode := layoutModeForHeight(ctx.height)
	innerWidth := wideSettingsCardInnerWidth(ctx)

	providerName := v.activeProviderName()
	rows := []string{alignSettingsLine(
		tuistyle.SettingsHeaderStyle.Render("Switch Model"),
		tuistyle.SettingsSubtitleStyle.Render("Provider: "+providerName),
		innerWidth,
	)}
	showSelectionStatus := false

	switch {
	case v.loading:
		rows = append(rows, mutedStyle.Render("Loading models…"))
	case v.err != nil:
		rows = append(rows, errorStyle.Render("Failed to load models"), mutedStyle.Render(truncateWithEllipsis(v.err.Error(), innerWidth)))
	case v.missingAuth:
		rows = append(rows, warningStyle.Render(fmt.Sprintf("Provider %s needs an API key — press p to configure.", providerName)))
	case len(v.picker.Items()) == 0 && !v.picker.SettingFilter() && !v.picker.IsFiltered():
		if v.unconfigured {
			rows = append(rows, mutedStyle.Render(fmt.Sprintf("Provider %s is not configured — press p to configure.", providerName)))
		} else {
			rows = append(rows, mutedStyle.Render("No models available."))
		}
	case len(v.picker.Items()) == 0 && v.picker.SettingFilter():
		rows = append(rows, mutedStyle.Render("Search: "+v.picker.FilterValue())+brandStyle.Render("█"), mutedStyle.Render("No models available."))
	case len(v.picker.VisibleItems()) == 0 && strings.TrimSpace(v.picker.FilterValue()) != "":
		searchPrompt := mutedStyle.Render("Search: " + v.picker.FilterValue())
		if v.picker.SettingFilter() {
			searchPrompt += brandStyle.Render("█")
		}
		rows = append(rows, searchPrompt, mutedStyle.Render("No matches."))
	default:
		rows = append(rows, v.modelRows(ctx)...)
		showSelectionStatus = true
	}

	rows = appendPaneGroup(rows, v.effortRow())
	if labels := v.effortLabels(); labels != "" {
		rows = append(rows, labels)
	}
	helpText := ""
	if mode != layoutTiny {
		if v.picker.SettingFilter() {
			helpText = paneKeyboardHelp(innerWidth, "↑/↓", "Navigate", "enter", "Select", "esc", "Cancel Search")
		} else {
			helpText = modelSetupHelp(innerWidth, len(v.reasoningChoices) > 1)
		}
	}
	statusText := ""
	if showSelectionStatus {
		statusText = strings.TrimSpace(v.selectionStatusText())
	}
	if helpText != "" || statusText != "" {
		rows = appendPaneGroup(rows, paneHelpStatusLine(innerWidth, helpText, statusText))
	}
	return renderWideSettingsCard(ctx, accentAssistant, rows)
}

func (v *modelSetupPaneView) modelRows(ctx paneRenderContext) []string {
	items := v.picker.VisibleItems()
	if len(items) == 0 {
		return nil
	}
	start, end := paneWindow(len(items), v.picker.Index(), modelSetupVisibleRows(ctx.height), layoutModeForHeight(ctx.height))
	rows := make([]string, 0, end-start+1)
	if v.picker.SettingFilter() {
		rows = append(rows, mutedStyle.Render("Search: "+v.picker.FilterValue())+brandStyle.Render("█"))
	} else if v.picker.IsFiltered() {
		rows = append(rows, mutedStyle.Render("Search: "+v.picker.FilterValue()))
	}
	width := wideSettingsCardInnerWidth(ctx)
	for i := start; i < end; i++ {
		entry, ok := items[i].(modelListItem)
		if !ok {
			continue
		}
		selected := i == v.picker.Index()
		rows = append(rows, renderModelRow(entry, selected, width))
	}
	return rows
}

func renderModelRow(entry modelListItem, selected bool, width int) string {
	const (
		markerWidth   = 2
		freeWidth     = 4
		currentWidth  = 9
		metadataGap   = 2
		nameMetaGap   = 3
		metadataWidth = freeWidth + metadataGap + currentWidth
	)
	prefix := "  "
	nameStyle := bodyStyle
	if selected {
		prefix = brandStyle.Render("> ")
		nameStyle = bodyStyle.Bold(true)
	}

	available := max(1, width-markerWidth)
	showMetadata := available-metadataWidth-nameMetaGap >= 8
	nameWidth := available
	if showMetadata {
		nameWidth = available - metadataWidth - nameMetaGap
	}
	name := truncateWithEllipsis(entry.Title(), nameWidth)
	row := prefix + nameStyle.Render(name)
	if !showMetadata {
		return row
	}

	free := ""
	current := ""
	if modelcatalog.IsFreeModel(entry.model.ID) {
		free = "FREE"
	}
	if entry.current {
		current = "(current)"
	}
	gap := nameWidth - textview.Width(name) + nameMetaGap
	metadata := strings.TrimRight(padRight(free, freeWidth)+strings.Repeat(" ", metadataGap)+padRight(current, currentWidth), " ")
	return row + strings.Repeat(" ", gap) + mutedStyle.Render(metadata)
}

func padRight(value string, width int) string {
	return textview.PadRight(value, width)
}

func modelSetupHelp(width int, adjustableEffort bool) string {
	if adjustableEffort {
		return paneKeyboardHelp(width, "↑/↓", "Navigate", "/", "Filter", "←/→", "Effort", "enter", "Select", "esc", "Go Back")
	}
	return paneKeyboardHelp(width, "↑/↓", "Navigate", "/", "Filter", "enter", "Select", "esc", "Go Back")
}

func (v *modelSetupPaneView) effortLayout() (string, string) {
	choices := v.reasoningChoices
	if len(choices) == 0 {
		choices = []domain.ReasoningEffort{domain.ReasoningDefault}
	}
	if len(choices) <= 1 {
		return "Effort    " + brandStyle.Render(reasoningpolicy.EffortLabel(choices[0])), ""
	}

	labels := make([]string, len(choices))
	slotWidth := 5
	for i, effort := range choices {
		labels[i] = reasoningpolicy.EffortLabel(effort)
		if width := textview.Width(labels[i]) + 2; width > slotWidth {
			slotWidth = width
		}
	}

	dots := make([]string, len(choices))
	styledLabels := make([]string, len(choices))
	for i, label := range labels {
		left := (slotWidth - 1) / 2
		right := slotWidth - left - 1
		dot := mutedStyle.Render("○")
		if i < v.reasoningIndex {
			dot = errorStyle.Render("●")
		} else if i == v.reasoningIndex {
			dot = errorStyle.Bold(true).Render("◉")
		}
		dots[i] = strings.Repeat(" ", left) + dot + strings.Repeat(" ", right)

		labelWidth := textview.Width(label)
		labelLeft := (slotWidth - labelWidth) / 2
		labelRight := slotWidth - labelLeft - labelWidth
		styled := mutedStyle.Render(label)
		if i == v.reasoningIndex {
			styled = errorStyle.Bold(true).Render(label)
		}
		styledLabels[i] = strings.Repeat(" ", labelLeft) + styled + strings.Repeat(" ", labelRight)
	}

	var trackBuilder strings.Builder
	for i, dot := range dots {
		if i > 0 {
			conn := mutedStyle.Render("──")
			if i <= v.reasoningIndex {
				conn = errorStyle.Render("━━")
			}
			trackBuilder.WriteString(conn)
		}
		trackBuilder.WriteString(dot)
	}
	labelRow := strings.Join(styledLabels, "  ")
	const effortPrefix = "Effort    "
	controlPrefix := effortPrefix + brandStyle.Render("◀") + " "
	labelPrefix := strings.Repeat(" ", textview.Width(effortPrefix)+2)
	return controlPrefix + trackBuilder.String() + " " + brandStyle.Render("▶"), labelPrefix + labelRow
}

func (v *modelSetupPaneView) effortRow() string {
	row, _ := v.effortLayout()
	return row
}

func (v *modelSetupPaneView) effortLabels() string {
	_, labels := v.effortLayout()
	return labels
}

func (v *modelSetupPaneView) selectionStatusText() string {
	md, ok := v.selectedRemoteModel()
	if !ok {
		return ""
	}
	status := modelpicker.DisplayName(md) + " · " + reasoningpolicy.EffortLabel(v.selectedReasoning())
	items := v.picker.VisibleItems()
	maxRows := modelSetupVisibleRows(v.layoutHeight)
	if len(items) > maxRows {
		start, end := paneWindow(len(items), v.picker.Index(), maxRows, layoutModeForHeight(v.layoutHeight))
		status = fmt.Sprintf("%d-%d of %d · %s", start+1, end, len(items), status)
	}
	return status
}

func (v *modelSetupPaneView) selectionStatus(width int) string {
	status := v.selectionStatusText()
	if status == "" {
		return ""
	}
	return paneRightStatus(width, status)
}

func (v *modelSetupPaneView) HandlePaneMsg(_ paneRenderContext, msg tea.Msg) paneKeyResult {
	if v == nil {
		return paneKeyResult{}
	}
	v.initPicker()
	if _, ok := msg.(list.FilterMatchesMsg); ok {
		updated, cmd := v.picker.Update(msg)
		v.picker = updated
		v.syncPickerProjection()
		v.resize(v.layoutWidth, v.layoutHeight)
		v.syncReasoningForSelection(v.reasoningPreference)
		return paneKeyResult{handled: true, cmd: cmd}
	}
	return paneKeyResult{}
}

func (v *modelSetupPaneView) HandlePaneKey(_ paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	v.initPicker()
	if v.picker.SettingFilter() {
		switch {
		case key.Matches(message, paneutil.Keys.Confirm):
			item, ok := v.picker.SelectedItem().(modelListItem)
			if ok {
				return paneKeyResult{
					handled: true,
					action: paneAction{
						kind:         paneActionApplyModelSetup,
						providerName: v.activeProviderName(),
						modelID:      item.model.ID,
						reasoning:    v.selectedReasoning(),
					},
				}
			}
			return paneKeyResult{handled: true}
		case key.Matches(message, paneutil.Keys.Up):
			v.picker.CursorUp()
			v.syncPickerProjection()
			v.syncReasoningForSelection(v.reasoningPreference)
			return paneKeyResult{handled: true}
		case key.Matches(message, paneutil.Keys.Down):
			v.picker.CursorDown()
			v.syncPickerProjection()
			v.syncReasoningForSelection(v.reasoningPreference)
			return paneKeyResult{handled: true}
		case key.Matches(message, modelSetupKeys.Escape):
			v.picker.ResetFilter()
			v.syncPickerProjection()
			v.resize(v.layoutWidth, v.layoutHeight)
			v.syncReasoningForSelection(v.reasoningPreference)
			return paneKeyResult{handled: true}
		default:
			updated, cmd := v.picker.Update(message)
			v.picker = updated
			v.syncPickerProjection()
			v.resize(v.layoutWidth, v.layoutHeight)
			v.syncReasoningForSelection(v.reasoningPreference)
			return paneKeyResult{handled: true, cmd: cmd}
		}
	}
	switch {
	case key.Matches(message, modelSetupKeys.Filter):
		v.picker.SetFilterText("")
		v.picker.SetFilterState(list.Filtering)
		v.syncPickerProjection()
		v.resize(v.layoutWidth, v.layoutHeight)
		return paneKeyResult{handled: true}
	case key.Matches(message, modelSetupKeys.ClearFilter):
		v.picker.ResetFilter()
		v.syncPickerProjection()
		v.resize(v.layoutWidth, v.layoutHeight)
		v.syncReasoningForSelection(v.reasoningPreference)
		return paneKeyResult{handled: true}
	case key.Matches(message, modelSetupKeys.ReasoningLeft):
		v.moveReasoning(-1)
		return paneKeyResult{handled: true}
	case key.Matches(message, modelSetupKeys.ReasoningRight):
		v.moveReasoning(1)
		return paneKeyResult{handled: true}
	case key.Matches(message, modelSetupKeys.Escape):
		if v.picker.IsFiltered() {
			v.picker.ResetFilter()
			v.syncPickerProjection()
			v.resize(v.layoutWidth, v.layoutHeight)
			v.syncReasoningForSelection(v.reasoningPreference)
			return paneKeyResult{handled: true}
		}
		v.cancelFetch()
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: modelSetupViewID}}
	case key.Matches(message, modelSetupKeys.Quit):
		v.cancelFetch()
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: modelSetupViewID}}
	case key.Matches(message, modelSetupKeys.Providers):
		v.cancelFetch()
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionOpenProviderSelect}}
	case key.Matches(message, modelSetupKeys.AddProvider):
		v.cancelFetch()
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionOpenProviderEditor}}
	case key.Matches(message, modelSetupKeys.Reload):
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionReloadModels, runSlash: true}}
	case key.Matches(message, paneutil.Keys.Nav):
		updated, cmd := v.picker.Update(message)
		v.picker = updated
		v.syncPickerProjection()
		v.syncReasoningForSelection(v.reasoningPreference)
		return paneKeyResult{handled: true, cmd: cmd}
	case message.Text >= "1" && message.Text <= "9":
		items := v.picker.VisibleItems()
		pageOffset := v.picker.Paginator.Page * v.picker.Paginator.PerPage
		targetIdx := int(message.Text[0]-'1') + pageOffset
		if targetIdx >= 0 && targetIdx < len(items) {
			item, ok := items[targetIdx].(modelListItem)
			if !ok {
				return paneKeyResult{handled: true}
			}
			reasoning := modelsetup.CompatibleReasoning(v.activeProviderName(), item.model, v.reasoningPreference)
			if targetIdx == v.picker.Index() {
				reasoning = v.selectedReasoning()
			}
			return paneKeyResult{handled: true, action: paneAction{kind: paneActionApplyModelSetup, providerName: v.activeProviderName(), modelID: item.model.ID, reasoning: reasoning}}
		}
		return paneKeyResult{handled: true}
	case key.Matches(message, paneutil.Keys.Confirm):
		item, ok := v.picker.SelectedItem().(modelListItem)
		if !ok {
			return paneKeyResult{handled: true}
		}
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionApplyModelSetup, providerName: v.activeProviderName(), modelID: item.model.ID, reasoning: v.selectedReasoning()}}
	default:
		return paneKeyResult{}
	}
}

func persistModelSetupCmd(providers app.Providers, operationID asyncOperationID, gate *asyncOperationGate, providerName, modelID string, reasoning domain.ReasoningEffort, unverified bool) tea.Cmd {
	return func() tea.Msg {
		if gate != nil && !gate.current(operationID) {
			return modelSetupAppliedMsg{operationID: operationID, providerName: providerName, modelID: modelID, reasoning: reasoning, unverified: unverified, err: errStaleConfigMutation}
		}
		err := providerdomain.SelectModel(providers, providerName, modelID)
		return modelSetupAppliedMsg{operationID: operationID, providerName: providerName, modelID: modelID, reasoning: reasoning, unverified: unverified, err: err}
	}
}

func (v *modelSetupPaneView) beginFetch(parent context.Context, models app.Models, providerName string, cfg modelconfig.Provider, timeouts ...time.Duration) tea.Cmd {
	discoveryTimeout := runtimepolicy.ModelDiscoveryTimeout
	if len(timeouts) > 0 && timeouts[0] > 0 {
		discoveryTimeout = timeouts[0]
	}
	v.cancelFetch()
	if parent == nil {
		v.fetchRequestID = 0
		v.loading = false
		v.err = errMissingRuntimeContext
		return nil
	}
	ctx, cancel := context.WithCancel(parent)
	v.fetchCancel = cancel
	v.fetchRequestID = nextAsyncOperationID()
	v.loading = true
	v.err = nil
	v.models = nil
	v.allModels = nil
	v.picker.GoToStart()
	return fetchProviderModelsCmd(models, providerFetchRequest{ctx: ctx, requestID: v.fetchRequestID, providerName: providerName, providerType: cfg.Type, baseURL: cfg.BaseURL, apiKey: cfg.APIKey, discoveryTimeout: discoveryTimeout})
}

func (v *modelSetupPaneView) cancelFetch() {
	if v == nil || v.fetchCancel == nil {
		return
	}
	v.fetchCancel()
	v.fetchCancel = nil
}

func (v *modelSetupPaneView) loadProvider(m *bubbleModel, force bool) tea.Cmd {
	if v == nil || m == nil {
		return nil
	}
	providerName := v.activeProviderName()
	v.cancelFetch()
	v.loading = false
	v.err = nil
	v.missingAuth = false
	v.unconfigured = false
	cfg, configured := m.providers[catalogcache.NormalizeProviderKey(providerName)]
	if !force {
		if models, ok := m.modelCatalogs.FreshModels(providerName, time.Now(), m.runtimeConfig.ModelCatalogTTL); ok {
			v.setModels(models, m.activeProvider, m.activeModel)
			v.syncReasoningForSelection(v.reasoningPreference)
			return nil
		}
	}
	if configured {
		if modelconfig.ProviderHasUsableAuth(providerName, cfg.BaseURL, cfg.APIKey) {
			return v.beginFetch(m.ctx, m.application.Models, providerName, cfg, m.runtimeConfig.ModelDiscoveryTimeout)
		}
		v.missingAuth = true
	} else {
		v.unconfigured = true
	}
	v.setModels(nil, m.activeProvider, m.activeModel)
	v.syncReasoningForSelection(v.reasoningPreference)
	return nil
}

func (m *bubbleModel) openModelSetupPane() tea.Cmd {
	if m == nil || m.panes.bottom.has(modelSetupViewID) {
		return nil
	}
	view := newModelSetupPaneView(m)
	m.panes.bottom.push(view)
	m.requestRelayout()
	return view.loadProvider(m, false)
}

func (m *bubbleModel) toggleModelSetupPane() tea.Cmd {
	if m.panes.bottom.has(modelSetupViewID) {
		if view, ok := m.panes.bottom.find(modelSetupViewID).(*modelSetupPaneView); ok {
			view.cancelFetch()
		}
		m.panes.bottom.remove(modelSetupViewID)
		m.requestRelayout()
		return nil
	}
	return m.openModelSetupPane()
}
