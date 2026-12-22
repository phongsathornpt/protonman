package providerutil

import (
	"net/http"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func TestBaseConfigNormalizeDefaults(t *testing.T) {
	var cfg BaseConfig
	cfg.Normalize("https://api.example.com/v1")

	if cfg.BaseURL != "https://api.example.com/v1" {
		t.Fatalf("BaseURL = %q, want https://api.example.com/v1", cfg.BaseURL)
	}
	if cfg.HTTPClient == nil {
		t.Fatal("HTTPClient should not be nil")
	}
	if cfg.HTTPClient.Timeout != 0 {
		t.Fatalf("HTTPClient.Timeout = %v, want 0 (stream lifetime bounded by ctx)", cfg.HTTPClient.Timeout)
	}
	transport, ok := cfg.HTTPClient.Transport.(*http.Transport)
	if !ok || transport == nil {
		t.Fatalf("HTTPClient.Transport = %T, want *http.Transport", cfg.HTTPClient.Transport)
	}
	if transport == http.DefaultTransport {
		t.Fatal("HTTPClient.Transport must not alias http.DefaultTransport")
	}
	if transport.ResponseHeaderTimeout <= 0 || transport.TLSHandshakeTimeout <= 0 || transport.IdleConnTimeout <= 0 {
		t.Fatalf("expected positive transport timeouts, got header=%v tls=%v idle=%v",
			transport.ResponseHeaderTimeout, transport.TLSHandshakeTimeout, transport.IdleConnTimeout)
	}
	if cfg.MaxRetries != 0 {
		t.Fatalf("MaxRetries = %d, want 0", cfg.MaxRetries)
	}
	if cfg.RetryBackoff != 0 || cfg.MaxRetryBackoff != 0 || cfg.MaxRetryAfter != 0 {
		t.Fatalf("retry fields should stay zero for defaultRetryDelays, got backoff=%v max=%v after=%v",
			cfg.RetryBackoff, cfg.MaxRetryBackoff, cfg.MaxRetryAfter)
	}
	wantDelays := []time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second, 60 * time.Second}
	policy := cfg.RetryPolicy()
	for i, want := range wantDelays {
		if got := domain.RetryDelay(i+1, policy); got != want {
			t.Fatalf("RetryDelay(%d) = %v, want %v", i+1, got, want)
		}
	}
}

func TestBaseConfigNormalizeTrimsTrailingSlash(t *testing.T) {
	cfg := BaseConfig{BaseURL: "  https://api.example.com/v1/// "}
	cfg.Normalize("https://fallback.example.com")

	if cfg.BaseURL != "https://api.example.com/v1" {
		t.Fatalf("BaseURL = %q, want https://api.example.com/v1", cfg.BaseURL)
	}
}

func TestBaseConfigNormalizeClonesHeadersAndDelays(t *testing.T) {
	headers := http.Header{"X-Custom": []string{"original"}}
	delays := []time.Duration{100 * time.Millisecond}
	cfg := BaseConfig{
		Headers:     headers,
		RetryDelays: delays,
	}
	cfg.Normalize("https://api.example.com")

	headers.Set("X-Custom", "mutated")
	delays[0] = 5 * time.Second

	if cfg.Headers.Get("X-Custom") != "original" {
		t.Fatalf("Headers mutated: %q", cfg.Headers.Get("X-Custom"))
	}
	if cfg.RetryDelays[0] != 100*time.Millisecond {
		t.Fatalf("RetryDelays mutated: %v", cfg.RetryDelays[0])
	}
}

func TestBaseConfigRetryPolicy(t *testing.T) {
	cfg := BaseConfig{
		RetryBackoff:      2 * time.Second,
		RetryPostFirstGap: 500 * time.Millisecond,
		MaxRetryBackoff:   30 * time.Second,
		MaxRetryAfter:     15 * time.Second,
		RetryDelays:       []time.Duration{time.Second, 2 * time.Second},
	}
	policy := cfg.RetryPolicy()

	if policy.BaseBackoff != 2*time.Second {
		t.Fatalf("BaseBackoff = %v", policy.BaseBackoff)
	}
	if policy.PostFirstRetryGap != 500*time.Millisecond {
		t.Fatalf("PostFirstRetryGap = %v", policy.PostFirstRetryGap)
	}
	if policy.MaxBackoff != 30*time.Second {
		t.Fatalf("MaxBackoff = %v", policy.MaxBackoff)
	}
	if policy.MaxRetryAfter != 15*time.Second {
		t.Fatalf("MaxRetryAfter = %v", policy.MaxRetryAfter)
	}
	if len(policy.RetryDelays) != 2 || policy.RetryDelays[0] != time.Second {
		t.Fatalf("RetryDelays = %v", policy.RetryDelays)
	}
}
