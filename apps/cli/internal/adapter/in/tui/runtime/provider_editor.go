package runtime

import (
	"context"
	"fmt"
	"image/color"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/modelpicker"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/paneutil"
	providerdomain "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/provider"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/reasoningpolicy"
	panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"
	providerpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/provider"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/base/runtimepolicy"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelcatalog"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
)

const providerViewID = "provider-editor"

type providerPaneState int

const (
	providerStateInput providerPaneState = iota
	providerStateFetching
	providerStateSelectModel
	providerStateConfirmOverwrite
	providerStateSaving
	providerStateSaveError
	providerStateError
)

type providerField = providerdomain.Field

const (
	providerFieldName     = providerdomain.FieldName
	providerFieldEndpoint = providerdomain.FieldEndpoint
	providerFieldAPIKey   = providerdomain.FieldAPIKey
	providerFieldCount    = providerdomain.FieldCount
)

const maxProviderSelectRows = 7

type providerPaneView struct {
	state          providerPaneState
	providerType   string
	focusIndex     int
	isEditing      bool
	originalName   string
	presetID       string
	requiresAPIKey bool
	nameInput      textinput.Model
	endpointInput  textinput.Model
	apiKeyInput    textinput.Model
	models         []modelcatalog.RemoteModel
	modelPicker    list.Model
	modelPickerSet bool
	errorMessage   string
	fieldErrors    [providerFieldCount]string
	fetchRequestID asyncOperationID
	fetchCancel    context.CancelFunc
	selectedModel  string
	activateOnSave bool
}

func newProviderPaneView() *providerPaneView {
	return newProviderPaneViewWithPreset("")
}

func newProviderPaneViewWithConfig(cfg modelconfig.Provider) *providerPaneView {
	pv := newProviderPaneViewWithPreset(cfg.Name)
	pv.isEditing = true
	pv.originalName = strings.TrimSpace(cfg.Name)
	if strings.TrimSpace(cfg.Type) != "" {
		pv.providerType = strings.ToLower(strings.TrimSpace(cfg.Type))
	}
	if cfg.Name != "" {
		pv.nameInput.SetValue(cfg.Name)
	}
	if cfg.BaseURL != "" {
		pv.endpointInput.SetValue(cfg.BaseURL)
	}
	if cfg.APIKey != "" {
		pv.apiKeyInput.SetValue(cfg.APIKey)
	}
	if pv.presetID == "" && modelconfig.ProviderHasUsableAuth(cfg.Name, cfg.BaseURL, cfg.APIKey) && strings.TrimSpace(cfg.APIKey) == "" {
		pv.requiresAPIKey = false
	}
	return pv
}

func newProviderPaneViewWithPreset(preset string) *providerPaneView {
	draft := providerdomain.NewEditorDraft(preset)
	nameIn := textinput.New()
	nameIn.Prompt = ""
	nameIn.Placeholder = "provider name…"
	if draft.Name != "" {
		nameIn.SetValue(draft.Name)
	}
	nameIn.CharLimit = 64
	endpointIn := textinput.New()
	endpointIn.Prompt = ""
	endpointIn.Placeholder = "https://api.example.com/v1"
	if draft.Endpoint != "" {
		endpointIn.SetValue(draft.Endpoint)
	}
	endpointIn.CharLimit = 2048
	keyIn := textinput.New()
	keyIn.Prompt = ""
	keyIn.Placeholder = draft.KeyPlaceholder
	keyIn.EchoMode = textinput.EchoPassword
	keyIn.EchoCharacter = '•'
	keyIn.CharLimit = 4096
	pv := &providerPaneView{
		state: providerStateInput, focusIndex: int(draft.FocusField), presetID: draft.PresetID,
		providerType: draft.ProviderType, requiresAPIKey: draft.RequiresAPIKey,
		nameInput: nameIn, endpointInput: endpointIn, apiKeyInput: keyIn,
		activateOnSave: true,
	}
	pv.syncInputFocus()
	pv.resize(defaultBubbleWidth, defaultBubbleHeight)
	return pv
}

func (*providerPaneView) ID() string {
	return providerViewID
}

func (*providerPaneView) PresentationMode() panePresentationMode {
	return paneBlocking
}

func (v *providerPaneView) applyPreset(preset string) {
	preset = providerdomain.NormalizePresetID(preset)
	if p := modelconfig.LookupPreset(preset); p != nil {
		previousName := strings.TrimSpace(v.nameInput.Value())
		v.nameInput.SetValue(p.ID)
		v.endpointInput.SetValue(p.BaseURL)
		if !strings.EqualFold(previousName, p.ID) {
			v.apiKeyInput.SetValue("")
		}
		v.apiKeyInput.Placeholder = providerdomain.KeyPlaceholder(*p)
		v.presetID = p.ID
		v.requiresAPIKey = p.RequiresKey
		v.providerType = string(p.Protocol)
		v.clearValidation()
		v.focusIndex = int(providerFieldAPIKey)
		v.syncInputFocus()
	}
}

func (v *providerPaneView) protocolLabel() string {
	return providerdomain.ProtocolLabel(v.providerType, v.presetID)
}

func (v *providerPaneView) clearValidation() {
	v.fieldErrors = [providerFieldCount]string{}
	v.errorMessage = ""
}

func (v *providerPaneView) clearFieldError(field providerField) {
	if field >= 0 && field < providerFieldCount {
		v.fieldErrors[field] = ""
	}
}

func (v *providerPaneView) validateDraft() bool {
	v.clearValidation()
	validation := providerdomain.Validate(v.nameInput.Value(), v.endpointInput.Value(), v.apiKeyInput.Value(), v.requiresAPIKey)
	v.fieldErrors = validation.Errors
	if !validation.Valid {
		v.focusIndex = int(validation.FirstError)
		v.syncInputFocus()
		return false
	}
	v.nameInput.SetValue(validation.Name)
	v.endpointInput.SetValue(validation.Endpoint)
	v.apiKeyInput.SetValue(validation.APIKey)
	return true
}

func (v *providerPaneView) hasNameConflict(ctx paneRenderContext) bool {
	return providerdomain.HasNameConflict(ctx.providers, v.nameInput.Value(), v.originalName)
}

func (v *providerPaneView) setFetchedModels(models []modelcatalog.RemoteModel) {
	v.models = append([]modelcatalog.RemoteModel(nil), models...)
	v.modelPickerSet = false
	v.ensureModelPicker()
}

var providerEditorKeys = struct {
	NextField, PreviousField        key.Binding
	Protonman, OpenCode, OpenCodeGo key.Binding
}{
	NextField:     key.NewBinding(key.WithKeys("tab", "down")),
	PreviousField: key.NewBinding(key.WithKeys("shift+tab", "up")),
	Protonman:     key.NewBinding(key.WithKeys("alt+1", "alt+p")),
	OpenCode:      key.NewBinding(key.WithKeys("alt+2", "alt+o")),
	OpenCodeGo:    key.NewBinding(key.WithKeys("alt+3", "alt+g")),
}

func (v *providerPaneView) HandlePaneKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	switch v.state {
	case providerStateFetching:
		if key.Matches(message, paneutil.Keys.Escape) {
			v.cancelFetch()
			return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: providerViewID}}
		}
		return paneKeyResult{handled: true}
	case providerStateSelectModel:
		return v.handleModelSelectKey(ctx, message)
	case providerStateSaving:
		return paneKeyResult{handled: true}
	case providerStateSaveError:
		return v.handleSaveErrorKey(message)
	case providerStateConfirmOverwrite:
		return v.handleOverwriteKey(message)
	case providerStateError:
		return v.handleProviderErrorKey(message)
	default:
		return v.handleInputKey(ctx, message)
	}
}

func (v *providerPaneView) HandlePanePaste(_ paneRenderContext, message tea.PasteMsg) paneKeyResult {
	if v.state != providerStateInput {
		return paneKeyResult{}
	}
	clean := tea.PasteMsg{Content: strings.TrimSpace(message.Content)}
	if clean.Content == "" {
		return paneKeyResult{handled: true}
	}
	cmd := v.updateFocusedInput(clean)
	return paneKeyResult{handled: true, cmd: cmd}
}

func (v *providerPaneView) HandlePaneMsg(_ paneRenderContext, msg tea.Msg) paneKeyResult {
	if v.state != providerStateInput {
		return paneKeyResult{}
	}
	cmd := v.updateFocusedInput(msg)
	return paneKeyResult{handled: true, cmd: cmd}
}

func (v *providerPaneView) syncInputFocus() {
	v.nameInput.Blur()
	v.endpointInput.Blur()
	v.apiKeyInput.Blur()
	switch v.focusIndex {
	case 0:
		v.nameInput.Focus()
	case 1:
		v.endpointInput.Focus()
	case 2:
		v.apiKeyInput.Focus()
	}
}

func (v *providerPaneView) handleModelSelectKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	v.ensureModelPicker()
	switch {
	case key.Matches(message, paneutil.Keys.Escape):
		v.state = providerStateInput
		v.focusIndex = int(providerFieldAPIKey)
		v.syncInputFocus()
		return paneKeyResult{handled: true}
	case message.Text >= "1" && message.Text <= "9":
		if idx, ok := paneutil.WindowIndex(len(v.models), v.modelPicker.Index(), maxProviderSelectRows, layoutModeForHeight(ctx.height), message.Text); ok {
			v.modelPicker.Select(idx)
		}
		return paneKeyResult{handled: true}
	case key.Matches(message, paneutil.Keys.Confirm):
		item, ok := v.modelPicker.SelectedItem().(providerEditorModelItem)
		if !ok {
			return paneKeyResult{handled: true}
		}
		v.selectedModel = item.model.ID
		v.state = providerStateSaving
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionProviderSave, providerSave: v.providerSaveRequest(item.model.ID)}}
	case key.Matches(message, paneutil.Keys.Nav):
		updated, cmd := v.modelPicker.Update(message)
		v.modelPicker = updated
		return paneKeyResult{handled: true, cmd: cmd}
	default:
		return paneKeyResult{handled: true}
	}
}

func (v *providerPaneView) handleSaveErrorKey(message tea.KeyPressMsg) paneKeyResult {
	switch {
	case key.Matches(message, paneutil.Keys.Confirm):
		v.state = providerStateSaving
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionProviderSave, providerSave: v.providerSaveRequest(v.selectedModel)}}
	case key.Matches(message, paneutil.Keys.Escape):
		v.state = providerStateSelectModel
		v.errorMessage = ""
		return paneKeyResult{handled: true}
	default:
		return paneKeyResult{handled: true}
	}
}

func (v *providerPaneView) handleOverwriteKey(message tea.KeyPressMsg) paneKeyResult {
	switch {
	case key.Matches(message, paneutil.Keys.Confirm):
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionProviderFetch}}
	case key.Matches(message, paneutil.Keys.Escape):
		v.state = providerStateInput
		v.focusIndex = int(providerFieldName)
		v.syncInputFocus()
		return paneKeyResult{handled: true}
	default:
		return paneKeyResult{handled: true}
	}
}

func (v *providerPaneView) handleProviderErrorKey(message tea.KeyPressMsg) paneKeyResult {
	if key.Matches(message, paneutil.Keys.Confirm, paneutil.Keys.Escape) {
		v.state = providerStateInput
		v.clearValidation()
		v.focusIndex = int(providerFieldAPIKey)
		v.syncInputFocus()
	}
	return paneKeyResult{handled: true}
}

func (v *providerPaneView) handleInputKey(ctx paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	switch {
	case key.Matches(message, paneutil.Keys.Escape):
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionClose, paneID: providerViewID}}
	case key.Matches(message, providerEditorKeys.Protonman) && !v.isEditing:
		v.applyPreset(modelconfig.DefaultProtonmanName)
		return paneKeyResult{handled: true}
	case key.Matches(message, providerEditorKeys.OpenCode) && !v.isEditing:
		v.applyPreset(modelconfig.DefaultOpenCodeName)
		return paneKeyResult{handled: true}
	case key.Matches(message, providerEditorKeys.OpenCodeGo) && !v.isEditing:
		v.applyPreset(modelconfig.DefaultOpenCodeGoName)
		return paneKeyResult{handled: true}
	case key.Matches(message, providerEditorKeys.NextField):
		v.focusIndex = (v.focusIndex + 1) % 3
		v.syncInputFocus()
		return paneKeyResult{handled: true}
	case key.Matches(message, providerEditorKeys.PreviousField):
		v.focusIndex = (v.focusIndex + 2) % 3
		v.syncInputFocus()
		return paneKeyResult{handled: true}
	case key.Matches(message, paneutil.Keys.Confirm):
		if !v.validateDraft() {
			return paneKeyResult{handled: true}
		}
		if v.hasNameConflict(ctx) {
			v.state = providerStateConfirmOverwrite
			return paneKeyResult{handled: true}
		}
		return paneKeyResult{handled: true, action: paneAction{kind: paneActionProviderFetch}}
	default:
		return paneKeyResult{handled: true, cmd: v.updateFocusedInput(message)}
	}
}

func (v *providerPaneView) updateFocusedInput(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	switch v.focusIndex {
	case int(providerFieldName):
		v.clearFieldError(providerFieldName)
		v.nameInput, cmd = v.nameInput.Update(msg)
		if err, ok := msg.(error); ok && err != nil {
			v.fieldErrors[providerFieldName] = "clipboard unavailable"
		} else if v.nameInput.Err != nil {
			v.fieldErrors[providerFieldName] = "clipboard unavailable"
			v.nameInput.Err = nil
		}
	case int(providerFieldEndpoint):
		v.clearFieldError(providerFieldEndpoint)
		v.endpointInput, cmd = v.endpointInput.Update(msg)
		if err, ok := msg.(error); ok && err != nil {
			v.fieldErrors[providerFieldEndpoint] = "clipboard unavailable"
		} else if v.endpointInput.Err != nil {
			v.fieldErrors[providerFieldEndpoint] = "clipboard unavailable"
			v.endpointInput.Err = nil
		}
	case int(providerFieldAPIKey):
		v.clearFieldError(providerFieldAPIKey)
		v.apiKeyInput, cmd = v.apiKeyInput.Update(msg)
		if strings.ContainsAny(v.apiKeyInput.Value(), " \t\r\n") {
			cleaned := strings.Map(func(r rune) rune {
				if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
					return -1
				}
				return r
			}, v.apiKeyInput.Value())
			v.apiKeyInput.SetValue(cleaned)
		}
		if err, ok := msg.(error); ok && err != nil {
			v.fieldErrors[providerFieldAPIKey] = "clipboard unavailable (use terminal paste: Ctrl+Shift+V)"
		} else if v.apiKeyInput.Err != nil {
			v.fieldErrors[providerFieldAPIKey] = "clipboard unavailable (use terminal paste: Ctrl+Shift+V)"
			v.apiKeyInput.Err = nil
		}
	}
	return cmd
}

type modelsFetchedMsg struct {
	providerName string
	baseURL      string
	apiKey       string
	models       []modelcatalog.RemoteModel
	requestID    asyncOperationID
	err          error
}

type providerSavedMsg struct {
	operationID  asyncOperationID
	providerName string
	providerType string
	previousName string
	baseURL      string
	apiKey       string
	modelID      string
	activated    bool
	err          error
}

type providerFetchRequest struct {
	ctx              context.Context
	requestID        asyncOperationID
	providerName     string
	providerType     string
	baseURL          string
	apiKey           string
	discoveryTimeout time.Duration
}

func (v *providerPaneView) beginFetch(parent context.Context, models app.Models, timeouts ...time.Duration) tea.Cmd {
	discoveryTimeout := runtimepolicy.ModelDiscoveryTimeout
	if len(timeouts) > 0 && timeouts[0] > 0 {
		discoveryTimeout = timeouts[0]
	}
	if v.fetchCancel != nil {
		v.fetchCancel()
	}
	if parent == nil {
		v.fetchRequestID = 0
		v.state = providerStateError
		v.errorMessage = errMissingRuntimeContext.Error()
		return nil
	}
	ctx, cancel := context.WithCancel(parent)
	v.fetchCancel = cancel
	v.fetchRequestID = nextAsyncOperationID()
	v.state = providerStateFetching
	return fetchProviderModelsCmd(models, providerFetchRequest{
		ctx:              ctx,
		requestID:        v.fetchRequestID,
		providerName:     strings.TrimSpace(v.nameInput.Value()),
		providerType:     v.providerType,
		baseURL:          strings.TrimSpace(v.endpointInput.Value()),
		apiKey:           strings.TrimSpace(v.apiKeyInput.Value()),
		discoveryTimeout: discoveryTimeout,
	})
}

func (v *providerPaneView) cancelFetch() {
	if v.fetchCancel == nil {
		return
	}
	v.fetchCancel()
	v.fetchCancel = nil
}

func fetchProviderModelsCmd(models app.Models, request providerFetchRequest) tea.Cmd {
	return func() tea.Msg {
		discovered, err := providerdomain.Discover(request.ctx, models, providerdomain.FetchRequest{
			ProviderName: request.providerName,
			ProviderType: request.providerType,
			BaseURL:      request.baseURL,
			APIKey:       request.apiKey,
			Timeout:      request.discoveryTimeout,
		})
		return modelsFetchedMsg{
			providerName: request.providerName,
			baseURL:      request.baseURL,
			apiKey:       request.apiKey,
			models:       discovered,
			requestID:    request.requestID,
			err:          err,
		}
	}
}

type providerSaveRequest struct {
	providerName string
	providerType string
	previousName string
	baseURL      string
	apiKey       string
	defaultModel string
	activate     bool
}

func saveProviderCmd(providers app.Providers, operationID asyncOperationID, gate *asyncOperationGate, request providerSaveRequest) tea.Cmd {
	return func() tea.Msg {
		if !gate.current(operationID) {
			return providerSavedMsg{operationID: operationID, err: errStaleConfigMutation}
		}
		err := providerdomain.Save(providers, providerdomain.SaveRequest{
			ProviderName: request.providerName,
			ProviderType: request.providerType,
			PreviousName: request.previousName,
			BaseURL:      request.baseURL,
			APIKey:       request.apiKey,
			DefaultModel: request.defaultModel,
			Activate:     request.activate,
		})
		return providerSavedMsg{
			operationID:  operationID,
			providerName: request.providerName,
			providerType: request.providerType,
			previousName: request.previousName,
			baseURL:      request.baseURL,
			apiKey:       request.apiKey,
			modelID:      request.defaultModel,
			activated:    request.activate,
			err:          err,
		}
	}
}

func (v *providerPaneView) providerSaveRequest(modelID string) providerSaveRequest {
	return providerSaveRequest{
		providerName: strings.TrimSpace(v.nameInput.Value()),
		providerType: v.providerType,
		previousName: v.originalName,
		baseURL:      strings.TrimSpace(v.endpointInput.Value()),
		apiKey:       strings.TrimSpace(v.apiKeyInput.Value()),
		defaultModel: modelID,
		activate:     v.activateOnSave,
	}
}

type lazyProviderEditorDescription struct {
	once         sync.Once
	providerName string
	model        modelcatalog.RemoteModel
	description  string
}

func (l *lazyProviderEditorDescription) get() string {
	if l == nil {
		return ""
	}
	l.once.Do(func() {
		resolved := modelcatalog.ResolveRemoteMetadata(l.providerName, l.model)
		parts := make([]string, 0, 4)
		if modelcatalog.IsFreeModel(l.model.ID) {
			parts = append(parts, "free")
		}
		if limits := modelpicker.FormatTokenLimits(resolved.Profile.ContextWindow, resolved.Profile.MaxInputTokens, resolved.Profile.MaxOutputTokens); limits != "" {
			parts = append(parts, limits)
		}
		if len(resolved.Features) > 0 {
			parts = append(parts, strings.Join(resolved.Features, ", "))
		}
		if reasoning := reasoningpolicy.SummaryForProfile(resolved.Profile, false); reasoning != "" {
			parts = append(parts, reasoning)
		}
		l.description = strings.Join(parts, " · ")
	})
	return l.description
}

type providerEditorModelItem struct {
	model       modelcatalog.RemoteModel
	title       string
	description string
	lazy        *lazyProviderEditorDescription
}

func (i providerEditorModelItem) FilterValue() string { return i.title + " " + i.Description() }
func (i providerEditorModelItem) Title() string       { return i.title }
func (i providerEditorModelItem) Description() string {
	if i.lazy != nil {
		return i.lazy.get()
	}
	return i.description
}

func providerEditorListItems(v *providerPaneView) []list.Item {
	if v == nil {
		return nil
	}
	models := v.models
	items := make([]list.Item, 0, len(models))
	providerName := strings.TrimSpace(v.nameInput.Value())
	for _, md := range models {
		title := strings.TrimSpace(md.ID)
		if name := strings.TrimSpace(md.Name); name != "" && !strings.EqualFold(name, title) {
			if title == "" {
				title = name
			} else {
				title = fmt.Sprintf("%s (%s)", name, title)
			}
		}
		items = append(items, providerEditorModelItem{
			model: md,
			title: title,
			lazy:  &lazyProviderEditorDescription{providerName: providerName, model: md},
		})
	}
	return items
}

func (v *providerPaneView) ensureModelPicker() {
	if v == nil {
		return
	}
	items := providerEditorListItems(v)
	if !v.modelPickerSet {
		v.modelPicker = paneutil.NewMinimalList(items, paneutil.NoopDelegate{}, panecommon.PaneContentWidth(defaultBubbleWidth), maxProviderSelectRows)
		v.modelPicker.SetFilteringEnabled(false)
		v.modelPicker.SetStatusBarItemName("model", "models")
		v.modelPicker.InfiniteScrolling = true
		v.modelPickerSet = true
	} else {
		_ = v.modelPicker.SetItems(items)
	}
}

func (v *providerPaneView) Render(ctx paneRenderContext) string {
	if v.state == providerStateSelectModel {
		items := v.modelPicker.VisibleItems()
		start, end := paneWindow(len(items), v.modelPicker.Index(), maxProviderSelectRows, layoutModeForHeight(ctx.height))
		listRows := make([]string, 0, end-start)
		for index := start; index < end; index++ {
			item, ok := items[index].(providerEditorModelItem)
			if !ok {
				continue
			}
			prefix := "  "
			style := bodyStyle
			if index == v.modelPicker.Index() {
				prefix = brandStyle.Render(glyphPrompt)
				style = bodyStyle.Bold(true)
			}
			listRows = append(listRows, prefix+style.Render(truncateWithEllipsis(item.title, max(1, providerModalContentWidth(ctx)-4))))
		}
		help := paneKeyboardHelp(providerModalContentWidth(ctx), "↑/↓", "Navigate", "enter", "Select", "esc", "Go Back")
		status := ""
		if item, ok := v.modelPicker.SelectedItem().(providerEditorModelItem); ok {
			status = item.title
		}
		if len(items) > end-start {
			if status != "" {
				status = fmt.Sprintf("%d-%d of %d · %s", start+1, end, len(items), status)
			} else {
				status = fmt.Sprintf("%d-%d of %d", start+1, end, len(items))
			}
		}
		title := "Select Model"
		return renderProviderModal(ctx, accentAssistant, settingsSection(title, listRows, help, status, providerModalContentWidth(ctx)))
	}
	rows, tone := providerpane.ProviderEditorRows(providerEditorSnapshot(ctx, v))
	help := providerEditorKeyboardHelp(providerModalContentWidth(ctx), v.state, v.isEditing, v.activateOnSave)
	if help != "" {
		rows = appendPaneGroup(rows, help)
	}
	status := ""
	if v.isEditing && !v.activateOnSave && v.state == providerStateInput {
		status = "active stays"
	}
	if status != "" {
		rows = append(rows, paneRightStatus(providerModalContentWidth(ctx), status))
	}
	return renderProviderModal(ctx, paneToneColor(tone), rows)
}

func providerEditorKeyboardHelp(width int, state providerPaneState, editing, activateOnSave bool) string {
	switch state {
	case providerStateFetching:
		return settingsActionFooter(width, "", settingsActionItem{key: "esc", label: "Cancel"})
	case providerStateConfirmOverwrite:
		return settingsActionFooter(width, "", settingsActionItem{key: "esc", label: "Go Back"}, settingsActionItem{key: "enter", label: "Overwrite", primary: true})
	case providerStateSaveError:
		return settingsActionFooter(width, "", settingsActionItem{key: "esc", label: "Go Back"}, settingsActionItem{key: "enter", label: "Retry", primary: true})
	case providerStateError:
		return settingsActionFooter(width, "", settingsActionItem{key: "enter/esc", label: "Go Back", primary: true})
	case providerStateSaving:
		return ""
	default:
		action := "Connect"
		if editing && !activateOnSave {
			action = "Save"
		}
		return settingsActionFooter(width, "tab fields", settingsActionItem{key: "esc", label: "Go Back"}, settingsActionItem{key: "enter", label: action, primary: true})
	}
}

func (v *providerPaneView) resizeInputs(width, height int) {
	inputWidth := max(1, settingsCardInnerWidthForSize(width, height)-2)
	if panecommon.ModeForSize(width, height) == panecommon.LayoutNormal {
		inputWidth = max(12, inputWidth-25)
	}
	v.nameInput.SetWidth(inputWidth)
	v.endpointInput.SetWidth(inputWidth)
	v.apiKeyInput.SetWidth(inputWidth)
}

func (v *providerPaneView) resize(width, height int) {
	if v == nil {
		return
	}
	v.resizeInputs(width, height)
	if v.state != providerStateSelectModel {
		return
	}
	v.ensureModelPicker()
	visibleRows := maxProviderSelectRows
	switch layoutModeForHeight(height) {
	case layoutTiny:
		visibleRows = 2
	case layoutCompact:
		visibleRows = 4
	}
	v.modelPicker.SetSize(panecommon.PaneContentWidth(width), visibleRows)
}

func providerEditorSnapshot(ctx paneRenderContext, v *providerPaneView) providerpane.ProviderEditorSnapshot {
	if v == nil {
		return providerpane.ProviderEditorSnapshot{}
	}
	fieldErrors := [3]string{v.fieldErrors[providerFieldName], v.fieldErrors[providerFieldEndpoint], v.fieldErrors[providerFieldAPIKey]}
	return providerpane.ProviderEditorSnapshot{Width: ctx.width, Height: ctx.height, State: providerEditorPaneState(v.state), Name: v.nameInput.Value(), Endpoint: v.endpointInput.Value(), Spinner: ctx.spinner, UserConfigPath: app.DefaultDisplayPaths().UserConfig, ErrorMessage: v.errorMessage, IsEditing: v.isEditing, ActivateOnSave: v.activateOnSave, ProviderType: v.providerType, ProtocolLabel: v.protocolLabel(), RequiresAPIKey: v.requiresAPIKey, FocusField: v.focusIndex, NameInput: v.nameInput.View(), EndpointInput: v.endpointInput.View(), APIKeyInput: v.apiKeyInput.View(), FieldErrors: fieldErrors}
}

func providerEditorPaneState(state providerPaneState) providerpane.ProviderEditorState {
	switch state {
	case providerStateFetching:
		return providerpane.ProviderEditorFetching
	case providerStateConfirmOverwrite:
		return providerpane.ProviderEditorConfirmOverwrite
	case providerStateSaving:
		return providerpane.ProviderEditorSaving
	case providerStateSaveError:
		return providerpane.ProviderEditorSaveError
	case providerStateError:
		return providerpane.ProviderEditorError
	default:
		return providerpane.ProviderEditorInput
	}
}

func renderProviderModal(ctx paneRenderContext, border color.Color, rows []string) string {
	return renderWideSettingsCard(ctx, border, rows)
}

func providerModalContentWidth(ctx paneRenderContext) int {
	return wideSettingsCardInnerWidth(ctx)
}
