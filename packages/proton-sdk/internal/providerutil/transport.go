package providerutil

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/port"
)

// StreamRequest configures an outbound model streaming HTTP request with retry semantics.
type StreamRequest struct {
	ProviderName   string
	ModelID        string
	Endpoint       string
	Payload        []byte
	Headers        http.Header
	SessionID      string
	HTTPClient     *http.Client
	RetryPolicy    domain.RetryPolicy
	MaxRetries     int
	PrepareRequest func(req *http.Request)
	ParseError     func(status int, body []byte, headers http.Header) *domain.ProviderError
	OnSuccess      func(resp *http.Response) (port.Stream, error)
}

const (
	defaultDialTimeout           = 30 * time.Second
	defaultTLSHandshakeTimeout   = 15 * time.Second
	defaultResponseHeaderTimeout = 60 * time.Second
	defaultIdleConnTimeout       = 90 * time.Second
)

// DefaultHTTPClient returns an HTTP client backed by a cloned DefaultTransport
// with explicit dial, TLS handshake, response-header, and idle-connection
// timeouts. Client.Timeout is left zero so long-lived SSE streams are bounded
// by request context rather than cut off mid-response.
func DefaultHTTPClient() *http.Client {
	var transport *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		transport = base.Clone()
	} else {
		transport = &http.Transport{Proxy: http.ProxyFromEnvironment}
	}
	dialer := &net.Dialer{
		Timeout:   defaultDialTimeout,
		KeepAlive: 30 * time.Second,
	}
	transport.DialContext = dialer.DialContext
	transport.TLSHandshakeTimeout = defaultTLSHandshakeTimeout
	transport.ResponseHeaderTimeout = defaultResponseHeaderTimeout
	transport.IdleConnTimeout = defaultIdleConnTimeout
	return &http.Client{Transport: transport}
}

// ExecuteStream performs the HTTP request with bounded retry and exponential backoff.
func ExecuteStream(ctx context.Context, req StreamRequest) (port.Stream, error) {
	if req.HTTPClient == nil {
		req.HTTPClient = DefaultHTTPClient()
	}
	var lastErr error
	for attempt := 0; ; attempt++ {
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, req.Endpoint, bytes.NewReader(req.Payload))
		if err != nil {
			return nil, fmt.Errorf("create %s request: %w", req.ProviderName, err)
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("Accept", "text/event-stream")
		for key, values := range req.Headers {
			for _, value := range values {
				httpReq.Header.Add(key, value)
			}
		}
		ApplySessionID(httpReq.Header, req.SessionID)
		if req.PrepareRequest != nil {
			req.PrepareRequest(httpReq)
		}

		resp, requestErr := req.HTTPClient.Do(httpReq)
		if requestErr != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			transportErr := domain.NewTransportError(req.ProviderName, requestErr)
			transportErr.ModelID = req.ModelID
			lastErr = transportErr
		} else {
			if resp.StatusCode == http.StatusOK {
				return req.OnSuccess(resp)
			}
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
			resp.Body.Close()
			var providerErr *domain.ProviderError
			if req.ParseError != nil {
				providerErr = req.ParseError(resp.StatusCode, body, resp.Header)
			} else {
				providerErr = domain.NewProviderError(req.ProviderName, resp.StatusCode, "", string(body))
			}
			if providerErr != nil {
				if providerErr.ModelID == "" {
					providerErr.ModelID = req.ModelID
				}
				if providerErr.RequestID == "" {
					providerErr.RequestID = ExtractRequestID(resp.Header)
				}
				lastErr = providerErr
			}
		}

		if attempt >= req.MaxRetries {
			return nil, lastErr
		}
		decision := domain.DecideRetry(lastErr, attempt+1, req.RetryPolicy)
		if !decision.Retry {
			return nil, lastErr
		}
		retryEvent := domain.RetryEvent{
			Provider:   req.ProviderName,
			ModelID:    req.ModelID,
			Reason:     string(decision.Reason),
			Attempt:    attempt + 1,
			MaxRetries: req.MaxRetries,
			Delay:      decision.Delay,
		}
		if providerErr, ok := lastErr.(*domain.ProviderError); ok && providerErr != nil {
			retryEvent.StatusCode = providerErr.StatusCode
			retryEvent.RequestID = providerErr.RequestID
		}
		domain.ObserveRetry(ctx, retryEvent)
		if err := domain.WaitForRetry(ctx, decision.Delay); err != nil {
			return nil, err
		}
	}
}

const SessionIDHeader = "X-Session-Id"

// ApplySessionID applies the canonical request-scoped session identity after
// provider custom headers, so arbitrary headers cannot silently override it.
func ApplySessionID(headers http.Header, sessionID string) {
	if headers == nil {
		return
	}
	if sessionID = strings.TrimSpace(sessionID); sessionID != "" {
		headers.Set(SessionIDHeader, sessionID)
	}
}
