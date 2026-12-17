package provider

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	panecommon "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/pane/common"
	tuistyle "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/style"
)

func TestProviderEditorRowsUseSemanticStateStyles(t *testing.T) {
	tests := []struct {
		name      string
		snapshot  ProviderEditorSnapshot
		wantTone  panecommon.Tone
		wantFirst string
	}{
		{
			name:      "fetching",
			snapshot:  ProviderEditorSnapshot{State: ProviderEditorFetching, Name: "OpenAI"},
			wantTone:  panecommon.ToneAssistant,
			wantFirst: tuistyle.ActivityStyle.Render("Connecting · OpenAI"),
		},
		{
			name:      "saving",
			snapshot:  ProviderEditorSnapshot{State: ProviderEditorSaving, Name: "OpenAI"},
			wantTone:  panecommon.ToneAssistant,
			wantFirst: tuistyle.ActivityStyle.Render("Saving · OpenAI"),
		},
		{
			name:      "input",
			snapshot:  ProviderEditorSnapshot{State: ProviderEditorInput},
			wantTone:  panecommon.ToneAssistant,
			wantFirst: tuistyle.SettingsHeaderStyle.Render("Add provider"),
		},
		{
			name:      "overwrite warning",
			snapshot:  ProviderEditorSnapshot{State: ProviderEditorConfirmOverwrite, Name: "OpenAI"},
			wantTone:  panecommon.ToneWarning,
			wantFirst: tuistyle.WarningStyle.Render("Provider exists · OpenAI"),
		},
		{
			name:      "connection error",
			snapshot:  ProviderEditorSnapshot{State: ProviderEditorError, ErrorMessage: "boom"},
			wantTone:  panecommon.ToneError,
			wantFirst: tuistyle.ErrorStyle.Render("Connection failed"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, tone := ProviderEditorRows(tt.snapshot)
			if tone != tt.wantTone {
				t.Fatalf("tone = %v, want %v", tone, tt.wantTone)
			}
			if len(rows) == 0 || rows[0] != tt.wantFirst {
				t.Fatalf("first row = %q, want %q", rows, tt.wantFirst)
			}
		})
	}
}

func TestProviderEditorNormalLayoutUsesFullLabelsAndSubtitle(t *testing.T) {
	snapshot := ProviderEditorSnapshot{
		State:          ProviderEditorInput,
		Width:          108,
		Height:         34,
		ProtocolLabel:  "openai-compatible",
		RequiresAPIKey: true,
		NameInput:      "› provider name…",
		EndpointInput:  "› https://api.example.com/v1",
		APIKeyInput:    "› API key (optional)…",
	}
	rows, _ := ProviderEditorRows(snapshot)
	joined := testPlainRows(rows)
	for _, want := range []string{
		"Add provider",
		"Protocol: openai-compatible · Step 1 of 2 · Connection",
		"Provider name", "Endpoint (base URL)", "API key",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("normal provider editor missing %q:\n%s", want, joined)
		}
	}
	if rows[0] != tuistyle.SettingsHeaderStyle.Render("Add provider") {
		t.Fatalf("header style = %q, want settings header", rows[0])
	}

	compact := snapshot
	compact.Width, compact.Height = 40, 14
	compactRows, _ := ProviderEditorRows(compact)
	compactJoined := testPlainRows(compactRows)
	if !strings.Contains(compactJoined, "N:") || strings.Contains(compactJoined, "Provider name") {
		t.Fatalf("compact provider editor should use inline labels:\n%s", compactJoined)
	}
}

func testPlainRows(rows []string) string {
	plain := make([]string, len(rows))
	for i, row := range rows {
		plain[i] = ansi.Strip(row)
	}
	return strings.Join(plain, "\n")
}

func TestProviderEditorHighlightsFocusedFieldLabel(t *testing.T) {
	snapshot := ProviderEditorSnapshot{
		State:          ProviderEditorInput,
		Width:          108,
		Height:         34,
		ProtocolLabel:  "openai-compatible",
		RequiresAPIKey: true,
		FocusField:     1,
		NameInput:      "> name",
		EndpointInput:  "> https://api.example.com/v1",
		APIKeyInput:    "> key",
	}
	rows, _ := ProviderEditorRows(snapshot)
	labels := map[string]string{}
	for _, row := range rows {
		if ansi.Strip(row) == "Provider name" || ansi.Strip(row) == "Endpoint (base URL)" {
			labels[ansi.Strip(row)] = row
		}
	}
	if labels["Provider name"] != tuistyle.SettingsLabelStyle.Render("Provider name") {
		t.Fatalf("unfocused label style = %q, want settings label", labels["Provider name"])
	}
	if labels["Endpoint (base URL)"] != tuistyle.SettingsLabelFocusStyle.Render("Endpoint (base URL)") {
		t.Fatalf("focused label style = %q, want focused settings label", labels["Endpoint (base URL)"])
	}
}
