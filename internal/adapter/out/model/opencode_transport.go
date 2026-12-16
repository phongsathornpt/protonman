package model

import "strings"

// openCodeTransport describes the wire endpoint selected by a direct OpenCode
// Zen model. The SDK remains provider-neutral; this routing policy belongs in
// the CLI-owned model adapter.
type openCodeTransport uint8

const (
	openCodeTransportChat openCodeTransport = iota
	openCodeTransportResponses
	openCodeTransportMessages
)

func resolveOpenCodeTransport(providerName, baseURL, modelID string) openCodeTransport {
	if !isOpenCodeZenRoute(providerName, baseURL) {
		return openCodeTransportChat
	}

	id := modelIDLeafForTransport(modelID)
	switch {
	case hasTransportPrefix(id, "gpt-", "grok-", "muse-", "subq-"):
		return openCodeTransportResponses
	case hasTransportPrefix(id, "claude-"):
		return openCodeTransportMessages
	// Qwen models mostly use the Messages API, but a few newer entries are
	// chat-completions only; resolve those before the general qwen prefix.
	case hasTransportPrefix(id, "qwen3.8-max", "qwen3.8-omni"):
		return openCodeTransportChat
	case hasTransportPrefix(id, "qwen"):
		return openCodeTransportMessages
	case hasTransportPrefix(
		id,
		"deepseek-",
		"glm-",
		"kimi-",
		"minimax-",
		"big-pickle",
		"space-bunny-",
		"mimo-",
		"ling-",
		"nemotron-",
		"mistral-",
		"iceman-",
		"amazon-",
		"hy4-",
		"flint-",
	):
		return openCodeTransportChat
	default:
		// OpenCode's gateway translates every text model through the
		// OpenAI-compatible chat route as well, so unknown families (for
		// example Gemini on Zen/Go) use chat completions instead of being
		// rejected.
		return openCodeTransportChat
	}
}

func isOpenCodeZenRoute(providerName, baseURL string) bool {
	endpoint := strings.ToLower(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	if strings.HasSuffix(endpoint, "/zen/v1") || strings.HasSuffix(endpoint, "/zen/go/v1") {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(providerName), DefaultOpenCodeName) &&
		strings.Contains(endpoint, "opencode.ai/zen") {
		return true
	}
	return false
}

// IsOpenCodeRoute reports whether a configured route belongs to an OpenCode
// provider, including the separate keyless and authenticated endpoints.
func IsOpenCodeRoute(providerName, baseURL string) bool {
	if IsOpenCodeInferenceEndpoint(baseURL) || IsOpenCodeZenEndpoint(baseURL) || IsOpenCodeGoEndpoint(baseURL) {
		return true
	}
	// The configured provider identity remains authoritative for custom
	// endpoints and local reverse proxies. Route-specific transport selection
	// (Zen/Go versus inference) is still determined from the endpoint above.
	return strings.EqualFold(strings.TrimSpace(providerName), DefaultOpenCodeName)
}

func modelIDLeafForTransport(modelID string) string {
	modelID = strings.ToLower(strings.TrimSpace(modelID))
	if slash := strings.LastIndexByte(modelID, '/'); slash >= 0 && slash+1 < len(modelID) {
		return modelID[slash+1:]
	}
	return modelID
}

func hasTransportPrefix(modelID string, prefixes ...string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(modelID, prefix) {
			return true
		}
	}
	return false
}
