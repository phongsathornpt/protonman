package provider

import (
	"strings"

	"github.com/phongsathornpt/protonman/internal/adapter/out/model"
)

func NormalizePresetID(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1":
		return model.DefaultProtonmanName
	case "2":
		return model.DefaultOpenCodeName
	case "3":
		return model.DefaultOpenCodeGoName
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func KeyPlaceholder(p model.SupportedProviderPreset) string {
	if strings.TrimSpace(p.KeyPlaceholder) != "" {
		return p.KeyPlaceholder
	}
	if !p.RequiresKey {
		return "API key (optional)…"
	}
	return "API key…"
}

func ProtocolLabel(providerType, presetID string) string {
	label := strings.ToLower(strings.TrimSpace(providerType))
	if label == "" {
		label = string(model.ProviderProtocolOpenAI)
	}
	if strings.TrimSpace(presetID) == "" && label == string(model.ProviderProtocolOpenAI) {
		return "openai-compatible"
	}
	return label
}
