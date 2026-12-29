package providerutil

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

// BuildResponseMetadata extracts selected response headers and rate-limit
// metadata into a provider-keyed ProviderMetadata map.
func BuildResponseMetadata(provider string, headers http.Header, fieldHeaders map[string]string, fallbackRequestIDHeader string) domain.ProviderMetadata {
	values := map[string]any{}
	for key, header := range fieldHeaders {
		if value := strings.TrimSpace(headers.Get(header)); value != "" {
			values[key] = value
		}
	}
	if fallbackRequestIDHeader != "" {
		if _, hasReqID := values["request_id"]; !hasReqID {
			if value := strings.TrimSpace(headers.Get(fallbackRequestIDHeader)); value != "" {
				values["request_id"] = value
			}
		}
	}
	if rateLimit := ParseRateLimitHeaders(headers, time.Now()); rateLimit != nil {
		values["rate_limit"] = rateLimit
	}
	if len(values) == 0 {
		return nil
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return nil
	}
	return domain.ProviderMetadata{provider: raw}
}

// NormalizeModelIDLeaf lowercases, trims, and strips any leading routing prefix.
func NormalizeModelIDLeaf(id string) string {
	lower := strings.ToLower(strings.TrimSpace(id))
	if idx := strings.LastIndex(lower, "/"); idx >= 0 {
		return lower[idx+1:]
	}
	return lower
}

// ExtractRequestID returns the first non-empty provider request identifier
// from standard response headers (request-id, x-request-id, cf-ray).
func ExtractRequestID(headers http.Header) string {
	if headers == nil {
		return ""
	}
	for _, key := range []string{"request-id", "x-request-id", "cf-ray"} {
		if value := strings.TrimSpace(headers.Get(key)); value != "" {
			return value
		}
	}
	return ""
}

// SetUserAgent sets User-Agent on req when userAgent is non-empty.
func SetUserAgent(req *http.Request, userAgent string) {
	if req != nil && strings.TrimSpace(userAgent) != "" {
		req.Header.Set("User-Agent", userAgent)
	}
}
