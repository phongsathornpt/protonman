//go:build desktop_wails

package controller

import (
	"encoding/json"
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
