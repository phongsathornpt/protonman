package agent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/agentcatalog"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/turn"
	port "github.com/phongsathornpt/protonman/packages/proton-sdk/port"
)

func TestFilterRegistryForDefinitionHonorsCatalogToolsAndDepth(t *testing.T) {
	base := staticRegistry{handlers: map[string]tool.Handler{
		"read":     dummyHandler{def: tool.Definition{Name: "read", Kind: tool.KindRead}},
		"edit":     dummyHandler{def: tool.Definition{Name: "edit", Kind: tool.KindEdit}},
		"bash":     dummyHandler{def: tool.Definition{Name: "bash", Kind: tool.KindBash}},
		"subagent": dummyHandler{def: tool.Definition{Name: "subagent", Kind: tool.KindAgent}},
		"wait":     dummyHandler{def: tool.Definition{Name: "wait", Kind: tool.KindAgent}},
		"cancel":   dummyHandler{def: tool.Definition{Name: "cancel", Kind: tool.KindAgent}},
		"todo":     dummyHandler{def: tool.Definition{Name: "todo", Kind: tool.KindTask}},
	}}
	general, _ := agentcatalog.DefaultCatalog()
	generalDef, _ := general.Get("general")
	exploreDef, _ := general.Get("explore")

	child := FilterRegistryForDefinition(base, generalDef, 1, 2)
	for _, name := range []string{"read", "edit", "bash", "subagent", "wait", "cancel"} {
		if _, ok := child.Lookup(name); !ok {
			t.Fatalf("general depth 1 missing %s", name)
		}
	}
	if _, ok := child.Lookup("todo"); ok {
		t.Fatal("general child exposed todo task tool")
	}
	atLimit := FilterRegistryForDefinition(base, generalDef, 2, 2)
	if _, ok := atLimit.Lookup("subagent"); ok {
		t.Fatal("depth limit child exposed subagent spawn tool")
	}
	for _, name := range []string{"wait", "cancel"} {
		if _, ok := atLimit.Lookup(name); !ok {
			t.Fatalf("depth limit child missing %s lifecycle control", name)
		}
	}
	explore := FilterRegistryForDefinition(base, exploreDef, 1, 2)
	for _, name := range []string{"subagent", "wait", "cancel", "edit", "bash"} {
		if _, ok := explore.Lookup(name); ok {
			t.Fatalf("explore exposed forbidden tool %s", name)
		}
	}
	if _, ok := explore.Lookup("read"); !ok {
		t.Fatal("explore missing read")
	}
}

func TestCoordinatorCustomAgentModelPrecedenceAndCatalogValidation(t *testing.T) {
	def := agentcatalog.Definition{
		ID: "reviewer", Name: "Reviewer", Mode: agentcatalog.ModeSubagent,
		Description: "Reviews patches", SystemPrompt: "You review patches.",
		Mutating: false, AllowedKinds: []tool.Kind{tool.KindRead},
		Model: &agentcatalog.ModelRef{Provider: "prov", Model: "reviewer-model"},
	}
	catalog, err := agentcatalog.New(def)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var refs []string
	coord := NewCoordinator(
		resolverTestModel{id: "parent"},
		emptyRegistry{},
		nil,
		nil,
		WithAgentCatalog(catalog),
		WithAgentModelResolver(func(ref string, fallback port.LanguageModel) (port.LanguageModel, error) {
			mu.Lock()
			refs = append(refs, ref)
			mu.Unlock()
			if strings.Contains(ref, "invalid") {
				return nil, errors.New("invalid model reference")
			}
			return resolverTestModel{id: "bound:" + ref}, nil
		}),
		WithRunnerFactory(func(Profile, *toolcall.Service) (turn.Runner, error) { return &mockRunner{}, nil }),
	)
	defer coord.Close()
	ctx := context.Background()

	first, err := coord.Spawn(ctx, Request{SessionID: "s", Agent: "reviewer", Description: "Review", Task: "review"})
	if err != nil {
		t.Fatalf("spawn reviewer: %v", err)
	}
	if _, err := coord.Wait(ctx, first.ID, time.Second); err != nil {
		t.Fatal(err)
	}
	status, ok := coord.Get(first.ID)
	if !ok || status.Agent != "reviewer" || status.Description != "Review" || status.Profile != ProfileAgility {
		t.Fatalf("reviewer status = %+v ok=%v", status, ok)
	}
	if status.Model != "bound:prov/reviewer-model" {
		t.Fatalf("definition model binding = %q", status.Model)
	}

	second, err := coord.Spawn(ctx, Request{SessionID: "s", Agent: "reviewer", Task: "review again", Model: "other/input#high"})
	if err != nil {
		t.Fatalf("spawn explicit model: %v", err)
	}
	status, _ = coord.Get(second.ID)
	if status.Model != "bound:other/input#high" {
		t.Fatalf("explicit model precedence = %q", status.Model)
	}

	if _, err := coord.Spawn(ctx, Request{SessionID: "s", Agent: "missing", Task: "x"}); err == nil || !strings.Contains(err.Error(), "unknown agent") {
		t.Fatalf("unknown agent error = %v", err)
	}
	if _, err := coord.Spawn(ctx, Request{SessionID: "s", Agent: "universal", Task: "x"}); err == nil || !strings.Contains(err.Error(), "unknown agent") {
		// universal is not in the custom catalog used for this test
		t.Fatalf("missing universal error = %v", err)
	}
	if _, err := coord.Spawn(ctx, Request{SessionID: "s", Agent: "reviewer", Task: "bad", Model: "x/invalid"}); err == nil || !strings.Contains(err.Error(), "invalid model reference") {
		t.Fatalf("invalid model error = %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(refs) < 2 || !strings.Contains(strings.Join(refs, ","), "prov/reviewer-model") {
		t.Fatalf("resolved refs = %v", refs)
	}
}

func TestCoordinatorRejectsNestedDepthBeyondLimit(t *testing.T) {
	coord := NewCoordinator(nil, nil, nil, nil,
		WithSubagentDepth(2),
		WithRunnerFactory(func(Profile, *toolcall.Service) (turn.Runner, error) { return &mockRunner{}, nil }),
	)
	defer coord.Close()
	if _, err := coord.Spawn(context.Background(), Request{SessionID: "s", Profile: ProfileAgility, Task: "too deep", Depth: 3}); !errors.Is(err, ErrDepthLimit) {
		t.Fatalf("depth 3 error = %v, want ErrDepthLimit", err)
	}
	h, err := coord.Spawn(context.Background(), Request{SessionID: "s", Profile: ProfileAgility, Task: "ok", Depth: 2})
	if err != nil {
		t.Fatalf("depth 2 spawn: %v", err)
	}
	if status, ok := coord.Get(h.ID); !ok || status.Depth != 2 {
		t.Fatalf("depth 2 status = %+v ok=%v", status, ok)
	}
}
