package main

import (
	"context"
	"crypto/subtle"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/acp"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/base/modelcatalogpolicy"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelcatalog"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func acpSessionRuntimeOption(runtimeState *appRuntime) acp.Option {
	lowConcurrency := strings.TrimSpace(runtimeState.state.LowConcurrencyMode)
	if lowConcurrency == "" {
		lowConcurrency = "auto"
	}
	defaults := acp.SessionRuntimeSettings{
		Provider:       runtimeState.config.Model.Provider,
		Model:          runtimeState.config.Model.Default,
		Reasoning:      reasoningSetting(runtimeState.config.Agent.ReasoningEffort),
		LowConcurrency: lowConcurrency,
	}
	return acp.WithSessionRuntimeControls(defaults, func(
		ctx context.Context,
		sessionID string,
		cwd string,
		service *toolcall.Service,
		agents app.Agents,
		settings acp.SessionRuntimeSettings,
	) (app.Conversation, error) {
		runtimeState.configMu.RLock()
		providerName := strings.ToLower(strings.TrimSpace(settings.Provider))
		if providerName == "" {
			providerName = strings.ToLower(strings.TrimSpace(runtimeState.config.Model.Provider))
		}
		if providerName == "" {
			providerName = "protonman"
		}
		provider, ok := runtimeState.config.Providers[providerName]
		agentCfg := runtimeState.config.Agent
		runtimeCfg := runtimeState.config.Runtime
		runtimeState.configMu.RUnlock()
		if !ok {
			if preset := model.LookupPreset(providerName); preset != nil {
				provider = modelconfig.Provider{
					Name:    preset.ID,
					Type:    string(preset.Protocol),
					BaseURL: preset.BaseURL,
				}
				ok = true
			}
		}
		if !ok {
			return nil, fmt.Errorf("provider %q is not configured", settings.Provider)
		}
		modelID := strings.TrimSpace(settings.Model)
		if modelID == "" {
			return nil, fmt.Errorf("model is required")
		}
		effort, err := domain.ParseReasoningEffort(settings.Reasoning)
		if err != nil {
			return nil, err
		}
		low, err := model.ParseLowConcurrencySetting(settings.LowConcurrency)
		if err != nil {
			return nil, err
		}

		goal := ""
		if runtimeState.stateStore != nil {
			state, found, loadErr := runtimeState.stateStore.Load(ctx, sessionID)
			if loadErr != nil {
				return nil, fmt.Errorf("load session runtime state: %w", loadErr)
			}
			if found {
				goal = state.ActiveGoal
			}
		}

		ws, wsErr := runtimeState.workspaceForACPSession(sessionID, cwd)
		if wsErr != nil {
			return nil, wsErr
		}
		return app.BuildConversation(service, runtimeState.skills, agents, app.ConversationSpec{
			ProviderName:    providerName,
			ProviderType:    provider.Type,
			BaseURL:         provider.BaseURL,
			APIKey:          provider.APIKey,
			ModelID:         modelID,
			SessionID:       sessionID,
			Workspace:       cwd,
			WorkspacePolicy: ws,
			ActiveGoal:      goal,
			AgentProfile:    agentCfg.Profile,
			ReasoningEffort: effort,
			MaxToolCalls:    agentCfg.MaxToolCalls,
			RequestTimeout:  runtimeCfg.ModelRequestTimeout,
			TurnTimeout:     runtimeCfg.TurnTimeout,
			RoundTimeout:    runtimeCfg.RoundTimeout,
			ModelFactory:    runtimeState.application.ModelFactory,
			LowConcurrency:  low,
		})
	})
}

type modelCacheKey struct {
	providerType string
	baseURL      string
	apiKey       string
}

func newModelCacheKey(provider modelconfig.Provider) modelCacheKey {
	return modelCacheKey{
		providerType: strings.TrimSpace(provider.Type),
		baseURL:      strings.TrimSpace(provider.BaseURL),
		apiKey:       strings.TrimSpace(provider.APIKey),
	}
}

func (k modelCacheKey) equal(other modelCacheKey) bool {
	return k.providerType == other.providerType &&
		k.baseURL == other.baseURL &&
		subtle.ConstantTimeCompare([]byte(k.apiKey), []byte(other.apiKey)) == 1
}

func acpSessionModelOptionsProvider(runtimeState *appRuntime) acp.SessionModelOptionsProvider {
	var mu sync.Mutex
	type cachedModels struct {
		key       modelCacheKey
		options   []acp.SessionConfigSelectOption
		fetchedAt time.Time
	}
	cache := make(map[string]cachedModels)
	const cacheTTL = 5 * time.Minute

	return func(ctx context.Context, settings acp.SessionRuntimeSettings) ([]acp.SessionConfigSelectOption, error) {
		runtimeState.configMu.RLock()
		providerName := strings.ToLower(strings.TrimSpace(settings.Provider))
		if providerName == "" {
			providerName = strings.ToLower(strings.TrimSpace(runtimeState.config.Model.Provider))
		}
		if providerName == "" {
			providerName = "protonman"
		}
		provider, hasProvider := runtimeState.config.Providers[providerName]
		runtimeState.configMu.RUnlock()

		var cacheKey modelCacheKey
		if hasProvider {
			cacheKey = newModelCacheKey(provider)
			mu.Lock()
			if entry, ok := cache[providerName]; ok && entry.key.equal(cacheKey) && time.Since(entry.fetchedAt) < cacheTTL {
				cached := append([]acp.SessionConfigSelectOption(nil), entry.options...)
				mu.Unlock()
				return prependCurrentModelOption(cached, strings.TrimSpace(settings.Model)), nil
			}
			mu.Unlock()
		} else {
			mu.Lock()
			delete(cache, providerName)
			mu.Unlock()
		}

		var remoteModels []modelcatalog.RemoteModel
		var discoverErr error

		if hasProvider && runtimeState.application.Models != (app.Models{}) {
			discCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			remoteModels, discoverErr = runtimeState.application.Models.Discover(discCtx, app.ModelDiscoveryRequest{
				ProviderName: providerName,
				ProviderType: provider.Type,
				BaseURL:      provider.BaseURL,
				APIKey:       provider.APIKey,
				Timeout:      3 * time.Second,
			})
			cancel()
		}

		options := make([]acp.SessionConfigSelectOption, 0, len(remoteModels)+5)
		seen := make(map[string]bool)
		for _, m := range remoteModels {
			id := strings.TrimSpace(m.ID)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			name := strings.TrimSpace(m.Name)
			if name == "" {
				name = id
			}
			options = append(options, acp.SessionConfigSelectOption{
				Value: id,
				Name:  name,
			})
		}

		if hasProvider && discoverErr == nil && len(options) > 0 {
			mu.Lock()
			cache[providerName] = cachedModels{
				key:       cacheKey,
				options:   append([]acp.SessionConfigSelectOption(nil), options...),
				fetchedAt: time.Now(),
			}
			mu.Unlock()
		}

		if len(options) == 0 {
			fallback := providerFallbackModels(providerName)
			for _, item := range fallback {
				if !seen[item.Value] {
					seen[item.Value] = true
					options = append(options, item)
				}
			}
		}

		options = prependCurrentModelOption(options, strings.TrimSpace(settings.Model))
		if len(options) > 0 {
			return options, nil
		}
		return options, discoverErr
	}
}

func prependCurrentModelOption(options []acp.SessionConfigSelectOption, currentModel string) []acp.SessionConfigSelectOption {
	if currentModel == "" {
		return options
	}
	for _, item := range options {
		if item.Value == currentModel {
			return options
		}
	}
	return append([]acp.SessionConfigSelectOption{{Value: currentModel, Name: currentModel}}, options...)
}

func providerFallbackModels(provider string) []acp.SessionConfigSelectOption {
	presets := modelcatalogpolicy.LabeledModels(provider)
	options := make([]acp.SessionConfigSelectOption, 0, len(presets))
	for _, preset := range presets {
		options = append(options, acp.SessionConfigSelectOption{Value: preset.Model, Name: preset.Name})
	}
	return options
}

func acpProvidersControl(runtimeState *appRuntime) acp.ProvidersControl {
	return acp.ProvidersControl{
		List: func(ctx context.Context) (acp.ProtonmanProvidersListResult, error) {
			runtimeState.configMu.RLock()
			activeProvider := strings.ToLower(strings.TrimSpace(runtimeState.config.Model.Provider))
			activeModel := strings.TrimSpace(runtimeState.config.Model.Default)
			providersCopy := make(map[string]modelconfig.Provider, len(runtimeState.config.Providers))
			for k, v := range runtimeState.config.Providers {
				providersCopy[k] = v
			}
			runtimeState.configMu.RUnlock()

			configuredMap := make(map[string]bool)
			providers := make([]acp.ProviderInfo, 0, len(model.SupportedPresets)+len(providersCopy))

			// Add supported presets
			for _, preset := range model.SupportedPresets {
				idLower := strings.ToLower(preset.ID)
				configuredMap[idLower] = true
				cfg, isConfigured := providersCopy[idLower]
				baseURL := preset.BaseURL
				hasKey := false
				defaultModel := ""
				if isConfigured {
					if cfg.BaseURL != "" {
						baseURL = cfg.BaseURL
					}
					hasKey = strings.TrimSpace(cfg.APIKey) != ""
				}
				if idLower == activeProvider {
					defaultModel = activeModel
				}
				providers = append(providers, acp.ProviderInfo{
					ID:           preset.ID,
					Name:         preset.Name,
					Protocol:     string(preset.Protocol),
					BaseURL:      baseURL,
					RequiresKey:  preset.RequiresKey,
					IsConfigured: isConfigured,
					IsActive:     idLower == activeProvider,
					IsFree:       !preset.RequiresKey,
					HasKey:       hasKey,
					DefaultModel: defaultModel,
				})
			}

			// Add custom configured providers
			for name, cfg := range providersCopy {
				idLower := strings.ToLower(name)
				if configuredMap[idLower] {
					continue
				}
				configuredMap[idLower] = true
				proto := cfg.Type
				if proto == "" {
					proto = string(model.ProviderProtocolOpenAI)
				}
				defaultModel := ""
				if idLower == activeProvider {
					defaultModel = activeModel
				}
				providers = append(providers, acp.ProviderInfo{
					ID:           name,
					Name:         name,
					Protocol:     proto,
					BaseURL:      cfg.BaseURL,
					RequiresKey:  true,
					IsConfigured: true,
					IsActive:     idLower == activeProvider,
					IsFree:       false,
					HasKey:       strings.TrimSpace(cfg.APIKey) != "",
					DefaultModel: defaultModel,
				})
			}

			return acp.ProtonmanProvidersListResult{
				ActiveProvider: activeProvider,
				ActiveModel:    activeModel,
				Providers:      providers,
			}, nil
		},

		Save: func(ctx context.Context, params acp.ProtonmanProvidersSaveParams) (acp.ProtonmanProvidersSaveResult, error) {
			pName := strings.TrimSpace(params.ProviderName)
			pType := strings.TrimSpace(params.ProviderType)
			if pType == "" {
				if preset := model.LookupPreset(pName); preset != nil {
					pType = string(preset.Protocol)
				} else {
					pType = string(model.ProviderProtocolOpenAI)
				}
			}
			baseURL := model.ResolveProviderBaseURLForProtocol(pName, pType, params.BaseURL)
			saveReq := app.ProviderSaveRequest{
				Provider: modelconfig.Provider{
					Name:    pName,
					Type:    pType,
					BaseURL: baseURL,
					APIKey:  strings.TrimSpace(params.APIKey),
				},
				DefaultModel: strings.TrimSpace(params.DefaultModel),
				PreviousName: strings.TrimSpace(params.PreviousName),
				Activate:     params.Activate,
			}
			if err := runtimeState.application.Providers.Save(saveReq); err != nil {
				return acp.ProtonmanProvidersSaveResult{}, err
			}

			runtimeState.configMu.Lock()
			if runtimeState.config.Providers == nil {
				runtimeState.config.Providers = make(map[string]modelconfig.Provider)
			}
			runtimeState.config.Providers[strings.ToLower(pName)] = saveReq.Provider
			if saveReq.PreviousName != "" && !strings.EqualFold(saveReq.PreviousName, pName) {
				delete(runtimeState.config.Providers, strings.ToLower(saveReq.PreviousName))
			}
			if params.Activate {
				runtimeState.config.Model.Provider = pName
				if params.DefaultModel != "" {
					runtimeState.config.Model.Default = params.DefaultModel
				}
			}
			activeProvider := runtimeState.config.Model.Provider
			activeModel := runtimeState.config.Model.Default
			runtimeState.configMu.Unlock()
			return acp.ProtonmanProvidersSaveResult{
				Success:        true,
				ActiveProvider: activeProvider,
				ActiveModel:    activeModel,
			}, nil
		},

		Delete: func(ctx context.Context, providerName string) error {
			cleanName := strings.TrimSpace(providerName)
			if err := runtimeState.application.Providers.Delete(cleanName); err != nil {
				return err
			}
			runtimeState.configMu.Lock()
			delete(runtimeState.config.Providers, strings.ToLower(cleanName))
			runtimeState.configMu.Unlock()
			return nil
		},

		Models: func(ctx context.Context, params acp.ProtonmanProvidersModelsParams) ([]acp.SessionModelOption, error) {
			pName := strings.TrimSpace(params.ProviderName)
			pType := strings.TrimSpace(params.ProviderType)
			baseURL := strings.TrimSpace(params.BaseURL)
			apiKey := strings.TrimSpace(params.APIKey)

			runtimeState.configMu.RLock()
			cfg, ok := runtimeState.config.Providers[strings.ToLower(pName)]
			runtimeState.configMu.RUnlock()
			if ok {
				if pType == "" {
					pType = cfg.Type
				}
				if baseURL == "" {
					baseURL = cfg.BaseURL
				}
				if apiKey == "" {
					apiKey = cfg.APIKey
				}
			}
			if preset := model.LookupPreset(pName); preset != nil {
				if pType == "" {
					pType = string(preset.Protocol)
				}
				if baseURL == "" {
					baseURL = preset.BaseURL
				}
			}
			baseURL = model.ResolveProviderBaseURLForProtocol(pName, pType, baseURL)

			var remoteModels []modelcatalog.RemoteModel
			var discoverErr error
			if runtimeState.application.Models != (app.Models{}) {
				discCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
				remoteModels, discoverErr = runtimeState.application.Models.Discover(discCtx, app.ModelDiscoveryRequest{
					ProviderName: pName,
					ProviderType: pType,
					BaseURL:      baseURL,
					APIKey:       apiKey,
					Timeout:      4 * time.Second,
				})
				cancel()
			}

			options := make([]acp.SessionModelOption, 0, len(remoteModels)+5)
			seen := make(map[string]bool)
			for _, m := range remoteModels {
				id := strings.TrimSpace(m.ID)
				if id == "" || seen[id] {
					continue
				}
				seen[id] = true
				name := strings.TrimSpace(m.Name)
				if name == "" {
					name = id
				}
				options = append(options, acp.SessionModelOption{
					ID:   id,
					Name: name,
				})
			}

			if len(options) == 0 {
				for _, fb := range providerFallbackModels(pName) {
					if !seen[fb.Value] {
						seen[fb.Value] = true
						options = append(options, acp.SessionModelOption{
							ID:   fb.Value,
							Name: fb.Name,
						})
					}
				}
			}
			if len(options) > 0 {
				return options, nil
			}
			return options, discoverErr
		},
	}
}
