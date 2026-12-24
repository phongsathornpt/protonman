package domain_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func TestProviderErrorClassification(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
		want   domain.ErrorKind
	}{
		{401, "authentication_error", domain.ErrorAuthentication},
		{403, "permission_error", domain.ErrorPermission},
		{429, "rate_limit_error", domain.ErrorRateLimit},
		{404, "model_not_found", domain.ErrorModelNotFound},
		{401, "ModelError", domain.ErrorModelNotFound},
		{400, "context_length_exceeded", domain.ErrorContextLength},
		{529, "overloaded_error", domain.ErrorOverloaded},
	} {
		err := domain.NewProviderError("test", tc.status, tc.code, "message")
		if err.Kind != tc.want {
			t.Fatalf("status=%d code=%q kind=%q want=%q", tc.status, tc.code, err.Kind, tc.want)
		}
	}
}

func TestProviderOverloadKeywordsWithoutStatusAreRetryable(t *testing.T) {
	for _, tc := range []struct {
		code    string
		message string
	}{
		{"server_error", "Upstream request failed"},
		{"server_error", "service unavailable"},
		{"server_error", "server error"},
		{"server_is_overloaded", "busy"},
		{"api_error", "bad gateway"},
		{"api_error", "gateway timeout"},
		{"overloaded_error", "busy"},
	} {
		err := domain.NewProviderError("test", 0, tc.code, tc.message)
		if err.Kind != domain.ErrorOverloaded || !err.Retryable {
			t.Fatalf("code=%q message=%q error=%#v, want retryable overloaded", tc.code, tc.message, err)
		}
	}
}

func TestProviderOverloadWinsOverModelErrorPrefix(t *testing.T) {
	err := domain.NewProviderError("opencode", 503, "ModelError", "Model glm-4.7-free is overloaded")
	if err.Kind != domain.ErrorOverloaded || !err.Retryable {
		t.Fatalf("error=%#v, want retryable overloaded", err)
	}
}

func TestProviderModelNotFoundStillNotRetryable(t *testing.T) {
	err := domain.NewProviderError("opencode", 404, "ModelError", `Model "nope" is not supported`)
	if err.Kind != domain.ErrorModelNotFound || err.Retryable {
		t.Fatalf("error=%#v, want non-retryable model_not_found", err)
	}
}

func TestProviderStreamErrorsAreRetryableTransport(t *testing.T) {
	for _, code := range []string{"ProviderHeaderTimeoutError", "ProviderResponseStreamError"} {
		err := domain.NewProviderError("opencode", 0, code, code)
		if err.Kind != domain.ErrorTransport || !err.Retryable {
			t.Fatalf("code=%q error=%#v, want retryable transport", code, err)
		}
	}
}

func TestTransportErrorUnwrapsCause(t *testing.T) {
	cause := fmt.Errorf("network down")
	err := domain.NewTransportError("test", cause)
	if err.Kind != domain.ErrorTransport || !err.Retryable || !errors.Is(err, cause) {
		t.Fatalf("transport error = %#v", err)
	}
}

func TestParseRateLimitHeaders(t *testing.T) {
	now := time.Date(2026, 9, 8, 0, 0, 0, 0, time.UTC)
	headers := http.Header{
		"Retry-After":           []string{"12"},
		"X-RateLimit-Limit":     []string{"100"},
		"X-RateLimit-Remaining": []string{"0"},
	}
	got := domain.ParseRateLimitHeaders(headers, now)
	if got == nil || got.RetryAfter != 12*time.Second || !got.ResetAt.Equal(now.Add(12*time.Second)) {
		t.Fatalf("rate limit = %#v", got)
	}
	if got.Limit == nil || *got.Limit != 100 || got.Remaining == nil || *got.Remaining != 0 {
		t.Fatalf("rate limit counters = %#v", got)
	}
}

func TestParseRateLimitHeadersSupportsHTTPDateAndDurationReset(t *testing.T) {
	now := time.Date(2026, 9, 8, 0, 0, 0, 0, time.UTC)
	httpDate := now.Add(45 * time.Second).Format(http.TimeFormat)
	if got := domain.ParseRateLimitHeaders(http.Header{"Retry-After": []string{httpDate}}, now); got == nil || got.RetryAfter != 45*time.Second {
		t.Fatalf("HTTP-date rate limit = %#v", got)
	}
	if got := domain.ParseRateLimitHeaders(http.Header{"X-RateLimit-Reset": []string{"2.5s"}}, now); got == nil || got.RetryAfter != 2500*time.Millisecond {
		t.Fatalf("duration reset rate limit = %#v", got)
	}
}

func TestDecideRetryUsesRetryAfterAndRejectsLongWait(t *testing.T) {
	err := domain.NewProviderError("test", http.StatusTooManyRequests, "rate_limit_error", "slow down")
	err.RateLimit = &domain.RateLimitInfo{Kind: domain.RateLimitTransient, RetryAfter: 2 * time.Second}
	policy := domain.RetryPolicy{BaseBackoff: time.Millisecond, PostFirstRetryGap: 750 * time.Millisecond, MaxBackoff: time.Second, MaxRetryAfter: 5 * time.Second}
	if got := domain.DecideRetry(err, 1, policy); !got.Retry || got.Delay != 2*time.Second {
		t.Fatalf("decision = %#v", got)
	}
	err.RateLimit.RetryAfter = 10 * time.Second
	if got := domain.DecideRetry(err, 1, policy); got.Retry {
		t.Fatalf("long retry-after decision = %#v", got)
	}
}

func TestDecideRetryHonorsImmediateRetryAfter(t *testing.T) {
	err := domain.NewProviderError("test", http.StatusTooManyRequests, "rate_limit_error", "slow down")
	err.RateLimit = &domain.RateLimitInfo{RetryAfter: 0, ResetAt: time.Now()}
	policy := domain.RetryPolicy{BaseBackoff: time.Hour, MaxRetryAfter: time.Minute}
	if got := domain.DecideRetry(err, 1, policy); !got.Retry || got.Delay != 0 {
		t.Fatalf("decision = %#v, want immediate retry", got)
	}
}

func TestRetryDelayAddsCooldownAfterFirstRetry(t *testing.T) {
	policy := domain.RetryPolicy{BaseBackoff: 500 * time.Millisecond, PostFirstRetryGap: time.Second, MaxBackoff: 8 * time.Second}
	if got := domain.RetryDelay(1, policy); got != 500*time.Millisecond {
		t.Fatalf("retry 1 delay = %s, want 500ms", got)
	}
	if got := domain.RetryDelay(2, policy); got != 2*time.Second {
		t.Fatalf("retry 2 delay = %s, want 2s", got)
	}
}

func TestRetryDelayCapsInitialBackoff(t *testing.T) {
	policy := domain.RetryPolicy{BaseBackoff: 5 * time.Second, MaxBackoff: time.Second}
	if got := domain.RetryDelay(1, policy); got != time.Second {
		t.Fatalf("RetryDelay(1) = %s, want 1s", got)
	}
}

func TestRetryDelayDoesNotOverflowAtLargeRetryIndex(t *testing.T) {
	policy := domain.RetryPolicy{BaseBackoff: time.Second, MaxBackoff: 8 * time.Second}
	if got := domain.RetryDelay(int(^uint(0)>>1), policy); got != policy.MaxBackoff {
		t.Fatalf("RetryDelay(max index) = %s, want %s", got, policy.MaxBackoff)
	}
}

func TestWaitForRetryHonorsCancellationWithoutDelay(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := domain.WaitForRetry(ctx, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("WaitForRetry() = %v, want context canceled", err)
	}
}

func TestDecideRetryUsesBoundedExponentialBackoff(t *testing.T) {
	err := domain.NewProviderError("test", http.StatusServiceUnavailable, "overloaded", "busy")
	policy := domain.RetryPolicy{BaseBackoff: time.Second, MaxBackoff: 3 * time.Second}
	if got := domain.DecideRetry(err, 1, policy); got.Delay != time.Second {
		t.Fatalf("attempt 1 = %#v", got)
	}
	if got := domain.DecideRetry(err, 3, policy); got.Delay != 3*time.Second {
		t.Fatalf("attempt 3 = %#v", got)
	}
	err.Retryable = false
	if got := domain.DecideRetry(err, 1, policy); got.Retry {
		t.Fatalf("non-retryable = %#v", got)
	}
}

func TestRetryZeroPolicyUsesCanonicalDefaults(t *testing.T) {
	if domain.DefaultRetryBaseBackoff != 5*time.Second {
		t.Fatalf("DefaultRetryBaseBackoff = %v", domain.DefaultRetryBaseBackoff)
	}
	if domain.DefaultRetryMaxBackoff != 60*time.Second {
		t.Fatalf("DefaultRetryMaxBackoff = %v", domain.DefaultRetryMaxBackoff)
	}
	if domain.DefaultRetryMaxAfter != 30*time.Second {
		t.Fatalf("DefaultRetryMaxAfter = %v", domain.DefaultRetryMaxAfter)
	}
	if got := domain.RetryDelay(1, domain.RetryPolicy{}); got != domain.DefaultRetryBaseBackoff {
		t.Fatalf("RetryDelay(1, zero) = %v, want %v", got, domain.DefaultRetryBaseBackoff)
	}
	want := []time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second, 60 * time.Second}
	for retry, expected := range want {
		if got := domain.RetryDelay(retry+1, domain.RetryPolicy{}); got != expected {
			t.Fatalf("RetryDelay(%d, zero) = %v, want %v", retry+1, got, expected)
		}
	}
}

func TestObserveRetryNormalizesDeadline(t *testing.T) {
	var got domain.RetryEvent
	ctx := domain.WithRetryObserver(context.Background(), func(_ context.Context, event domain.RetryEvent) { got = event })
	started := time.Now()
	domain.ObserveRetry(ctx, domain.RetryEvent{Provider: " opencode ", ModelID: " free ", Reason: " rate_limit ", Attempt: 1, MaxRetries: 2, Delay: 25 * time.Millisecond})
	if got.Provider != "opencode" || got.ModelID != "free" || got.Reason != "rate_limit" {
		t.Fatalf("retry event = %+v", got)
	}
	if got.Attempt != 1 || got.MaxRetries != 2 || got.Phase != domain.RetryPhaseWaiting || got.Delay != 25*time.Millisecond {
		t.Fatalf("retry budget = %+v", got)
	}
	if got.RetryAt.Before(started.Add(20*time.Millisecond)) || got.RetryAt.After(time.Now().Add(30*time.Millisecond)) {
		t.Fatalf("retry deadline = %v, want about 25ms from now", got.RetryAt)
	}
}

func TestObserveRetryMarksSubsequentAttemptsAsCooldown(t *testing.T) {
	var got domain.RetryEvent
	ctx := domain.WithRetryObserver(context.Background(), func(_ context.Context, event domain.RetryEvent) { got = event })
	domain.ObserveRetry(ctx, domain.RetryEvent{Attempt: 2, MaxRetries: 2, Delay: 2 * time.Second})
	if got.Phase != domain.RetryPhaseCooldown {
		t.Fatalf("phase = %q, want cooldown", got.Phase)
	}
}

func TestWithRetryObserverComposesExistingObserver(t *testing.T) {
	var calls []string
	ctx := domain.WithRetryObserver(context.Background(), func(context.Context, domain.RetryEvent) { calls = append(calls, "first") })
	ctx = domain.WithRetryObserver(ctx, func(context.Context, domain.RetryEvent) { calls = append(calls, "second") })
	domain.ObserveRetry(ctx, domain.RetryEvent{Attempt: 1})
	if len(calls) != 2 || calls[0] != "first" || calls[1] != "second" {
		t.Fatalf("observer calls = %#v", calls)
	}
}
