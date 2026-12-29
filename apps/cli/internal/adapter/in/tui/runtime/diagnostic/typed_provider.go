package diagnostic

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/shared/failure"
)

// classifyTypedProviderError maps a typed *domain.ProviderError directly into
// a structured diagnostic Error without losing StatusCode, RequestID,
// Retryable, or RateLimit reset metadata to regex parsing.
func classifyTypedProviderError(err error, raw, activeProvider, activeModel string) (Error, bool) {
	var providerErr *domain.ProviderError
	if !errors.As(err, &providerErr) || providerErr == nil {
		return Error{}, false
	}

	provider := strings.TrimSpace(providerErr.Provider)
	if provider == "" {
		provider = strings.TrimSpace(activeProvider)
	}
	model := strings.TrimSpace(providerErr.ModelID)
	if model == "" {
		model = strings.TrimSpace(activeModel)
	}
	statusStr := ""
	if providerErr.StatusCode > 0 {
		statusStr = strconv.Itoa(providerErr.StatusCode)
	}
	rawDetails := raw
	if providerErr.RequestID != "" && !strings.Contains(rawDetails, providerErr.RequestID) {
		rawDetails = fmt.Sprintf("%s [request_id=%s]", rawDetails, providerErr.RequestID)
	}

	switch providerErr.Kind {
	case domain.ErrorModelNotFound:
		msg := fmt.Sprintf("Model %q is not supported by provider %q.", model, provider)
		if provider == "" {
			msg = fmt.Sprintf("Model %q is not supported by the active provider.", model)
		}
		if model == "" && strings.TrimSpace(providerErr.Message) != "" {
			msg = providerErr.Message
		}
		return Error{
			Kind:    KindModelNotFound,
			Title:   "Model Not Supported",
			Badge:   "MODEL_NOT_FOUND",
			Message: msg,
			Suggestions: []string{
				"Run /model to refresh the provider model catalog",
				"Run /provider to select or reconfigure the active provider",
			},
			RawDetails: rawDetails,
			Code:       firstNonEmptyDiag(statusStr, "404"),
			Retryable:  false,
		}, true

	case domain.ErrorContextLength:
		return Error{
			Kind:    KindContextOverflow,
			Title:   "Context Window Overflow",
			Badge:   "CONTEXT_OVERFLOW",
			Message: "Input token count exceeds the maximum context length for this model.",
			Suggestions: []string{
				"Run /clear to start a fresh conversation while preserving session settings",
				"Switch to a model with a larger context window via /provider",
			},
			RawDetails: rawDetails,
			Code:       firstNonEmptyDiag(statusStr, "413"),
			Retryable:  false,
		}, true

	case domain.ErrorAuthentication:
		return Error{
			Kind:    KindAuthentication,
			Title:   "Authentication Required",
			Badge:   "401 UNAUTHORIZED",
			Message: "Provider authentication failed. The API key is missing, invalid, or expired.",
			Suggestions: []string{
				"Run /provider to configure your API key",
				"Switch to OpenCode Free tier models (no key required): /provider opencode",
			},
			RawDetails: rawDetails,
			Code:       firstNonEmptyDiag(statusStr, "401"),
			Retryable:  false,
		}, true

	case domain.ErrorPermission:
		return Error{
			Kind:    KindForbidden,
			Title:   "Access Forbidden",
			Badge:   "403 FORBIDDEN",
			Message: "Access to the requested model or API resource is forbidden for your account.",
			Suggestions: []string{
				"Check your account permissions or billing tier",
				"Switch to an available free model via /provider",
			},
			RawDetails: rawDetails,
			Code:       firstNonEmptyDiag(statusStr, "403"),
			Retryable:  false,
		}, true

	case domain.ErrorQuota:
		return Error{
			Kind:    KindQuotaExceeded,
			Title:   "Quota Exceeded",
			Badge:   "QUOTA_EXCEEDED",
			Message: "Your account quota or credit balance has been exhausted. Check your plan and billing details.",
			Suggestions: []string{
				"Check billing details on your provider dashboard",
				"Switch to another provider or OpenCode free models: /provider opencode",
			},
			RawDetails: rawDetails,
			Code:       firstNonEmptyDiag(statusStr, "429"),
			Retryable:  false,
		}, true

	case domain.ErrorRateLimit:
		if notice, matched := failure.ClassifyRateLimit(raw); matched && notice.Class != failure.RateLimitTransient {
			return Error{
				Kind:        KindRateLimit,
				Title:       notice.Title,
				Badge:       notice.Badge,
				Message:     notice.Message,
				Suggestions: append([]string(nil), notice.Suggestions...),
				RawDetails:  rawDetails,
				Code:        notice.Code,
				Retryable:   notice.Retryable,
			}, true
		}
		notice := failure.TransientRateLimitNotice()
		msg := notice.Message
		if wait := formatRateLimitWait(providerErr.RateLimit); wait != "" {
			msg = fmt.Sprintf("The provider is temporarily rate limiting requests (%s). Switch models or wait before retrying.", wait)
		}
		return Error{
			Kind:        KindRateLimit,
			Title:       notice.Title,
			Badge:       notice.Badge,
			Message:     msg,
			Suggestions: append([]string(nil), notice.Suggestions...),
			RawDetails:  rawDetails,
			Code:        firstNonEmptyDiag(statusStr, notice.Code),
			Retryable:   providerErr.Retryable,
		}, true

	case domain.ErrorOverloaded:
		codeStr := firstNonEmptyDiag(statusStr, "5xx")
		return Error{
			Kind:    KindServerOverloaded,
			Title:   "Provider Server Overloaded",
			Badge:   fmt.Sprintf("%s SERVER_ERROR", codeStr),
			Message: "The upstream provider is temporarily overloaded or experiencing an outage.",
			Suggestions: []string{
				"This is usually a temporary outage — please retry in a moment",
				"Switch to an alternative model or provider using /provider",
			},
			RawDetails: rawDetails,
			Code:       codeStr,
			Retryable:  providerErr.Retryable,
		}, true

	case domain.ErrorTransport:
		suggestions := []string{
			"Check endpoint availability and provider status",
			"Retry the request",
		}
		msg := "The network connection timed out or the provider stream disconnected unexpectedly."
		if !providerErr.Retryable {
			msg = "Failed to connect to the provider endpoint due to a TLS certificate or URL configuration error."
			suggestions = []string{
				"Run /provider to verify the Base URL scheme and TLS configuration",
				"Switch to an alternative provider using /provider",
			}
		}
		return Error{
			Kind:        KindStreamTimeout,
			Title:       "Connection / Stream Error",
			Badge:       "TRANSPORT",
			Message:     msg,
			Suggestions: suggestions,
			RawDetails:  rawDetails,
			Code:        statusStr,
			Retryable:   providerErr.Retryable,
		}, true

	case domain.ErrorInvalidRequest:
		msg := strings.TrimSpace(providerErr.Message)
		if msg == "" {
			msg = "The provider rejected the request parameters."
		}
		return Error{
			Kind:    KindInvalidPrompt,
			Title:   "Invalid Provider Request",
			Badge:   "INVALID_REQUEST",
			Message: msg,
			Suggestions: []string{
				"Check the active model capabilities or switch models via /model",
				"Retry with a simpler request or fresh session (/clear)",
			},
			RawDetails: rawDetails,
			Code:       firstNonEmptyDiag(statusStr, "400"),
			Retryable:  false,
		}, true
	}

	return Error{}, false
}

func formatRateLimitWait(info *domain.RateLimitInfo) string {
	if info == nil {
		return ""
	}
	if info.RetryAfter > 0 {
		secs := int((info.RetryAfter + time.Second - 1) / time.Second)
		if secs > 0 {
			return fmt.Sprintf("resets in ~%ds", secs)
		}
	}
	if !info.ResetAt.IsZero() {
		if remaining := time.Until(info.ResetAt); remaining > 0 {
			secs := int((remaining + time.Second - 1) / time.Second)
			return fmt.Sprintf("resets in ~%ds", secs)
		}
	}
	return ""
}

func firstNonEmptyDiag(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
