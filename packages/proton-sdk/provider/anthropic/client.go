package anthropic

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/internal/providerutil"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/port"
)

func (m *LanguageModel) Stream(ctx context.Context, request domain.Request) (port.Stream, error) {
	body, err := buildRequest(m.modelID, request, m.provider.options.DefaultMaxTokens)
	if err != nil {
		return nil, err
	}
	encoded, err := providerutil.MarshalWithOptions(body, request.Options.ProviderOptions["anthropic"], "model", "messages", "system", "tools", "max_tokens", "thinking", "output_config", "stream")
	if err != nil {
		return nil, fmt.Errorf("marshal anthropic request: %w", err)
	}
	base := m.provider.options.BaseConfig()
	endpoint := messagesEndpoint(base.BaseURL)
	return providerutil.ExecuteStream(ctx, providerutil.StreamRequest{
		ProviderName: m.Provider(),
		ModelID:      m.modelID,
		Endpoint:     endpoint,
		Payload:      encoded,
		Headers:      base.Headers,
		SessionID:    request.Metadata.SessionID,
		HTTPClient:   base.HTTPClient,
		MaxRetries:   base.MaxRetries,
		RetryPolicy:  base.RetryPolicy(),
		PrepareRequest: func(httpReq *http.Request) {
			httpReq.Header.Set("anthropic-version", m.provider.options.APIVersion)
			if base.APIKey != "" {
				httpReq.Header.Set("x-api-key", base.APIKey)
			}
			providerutil.SetUserAgent(httpReq, base.UserAgent)
		},
		ParseError: func(status int, body []byte, headers http.Header) *domain.ProviderError {
			err := anthropicHTTPError(status, body)
			if err.Kind == domain.ErrorRateLimit || err.Kind == domain.ErrorOverloaded {
				err.RateLimit = providerutil.ParseRateLimitHeaders(headers, time.Now())
			}
			return err
		},
		OnSuccess: func(resp *http.Response) (port.Stream, error) {
			return newStream(resp.Body, anthropicResponseMetadata(resp.Header), request.Options.IncludeRawChunks), nil
		},
	})
}

func anthropicResponseMetadata(headers http.Header) domain.ProviderMetadata {
	return providerutil.BuildResponseMetadata("anthropic", headers, map[string]string{
		"request_id": "request-id",
	}, "x-request-id")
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
