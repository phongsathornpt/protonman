package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
	domain "github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	port "github.com/phongsathornpt/protonman/packages/proton-sdk/port"
)

type subagentFallbackModel struct{ id string }

func (m subagentFallbackModel) Provider() string { return "fallback" }
func (m subagentFallbackModel) ModelID() string  { return m.id }
func (subagentFallbackModel) Capabilities() domain.ModelCapabilities {
	return domain.ModelCapabilities{Tools: true}
}
func (subagentFallbackModel) Stream(context.Context, domain.Request) (port.Stream, error) {
	return nil, nil
}

func TestBuildSubagentModelResolverBuildsConfiguredOverride(t *testing.T) {
	resolver, err := app.BuildSubagentModelResolver(app.SubagentModelResolverSpec{
		Providers: map[string]config.ProviderConfig{
			"openai": {Type: "openai", APIKey: "test-key"},
		},
		Overrides: map[string]config.SubagentModelConfig{
			"strength": {Provider: "OPENAI", Model: "gpt-test-coder"},
		},
		SessionID:    "session-test",
		ModelFactory: model.Factory{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolver == nil {
		t.Fatal("resolver is nil")
	}
	fallback := subagentFallbackModel{id: "fallback-model"}
	resolved := resolver.Resolve(agent.ProfileStrength, fallback)
	if resolved.ModelID() != "gpt-test-coder" {
		t.Fatalf("resolved model = %q, want gpt-test-coder", resolved.ModelID())
	}
	inherited := resolver.Resolve(agent.ProfileAgility, fallback)
	if inherited.ModelID() != fallback.id {
		t.Fatalf("inherited model = %q, want %q", inherited.ModelID(), fallback.id)
	}
}

func TestBuildSubagentModelResolverReturnsNilWithoutOverrides(t *testing.T) {
	resolver, err := app.BuildSubagentModelResolver(app.SubagentModelResolverSpec{})
	if err != nil {
		t.Fatal(err)
	}
	if resolver != nil {
		t.Fatalf("resolver = %#v, want nil", resolver)
	}
}
func TestBuildSubagentModelResolverRejectsMissingProvider(t *testing.T) {
	_, err := app.BuildSubagentModelResolver(app.SubagentModelResolverSpec{
		Overrides: map[string]config.SubagentModelConfig{
			"intelligence": {Provider: "missing", Model: "reasoner"},
		},
		ModelFactory: model.Factory{},
	})
	if err == nil || !strings.Contains(err.Error(), "provider \"missing\" is not configured") {
		t.Fatalf("error = %v, want missing provider error", err)
	}
}

func TestBuildSubagentModelResolverRejectsMissingCredentials(t *testing.T) {
	_, err := app.BuildSubagentModelResolver(app.SubagentModelResolverSpec{
		Providers: map[string]config.ProviderConfig{
			"anthropic": {Type: "anthropic"},
		},
		Overrides: map[string]config.SubagentModelConfig{
			"intelligence": {Provider: "anthropic", Model: "claude-test"},
		},
		ModelFactory: model.Factory{},
	})
	if err == nil || !strings.Contains(err.Error(), "requires credentials") {
		t.Fatalf("error = %v, want credentials error", err)
	}
}

func TestBuildSubagentModelResolverSkipsReasoningOnlyConfig(t *testing.T) {
	resolver, err := app.BuildSubagentModelResolver(app.SubagentModelResolverSpec{
		Overrides: map[string]config.SubagentModelConfig{
			"intelligence": {ReasoningEffort: domain.ReasoningHigh},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolver != nil {
		t.Fatalf("model resolver = %#v, want nil for reasoning-only config", resolver)
	}
}

func TestBuildSubagentReasoningResolver(t *testing.T) {
	resolver, err := app.BuildSubagentReasoningResolver(map[string]config.SubagentModelConfig{
		"strength":     {ReasoningEffort: domain.ReasoningMedium},
		"agility":      {ReasoningEffort: domain.ReasoningDefault},
		"intelligence": {ReasoningEffort: domain.ReasoningHigh},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolver == nil {
		t.Fatal("reasoning resolver is nil")
	}
	if got := resolver.Resolve(agent.ProfileStrength, domain.ReasoningLow); got != domain.ReasoningMedium {
		t.Fatalf("strength reasoning = %q, want medium", got)
	}
	if got := resolver.Resolve(agent.ProfileAgility, domain.ReasoningLow); got != domain.ReasoningLow {
		t.Fatalf("agility auto reasoning = %q, want fallback low", got)
	}
	if got := resolver.Resolve(agent.ProfileIntelligence, domain.ReasoningMedium); got != domain.ReasoningHigh {
		t.Fatalf("intelligence reasoning = %q, want high", got)
	}
}

func TestBuildSubagentReasoningResolverReturnsNilForAutoOnly(t *testing.T) {
	resolver, err := app.BuildSubagentReasoningResolver(map[string]config.SubagentModelConfig{
		"agility": {ReasoningEffort: domain.ReasoningDefault},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolver != nil {
		t.Fatalf("reasoning resolver = %#v, want nil for auto-only config", resolver)
	}
}
