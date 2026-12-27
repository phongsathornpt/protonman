package agentcatalog

import (
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

func TestParseModelRef(t *testing.T) {
	ref, err := ParseModelRef("openai/gpt-5#high")
	if err != nil {
		t.Fatal(err)
	}
	if ref.Provider != "openai" || ref.Model != "gpt-5" || ref.Variant != "high" || ref.String() != "openai/gpt-5#high" {
		t.Fatalf("ref = %#v", ref)
	}
	if _, err := ParseModelRef("gpt-5"); err == nil {
		t.Fatal("expected error for model without provider")
	}
	empty, err := ParseModelRef("")
	if err != nil || empty.String() != "" {
		t.Fatalf("empty ref = %#v err=%v", empty, err)
	}
}

func TestDefaultCatalogBuiltinsAndAliases(t *testing.T) {
	catalog, err := DefaultCatalog()
	if err != nil {
		t.Fatal(err)
	}
	primary, ok := catalog.Get("universal")
	if !ok || !primary.SelectableAsPrimary() || primary.SpawnableAsSubagent() {
		t.Fatalf("universal = %+v ok=%v", primary, ok)
	}
	alias, ok := catalog.Get("build")
	if !ok || alias.ID != "universal" {
		t.Fatalf("build alias = %+v ok=%v", alias, ok)
	}
	general, ok := catalog.Get("GENERAL")
	if !ok || !general.SpawnableAsSubagent() || !general.Mutating {
		t.Fatalf("general = %+v ok=%v", general, ok)
	}
	explore, ok := catalog.Get("explore")
	if !ok || explore.Mutating || explore.SystemPrompt == "" || explore.AllowsKind(tool.KindEdit) || explore.AllowsKind(tool.KindBash) {
		t.Fatalf("explore = %+v ok=%v", explore, ok)
	}
	if !explore.AllowsKind(tool.KindRead) {
		t.Fatal("explore should allow read")
	}
	subagents := catalog.Subagents()
	want := []string{"agility", "explore", "general", "intelligence", "strength"}
	if len(subagents) != len(want) {
		t.Fatalf("subagents = %+v, want %v", subagents, want)
	}
	for i, id := range want {
		if subagents[i].ID != id {
			t.Fatalf("subagents[%d] = %q, want %q", i, subagents[i].ID, id)
		}
	}
	for alias, id := range map[string]string{"AGI": "agility", "INT": "intelligence", "STR": "strength"} {
		if def, ok := catalog.Get(alias); !ok || def.ID != id {
			t.Fatalf("%s resolved to %q, want %q", alias, def.ID, id)
		}
	}
}

func TestCatalogRejectsDuplicatesAndInvalidModes(t *testing.T) {
	if _, err := New(Definition{ID: "dup", Mode: ModeSubagent}, Definition{ID: "DUP", Mode: ModeSubagent}); err == nil {
		t.Fatal("expected duplicate id error")
	}
	if _, err := New(Definition{ID: "bad", Mode: Mode("weird")}); err == nil {
		t.Fatal("expected invalid mode error")
	}
	if _, err := New(Definition{ID: "bad id", Mode: ModeSubagent}); err == nil {
		t.Fatal("expected invalid id error")
	}
	if _, err := New(Definition{ID: "a", Mode: ModeSubagent, Aliases: []string{"x"}}, Definition{ID: "b", Mode: ModeSubagent, Aliases: []string{"x"}}); err == nil {
		t.Fatal("expected alias conflict error")
	}
}
