package runtime

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"context"
	"errors"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelprofile"
	domain "github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"strings"
	"testing"
)

func TestProviderSelectViewLaunchViaSlashCommand(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = map[string]config.ProviderConfig{"opencode": {Name: "opencode", BaseURL: model.DefaultOpenCodeEndpoint, Type: "openai"}, "protonman": {Name: "protonman", BaseURL: "https://api.protonman.dev/v1", APIKey: "pm-test-key", Type: "openai"}}
	bModel.activeProvider = "protonman"
	bModel.executeCommand("/provider")
	if !bModel.panes.bottom.has(providerSelectViewID) {
		t.Fatal("expected provider select modal open after /provider")
	}
	view := bModel.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
	if len(view.items) != 4 {
		t.Fatalf("expected 4 items in hub, got %d", len(view.items))
	}
	if view.items[view.picker.Index()].name != "protonman" {
		t.Fatalf("expected active provider 'protonman' focused, got %s", view.items[view.picker.Index()].name)
	}
	rendered := bModel.View().Content
	if !strings.Contains(rendered, "Providers") {
		t.Fatalf("expected provider title in view, got:\n%s", rendered)
	}
	for _, want := range []string{"Protonman", "(current)", "↑/↓", "navigate", "enter", "select"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected provider reference element %q in view, got:\n%s", want, rendered)
		}
	}
	updated, _ := bModel.Update(testKey(tea.KeyEsc))
	bModel = updated.(*bubbleModel)
	if bModel.panes.bottom.has(providerSelectViewID) {
		t.Fatal("expected provider select modal closed after Esc")
	}
	bModel.executeCommand("/provider select")
	if !bModel.panes.bottom.has(providerSelectViewID) {
		t.Fatal("expected provider select modal open after /provider select")
	}
	bModel.panes.bottom.remove(providerSelectViewID)
	bModel.providers = make(map[string]config.ProviderConfig)
	bModel.executeCommand("/provider")
	if !bModel.panes.bottom.has(providerSelectViewID) {
		t.Fatal("expected provider hub open with presets even when no providers configured")
	}
	viewEmpty := bModel.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
	if len(viewEmpty.items) < 4 {
		t.Fatalf("expected at least 4 presets, got %d", len(viewEmpty.items))
	}
}

func TestProviderSelectViewNavigationAndConfirm(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("PROTONMAN_HOME", tempHome)
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = map[string]config.ProviderConfig{"opencode": {Name: "opencode", BaseURL: model.DefaultOpenCodeEndpoint, Type: "openai"}, "protonman": {Name: "protonman", BaseURL: "https://api.protonman.dev/v1", APIKey: "pm-test-key", Type: "openai"}}
	bModel.activeProvider = "protonman"
	bModel.executeCommand("/provider")
	view := bModel.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
	if view.picker.Index() != 1 {
		t.Fatalf("expected initial index 1, got %d", view.picker.Index())
	}
	updated, _ := bModel.Update(testKey(tea.KeyUp))
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
	if view.picker.Index() != 0 {
		t.Fatalf("expected index 0 after Up, got %d", view.picker.Index())
	}
	updated, _ = bModel.Update(testKey(tea.KeyDown))
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
	if view.picker.Index() != 1 {
		t.Fatalf("expected index 1 after Down, got %d", view.picker.Index())
	}
	updated, _ = bModel.Update(testText("1"))
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
	if view.picker.Index() != 0 {
		t.Fatalf("number shortcut index = %d, want 0 (first visible row)", view.picker.Index())
	}
	updated, _ = bModel.Update(testKey(tea.KeyUp))
	bModel = updated.(*bubbleModel)
	updated, cmd := bModel.Update(testKey(tea.KeyEnter))
	bModel = updated.(*bubbleModel)
	if cmd == nil {
		t.Fatal("expected non-nil cmd on Enter")
	}
	msg := cmd()
	selectedMsg, ok := msg.(providerActiveSelectedMsg)
	if !ok {
		t.Fatalf("expected providerActiveSelectedMsg, got %T", msg)
	}
	if selectedMsg.providerName != "opencode" {
		t.Fatalf("expected provider 'opencode', got %s", selectedMsg.providerName)
	}
	if selectedMsg.err != nil {
		t.Fatalf("unexpected error saving active provider: %v", selectedMsg.err)
	}
	updated, _ = bModel.Update(selectedMsg)
	bModel = updated.(*bubbleModel)
	if bModel.activeProvider != "opencode" {
		t.Fatalf("expected activeProvider 'opencode', got %s", bModel.activeProvider)
	}
	if bModel.panes.bottom.has(providerSelectViewID) {
		t.Fatal("expected provider select modal closed after Enter")
	}
	snap, err := config.Load(context.Background(), config.Options{HomeDir: tempHome})
	if err != nil {
		t.Fatalf("failed to load saved user config: %v", err)
	}
	if snap.Model.Provider != "opencode" {
		t.Fatalf("expected config provider 'opencode', got %s", snap.Model.Provider)
	}
}

func TestProviderSelectViewEditDetails(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = map[string]config.ProviderConfig{"protonman": {Name: "protonman", BaseURL: "https://api.protonman.dev/v1", APIKey: "pm-secret-key-999", Type: "openai"}}
	bModel.activeProvider = "protonman"
	bModel.executeCommand("/provider")
	updated, _ := bModel.Update(testText("e"))
	bModel = updated.(*bubbleModel)
	if bModel.panes.bottom.has(providerSelectViewID) {
		t.Fatal("expected provider select view closed")
	}
	if !bModel.panes.bottom.has(providerViewID) {
		t.Fatal("expected provider view opened in edit mode")
	}
	pv := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if !pv.isEditing {
		t.Fatal("expected pv.isEditing to be true")
	}
	if pv.nameInput.Value() != "protonman" {
		t.Fatalf("expected name 'protonman', got %q", pv.nameInput.Value())
	}
	if pv.endpointInput.Value() != "https://api.protonman.dev/v1" {
		t.Fatalf("expected endpoint 'https://api.protonman.dev/v1', got %q", pv.endpointInput.Value())
	}
	if pv.apiKeyInput.Value() != "pm-secret-key-999" {
		t.Fatalf("expected api key prefilled, got %q", pv.apiKeyInput.Value())
	}
	rendered := bModel.View().Content
	if !strings.Contains(rendered, "Edit provider · protonman") {
		t.Fatalf("expected 'Edit provider · protonman' in rendered view, got:\n%s", rendered)
	}
}

func TestProviderSelectViewSetupPreset(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = map[string]config.ProviderConfig{"opencode": {Name: "opencode", BaseURL: model.DefaultOpenCodeEndpoint, Type: "openai"}}
	bModel.executeCommand("/provider")
	view := bModel.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
	goIdx := -1
	for i, it := range view.items {
		if it.name == model.DefaultOpenCodeGoName {
			goIdx = i
			break
		}
	}
	if goIdx == -1 {
		t.Fatal("expected opencode-go preset in items")
	}
	view.picker.Select(goIdx)
	updated, _ := bModel.Update(testKey(tea.KeyEnter))
	bModel = updated.(*bubbleModel)
	if !bModel.panes.bottom.has(providerViewID) {
		t.Fatal("expected provider view opened for preset setup")
	}
	pv := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if pv.nameInput.Value() != model.DefaultOpenCodeGoName {
		t.Fatalf("expected name %q, got %q", model.DefaultOpenCodeGoName, pv.nameInput.Value())
	}
	if pv.endpointInput.Value() != model.OpenCodeGoEndpoint {
		t.Fatalf("expected opencode-go endpoint, got %q", pv.endpointInput.Value())
	}
}

func TestProviderSelectViewDelete(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("PROTONMAN_HOME", tempHome)
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = map[string]config.ProviderConfig{"opencode": {Name: "opencode", BaseURL: model.DefaultOpenCodeEndpoint, Type: "openai"}, "protonman": {Name: "protonman", BaseURL: "https://api.protonman.dev/v1", APIKey: "pm-key", Type: "openai"}}
	bModel.activeProvider = "protonman"
	bModel.executeCommand("/provider")
	updated, cmd := bModel.Update(testText("d"))
	bModel = updated.(*bubbleModel)
	if cmd != nil {
		t.Fatal("expected delete confirmation before running a command")
	}
	view := bModel.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
	if !view.deleteConfirm {
		t.Fatal("expected delete confirmation state after 'd'")
	}
	if !strings.Contains(bModel.View().Content, "Remove Provider?") || !strings.Contains(bModel.View().Content, "protonman") {
		t.Fatalf("expected provider delete confirmation in view, got:\n%s", bModel.View().Content)
	}
	updated, cmd = bModel.Update(testKey(tea.KeyEsc))
	bModel = updated.(*bubbleModel)
	if cmd != nil || bModel.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView).deleteConfirm {
		t.Fatal("expected Esc to cancel delete confirmation")
	}
	updated, _ = bModel.Update(testText("d"))
	bModel = updated.(*bubbleModel)
	updated, cmd = bModel.Update(testKey(tea.KeyEnter))
	bModel = updated.(*bubbleModel)
	if cmd == nil {
		t.Fatal("expected delete cmd after confirming with Enter")
	}
	msg := cmd()
	delMsg, ok := msg.(providerDeletedMsg)
	if !ok || delMsg.providerName != "protonman" {
		t.Fatalf("expected providerDeletedMsg for protonman, got %+v", msg)
	}
	updated, _ = bModel.Update(delMsg)
	bModel = updated.(*bubbleModel)
	if _, exists := bModel.providers["protonman"]; exists {
		t.Fatal("expected protonman deleted from bModel.providers")
	}
	if bModel.activeProvider != "opencode" {
		t.Fatalf("expected active provider to switch to opencode, got %q", bModel.activeProvider)
	}
}

func TestProviderSelectDirectSlashCommand(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("PROTONMAN_HOME", tempHome)
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = map[string]config.ProviderConfig{"opencode": {Name: "opencode", BaseURL: model.DefaultOpenCodeEndpoint, Type: "openai"}, "protonman": {Name: "protonman", BaseURL: "https://api.protonman.dev/v1", APIKey: "pm-test-key", Type: "openai"}}
	bModel.activeProvider = "protonman"
	cmd := bModel.executeCommand("/provider opencode")
	if cmd == nil {
		t.Fatal("expected cmd from /provider opencode")
	}
	msg := cmd()
	selectedMsg, ok := msg.(providerActiveSelectedMsg)
	if !ok {
		t.Fatalf("expected providerActiveSelectedMsg, got %T", msg)
	}
	if selectedMsg.providerName != "opencode" {
		t.Fatalf("expected 'opencode', got %s", selectedMsg.providerName)
	}
	updated, _ := bModel.Update(selectedMsg)
	bModel = updated.(*bubbleModel)
	if bModel.activeProvider != "opencode" {
		t.Fatalf("expected activeProvider 'opencode', got %s", bModel.activeProvider)
	}
	bModel.executeCommand("/provider opencode-go")
	if !bModel.panes.bottom.has(providerViewID) {
		t.Fatal("expected /provider opencode-go to launch provider view for unconfigured preset")
	}
	pv := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if pv.nameInput.Value() != model.DefaultOpenCodeGoName {
		t.Fatalf("expected opencode-go preset loaded, got %q", pv.nameInput.Value())
	}
	bModel.panes.bottom.remove(providerViewID)
	bModel.executeCommand("/provider non-existent")
	rendered := bModel.View().Content
	if !strings.Contains(rendered, "unknown provider") {
		t.Fatalf("expected 'unknown provider' error in view, got:\n%s", rendered)
	}
}

func TestProviderSelectSwitchToModels(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = map[string]config.ProviderConfig{"opencode": {Name: "opencode", BaseURL: model.DefaultOpenCodeEndpoint, Type: "openai"}, "protonman": {Name: "protonman", BaseURL: "https://api.protonman.dev/v1", APIKey: "pm-test-key", Type: "openai"}}
	bModel.activeProvider = "opencode"
	bModel.executeCommand("/provider")
	updated, _ := bModel.Update(testText("m"))
	bModel = updated.(*bubbleModel)
	if bModel.panes.bottom.has(providerSelectViewID) {
		t.Fatal("expected provider select view removed after pressing 'm'")
	}
	if !bModel.panes.bottom.has(modelSetupViewID) {
		t.Fatal("expected model setup view opened after pressing 'm'")
	}
	mv := bModel.panes.bottom.find(modelSetupViewID).(*modelSetupPaneView)
	if mv.activeProviderName() != "opencode" {
		t.Fatalf("model setup provider = %q, want opencode", mv.activeProviderName())
	}
}

func TestModelSetupSwitchToProviders(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = map[string]config.ProviderConfig{"opencode": {Name: "opencode", BaseURL: model.DefaultOpenCodeEndpoint, Type: "openai"}, "protonman": {Name: "protonman", BaseURL: "https://api.protonman.dev/v1", APIKey: "pm-test-key", Type: "openai"}}
	bModel.executeCommand("/model")
	if !bModel.panes.bottom.has(modelSetupViewID) {
		t.Fatal("expected model setup view open")
	}
	updated, _ := bModel.Update(testText("p"))
	bModel = updated.(*bubbleModel)
	if bModel.panes.bottom.has(modelSetupViewID) {
		t.Fatal("expected model setup view removed after pressing 'p'")
	}
	if !bModel.panes.bottom.has(providerSelectViewID) {
		t.Fatal("expected provider select view opened after pressing 'p'")
	}
}

func TestProviderSelectAddShortcut(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = map[string]config.ProviderConfig{"protonman": {Name: "protonman", BaseURL: "https://api.protonman.dev/v1", APIKey: "pm-test-key", Type: "openai"}}
	bModel.executeCommand("/provider")
	updated, _ := bModel.Update(testText("a"))
	bModel = updated.(*bubbleModel)
	if bModel.panes.bottom.has(providerSelectViewID) {
		t.Fatal("expected provider select view removed after pressing 'a'")
	}
	if !bModel.panes.bottom.has(providerViewID) {
		t.Fatal("expected provider add view opened after pressing 'a'")
	}
}

func TestProviderSelectWindowing(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	providers := make(map[string]config.ProviderConfig)
	for i := 1; i <= 10; i++ {
		name := fmt.Sprintf("provider-%02d", i)
		providers[name] = config.ProviderConfig{Name: name, BaseURL: fmt.Sprintf("https://api-%02d.example.com", i)}
	}
	bModel.providers = providers
	bModel.activeProvider = "provider-01"
	bModel.executeCommand("/provider")
	view := bModel.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
	if pages := view.picker.Paginator.TotalPages; pages <= 1 {
		t.Fatalf("expected provider list to paginate, got %d page(s)", pages)
	}
	for i := 0; i < 8; i++ {
		updated, _ := bModel.Update(testKey(tea.KeyDown))
		bModel = updated.(*bubbleModel)
	}
	view = bModel.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
	if view.picker.Index() < 8 {
		t.Fatalf("expected selection to advance through paginated list, got index %d", view.picker.Index())
	}
}

func TestProviderSelectPagedNavigation(t *testing.T) {
	m := newTestSkillsModel(t, 1)
	providers := make(map[string]config.ProviderConfig)
	for i := 0; i < 10; i++ {
		name := fmt.Sprintf("provider-%02d", i)
		providers[name] = config.ProviderConfig{Name: name, BaseURL: "https://example.com"}
	}
	m.providers = providers
	m.activeProvider = "provider-00"
	m.resize(40, 14)
	m.executeCommand("/provider")
	updated, _ := m.Update(testKey(tea.KeyPgDown))
	m = updated.(*bubbleModel)
	view := m.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
	if view.picker.Index() <= 0 {
		t.Fatalf("pgdown did not advance selection: index=%d", view.picker.Index())
	}
	updated, _ = m.Update(testKey(tea.KeyEnd))
	m = updated.(*bubbleModel)
	view = m.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
	if view.picker.Index() != len(view.items)-1 {
		t.Fatalf("end index = %d, want %d", view.picker.Index(), len(view.items)-1)
	}
	updated, _ = m.Update(testKey(tea.KeyHome))
	m = updated.(*bubbleModel)
	view = m.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
	if view.picker.Index() != 0 {
		t.Fatalf("home index = %d, want 0", view.picker.Index())
	}
}

func TestProviderViewLaunchViaSlashCommand(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/provider add")
	if !bModel.panes.bottom.has(providerViewID) {
		t.Fatal("expected provider modal open after /provider add")
	}
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.nameInput.Value() != "" {
		t.Fatalf("expected blank provider name, got: %s", view.nameInput.Value())
	}
	if view.endpointInput.Value() != "" {
		t.Fatalf("expected blank endpoint, got: %s", view.endpointInput.Value())
	}
	rendered := testPlain(bModel.View().Content)
	if !strings.Contains(rendered, "Add provider") {
		t.Fatalf("expected 'Add provider' in rendered view, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "https://api.example.com/v1") {
		t.Fatalf("expected endpoint placeholder in rendered view, got:\n%s", rendered)
	}
}

func TestProviderModalsFitSmallTerminals(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/provider add")
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	for _, size := range [][2]int{{80, 24}, {60, 18}, {40, 14}, {24, 12}} {
		bModel.resize(size[0], size[1])
		rendered := view.Render(newPaneRenderContext(bModel))
		if got := lipgloss.Width(rendered); got > size[0] {
			t.Errorf("provider form width %d exceeds terminal width %d at %dx%d", got, size[0], size[0], size[1])
		}
		if got := lipgloss.Height(rendered); got > size[1] {
			t.Errorf("provider form height %d exceeds terminal height %d at %dx%d", got, size[1], size[0], size[1])
		}
		if strings.Contains(bModel.View().Content, "enter send") {
			t.Errorf("provider modal still shows the composer footer at %dx%d", size[0], size[1])
		}
	}
	bModel.panes.bottom.remove(providerViewID)
	bModel.executeCommand("/provider")
	viewHub := bModel.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
	bModel.resize(40, 14)
	rendered := viewHub.Render(newPaneRenderContext(bModel))
	if got := lipgloss.Width(rendered); got > 40 {
		t.Fatalf("provider hub width %d exceeds terminal width 40", got)
	}
	if got := lipgloss.Height(rendered); got > 14 {
		t.Fatalf("provider hub height %d exceeds terminal height 14", got)
	}
}

func TestProviderViewTabCycleAndEsc(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/provider add")
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.focusIndex != 0 {
		t.Fatalf("expected initial focusIndex 0, got %d", view.focusIndex)
	}
	updated, _ := bModel.Update(testKey(tea.KeyTab))
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.focusIndex != 1 {
		t.Fatalf("expected focusIndex 1 after Tab, got %d", view.focusIndex)
	}
	updated, _ = bModel.Update(testKey(tea.KeyTab))
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.focusIndex != 2 {
		t.Fatalf("expected focusIndex 2 after Tab, got %d", view.focusIndex)
	}
	updated, _ = bModel.Update(testKey(tea.KeyEsc))
	bModel = updated.(*bubbleModel)
	if bModel.panes.bottom.has(providerViewID) {
		t.Fatal("expected modal closed on Esc")
	}
}

func TestProviderViewValidationBeforeFetch(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/provider add")
	updated, cmd := bModel.Update(testKey(tea.KeyEnter))
	bModel = updated.(*bubbleModel)
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if cmd != nil {
		t.Fatal("expected no fetch command for an empty draft")
	}
	if view.state != providerStateInput {
		t.Fatalf("expected input state after empty submit, got %v", view.state)
	}
	if view.fieldErrors[providerFieldName] != "required" || view.fieldErrors[providerFieldEndpoint] != "required" {
		t.Fatalf("expected required errors for name and endpoint, got %#v", view.fieldErrors)
	}
	if view.focusIndex != int(providerFieldName) {
		t.Fatalf("expected focus on provider name, got %d", view.focusIndex)
	}
	view.nameInput.SetValue("custom")
	view.endpointInput.SetValue("ftp://provider.example.com/v1")
	view.apiKeyInput.SetValue("key")
	updated, cmd = bModel.Update(testKey(tea.KeyEnter))
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if cmd != nil {
		t.Fatal("expected no fetch command for an invalid endpoint")
	}
	if view.fieldErrors[providerFieldEndpoint] != "use an HTTP(S) URL" {
		t.Fatalf("expected endpoint scheme error, got %#v", view.fieldErrors)
	}
	if view.focusIndex != int(providerFieldEndpoint) {
		t.Fatalf("expected focus on endpoint, got %d", view.focusIndex)
	}
}

func TestProviderViewDuplicateNameConfirmation(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = map[string]config.ProviderConfig{"protonman": {Name: "protonman", BaseURL: "https://protonman.dev/api/v1", APIKey: "existing-key"}}
	bModel.executeCommand("/provider add")
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	view.nameInput.SetValue("protonman")
	view.endpointInput.SetValue("https://replacement.example.com/v1")
	view.apiKeyInput.SetValue("replacement-key")
	updated, cmd := bModel.Update(testKey(tea.KeyEnter))
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if cmd != nil {
		t.Fatal("expected overwrite confirmation before fetching")
	}
	if view.state != providerStateConfirmOverwrite {
		t.Fatalf("expected overwrite confirmation state, got %v", view.state)
	}
	if !strings.Contains(bModel.View().Content, "Provider exists") {
		t.Fatalf("expected overwrite warning in view, got:\n%s", bModel.View().Content)
	}
	updated, _ = bModel.Update(testKey(tea.KeyEsc))
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.state != providerStateInput {
		t.Fatalf("expected Esc to return to input, got %v", view.state)
	}
}

func TestProviderViewPresetSwitchClearsAPIKey(t *testing.T) {
	view := newProviderPaneViewWithPreset(model.DefaultProtonmanName)
	view.apiKeyInput.SetValue("protonman-key")
	view.applyPreset(model.DefaultOpenCodeGoName)
	if view.apiKeyInput.Value() != "" {
		t.Fatalf("expected API key cleared after switching preset, got %q", view.apiKeyInput.Value())
	}
	if !view.requiresAPIKey {
		t.Fatal("expected OpenCode Go preset to require an API key")
	}
}

func TestProviderViewFetchAndModelSelectionFlow(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/model add")
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	view.nameInput.SetValue("protonman")
	view.endpointInput.SetValue("https://protonman.dev/api/v1")
	view.apiKeyInput.SetValue("plk_test_mock_key")
	updated, cmd := bModel.Update(testKey(tea.KeyEnter))
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.state != providerStateFetching {
		t.Fatalf("expected state providerStateFetching, got %v", view.state)
	}
	if cmd == nil {
		t.Fatal("expected fetchModelsCmd command returned on Enter")
	}
	sampleModels := []model.RemoteModel{{ID: "deepseek-v4-flash-vision-exp", Name: "DeepSeek V4 Flash Vision", ContextWindow: 1000000, Features: []string{"vision", "tools"}}, {ID: "glm-5.3-flash", Name: "GLM-5.3 Flash", ContextWindow: 1048576, Features: []string{"coding", "tools"}}}
	updated, _ = bModel.Update(modelsFetchedMsg{providerName: "protonman", baseURL: "https://protonman.dev/api/v1", apiKey: "plk_test_mock_key", models: sampleModels, requestID: view.fetchRequestID})
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.state != providerStateSelectModel {
		t.Fatalf("expected state providerStateSelectModel, got %v", view.state)
	}
	if len(view.models) != 2 {
		t.Fatalf("expected 2 models, got %d", len(view.models))
	}
	rendered := bModel.View().Content
	plain := ansi.Strip(rendered)
	if !strings.Contains(plain, "deepseek-v4-flash-vision-exp") || !strings.Contains(plain, "GLM-5.3 Flash") || !strings.Contains(plain, "↑/↓ navigate") {
		t.Fatalf("expected models in view, got:\n%s", rendered)
	}
	updated, _ = bModel.Update(testKey(tea.KeyDown))
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.modelPicker.Index() != 1 {
		t.Fatalf("expected model picker index 1, got %d", view.modelPicker.Index())
	}
	updated, saveCmd := bModel.Update(testKey(tea.KeyEnter))
	bModel = updated.(*bubbleModel)
	if saveCmd == nil {
		t.Fatal("expected saveProviderCmd on selection Enter")
	}
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.state != providerStateSaving {
		t.Fatalf("expected saving state on selection Enter, got %v", view.state)
	}
	updated, _ = bModel.Update(providerSavedMsg{operationID: bModel.activeProviderSave, providerName: "protonman", baseURL: "https://protonman.dev/api/v1", modelID: "glm-5.3-flash", activated: true})
	bModel = updated.(*bubbleModel)
	transcript := bModel.viewport.View()
	if !strings.Contains(transcript, "provider protonman") || !strings.Contains(transcript, "glm-5.3-flash") {
		t.Fatalf("expected confirmation in transcript, got:\n%s", transcript)
	}
}

func TestProviderViewInactiveEditKeepsActiveProvider(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("PROTONMAN_HOME", homeDir)
	if err := config.SaveUserProviderConfig(homeDir, config.ProviderConfig{Name: "opencode", Type: "openai", BaseURL: model.DefaultOpenCodeEndpoint}, "free-model"); err != nil {
		t.Fatalf("save active provider fixture: %v", err)
	}
	if err := config.SaveUserProviderConfigWithOptions(homeDir, config.ProviderConfig{Name: "protonman", Type: "openai", BaseURL: "https://protonman.dev/api/v1", APIKey: "old-key"}, config.ProviderSaveOptions{}); err != nil {
		t.Fatalf("save inactive provider fixture: %v", err)
	}
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = map[string]config.ProviderConfig{"opencode": {Name: "opencode", BaseURL: model.DefaultOpenCodeEndpoint}, "protonman": {Name: "protonman", BaseURL: "https://protonman.dev/api/v1", APIKey: "old-key"}}
	bModel.activeProvider = "opencode"
	bModel.activeModel = "free-model"
	bModel.executeCommand("/provider")
	hub := bModel.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
	for i, item := range hub.items {
		if item.name == "protonman" {
			hub.picker.Select(i)
			break
		}
	}
	updated, _ := bModel.Update(testText("e"))
	bModel = updated.(*bubbleModel)
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.activateOnSave {
		t.Fatal("expected editing an inactive provider to preserve the active provider")
	}
	if !strings.Contains(bModel.View().Content, "active stays") {
		t.Fatalf("expected inactive edit hint in view, got:\n%s", bModel.View().Content)
	}
	view.endpointInput.SetValue("https://protonman.dev/v2")
	view.apiKeyInput.SetValue("new-key")
	view.state = providerStateSelectModel
	view.models = []model.RemoteModel{{ID: "unused-model", Name: "Unused Model"}}
	updated, saveCmd := bModel.Update(testKey(tea.KeyEnter))
	bModel = updated.(*bubbleModel)
	if saveCmd == nil || view.state != providerStateSaving {
		t.Fatalf("expected inactive edit to enter saving state, got state=%v cmd=%v", view.state, saveCmd != nil)
	}
	updated, _ = bModel.Update(saveCmd())
	bModel = updated.(*bubbleModel)
	if bModel.activeProvider != "opencode" || bModel.activeModel != "free-model" {
		t.Fatalf("inactive provider edit changed active defaults: provider=%q model=%q", bModel.activeProvider, bModel.activeModel)
	}
	if got := bModel.providers["protonman"]; got.BaseURL != "https://protonman.dev/v2" || got.APIKey != "new-key" {
		t.Fatalf("expected provider details to update, got %+v", got)
	}
	snapshot, err := config.Load(context.Background(), config.Options{HomeDir: homeDir, WorkDir: t.TempDir()})
	if err != nil {
		t.Fatalf("load saved inactive edit: %v", err)
	}
	if snapshot.Model.Provider != "opencode" || snapshot.Model.Default != "free-model" {
		t.Fatalf("inactive edit changed persisted active defaults: %+v", snapshot.Model)
	}
	if !strings.Contains(bModel.viewport.View(), "active opencode") {
		t.Fatalf("expected active provider preservation message, got:\n%s", bModel.viewport.View())
	}
}

func TestProviderViewSaveFailureKeepsPane(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/provider add")
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	view.state = providerStateSaving
	view.selectedModel = "gpt-5"
	view.nameInput.SetValue("custom")
	view.endpointInput.SetValue("https://api.example.com/v1")
	view.apiKeyInput.SetValue("key")
	updated, _ := bModel.Update(providerSavedMsg{err: errors.New("permission denied")})
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.state != providerStateSaveError {
		t.Fatalf("expected save error state, got %v", view.state)
	}
	if view.nameInput.Value() != "custom" || view.apiKeyInput.Value() != "key" {
		t.Fatal("expected provider draft to remain after save failure")
	}
	if !strings.Contains(bModel.View().Content, "permission denied") {
		t.Fatalf("expected save error in view, got:\n%s", bModel.View().Content)
	}
	updated, cmd := bModel.Update(testKey(tea.KeyEnter))
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if cmd == nil || view.state != providerStateSaving {
		t.Fatalf("expected retry to enter saving state, got state=%v cmd=%v", view.state, cmd != nil)
	}
}

func TestProviderFetchInheritsParentCancellation(t *testing.T) {
	view := newProviderPaneView()
	view.nameInput.SetValue("custom")
	view.endpointInput.SetValue("http://127.0.0.1:1")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	msg := view.beginFetch(ctx, app.NewModels(model.Catalog{}))()
	fetched, ok := msg.(modelsFetchedMsg)
	if !ok {
		t.Fatalf("fetch message = %T, want modelsFetchedMsg", msg)
	}
	if fetched.err == nil || !errors.Is(fetched.err, context.Canceled) {
		t.Fatalf("fetch error = %v, want context canceled", fetched.err)
	}
}

func TestProviderViewIgnoresStaleFetchResults(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/provider add")
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	view.nameInput.SetValue("custom")
	view.endpointInput.SetValue("https://api.example.com/v1")
	view.beginFetch(context.Background(), app.NewModels(model.Catalog{}))
	firstRequestID := view.fetchRequestID
	view.beginFetch(context.Background(), app.NewModels(model.Catalog{}))
	secondRequestID := view.fetchRequestID
	if secondRequestID <= firstRequestID {
		t.Fatalf("expected fetch request ID to advance, got %d then %d", firstRequestID, secondRequestID)
	}
	updated, _ := bModel.Update(modelsFetchedMsg{providerName: "custom", baseURL: "https://api.example.com/v1", models: []model.RemoteModel{{ID: "stale-model"}}, requestID: firstRequestID})
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.state != providerStateFetching || len(view.models) != 0 {
		t.Fatalf("stale fetch result changed pane: state=%v models=%v", view.state, view.models)
	}
	updated, _ = bModel.Update(modelsFetchedMsg{providerName: "custom", baseURL: "https://api.example.com/v1", models: []model.RemoteModel{{ID: "current-model"}}, requestID: secondRequestID})
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.state != providerStateSelectModel || len(view.models) != 1 || view.models[0].ID != "current-model" {
		t.Fatalf("current fetch result was not applied: state=%v models=%v", view.state, view.models)
	}
}

func TestProviderViewErrorDisplayAndRetry(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/provider add")
	updated, _ := bModel.Update(modelsFetchedMsg{providerName: "protonman", baseURL: "https://protonman.dev/api/v1", apiKey: "bad_key", err: errors.New("authentication failed (401): invalid API key")})
	bModel = updated.(*bubbleModel)
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.state != providerStateError {
		t.Fatalf("expected providerStateError, got %v", view.state)
	}
	rendered := bModel.View().Content
	if !strings.Contains(rendered, "Connection failed") || !strings.Contains(rendered, "invalid API key") {
		t.Fatalf("expected error banner in view, got:\n%s", rendered)
	}
	updated, _ = bModel.Update(testKey(tea.KeyEnter))
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.state != providerStateInput {
		t.Fatalf("expected returned to providerStateInput, got %v", view.state)
	}
}

func TestProviderViewOpenCodePresetLaunch(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/provider add opencode")
	if !bModel.panes.bottom.has(providerViewID) {
		t.Fatal("expected provider modal open after /provider add opencode")
	}
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.nameInput.Value() != "opencode" {
		t.Fatalf("expected prefilled provider 'opencode', got: %s", view.nameInput.Value())
	}
	if view.endpointInput.Value() != model.DefaultOpenCodeEndpoint {
		t.Fatalf("expected prefilled endpoint %q, got: %s", model.DefaultOpenCodeEndpoint, view.endpointInput.Value())
	}
	if !strings.Contains(strings.ToLower(view.apiKeyInput.Placeholder), "optional") {
		t.Fatalf("expected placeholder with 'Optional', got: %s", view.apiKeyInput.Placeholder)
	}
	rendered := bModel.View().Content
	if !strings.Contains(rendered, "opencode") || !strings.Contains(rendered, model.DefaultOpenCodeEndpoint) {
		t.Fatalf("expected opencode in rendered view, got:\n%s", rendered)
	}
}

func TestProviderViewEmptyKeyAllowedForOpenCode(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/provider add opencode")
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	view.apiKeyInput.SetValue("")
	updated, cmd := bModel.Update(testKey(tea.KeyEnter))
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.state != providerStateFetching {
		t.Fatalf("expected state providerStateFetching for empty key on opencode, got %v", view.state)
	}
	if cmd == nil {
		t.Fatal("expected fetchModelsCmd command returned on Enter")
	}
}

func TestProviderViewFreeBadgeAndFiltering(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/provider add opencode")
	sampleModels := []model.RemoteModel{{ID: "nemotron-3.5-lightning-free", Name: "Nemotron 3.5 Lightning (Free)"}, {ID: "big-pickle", Name: "Big Pickle (Free)"}, {ID: "claude-sonnet-5", Name: "Claude Sonnet 5"}, {ID: "gpt-5.5", Name: "GPT 5.5"}}
	updated, _ := bModel.Update(modelsFetchedMsg{providerName: "opencode", baseURL: model.DefaultOpenCodeEndpoint, apiKey: "", models: sampleModels})
	bModel = updated.(*bubbleModel)
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.state != providerStateSelectModel {
		t.Fatalf("expected providerStateSelectModel, got %v", view.state)
	}
	rendered := bModel.View().Content
	if !strings.Contains(strings.ToLower(rendered), "free") {
		t.Fatalf("expected free model annotation in view, got:\n%s", rendered)
	}
	if len(view.models) != len(sampleModels) {
		t.Fatalf("provider editor models = %d, want all %d live models", len(view.models), len(sampleModels))
	}
	if !strings.Contains(rendered, "nemotron-3.5-lightning-free") || !strings.Contains(rendered, "big-pickle") {
		t.Fatalf("expected free models in view, got:\n%s", rendered)
	}
	updated, _ = bModel.Update(testText("f"))
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if len(view.models) != len(sampleModels) {
		t.Fatalf("provider editor models after 'f' = %d, want all %d live models", len(view.models), len(sampleModels))
	}
	renderedAfterToggle := bModel.View().Content
	if !strings.Contains(renderedAfterToggle, "claude-sonnet-5") || !strings.Contains(renderedAfterToggle, "gpt-5.5") {
		t.Fatalf("expected all live models visible without key:\n%s", renderedAfterToggle)
	}
}

func TestProviderViewWindowingWithManyModels(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/provider add")
	manyModels := make([]model.RemoteModel, 15)
	for i := 0; i < 15; i++ {
		manyModels[i] = model.RemoteModel{ID: strings.Repeat("a", i+1)}
	}
	updated, _ := bModel.Update(modelsFetchedMsg{providerName: "custom", baseURL: "https://api.custom.com/v1", apiKey: "key", models: manyModels})
	bModel = updated.(*bubbleModel)
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if len(view.models) != 15 {
		t.Fatalf("expected 15 models, got %d", len(view.models))
	}
	_ = bModel.View().Content
	if pages := view.modelPicker.Paginator.TotalPages; pages <= 1 {
		t.Fatalf("expected paginated model picker, got %d page(s)", pages)
	}
	for i := 0; i < 8; i++ {
		updated, _ = bModel.Update(testKey(tea.KeyDown))
		bModel = updated.(*bubbleModel)
	}
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.modelPicker.Index() != 8 {
		t.Fatalf("expected model picker index 8, got %d", view.modelPicker.Index())
	}
	if view.modelPicker.Paginator.Page == 0 {
		t.Fatalf("expected paginator to advance after scrolling, page=%d", view.modelPicker.Paginator.Page)
	}
	if got := bModel.View().Content; !strings.Contains(got, manyModels[8].ID) {
		t.Fatalf("selected model missing after scrolling:\n%s", got)
	}
}

func TestSlashCommandModelFree(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/model free")
	if !bModel.panes.bottom.has(providerViewID) {
		t.Fatal("expected provider modal open after /model free")
	}
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.nameInput.Value() != "opencode" {
		t.Fatalf("expected opencode preset from /model free, got: %s", view.nameInput.Value())
	}
}

func TestCustomProviderUsesOpenAIProtocolWithoutToggle(t *testing.T) {
	view := newProviderPaneView()
	if view.providerType != string(model.ProviderProtocolOpenAI) {
		t.Fatalf("initial providerType = %q, want openai", view.providerType)
	}
	if label := view.protocolLabel(); label != "openai-compatible" {
		t.Fatalf("protocolLabel = %q, want openai-compatible", label)
	}
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = map[string]config.ProviderConfig{}
	bModel.executeCommand("/provider add")
	updated, _ := bModel.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	bModel = updated.(*bubbleModel)
	pv := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if pv.providerType != string(model.ProviderProtocolOpenAI) {
		t.Fatalf("providerType after ctrl+r = %q, want openai", pv.providerType)
	}
}

func TestProviderPaneQuickPresetShortcuts(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/provider add")
	updated, _ := bModel.Update(tea.KeyPressMsg{Code: '1', Mod: tea.ModAlt})
	bModel = updated.(*bubbleModel)
	pv := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if pv.nameInput.Value() != model.DefaultProtonmanName {
		t.Fatalf("alt+1 preset = %q, want protonman", pv.nameInput.Value())
	}
	updated, _ = bModel.Update(tea.KeyPressMsg{Code: '2', Mod: tea.ModAlt})
	bModel = updated.(*bubbleModel)
	pv = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if pv.nameInput.Value() != model.DefaultOpenCodeName {
		t.Fatalf("alt+2 preset = %q, want opencode", pv.nameInput.Value())
	}
	updated, _ = bModel.Update(tea.KeyPressMsg{Code: '3', Mod: tea.ModAlt})
	bModel = updated.(*bubbleModel)
	pv = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if pv.nameInput.Value() != model.DefaultOpenCodeGoName {
		t.Fatalf("alt+3 preset = %q, want opencode-go", pv.nameInput.Value())
	}
}

func TestProviderSelectShowsAllSupportedChoicesWithoutScrolling(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = nil
	bModel.executeCommand("/provider")
	rendered := testPlain(bModel.View().Content)
	for _, label := range []string{"Protonman", "OpenCode (Free)", "OpenCode Go", "+ Custom OpenAI-Compatible"} {
		if !strings.Contains(rendered, label) {
			t.Fatalf("expected %q in provider select view, got:\n%s", label, rendered)
		}
	}
}

func TestProviderSwitchReconcilesIncompatibleModel(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("PROTONMAN_HOME", tempHome)
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = map[string]config.ProviderConfig{
		"opencode":  {Name: "opencode", BaseURL: model.DefaultOpenCodeEndpoint, Type: "openai"},
		"protonman": {Name: "protonman", BaseURL: "https://api.protonman.dev/v1", APIKey: "pm-test-key", Type: "openai"},
	}
	bModel.activeProvider = "protonman"
	bModel.activeModel = "pm-exclusive-model"
	bModel.modelCatalogs.Set("opencode", []model.RemoteModel{
		{ID: "opencode-default-model"},
		{ID: "opencode-secondary-model"},
	})

	updated, _ := bModel.Update(providerActiveSelectedMsg{providerName: "opencode", reconciledModel: "opencode-default-model"})
	bModel = updated.(*bubbleModel)

	if bModel.activeProvider != "opencode" {
		t.Fatalf("activeProvider = %q, want 'opencode'", bModel.activeProvider)
	}
	if bModel.activeModel != "opencode-default-model" {
		t.Fatalf("activeModel = %q, want 'opencode-default-model'", bModel.activeModel)
	}
	rendered := bModel.View().Content
	if !strings.Contains(rendered, "Reconciled active model to opencode-default-model") {
		t.Fatalf("expected reconciliation notice in view, got:\n%s", rendered)
	}
}

func TestProviderDeletedDeterministicFallbackAndRunnerCleanup(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("PROTONMAN_HOME", tempHome)
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = map[string]config.ProviderConfig{
		"zeta":  {Name: "zeta", BaseURL: "https://zeta.example.com", Type: "openai"},
		"alpha": {Name: "alpha", BaseURL: "https://alpha.example.com", Type: "openai"},
	}
	bModel.activeProvider = "zeta"
	bModel.activeModel = "zeta-model"
	bModel.modelCatalogs.Set("alpha", []model.RemoteModel{
		{ID: "alpha-model"},
	})

	// Deleting the active provider should use the same OpenCode default policy as startup.
	updated, _ := bModel.Update(providerDeletedMsg{providerName: "zeta"})
	bModel = updated.(*bubbleModel)

	if bModel.modelCatalogs.Has("zeta") {
		t.Fatal("deleted provider catalog retained")
	}
	if bModel.activeProvider != model.DefaultOpenCodeName {
		t.Fatalf("activeProvider = %q, want %q", bModel.activeProvider, model.DefaultOpenCodeName)
	}
	if bModel.activeModel != model.DefaultOpenCodeModel {
		t.Fatalf("activeModel = %q, want %q", bModel.activeModel, model.DefaultOpenCodeModel)
	}
}

func TestProviderSelectPresetIsActiveWhenMatchesActiveProvider(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = make(map[string]config.ProviderConfig)
	bModel.activeProvider = "protonman"

	bModel.executeCommand("/provider")
	if !bModel.panes.bottom.has(providerSelectViewID) {
		t.Fatal("expected provider select modal open")
	}
	view := bModel.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)

	var protonmanItem *providerSelectItem
	for i := range view.items {
		if strings.EqualFold(view.items[i].name, "protonman") {
			protonmanItem = &view.items[i]
			break
		}
	}
	if protonmanItem == nil {
		t.Fatal("expected protonman preset in items")
	}
	if !protonmanItem.isActive {
		t.Fatal("expected protonman preset item to be active")
	}
	if view.items[view.picker.Index()].name != "protonman" {
		t.Fatalf("expected view cursor focused on active protonman preset, got %q", view.items[view.picker.Index()].name)
	}
}

func TestProviderSelectFilteredSelectionUsesVisibleItem(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = map[string]config.ProviderConfig{
		"alpha": {Name: "alpha", BaseURL: "https://alpha.example.com", Type: "openai"},
		"beta":  {Name: "beta", BaseURL: "https://beta.example.com", Type: "openai"},
	}
	bModel.activeProvider = "alpha"
	bModel.executeCommand("/provider")
	view := bModel.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
	view.picker.SetFilterText("beta")
	item, ok := view.selectedItem()
	if !ok || item.name != "beta" {
		t.Fatalf("filtered selection = %#v, %t; want beta", item, ok)
	}
	_, cmd := bModel.Update(testKey(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("expected provider selection command")
	}
	msg := cmd()
	selected, ok := msg.(providerActiveSelectedMsg)
	if !ok || selected.providerName != "beta" {
		t.Fatalf("filtered enter selected %#v; want beta", msg)
	}
}

func TestProviderFetchResultDoesNotCrossReopenedPane(t *testing.T) {
	m := newTestSkillsModel(t, 1)
	old := newProviderPaneView()
	m.panes.bottom.push(old)
	_ = old.beginFetch(m.ctx, app.NewModels(model.Catalog{}))
	oldID := old.fetchRequestID
	m.panes.bottom.remove(providerViewID)

	fresh := newProviderPaneView()
	m.panes.bottom.push(fresh)
	if fresh.fetchRequestID != 0 {
		t.Fatalf("new pane fetch id = %d, want 0", fresh.fetchRequestID)
	}

	updated, _ := m.Update(modelsFetchedMsg{
		providerName: "stale",
		requestID:    oldID,
		models:       []model.RemoteModel{{ID: "stale-model"}},
	})
	m = updated.(*bubbleModel)
	fresh = m.panes.bottom.find(providerViewID).(*providerPaneView)
	if fresh.state != providerStateInput || len(fresh.models) != 0 {
		t.Fatalf("stale result mutated reopened pane: state=%v models=%v", fresh.state, fresh.models)
	}
}

func TestStaleProviderSaveDoesNotCloseReopenedEditor(t *testing.T) {
	m := newTestSkillsModel(t, 1)
	oldID := nextAsyncOperationID()
	m.activeProviderSave = oldID
	m.pushProviderPane(newProviderPaneView())
	if m.activeProviderSave != 0 {
		t.Fatalf("reopened editor did not invalidate prior save: %d", m.activeProviderSave)
	}

	updated, _ := m.Update(providerSavedMsg{operationID: oldID, providerName: "stale", activated: true})
	m = updated.(*bubbleModel)
	if m.activeProvider == "stale" {
		t.Fatal("stale provider save changed active provider")
	}
	if !m.panes.bottom.has(providerViewID) {
		t.Fatal("stale provider save closed reopened editor")
	}
}

func TestStaleProviderSelectionDoesNotCloseReopenedPicker(t *testing.T) {
	m := newTestSkillsModel(t, 1)
	oldID := nextAsyncOperationID()
	m.activeProviderSelect = oldID
	m.panes.bottom.push(newProviderSelectPaneView(m))
	if m.activeProviderSelect != 0 {
		t.Fatalf("reopened provider picker did not invalidate prior selection: %d", m.activeProviderSelect)
	}

	updated, _ := m.Update(providerActiveSelectedMsg{operationID: oldID, providerName: "stale"})
	m = updated.(*bubbleModel)
	if m.activeProvider == "stale" {
		t.Fatal("stale provider selection changed active provider")
	}
	if !m.panes.bottom.has(providerSelectViewID) {
		t.Fatal("stale provider selection closed reopened picker")
	}
}

func TestProviderSelectNumericJumpSelectsVisibleRow(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = map[string]config.ProviderConfig{
		"alpha": {Name: "alpha", BaseURL: "https://alpha.example.com", Type: "openai"},
		"beta":  {Name: "beta", BaseURL: "https://beta.example.com", Type: "openai"},
		"gamma": {Name: "gamma", BaseURL: "https://gamma.example.com", Type: "openai"},
	}
	bModel.activeProvider = "alpha"
	bModel.executeCommand("/provider")
	updated, _ := bModel.Update(testText("2"))
	bModel = updated.(*bubbleModel)
	view := bModel.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
	if view.picker.Index() != 1 {
		t.Fatalf("numeric jump index = %d, want 1 (second visible row)", view.picker.Index())
	}
	if item, ok := view.selectedItem(); !ok || item.name != "beta" {
		t.Fatalf("numeric jump selected %#v; want beta", item)
	}
}

func TestProviderSelectModelsKeyOpensEditorForPreset(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = map[string]config.ProviderConfig{
		"opencode": {Name: "opencode", BaseURL: model.DefaultOpenCodeEndpoint, Type: "openai"},
	}
	bModel.activeProvider = "opencode"
	bModel.executeCommand("/provider")
	view := bModel.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
	target := -1
	for i, item := range view.items {
		if strings.EqualFold(item.name, model.DefaultOpenCodeGoName) && !item.isConfigured {
			target = i
			break
		}
	}
	if target < 0 {
		t.Fatal("expected unconfigured opencode-go preset in picker")
	}
	view.picker.Select(target)
	updated, _ := bModel.Update(testText("m"))
	bModel = updated.(*bubbleModel)
	if bModel.panes.bottom.has(providerSelectViewID) {
		t.Fatal("expected picker closed after 'm' on unconfigured preset")
	}
	if !bModel.panes.bottom.has(providerViewID) {
		t.Fatal("expected editor opened for unconfigured preset after 'm'")
	}
	pv := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if pv.nameInput.Value() != model.DefaultOpenCodeGoName {
		t.Fatalf("editor name = %q, want opencode-go preset", pv.nameInput.Value())
	}
}

func TestProviderActivationFailureReopensPicker(t *testing.T) {
	tempHome := t.TempDir()
	t.Setenv("PROTONMAN_HOME", tempHome)
	bModel := newTestSkillsModel(t, 1)
	bModel.providers = map[string]config.ProviderConfig{
		"opencode":  {Name: "opencode", BaseURL: model.DefaultOpenCodeEndpoint, Type: "openai"},
		"protonman": {Name: "protonman", BaseURL: "https://api.protonman.dev/v1", APIKey: "pm-test-key", Type: "openai"},
	}
	bModel.activeProvider = "protonman"
	bModel.activeModel = "pm-model"
	bModel.executeCommand("/provider")
	id := nextAsyncOperationID()
	bModel.activeProviderSelect = id

	updated, _ := bModel.Update(providerActiveSelectedMsg{
		operationID:     id,
		providerName:    "opencode",
		reconciledModel: "opencode-model",
		err:             errors.New("persist failed"),
	})
	bModel = updated.(*bubbleModel)
	if bModel.activeProvider != "protonman" || bModel.activeModel != "pm-model" {
		t.Fatalf("failed activation mutated runtime: provider=%q model=%q", bModel.activeProvider, bModel.activeModel)
	}
	if !bModel.panes.bottom.has(providerSelectViewID) {
		t.Fatal("expected picker to reopen after failed activation")
	}
	if got := plainTranscript(bModel); !strings.Contains(got, "Failed to switch provider") {
		t.Fatalf("expected failure notice in transcript, got:\n%s", got)
	}
}

func TestProviderActivationFailureDoesNotMutateRuntimeState(t *testing.T) {
	m := newTestSkillsModel(t, 1)
	m.activeProvider = "protonman"
	m.activeModel = "pm-model"
	id := nextAsyncOperationID()
	m.activeProviderSelect = id

	updated, _ := m.Update(providerActiveSelectedMsg{
		operationID:     id,
		providerName:    "opencode",
		reconciledModel: "opencode-model",
		err:             errors.New("persist failed"),
	})
	m = updated.(*bubbleModel)
	if m.activeProvider != "protonman" || m.activeModel != "pm-model" {
		t.Fatalf("failed activation mutated runtime: provider=%q model=%q", m.activeProvider, m.activeModel)
	}
}

func TestProviderFetchRequiresRuntimeContext(t *testing.T) {
	v := newProviderPaneView()
	var nilCtx context.Context
	if cmd := v.beginFetch(nilCtx, app.NewModels(model.Catalog{})); cmd != nil {
		t.Fatalf("nil-context fetch command = %v, want nil", cmd)
	}
	if v.state != providerStateError || !strings.Contains(v.errorMessage, "runtime context") {
		t.Fatalf("nil-context fetch state=%v error=%q", v.state, v.errorMessage)
	}
}

func TestProviderSwitchWithoutCatalogClearsStaleModelAndRunner(t *testing.T) {
	t.Setenv("PROTONMAN_HOME", t.TempDir())
	m := newTestSkillsModel(t, 1)
	m.providers = map[string]config.ProviderConfig{
		"alpha": {Name: "alpha", BaseURL: "https://alpha.example/v1", APIKey: "key", Type: "openai"},
		"beta":  {Name: "beta", BaseURL: "https://beta.example/v1", APIKey: "key", Type: "openai"},
	}
	m.activeProvider = "alpha"
	m.activeModel = "alpha-model"
	m.reconfigureRunner()
	if m.runner == nil {
		t.Fatal("expected initial runner")
	}
	id := nextAsyncOperationID()
	m.activeProviderSelect = id
	updated, _ := m.Update(providerActiveSelectedMsg{operationID: id, providerName: "beta"})
	m = updated.(*bubbleModel)
	if m.activeProvider != "beta" || m.activeModel != "" {
		t.Fatalf("selection = %q/%q, want beta with no stale model", m.activeProvider, m.activeModel)
	}
	if m.runner != nil {
		t.Fatal("stale runner survived provider switch without a model")
	}
}

func TestProviderSwitchToOpenCodeUsesBuiltInDefaultWithoutCatalog(t *testing.T) {
	m := newTestSkillsModel(t, 1)
	m.activeProvider = "protonman"
	m.activeModel = "pm-model"
	if got := m.reconciledModelForProvider(model.DefaultOpenCodeName); got != model.DefaultOpenCodeModel {
		t.Fatalf("reconciled model = %q, want %q", got, model.DefaultOpenCodeModel)
	}
}

func TestActivatedProviderReconcilesUnsupportedThinking(t *testing.T) {
	m := newTestSkillsModel(t, 1)
	m.reasoningEffort = domain.ReasoningHigh
	noReasoning := false
	m.modelCatalogs.Set("custom", []model.RemoteModel{{ID: "plain-model", Reasoning: &modelprofile.CatalogReasoning{Supported: &noReasoning}}})
	id := nextAsyncOperationID()
	m.activeProviderSave = id
	updated, _ := m.Update(providerSavedMsg{operationID: id, providerName: "custom", providerType: "openai", baseURL: "https://custom.example/v1", apiKey: "key", modelID: "plain-model", activated: true})
	m = updated.(*bubbleModel)
	if m.reasoningEffort != domain.ReasoningDefault {
		t.Fatalf("reasoning = %q, want auto after provider activation", m.reasoningEffort)
	}
}

func TestStaleProviderSelectionCannotOverwriteNewerDiskSelection(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("PROTONMAN_HOME", homeDir)
	m := newTestSkillsModel(t, 1)
	m.providers = map[string]config.ProviderConfig{
		"alpha": {Name: "alpha", BaseURL: "https://alpha.example/v1", APIKey: "key", Type: "openai"},
		"beta":  {Name: "beta", BaseURL: "https://beta.example/v1", APIKey: "key", Type: "openai"},
	}
	m.modelCatalogs.Set("alpha", []model.RemoteModel{{ID: "alpha-model"}})
	m.modelCatalogs.Set("beta", []model.RemoteModel{{ID: "beta-model"}})

	oldCmd := m.beginProviderSelect("alpha")
	newCmd := m.beginProviderSelect("beta")
	newMsg := newCmd().(providerActiveSelectedMsg)
	if newMsg.err != nil {
		t.Fatalf("new selection failed: %v", newMsg.err)
	}
	oldMsg := oldCmd().(providerActiveSelectedMsg)
	if !errors.Is(oldMsg.err, errStaleConfigMutation) {
		t.Fatalf("old selection error = %v, want stale mutation", oldMsg.err)
	}

	snapshot, err := config.Load(context.Background(), config.Options{HomeDir: homeDir, WorkDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Model.Provider != "beta" || snapshot.Model.Default != "beta-model" {
		t.Fatalf("persisted selection = %q/%q, want beta/beta-model", snapshot.Model.Provider, snapshot.Model.Default)
	}
}

func TestProviderRenameInvalidatesOldCatalogOnly(t *testing.T) {
	m := newTestSkillsModel(t, 1)
	m.providers = map[string]config.ProviderConfig{
		"old": {Name: "old", BaseURL: "https://old.example/v1", APIKey: "key", Type: "openai"},
	}
	m.modelCatalogs.Set("old", []model.RemoteModel{{ID: "old-model"}})
	m.modelCatalogs.Set("new", []model.RemoteModel{{ID: "new-model"}})
	id := nextAsyncOperationID()
	m.activeProviderSave = id
	m.configMutationGate.activate(id)
	updated, _ := m.Update(providerSavedMsg{
		operationID: id, providerName: "new", previousName: "old", providerType: "openai",
		baseURL: "https://new.example/v1", apiKey: "key", activated: false,
	})
	m = updated.(*bubbleModel)
	if m.modelCatalogs.Has("old") {
		t.Fatal("renamed provider retained stale catalog under old name")
	}
	models := m.modelCatalogs.Models("new")
	if len(models) != 1 || models[0].ID != "new-model" {
		t.Fatalf("fresh renamed catalog = %#v, want new-model", models)
	}
}

func TestProviderViewPasteAPIKey(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/provider add")
	// Tab to endpoint (1), then to API key (2)
	bModel.Update(testKey(tea.KeyTab))
	bModel.Update(testKey(tea.KeyTab))
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.focusIndex != int(providerFieldAPIKey) {
		t.Fatalf("expected focus on API key (index 2), got %d", view.focusIndex)
	}

	// Paste API key with leading/trailing whitespace and newline
	updated, _ := bModel.Update(tea.PasteMsg{Content: "  sk-proj-testkey123456789\r\n"})
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if got := view.apiKeyInput.Value(); got != "sk-proj-testkey123456789" {
		t.Fatalf("expected API key to be pasted and trimmed, got %q", got)
	}
}

func TestProviderViewPasteLongAPIKey(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/provider add")
	bModel.Update(testKey(tea.KeyTab))
	bModel.Update(testKey(tea.KeyTab))

	// API key of 500+ characters (would be truncated with old 256 limit)
	longKey := "sk-" + strings.Repeat("a", 500)
	updated, _ := bModel.Update(tea.PasteMsg{Content: longKey})
	bModel = updated.(*bubbleModel)
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if got := view.apiKeyInput.Value(); got != longKey {
		t.Fatalf("expected full long API key (%d chars), got %d chars: %q", len(longKey), len(got), got)
	}
}

func TestProviderViewPasteEndpointAndName(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/provider add")

	// Initially focused on Name (0)
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.focusIndex != int(providerFieldName) {
		t.Fatalf("expected focus on Name (index 0), got %d", view.focusIndex)
	}
	updated, _ := bModel.Update(tea.PasteMsg{Content: "  custom-provider  \n"})
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if got := view.nameInput.Value(); got != "custom-provider" {
		t.Fatalf("expected provider name pasted and trimmed, got %q", got)
	}

	// Tab to Endpoint (1)
	bModel.Update(testKey(tea.KeyTab))
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if view.focusIndex != int(providerFieldEndpoint) {
		t.Fatalf("expected focus on Endpoint (index 1), got %d", view.focusIndex)
	}
	updated, _ = bModel.Update(tea.PasteMsg{Content: "  https://api.custom.example/v1  \n"})
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if got := view.endpointInput.Value(); got != "https://api.custom.example/v1" {
		t.Fatalf("expected endpoint pasted and trimmed, got %q", got)
	}
}

func TestProviderViewCtrlVPasteHandling(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/provider add")
	bModel.Update(testKey(tea.KeyTab))
	bModel.Update(testKey(tea.KeyTab))

	// Send Ctrl+V key press
	updated, cmd := bModel.Update(testCtrl('v'))
	bModel = updated.(*bubbleModel)
	if cmd == nil {
		t.Fatal("expected non-nil command for Ctrl+V (textinput.Paste)")
	}

	// Delivering a PasteMsg (or mock async message) updates the API key
	updated, _ = bModel.Update(tea.PasteMsg{Content: "sk-mock-key-via-ctrl-v"})
	bModel = updated.(*bubbleModel)
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if got := view.apiKeyInput.Value(); got != "sk-mock-key-via-ctrl-v" {
		t.Fatalf("expected API key pasted via Ctrl+V flow, got %q", got)
	}
}

func TestProviderViewPasteIgnoredInNonInputState(t *testing.T) {
	bModel := newTestSkillsModel(t, 1)
	bModel.executeCommand("/provider add")
	view := bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	view.state = providerStateFetching

	updated, _ := bModel.Update(tea.PasteMsg{Content: "should-not-paste"})
	bModel = updated.(*bubbleModel)
	view = bModel.panes.bottom.find(providerViewID).(*providerPaneView)
	if got := view.nameInput.Value(); got == "should-not-paste" {
		t.Fatal("paste should be ignored while fetching")
	}
}

func TestProviderViewClipboardUnavailableFeedback(t *testing.T) {
	view := newProviderPaneViewWithPreset(model.DefaultProtonmanName)
	view.focusIndex = int(providerFieldAPIKey)
	_ = view.updateFocusedInput(fmt.Errorf("no clipboard utility"))
	if view.fieldErrors[providerFieldAPIKey] == "" || !strings.Contains(view.fieldErrors[providerFieldAPIKey], "clipboard unavailable") {
		t.Fatalf("expected helpful clipboard unavailable error, got %q", view.fieldErrors[providerFieldAPIKey])
	}
}
