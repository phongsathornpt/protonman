package provider

import (
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
)

func TestBuildSelectionEntriesOrdersConfiguredBeforePresets(t *testing.T) {
	providers := map[string]config.ProviderConfig{
		"zeta":  {Name: "Zeta", BaseURL: "https://z.example"},
		"alpha": {Name: "Alpha", BaseURL: "https://a.example"},
	}
	entries := BuildSelectionEntries(providers, "zeta")
	if len(entries) < 3 {
		t.Fatalf("entries = %d, want configured, presets, and custom", len(entries))
	}
	if entries[0].Name != "alpha" || entries[1].Name != "zeta" {
		t.Fatalf("configured order = %q, %q", entries[0].Name, entries[1].Name)
	}
	if !entries[1].IsActive {
		t.Fatal("active configured provider not marked active")
	}
}
func TestBuildSelectionEntriesMarksOpenCodeFree(t *testing.T) {
	providers := map[string]config.ProviderConfig{
		model.DefaultOpenCodeName: {Name: model.DefaultOpenCodeName, BaseURL: model.DefaultOpenCodeEndpoint},
	}
	entries := BuildSelectionEntries(providers, model.DefaultOpenCodeName)
	if len(entries) == 0 || !entries[0].IsFree {
		t.Fatalf("OpenCode entry = %+v, want free", entries)
	}
}

func TestBuildSelectionEntriesMarksMissingKey(t *testing.T) {
	providers := map[string]config.ProviderConfig{
		model.DefaultProtonmanName: {Name: model.DefaultProtonmanName, BaseURL: model.DefaultProtonmanEndpoint},
	}
	entries := BuildSelectionEntries(providers, model.DefaultProtonmanName)
	if len(entries) == 0 || !entries[0].NeedsKey {
		t.Fatalf("Protonman without key: NeedsKey = %+v", entries)
	}
	keyed := map[string]config.ProviderConfig{
		model.DefaultProtonmanName: {Name: model.DefaultProtonmanName, BaseURL: model.DefaultProtonmanEndpoint, APIKey: "plk-test"},
	}
	entries = BuildSelectionEntries(keyed, model.DefaultProtonmanName)
	if len(entries) == 0 || entries[0].NeedsKey {
		t.Fatalf("Protonman with key: NeedsKey = %+v", entries)
	}
	presetOnly := BuildSelectionEntries(nil, model.DefaultProtonmanName)
	found := false
	for _, entry := range presetOnly {
		if entry.Name == model.DefaultProtonmanName && entry.Kind == SelectionPreset && entry.NeedsKey {
			found = true
		}
	}
	if !found {
		t.Fatal("expected unconfigured Protonman preset to need a key")
	}
}

func TestBuildSelectionEntriesIncludesOnlySupportedPresetsAndCustom(t *testing.T) {
	entries := BuildSelectionEntries(nil, "")
	if len(entries) != 4 {
		t.Fatalf("entries len = %d, want 4 (protonman, opencode, opencode-go, custom): %+v", len(entries), entries)
	}
	wantNames := []string{model.DefaultProtonmanName, model.DefaultOpenCodeName, model.DefaultOpenCodeGoName, "custom"}
	for i, want := range wantNames {
		if entries[i].Name != want {
			t.Fatalf("entry[%d].Name = %q, want %q", i, entries[i].Name, want)
		}
	}
	if entries[3].DisplayName != "+ Custom OpenAI-Compatible" {
		t.Fatalf("custom DisplayName = %q, want '+ Custom OpenAI-Compatible'", entries[3].DisplayName)
	}
}

func TestActiveSelectionIndexFallsBackToFirst(t *testing.T) {
	entries := []SelectionEntry{{Name: "a"}, {Name: "b", IsActive: true}}
	if got := ActiveSelectionIndex(entries); got != 1 {
		t.Fatalf("active index = %d, want 1", got)
	}
	if got := ActiveSelectionIndex([]SelectionEntry{{Name: "a"}}); got != 0 {
		t.Fatalf("fallback index = %d, want 0", got)
	}
}
