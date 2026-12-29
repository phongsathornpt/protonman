package acp

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/shared/failure"
)

func TestRPCErrorForProviderErrorIncludesStructuredData(t *testing.T) {
	providerErr := domain.NewProviderError("anthropic", http.StatusTooManyRequests, "rate_limit_error", "slow down")
	providerErr.ModelID = "claude-sonnet-4"
	providerErr.RequestID = "req_xyz789"
	providerErr.RateLimit = &domain.RateLimitInfo{
		RetryAfter: 12 * time.Second,
		ResetAt:    time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC),
	}

	wrapped := fmt.Errorf("turn failed: %w", providerErr)
	rpcErr := rpcErrorFor(wrapped)
	if rpcErr.Code != CodeInternalError {
		t.Fatalf("Code = %d, want %d", rpcErr.Code, CodeInternalError)
	}
	data, ok := rpcErr.Data.(map[string]any)
	if !ok {
		t.Fatalf("Data = %T (%#v), want map[string]any", rpcErr.Data, rpcErr.Data)
	}
	if data["code"] != string(failure.CodeModelRateLimited) {
		t.Fatalf("data[code] = %v, want %q", data["code"], failure.CodeModelRateLimited)
	}
	if data["kind"] != string(domain.ErrorRateLimit) {
		t.Fatalf("data[kind] = %v, want %q", data["kind"], domain.ErrorRateLimit)
	}
	if data["provider"] != "anthropic" || data["model"] != "claude-sonnet-4" {
		t.Fatalf("provider/model = %v/%v", data["provider"], data["model"])
	}
	if data["statusCode"] != http.StatusTooManyRequests {
		t.Fatalf("statusCode = %v, want 429", data["statusCode"])
	}
	if data["requestId"] != "req_xyz789" {
		t.Fatalf("requestId = %v, want req_xyz789", data["requestId"])
	}
	if data["retryAfterMs"] != int64(12000) {
		t.Fatalf("retryAfterMs = %v, want 12000", data["retryAfterMs"])
	}
}
