//go:build desktop_wails

package controller

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
)

func TestDescribePromptFailureUsesStructuredProviderData(t *testing.T) {
	t.Run("rate limit includes countdown and request id", func(t *testing.T) {
		data, _ := json.Marshal(acpProviderErrorData{
			Code:         "model_rate_limited",
			Kind:         "rate_limit",
			Provider:     "openai",
			Model:        "gpt-5",
			StatusCode:   429,
			Retryable:    true,
			RetryAfterMs: 15000,
			RequestID:    "req_123",
			Message:      "Too many requests",
		})
		err := &acpclient.RPCError{Code: -32603, Message: "openai error (rate_limit): Too many requests", Data: data}
		got := describePromptFailure(err)
		if got.Title != "Rate limit exceeded" {
			t.Fatalf("Title = %q, want Rate limit exceeded", got.Title)
		}
		if !strings.Contains(got.Text, "~15s") || !strings.Contains(got.Text, "req_123") {
			t.Fatalf("Text = %q, want countdown and request id", got.Text)
		}
	})

	t.Run("quota exceeded shows billing guidance", func(t *testing.T) {
		data, _ := json.Marshal(acpProviderErrorData{
			Code:       "model_quota_exceeded",
			Kind:       "quota",
			Provider:   "openai",
			StatusCode: 429,
			Retryable:  false,
			Message:    "You exceeded your current quota",
		})
		err := &acpclient.RPCError{Code: -32603, Message: "quota", Data: data}
		got := describePromptFailure(err)
		if got.Title != "Quota exceeded" {
			t.Fatalf("Title = %q, want Quota exceeded", got.Title)
		}
		if !strings.Contains(strings.ToLower(got.Text), "billing") {
			t.Fatalf("Text = %q, want billing guidance", got.Text)
		}
	})

	t.Run("non-retryable transport suggests base URL and TLS check", func(t *testing.T) {
		data, _ := json.Marshal(acpProviderErrorData{
			Code:      "network_unavailable",
			Kind:      "transport",
			Provider:  "custom",
			Retryable: false,
			Message:   "x509: certificate signed by unknown authority",
		})
		err := &acpclient.RPCError{Code: -32603, Message: "tls error", Data: data}
		got := describePromptFailure(err)
		if got.Title != "Provider connection failed" {
			t.Fatalf("Title = %q, want Provider connection failed", got.Title)
		}
		if !strings.Contains(got.Text, "TLS") {
			t.Fatalf("Text = %q, want TLS guidance", got.Text)
		}
	})
}
