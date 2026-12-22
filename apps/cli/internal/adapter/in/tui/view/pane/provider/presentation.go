package provider

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
)

type ProviderEditorState uint8

const (
	ProviderEditorInput ProviderEditorState = iota
	ProviderEditorFetching
	ProviderEditorConfirmOverwrite
	ProviderEditorSaving
	ProviderEditorSaveError
	ProviderEditorError
)

type ProviderEditorSnapshot struct {
	Width          int
	Height         int
	State          ProviderEditorState
	Name           string
	Endpoint       string
	Spinner        string
	UserConfigPath string
	ErrorMessage   string
	IsEditing      bool
	ActivateOnSave bool
	ProviderType   string
	ProtocolLabel  string
	RequiresAPIKey bool
	FocusField     int
	NameInput      string
	EndpointInput  string
	APIKeyInput    string
	FieldErrors    [3]string
}

func ProviderEditorRows(snapshot ProviderEditorSnapshot) ([]string, panecommon.Tone) {
	switch snapshot.State {
	case ProviderEditorFetching:
		return []string{
			tuistyle.ActivityStyle.Render("Connecting · " + snapshot.Name),
			fmt.Sprintf("%s %s", snapshot.Spinner, snapshot.Endpoint),
		}, panecommon.ToneAssistant
	case ProviderEditorSaving:
		description := "  Applying the selected model as active"
		if snapshot.IsEditing && !snapshot.ActivateOnSave {
			description = "  Keeping the current active provider and model"
		}
		return []string{
			tuistyle.ActivityStyle.Render("Saving · " + snapshot.Name),
			tuistyle.MutedStyle.Render(strings.TrimSpace(description)),
		}, panecommon.ToneAssistant
	case ProviderEditorSaveError:
		return []string{
			tuistyle.ErrorStyle.Render("Save failed"),
			snapshot.ErrorMessage,
		}, panecommon.ToneError
	case ProviderEditorConfirmOverwrite:
		return []string{
			tuistyle.WarningStyle.Render("Provider exists · " + strings.TrimSpace(snapshot.Name)),
			tuistyle.MutedStyle.Render("Continuing replaces endpoint and API key."),
		}, panecommon.ToneWarning
	case ProviderEditorError:
		return []string{
			tuistyle.ErrorStyle.Render("Connection failed"),
			snapshot.ErrorMessage,
		}, panecommon.ToneError
	default:
		return providerInputRows(snapshot), panecommon.ToneAssistant
	}
}

func providerInputRows(snapshot ProviderEditorSnapshot) []string {
	compact := panecommon.ModeForSize(snapshot.Width, snapshot.Height) != panecommon.LayoutNormal
	rows := []string{tuistyle.SettingsHeaderStyle.Render(providerInputTitle(snapshot, compact))}
	if !compact {
		rows = append(rows, tuistyle.SettingsSubtitleStyle.Render(
			"Protocol: "+snapshot.ProtocolLabel+" · Step 1 of 2 · Connection",
		))
	}
	rows = append(rows, providerInputFields(snapshot, compact)...)
	if !compact {
		rows = append(rows, "", tuistyle.MutedStyle.Render("API keys stay in ~/.protonman/config.json; never in project config."))
	}
	return rows
}

func providerInputTitle(snapshot ProviderEditorSnapshot, compact bool) string {
	if snapshot.IsEditing {
		return fmt.Sprintf("Edit provider · %s", snapshot.Name)
	}
	_ = compact
	return "Add provider"
}

func providerInputFields(snapshot ProviderEditorSnapshot, compact bool) []string {
	if compact {
		return []string{
			providerInlineField("N:", snapshot.NameInput, snapshot.FieldErrors[0], snapshot.FocusField == 0),
			providerInlineField("URL:", snapshot.EndpointInput, snapshot.FieldErrors[1], snapshot.FocusField == 1),
			providerInlineField("K:", snapshot.APIKeyInput, snapshot.FieldErrors[2], snapshot.FocusField == 2),
		}
	}
	keyLabel := "API key"
	if !snapshot.RequiresAPIKey {
		keyLabel = "API key (optional)"
	}
	return []string{
		"",
		providerInlineRow("Provider name", snapshot.NameInput, snapshot.FieldErrors[0], snapshot.FocusField == 0),
		providerInlineRow("Endpoint (base URL)", snapshot.EndpointInput, snapshot.FieldErrors[1], snapshot.FocusField == 1),
		providerInlineRow(keyLabel, snapshot.APIKeyInput, snapshot.FieldErrors[2], snapshot.FocusField == 2),
	}
}

func providerInlineRow(label, input, fieldError string, focused bool) string {
	const labelColWidth = 22
	pad := ""
	if len(label) < labelColWidth {
		pad = strings.Repeat(" ", labelColWidth-len(label))
	}
	marker := "  "
	if focused {
		marker = tuistyle.SelectionStyle.Render("> ")
	}
	row := marker + providerFieldStyle(focused).Render(label) + pad + " " + input
	if fieldError != "" {
		row += " " + tuistyle.ErrorStyle.Render("("+fieldError+")")
	}
	return row
}

func providerFieldStyle(focused bool) lipgloss.Style {
	if focused {
		return tuistyle.SettingsLabelFocusStyle
	}
	return tuistyle.SettingsLabelStyle
}

func providerInlineField(label, input, fieldError string, focused bool) string {
	labelText := label
	if focused {
		labelText = providerFieldStyle(true).Render(labelText)
	} else {
		labelText = providerFieldStyle(false).Render(labelText)
	}
	row := labelText + " " + input
	if fieldError != "" {
		row += " " + tuistyle.ErrorStyle.Render("("+fieldError+")")
	}
	return row
}

func providerFieldLabel(label, fieldError string, focused bool) string {
	styled := providerFieldStyle(focused).Render(label)
	if fieldError == "" {
		return styled
	}
	return styled + " " + tuistyle.ErrorStyle.Render("("+fieldError+")")
}
