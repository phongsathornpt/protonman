package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/acp"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/builtin"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelcatalog"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/session"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/workspace"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/turn"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
	"github.com/phongsathornpt/protonman/apps/cli/internal/platform/sandbox"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

type stubModelDiscovery struct {
	calls atomic.Int32
	fn    func(context.Context, modelcatalog.DiscoveryRequest) ([]modelcatalog.RemoteModel, error)
}

func (s *stubModelDiscovery) Discover(ctx context.Context, req modelcatalog.DiscoveryRequest) ([]modelcatalog.RemoteModel, error) {
	s.calls.Add(1)
	return s.fn(ctx, req)
}

func TestACPSessionModelOptionsProviderCachesOnlyRemoteDiscovery(t *testing.T) {
	var stage atomic.Int32
	discovery := &stubModelDiscovery{
		fn: func(context.Context, modelcatalog.DiscoveryRequest) ([]modelcatalog.RemoteModel, error) {
			switch stage.Load() {
			case 0:
				return nil, errors.New("temporary outage")
			case 1:
				return nil, nil
			default:
				return []modelcatalog.RemoteModel{{ID: "remote-a", Name: "Remote A"}}, nil
			}
		},
	}
	rt := &appRuntime{}
	rt.config.Model.Provider = "openai"
	rt.config.Providers = map[string]modelconfig.Provider{
		"openai": {Name: "openai", Type: "openai", BaseURL: "https://example.invalid"},
	}
	rt.application.Models = app.NewModels(discovery)
	provider := acpSessionModelOptionsProvider(rt)

	// Stage 0: discovery error falls back and must not be cached.
	opts, err := provider(context.Background(), acp.SessionRuntimeSettings{Provider: "openai", Model: "session-0"})
	if err != nil {
		t.Fatalf("stage 0 unexpected err: %v", err)
	}
	if len(opts) == 0 || opts[0].Value != "session-0" {
		t.Fatalf("stage 0 opts = %#v, want session-0 prepended", opts)
	}

	// Stage 1: empty discovery falls back and must not be cached.
	stage.Store(1)
	opts, err = provider(context.Background(), acp.SessionRuntimeSettings{Provider: "openai", Model: "session-1"})
	if err != nil {
		t.Fatalf("stage 1 unexpected err: %v", err)
	}
	if discovery.calls.Load() != 2 {
		t.Fatalf("discovery calls after stage 1 = %d, want 2", discovery.calls.Load())
	}
	if len(opts) == 0 || opts[0].Value != "session-1" {
		t.Fatalf("stage 1 opts = %#v, want session-1 prepended", opts)
	}

	// Stage 2: successful remote discovery populates cache without session model.
	stage.Store(2)
	opts, err = provider(context.Background(), acp.SessionRuntimeSettings{Provider: "openai", Model: "session-2"})
	if err != nil {
		t.Fatalf("stage 2 unexpected err: %v", err)
	}
	if discovery.calls.Load() != 3 {
		t.Fatalf("discovery calls after stage 2 = %d, want 3", discovery.calls.Load())
	}
	if len(opts) != 2 || opts[0].Value != "session-2" || opts[1].Value != "remote-a" {
		t.Fatalf("stage 2 opts = %#v, want [session-2, remote-a]", opts)
	}

	// Stage 3: cache hit serves remote-a without leaking session-2.
	opts, err = provider(context.Background(), acp.SessionRuntimeSettings{Provider: "openai", Model: "session-3"})
	if err != nil {
		t.Fatalf("stage 3 unexpected err: %v", err)
	}
	if discovery.calls.Load() != 3 {
		t.Fatalf("discovery calls after cache hit = %d, want 3", discovery.calls.Load())
	}
	if len(opts) != 2 || opts[0].Value != "session-3" || opts[1].Value != "remote-a" {
		t.Fatalf("stage 3 opts = %#v, want [session-3, remote-a]", opts)
	}
}

func TestWorkspaceForACPSessionReturnsTrackedAndScopedPolicy(t *testing.T) {
	primary := t.TempDir()
	other := t.TempDir()
	primaryWS, err := workspace.New(primary, nil)
	if err != nil {
		t.Fatal(err)
	}
	sessionWS, err := workspace.New(other, []string{"*.secret"})
	if err != nil {
		t.Fatal(err)
	}
	rt := &appRuntime{workspaceRoot: primaryWS}
	rt.trackSessionWorkspaceForSession("sess-other", sessionWS)

	got, err := rt.workspaceForACPSession("sess-other", other)
	if err != nil {
		t.Fatal(err)
	}
	if got != sessionWS {
		t.Fatalf("workspaceForACPSession(sess-other) returned %p, want tracked %p", got, sessionWS)
	}

	gotPrimary, err := rt.workspaceForACPSession("sess-default", primary)
	if err != nil {
		t.Fatal(err)
	}
	if gotPrimary != primaryWS {
		t.Fatalf("workspaceForACPSession(sess-default) returned %p, want primary %p", gotPrimary, primaryWS)
	}

	freshDir := t.TempDir()
	freshWS, err := rt.workspaceForACPSession("sess-fresh", freshDir)
	if err != nil {
		t.Fatal(err)
	}
	canonicalFresh, err := filepath.EvalSymlinks(freshDir)
	if err != nil {
		t.Fatal(err)
	}
	if freshWS == nil || freshWS.Root() != canonicalFresh {
		t.Fatalf("freshWS = %v, want root %q", freshWS, canonicalFresh)
	}
}

type recordingSessionRepo struct {
	existing session.State
	found    bool
	saved    session.State
}

func (r *recordingSessionRepo) Load(context.Context, string) (session.State, bool, error) {
	return r.existing, r.found, nil
}
func (r *recordingSessionRepo) LatestSession(context.Context, string) (string, session.State, bool, error) {
	return r.existing.SessionID, r.existing, r.found, nil
}
func (r *recordingSessionRepo) Save(_ context.Context, _ string, state session.State) error {
	r.saved = state
	return nil
}
func (r *recordingSessionRepo) Delete(context.Context, string) error { return nil }
func (r *recordingSessionRepo) List(context.Context, string) ([]string, error) {
	return nil, nil
}
func (r *recordingSessionRepo) ListSummaries(context.Context, session.ListOptions) ([]session.Summary, error) {
	return nil, nil
}

type stubConversation struct{}

func (stubConversation) Run(context.Context, []domain.Message, turn.Sink) (turn.Result, error) {
	return turn.Result{Message: domain.Message{Role: domain.RoleAssistant, Content: "ok"}}, nil
}

func TestMergeExistingSessionMetadataAndHeadlessSave(t *testing.T) {
	createdAt := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	repo := &recordingSessionRepo{
		found: true,
		existing: session.State{
			SessionID:          "sess-headless",
			Title:              "Existing Title",
			ClientSystemPrompt: "append prompt",
			CreatedAt:          createdAt,
			ModelProvider:      "openai",
			ModelID:            "gpt-test",
			LowConcurrencyMode: "on",
			PermissionMode:     "ask",
		},
	}
	policy, err := permission.NewPolicy(permission.Config{})
	if err != nil {
		t.Fatal(err)
	}
	registry, err := builtin.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	service, err := toolcall.NewService(registry, policy, toolcall.WithMode(permission.ModeAsk))
	if err != nil {
		t.Fatal(err)
	}
	err = runHeadless(context.Background(), headlessInvocation{
		service:      service,
		registry:     registry,
		stateStore:   repo,
		sessionID:    "sess-headless",
		state:        session.State{SessionID: "sess-headless", PermissionMode: "ask"},
		prompt:       "hello",
		outputFormat: "text",
		turnRunner:   stubConversation{},
	})
	if err != nil {
		t.Fatalf("runHeadless() error = %v", err)
	}
	if !repo.saved.CreatedAt.Equal(createdAt) ||
		repo.saved.Title != "Existing Title" ||
		repo.saved.ClientSystemPrompt != "append prompt" ||
		repo.saved.ModelProvider != "openai" ||
		repo.saved.ModelID != "gpt-test" ||
		repo.saved.LowConcurrencyMode != "on" {
		t.Fatalf("headless save lost metadata: %+v", repo.saved)
	}
}

type failingBindRegistry struct {
	tool.DynamicRegistrar
	err error
}

func (r failingBindRegistry) ReplaceNamespace(string, []tool.Handler) error {
	return r.err
}

func (r failingBindRegistry) RegisterBatch([]tool.Handler) error {
	return r.err
}

func TestConfigureACPMCPClosesManagerOnBindError(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	base, err := builtin.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	dynamicBase, ok := any(base).(tool.DynamicRegistrar)
	if !ok {
		t.Fatalf("builtin registry %T does not implement tool.DynamicRegistrar", base)
	}
	sentinel := errors.New("bind rejected")
	resource, err := configureACPMCP(context.Background(), t.TempDir(), failingBindRegistry{DynamicRegistrar: dynamicBase, err: sentinel}, []acp.MCPServerConfig{{
		Name: "fixture", Command: executable,
		Args: []string{"-test.run=TestACPStdioMCPHelperProcess"},
		Env:  []string{"GO_WANT_ACP_MCP_HELPER=1"},
	}})
	if !errors.Is(err, sentinel) || resource != nil {
		t.Fatalf("configureACPMCP() = (%v, %v), want (nil, %v)", resource, err, sentinel)
	}
}

func TestACPSessionModelOptionsProviderInvalidatesOnConfigChange(t *testing.T) {
	var stage atomic.Int32
	discovery := &stubModelDiscovery{
		fn: func(context.Context, modelcatalog.DiscoveryRequest) ([]modelcatalog.RemoteModel, error) {
			if stage.Load() == 0 {
				return []modelcatalog.RemoteModel{{ID: "model-v1", Name: "Model v1"}}, nil
			}
			return []modelcatalog.RemoteModel{{ID: "model-v2", Name: "Model v2"}}, nil
		},
	}
	rt := &appRuntime{}
	rt.config.Model.Provider = "openai"
	rt.config.Providers = map[string]modelconfig.Provider{
		"openai": {Name: "openai", Type: "openai", BaseURL: "https://one.invalid", APIKey: "k1"},
	}
	rt.application.Models = app.NewModels(discovery)
	provider := acpSessionModelOptionsProvider(rt)

	opts, err := provider(context.Background(), acp.SessionRuntimeSettings{Provider: "openai"})
	if err != nil || len(opts) != 1 || opts[0].Value != "model-v1" {
		t.Fatalf("initial discovery = (%#v, %v), want [model-v1]", opts, err)
	}

	// Changing BaseURL/APIKey must bypass cache and rediscover.
	stage.Store(1)
	rt.configMu.Lock()
	rt.config.Providers["openai"] = modelconfig.Provider{Name: "openai", Type: "openai", BaseURL: "https://two.invalid", APIKey: "k2"}
	rt.configMu.Unlock()

	opts, err = provider(context.Background(), acp.SessionRuntimeSettings{Provider: "openai"})
	if err != nil || len(opts) != 1 || opts[0].Value != "model-v2" {
		t.Fatalf("updated provider discovery = (%#v, %v), want [model-v2]", opts, err)
	}
	if discovery.calls.Load() != 2 {
		t.Fatalf("discovery calls = %d, want 2", discovery.calls.Load())
	}

	// Deleting provider must not return stale cached entries.
	rt.configMu.Lock()
	delete(rt.config.Providers, "openai")
	rt.configMu.Unlock()

	opts, _ = provider(context.Background(), acp.SessionRuntimeSettings{Provider: "openai"})
	for _, opt := range opts {
		if opt.Value == "model-v2" {
			t.Fatalf("deleted provider returned stale cached model %q", opt.Value)
		}
	}
}

type sessionReadRunner struct{ service *toolcall.Service }

func (r sessionReadRunner) Run(ctx context.Context, _ []domain.Message, _ turn.Sink) (turn.Result, error) {
	call, err := tool.NewCall("read-marker", "read", json.RawMessage(`{"path":"marker.txt"}`))
	if err != nil {
		return turn.Result{}, err
	}
	result, err := r.service.Call(ctx, call)
	if err != nil {
		return turn.Result{}, err
	}
	return turn.Result{Message: domain.Message{Role: domain.RoleAssistant, Content: result.Output}, Rounds: 1}, nil
}

func TestACPSessionSubagentWorkspace(t *testing.T) {
	t.Setenv("PROTONMAN_HOME", t.TempDir())
	startup, err := workspace.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	coord := agent.NewCoordinator(nil, nil, startup, nil,
		agent.WithPermissionMode(permission.ModeAlwaysApprove),
		agent.WithRunnerFactory(func(_ agent.Profile, service *toolcall.Service) (turn.Runner, error) {
			return sessionReadRunner{service}, nil
		}))
	defer coord.Close()
	rt := &appRuntime{coordinator: coord, sessionsRoot: t.TempDir()}
	rt.config.Sandbox = sandbox.NameOff
	// Build both registries before spawning to catch a shared last-selected root.
	registries := map[string]tool.Registry{}
	for _, id := range []string{"project-one", "project-two"} {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "marker.txt"), []byte(id), 0600); err != nil {
			t.Fatal(err)
		}
		registry, err := rt.registryForACPSession(id, root, nil)
		if err != nil {
			t.Fatal(err)
		}
		registries[id] = registry
	}
	for id, registry := range registries {
		handler, ok := registry.Lookup(tool.NameSubagent)
		if !ok {
			t.Fatal("missing subagent tool")
		}
		ctx := agent.WithTurnRef(t.Context(), agent.TurnRef{SessionID: id, TurnID: "test"})
		call, err := tool.NewCall("delegate", tool.NameSubagent, json.RawMessage(`{"agent":"agi","description":"Read marker file","prompt":"Read marker.txt"}`))
		if err != nil {
			t.Fatal(err)
		}
		result, err := handler.Execute(ctx, call)
		if err != nil {
			t.Fatal(err)
		}
		var child struct {
			ID string `json:"sessionID"`
		}
		if err := json.Unmarshal(result.StructuredOutput, &child); err != nil {
			t.Fatal(err)
		}
		done, err := coord.Wait(ctx, child.ID, 5*time.Second)
		if err != nil || done.Result == nil || !strings.Contains(done.Result.Conclusion, id) {
			t.Fatalf("%s child read: %+v, err=%v", id, done.Result, err)
		}
	}
}
