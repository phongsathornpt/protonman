package failure

import "strings"

// RateLimitClass distinguishes rate-limit guidance without exposing
// provider-specific enums to presentation adapters.
type RateLimitClass string

const (
	RateLimitTransient RateLimitClass = "transient"
	RateLimitFreeUsage RateLimitClass = "free_usage"
	RateLimitGoUsage   RateLimitClass = "go_usage"
)

// OpenCodeGoURL is the clean subscription link shown in usage-limit guidance.
// Provider error payloads often append tracking query parameters that are not
// useful in user-facing copy.
const OpenCodeGoURL = "https://opencode.ai/go"

// RateLimitNotice is human-facing rate-limit copy shared by the TUI and
// desktop adapters so both surfaces explain the same failure consistently.
type RateLimitNotice struct {
	Class       RateLimitClass
	Title       string
	Badge       string
	Message     string
	Suggestions []string
	Code        string
	Retryable   bool
}

// TransientRateLimitNotice returns the default guidance for a generic 429.
func TransientRateLimitNotice() RateLimitNotice {
	return rateLimitNotice(RateLimitTransient)
}

// ClassifyRateLimit detects rate-limit and OpenCode usage-limit failures from
// raw provider or ACP error text and returns user-facing guidance. It matches
// both human wording ("rate limit") and wire identifiers ("rate_limit",
// "FreeUsageLimitError") so adapters do not leak transport/payload noise.
func ClassifyRateLimit(raw string) (RateLimitNotice, bool) {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" {
		return RateLimitNotice{}, false
	}
	switch {
	case containsAny(lower, "gousagelimiterror", "go usage limit"):
		return rateLimitNotice(RateLimitGoUsage), true
	case containsAny(lower,
		"freeusagelimiterror",
		"free usage limit",
		"free-model usage limit",
		"free model usage limit",
		"free limit reached",
		"free quota",
		"opencode.ai/go",
	):
		return rateLimitNotice(RateLimitFreeUsage), true
	case containsAny(lower, "rate_limit", "rate limit", "ratelimit", "too many requests") ||
		containsAny(lower, "status 429", "status: 429", "status=429", "code 429", "code: 429", "code=429", "http 429"):
		return rateLimitNotice(RateLimitTransient), true
	default:
		return RateLimitNotice{}, false
	}
}

func rateLimitNotice(class RateLimitClass) RateLimitNotice {
	switch class {
	case RateLimitFreeUsage:
		return RateLimitNotice{
			Class:   RateLimitFreeUsage,
			Title:   "OpenCode Free Limit Reached",
			Badge:   "FREE_USAGE_LIMIT",
			Message: "OpenCode's free usage limit has been reached. Wait for it to reset, switch to another model or provider, or subscribe to OpenCode Go: " + OpenCodeGoURL,
			Suggestions: []string{
				"Wait for the free limit to reset, then retry",
				"Switch models with /model or choose another provider with /provider",
				"Subscribe to OpenCode Go: " + OpenCodeGoURL,
			},
			Code:      "429",
			Retryable: false,
		}
	case RateLimitGoUsage:
		return RateLimitNotice{
			Class:   RateLimitGoUsage,
			Title:   "OpenCode Go Limit Reached",
			Badge:   "GO_USAGE_LIMIT",
			Message: "Your OpenCode Go usage limit has been reached. Wait for the limit window to reset, or switch to another model or provider.",
			Suggestions: []string{
				"Wait for the usage window to reset, then retry",
				"Switch models with /model or choose another provider with /provider",
			},
			Code:      "429",
			Retryable: false,
		}
	default:
		return RateLimitNotice{
			Class:   RateLimitTransient,
			Title:   "Rate Limit Exceeded",
			Badge:   "429 RATE_LIMIT",
			Message: "The provider is temporarily rate limiting requests. Wait a moment, then retry, or switch to another model or provider.",
			Suggestions: []string{
				"Wait a moment, then retry",
				"Switch models with /model or choose another provider with /provider",
			},
			Code:      "429",
			Retryable: true,
		}
	}
}

func containsAny(text string, values ...string) bool {
	for _, value := range values {
		if strings.Contains(text, value) {
			return true
		}
	}
	return false
}
