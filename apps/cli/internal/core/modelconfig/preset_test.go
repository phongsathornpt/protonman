package modelconfig

import "testing"

func TestMatchProviderPresetAndAuth(t *testing.T) {
	if got := MatchProviderPreset(DefaultOpenCodeName, OpenCodeGoEndpoint); got == nil || got.ID != DefaultOpenCodeGoName {
		t.Fatalf("MatchProviderPreset(go) = %#v, want %q", got, DefaultOpenCodeGoName)
	}
	if got := MatchProviderPreset(DefaultOpenCodeName, OpenCodeZenEndpoint); got != nil {
		t.Fatalf("MatchProviderPreset(zen) = %#v, want nil", got)
	}
	if !ProviderHasUsableAuth(DefaultOpenCodeName, DefaultOpenCodeEndpoint, "") {
		t.Fatal("keyless OpenCode Inference endpoint should have usable auth")
	}
	if ProviderHasUsableAuth(DefaultOpenCodeGoName, OpenCodeGoEndpoint, "") {
		t.Fatal("OpenCode Go endpoint must require an API key")
	}
	if !ProviderHasUsableAuth("custom", "http://localhost:8080/v1", "") {
		t.Fatal("local OpenAI-compatible gateway should allow keyless auth")
	}
	if ProviderHasUsableAuth(DefaultProtonmanName, DefaultProtonmanEndpoint, "") {
		t.Fatal("Protonman endpoint must require an API key")
	}
}
