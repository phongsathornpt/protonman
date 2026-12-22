package openai

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/internal/providerutil"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/port"
)

func (m *LanguageModel) Stream(ctx context.Context, request domain.Request) (port.Stream, error) {
	if err := request.Validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(m.modelID) == "" {
		return nil, fmt.Errorf("%w: model id is required", domain.ErrInvalidRequest)
	}
	endpoint, encoded, err := m.encodeRequest(request)
	if err != nil {
		return nil, err
	}
	base := m.provider.options.BaseConfig()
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
			if base.APIKey != "" {
				httpReq.Header.Set("Authorization", "Bearer "+base.APIKey)
			}
			providerutil.SetUserAgent(httpReq, base.UserAgent)
		},
		ParseError: func(status int, body []byte, headers http.Header) *domain.ProviderError {
			return providerError(m.Provider(), status, body, headers)
		},
		OnSuccess: func(resp *http.Response) (port.Stream, error) {
			return newStream(resp.Body, responseMetadata(m.Provider(), resp.Header), request.Options.IncludeRawChunks, m.Provider()), nil
		},
	})
}

func responseMetadata(provider string, headers http.Header) domain.ProviderMetadata {
	return providerutil.BuildResponseMetadata(provider, headers, map[string]string{
		"request_id":    "x-request-id",
		"organization":  "openai-organization",
		"project":       "openai-project",
		"processing_ms": "openai-processing-ms",
	}, "")
}
