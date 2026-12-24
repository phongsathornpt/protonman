package builtin

import (
	"context"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

type invalidSchemaHandler struct{}

func (invalidSchemaHandler) Definition() tool.Definition {
	return tool.Definition{
		Name:        "invalid_schema",
		Description: "invalid schema fixture",
		Kind:        tool.KindRead,
		Mutability:  tool.MutabilityReadOnly,
		InputSchema: map[string]any{
			"type":     "object",
			"required": "path",
		},
	}
}

func (invalidSchemaHandler) Execute(context.Context, tool.Call) (tool.Result, error) {
	return tool.Result{}, nil
}

func TestRegistryRejectsMalformedToolSchema(t *testing.T) {
	registry, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(invalidSchemaHandler{}); err == nil {
		t.Fatal("Register() error = nil, want malformed schema rejection")
	}
	if got := len(registry.Definitions()); got != 0 {
		t.Fatalf("definitions = %d after rejected schema, want 0", got)
	}
}

type cachedSchemaHandler struct{}

func (cachedSchemaHandler) Definition() tool.Definition {
	return tool.Definition{
		Name:        "cached_schema",
		Description: "cached schema fixture",
		Kind:        tool.KindRead,
		Mutability:  tool.MutabilityReadOnly,
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{"type": "string"},
			},
		},
		OutputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"ok": map[string]any{"type": "boolean"},
			},
		},
	}
}

func (cachedSchemaHandler) Execute(context.Context, tool.Call) (tool.Result, error) {
	return tool.Result{}, nil
}

func TestRegistryCachesCompiledSchemaValidators(t *testing.T) {
	registry, err := NewRegistry(cachedSchemaHandler{})
	if err != nil {
		t.Fatal(err)
	}
	input1, output1, ok := registry.CompiledValidators("cached_schema")
	if !ok || input1 == nil || output1 == nil {
		t.Fatalf("CompiledValidators() = (%v, %v, %v), want cached input/output validators", input1, output1, ok)
	}
	input2, output2, ok := registry.CompiledValidators("cached_schema")
	if !ok || input1 != input2 || output1 != output2 {
		t.Fatal("CompiledValidators() did not return the registration-time validator instances")
	}
	if _, _, ok := registry.CompiledValidators("missing"); ok {
		t.Fatal("CompiledValidators(missing) ok = true, want false")
	}
	snapshot, ok := registry.LookupSnapshot("cached_schema")
	if !ok || snapshot.Handler == nil || snapshot.Definition.Name != "cached_schema" {
		t.Fatalf("LookupSnapshot() = %#v, %v", snapshot, ok)
	}
	if !snapshot.ValidatorsCompiled || snapshot.InputValidator != input1 || snapshot.OutputValidator != output1 {
		t.Fatal("LookupSnapshot() did not bind the cached validators to the handler")
	}
	if err := registry.ReplaceNamespace("cached_", []tool.Handler{cachedSchemaHandler{}}); err != nil {
		t.Fatal(err)
	}
	replaced, ok := registry.LookupSnapshot("cached_schema")
	if !ok || !replaced.ValidatorsCompiled {
		t.Fatalf("replacement LookupSnapshot() = %#v, %v", replaced, ok)
	}
	if replaced.InputValidator == snapshot.InputValidator || replaced.OutputValidator == snapshot.OutputValidator {
		t.Fatal("replacement snapshot reused validators from the previous registry generation")
	}
}

type namedSchemaHandler struct{ name string }

func (h namedSchemaHandler) Definition() tool.Definition {
	return tool.Definition{Name: h.name, Description: h.name, Kind: tool.KindRead, Mutability: tool.MutabilityReadOnly, InputSchema: tool.NoArgumentsSchema()}
}
func (h namedSchemaHandler) Execute(context.Context, tool.Call) (tool.Result, error) {
	return tool.Result{}, nil
}

func TestRegistryRegisterBatchIsAtomic(t *testing.T) {
	registry, err := NewRegistry(namedSchemaHandler{name: "existing"})
	if err != nil {
		t.Fatal(err)
	}
	err = registry.RegisterBatch([]tool.Handler{
		namedSchemaHandler{name: "new-one"},
		namedSchemaHandler{name: "existing"},
	})
	if err == nil {
		t.Fatal("RegisterBatch() error = nil")
	}
	if _, ok := registry.Lookup("new-one"); ok {
		t.Fatal("new-one was partially registered")
	}
	if got := len(registry.Definitions()); got != 1 {
		t.Fatalf("definitions = %d, want 1", got)
	}
}

func TestRegistryReplaceNamespaceIsAtomic(t *testing.T) {
	registry, err := NewRegistry(
		namedSchemaHandler{name: "read"},
		namedSchemaHandler{name: "mcp.db.old"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.ReplaceNamespace("mcp.db.", []tool.Handler{
		namedSchemaHandler{name: "mcp.db.new"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, ok := registry.Lookup("mcp.db.old"); ok {
		t.Fatal("old namespace tool still registered")
	}
	if _, ok := registry.Lookup("mcp.db.new"); !ok {
		t.Fatal("new namespace tool missing")
	}
	if _, ok := registry.Lookup("read"); !ok {
		t.Fatal("unrelated tool removed")
	}

	before := registry.Definitions()
	if err := registry.ReplaceNamespace("mcp.db.", []tool.Handler{
		namedSchemaHandler{name: "mcp.db.next"},
		invalidSchemaHandler{},
	}); err == nil {
		t.Fatal("invalid replacement error = nil")
	}
	after := registry.Definitions()
	if len(before) != len(after) || before[1].Name != after[1].Name {
		t.Fatalf("failed replacement mutated registry: before=%#v after=%#v", before, after)
	}
}

func TestRegistryReplaceNamespacePublishesCanonicalOrder(t *testing.T) {
	registry, err := NewRegistry(
		namedSchemaHandler{name: "read"},
		namedSchemaHandler{name: "mcp.db.old"},
		namedSchemaHandler{name: "edit"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.ReplaceNamespace("mcp.db.", []tool.Handler{
		namedSchemaHandler{name: "mcp.db.zeta"},
		namedSchemaHandler{name: "mcp.db.alpha"},
		namedSchemaHandler{name: "mcp.db.middle"},
	}); err != nil {
		t.Fatal(err)
	}
	definitions := registry.Definitions()
	if len(definitions) != 5 {
		t.Fatalf("definitions = %d, want 5", len(definitions))
	}
	want := []string{"read", "mcp.db.alpha", "mcp.db.middle", "mcp.db.zeta", "edit"}
	for i, name := range want {
		if definitions[i].Name != name {
			t.Fatalf("definition[%d] = %q, want %q; definitions=%#v", i, definitions[i].Name, name, definitions)
		}
	}
}

func TestRegistryReplaceNamespaceCanRemoveAllTools(t *testing.T) {
	registry, _ := NewRegistry(namedSchemaHandler{name: "mcp.db.old"}, namedSchemaHandler{name: "read"})
	if err := registry.ReplaceNamespace("mcp.db.", nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := registry.Lookup("mcp.db.old"); ok {
		t.Fatal("namespace tool not removed")
	}
	if _, ok := registry.Lookup("read"); !ok {
		t.Fatal("unrelated tool removed")
	}
}

func TestRegistryPublishesCanonicalReadTool(t *testing.T) {
	registry, err := NewRegistry(namedSchemaHandler{name: tool.NameRead})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := registry.Lookup(tool.NameRead); !ok {
		t.Fatal("canonical read handler did not resolve")
	}
	found := false
	for _, definition := range registry.Definitions() {
		if definition.Name == tool.NameRead {
			found = true
		}
	}
	if !found {
		t.Fatal("canonical read definition was not published")
	}
}
