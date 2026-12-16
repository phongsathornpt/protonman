//go:build desktop || desktop_gio

package shell

import (
	"gioui.org/layout"

	settingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/settings"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
)

var defaultPresetCatalog = []desktopstate.ProviderState{
	{ID: "protonman", Name: "Protonman", Protocol: "openai", RequiresKey: true},
	{ID: "opencode", Name: "OpenCode (Free)", Protocol: "openai", RequiresKey: false, IsFree: true},
	{ID: "opencode-go", Name: "OpenCode Go", Protocol: "openai", RequiresKey: true},
}

func (s *Shell) openProviderForm(id, name, endpoint, protocol, defaultModel string) {
	s.settingsComponent.OpenProviderForm(id, name, endpoint, protocol, defaultModel)
}

func (s *Shell) layoutProvidersPanel(gtx layout.Context, snapshot controller.Snapshot, compact bool) layout.Dimensions {
	// Converted items are immutable for a given snapshot revision (controller
	// contract: mutations bump the revision), so reuse them across frames
	// instead of allocating a fresh slice per Layout while settings is open.
	var items []settingscomponent.ProviderItem
	if s.providerItemsSet && s.providerItemsRevision == snapshot.Revision {
		items = s.cachedProviderItems
	} else {
		providers := snapshot.Providers
		if len(providers) == 0 {
			providers = defaultPresetCatalog
		}
		items = make([]settingscomponent.ProviderItem, 0, len(providers))
		for _, provider := range providers {
			items = append(items, settingscomponent.ProviderItem{
				ID: provider.ID, Name: provider.Name, Protocol: provider.Protocol,
				BaseURL: provider.BaseURL, RequiresKey: provider.RequiresKey,
				HasKey: provider.HasKey, IsActive: provider.IsActive,
				IsFree: provider.IsFree, DefaultModel: provider.DefaultModel,
				IsConfigured: provider.IsConfigured,
			})
		}
		s.cachedProviderItems = items
		s.providerItemsRevision = snapshot.Revision
		s.providerItemsSet = true
	}
	return s.settingsComponent.LayoutProviders(gtx, settingscomponent.ProvidersInput{
		Providers: items, Compact: compact, Updating: snapshot.ProviderUpdating, SaveError: snapshot.ProviderError, Chrome: s.settingsChrome(),
		OnAdd: func() { s.openProviderForm("", "", "https://api.example.com/v1", "openai", "") },
		OnSelect: func(item settingscomponent.ProviderItem) {
			s.openProviderForm(item.ID, item.Name, item.BaseURL, item.Protocol, item.DefaultModel)
		},
		Form: func(gtx layout.Context) layout.Dimensions {
			return s.layoutProviderForm(gtx, snapshot, !snapshot.ProviderUpdating)
		},
	})
}

func (s *Shell) layoutProviderForm(gtx layout.Context, snapshot controller.Snapshot, enabled bool) layout.Dimensions {
	return s.settingsComponent.LayoutProviderForm(gtx, settingscomponent.ProviderFormInput{
		SelectedID:            s.settingsComponent.ProviderWidgets().FormSelectedID,
		ProviderModels:        snapshot.ProviderModels,
		ProviderModelsLoading: snapshot.ProviderModelsLoading,
		Updating:              !enabled,
		SaveError:             snapshot.ProviderError,
		Chrome:                s.settingsChrome(),
		OnSave: func(params settingscomponent.ProviderSaveParams, cb func(error)) {
			if s.bind.SaveProvider != nil {
				s.bind.SaveProvider(controller.ProvidersSaveParams{
					ProviderName: params.ProviderName,
					ProviderType: params.ProviderType,
					PreviousName: params.PreviousName,
					BaseURL:      params.BaseURL,
					APIKey:       params.APIKey,
					DefaultModel: params.DefaultModel,
					Activate:     params.Activate,
				}, cb)
			}
		},
		OnDelete: func(name string, cb func(error)) {
			if s.bind.DeleteProvider != nil {
				s.bind.DeleteProvider(name, cb)
			}
		},
		OnFetchModels: func(id, endpoint, key, proto string, cb func([]string, error)) {
			if s.bind.FetchProviderModels != nil {
				s.bind.FetchProviderModels(id, endpoint, key, proto, cb)
			}
		},
	})
}
