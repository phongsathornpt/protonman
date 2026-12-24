package model

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelprofile"
	domain "github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func TestFetchProviderModelsOpenAIFormat(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/models" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"data":[{"id":"gpt-4o","name":"GPT-4o"},{"id":"o3-mini","name":"o3-mini"}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()

	models, err := FetchProviderModels(context.Background(), ts.URL, "test-key")
	if err != nil {
		t.Fatalf("FetchProviderModels() error = %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("expected 2 models, got %d", len(models))
	}
	if models[0].ID != "gpt-4o" || models[1].ID != "o3-mini" {
		t.Fatalf("unexpected models: %+v", models)
	}
}

func TestFetchProviderModelsProtonmanFormat(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/public/models" || r.URL.Path == "/models" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{
				"models": [
					{
						"id": "1",
						"slug": "deepseek-v4-flash-vision-exp",
						"name": "DeepSeek V4 Flash Vision",
						"contextWindow": 1000000,
						"features": ["vision", "tools"],
						"provider": {"name": "DeepSeek"}
					}
				]
			}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()

	models, err := FetchProviderModels(context.Background(), ts.URL, "any-key")
	if err != nil {
		t.Fatalf("FetchProviderModels() error = %v", err)
	}
	if len(models) != 1 {
		t.Fatalf("expected 1 model, got %d", len(models))
	}
	if models[0].ID != "deepseek-v4-flash-vision-exp" || models[0].ContextWindow != 1000000 {
		t.Fatalf("unexpected model: %+v", models[0])
	}
}

func TestFetchProviderModelsMapsRequiredToolChoiceCapability(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"tool-model","capabilities":{"tools":true,"tool_choice_required":true}}]}`))
	}))
	defer ts.Close()
	models, err := FetchProviderModels(context.Background(), ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].ToolChoiceRequired == nil || !*models[0].ToolChoiceRequired {
		t.Fatalf("models = %+v", models)
	}
	profile := models[0].ProfileMetadata()
	if profile.ToolChoiceRequired == nil || !*profile.ToolChoiceRequired {
		t.Fatalf("profile metadata = %+v", profile)
	}
}

func TestFetchProviderModelsUnauthorized(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "invalid key", http.StatusUnauthorized)
	}))
	defer ts.Close()

	_, err := FetchProviderModels(context.Background(), ts.URL, "bad-key")
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected 401 error, got: %v", err)
	}
}

func TestFetchProviderModelsDoesNotFabricateFallback(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
	}))
	defer ts.Close()

	models, err := FetchProviderModels(context.Background(), ts.URL, "key")
	if err == nil {
		t.Fatal("expected discovery error")
	}
	if len(models) != 0 {
		t.Fatalf("expected no fabricated models, got %#v", models)
	}
}

func TestIsFreeModel(t *testing.T) {
	cases := []struct {
		id   string
		want bool
	}{
		{"nemotron-3.5-lightning-free", true},
		{"big-pickle", true},
		{"mimo-v2.5-free", true},
		{"deepseek-v4-flash-free", true},
		{"muse-spark-1.3-contributor-free", true},
		{"NEMOTRON-3-ULTRA-FREE", true},
		{"gpt-5.5", false},
		{"claude-sonnet-5", false},
		{"deepseek-v4-pro", false},
		{"", false},
	}

	for _, tc := range cases {
		if got := IsFreeModel(tc.id); got != tc.want {
			t.Errorf("IsFreeModel(%q) = %v, want %v", tc.id, got, tc.want)
		}
	}
}

func TestFetchProviderModelsOpenCodeNoAuth(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("expected no authorization header for empty key, got: %s", r.Header.Get("Authorization"))
		}
		if r.URL.Path == "/models" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"object":"list","data":[{"id":"nemotron-3.5-lightning-free","object":"model"},{"id":"big-pickle","object":"model"}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()

	models, err := FetchProviderModels(context.Background(), ts.URL, "")
	if err != nil {
		t.Fatalf("FetchProviderModels() error = %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("expected 2 models, got %d", len(models))
	}
	if models[0].ID != "nemotron-3.5-lightning-free" || models[1].ID != "big-pickle" {
		t.Fatalf("unexpected models: %+v", models)
	}
}

func TestSupportedPresetsAndLookup(t *testing.T) {
	if len(SupportedPresets) != 3 {
		t.Fatalf("expected 3 presets, got %d", len(SupportedPresets))
	}
	if SupportedPresets[0].ID != DefaultProtonmanName || SupportedPresets[1].ID != DefaultOpenCodeName || SupportedPresets[2].ID != DefaultOpenCodeGoName {
		t.Fatalf("unexpected preset order: %+v", SupportedPresets)
	}

	oc := LookupPreset("opencode")
	if oc == nil || oc.ID != DefaultOpenCodeName {
		t.Fatalf("expected opencode preset, got %+v", oc)
	}
	if oc.RequiresKey {
		t.Fatal("expected opencode to not require key")
	}

	pm := LookupPreset("Protonman")
	if pm == nil || pm.ID != DefaultProtonmanName {
		t.Fatalf("expected protonman preset, got %+v", pm)
	}
	if !pm.RequiresKey {
		t.Fatal("expected protonman to require key")
	}

	og := LookupPreset("opencode-go")
	if og == nil || !og.RequiresKey {
		t.Fatalf("expected opencode-go preset with required key, got %+v", og)
	}

	for _, removed := range []string{"opencode-zen", "ollama", "openai", "anthropic", "non-existent"} {
		if got := LookupPreset(removed); got != nil {
			t.Fatalf("expected nil for removed/unknown preset %q, got %+v", removed, got)
		}
	}
}

func TestMatchProviderPreset(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		baseURL  string
		wantID   string
	}{
		{name: "by name", provider: DefaultOpenCodeName, wantID: DefaultOpenCodeName},
		{name: "by endpoint", provider: "custom", baseURL: DefaultProtonmanEndpoint, wantID: DefaultProtonmanName},
		{name: "opencode go endpoint", provider: "custom", baseURL: OpenCodeGoEndpoint, wantID: DefaultOpenCodeGoName},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			preset := MatchProviderPreset(test.provider, test.baseURL)
			if preset == nil || preset.ID != test.wantID {
				t.Fatalf("MatchProviderPreset(%q, %q) = %#v, want %q", test.provider, test.baseURL, preset, test.wantID)
			}
		})
	}
}

func TestProviderHasUsableAuth(t *testing.T) {
	if !ProviderHasUsableAuth(DefaultOpenCodeName, DefaultOpenCodeEndpoint, "") {
		t.Fatal("OpenCode preset should allow empty API key")
	}
	if ProviderHasUsableAuth(DefaultProtonmanName, DefaultProtonmanEndpoint, "") {
		t.Fatal("Protonman preset should require an API key")
	}
	if ProviderHasUsableAuth(DefaultOpenCodeGoName, OpenCodeGoEndpoint, "") {
		t.Fatal("OpenCode Go preset should require an API key")
	}
	if !ProviderHasUsableAuth("custom", "https://example.test/v1", "key") {
		t.Fatal("custom provider with API key should be usable")
	}
	if ProviderHasUsableAuth("custom", "https://example.test/v1", "") {
		t.Fatal("unknown provider without API key should not be usable")
	}
	if !ProviderHasUsableAuth("9router", "http://localhost:20128/v1", "") {
		t.Fatal("local keyless gateway should be usable on loopback host")
	}
	if !ProviderHasUsableAuth("custom", "http://127.0.0.1:11434/v1", "") {
		t.Fatal("loopback gateway should be usable on loopback host")
	}
}

func TestMatchProviderPresetDoesNotMatchLoopbackToRemovedOllamaPreset(t *testing.T) {
	if preset := MatchProviderPreset("9router", "http://localhost:20128/v1"); preset != nil {
		t.Fatalf("MatchProviderPreset(9router, localhost:20128) = %#v, want nil", preset)
	}
	if preset := MatchProviderPreset("custom", "http://127.0.0.1:11434/v1"); preset != nil {
		t.Fatalf("MatchProviderPreset(custom, 127.0.0.1:11434) = %#v, want nil", preset)
	}
}

func TestFetchAnthropicProviderModels(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "anthropic-key" {
			t.Fatalf("x-api-key = %q", r.Header.Get("x-api-key"))
		}
		if r.Header.Get("anthropic-version") != "2023-06-01" {
			t.Fatalf("anthropic-version = %q", r.Header.Get("anthropic-version"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"claude-sonnet-test","display_name":"Claude Sonnet Test","max_input_tokens":200000}]}`))
	}))
	defer ts.Close()

	models, err := FetchProviderModelsForProtocol(context.Background(), ProviderProtocolAnthropic, ts.URL, "anthropic-key")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].ID != "claude-sonnet-test" || models[0].Name != "Claude Sonnet Test" || models[0].ContextWindow != 0 || models[0].MaxInputTokens != 200000 || models[0].Provider != DefaultAnthropicName {
		t.Fatalf("models = %#v", models)
	}
}

func TestProviderPresetKeyPlaceholders(t *testing.T) {
	tests := []struct {
		id   string
		want string
	}{
		{id: DefaultProtonmanName, want: "plk_live_…"},
		{id: DefaultOpenCodeName, want: "API key (optional)…"},
		{id: DefaultOpenCodeGoName, want: "OpenCode Go API key…"},
	}
	for _, test := range tests {
		preset := LookupPreset(test.id)
		if preset == nil {
			t.Fatalf("LookupPreset(%q) returned nil", test.id)
		}
		if preset.KeyPlaceholder != test.want {
			t.Fatalf("%s KeyPlaceholder = %q, want %q", test.id, preset.KeyPlaceholder, test.want)
		}
	}
}

func TestFetchProviderModelsOpenAICapabilitiesAreTriState(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gemini-3.8-flash"},{"id":"text-only","capabilities":{"tools":false,"vision":false}}]}`))
	}))
	defer ts.Close()

	models, err := FetchProviderModels(context.Background(), ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if models[0].ToolSupport != nil || models[0].VisionSupport != nil {
		t.Fatalf("missing capabilities must remain unknown: %+v", models[0])
	}
	if models[1].ToolSupport == nil || *models[1].ToolSupport || models[1].VisionSupport == nil || *models[1].VisionSupport {
		t.Fatalf("explicit false capabilities were not preserved: %+v", models[1])
	}
}

func TestFetchProviderModelsFeaturesOnlyProvidePositiveCapabilityEvidence(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"models":[{"slug":"gemini-3.8-flash","features":["coding"]},{"slug":"vision-tool","features":["Vision","TOOLS"]}]}`))
	}))
	defer ts.Close()

	models, err := FetchProviderModels(context.Background(), ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if models[0].ToolSupport != nil || models[0].VisionSupport != nil {
		t.Fatalf("feature omission must remain unknown: %+v", models[0])
	}
	if models[1].ToolSupport == nil || !*models[1].ToolSupport || models[1].VisionSupport == nil || !*models[1].VisionSupport {
		t.Fatalf("positive features were not recognized: %+v", models[1])
	}
}

func TestFetchProviderModelsParsesReasoningProfile(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"models":[{"slug":"gemini-3.8-flash","capabilities":{"reasoning":true},"reasoning":{"supported":true,"levels":["low","medium","high"],"default":"medium"}}]}`))
	}))
	defer ts.Close()

	models, err := FetchProviderModels(context.Background(), ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].Reasoning == nil || models[0].Reasoning.Supported == nil || !*models[0].Reasoning.Supported {
		t.Fatalf("reasoning metadata = %+v", models)
	}
	if got := models[0].Reasoning.Levels; len(got) != 3 || got[1] != "medium" || models[0].Reasoning.Default != "medium" {
		t.Fatalf("reasoning profile = %+v", models[0].Reasoning)
	}
}

func TestFetchProviderModelsOpenAIParsesExtendedMetadata(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"model-x","name":"Model X","context_window":131072,"provider":"gateway","features":["tools","vision"]}]}`))
	}))
	defer ts.Close()

	models, err := FetchProviderModels(context.Background(), ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].ContextWindow != 131072 || models[0].Provider != "gateway" {
		t.Fatalf("extended metadata = %+v", models)
	}
	if models[0].ToolSupport == nil || !*models[0].ToolSupport || models[0].VisionSupport == nil || !*models[0].VisionSupport {
		t.Fatalf("feature capabilities = %+v", models[0])
	}
}

func TestFetchProviderModelsParsesCompatibilityMetadata(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"muse-spark-1.3-contributor-free","tool_schema":"gemini_openapi_subset","thinking_mode":"manual","vision_policy":{"max_dimension":6000,"max_patches":10000,"patch_size":32,"max_output_bytes":10485760,"token_scheme":"gemini_tiles","fallback_tokens":2064}}]}`))
	}))
	defer ts.Close()

	models, err := FetchProviderModels(context.Background(), ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 {
		t.Fatalf("models = %+v", models)
	}
	model := models[0]
	if model.ToolSchemaDialect != modelprofile.ToolSchemaGeminiSubset || model.ThinkingMode != modelprofile.ThinkingModeManual {
		t.Fatalf("compatibility metadata = %+v", model)
	}
	if model.VisionPolicy == nil || model.VisionPolicy.TokenScheme != modelprofile.VisionTokenGeminiTiles {
		t.Fatalf("vision policy = %+v", model.VisionPolicy)
	}
	profile := model.ProfileMetadata()
	if profile.VisionPolicy == nil || profile.VisionPolicy.MaxDimension != 6000 {
		t.Fatalf("profile metadata vision policy = %+v", profile.VisionPolicy)
	}
}

func TestFetchProviderModelsNormalizesInvalidReasoningMetadata(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"model-x","reasoning":{"supported":true,"levels":["low","turbo","low","high"],"default":"turbo"}}]}`))
	}))
	defer ts.Close()

	models, err := FetchProviderModels(context.Background(), ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	got := models[0].Reasoning
	if got == nil || len(got.Levels) != 2 || got.Levels[0] != "low" || got.Levels[1] != "high" || got.Default != domain.ReasoningDefault {
		t.Fatalf("normalized reasoning = %+v", got)
	}
}

func TestFetchProviderModelsStripsAuthHeadersOnCrossOriginRedirect(t *testing.T) {
	var gotAuth, gotAPIKey, gotCookie string
	dst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotAPIKey = r.Header.Get("x-api-key")
		gotCookie = r.Header.Get("Cookie")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"redirected-model","display_name":"Redirected"}]}`))
	}))
	defer dst.Close()

	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dst.URL+"/models", http.StatusFound)
	}))
	defer src.Close()

	for _, proto := range []ProviderProtocol{ProviderProtocolOpenAI, ProviderProtocolAnthropic} {
		t.Run(string(proto), func(t *testing.T) {
			gotAuth, gotAPIKey, gotCookie = "unset", "unset", "unset"
			models, err := FetchProviderModelsForProtocol(
				context.Background(),
				proto,
				src.URL,
				"secret-api-key-12345",
			)
			if err != nil {
				t.Fatalf("FetchProviderModelsForProtocol() error = %v", err)
			}
			if len(models) != 1 || models[0].ID != "redirected-model" {
				t.Fatalf("models = %+v", models)
			}
			if gotAuth != "" || gotAPIKey != "" || gotCookie != "" {
				t.Fatalf("leaked headers on cross-origin redirect: auth=%q x-api-key=%q cookie=%q", gotAuth, gotAPIKey, gotCookie)
			}
		})
	}
}

func TestDiscoveryCheckRedirectPolicies(t *testing.T) {
	httpsOrigin, _ := url.Parse("https://api.example.com/v1/models")
	httpDowngrade, _ := url.Parse("http://api.example.com/v1/models")
	fileTarget, _ := url.Parse("file:///etc/passwd")
	otherOrigin, _ := url.Parse("https://other.example.com/models")

	req := &http.Request{URL: httpDowngrade, Header: make(http.Header)}
	if err := discoveryCheckRedirect(req, []*http.Request{{URL: httpsOrigin}}); err == nil || !strings.Contains(err.Error(), "downgrade") {
		t.Fatalf("expected https->http downgrade rejection, got %v", err)
	}

	req = &http.Request{URL: fileTarget, Header: make(http.Header)}
	if err := discoveryCheckRedirect(req, []*http.Request{{URL: httpsOrigin}}); err == nil || !strings.Contains(err.Error(), "scheme") {
		t.Fatalf("expected unsupported scheme rejection, got %v", err)
	}

	req = &http.Request{URL: otherOrigin, Header: http.Header{
		"Authorization":       []string{"Bearer secret"},
		"X-Api-Key":           []string{"secret"},
		"Cookie":              []string{"sid=secret"},
		"Proxy-Authorization": []string{"Basic secret"},
		"Accept":              []string{"application/json"},
	}}
	if err := discoveryCheckRedirect(req, []*http.Request{{URL: httpsOrigin}}); err != nil {
		t.Fatalf("unexpected error on https cross-origin redirect: %v", err)
	}
	for _, h := range []string{"Authorization", "x-api-key", "Cookie", "Proxy-Authorization"} {
		if req.Header.Get(h) != "" {
			t.Fatalf("header %s was not stripped: %q", h, req.Header.Get(h))
		}
	}
	if req.Header.Get("Accept") != "application/json" {
		t.Fatalf("Accept header unexpectedly stripped: %q", req.Header.Get("Accept"))
	}

	tooMany := make([]*http.Request, maxDiscoveryRedirects)
	req = &http.Request{URL: httpsOrigin, Header: make(http.Header)}
	if err := discoveryCheckRedirect(req, tooMany); err == nil || !strings.Contains(err.Error(), "redirects") {
		t.Fatalf("expected redirect limit error, got %v", err)
	}
}

func TestFetchProviderModelsAllowsSameOriginLocalRedirect(t *testing.T) {
	var seenKey string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/models":
			http.Redirect(w, r, "/v1/models", http.StatusFound)
		case "/v1/models":
			seenKey = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"llama3"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	models, err := FetchProviderModels(context.Background(), ts.URL, "local-key")
	if err != nil {
		t.Fatalf("FetchProviderModels() error = %v", err)
	}
	if len(models) != 1 || models[0].ID != "llama3" {
		t.Fatalf("models = %+v", models)
	}
	if seenKey != "Bearer local-key" {
		t.Fatalf("same-origin local redirect dropped auth header: %q", seenKey)
	}
}

func TestFetchProviderModelsBoundsAndSanitizesErrorBody(t *testing.T) {
	const echoedKey = "sk-echoed-secret-key-987654"
	rawBody := "\x1b[31merror\x1b[0m\r\nbad key " + echoedKey + " Bearer another-secret-token " + strings.Repeat("Z", 200*1024)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, rawBody, http.StatusBadGateway)
	}))
	defer ts.Close()

	for _, proto := range []ProviderProtocol{ProviderProtocolOpenAI, ProviderProtocolAnthropic} {
		t.Run(string(proto), func(t *testing.T) {
			_, err := FetchProviderModelsForProtocol(context.Background(), proto, ts.URL, echoedKey)
			if err == nil {
				t.Fatal("expected error for 502 response")
			}
			msg := err.Error()
			if len(msg) > 350 {
				t.Fatalf("error message not bounded: len=%d", len(msg))
			}
			if strings.ContainsAny(msg, "\r\n\x1b") {
				t.Fatalf("error message retained control chars: %q", msg)
			}
			if strings.Contains(msg, echoedKey) || strings.Contains(msg, "another-secret-token") {
				t.Fatalf("error message leaked credentials: %q", msg)
			}
			if !strings.Contains(msg, "…") {
				t.Fatalf("expected truncation ellipsis in error message: %q", msg)
			}
		})
	}
}
