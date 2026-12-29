package domain_test

import (
	"crypto/x509"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func TestProviderQuotaErrorsAreNotRetryable(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		code    string
		message string
	}{
		{"openai insufficient_quota", 429, "insufficient_quota", "You exceeded your current quota"},
		{"openai billing hard limit", 429, "billing_hard_limit_reached", "Billing hard limit has been reached"},
		{"anthropic credit balance", 400, "invalid_request_error", "Your credit balance is too low to access the Anthropic API"},
		{"generic quota_exceeded", 429, "quota_exceeded", "Monthly quota exceeded"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := domain.NewProviderError("openai", tc.status, tc.code, tc.message)
			if err.Kind != domain.ErrorQuota {
				t.Fatalf("Kind = %q, want %q", err.Kind, domain.ErrorQuota)
			}
			if err.Retryable {
				t.Fatalf("quota error should not be retryable: %#v", err)
			}
		})
	}
}

func TestProviderHTTP408IsRetryableTransport(t *testing.T) {
	err := domain.NewProviderError("openai", http.StatusRequestTimeout, "", "request timeout")
	if err.Kind != domain.ErrorTransport || !err.Retryable {
		t.Fatalf("408 error = %#v, want retryable transport", err)
	}
}

func TestProviderHTMLGatewayBodyIsSanitized(t *testing.T) {
	htmlBody := "<!DOCTYPE html><html><head><title>502 Bad Gateway</title></head><body><h1>502 Bad Gateway</h1></body></html>"
	err := domain.NewProviderError("openai", http.StatusBadGateway, "", htmlBody)
	if err.Kind != domain.ErrorOverloaded || !err.Retryable {
		t.Fatalf("502 HTML error = %#v, want retryable overloaded", err)
	}
	if strings.Contains(strings.ToLower(err.Message), "<html") || strings.Contains(strings.ToLower(err.Message), "<!doctype") {
		t.Fatalf("HTML markup leaked into Message: %q", err.Message)
	}
	if !strings.Contains(err.Message, "HTTP 502") {
		t.Fatalf("expected HTTP status in sanitized message, got %q", err.Message)
	}
}

func TestTransportErrorNonRetryableCauses(t *testing.T) {
	cases := []struct {
		name      string
		cause     error
		retryable bool
	}{
		{"x509 unknown authority", x509.UnknownAuthorityError{}, false},
		{"unsupported protocol scheme", &url.Error{Op: "Post", URL: "ftp://example.com", Err: errors.New(`unsupported protocol scheme "ftp"`)}, false},
		{"missing protocol scheme", &url.Error{Op: "Post", URL: "example.com/v1", Err: errors.New("missing protocol scheme")}, false},
		{"transient network reset", errors.New("read tcp: connection reset by peer"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := domain.NewTransportError("custom", tc.cause)
			if err.Retryable != tc.retryable {
				t.Fatalf("Retryable = %v, want %v for cause %v", err.Retryable, tc.retryable, tc.cause)
			}
		})
	}
}

func TestRetryDelayWithJitterStaysWithinBounds(t *testing.T) {
	policy := domain.RetryPolicy{
		BaseBackoff: 10 * time.Second,
		MaxBackoff:  60 * time.Second,
		JitterRatio: 0.2,
	}
	minBound := 8 * time.Second
	maxBound := 12 * time.Second
	seen := make(map[time.Duration]struct{})
	for i := 0; i < 40; i++ {
		got := domain.RetryDelay(1, policy)
		if got < minBound || got > maxBound {
			t.Fatalf("jittered delay = %v, want within [%v, %v]", got, minBound, maxBound)
		}
		seen[got] = struct{}{}
	}
	if len(seen) < 2 {
		t.Fatalf("expected jittered delays to vary, got only %d distinct value(s)", len(seen))
	}
}
