//go:build desktop_wails

package controller

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
)

func TestCLIAgentCatalogDefaultsAndCapabilityGating(t *testing.T) {
	if !isProtonmanAgent("") || !isProtonmanAgent(ProtonmanAgentID) || !isProtonmanAgent("ssh:dev") {
		t.Fatal("protonman and ssh agents must classify as Protonman runtimes")
	}
	if isProtonmanAgent(AntigravityAgentID) || !isCLIAgent(AntigravityAgentID) || !isCLIAgent(ClaudeAgentID) || !isCLIAgent(CodexAgentID) {
		t.Fatal("third-party CLI agents must classify as CLI agents")
	}
	if isValidCLIAgentID("ssh:evil") || isValidCLIAgentID("Bad Name") || !isValidCLIAgentID("antigravity") {
		t.Fatal("agent ID validation mismatch")
	}

	c := newTestController()
	c.mu.Lock()
	c.ensureCLIAgentsLocked()
	snaps := c.cliAgentSnapshotsLocked()
	c.mu.Unlock()
	if len(snaps) < 4 {
		t.Fatalf("expected >=4 built-in catalog agents, got %d", len(snaps))
	}
	for _, s := range snaps {
		if s.ID == ProtonmanAgentID {
			if !s.Enabled || !s.AutoStart {
				t.Fatalf("protonman must stay enabled & auto-started: %#v", s)
			}
			continue
		}
		if s.AutoStart {
			t.Fatalf("third-party agent %s should default AutoStart=false for low memory", s.ID)
		}
	}
}

func TestPreferredACPAuthMethodSupportsMultiMethodAgents(t *testing.T) {
	methods := []ACPAuthMethod{
		{ID: "oauth-personal", Name: "Continue with Google"},
		{ID: "gemini-api-key", Name: "Gemini API key"},
		{ID: "agent-platform", Name: "Agent Platform"},
	}
	// No preference with multiple methods -> must NOT auto-pick arbitrarily.
	if _, ok := preferredACPAuthMethod(ACPAgentProfile{ID: AntigravityAgentID}, methods); ok {
		t.Fatal("must not auto-pick when multiple auth methods exist without preference")
	}
	// Explicit preference selects the saved method.
	got, ok := preferredACPAuthMethod(ACPAgentProfile{ID: AntigravityAgentID, PreferredAuthMethod: "gemini-api-key"}, methods)
	if !ok || got.ID != "gemini-api-key" {
		t.Fatalf("preferred auth method = %#v ok=%v", got, ok)
	}
}

func TestSaveAndResetCustomCLIAgent(t *testing.T) {
	c := newTestController()
	if err := c.SaveAgentConfig(preferences.ACPAgentConfig{
		ID:          "my-acp",
		DisplayName: "My ACP",
		Command:     "/bin/echo",
		Args:        []string{"--acp"},
		Enabled:     true,
		AutoStart:   false,
	}); err != nil {
		t.Fatal(err)
	}
	c.mu.RLock()
	found := c.cliAgents["my-acp"] != nil
	c.mu.RUnlock()
	if !found {
		t.Fatal("custom agent was not registered")
	}
	if err := c.ResetOrDeleteAgent("my-acp"); err != nil {
		t.Fatal(err)
	}
	c.mu.RLock()
	stillThere := c.cliAgents["my-acp"] != nil
	c.mu.RUnlock()
	if stillThere {
		t.Fatal("custom agent was not deleted")
	}
}

func TestPerAgentSessionLocksDoNotBlockEachOther(t *testing.T) {
	var reg agentSessionLockRegistry
	unlockA := reg.lockFor(ProtonmanAgentID)
	done := make(chan struct{})
	go func() {
		unlockB := reg.lockFor(AntigravityAgentID)
		unlockB()
		close(done)
	}()
	<-done
	unlockA()
}

func TestMarkAgentAuthRequiredLocked(t *testing.T) {
	c := newTestController()
	c.mu.Lock()
	c.ensureClientRegistryLocked()
	c.ensureCLIAgentsLocked()
	c.agentFeatures[AntigravityAgentID] = acpAgentFeatures{
		AuthMethods: []ACPAuthMethod{{ID: "oauth-personal", Name: "Google"}},
	}
	authErr := &acpclient.RPCError{Code: acpErrorAuthRequired, Message: "authentication required"}
	if c.markAgentAuthRequiredLocked(ProtonmanAgentID, authErr) {
		t.Fatal("must not mark built-in protonman as pendingAuth CLI agent")
	}
	if !c.markAgentAuthRequiredLocked(AntigravityAgentID, authErr) {
		t.Fatal("expected antigravity to transition to auth_required")
	}
	rt := c.cliAgents[AntigravityAgentID]
	c.mu.Unlock()
	if !rt.pendingAuth || rt.state != "auth_required" {
		t.Fatalf("unexpected antigravity auth state: %#v", rt)
	}
}

func TestHandleAuthStatusNotificationRoutesCLIAgentAndDisconnectResetsAuth(t *testing.T) {
	c := newTestController()
	client := &acpclient.Client{}
	c.mu.Lock()
	c.ensureClientRegistryLocked()
	c.ensureCLIAgentsLocked()
	c.registerAgentClientLocked(AntigravityAgentID, acpAgentFeatures{SupportsAuthStatus: true}, client, "")
	rt := c.cliAgents[AntigravityAgentID]
	rt.state = "auth_required"
	rt.status = "Sign in needed"
	rt.pendingAuth = true
	rt.authState = "unauthenticated"
	rt.authError = "old error"
	prevSeq := rt.authSeq
	c.mu.Unlock()

	// Notification from an unknown client must be ignored.
	c.handleAuthStatusNotificationFrom(&acpclient.Client{}, json.RawMessage(`{"state":"authenticated"}`))
	c.mu.RLock()
	if rt.authState != "unauthenticated" || c.authState != "" {
		c.mu.RUnlock()
		t.Fatalf("unknown client mutated auth state: cli=%q proton=%q", rt.authState, c.authState)
	}
	c.mu.RUnlock()

	// Notification from the registered CLI client updates that agent (not Protonman).
	c.handleAuthStatusNotificationFrom(client, json.RawMessage(`{"state":"authenticated","accounts":[{"label":"Work"}]}`))
	c.mu.RLock()
	if c.authState != "" {
		c.mu.RUnlock()
		t.Fatalf("CLI auth notification leaked into Protonman authState: %q", c.authState)
	}
	if rt.authState != "authenticated" || rt.pendingAuth || rt.state != "connected" || len(rt.authAccounts) != 1 || rt.authSeq <= prevSeq {
		c.mu.RUnlock()
		t.Fatalf("CLI auth notification did not update runtime cleanly: %#v", rt)
	}
	c.mu.RUnlock()

	// Disconnect clears stale auth state, accounts, error, and bumps authSeq.
	seqBeforeDisconnect := rt.authSeq
	c.markDisconnected(client)
	c.mu.RLock()
	if rt.authState != "" || len(rt.authAccounts) != 0 || rt.authError != "" || rt.pendingAuth || rt.authBusy || rt.authSeq <= seqBeforeDisconnect {
		c.mu.RUnlock()
		t.Fatalf("markDisconnected left stale CLI auth state: %#v", rt)
	}
	c.mu.RUnlock()
}

func TestResolveCLIAgentExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX executable mode test")
	}
	home := t.TempDir()
	binDir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	targetDir := t.TempDir()
	exePath := filepath.Join(targetDir, "fake-agent")
	if err := os.WriteFile(exePath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	nonExePath := filepath.Join(targetDir, "not-exe")
	if err := os.WriteFile(nonExePath, []byte("text"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(binDir, "linked-agent")
	if err := os.Symlink(exePath, linkPath); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", "")

	if got, ok := resolveCLIAgentExecutable(exePath); !ok || got != exePath {
		t.Fatalf("abs exe = (%q, %v), want (%q, true)", got, ok, exePath)
	}
	if _, ok := resolveCLIAgentExecutable(nonExePath); ok {
		t.Fatal("non-executable file should not resolve")
	}
	if _, ok := resolveCLIAgentExecutable(targetDir); ok {
		t.Fatal("directory should not resolve")
	}
	if _, ok := resolveCLIAgentExecutable("../fake-agent"); ok {
		t.Fatal("traversal relative path without matching file should not resolve")
	}
	if _, ok := resolveCLIAgentExecutable("fake-agent\x00evil"); ok {
		t.Fatal("NUL byte command should not resolve")
	}
	if got, ok := resolveCLIAgentExecutable("linked-agent"); !ok || got != linkPath {
		t.Fatalf("candidate symlink = (%q, %v), want (%q, true)", got, ok, linkPath)
	}
}

func TestApplyEnvACPAgentsRespectsExplicitEnabledFalse(t *testing.T) {
	t.Setenv("PROTONMAN_ACP_AGENTS_JSON", `[
		{"id":"disabled-agent","displayName":"Disabled","command":"sh","enabled":false},
		{"id":"default-agent","displayName":"Default","command":"sh"}
	]`)
	c := newTestController()
	defer c.Close()
	c.mu.Lock()
	c.applyEnvACPAgentsLocked()
	disabled := c.cliAgents["disabled-agent"]
	enabled := c.cliAgents["default-agent"]
	c.mu.Unlock()
	if disabled == nil || disabled.profile.Enabled {
		t.Fatalf("explicit enabled=false was ignored: %#v", disabled)
	}
	if enabled == nil || !enabled.profile.Enabled {
		t.Fatalf("omitted enabled should default to true: %#v", enabled)
	}
}

func TestBuiltInCodexUsesNativeAppServerAndPreservesLegacyAdapter(t *testing.T) {
	c := newTestController()
	c.mu.Lock()
	c.ensureCLIAgentsLocked()
	rt := c.cliAgents[CodexAgentID]
	c.mu.Unlock()
	if rt == nil {
		t.Fatal("codex runtime missing from built-in catalog")
	}
	if rt.profile.Transport != "native" || rt.profile.Command != "codex" {
		t.Fatalf("expected native codex default, got %+v", rt.profile)
	}
	if !usesNativeCodexAppServer(rt.profile) {
		t.Fatal("expected built-in codex profile to dispatch via codexbridge")
	}
	legacy := ACPAgentProfile{ID: CodexAgentID, Transport: "adapter", Command: "codex-acp"}
	if usesNativeCodexAppServer(legacy) {
		t.Fatal("legacy codex-acp profile must continue using standard ACP transport")
	}
	customNative := ACPAgentProfile{ID: CodexAgentID, Transport: "custom", Command: "/opt/homebrew/bin/codex", Args: []string{"app-server", "--listen", "stdio://"}}
	if !usesNativeCodexAppServer(customNative) {
		t.Fatal("explicit codex app-server profile should dispatch via codexbridge")
	}

	// Auth progress notifications update authProgress without clobbering authState.
	client := &acpclient.Client{}
	c.mu.Lock()
	c.ensureClientRegistryLocked()
	c.registerAgentClientLocked(CodexAgentID, acpAgentFeatures{SupportsAuthStatus: true}, client, "")
	rt.authState = "unauthenticated"
	rt.authBusy = true
	rt.authProgress = "Starting…"
	c.mu.Unlock()
	c.handleAuthStatusNotificationFrom(client, json.RawMessage(`{"progress":"Enter code ABCD-1234 at https://auth.openai.com/device"}`))
	c.mu.RLock()
	gotState, gotProgress := rt.authState, rt.authProgress
	c.mu.RUnlock()
	if gotState != "unauthenticated" || gotProgress != "Enter code ABCD-1234 at https://auth.openai.com/device" {
		t.Fatalf("unexpected auth progress update: state=%q progress=%q", gotState, gotProgress)
	}

	// applyAgentConfigsLocked keeps Codex Transport aligned with codex-acp vs codex app-server.
	c.mu.Lock()
	c.applyAgentConfigsLocked([]preferences.ACPAgentConfig{{ID: CodexAgentID, Command: "codex-acp", Enabled: true}})
	legacyTransport := rt.profile.Transport
	c.applyAgentConfigsLocked([]preferences.ACPAgentConfig{{ID: CodexAgentID, Command: "codex", Args: []string{"app-server", "--listen", "stdio://"}, Enabled: true}})
	nativeTransport := rt.profile.Transport
	c.mu.Unlock()
	if legacyTransport != "adapter" || nativeTransport != "native" {
		t.Fatalf("transport sync mismatch: legacy=%q native=%q", legacyTransport, nativeTransport)
	}

	// initializeACPResponse parses sessionCapabilities.steer.
	var initResp initializeACPResponse
	if err := json.Unmarshal([]byte(`{"protocolVersion":1,"agentCapabilities":{"sessionCapabilities":{"steer":{}}}}`), &initResp); err != nil {
		t.Fatal(err)
	}
	if !initResp.features().SupportsSessionSteer {
		t.Fatal("expected SupportsSessionSteer=true when steer capability is advertised")
	}
}
