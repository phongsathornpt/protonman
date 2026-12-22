package provider

import (
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
)

func NormalizePresetID(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1":
		return modelconfig.DefaultProtonmanName
	case "2":
		return modelconfig.DefaultOpenCodeName
	case "3":
		return modelconfig.DefaultOpenCodeGoName
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func KeyPlaceholder(p modelconfig.SupportedProviderPreset) string {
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
		label = string(modelconfig.ProviderProtocolOpenAI)
	}
	if strings.TrimSpace(presetID) == "" && label == string(modelconfig.ProviderProtocolOpenAI) {
		return "openai-compatible"
	}
	return label
}
