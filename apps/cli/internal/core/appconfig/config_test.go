package appconfig

import "testing"

func TestCloneProvenance(t *testing.T) {
	if got := CloneProvenance(nil); got != nil {
		t.Fatalf("CloneProvenance(nil) = %#v, want nil", got)
	}
	in := map[string]ValueSource{FieldModelDefault: SourceUser}
	out := CloneProvenance(in)
	out[FieldModelDefault] = SourceProject
	if in[FieldModelDefault] != SourceUser {
		t.Fatalf("CloneProvenance mutated input map: got %q, want %q", in[FieldModelDefault], SourceUser)
	}
}

func TestDefaultRuntimeConfigIsPopulated(t *testing.T) {
	cfg := DefaultRuntimeConfig()
	if cfg.TurnTimeout < 0 || cfg.RoundTimeout <= 0 || cfg.ToolPermissionTimeout <= 0 || cfg.ToolExecutionTimeout <= 0 || cfg.ModelRequestTimeout <= 0 || cfg.ModelDiscoveryTimeout <= 0 || cfg.WebFetchTimeout <= 0 || cfg.ModelCatalogTTL <= 0 {
		t.Fatalf("DefaultRuntimeConfig() returned invalid timeouts: %+v", cfg)
	}
}
