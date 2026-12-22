package provider

import (
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
)

type EditorDraft struct {
	PresetID       string
	Name           string
	Endpoint       string
	KeyPlaceholder string
	ProviderType   string
	RequiresAPIKey bool
	FocusField     Field
}

func NewEditorDraft(preset string) EditorDraft {
	preset = strings.ToLower(strings.TrimSpace(preset))
	draft := EditorDraft{
		KeyPlaceholder: "API key (optional)…",
		ProviderType:   string(modelconfig.ProviderProtocolOpenAI),
		FocusField:     FieldName,
	}
	if p := modelconfig.LookupPreset(preset); p != nil {
		draft.PresetID = p.ID
		draft.Name = p.ID
		draft.Endpoint = p.BaseURL
		draft.KeyPlaceholder = KeyPlaceholder(*p)
		draft.ProviderType = string(p.Protocol)
		draft.RequiresAPIKey = p.RequiresKey
	} else if preset == "opencode-free" || preset == "free" {
		draft.PresetID = modelconfig.DefaultOpenCodeName
		draft.Name = modelconfig.DefaultOpenCodeName
		draft.Endpoint = modelconfig.DefaultOpenCodeEndpoint
	} else if preset != "" {
		draft.Name = preset
	}
	if draft.Name != "" && draft.Endpoint != "" {
		draft.FocusField = FieldAPIKey
	}
	return draft
}
