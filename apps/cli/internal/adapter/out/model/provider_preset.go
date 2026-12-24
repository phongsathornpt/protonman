package model

import "github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"

type ProviderProtocol = modelconfig.ProviderProtocol

const (
	ProviderProtocolOpenAI    = modelconfig.ProviderProtocolOpenAI
	ProviderProtocolAnthropic = modelconfig.ProviderProtocolAnthropic

	// DefaultProtonmanName is the canonical provider label for Protonman.
	DefaultProtonmanName     = modelconfig.DefaultProtonmanName
	DefaultProtonmanEndpoint = modelconfig.DefaultProtonmanEndpoint

	// DefaultOpenCodeName is the canonical provider label for the keyless
	// OpenCode Inference API. The authenticated Zen route is a separate preset.
	DefaultOpenCodeName     = modelconfig.DefaultOpenCodeName
	DefaultOpenCodeEndpoint = modelconfig.DefaultOpenCodeEndpoint
	DefaultOpenCodeModel    = modelconfig.DefaultOpenCodeModel

	// OpenCodeInferenceEndpoint is the documented keyless free chat route.
	OpenCodeInferenceEndpoint = modelconfig.OpenCodeInferenceEndpoint
	// OpenCodeZenEndpoint and OpenCodeGoEndpoint require an OpenCode API key
	// and expose model-specific upstream transports.
	OpenCodeZenEndpoint = modelconfig.OpenCodeZenEndpoint
	OpenCodeGoEndpoint  = modelconfig.OpenCodeGoEndpoint

	// DefaultOpenCodeGoName is the canonical provider label for OpenCode Go.
	DefaultOpenCodeGoName = modelconfig.DefaultOpenCodeGoName

	// DefaultOpenAIName is the canonical provider label for OpenAI-compatible endpoints.
	DefaultOpenAIName     = modelconfig.DefaultOpenAIName
	DefaultOpenAIEndpoint = modelconfig.DefaultOpenAIEndpoint

	// DefaultAnthropicName is retained for internal SDK/transport wiring.
	DefaultAnthropicName     = modelconfig.DefaultAnthropicName
	DefaultAnthropicEndpoint = modelconfig.DefaultAnthropicEndpoint
)

// SupportedProviderPreset describes an out-of-the-box model provider preset.
type SupportedProviderPreset = modelconfig.SupportedProviderPreset

// SupportedPresets lists available provider presets for discovery and quick setup.
var SupportedPresets = modelconfig.SupportedPresets

// LookupPreset returns the supported provider preset by ID or name, or nil if not matched.
func LookupPreset(idOrName string) *SupportedProviderPreset {
	return modelconfig.LookupPreset(idOrName)
}

// MatchProviderPreset resolves a known provider by endpoint first, then by name.
func MatchProviderPreset(providerName, baseURL string) *SupportedProviderPreset {
	return modelconfig.MatchProviderPreset(providerName, baseURL)
}

// IsOpenCodeInferenceEndpoint reports whether baseURL targets the keyless
// OpenCode Inference API.
func IsOpenCodeInferenceEndpoint(baseURL string) bool {
	return modelconfig.IsOpenCodeInferenceEndpoint(baseURL)
}

// IsOpenCodeZenEndpoint reports whether baseURL targets authenticated Zen.
func IsOpenCodeZenEndpoint(baseURL string) bool {
	return modelconfig.IsOpenCodeZenEndpoint(baseURL)
}

// IsOpenCodeGoEndpoint reports whether baseURL targets authenticated Go.
func IsOpenCodeGoEndpoint(baseURL string) bool {
	return modelconfig.IsOpenCodeGoEndpoint(baseURL)
}

// IsProvider reports whether provider identity or endpoint maps to providerID.
func IsProvider(providerID, providerName, baseURL string) bool {
	return modelconfig.IsProvider(providerID, providerName, baseURL)
}

// ProviderHasUsableAuth reports whether a provider can be used with the supplied key.
func ProviderHasUsableAuth(providerName, baseURL, apiKey string) bool {
	return modelconfig.ProviderHasUsableAuth(providerName, baseURL, apiKey)
}

// ResolveProviderBaseURLForProtocol resolves defaults using explicit protocol
// when a custom provider name does not match a built-in preset.
func ResolveProviderBaseURLForProtocol(providerName, providerType, configuredURL string) string {
	return modelconfig.ResolveProviderBaseURLForProtocol(providerName, providerType, configuredURL)
}
