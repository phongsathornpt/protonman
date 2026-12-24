package runtime

import (
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
)

func testOpenCodeCatalog() []model.RemoteModel {
	return []model.RemoteModel{
		{ID: "nemotron-3.5-lightning-free"},
		{ID: "big-pickle"},
		{ID: "claude-sonnet-5"},
	}
}

func TestModelSetupOpenCodeWithoutKeyShowsAllLiveModels(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.providers = map[string]config.ProviderConfig{"opencode": {Name: "opencode", BaseURL: model.DefaultOpenCodeEndpoint}}
	m.activeProvider = "opencode"
	m.modelCatalogs.Set("opencode", testOpenCodeCatalog())
	view := newModelSetupPaneView(m)
	if got := len(view.allModels); got != len(testOpenCodeCatalog()) {
		t.Fatalf("visible OpenCode models = %d, want all %d", got, len(testOpenCodeCatalog()))
	}
}

func TestModelSetupOpenCodeWithKeyShowsAll(t *testing.T) {
	m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
	m.providers = map[string]config.ProviderConfig{"opencode": {
		Name: "opencode", BaseURL: model.DefaultOpenCodeEndpoint, APIKey: "oc-key",
	}}
	m.activeProvider = "opencode"
	m.modelCatalogs.Set("opencode", testOpenCodeCatalog())
	view := newModelSetupPaneView(m)
	if got := len(view.allModels); got != len(testOpenCodeCatalog()) {
		t.Fatalf("visible OpenCode models = %d, want all %d", got, len(testOpenCodeCatalog()))
	}
}

func TestProviderEditorOpenCodeShowsAllFetchedModels(t *testing.T) {
	view := newProviderPaneViewWithConfig(config.ProviderConfig{
		Name: "opencode", BaseURL: model.DefaultOpenCodeEndpoint, APIKey: "oc-key",
	})
	view.setFetchedModels(testOpenCodeCatalog())
	if got := len(view.models); got != len(testOpenCodeCatalog()) {
		t.Fatalf("provider editor models = %d, want all %d", got, len(testOpenCodeCatalog()))
	}
	noKey := newProviderPaneViewWithPreset("opencode")
	noKey.setFetchedModels(testOpenCodeCatalog())
	if got := len(noKey.models); got != len(testOpenCodeCatalog()) {
		t.Fatalf("keyless provider editor models = %d, want all %d", got, len(testOpenCodeCatalog()))
	}
}
