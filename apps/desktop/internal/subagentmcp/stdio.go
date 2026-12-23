package subagentmcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	EnvBridgeURL   = "PROTONMAN_BRIDGE_URL"
	EnvBridgeToken = "PROTONMAN_BRIDGE_TOKEN"

	maxLineBytes   = 2 << 20
	defaultTimeout = 6 * time.Minute
)

// RunStdio bridges newline-delimited MCP JSON-RPC 2.0 on stdin/stdout to the
// Desktop controller's authenticated loopback HTTP MCP endpoint. Requests run
// concurrently so notifications/cancelled can abort an in-flight tools/call.
func RunStdio(ctx context.Context, stdin io.Reader, stdout io.Writer, getenv func(string) string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if getenv == nil {
		return errors.New("subagent MCP bridge requires environment lookup")
	}
	bridgeURL := strings.TrimSpace(getenv(EnvBridgeURL))
	token := strings.TrimSpace(getenv(EnvBridgeToken))
	if bridgeURL == "" || token == "" {
		return fmt.Errorf("missing %s or %s", EnvBridgeURL, EnvBridgeToken)
	}
	client := &http.Client{Timeout: defaultTimeout}
	var writeMu sync.Mutex
	var wg sync.WaitGroup

	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 64<<10), maxLineBytes)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		payload := append([]byte(nil), line...)
		wg.Add(1)
		go func() {
			defer wg.Done()
			respBody, err := postRPC(ctx, client, bridgeURL, token, payload)
			if err != nil {
				if errLine := formatTransportError(payload, err); len(errLine) > 0 {
					writeMu.Lock()
					_, _ = stdout.Write(errLine)
					_, _ = stdout.Write([]byte{'\n'})
					writeMu.Unlock()
				}
				return
			}
			trimmed := bytes.TrimSpace(respBody)
			if len(trimmed) == 0 {
				return
			}
			writeMu.Lock()
			_, _ = stdout.Write(trimmed)
			_, _ = stdout.Write([]byte{'\n'})
			writeMu.Unlock()
		}()
	}
	wg.Wait()
	return scanner.Err()
}

func postRPC(ctx context.Context, client *http.Client, bridgeURL, token string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, bridgeURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxLineBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusNoContent {
		return nil, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("bridge HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return data, nil
}

func formatTransportError(reqBody []byte, callErr error) []byte {
	var envelope struct {
		ID json.RawMessage `json:"id"`
	}
	if err := json.Unmarshal(reqBody, &envelope); err != nil || len(bytes.TrimSpace(envelope.ID)) == 0 {
		return nil
	}
	resp := map[string]any{
		"jsonrpc": "2.0",
		"id":      json.RawMessage(envelope.ID),
		"error": map[string]any{
			"code":    -32000,
			"message": callErr.Error(),
		},
	}
	out, err := json.Marshal(resp)
	if err != nil {
		return nil
	}
	return out
}
