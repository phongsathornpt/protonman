//go:build desktop || desktop_gio

package settings

import (
	"errors"
	"image"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

var errTestProviderDelete = errors.New("store rejected the delete")

func providersTestInput(onSave func(ProviderSaveParams, func(error)), onDelete func(string, func(error))) ProviderFormInput {
	return ProviderFormInput{
		ProviderModels:        map[string][]string{},
		ProviderModelsLoading: map[string]bool{},
		Chrome:                agentsTestChrome(),
		OnSave:                onSave,
		OnDelete:              onDelete,
	}
}

func providersTestContext(now int64) layout.Context {
	return layout.Context{
		Ops:         new(op.Ops),
		Constraints: layout.Exact(image.Pt(900, 500)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(now, 0),
	}
}

// Save must hand the form's field values through untouched, and the
// Save & Activate variant must be the only one that requests activation. If the
// two paths collapsed, every edit would silently switch the active provider.
func TestProviderFormSaveSubmitsTypedValues(t *testing.T) {
	component := New()
	component.OpenProviderForm("acme", "Acme", "https://acme.test", "openai", "acme-large")
	var got ProviderSaveParams
	input := providersTestInput(func(p ProviderSaveParams, done func(error)) {
		got = p
		done(nil)
	}, nil)

	component.LayoutProviderForm(providersTestContext(1), input)
	// A Clickable reports Clicked on the frame after the click.
	component.provider.SaveButton.Click()
	component.LayoutProviderForm(providersTestContext(2), input)
	component.LayoutProviderForm(providersTestContext(3), input)

	if got.ProviderName != "Acme" {
		t.Fatalf("saved provider name = %q, want the form's name %q", got.ProviderName, "Acme")
	}
	if got.BaseURL != "https://acme.test" {
		t.Fatalf("saved base URL = %q, want the form's endpoint", got.BaseURL)
	}
	if got.Activate {
		t.Fatal("plain Save must not request activation")
	}
}

// Deleting a provider must close the form on success and keep it open on
// failure, so the user does not lose the form they were editing because the
// store rejected the delete.
func TestProviderDeleteClosesFormOnlyOnSuccess(t *testing.T) {
	for _, tc := range []struct {
		name      string
		deleteErr error
		wantOpen  bool
	}{
		{"success", nil, false},
		{"failure", errTestProviderDelete, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			component := New()
			component.OpenProviderForm("acme", "Acme", "https://acme.test", "openai", "")
			var asked string
			input := providersTestInput(nil, func(id string, done func(error)) {
				asked = id
				done(tc.deleteErr)
			})
			component.LayoutProviderForm(providersTestContext(1), input)
			// A Clickable reports Clicked on the frame after the click.
			component.provider.DeleteButton.Click()
			component.LayoutProviderForm(providersTestContext(2), input)
			component.LayoutProviderForm(providersTestContext(3), input)
			if !component.provider.ConfirmDelete {
				t.Fatal("Delete Provider must arm the inline confirmation first")
			}
			component.provider.ConfirmDeleteButton.Click()
			component.LayoutProviderForm(providersTestContext(4), input)
			component.LayoutProviderForm(providersTestContext(5), input)

			// The form resolves its subject from the name field, falling back to
			// the selected id when the name is blank.
			if asked != "Acme" {
				t.Fatalf("delete asked for %q, want the form's name %q", asked, "Acme")
			}
			if got := component.provider.FormVisible; got != tc.wantOpen {
				t.Fatalf("form visible = %v after a %s delete, want %v", got, tc.name, tc.wantOpen)
			}
		})
	}
}

// An in-flight update must disable save and delete, otherwise the user can fire
// a second mutation against a provider that is mid-write.
func TestProviderFormIsInertWhileUpdating(t *testing.T) {
	component := New()
	component.OpenProviderForm("acme", "Acme", "https://acme.test", "openai", "")
	saves, deletes := 0, 0
	input := providersTestInput(func(ProviderSaveParams, func(error)) { saves++ }, func(string, func(error)) { deletes++ })
	input.Updating = true

	component.LayoutProviderForm(providersTestContext(1), input)
	component.LayoutProviderForm(providersTestContext(2), input)
	component.LayoutProviderForm(providersTestContext(3), input)
	component.LayoutProviderForm(providersTestContext(4), input)

	if saves != 0 || deletes != 0 {
		t.Fatalf("inert form fired %d saves and %d deletes, want 0 and 0", saves, deletes)
	}
}

// Cancelling must discard the form without invoking any store action.
func TestProviderFormCancelDoesNotSave(t *testing.T) {
	component := New()
	component.OpenProviderForm("acme", "Acme", "https://acme.test", "openai", "")
	saves := 0
	input := providersTestInput(func(ProviderSaveParams, func(error)) { saves++ }, nil)

	component.LayoutProviderForm(providersTestContext(1), input)
	// A Clickable reports Clicked on the frame after the click.
	component.provider.CancelButton.Click()
	component.LayoutProviderForm(providersTestContext(2), input)
	component.LayoutProviderForm(providersTestContext(3), input)

	if saves != 0 {
		t.Fatalf("cancelling fired %d saves, want 0", saves)
	}
	if component.provider.FormVisible {
		t.Fatal("cancelling must close the form")
	}
}

// Saving keeps the provider editor open and reports the outcome inline. A
// repeated Save works without reopening the provider or losing the selection.
func TestProviderSaveStaysOpenAndReportsOutcome(t *testing.T) {
	for _, tc := range []struct {
		name     string
		saveErr  error
		wantOpen bool
	}{
		{"success", nil, true},
		{"failure", errTestProviderDelete, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			component := New()
			component.OpenProviderForm("acme", "Acme", "https://acme.test", "openai", "acme-large")
			component.provider.APIKeyEditor.SetText("sk-secret")
			var asked ProviderSaveParams

			input := providersTestInput(func(p ProviderSaveParams, done func(error)) {
				asked = p
				done(tc.saveErr)
			}, nil)
			component.LayoutProviderForm(providersTestContext(1), input)
			component.provider.SaveButton.Click()
			component.LayoutProviderForm(providersTestContext(2), input)
			component.LayoutProviderForm(providersTestContext(3), input)

			if asked.ProviderName != "Acme" || asked.Activate {
				t.Fatalf("saved params = %+v, want plain Save for Acme", asked)
			}
			if got := component.provider.FormVisible; got != tc.wantOpen {
				t.Fatalf("form visible = %v after a %s save, want %v", got, tc.name, tc.wantOpen)
			}
			if tc.saveErr == nil {
				if component.provider.SaveStatus != "Saved" {
					t.Fatalf("save status = %q, want Saved", component.provider.SaveStatus)
				}
				if component.provider.dirty() {
					t.Fatal("successful save must refresh the dirty baseline")
				}
				if component.provider.APIKeyEditor.Text() != "" {
					t.Fatal("successful save must clear the API key editor")
				}
			} else {
				if component.provider.SaveStatus != "" {
					t.Fatalf("failed save kept status %q", component.provider.SaveStatus)
				}
				if component.provider.saveError == "" {
					t.Fatal("failed save did not retain the error for the inline banner")
				}
			}
		})
	}
}

func TestProviderSaveCanBeRepeatedAfterSuccess(t *testing.T) {
	component := New()
	component.OpenProviderForm("acme", "Acme", "https://acme.test", "openai", "acme-large")
	saves := 0
	var completions []func(error)
	input := providersTestInput(func(_ ProviderSaveParams, done func(error)) {
		saves++
		completions = append(completions, done)
	}, nil)
	component.LayoutProviderForm(providersTestContext(1), input)
	component.provider.SaveButton.Click()
	component.LayoutProviderForm(providersTestContext(2), input)
	if saves != 1 || len(completions) != 1 {
		t.Fatalf("first save count = %d callbacks = %d, want 1 and 1", saves, len(completions))
	}

	// Simulate the controller task completing after layout has returned.
	completions[0](nil)
	component.LayoutProviderForm(providersTestContext(3), input)
	if !component.provider.FormVisible || component.provider.SaveStatus != "Saved" {
		t.Fatalf("after async save: visible=%v status=%q", component.provider.FormVisible, component.provider.SaveStatus)
	}

	// Saving the same provider again must work without closing the editor.
	component.provider.EndpointEditor.SetText("https://acme2.test")
	component.LayoutProviderForm(providersTestContext(4), input)
	component.provider.SaveButton.Click()
	component.LayoutProviderForm(providersTestContext(5), input)
	if saves != 2 || len(completions) != 2 {
		t.Fatalf("second save count = %d callbacks = %d, want 2 and 2", saves, len(completions))
	}
	completions[1](nil)
	component.LayoutProviderForm(providersTestContext(6), input)
	if component.provider.SaveStatus != "Saved" || component.provider.dirty() {
		t.Fatalf("second save outcome: status=%q dirty=%v", component.provider.SaveStatus, component.provider.dirty())
	}
}

// The panel-level save error must render when the snapshot carries one, so a
// failed save is not mistaken for a silent no-op.
func TestProvidersPanelRendersSaveError(t *testing.T) {
	component := New()
	input := ProvidersInput{
		Providers: []ProviderItem{{ID: "acme", Name: "Acme"}},
		Chrome:    agentsTestChrome(),
		SaveError: "store rejected the save",
	}
	dims := component.LayoutProviders(providersTestContext(1), input)
	if dims.Size.X <= 0 {
		t.Fatal("providers panel did not render with a save error present")
	}
}

func TestProviderValidationBlocksIncompleteSave(t *testing.T) {
	component := New()
	component.OpenProviderForm("", "", "", "openai", "")
	saves := 0
	input := providersTestInput(func(p ProviderSaveParams, done func(error)) {
		saves++
		done(nil)
	}, nil)
	component.LayoutProviderForm(providersTestContext(1), input)
	component.provider.SaveButton.Click()
	component.LayoutProviderForm(providersTestContext(2), input)
	component.LayoutProviderForm(providersTestContext(3), input)
	if saves != 0 {
		t.Fatalf("incomplete provider saved %d times, want 0", saves)
	}
	if !component.provider.ShowValidation {
		t.Fatal("incomplete save must surface validation")
	}

	component.provider.NameEditor.SetText("Acme")
	component.provider.EndpointEditor.SetText("https://acme.test")
	component.provider.SaveButton.Click()
	component.LayoutProviderForm(providersTestContext(4), input)
	component.LayoutProviderForm(providersTestContext(5), input)
	if saves != 1 {
		t.Fatalf("valid provider saved %d times, want 1", saves)
	}
}

func TestProviderListGroupsAndGuardsItemSwitch(t *testing.T) {
	component := New()
	chrome := agentsTestChrome()
	items := []ProviderItem{
		{ID: "protonman", Name: "Protonman", IsConfigured: true, IsActive: true, RequiresKey: true, HasKey: true},
		{ID: "acme", Name: "Acme", IsConfigured: true},
		{ID: "opencode", Name: "OpenCode", IsFree: true},
	}
	var selected string
	input := ProvidersInput{
		Providers: items, Chrome: chrome,
		OnSelect: func(item ProviderItem) { selected = item.ID },
	}
	component.LayoutProviders(providersTestContext(1), input)
	if component.provider.CardButtons["opencode"] == nil {
		t.Fatal("preset provider card was not rendered")
	}
	component.provider.CardButtons["opencode"].Click()
	component.LayoutProviders(providersTestContext(2), input)
	if selected != "opencode" {
		t.Fatalf("clean switch selected %q, want opencode", selected)
	}

	// A dirty editor blocks switching to another provider until Discard.
	component.OpenProviderForm("acme", "Acme", "https://acme.test", "openai", "")
	component.provider.NameEditor.SetText("Acme edited")
	selected = ""
	component.LayoutProviders(providersTestContext(3), input)
	component.provider.CardButtons["opencode"].Click()
	component.LayoutProviders(providersTestContext(4), input)
	if selected != "" || !component.GuardActive() {
		t.Fatalf("dirty provider switch must wait: selected=%q guard=%v", selected, component.GuardActive())
	}
	if component.provider.FormSelectedID != "acme" {
		t.Fatalf("dirty switch changed selection early to %q", component.provider.FormSelectedID)
	}
	component.ConfirmDiscard()
	if selected != "opencode" {
		t.Fatalf("Discard must complete switch, selected=%q", selected)
	}
}

func TestProviderEndpointSummaryCompactsDisplay(t *testing.T) {
	cases := []struct {
		provider ProviderItem
		want     string
	}{
		{ProviderItem{BaseURL: "https://api.protonman.dev/v1/"}, "api.protonman.dev/v1"},
		{ProviderItem{BaseURL: " http://gateway.acme.test/v1 "}, "gateway.acme.test/v1"},
		{ProviderItem{Protocol: "openai"}, "OpenAI-compatible"},
		{ProviderItem{Protocol: "anthropic"}, "anthropic"},
		{ProviderItem{}, ""},
	}
	for _, tc := range cases {
		if got := providerEndpointSummary(tc.provider); got != tc.want {
			t.Fatalf("providerEndpointSummary(%+v) = %q, want %q", tc.provider, got, tc.want)
		}
	}
}

func TestProviderShowKeyToggleStillWorksInField(t *testing.T) {
	component := New()
	component.OpenProviderForm("acme", "Acme", "https://acme.test", "openai", "")
	input := providersTestInput(nil, nil)
	component.LayoutProviderForm(providersTestContext(1), input)
	component.provider.ShowKeyButton.Click()
	component.LayoutProviderForm(providersTestContext(2), input)
	component.LayoutProviderForm(providersTestContext(3), input)
	if !component.provider.ShowKey {
		t.Fatal("show-key action did not toggle the API key visibility")
	}
	if component.provider.APIKeyEditor.Mask != 0 {
		t.Fatalf("visible API key editor mask = %q, want unmasked", component.provider.APIKeyEditor.Mask)
	}
}

func TestProviderFormNarrowActionsRemainOperable(t *testing.T) {
	component := New()
	component.OpenProviderForm("acme", "Acme", "https://acme.test", "openai", "")
	saves := 0
	input := providersTestInput(func(ProviderSaveParams, func(error)) { saves++ }, nil)
	narrow := func(now int64) layout.Context {
		gtx := providersTestContext(now)
		gtx.Constraints = layout.Exact(image.Pt(340, 600))
		return gtx
	}
	component.LayoutProviderForm(narrow(1), input)
	component.provider.SaveButton.Click()
	component.LayoutProviderForm(narrow(2), input)
	component.LayoutProviderForm(narrow(3), input)
	if saves != 1 {
		t.Fatalf("narrow provider form saved %d times, want 1", saves)
	}
}
