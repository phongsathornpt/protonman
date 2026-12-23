package subagentmcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestRunStdioForwardsRPCAndHandlesCancelConcurrently(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	var sawCancel bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-123" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		switch req.Method {
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "notifications/cancelled":
			mu.Lock()
			sawCancel = true
			mu.Unlock()
			close(release)
			w.WriteHeader(http.StatusAccepted)
		case "tools/call":
			close(started)
			<-release
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      json.RawMessage(req.ID),
				"result":  map[string]any{"isError": true},
			})
		default:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      json.RawMessage(req.ID),
				"result":  map[string]any{"ok": true},
			})
		}
	}))
	defer srv.Close()

	in := strings.NewReader(strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"delegate_subagent"}}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":2}}`,
	}, "\n") + "\n")
	var out bytes.Buffer
	env := func(k string) string {
		switch k {
		case EnvBridgeURL:
			return srv.URL
		case EnvBridgeToken:
			return "tok-123"
		default:
			return ""
		}
	}
	if err := RunStdio(context.Background(), in, &out, env); err != nil {
		t.Fatalf("RunStdio() error = %v", err)
	}
	<-started
	mu.Lock()
	gotCancel := sawCancel
	mu.Unlock()
	if !gotCancel {
		t.Fatal("expected notifications/cancelled to be forwarded concurrently")
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 JSON-RPC responses (no output for 202 notifications), got %d: %q", len(lines), out.String())
	}
}
