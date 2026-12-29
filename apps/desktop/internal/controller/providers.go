//go:build desktop_wails

package controller

import (
	"context"
	"slices"
	"strings"
	"time"

	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

type acpProviderInfo struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Protocol     string `json:"protocol"`
	BaseURL      string `json:"baseURL"`
	RequiresKey  bool   `json:"requiresKey"`
	IsConfigured bool   `json:"isConfigured"`
	IsActive     bool   `json:"isActive"`
	IsFree       bool   `json:"isFree"`
	HasKey       bool   `json:"hasKey"`
	DefaultModel string `json:"defaultModel,omitempty"`
}

type acpProvidersListResult struct {
	ActiveProvider string            `json:"activeProvider"`
	ActiveModel    string            `json:"activeModel"`
	Providers      []acpProviderInfo `json:"providers"`
}

type ProvidersSaveParams struct {
	ProviderName string `json:"providerName"`
	ProviderType string `json:"providerType"`
	PreviousName string `json:"previousName,omitempty"`
	BaseURL      string `json:"baseURL"`
	APIKey       string `json:"apiKey,omitempty"`
	DefaultModel string `json:"defaultModel,omitempty"`
	Activate     bool   `json:"activate"`
}

type acpProvidersSaveResult struct {
	Success        bool   `json:"success"`
	ActiveProvider string `json:"activeProvider,omitempty"`
	ActiveModel    string `json:"activeModel,omitempty"`
}

type acpProvidersModelsParams struct {
	ProviderName string `json:"providerName"`
	ProviderType string `json:"providerType,omitempty"`
	BaseURL      string `json:"baseURL,omitempty"`
	APIKey       string `json:"apiKey,omitempty"`
}

type acpProvidersModelsResult struct {
	ProviderName string `json:"providerName"`
	Models       []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"models"`
}

// RefreshProvidersAsync queries the ACP provider catalog on a tracked
// background task. UI bindings must use this entry point: the synchronous call
// performs a bounded network round-trip that would otherwise block rendering.
func (c *controller) RefreshProvidersAsync() {
	c.spawn(c.RefreshProviders)
}

func (c *controller) RefreshProviders() {
	c.mu.RLock()
	client := c.client
	c.mu.RUnlock()
	if client == nil {
		return
	}

	callCtx, cancel := context.WithTimeout(c.context(), 5*time.Second)
	defer cancel()

	var result acpProvidersListResult
	if err := client.Call(callCtx, "_protonman/providers/list", map[string]any{}, &result); err != nil {
		c.mu.Lock()
		c.providerError = compactError(err)
		c.revision++
		c.mu.Unlock()
		c.notify()
		return
	}

	c.mu.Lock()
	c.providerError = ""
	providers := make([]desktopstate.ProviderState, 0, len(result.Providers))
	for _, p := range result.Providers {
		providers = append(providers, desktopstate.ProviderState{
			ID:           strings.TrimSpace(p.ID),
			Name:         strings.TrimSpace(p.Name),
			Protocol:     strings.TrimSpace(p.Protocol),
			BaseURL:      strings.TrimSpace(p.BaseURL),
			RequiresKey:  p.RequiresKey,
			IsConfigured: p.IsConfigured,
			IsActive:     p.IsActive,
			IsFree:       p.IsFree,
			HasKey:       p.HasKey,
			DefaultModel: strings.TrimSpace(p.DefaultModel),
		})
	}
	c.activeProvider = strings.TrimSpace(result.ActiveProvider)
	c.activeModel = strings.TrimSpace(result.ActiveModel)
	desktopstate.Apply(&c.state, desktopstate.Event{
		Kind:      desktopstate.EventProvidersUpdated,
		Providers: providers,
	})
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func (c *controller) SaveProvider(params ProvidersSaveParams, onDone func(err error)) {
	c.mu.Lock()
	client := c.client
	if client == nil {
		c.mu.Unlock()
		if onDone != nil {
			onDone(context.Canceled)
		}
		return
	}
	c.providerUpdating = true
	c.providerError = ""
	c.revision++
	c.mu.Unlock()
	c.notify()

	c.spawn(func() {
		defer func() {
			c.mu.Lock()
			c.providerUpdating = false
			c.revision++
			c.mu.Unlock()
			c.notify()
		}()

		callCtx, cancel := context.WithTimeout(c.context(), 10*time.Second)
		defer cancel()

		var result acpProvidersSaveResult
		err := client.Call(callCtx, "_protonman/providers/save", params, &result)
		if err != nil {
			c.mu.Lock()
			c.providerError = compactError(err)
			c.revision++
			c.mu.Unlock()
			c.notify()
			if onDone != nil {
				onDone(err)
			}
			return
		}

		c.RefreshProviders()

		if params.Activate && strings.TrimSpace(params.DefaultModel) != "" {
			c.SetRuntimeModel(params.ProviderName, params.DefaultModel)
		}

		if onDone != nil {
			onDone(nil)
		}
	})
}

func (c *controller) DeleteProvider(providerName string, onDone func(err error)) {
	c.mu.Lock()
	client := c.client
	if client == nil {
		c.mu.Unlock()
		if onDone != nil {
			onDone(context.Canceled)
		}
		return
	}
	c.providerUpdating = true
	c.providerError = ""
	c.revision++
	c.mu.Unlock()
	c.notify()

	c.spawn(func() {
		defer func() {
			c.mu.Lock()
			c.providerUpdating = false
			c.revision++
			c.mu.Unlock()
			c.notify()
		}()

		callCtx, cancel := context.WithTimeout(c.context(), 5*time.Second)
		defer cancel()

		var result struct {
			Success bool `json:"success"`
		}
		err := client.Call(callCtx, "_protonman/providers/delete", map[string]any{
			"providerName": providerName,
		}, &result)
		if err != nil {
			c.mu.Lock()
			c.providerError = compactError(err)
			c.revision++
			c.mu.Unlock()
			c.notify()
			if onDone != nil {
				onDone(err)
			}
			return
		}

		c.mu.Lock()
		delete(c.providerModelsCache, strings.ToLower(providerName))
		c.revision++
		c.mu.Unlock()

		c.RefreshProviders()
		if onDone != nil {
			onDone(nil)
		}
	})
}

func (c *controller) FetchProviderModels(providerID, baseURL, apiKey, providerType string, onDone func(models []string, err error)) {
	providerID = strings.TrimSpace(providerID)
	if providerID == "" {
		return
	}
	c.mu.Lock()
	client := c.client
	if client == nil {
		c.mu.Unlock()
		if onDone != nil {
			onDone(nil, context.Canceled)
		}
		return
	}
	if c.providerModelsLoading == nil {
		c.providerModelsLoading = make(map[string]bool)
	}
	loadingKey := strings.ToLower(providerID)
	c.providerModelsLoading[loadingKey] = true
	c.revision++
	c.mu.Unlock()
	c.notify()

	c.spawn(func() {
		defer func() {
			c.mu.Lock()
			delete(c.providerModelsLoading, strings.ToLower(providerID))
			c.revision++
			c.mu.Unlock()
			c.notify()
		}()

		callCtx, cancel := context.WithTimeout(c.context(), 8*time.Second)
		defer cancel()

		var result acpProvidersModelsResult
		err := client.Call(callCtx, "_protonman/providers/models", acpProvidersModelsParams{
			ProviderName: providerID,
			ProviderType: providerType,
			BaseURL:      baseURL,
			APIKey:       apiKey,
		}, &result)

		if err != nil {
			c.mu.Lock()
			c.providerError = compactError(err)
			c.revision++
			c.mu.Unlock()
			c.notify()
			if onDone != nil {
				onDone(nil, err)
			}
			return
		}

		models := make([]string, 0, len(result.Models))
		for _, m := range result.Models {
			id := strings.TrimSpace(m.ID)
			if id != "" {
				models = append(models, id)
			}
		}

		c.mu.Lock()
		if c.providerModelsCache == nil {
			c.providerModelsCache = make(map[string][]string)
		}
		c.providerModelsCache[strings.ToLower(providerID)] = slices.Clone(models)
		c.revision++
		c.mu.Unlock()
		c.notify()

		if onDone != nil {
			onDone(models, nil)
		}
	})
}

func cloneProviderModels(src map[string][]string) map[string][]string {
	if src == nil {
		return nil
	}
	out := make(map[string][]string, len(src))
	for k, v := range src {
		out[k] = slices.Clone(v)
	}
	return out
}

func cloneBoolMap(src map[string]bool) map[string]bool {
	if src == nil {
		return nil
	}
	out := make(map[string]bool, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}
