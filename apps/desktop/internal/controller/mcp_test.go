//go:build desktop_wails

package controller

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

// gioMCPRepository is an in-memory MCP integration repository that can be
// primed with persisted items or made to fail, so controller tests can assert
// on exactly what the coordinator wrote.
type gioMCPRepository struct {
	items []userstores.MCPIntegration
	save  chan []userstores.MCPIntegration
	err   error
}

func (r *gioMCPRepository) Load(context.Context) ([]userstores.MCPIntegration, error) {
	return cloneAppMCPIntegrations(r.items), r.err
}

func (r *gioMCPRepository) Save(_ context.Context, items []userstores.MCPIntegration) error {
	if r.save != nil {
		r.save <- cloneAppMCPIntegrations(items)
	}
	return r.err
}

func cloneAppMCPIntegrations(items []userstores.MCPIntegration) []userstores.MCPIntegration {
	cloned := make([]userstores.MCPIntegration, len(items))
	for index, item := range items {
		cloned[index] = item
		cloned[index].Args = append([]string(nil), item.Args...)
		cloned[index].Env = append([]string(nil), item.Env...)
	}
	return cloned
}

// newMCPTestController builds a controller wired to the supplied integration
// repository, with the per-session maps the MCP paths index into.
func newMCPTestController(repository userstores.MCPIntegrationsRepository) *controller {
	return &controller{
		ctx:             context.Background(),
		mcpIntegrations: userstores.NewMCPIntegrations(repository),
		state:           desktopstate.State{},
		histories:       make(map[string]HistoryState),
	}
}

func TestMCPIntegrationsLoadNormalizesPersistedDefinitions(t *testing.T) {
	controller := newMCPTestController(&gioMCPRepository{items: []userstores.MCPIntegration{{
		Name:    " docs ",
		Command: " mcp-docs ",
		Args:    []string{" --stdio ", ""},
		Env:     []string{"TOKEN=secret", "TOKEN", "REGION"},
	}}})

	controller.loadMCPIntegrations()

	want := []desktopstate.MCPIntegrationState{{
		Name:    "docs",
		Command: "mcp-docs",
		Args:    []string{"--stdio"},
		Env:     []string{"TOKEN", "REGION"},
	}}
	if !reflect.DeepEqual(controller.state.Integrations, want) {
		t.Fatalf("integrations = %#v, want %#v", controller.state.Integrations, want)
	}
}

func TestMCPIntegrationsLoadPreservesRepositoryError(t *testing.T) {
	controller := newMCPTestController(&gioMCPRepository{err: errors.New("invalid preference")})

	controller.loadMCPIntegrations()

	if got := controller.Snapshot().MCPError; got != "invalid preference" {
		t.Fatalf("MCP error = %q", got)
	}
}

func TestMCPIntegrationPayloadResolvesEnvironmentAtRuntime(t *testing.T) {
	t.Setenv("PROTONMAN_MCP_TEST_TOKEN", "runtime-secret")
	items := []desktopstate.MCPIntegrationState{{
		Name:    "docs",
		Command: "mcp-docs",
		Args:    []string{"--stdio"},
		Env:     []string{"PROTONMAN_MCP_TEST_TOKEN", "MISSING"},
	}}
	got := buildMCPServersPayload(items, func(key string) (string, bool) {
		if key == "PROTONMAN_MCP_TEST_TOKEN" {
			return "runtime-secret", true
		}
		return "", false
	})
	want := []map[string]any{{
		"type":    "stdio",
		"name":    "docs",
		"command": "mcp-docs",
		"args":    []string{"--stdio"},
		"env":     []map[string]string{{"name": "PROTONMAN_MCP_TEST_TOKEN", "value": "runtime-secret"}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("payload = %#v, want %#v", got, want)
	}
	if items[0].Env[0] != "PROTONMAN_MCP_TEST_TOKEN" {
		t.Fatal("payload construction mutated persisted environment keys")
	}
}

func TestMCPEnvironmentInputRejectsInlineSecret(t *testing.T) {
	if _, err := parseMCPEnvironmentKeys(`["TOKEN=secret"]`); err == nil || !strings.Contains(err.Error(), "not stored") {
		t.Fatalf("error = %v, want inline-secret guidance", err)
	}
}

func TestMCPSessionParamsIncludeAdditionalDirectoriesAndServers(t *testing.T) {
	t.Setenv("PROTONMAN_MCP_TEST_TOKEN", "secret")
	controller := newMCPTestController(nil)
	controller.state.Integrations = []desktopstate.MCPIntegrationState{{
		Name: "docs", Command: "mcp-docs", Env: []string{"PROTONMAN_MCP_TEST_TOKEN"},
	}}

	params := controller.mcpSessionParams("session-1", "/workspace", []string{"/workspace/extra"})
	if params["sessionId"] != "session-1" || params["cwd"] != "/workspace" {
		t.Fatalf("session params = %#v", params)
	}
	if !reflect.DeepEqual(params["additionalDirectories"], []string{"/workspace/extra"}) {
		t.Fatalf("additional directories = %#v", params["additionalDirectories"])
	}
	servers, ok := params["mcpServers"].([]map[string]any)
	if !ok || len(servers) != 1 || servers[0]["type"] != "stdio" {
		t.Fatalf("mcp servers = %#v", params["mcpServers"])
	}
	env, ok := servers[0]["env"].([]map[string]string)
	if !ok || len(env) != 1 || env[0]["name"] != "PROTONMAN_MCP_TEST_TOKEN" || env[0]["value"] != "secret" {
		t.Fatalf("mcp server env = %#v", servers[0]["env"])
	}
}

func TestMCPNewSessionParamsIncludeAdditionalDirectories(t *testing.T) {
	primary := t.TempDir()
	extra := t.TempDir()
	second := t.TempDir()
	controller := newMCPTestController(nil)

	params := controller.mcpNewSessionParams(primary, []string{extra, second})
	if params["cwd"] != primary {
		t.Fatalf("cwd = %v, want the primary folder", params["cwd"])
	}
	if !reflect.DeepEqual(params["additionalDirectories"], []string{extra, second}) {
		t.Fatalf("additional directories = %#v", params["additionalDirectories"])
	}
}

func TestMCPNewSessionParamsOmitEmptyAdditionalDirectories(t *testing.T) {
	controller := newMCPTestController(nil)

	params := controller.mcpNewSessionParams(t.TempDir(), nil)
	if _, present := params["additionalDirectories"]; present {
		t.Fatalf("params = %#v, want no additionalDirectories key", params)
	}
}

func TestProjectAdditionalDirectoriesExcludesPrimaryAndStaleFolders(t *testing.T) {
	primary := t.TempDir()
	extra := t.TempDir()
	aliasParent := t.TempDir()
	alias := filepath.Join(aliasParent, "alias")
	if err := os.Symlink(extra, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	controller := newMCPTestController(nil)
	controller.state.Projects = []desktopstate.ProjectState{{
		ID: "project-1",
		Folders: []desktopstate.ProjectFolder{
			{Path: primary, Primary: true},
			{Path: extra},
			{Path: alias}, // resolves to extra: duplicate
			{Path: filepath.Join(extra, "does-not-exist")}, // stale
		},
	}}

	// Comparison uses the canonical form: t.TempDir() is under /var, which is a
	// symlink to /private/var on macOS.
	want := canonicalWorkspacePath(extra)
	got := additionalDirectories(workspaceCandidates(controller.state, "project-1"), primary)
	if !reflect.DeepEqual(got, []string{want}) {
		t.Fatalf("additional directories = %#v, want only %q", got, want)
	}
}

func TestProjectAdditionalDirectoriesIgnoresOtherProjects(t *testing.T) {
	extra := t.TempDir()
	controller := newMCPTestController(nil)
	controller.state.Projects = []desktopstate.ProjectState{
		{ID: "other", Folders: []desktopstate.ProjectFolder{{Path: extra}}},
		{ID: "project-1", Folders: []desktopstate.ProjectFolder{{Path: extra}}},
	}

	want := canonicalWorkspacePath(extra)
	got := additionalDirectories(workspaceCandidates(controller.state, "project-1"), t.TempDir())
	if len(got) != 1 || got[0] != want {
		t.Fatalf("additional directories = %#v, want only %q", got, want)
	}
}

func TestMCPReconnectRefusesBusySession(t *testing.T) {
	controller := newMCPTestController(&gioMCPRepository{})
	controller.state.Sessions = []desktopstate.SessionState{{ID: "session-1", Status: desktopstate.TaskRunning}}

	controller.ReconnectMCP()

	if got := controller.Snapshot().Status; got != "Cannot reconnect ACP while a session is active" {
		t.Fatalf("status = %q", got)
	}
	if controller.Snapshot().MCPReconnecting {
		t.Fatal("busy session started an ACP reconnect")
	}
}

func TestMCPSavePersistsNormalizedState(t *testing.T) {
	repository := &gioMCPRepository{save: make(chan []userstores.MCPIntegration, 1)}
	controller := newMCPTestController(repository)

	controller.SaveMCPIntegration("docs", "mcp-docs", `["--stdio"]`, `["TOKEN"]`)
	saved := <-repository.save
	if !reflect.DeepEqual(saved, []userstores.MCPIntegration{{Name: "docs", Command: "mcp-docs", Args: []string{"--stdio"}, Env: []string{"TOKEN"}}}) {
		t.Fatalf("saved = %#v", saved)
	}
	for i := 0; i < 100 && controller.Snapshot().MCPUpdating; i++ {
		time.Sleep(time.Millisecond)
	}
	if controller.Snapshot().MCPUpdating {
		t.Fatal("MCP mutation did not finish")
	}
	if got := controller.state.Integrations; len(got) != 1 || got[0].Name != "docs" {
		t.Fatalf("state integrations = %#v", got)
	}
}

func TestMCPUpsertNormalizesAndDeduplicates(t *testing.T) {
	items, err := upsertMCPIntegration([]desktopstate.MCPIntegrationState{
		{Name: "z", Command: "z-server", Env: []string{"TOKEN=secret"}},
	}, desktopstate.MCPIntegrationState{Name: "a", Command: "a-server", Args: []string{" --stdio "}})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Name != "a" || items[1].Env[0] != "TOKEN" {
		t.Fatalf("items = %#v", items)
	}
}

func TestParseSmartArgumentsAndEnvironment(t *testing.T) {
	args, err := parseMCPStringList("--stdio --log-level debug")
	if err != nil {
		t.Fatalf("parseMCPStringList: %v", err)
	}
	if !reflect.DeepEqual(args, []string{"--stdio", "--log-level", "debug"}) {
		t.Fatalf("unexpected args: %#v", args)
	}

	env, err := parseMCPEnvironmentKeys("API_KEY, GH_TOKEN\nPROT_SECRET")
	if err != nil {
		t.Fatalf("parseMCPEnvironmentKeys: %v", err)
	}
	if !reflect.DeepEqual(env, []string{"API_KEY", "GH_TOKEN", "PROT_SECRET"}) {
		t.Fatalf("unexpected env: %#v", env)
	}
}
