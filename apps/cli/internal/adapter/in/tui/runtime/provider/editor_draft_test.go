package provider

import (
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
)

func TestNewEditorDraftFromPreset(t *testing.T) {
	draft := NewEditorDraft(model.DefaultOpenCodeGoName)
	if draft.PresetID != model.DefaultOpenCodeGoName || draft.Endpoint == "" {
		t.Fatalf("opencode-go draft = %#v", draft)
	}
	if draft.FocusField != FieldAPIKey {
		t.Fatalf("focus field = %v, want API key", draft.FocusField)
	}
	if draft.ProviderType != string(model.ProviderProtocolOpenAI) {
		t.Fatalf("provider type = %q, want openai", draft.ProviderType)
	}
}

func TestNewEditorDraftFreeAlias(t *testing.T) {
	draft := NewEditorDraft("free")
	if draft.PresetID != model.DefaultOpenCodeName || draft.Name != model.DefaultOpenCodeName {
		t.Fatalf("free draft = %#v", draft)
	}
}
