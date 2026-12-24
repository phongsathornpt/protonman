package agent

import (
	"testing"

	domain "github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/shared/failure"
)

func TestClassifyProviderFailureUsesCentralModelCodes(t *testing.T) {
	tests := []struct {
		err  error
		code failure.Code
		text string
	}{
		{domain.NewProviderError("openai", 400, "invalid_request", "unsupported field"), failure.CodeModelInvalidRequest, "invalid model request"},
		{domain.NewProviderError("openai", 429, "rate_limit", "slow down"), failure.CodeModelRateLimited, "rate limited"},
		{domain.NewProviderError("openai", 404, "model_not_found", "missing"), failure.CodeModelUnavailable, "model unavailable"},
	}
	for _, tt := range tests {
		got, ok := classifyProviderFailure(tt.err)
		if !ok || got.Code != tt.code {
			t.Fatalf("classifyProviderFailure(%v) = %+v, %v", tt.err, got, ok)
		}
		if providerFailureSummary(got.Code) != tt.text {
			t.Fatalf("providerFailureSummary(%q) = %q, want %q", got.Code, providerFailureSummary(got.Code), tt.text)
		}
	}
}
