package diagnostic

import (
	"crypto/x509"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func TestClassifyTypedProviderErrorPreservesMetadata(t *testing.T) {
	t.Run("rate limit with retry-after and request id", func(t *testing.T) {
		err := domain.NewProviderError("anthropic", http.StatusTooManyRequests, "rate_limit_error", "too many requests")
		err.ModelID = "claude-sonnet-4"
		err.RequestID = "req_abc123"
		err.RateLimit = &domain.RateLimitInfo{RetryAfter: 18 * time.Second}

		got := Classify(err, "anthropic", "claude-sonnet-4")
		if got.Kind != KindRateLimit {
			t.Fatalf("Kind = %q, want %q", got.Kind, KindRateLimit)
		}
		if got.Code != "429" {
			t.Fatalf("Code = %q, want 429", got.Code)
		}
		if !strings.Contains(got.Message, "18s") {
			t.Fatalf("Message = %q, want retry-after wait hint", got.Message)
		}
		if !strings.Contains(got.RawDetails, "req_abc123") {
			t.Fatalf("RawDetails = %q, want request_id preserved", got.RawDetails)
		}
	})

	t.Run("quota exhaustion is non-retryable", func(t *testing.T) {
		err := domain.NewProviderError("openai", http.StatusTooManyRequests, "insufficient_quota", "You exceeded your current quota")
		got := Classify(err, "openai", "gpt-5")
		if got.Kind != KindQuotaExceeded || got.Retryable {
			t.Fatalf("got = %+v, want non-retryable KindQuotaExceeded", got)
		}
	})

	t.Run("non-retryable TLS transport gives config guidance", func(t *testing.T) {
		err := domain.NewTransportError("custom", x509.UnknownAuthorityError{})
		got := Classify(err, "custom", "my-model")
		if got.Kind != KindStreamTimeout || got.Retryable {
			t.Fatalf("got = %+v, want non-retryable transport error", got)
		}
		if !strings.Contains(strings.ToLower(got.Message), "tls") {
			t.Fatalf("Message = %q, want TLS guidance", got.Message)
		}
	})
}
