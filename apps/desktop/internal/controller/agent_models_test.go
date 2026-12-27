//go:build desktop_wails

package controller

import (
	"slices"
	"testing"
)

func TestDedupeModels(t *testing.T) {
	got := dedupeModels([]string{" gpt-4.1 ", "", "claude-sonnet-4", "gpt-4.1", "gemini-2.5-flash"})
	want := []string{"gpt-4.1", "claude-sonnet-4", "gemini-2.5-flash"}
	if !slices.Equal(got, want) {
		t.Fatalf("dedupeModels = %#v, want %#v", got, want)
	}
}

func TestRefreshAgentModelsLoadsFromACPSessionOptions(t *testing.T) {
	client, recordPath := startDesktopProtocolHelper(t)
	defer func() { _ = client.Close() }()

	c := newTestController()
	c.client = client
	c.connection = ConnectionConnected
	c.features = acpAgentFeatures{SupportsSessionOptions: true}
	c.state.Projects = nil

	c.RefreshAgentModels(ProtonmanAgentID)
	_ = waitForRecordedMethod(t, recordPath, "session/options")

	snap := c.Snapshot()
	if snap.AgentModelsLoading[ProtonmanAgentID] {
		t.Fatal("expected AgentModelsLoading cleared after RefreshAgentModels")
	}
	if errMsg := snap.AgentModelsError[ProtonmanAgentID]; errMsg != "" {
		t.Fatalf("unexpected AgentModelsError: %q", errMsg)
	}
	got := snap.AgentAvailableModels[ProtonmanAgentID]
	if !slices.Equal(got, []string{"gpt-options"}) {
		t.Fatalf("AgentAvailableModels[%q] = %#v, want [gpt-options]", ProtonmanAgentID, got)
	}
}

func TestRefreshAgentModelsWhenDisconnectedSetsError(t *testing.T) {
	c := newTestController()
	c.connection = ConnectionReconnecting
	c.client = nil
	c.RefreshAgentModels(AntigravityAgentID)
	snap := c.Snapshot()
	if snap.AgentModelsError[AntigravityAgentID] == "" {
		t.Fatal("expected AgentModelsError when runtime is disconnected")
	}
	if snap.AgentModelsLoading[AntigravityAgentID] {
		t.Fatal("expected AgentModelsLoading false when disconnected")
	}
}
