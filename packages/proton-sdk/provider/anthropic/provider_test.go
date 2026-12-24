package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	domain "github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	usecase "github.com/phongsathornpt/protonman/packages/proton-sdk/usecase"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestAnthropicStreamTextAndRequestMapping(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("x-api-key"); got != "secret" {
			t.Fatalf("x-api-key = %q", got)
		}
		if got := r.Header.Get("anthropic-version"); got != DefaultAPIVersion {
			t.Fatalf("anthropic-version = %q", got)
		}
		var body requestBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Model != "claude-test" || body.MaxTokens != 321 || body.System != "system instruction" {
			t.Fatalf("unexpected body: %#v", body)
		}
		if len(body.Messages) != 1 || body.Messages[0].Role != "user" || len(body.Messages[0].Content) != 2 {
			t.Fatalf("unexpected messages: %#v", body.Messages)
		}
		if body.Messages[0].Content[1].Type != "image" || body.Messages[0].Content[1].Source == nil || body.Messages[0].Content[1].Source.MediaType != "image/png" {
			t.Fatalf("unexpected image block: %#v", body.Messages[0].Content[1])
		}
		if len(body.Tools) != 1 || body.Tools[0].Name != "read" {
			t.Fatalf("unexpected tools: %#v", body.Tools)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Request-Id", "req-anthropic-1")
		_, _ = w.Write([]byte("data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":10,\"output_tokens\":0,\"cache_read_input_tokens\":2}}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hello\"}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"content_block_stop\",\"index\":0}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":3}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer server.Close()

	model := NewProvider(ProviderOptions{BaseURL: server.URL, APIKey: "secret"}).Model("claude-test")
	stream, err := model.Stream(context.Background(), domain.Request{
		Messages: []domain.Message{{Role: domain.RoleSystem, Content: "system instruction"}, {Role: domain.RoleUser, Parts: []domain.ContentPart{{Type: domain.ContentPartText, Text: "look"}, {Type: domain.ContentPartImage, MIMEType: "image/png", Data: "YWJj"}}}},
		Tools:    []domain.Tool{{Name: "read", Description: "read file", InputSchema: map[string]any{"type": "object"}}},
		Options:  domain.ModelOptions{MaxOutputTokens: 321},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	result, err := usecase.CollectStep(context.Background(), stream)
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "hello" || result.FinishReason != domain.FinishStop || result.Usage.InputTokens != 10 || result.Usage.OutputTokens != 3 || result.Usage.CachedInputTokens != 2 {
		t.Fatalf("unexpected result: %#v", result)
	}
	if got := string(result.ProviderMetadata["anthropic"]); !strings.Contains(got, `"request_id":"req-anthropic-1"`) {
		t.Fatalf("provider metadata = %s", got)
	}
}

func TestAnthropicSessionIDHeaderPersistsAcrossRetries(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if got := r.Header.Get("X-Session-Id"); got != "session-456" {
			t.Fatalf("attempt %d X-Session-Id = %q", attempts, got)
		}
		if attempts == 1 {
			http.Error(w, "temporary", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"type\":\"message_stop\"}\n\n")
	}))
	defer server.Close()

	model := NewProvider(ProviderOptions{
		BaseURL: server.URL, MaxRetries: 1, RetryBackoff: time.Millisecond,
		Headers: http.Header{"X-Session-Id": []string{"wrong-session"}},
	}).Model("claude-test")
	stream, err := model.Stream(context.Background(), domain.Request{
		Messages: []domain.Message{{Role: domain.RoleUser, Content: "hi"}},
		Metadata: domain.RequestMetadata{SessionID: " session-456 "},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
}

func TestAnthropicStreamToolCall(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":5,\"output_tokens\":0}}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"tool_use\",\"id\":\"toolu_1\",\"name\":\"read\",\"input\":{}}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\\\"path\\\":\"}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"\\\"README.md\\\"}\"}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"content_block_stop\",\"index\":0}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"tool_use\"},\"usage\":{\"output_tokens\":8}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer server.Close()

	model := NewProvider(ProviderOptions{BaseURL: server.URL}).Model("claude-test")
	stream, err := model.Stream(context.Background(), domain.Request{Messages: []domain.Message{{Role: domain.RoleUser, Content: "inspect"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	result, err := usecase.CollectStep(context.Background(), stream)
	if err != nil {
		t.Fatal(err)
	}
	if result.FinishReason != domain.FinishToolCalls || len(result.ToolCalls) != 1 {
		t.Fatalf("unexpected result: %#v", result)
	}
	call := result.ToolCalls[0]
	if call.ID != "toolu_1" || call.Name != "read" || string(call.Arguments) != `{"path":"README.md"}` {
		t.Fatalf("unexpected call: %#v", call)
	}
}

func TestAnthropicMapsToolResultToUserBlock(t *testing.T) {
	body, err := buildRequest("claude-test", domain.Request{Messages: []domain.Message{
		{Role: domain.RoleAssistant, ToolCalls: []domain.ToolCall{{ID: "toolu_1", Name: "read", Arguments: json.RawMessage(`{"path":"README.md"}`)}}},
		{Role: domain.RoleTool, ToolCallID: "toolu_1", ToolName: "read", Content: "failed", ToolResultIsError: true},
	}}, DefaultMaxTokens)
	if err != nil {
		t.Fatal(err)
	}
	if len(body.Messages) != 2 || body.Messages[0].Content[0].Type != "tool_use" || body.Messages[1].Role != "user" || body.Messages[1].Content[0].Type != "tool_result" || body.Messages[1].Content[0].ToolUseID != "toolu_1" || !body.Messages[1].Content[0].IsError {
		t.Fatalf("unexpected messages: %#v", body.Messages)
	}
}

func TestAnthropicMapsToolResultWithImageBlock(t *testing.T) {
	body, err := buildRequest("claude-test", domain.Request{Messages: []domain.Message{
		{Role: domain.RoleAssistant, ToolCalls: []domain.ToolCall{{ID: "toolu_1", Name: "read", Arguments: json.RawMessage(`{"path":"screen.png"}`)}}},
		{Role: domain.RoleTool, ToolCallID: "toolu_1", ToolName: "read", Parts: []domain.ContentPart{
			{Type: domain.ContentPartText, Text: "image analysis summary"},
			{Type: domain.ContentPartImage, MIMEType: "image/png", Data: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="},
		}},
	}}, DefaultMaxTokens)
	if err != nil {
		t.Fatal(err)
	}
	if len(body.Messages) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(body.Messages))
	}
	toolResult := body.Messages[1].Content[0]
	if toolResult.Type != "tool_result" || toolResult.ToolUseID != "toolu_1" {
		t.Fatalf("unexpected tool result: %#v", toolResult)
	}
	blocks, ok := toolResult.Content.([]contentBlock)
	if !ok || len(blocks) != 2 {
		t.Fatalf("expected []contentBlock of len 2, got %#v", toolResult.Content)
	}
	if blocks[0].Type != "text" || blocks[0].Text != "image analysis summary" {
		t.Fatalf("block 0 text mismatch: %#v", blocks[0])
	}
	if blocks[1].Type != "image" || blocks[1].Source == nil || blocks[1].Source.MediaType != "image/png" || blocks[1].Source.Data == "" {
		t.Fatalf("block 1 image mismatch: %#v", blocks[1])
	}
}

func TestAnthropicHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"type":"error","error":{"type":"authentication_error","message":"bad key"}}`, http.StatusUnauthorized)
	}))
	defer server.Close()
	model := NewProvider(ProviderOptions{BaseURL: server.URL}).Model("claude-test")
	_, err := model.Stream(context.Background(), domain.Request{Messages: []domain.Message{{Role: domain.RoleUser, Content: "hi"}}})
	if err == nil {
		t.Fatal("expected error")
	}
	var providerErr *domain.ProviderError
	if !errors.As(err, &providerErr) {
		t.Fatalf("error = %T, want *domain.ProviderError", err)
	}
	if providerErr.Kind != domain.ErrorAuthentication || providerErr.StatusCode != http.StatusUnauthorized || providerErr.Code != "authentication_error" {
		t.Fatalf("provider error = %#v", providerErr)
	}
}
func TestAnthropicStreamErrorIsNormalized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"busy\"}}\n\n"))
	}))
	defer server.Close()

	stream, err := NewProvider(ProviderOptions{BaseURL: server.URL}).Model("claude-test").Stream(context.Background(), domain.Request{Messages: []domain.Message{{Role: domain.RoleUser, Content: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	_, err = stream.Next(context.Background())
	var providerErr *domain.ProviderError
	if !errors.As(err, &providerErr) || providerErr.Kind != domain.ErrorOverloaded || providerErr.Code != "overloaded_error" || !providerErr.Retryable {
		t.Fatalf("stream error = %#v (%v)", providerErr, err)
	}
}
func TestAnthropicStreamServerErrorIsRetryableOverload(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"error\",\"error\":{\"type\":\"server_error\",\"message\":\"Upstream request failed\"}}\n\n"))
	}))
	defer server.Close()

	stream, err := NewProvider(ProviderOptions{BaseURL: server.URL}).Model("claude-test").Stream(context.Background(), domain.Request{Messages: []domain.Message{{Role: domain.RoleUser, Content: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	_, err = stream.Next(context.Background())
	var providerErr *domain.ProviderError
	if !errors.As(err, &providerErr) || providerErr.Kind != domain.ErrorOverloaded || !providerErr.Retryable {
		t.Fatalf("stream error = %#v (%v)", providerErr, err)
	}
}
func TestAnthropicAppliesProviderOptions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["max_tokens"] != float64(222) || body["service_tier"] != "auto" {
			t.Fatalf("body = %#v", body)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer server.Close()

	model := NewProvider(ProviderOptions{BaseURL: server.URL}).Model("claude-test")
	stream, err := model.Stream(context.Background(), domain.Request{
		Messages: []domain.Message{{Role: domain.RoleUser, Content: "hi"}},
		Options:  domain.ModelOptions{MaxOutputTokens: 222, ProviderOptions: domain.ProviderOptions{"anthropic": json.RawMessage(`{"service_tier":"auto"}`)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
}

func TestAnthropicProviderOptionsCannotOverrideCanonicalFields(t *testing.T) {
	model := NewProvider(ProviderOptions{BaseURL: "http://127.0.0.1"}).Model("claude-test")
	_, err := model.Stream(context.Background(), domain.Request{
		Messages: []domain.Message{{Role: domain.RoleUser, Content: "hi"}},
		Options:  domain.ModelOptions{ProviderOptions: domain.ProviderOptions{"anthropic": json.RawMessage(`{"max_tokens":1}`)}},
	})
	if err == nil || !strings.Contains(err.Error(), "cannot override canonical request field") {
		t.Fatalf("error = %v", err)
	}
}

func TestAnthropicCapabilities(t *testing.T) {
	model := NewProvider(ProviderOptions{}).Model("claude-test")
	caps := model.Capabilities()
	if !caps.Streaming || !caps.Tools || !caps.Vision || !caps.ProviderOptions || !caps.RawChunks {
		t.Fatalf("Capabilities() = %#v", caps)
	}
	if !caps.ToolResultErrors {
		t.Fatalf("Capabilities() = %#v, want tool result errors", caps)
	}
}

func TestAnthropicAppliesToolProviderOptions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		tools, _ := body["tools"].([]any)
		toolObj, _ := tools[0].(map[string]any)
		cache, _ := toolObj["cache_control"].(map[string]any)
		if cache["type"] != "ephemeral" {
			t.Fatalf("tool = %#v, want cache_control", toolObj)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer server.Close()
	model := NewProvider(ProviderOptions{BaseURL: server.URL}).Model("claude-test")
	stream, err := model.Stream(context.Background(), domain.Request{
		Messages: []domain.Message{{Role: domain.RoleUser, Content: "hi"}},
		Tools:    []domain.Tool{{Name: "lookup", Description: "lookup", ProviderOptions: domain.ProviderOptions{"anthropic": json.RawMessage(`{"cache_control":{"type":"ephemeral"}}`)}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
}

func TestAnthropicToolProviderOptionsCannotOverrideCanonicalFields(t *testing.T) {
	model := NewProvider(ProviderOptions{BaseURL: "http://127.0.0.1"}).Model("claude-test")
	_, err := model.Stream(context.Background(), domain.Request{
		Messages: []domain.Message{{Role: domain.RoleUser, Content: "hi"}},
		Tools:    []domain.Tool{{Name: "lookup", Description: "lookup", ProviderOptions: domain.ProviderOptions{"anthropic": json.RawMessage(`{"name":"other"}`)}}},
	})
	if err == nil || !strings.Contains(err.Error(), "cannot override canonical") {
		t.Fatalf("error = %v, want protected tool field error", err)
	}
}

func TestAnthropicIncludesRawChunksOnRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":1,\"output_tokens\":0}}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer server.Close()
	stream, err := NewProvider(ProviderOptions{BaseURL: server.URL}).Model("claude-test").Stream(context.Background(), domain.Request{
		Messages: []domain.Message{{Role: domain.RoleUser, Content: "hi"}},
		Options:  domain.ModelOptions{IncludeRawChunks: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	var events []domain.Event
	for {
		event, err := stream.Next(context.Background())
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, event)
	}
	if len(events) != 4 || events[0].Kind != domain.EventRaw || events[1].Kind != domain.EventUsage || events[2].Kind != domain.EventRaw || events[3].Kind != domain.EventFinish {
		t.Fatalf("events = %#v", events)
	}
	if !strings.Contains(string(events[0].RawData), `"message_start"`) {
		t.Fatalf("raw = %q", events[0].RawData)
	}
}

func TestBuildRequestRequiresInitialToolUse(t *testing.T) {
	body, err := buildRequest("claude-test", domain.Request{
		Messages: []domain.Message{{Role: domain.RoleUser, Content: "inspect"}},
		Tools:    []domain.Tool{{Name: "read", Description: "read file", InputSchema: map[string]any{"type": "object"}}},
		Options:  domain.ModelOptions{ToolChoice: domain.ToolChoiceRequired},
	}, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if body.ToolChoice == nil || body.ToolChoice.Type != "any" {
		t.Fatalf("tool choice = %#v, want any", body.ToolChoice)
	}
}

func TestAnthropicEncodesAdaptiveReasoningEffort(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		thinking, _ := body["thinking"].(map[string]any)
		output, _ := body["output_config"].(map[string]any)
		if thinking["type"] != "adaptive" || output["effort"] != "high" {
			t.Fatalf("body = %#v", body)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer server.Close()

	model := NewProvider(ProviderOptions{BaseURL: server.URL}).Model("claude-opus-5")
	stream, err := model.Stream(context.Background(), domain.Request{
		Messages: []domain.Message{{Role: domain.RoleUser, Content: "hi"}},
		Options:  domain.ModelOptions{ReasoningEffort: domain.ReasoningHigh},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
}

func TestAnthropicRejectsReasoningNone(t *testing.T) {
	model := NewProvider(ProviderOptions{BaseURL: "http://127.0.0.1"}).Model("claude-opus-5")
	_, err := model.Stream(context.Background(), domain.Request{
		Messages: []domain.Message{{Role: domain.RoleUser, Content: "hi"}},
		Options:  domain.ModelOptions{ReasoningEffort: domain.ReasoningNone},
	})
	if err == nil || !strings.Contains(err.Error(), "does not support reasoning effort") {
		t.Fatalf("error = %v", err)
	}
}

func TestAnthropicRetryHonorsRetryAfter(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			w.Header().Set("Retry-After", "0")
			http.Error(w, `{"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`, http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"type\":\"message_stop\"}\n\n")
	}))
	defer server.Close()

	model := NewProvider(ProviderOptions{BaseURL: server.URL, MaxRetries: 1, RetryBackoff: time.Millisecond}).Model("claude-test")
	stream, err := model.Stream(context.Background(), domain.Request{Messages: []domain.Message{{Role: domain.RoleUser, Content: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
}

func TestAnthropicCancellationPreservesContextError(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	_, err := NewProvider(ProviderOptions{BaseURL: "https://example.test", HTTPClient: client}).Model("claude-test").Stream(ctx, domain.Request{Messages: []domain.Message{{Role: domain.RoleUser, Content: "hi"}}})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want context deadline exceeded", err)
	}
}

func TestAnthropicResponseMetadataIncludesRateLimit(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	headers := http.Header{
		"Request-Id":                             []string{"req_123"},
		"Anthropic-Ratelimit-Requests-Limit":     []string{"50"},
		"Anthropic-Ratelimit-Requests-Remaining": []string{"7"},
		"Anthropic-Ratelimit-Requests-Reset":     []string{now.Add(time.Minute).Format(time.RFC3339)},
	}
	metadata := anthropicResponseMetadata(headers)
	var payload struct {
		RequestID string                `json:"request_id"`
		RateLimit *domain.RateLimitInfo `json:"rate_limit"`
	}
	if err := json.Unmarshal(metadata["anthropic"], &payload); err != nil {
		t.Fatal(err)
	}
	if payload.RequestID != "req_123" || payload.RateLimit == nil || payload.RateLimit.Limit == nil || *payload.RateLimit.Limit != 50 || payload.RateLimit.Remaining == nil || *payload.RateLimit.Remaining != 7 {
		t.Fatalf("metadata = %#v", payload)
	}
}

func TestAnthropicRejectsAdaptiveReasoningOnLegacyModel(t *testing.T) {
	_, err := buildRequest("claude-sonnet-4-5-20250929", domain.Request{
		Messages: []domain.Message{{Role: domain.RoleUser, Content: "hi"}},
		Options:  domain.ModelOptions{ReasoningEffort: domain.ReasoningHigh},
	}, 1024)
	if err == nil || !strings.Contains(err.Error(), "does not support adaptive thinking") {
		t.Fatalf("error = %v", err)
	}
}

func TestAnthropicRejectsForcedToolChoiceOnUnsupportedModels(t *testing.T) {
	for _, modelID := range []string{"claude-fable-5-1", "claude-mythos-5-1"} {
		_, err := buildRequest(modelID, domain.Request{
			Messages: []domain.Message{{Role: domain.RoleUser, Content: "inspect"}},
			Tools:    []domain.Tool{{Name: "read", Description: "read file", InputSchema: map[string]any{"type": "object"}}},
			Options:  domain.ModelOptions{ToolChoice: domain.ToolChoiceRequired},
		}, 1024)
		if err == nil || !strings.Contains(err.Error(), "does not support forced tool choice") {
			t.Fatalf("model %s error = %v", modelID, err)
		}
	}
}
