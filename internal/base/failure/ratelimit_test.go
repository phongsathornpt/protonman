package failure

import (
	"strings"
	"testing"
)

func TestClassifyRateLimitOpenCodeFreeUsage(t *testing.T) {
	raw := "ACP error -32603: Internal error: stream model round 1: opencode (free) error (rate_limit, FreeUsageLimitError): Free usage limit reached. Free models work in OpenCode (https://opencode.ai); subscribe to OpenCode Go to keep going: https://opencode.ai/go?utm_source=gateway&utm_medium=refusal&utm_campaign=free-limit"
	notice, ok := ClassifyRateLimit(raw)
	if !ok {
		t.Fatal("free usage limit was not classified as a rate limit")
	}
	if notice.Class != RateLimitFreeUsage {
		t.Fatalf("class = %q, want %q", notice.Class, RateLimitFreeUsage)
	}
	if notice.Title != "OpenCode Free Limit Reached" {
		t.Fatalf("title = %q", notice.Title)
	}
	if !strings.Contains(notice.Message, "switch to another model or provider") || !strings.Contains(notice.Message, OpenCodeGoURL) {
		t.Fatalf("message missing actionable guidance: %q", notice.Message)
	}
	for _, noise := range []string{"ACP error", "-32603", "stream model round", "utm_", "FreeUsageLimitError"} {
		if strings.Contains(notice.Message, noise) || strings.Contains(notice.Title, noise) {
			t.Fatalf("user-facing copy leaked %q: title=%q message=%q", noise, notice.Title, notice.Message)
		}
	}
	if notice.Retryable {
		t.Fatal("free usage limit should not be presented as immediately retryable")
	}
}

func TestClassifyRateLimitGenericVariants(t *testing.T) {
	for _, raw := range []string{
		"provider returned status 429: too many requests",
		"provider error (rate_limit): slow down",
		"Rate limit exceeded for this endpoint",
		"http 429 from gateway",
	} {
		notice, ok := ClassifyRateLimit(raw)
		if !ok {
			t.Fatalf("not classified as rate limit: %q", raw)
		}
		if notice.Class != RateLimitTransient || notice.Title != "Rate Limit Exceeded" || !notice.Retryable {
			t.Fatalf("ClassifyRateLimit(%q) = %+v", raw, notice)
		}
		if !strings.Contains(notice.Message, "Wait a moment, then retry") {
			t.Fatalf("generic message missing retry guidance: %q", notice.Message)
		}
	}
}

func TestClassifyRateLimitGoUsage(t *testing.T) {
	notice, ok := ClassifyRateLimit("opencode error (rate_limit, GoUsageLimitError): usage exhausted")
	if !ok || notice.Class != RateLimitGoUsage {
		t.Fatalf("notice = %+v, ok=%v", notice, ok)
	}
	if notice.Title != "OpenCode Go Limit Reached" || notice.Retryable {
		t.Fatalf("unexpected Go usage notice: %+v", notice)
	}
}

func TestClassifyRateLimitDoesNotMatchUnrelatedFailures(t *testing.T) {
	for _, raw := range []string{
		"",
		"model not found",
		"insufficient_quota",
		"context_length_exceeded",
		"provider server overloaded",
	} {
		if notice, ok := ClassifyRateLimit(raw); ok {
			t.Fatalf("ClassifyRateLimit(%q) unexpectedly matched: %+v", raw, notice)
		}
	}
}
