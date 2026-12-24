package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/phongsathornpt/protonman/apps/cli/internal/base/runtimepolicy"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelcatalog"
	"github.com/phongsathornpt/protonman/packages/shared/secretredact"
	"github.com/phongsathornpt/protonman/packages/shared/strutil"
)

const (
	maxDiscoveryRedirects      = 10
	maxDiscoveryErrorScanBytes = 4096
	maxDiscoveryErrorBodyBytes = 256
)

var discoveryANSIRE = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)

// RemoteModel is provider-neutral discovered model metadata.
type RemoteModel = modelcatalog.RemoteModel

// ErrUnauthorized indicates that a remote provider rejected credentials (HTTP 401).
var ErrUnauthorized = errors.New("authentication failed (401)")

// OpenCodeInferenceFreeModels returns a copy of the documented keyless chat
// model seed. The Inference API does not expose a public /models contract, so
// discovery must not probe that endpoint and turn a route mismatch into a 404.
func OpenCodeInferenceFreeModels() []RemoteModel {
	return modelcatalog.OpenCodeInferenceFreeModels()
}

// IsFreeModel reports whether a given model ID represents an OpenCode free-tier model.
func IsFreeModel(id string) bool {
	return modelcatalog.IsFreeModel(id)
}

// FetchModelsOption configures provider model discovery.
type FetchModelsOption func(*http.Client)

// WithDiscoveryTimeout overrides the model-discovery HTTP timeout.
func WithDiscoveryTimeout(timeout time.Duration) FetchModelsOption {
	return func(client *http.Client) {
		if timeout > 0 {
			client.Timeout = timeout
		}
	}
}

// FetchProviderModels queries an OpenAI-compatible provider model endpoint.
func FetchProviderModels(ctx context.Context, baseURL string, apiKey string, options ...FetchModelsOption) ([]RemoteModel, error) {
	return FetchProviderModelsForProtocol(ctx, ProviderProtocolOpenAI, baseURL, apiKey, options...)
}

// FetchProviderModelsForProtocol queries the model catalog using protocol-specific authentication and response mapping.
func FetchProviderModelsForProtocol(ctx context.Context, protocol ProviderProtocol, baseURL string, apiKey string, options ...FetchModelsOption) ([]RemoteModel, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		if protocol == ProviderProtocolAnthropic {
			baseURL = DefaultAnthropicEndpoint
		} else {
			baseURL = DefaultProtonmanEndpoint
		}
	}

	client := &http.Client{
		Timeout:       runtimepolicy.ModelDiscoveryTimeout,
		CheckRedirect: discoveryCheckRedirect,
	}
	for _, option := range options {
		if option != nil {
			option(client)
		}
	}

	// The keyless OpenCode Inference endpoint now exposes a full model
	// catalog. Use it as-is when reachable, but keep the documented free-model
	// seed as an offline/endpoint-mismatch fallback rather than failing the
	// picker.
	if protocol == ProviderProtocolOpenAI && IsOpenCodeInferenceEndpoint(baseURL) {
		entries, err := fetchCatalogFromURL(ctx, client, baseURL+"/models", apiKey)
		if err == nil {
			if models := modelsFromEntries(entries); len(models) > 0 {
				return models, nil
			}
		}
		return OpenCodeInferenceFreeModels(), nil
	}

	if protocol == ProviderProtocolOpenAI && (IsOpenCodeZenEndpoint(baseURL) || IsOpenCodeGoEndpoint(baseURL)) {
		if strings.TrimSpace(apiKey) == "" {
			return nil, fmt.Errorf("%w: OpenCode Zen/Go requires an API key", ErrUnauthorized)
		}
		entries, err := fetchCatalogFromURL(ctx, client, baseURL+"/models", apiKey)
		if err != nil {
			return nil, err
		}
		models := modelsFromEntries(entries)
		if len(models) == 0 {
			return nil, errors.New("no models returned by OpenCode catalog")
		}
		return models, nil
	}

	if protocol == ProviderProtocolAnthropic {
		return fetchAnthropicModels(ctx, client, baseURL, apiKey)
	}

	// 1. Try standard /models endpoint with Bearer auth (or without auth if apiKey is empty)
	modelsEndpoint := baseURL + "/models"
	models, err := fetchModelsFromURL(ctx, client, modelsEndpoint, apiKey)
	if err == nil && len(models) > 0 {
		return models, nil
	}

	// If 401 Unauthorized, return error directly to let user check their key
	if err != nil && errors.Is(err, ErrUnauthorized) {
		return nil, err
	}

	// 2. Try /public/models fallback (e.g. for protonman public catalog)
	publicEndpoint := baseURL + "/public/models"
	publicModels, publicErr := fetchModelsFromURL(ctx, client, publicEndpoint, "")
	if publicErr == nil && len(publicModels) > 0 {
		return publicModels, nil
	}

	if err != nil {
		return nil, err
	}
	return nil, errors.New("no models returned by endpoint")
}

func fetchModelsFromURL(ctx context.Context, client *http.Client, urlStr string, apiKey string) ([]RemoteModel, error) {
	entries, err := fetchCatalogFromURL(ctx, client, urlStr, apiKey)
	if err != nil {
		return nil, err
	}
	return modelsFromEntries(entries), nil
}

func fetchCatalogFromURL(ctx context.Context, client *http.Client, urlStr string, apiKey string) ([]catalogEntry, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch models: %w", err)
	}
	defer resp.Body.Close()

	const maxCatalogBytes = 1024 * 1024
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if len(body) > maxCatalogBytes {
		return nil, fmt.Errorf("model catalog response exceeds %d bytes", maxCatalogBytes)
	}

	if resp.StatusCode == http.StatusUnauthorized {
		return nil, fmt.Errorf("%w: invalid or missing API key", ErrUnauthorized)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, formatDiscoveryStatusError(resp.StatusCode, body, apiKey)
	}

	return decodeCatalogEntries(body)
}

func fetchAnthropicModels(ctx context.Context, client *http.Client, baseURL string, apiKey string) ([]RemoteModel, error) {
	endpoint := strings.TrimRight(baseURL, "/")
	if strings.HasSuffix(endpoint, "/v1") {
		endpoint += "/models"
	} else {
		endpoint += "/v1/models"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create anthropic models request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("anthropic-version", "2023-06-01")
	if strings.TrimSpace(apiKey) != "" {
		req.Header.Set("x-api-key", apiKey)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch anthropic models: %w", err)
	}
	defer resp.Body.Close()
	const maxCatalogBytes = 1024 * 1024
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read anthropic models response: %w", err)
	}
	if len(body) > maxCatalogBytes {
		return nil, fmt.Errorf("anthropic model catalog response exceeds %d bytes", maxCatalogBytes)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, fmt.Errorf("%w: invalid or missing API key", ErrUnauthorized)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, formatDiscoveryStatusError(resp.StatusCode, body, apiKey)
	}
	var payload struct {
		Data []struct {
			ID             string `json:"id"`
			DisplayName    string `json:"display_name"`
			MaxInputTokens int    `json:"max_input_tokens"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decode anthropic models response: %w", err)
	}
	if len(payload.Data) == 0 {
		return nil, errors.New("no models returned by endpoint")
	}
	models := make([]RemoteModel, 0, len(payload.Data))
	for _, item := range payload.Data {
		name := item.DisplayName
		if strings.TrimSpace(name) == "" {
			name = item.ID
		}
		models = append(models, RemoteModel{ID: item.ID, Name: name, MaxInputTokens: item.MaxInputTokens, Provider: DefaultAnthropicName})
	}
	return models, nil
}

func discoveryCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxDiscoveryRedirects {
		return fmt.Errorf("stopped after %d redirects", maxDiscoveryRedirects)
	}
	scheme := strings.ToLower(req.URL.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("unsupported redirect scheme %q", req.URL.Scheme)
	}
	if len(via) == 0 {
		return nil
	}
	initial := via[0].URL
	prev := via[len(via)-1].URL
	if (strings.EqualFold(initial.Scheme, "https") || strings.EqualFold(prev.Scheme, "https")) && scheme != "https" {
		return errors.New("refusing redirect downgrade from https to http")
	}
	if !sameOrigin(initial, req.URL) || !sameOrigin(prev, req.URL) {
		req.Header.Del("Authorization")
		req.Header.Del("x-api-key")
		req.Header.Del("Cookie")
		req.Header.Del("Proxy-Authorization")
	}
	return nil
}

func sameOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Hostname(), b.Hostname()) &&
		effectiveURLPort(a) == effectiveURLPort(b)
}

func effectiveURLPort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	switch strings.ToLower(u.Scheme) {
	case "http":
		return "80"
	case "https":
		return "443"
	default:
		return ""
	}
}

func formatDiscoveryStatusError(status int, body []byte, apiKey string) error {
	summary := sanitizeDiscoveryErrorBody(body, apiKey)
	if summary == "" {
		return fmt.Errorf("endpoint returned status %d", status)
	}
	return fmt.Errorf("endpoint returned status %d: %s", status, summary)
}

func sanitizeDiscoveryErrorBody(body []byte, apiKey string) string {
	if len(body) == 0 {
		return ""
	}
	truncated := len(body) > maxDiscoveryErrorScanBytes
	if truncated {
		body = body[:maxDiscoveryErrorScanBytes]
	}
	text := strings.ToValidUTF8(string(body), "")
	text = discoveryANSIRE.ReplaceAllString(text, " ")
	if key := strings.TrimSpace(apiKey); len(key) >= 4 {
		text = strings.ReplaceAll(text, key, secretredact.Marker)
	}
	text = secretredact.Redact(text)
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return ""
	}
	if len(text) > maxDiscoveryErrorBodyBytes {
		return strutil.TruncateBytes(text, maxDiscoveryErrorBodyBytes, "…")
	}
	if truncated {
		return strutil.TruncateBytes(text, maxDiscoveryErrorBodyBytes-len("…"), "") + "…"
	}
	return text
}
