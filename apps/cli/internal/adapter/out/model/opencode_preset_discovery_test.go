package model

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
)

func TestOpenCodeInferenceDiscoveryFetchesCatalog(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("expected no authorization header for empty key, got: %s", r.Header.Get("Authorization"))
		}
		requests.Add(1)
		if r.URL.Path != "/inference/openai/v1/models" {
			t.Fatalf("path = %q, want /inference/openai/v1/models", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","data":[
			{"id":"big-pickle","type":"chat","name":"Big Pickle","api":{"chat-completions":{}}},
			{"id":"mimo-v2.6-flash-free","type":"chat","name":"MiMo-V2.6-Flash Free","api":{"chat-completions":{}}},
			{"id":"deepseek-v4.1-flash-free","type":"chat","name":"DeepSeek V4.1 Flash Free","api":{"chat-completions":{}}},
			{"id":"gpt-6.3-astra","type":"chat","name":"GPT 6.3 Astra","api":{"responses":{}}},
			{"id":"gemini-3.8-flash","type":"chat","name":"Gemini 3.8 Flash","api":{"generate-content":{}}},
			{"id":"text-embedding-3-small","type":"embedding","name":"text-embedding-3-small","api":{"embeddings":{}}}
		]}`))
	}))
	defer server.Close()

	models, err := FetchProviderModelsForProtocol(
		context.Background(),
		ProviderProtocolOpenAI,
		server.URL+"/inference/openai/v1",
		"",
	)
	if err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 1 {
		t.Fatalf("inference discovery made %d HTTP requests, want 1", requests.Load())
	}
	want := []string{"big-pickle", "mimo-v2.6-flash-free", "deepseek-v4.1-flash-free", "gpt-6.3-astra", "gemini-3.8-flash", "text-embedding-3-small"}
	if len(models) != len(want) {
		t.Fatalf("models = %#v, want %v", models, want)
	}
	for i, id := range want {
		if models[i].ID != id {
			t.Fatalf("models[%d].ID = %q, want %q", i, models[i].ID, id)
		}
	}
}

func TestOpenCodeInferenceDiscoveryFallsBackToSeedWhenEndpointUnavailable(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.NotFound(w, r)
	}))
	defer server.Close()

	models, err := FetchProviderModelsForProtocol(
		context.Background(),
		ProviderProtocolOpenAI,
		server.URL+"/inference/openai/v1",
		"",
	)
	if err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 1 {
		t.Fatalf("inference discovery made %d HTTP requests, want 1", requests.Load())
	}
	if len(models) != 3 || models[2].ID != DefaultOpenCodeModel {
		t.Fatalf("models = %#v", models)
	}
}

func TestOpenCodeInferenceCatalogIsCopied(t *testing.T) {
	first := OpenCodeInferenceFreeModels()
	first[0].ID = "mutated"
	second := OpenCodeInferenceFreeModels()
	if second[0].ID == "mutated" {
		t.Fatal("OpenCode inference catalog exposed mutable shared state")
	}
}

func TestOpenCodeZenRequiresKeyBeforeDiscovery(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.NotFound(w, r)
	}))
	defer server.Close()

	_, err := FetchProviderModelsForProtocol(
		context.Background(),
		ProviderProtocolOpenAI,
		server.URL+"/zen/v1",
		"",
	)
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("error = %v, want ErrUnauthorized", err)
	}
	if requests.Load() != 0 {
		t.Fatalf("unauthenticated Zen discovery made %d requests", requests.Load())
	}
}

func TestOpenCodeZenDiscoveryUsesBearerAndReturnsFullCatalog(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/zen/v1/models" {
			t.Fatalf("path = %q, want /zen/v1/models", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer zen-key" {
			t.Fatalf("Authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-5.5"},{"id":"claude-sonnet-5"},{"id":"gemini-3.8-flash"}]}`))
	}))
	defer server.Close()

	models, err := FetchProviderModelsForProtocol(
		context.Background(),
		ProviderProtocolOpenAI,
		server.URL+"/zen/v1",
		"zen-key",
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 3 || models[0].ID != "gpt-5.5" || models[1].ID != "claude-sonnet-5" || models[2].ID != "gemini-3.8-flash" {
		t.Fatalf("catalog models = %#v", models)
	}
}

func TestOpenCodeZenDiscoveryUsesCatalogMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/zen/go/v1/models" {
			t.Fatalf("path = %q, want /zen/go/v1/models", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","data":[
			{"id":"gpt-6.3-astra","type":"chat","name":"GPT 6.3 Astra","canonical_id":"openai/gpt-6.3-astra","api":{"responses":{}},"limit":{"context":400000,"input":272000,"output":128000},"modalities":{"input":["text","image/png"]},"capabilities":{"tools":{"supported":true},"reasoning":{"supported":true,"effort":["low","medium","high"]}}},
			{"id":"claude-sonnet-5","type":"chat","name":"Claude Sonnet 5","api":{"messages":{}}},
			{"id":"qwen3.6-plus","type":"chat","name":"Qwen3.6 Plus","api":{"messages":{}}},
			{"id":"qwen3.8-max","type":"chat","name":"Qwen3.8 Max","api":{"chat-completions":{}}},
			{"id":"mistral-large-4","type":"chat","name":"Mistral Large 4","api":{"chat-completions":{}}},
			{"id":"muse-wonder-1.0","type":"chat","name":"Muse Wonder 1.0","api":{"responses":{}}},
			{"id":"gemini-3.8-flash","type":"chat","name":"Gemini 3.8 Flash","api":{"generate-content":{},"interactions":{}}},
			{"id":"gemini-embedding-2","type":"embedding","name":"Gemini Embedding 2","api":{"embeddings":{}}},
			{"id":"gpt-image-2.5-sunburst","type":"image","name":"GPT Image","api":{"images":{}}},
			{"id":"whisper-large-v3","type":"transcription","name":"Whisper","api":{"transcriptions":{}}}
		]}`))
	}))
	defer server.Close()

	models, err := FetchProviderModelsForProtocol(
		context.Background(),
		ProviderProtocolOpenAI,
		server.URL+"/zen/go/v1",
		"go-key",
	)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"gpt-6.3-astra", "claude-sonnet-5", "qwen3.6-plus", "qwen3.8-max", "mistral-large-4", "muse-wonder-1.0", "gemini-3.8-flash", "gemini-embedding-2", "gpt-image-2.5-sunburst", "whisper-large-v3"}
	if len(models) != len(want) {
		t.Fatalf("models = %+v, want IDs %v", models, want)
	}
	for i, id := range want {
		if models[i].ID != id {
			t.Fatalf("models[%d].ID = %q, want %q", i, models[i].ID, id)
		}
	}
	first := models[0]
	if first.ContextWindow != 400000 || first.MaxInputTokens != 272000 || first.MaxOutputTokens != 128000 {
		t.Fatalf("limit metadata = %+v", first)
	}
	if first.ToolSupport == nil || !*first.ToolSupport {
		t.Fatalf("tools metadata = %+v", first.ToolSupport)
	}
	if first.VisionSupport == nil || !*first.VisionSupport {
		t.Fatalf("vision metadata = %+v", first.VisionSupport)
	}
	if first.Provider != "openai" {
		t.Fatalf("provider metadata = %q, want openai", first.Provider)
	}
	if first.Reasoning == nil || first.Reasoning.Supported == nil || !*first.Reasoning.Supported || len(first.Reasoning.Levels) != 3 {
		t.Fatalf("reasoning metadata = %+v", first.Reasoning)
	}
}

func TestMatchProviderPresetDistinguishesOpenCodeRoutes(t *testing.T) {
	tests := []struct {
		name    string
		preset  string
		baseURL string
		keyless bool
	}{
		{name: "inference", preset: DefaultOpenCodeName, baseURL: OpenCodeInferenceEndpoint, keyless: true},
		{name: "go", preset: DefaultOpenCodeGoName, baseURL: OpenCodeGoEndpoint, keyless: false},
		{name: "local go", preset: DefaultOpenCodeGoName, baseURL: "http://127.0.0.1:20128/zen/go/v1", keyless: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			preset := MatchProviderPreset(DefaultOpenCodeName, test.baseURL)
			if preset == nil || preset.ID != test.preset {
				t.Fatalf("preset = %#v, want %q", preset, test.preset)
			}
			if got := !preset.RequiresKey; got != test.keyless {
				t.Fatalf("RequiresKey = %v, want keyless=%v", preset.RequiresKey, test.keyless)
			}
		})
	}

	if preset := MatchProviderPreset(DefaultOpenCodeName, OpenCodeZenEndpoint); preset != nil {
		t.Fatalf("removed opencode-zen route returned preset %#v, want nil", preset)
	}
	if ProviderHasUsableAuth(DefaultOpenCodeName, OpenCodeZenEndpoint, "") {
		t.Fatal("anonymous Zen route must not be usable")
	}
	if !ProviderHasUsableAuth(DefaultOpenCodeName, OpenCodeZenEndpoint, "zen-key") {
		t.Fatal("keyed Zen route should be usable")
	}
	if ProviderHasUsableAuth(DefaultOpenCodeGoName, "http://127.0.0.1:20128/zen/go/v1", "") {
		t.Fatal("anonymous local OpenCode Go route must not be usable")
	}
}

func TestResolvePrimaryModelDefaultsMigratesAnonymousZenConfig(t *testing.T) {
	providers := map[string]modelconfig.Provider{
		DefaultOpenCodeName: {
			Name:    DefaultOpenCodeName,
			Type:    string(ProviderProtocolOpenAI),
			BaseURL: OpenCodeZenEndpoint,
		},
	}
	selection, providers := ResolvePrimaryModelDefaults(modelconfig.Selection{
		Provider: DefaultOpenCodeName,
		Default:  "nemotron-3.5-lightning-free",
	}, providers)
	if selection.Default != DefaultOpenCodeModel {
		t.Fatalf("default model = %q, want %q", selection.Default, DefaultOpenCodeModel)
	}
	if providers[DefaultOpenCodeName].BaseURL != DefaultOpenCodeEndpoint {
		t.Fatalf("base URL = %q, want %q", providers[DefaultOpenCodeName].BaseURL, DefaultOpenCodeEndpoint)
	}
}

func TestResolvePrimaryModelDefaultsPreservesKeyedZenConfig(t *testing.T) {
	providers := map[string]modelconfig.Provider{
		DefaultOpenCodeName: {
			Name:    DefaultOpenCodeName,
			Type:    string(ProviderProtocolOpenAI),
			BaseURL: OpenCodeZenEndpoint,
			APIKey:  "zen-key",
		},
	}
	selection, providers := ResolvePrimaryModelDefaults(modelconfig.Selection{
		Provider: DefaultOpenCodeName,
		Default:  "gpt-5.5",
	}, providers)
	if selection.Default != "gpt-5.5" || providers[DefaultOpenCodeName].BaseURL != OpenCodeZenEndpoint {
		t.Fatalf("keyed Zen config changed: selection=%#v provider=%#v", selection, providers[DefaultOpenCodeName])
	}
}
