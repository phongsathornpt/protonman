package anthropic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	sdk "github.com/phongsathornpt/protonman/proton-sdk"
	"github.com/phongsathornpt/protonman/proton-sdk/internal/providerutil"
)

func (m *LanguageModel) Stream(ctx context.Context, request sdk.Request) (sdk.Stream, error) {
	body, err := buildRequest(m.modelID, request, m.provider.options.DefaultMaxTokens)
	if err != nil {
		return nil, err
	}
	encoded, err := providerutil.MarshalWithOptions(body, request.Options.ProviderOptions["anthropic"], "model", "messages", "system", "tools", "max_tokens", "thinking", "output_config", "stream")
	if err != nil {
		return nil, fmt.Errorf("marshal anthropic request: %w", err)
	}
	endpoint := messagesEndpoint(m.provider.options.BaseURL)
	return providerutil.ExecuteStream(ctx, providerutil.StreamRequest{
		ProviderName: m.Provider(),
		ModelID:      m.modelID,
		Endpoint:     endpoint,
		Payload:      encoded,
		Headers:      m.provider.options.Headers,
		SessionID:    request.Metadata.SessionID,
		HTTPClient:   m.provider.options.HTTPClient,
		MaxRetries:   m.provider.options.MaxRetries,
		RetryPolicy: sdk.RetryPolicy{
			BaseBackoff:       m.provider.options.RetryBackoff,
			PostFirstRetryGap: m.provider.options.RetryPostFirstGap,
			MaxBackoff:        m.provider.options.MaxRetryBackoff,
			MaxRetryAfter:     m.provider.options.MaxRetryAfter,
			RetryDelays:       m.provider.options.RetryDelays,
		},
		PrepareRequest: func(httpReq *http.Request) {
			httpReq.Header.Set("anthropic-version", m.provider.options.APIVersion)
			if m.provider.options.APIKey != "" {
				httpReq.Header.Set("x-api-key", m.provider.options.APIKey)
			}
			if m.provider.options.UserAgent != "" {
				httpReq.Header.Set("User-Agent", m.provider.options.UserAgent)
			}
		},
		ParseError: func(status int, body []byte, headers http.Header) *sdk.ProviderError {
			err := anthropicHTTPError(status, body)
			err.RateLimit = sdk.ParseRateLimitHeaders(headers, time.Now())
			return err
		},
		OnSuccess: func(resp *http.Response) (sdk.Stream, error) {
			return newStream(resp.Body, anthropicResponseMetadata(resp.Header), request.Options.IncludeRawChunks), nil
		},
	})
}

func anthropicResponseMetadata(headers http.Header) sdk.ProviderMetadata {
	values := map[string]any{}
	requestID := strings.TrimSpace(headers.Get("request-id"))
	if requestID == "" {
		requestID = strings.TrimSpace(headers.Get("x-request-id"))
	}
	if requestID != "" {
		values["request_id"] = requestID
	}
	if rateLimit := sdk.ParseRateLimitHeaders(headers, time.Now()); rateLimit != nil {
		values["rate_limit"] = rateLimit
	}
	if len(values) == 0 {
		return nil
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return nil
	}
	return sdk.ProviderMetadata{"anthropic": raw}
}

func messagesEndpoint(baseURL string) string {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if strings.HasSuffix(baseURL, "/messages") {
		return baseURL
	}
	if strings.HasSuffix(baseURL, "/v1") {
		return baseURL + "/messages"
	}
	return baseURL + "/v1/messages"
}
