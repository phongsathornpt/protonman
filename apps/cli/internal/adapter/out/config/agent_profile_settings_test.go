package config

import (
	"context"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func TestUserAgentProfileSettingsStoreRoundTripAndValidation(t *testing.T) {
	home := t.TempDir()
	store := NewUserAgentProfileSettingsStore(home)

	initial, err := store.Load(context.Background())
	if err != nil {
		t.Fatalf("Load default: %v", err)
	}
	if !initial.SubagentsEnabled || initial.Profile != "universal" || initial.ReasoningEffort != domain.ReasoningDefault {
		t.Fatalf("unexpected defaults: %+v", initial)
	}

	err = store.Save(context.Background(), app.AgentProfileSettings{
		SubagentsEnabled: true,
		Profile:          "universal",
		Subagents: map[string]modelconfig.SubagentRoute{
			"strength": {Provider: "openai"},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "provider and model") {
		t.Fatalf("expected pair validation error, got %v", err)
	}

	err = store.Save(context.Background(), app.AgentProfileSettings{
		SubagentsEnabled: false,
		Profile:          "universal",
		Runtime:          "protonman",
		ReasoningEffort:  domain.ReasoningHigh,
		Subagents: map[string]modelconfig.SubagentRoute{
			"strength":     {Provider: "OpenAI", Model: "gpt-4.1", ReasoningEffort: domain.ReasoningMedium},
			"agility":      {Runtime: "Antigravity", ReasoningEffort: domain.ReasoningLow},
			"intelligence": {}, // pruned as default/empty
		},
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}

	loaded, err := store.Load(context.Background())
	if err != nil {
		t.Fatalf("Load saved: %v", err)
	}
	if loaded.SubagentsEnabled || loaded.Profile != "universal" || loaded.Runtime != "protonman" || loaded.ReasoningEffort != domain.ReasoningHigh {
		t.Fatalf("loaded = %+v", loaded)
	}
	if got := loaded.Subagents["strength"]; got.Runtime != "" || got.Provider != "openai" || got.Model != "gpt-4.1" || got.ReasoningEffort != domain.ReasoningMedium {
		t.Fatalf("strength = %+v", got)
	}
	if got := loaded.Subagents["agility"]; got.Runtime != "antigravity" || got.ReasoningEffort != domain.ReasoningLow || got.Provider != "" {
		t.Fatalf("agility = %+v", got)
	}
	if _, exists := loaded.Subagents["intelligence"]; exists {
		t.Fatalf("expected empty intelligence override to be pruned, got %+v", loaded.Subagents["intelligence"])
	}

	// External runtime cannot be combined with provider/model overrides.
	err = store.Save(context.Background(), app.AgentProfileSettings{
		SubagentsEnabled: true,
		Profile:          "universal",
		Subagents: map[string]modelconfig.SubagentRoute{
			"agility": {Runtime: "antigravity", Provider: "openai", Model: "gpt-4.1"},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "external runtime") {
		t.Fatalf("expected external runtime mutual exclusion error, got %v", err)
	}
	// Invalid runtime ID rejected.
	err = store.Save(context.Background(), app.AgentProfileSettings{
		SubagentsEnabled: true,
		Profile:          "universal",
		Subagents: map[string]modelconfig.SubagentRoute{
			"agility": {Runtime: "agy bad!"},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "invalid runtime id") {
		t.Fatalf("expected invalid runtime id error, got %v", err)
	}
}

func TestMergeSubagentRuntimeOverridesAcrossLayersAndValidation(t *testing.T) {
	strPtr := func(s string) *string { return &s }

	// User sets external runtime; trusted project overrides with provider+model -> clears inherited runtime.
	snap := DefaultSnapshot()
	if err := mergeDocument(fileDocument{
		Agent: fileAgent{
			Runtime: strPtr("antigravity"),
			Subagents: map[string]fileSubagent{
				"strength": {Runtime: "antigravity"},
			},
		},
	}, &snap, SourceUser); err != nil {
		t.Fatalf("merge user doc: %v", err)
	}
	if err := mergeDocument(fileDocument{
		Agent: fileAgent{
			Subagents: map[string]fileSubagent{
				"strength": {Provider: "opencode-go", Model: "deepseek-v4.1-flash"},
			},
		},
	}, &snap, SourceProject); err != nil {
		t.Fatalf("project override with provider/model should clear inherited runtime: %v", err)
	}
	if got := snap.Agent.Subagents["strength"]; got.Runtime != "" || got.Provider != "opencode-go" || got.Model != "deepseek-v4.1-flash" {
		t.Fatalf("strength after project model override = %+v", got)
	}

	// Reverse: user sets provider+model; trusted project overrides with external runtime -> clears provider/model.
	snap = DefaultSnapshot()
	if err := mergeDocument(fileDocument{
		Agent: fileAgent{
			Subagents: map[string]fileSubagent{
				"agility": {Provider: "opencode-go", Model: "subq-savant-1.4-free"},
			},
		},
	}, &snap, SourceUser); err != nil {
		t.Fatalf("merge user provider/model doc: %v", err)
	}
	if err := mergeDocument(fileDocument{
		Agent: fileAgent{
			Subagents: map[string]fileSubagent{
				"agility": {Runtime: "antigravity"},
			},
		},
	}, &snap, SourceProject); err != nil {
		t.Fatalf("project override with external runtime should clear inherited provider/model: %v", err)
	}
	if got := snap.Agent.Subagents["agility"]; got.Runtime != "antigravity" || got.Provider != "" || got.Model != "" {
		t.Fatalf("agility after project runtime override = %+v", got)
	}

	// Same document combining external runtime and provider/model is still rejected.
	snap = DefaultSnapshot()
	if err := mergeDocument(fileDocument{
		Agent: fileAgent{
			Subagents: map[string]fileSubagent{
				"agility": {Runtime: "antigravity", Provider: "opencode-go", Model: "x"},
			},
		},
	}, &snap, SourceUser); err == nil || !strings.Contains(err.Error(), "cannot be combined") {
		t.Fatalf("expected same-layer conflict error, got %v", err)
	}

	// Invalid agent.runtime and subagent runtime IDs rejected.
	snap = DefaultSnapshot()
	if err := mergeDocument(fileDocument{Agent: fileAgent{Runtime: strPtr("agy bad!")}}, &snap, SourceUser); err == nil || !strings.Contains(err.Error(), "invalid runtime id") {
		t.Fatalf("expected invalid agent.runtime error, got %v", err)
	}
	snap = DefaultSnapshot()
	if err := mergeDocument(fileDocument{Agent: fileAgent{Subagents: map[string]fileSubagent{"strength": {Runtime: "bad id"}}}}, &snap, SourceUser); err == nil || !strings.Contains(err.Error(), "invalid runtime id") {
		t.Fatalf("expected invalid subagent runtime error, got %v", err)
	}
}
