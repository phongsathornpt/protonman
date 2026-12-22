package agenttool

import (
	"context"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/usecase"
)

type capabilityTestRegistry struct{ handlers map[string]tool.Handler }

func (r capabilityTestRegistry) Lookup(name string) (tool.Handler, bool) {
	h, ok := r.handlers[name]
	return h, ok
}
func (r capabilityTestRegistry) Definitions() []tool.Definition {
	defs := make([]tool.Definition, 0, len(r.handlers))
	for _, name := range []string{"subagent", "wait", "cancel"} {
		if h, ok := r.handlers[name]; ok {
			defs = append(defs, h.Definition())
		}
	}
	return defs
}

func TestCapabilityRegistryHidesSubagentToolsWhenDisabledAndIdle(t *testing.T) {
	coord := agent.NewCoordinator(nil, nil, nil, nil, agent.WithEnabled(false))
	defer coord.Close()
	base := capabilityTestRegistry{handlers: map[string]tool.Handler{
		"subagent": NewSubagent(coord),
		"wait":     NewWaitTool(coord),
		"cancel":   NewCancelTool(coord),
	}}
	reg := NewCapabilityRegistry(base, coord)
	if got := reg.Definitions(); len(got) != 0 {
		t.Fatalf("definitions = %d, want 0", len(got))
	}
}

func TestCapabilityRegistryKeepsLifecycleToolsForExistingAgents(t *testing.T) {
	coord := agent.NewCoordinator(nil, nil, nil, nil)
	defer coord.Close()
	h, err := coord.Spawn(context.Background(), agent.Request{Profile: agent.ProfileAgility, Task: "inspect"})
	if err != nil {
		t.Fatal(err)
	}
	coord.SetEnabled(false)
	base := capabilityTestRegistry{handlers: map[string]tool.Handler{
		"subagent": NewSubagent(coord),
		"wait":     NewWaitTool(coord),
		"cancel":   NewCancelTool(coord),
	}}
	reg := NewCapabilityRegistry(base, coord)
	if _, ok := reg.Lookup("subagent"); ok {
		t.Fatal("new subagent delegation must be hidden when disabled")
	}
	for _, name := range []string{"wait", "cancel"} {
		if _, ok := reg.Lookup(name); !ok {
			t.Fatalf("%s should remain visible for existing agent %s", name, h.ID)
		}
	}
}

type dynamicCapabilityTestRegistry struct{ capabilityTestRegistry }

func (r *dynamicCapabilityTestRegistry) Register(handler tool.Handler) error {
	if r.handlers == nil {
		r.handlers = make(map[string]tool.Handler)
	}
	r.handlers[handler.Definition().Name] = handler
	return nil
}

func (r *dynamicCapabilityTestRegistry) RegisterBatch(handlers []tool.Handler) error {
	for _, handler := range handlers {
		if err := r.Register(handler); err != nil {
			return err
		}
	}
	return nil
}

func (r *dynamicCapabilityTestRegistry) ReplaceNamespace(prefix string, handlers []tool.Handler) error {
	for name := range r.handlers {
		if strings.HasPrefix(name, prefix) {
			delete(r.handlers, name)
		}
	}
	return r.RegisterBatch(handlers)
}

func TestCapabilityRegistryPreservesDynamicRegistrar(t *testing.T) {
	coord := agent.NewCoordinator(nil, nil, nil, nil)
	defer coord.Close()
	base := &dynamicCapabilityTestRegistry{capabilityTestRegistry{handlers: map[string]tool.Handler{}}}
	reg := NewCapabilityRegistry(base, coord)
	dynamic, ok := reg.(tool.DynamicRegistrar)
	if !ok {
		t.Fatal("capability registry dropped DynamicRegistrar")
	}
	h := NewSubagent(coord)
	if err := dynamic.Register(h); err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Lookup("subagent"); !ok {
		t.Fatal("dynamically registered subagent handler is not visible")
	}
}

type compiledCapabilityTestRegistry struct{ capabilityTestRegistry }

type capabilityDefinitionHandler struct{ definition tool.Definition }

func (h capabilityDefinitionHandler) Definition() tool.Definition { return h.definition }
func (h capabilityDefinitionHandler) Execute(context.Context, tool.Call) (tool.Result, error) {
	return tool.Result{}, nil
}

func (r compiledCapabilityTestRegistry) CompiledValidators(name string) (*usecase.ToolSchemaValidator, *usecase.ToolSchemaValidator, bool) {
	handler, ok := r.handlers[name]
	if !ok {
		return nil, nil, false
	}
	definition := handler.Definition()
	input, err := usecase.CompileToolInputValidator(domain.Tool{
		Name: definition.Name, Description: definition.Description, InputSchema: definition.InputSchema,
	})
	return input, nil, err == nil
}

func TestCapabilityRegistryPreservesCompiledValidatorsForVisibleTools(t *testing.T) {
	coord := agent.NewCoordinator(nil, nil, nil, nil)
	defer coord.Close()
	base := compiledCapabilityTestRegistry{capabilityTestRegistry{handlers: map[string]tool.Handler{
		"subagent": NewSubagent(coord),
	}}}
	reg := NewCapabilityRegistry(base, coord)
	compiled, ok := reg.(interface {
		CompiledValidators(string) (*usecase.ToolSchemaValidator, *usecase.ToolSchemaValidator, bool)
	})
	if !ok {
		t.Fatal("capability registry dropped compiled validator cache")
	}
	if _, _, found := compiled.CompiledValidators("subagent"); !found {
		t.Fatal("visible subagent did not preserve compiled validators")
	}
	coord.SetEnabled(false)
	if _, _, found := compiled.CompiledValidators("subagent"); found {
		t.Fatal("hidden subagent exposed cached validators")
	}
}

func TestCapabilityRegistryNarrowsLifecycleToolsWhenDisabled(t *testing.T) {
	coord := agent.NewCoordinator(nil, nil, nil, nil)
	defer coord.Close()
	if _, err := coord.Spawn(context.Background(), agent.Request{Profile: agent.ProfileAgility, Task: "inspect"}); err != nil {
		t.Fatal(err)
	}
	originalHandler := NewSubagent(coord)
	base := compiledCapabilityTestRegistry{capabilityTestRegistry{handlers: map[string]tool.Handler{
		tool.NameSubagent: originalHandler,
		tool.NameWait:     NewWaitTool(coord),
		tool.NameCancel:   NewCancelTool(coord),
	}}}
	reg := NewCapabilityRegistry(base, coord)
	coord.SetEnabled(false)
	definitions := reg.Definitions()
	if len(definitions) != 2 {
		t.Fatalf("definitions = %d, want wait and cancel lifecycle tools", len(definitions))
	}
	for _, def := range definitions {
		if def.Name != tool.NameWait && def.Name != tool.NameCancel {
			t.Fatalf("disabled lifecycle tool = %q, want wait/cancel only", def.Name)
		}
	}
	if _, ok := reg.Lookup(tool.NameSubagent); ok {
		t.Fatal("disabled registry still exposed subagent spawn tool")
	}
	compiled, ok := reg.(interface {
		CompiledValidators(string) (*usecase.ToolSchemaValidator, *usecase.ToolSchemaValidator, bool)
	})
	if !ok {
		t.Fatal("capability registry dropped compiled validator cache")
	}
	if _, _, found := compiled.CompiledValidators(tool.NameSubagent); found {
		t.Fatal("hidden subagent exposed cached validators")
	}
	input, _, found := compiled.CompiledValidators(tool.NameWait)
	if !found || input == nil {
		t.Fatal("wait input validator is unavailable")
	}
	if err := input.Validate([]byte(`{}`)); err != nil {
		t.Fatalf("wait validator rejected empty object: %v", err)
	}
	if err := input.Validate([]byte(`{"unexpected":true}`)); err == nil {
		t.Fatal("wait validator accepted unexpected property")
	}
	originalWait := base.handlers[tool.NameWait].Definition()
	originalWait.Description += " updated"
	base.handlers[tool.NameWait] = capabilityDefinitionHandler{definition: originalWait}
	updatedInput, _, found := compiled.CompiledValidators(tool.NameWait)
	if !found || updatedInput == nil {
		t.Fatal("replacement wait validator is unavailable")
	}
}
