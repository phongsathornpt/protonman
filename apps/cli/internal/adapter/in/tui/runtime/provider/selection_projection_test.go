package provider

import "testing"

func TestSelectionProjection(t *testing.T) {
	entry := SelectionEntry{
		Kind: SelectionConfigured, Name: "alpha", DisplayName: "Alpha",
		BaseURL: "https://alpha.example", IsConfigured: true, IsActive: true, IsFree: true,
	}
	if got := FilterValue(entry); got != "alpha Alpha https://alpha.example " {
		t.Fatalf("filter value = %q", got)
	}
	if got := Title(entry); got != "✓ Alpha · active · free" {
		t.Fatalf("title = %q", got)
	}
	if got := Description(entry); got != "https://alpha.example" {
		t.Fatalf("description = %q", got)
	}
	if got := Marker(entry); got != "(current)" {
		t.Fatalf("marker = %q", got)
	}
}

func TestSelectionProjectionNeedsKey(t *testing.T) {
	configured := SelectionEntry{
		Kind: SelectionConfigured, Name: "openai", DisplayName: "OpenAI Official",
		BaseURL: "https://api.openai.com/v1", IsConfigured: true, NeedsKey: true,
	}
	if got := Title(configured); got != "OpenAI Official · saved · needs key" {
		t.Fatalf("title = %q", got)
	}
	if got := Marker(configured); got != "needs key" {
		t.Fatalf("marker = %q", got)
	}
	if got := RowLabel(configured); got != "OpenAI Official  needs key" {
		t.Fatalf("row = %q", got)
	}
	preset := SelectionEntry{
		Kind: SelectionPreset, Name: "openai", DisplayName: "OpenAI Official",
		BaseURL: "https://api.openai.com/v1", NeedsKey: true,
	}
	if got := Marker(preset); got != "needs key" {
		t.Fatalf("preset marker = %q", got)
	}
	free := SelectionEntry{
		Kind: SelectionConfigured, Name: "opencode", DisplayName: "OpenCode (Free)",
		IsConfigured: true, IsFree: true,
	}
	if got := RowLabel(free); got != "OpenCode (Free)  FREE" {
		t.Fatalf("free row = %q", got)
	}
}
