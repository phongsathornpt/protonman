//go:build desktop_wails

package controller

import (
	"strings"
	"sync"
	"testing"

	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

// Cross-provider model switches must go through the provider-aware runtime
// method, not the model-only config-option fast path. The fast path validates
// the model against the *current* provider, so it rejects any model from a
// different provider as "not an advertised session config value".
func TestSetRuntimeModelSwitchesProviderThroughLegacyMethod(t *testing.T) {
	c := newTestController()
	c.state.ActiveSessionID = "session-1"
	c.state.Sessions[0].Runtime.Provider = "openai"
	c.state.Sessions[0].Runtime.Model = "gpt-old"

	c.SetRuntimeModel("anthropic", "claude-new")

	if c.runtimeMutation == "" {
		t.Fatal("provider switch did not start a runtime mutation")
	}
	c.Close()
}

func TestSetRuntimeModelSameProviderKeepsFastPath(t *testing.T) {
	c := newTestController()
	c.state.ActiveSessionID = "session-1"
	c.state.Sessions[0].Runtime.Provider = "openai"
	c.state.Sessions[0].Runtime.Model = "gpt-old"

	c.SetRuntimeModel("openai", "gpt-new")

	if c.runtimeMutation == "" {
		t.Fatal("same-provider model change did not start a runtime mutation")
	}
	c.Close()
}

func TestStartRuntimeMutationSurfacesBlockedReason(t *testing.T) {
	c := newTestController()
	c.state.ActiveSessionID = ""
	c.startRuntimeMutation("protonman/session/set_reasoning", map[string]any{"reasoning": "high"})
	snap := c.Snapshot()
	if !strings.HasPrefix(snap.Status, "Runtime not updated") {
		t.Fatalf("status = %q, want Runtime not updated prefix", snap.Status)
	}
	c.Close()
}

func TestEqualProviderIDIgnoresCase(t *testing.T) {
	if !equalProviderID("OpenAI", "openai") {
		t.Fatal("provider comparison must be case-insensitive")
	}
	if equalProviderID("openai", "anthropic") {
		t.Fatal("different providers must not compare equal")
	}
}

func TestFetchProviderModelsNormalizesLoadingKey(t *testing.T) {
	c := newTestController()
	_ = desktopstate.TaskIdle
	c.FetchProviderModels("OpenAI", "", "", "", nil)
	snap := c.Snapshot()
	if !snap.ProviderModelsLoading["openai"] {
		t.Fatalf("loading keys = %#v, want lower-cased openai", snap.ProviderModelsLoading)
	}
	if snap.ProviderModelsLoading["OpenAI"] {
		t.Fatalf("loading keys = %#v, must not keep raw case", snap.ProviderModelsLoading)
	}
	c.Close()
}

func TestSetRuntimeModelDisconnectedNoRace(t *testing.T) {
	c := newTestController()
	defer c.Close()
	c.connection = ConnectionReconnecting
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			default:
				c.mu.Lock()
				if c.connection == ConnectionConnected {
					c.connection = ConnectionReconnecting
				} else {
					c.connection = ConnectionConnected
				}
				c.mu.Unlock()
			}
		}
	}()
	for range 200 {
		c.setRuntimeModelWithProvider("anthropic", "claude-new")
	}
	close(done)
	wg.Wait()
}

func TestSetRuntimeModelDoesNotPersistDefaultWhenBlocked(t *testing.T) {
	c := newTestController()
	defer c.Close()
	c.connection = ConnectionReconnecting
	c.state.ActiveSessionID = "session-1"
	c.state.Sessions[0].Runtime.Provider = "openai"
	c.state.Sessions[0].Runtime.Model = "gpt-old"
	c.agentDefaultModels = map[string]string{ProtonmanAgentID: "gpt-old"}

	c.SetRuntimeModel("openai", "gpt-new")
	if got := c.agentDefaultModels[ProtonmanAgentID]; got != "gpt-old" {
		t.Fatalf("agentDefaultModels mutated while disconnected: got %q, want %q", got, "gpt-old")
	}
	if !strings.HasPrefix(c.Snapshot().Status, "Runtime not updated") {
		t.Fatalf("status = %q, want Runtime not updated prefix", c.Snapshot().Status)
	}
}

func TestSetRuntimeModelWithProviderSurfacesBusyStatus(t *testing.T) {
	c := newTestController()
	defer c.Close()
	c.state.ActiveSessionID = "session-1"
	c.state.Sessions[0].Runtime.Provider = "openai"
	c.state.Sessions[0].Status = desktopstate.TaskRunning

	c.setRuntimeModelWithProvider("anthropic", "claude-new")
	if !strings.HasPrefix(c.Snapshot().Status, "Runtime not updated") {
		t.Fatalf("status = %q, want Runtime not updated prefix", c.Snapshot().Status)
	}
}

func TestFinishRuntimeMutationKeyClearsWithoutClientLookup(t *testing.T) {
	c := newTestController()
	defer c.Close()
	const key = "remote-1|session-1"
	c.runtimeMutation = key
	c.finishRuntimeMutationKey(key)
	if c.runtimeMutation != "" {
		t.Fatalf("runtimeMutation = %q, want cleared", c.runtimeMutation)
	}
}
