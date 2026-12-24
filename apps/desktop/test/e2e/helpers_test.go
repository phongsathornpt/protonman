//go:build desktop_wails

package e2e_test

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func resolveProtonBinary(t *testing.T) string {
	t.Helper()
	if env := strings.TrimSpace(os.Getenv("PROTONMAN_BINARY")); env != "" {
		return env
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test file path")
	}
	cliDir := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..", "cli"))
	binPath := filepath.Join(t.TempDir(), "protonman")
	if runtime.GOOS == "windows" {
		binPath += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", binPath, "./cmd/protonman")
	cmd.Dir = cliDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build CLI binary for desktop E2E: %v\n%s", err, out)
	}
	return binPath
}

func newTestWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func newTestHome(t *testing.T) string {
	t.Helper()
	return t.TempDir()
}

func writeE2ETestPNG(t *testing.T, path string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	img := image.NewRGBA(image.Rect(0, 0, 8, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: uint8(32 + x*16), G: uint8(48 + y*24), B: 112, A: 255})
		}
	}
	if err := png.Encode(file, img); err != nil {
		t.Fatal(err)
	}
}

func requestMessagesContain(request map[string]any, needle string) bool {
	raw, err := json.Marshal(request["messages"])
	if err != nil {
		return false
	}
	return strings.Contains(string(raw), needle)
}

type mockLLMServer struct {
	server           *httptest.Server
	mu               sync.Mutex
	sseQueue         []string
	receivedRequests []map[string]any
}

func newMockLLMServer(t *testing.T) *mockLLMServer {
	t.Helper()
	m := &mockLLMServer{}
	m.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || strings.HasSuffix(r.URL.Path, "/models") {
			http.NotFound(w, r)
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		body, _ := io.ReadAll(r.Body)
		var parsed map[string]any
		_ = json.Unmarshal(body, &parsed)
		m.receivedRequests = append(m.receivedRequests, parsed)
		if len(m.sseQueue) == 0 {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"delta":{"content":"Default mock response"}}]}`))
			return
		}
		chunk := m.sseQueue[0]
		m.sseQueue = m.sseQueue[1:]
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", chunk)
		if ok {
			flusher.Flush()
		}
		_, _ = fmt.Fprintf(w, "data: [DONE]\n\n")
		if ok {
			flusher.Flush()
		}
	}))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockLLMServer) AddTextResponse(text string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sseQueue = append(m.sseQueue, fmt.Sprintf(`{"choices":[{"delta":{"content":%q}}]}`, text))
}

func (m *mockLLMServer) Requests() []map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]map[string]any, len(m.receivedRequests))
	copy(out, m.receivedRequests)
	return out
}

func (m *mockLLMServer) SetupWorkspaceConfig(t *testing.T, homeDir string) {
	t.Helper()
	protonDir := filepath.Join(homeDir, ".protonman")
	if err := os.MkdirAll(protonDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := fmt.Sprintf(`{
  "model": {
    "default": "mock-model",
    "provider": "protonman"
  },
  "providers": {
    "protonman": {
      "api_key": "mock-api-key",
      "base_url": %q
    }
  }
}`, m.server.URL)
	if err := os.WriteFile(filepath.Join(protonDir, "config.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
}
