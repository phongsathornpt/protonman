package provider

import (
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
)

func TestKeyPlaceholderFallsBackByRequirement(t *testing.T) {
	optional := model.SupportedProviderPreset{RequiresKey: false}
	if got := KeyPlaceholder(optional); got != "API key (optional)…" {
		t.Fatalf("optional placeholder = %q", got)
	}
	required := model.SupportedProviderPreset{RequiresKey: true}
	if got := KeyPlaceholder(required); got != "API key…" {
		t.Fatalf("required placeholder = %q", got)
	}
}

func TestProtocolPolicy(t *testing.T) {
	if got := ProtocolLabel("", ""); got != "openai-compatible" {
		t.Fatalf("custom protocol label = %q", got)
	}
	if got := ProtocolLabel("openai", "protonman"); got != "openai" {
		t.Fatalf("preset protocol label = %q", got)
	}
}

func TestNormalizePresetID(t *testing.T) {
	cases := map[string]string{
		"1":             model.DefaultProtonmanName,
		"2":             model.DefaultOpenCodeName,
		"3":             model.DefaultOpenCodeGoName,
		" OpenCode-Go ": model.DefaultOpenCodeGoName,
	}
	for input, want := range cases {
		if got := NormalizePresetID(input); got != want {
			t.Fatalf("NormalizePresetID(%q) = %q, want %q", input, got, want)
		}
	}
}
