package modelcatalog

import (
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
)

func TestResolvePrimaryModelDefaultsAndFreeModels(t *testing.T) {
	selection, providers := ResolvePrimaryModelDefaults(modelconfig.Selection{}, nil)
	if selection.Provider != modelconfig.DefaultOpenCodeName {
		t.Fatalf("Provider = %q, want %q", selection.Provider, modelconfig.DefaultOpenCodeName)
	}
	if selection.Default != modelconfig.DefaultOpenCodeModel {
		t.Fatalf("Default = %q, want %q", selection.Default, modelconfig.DefaultOpenCodeModel)
	}
	if _, ok := providers[modelconfig.DefaultOpenCodeName]; !ok {
		t.Fatal("default OpenCode provider was not populated")
	}
	if !IsFreeModel("nemotron-3-super-free") || !IsFreeModel("big-pickle") || IsFreeModel("gpt-5") ||
		IsFreeModel("proton/deepseek-v4.1-flash") || !IsFreeModel("openrouter/model:free") || !IsFreeModel("cline/deepseek-v4.1-flash") {
		t.Fatal("IsFreeModel returned unexpected classification")
	}
	seed := OpenCodeInferenceFreeModels()
	if len(seed) == 0 {
		t.Fatal("OpenCodeInferenceFreeModels returned empty slice")
	}
	seed[0].ID = "mutated"
	if OpenCodeInferenceFreeModels()[0].ID == "mutated" {
		t.Fatal("OpenCodeInferenceFreeModels did not return a defensive copy")
	}
}
