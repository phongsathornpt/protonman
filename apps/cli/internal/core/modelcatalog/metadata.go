package modelcatalog

import (
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/base/modelcatalogpolicy"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelprofile"
)

var openCodeInferenceFreeModels = []RemoteModel{
	{ID: "big-pickle", Name: "Big Pickle", Provider: modelconfig.DefaultOpenCodeName},
	{ID: "mimo-v2.5-free", Name: "MiMo V2.5 Free", Provider: modelconfig.DefaultOpenCodeName},
	{ID: modelconfig.DefaultOpenCodeModel, Name: "Nemotron 3 Super Free", Provider: modelconfig.DefaultOpenCodeName},
}

// OpenCodeInferenceFreeModels returns a copy of the documented keyless chat
// model seed. The Inference API does not expose a public /models contract, so
// discovery must not probe that endpoint and turn a route mismatch into a 404.
func OpenCodeInferenceFreeModels() []RemoteModel {
	models := make([]RemoteModel, len(openCodeInferenceFreeModels))
	copy(models, openCodeInferenceFreeModels)
	return models
}

// IsFreeModel reports whether a given model ID represents a free-tier model.
func IsFreeModel(id string) bool {
	return modelcatalogpolicy.IsFreeModel(id)
}

// ResolvePrimaryModelDefaults applies built-in provider/model defaults.
func ResolvePrimaryModelDefaults(selection modelconfig.Selection, providers map[string]modelconfig.Provider) (modelconfig.Selection, map[string]modelconfig.Provider) {
	if providers == nil {
		providers = make(map[string]modelconfig.Provider)
	}
	providerName := strings.ToLower(strings.TrimSpace(selection.Provider))
	if providerName == "" {
		providerName = modelconfig.DefaultOpenCodeName
	}
	if providerName == modelconfig.DefaultOpenCodeName {
		if _, ok := providers[providerName]; !ok {
			providers[providerName] = modelconfig.Provider{
				Name: modelconfig.DefaultOpenCodeName, Type: string(modelconfig.ProviderProtocolOpenAI), BaseURL: modelconfig.DefaultOpenCodeEndpoint,
			}
		}
		if migrateLegacyAnonymousOpenCodeProvider(providers) {
			if !isOpenCodeInferenceModel(selection.Default) {
				selection.Default = ""
			}
		}
		if strings.TrimSpace(selection.Default) == "" {
			selection.Default = modelconfig.DefaultOpenCodeModel
		}
	}
	selection.Provider = providerName
	return selection, providers
}

func migrateLegacyAnonymousOpenCodeProvider(providers map[string]modelconfig.Provider) bool {
	provider, ok := providers[modelconfig.DefaultOpenCodeName]
	if !ok || strings.TrimSpace(provider.APIKey) != "" || !modelconfig.IsOpenCodeZenEndpoint(provider.BaseURL) {
		return false
	}
	provider.Name = modelconfig.DefaultOpenCodeName
	provider.Type = string(modelconfig.ProviderProtocolOpenAI)
	provider.BaseURL = modelconfig.DefaultOpenCodeEndpoint
	providers[modelconfig.DefaultOpenCodeName] = provider
	return true
}

func isOpenCodeInferenceModel(modelID string) bool {
	modelID = strings.ToLower(strings.TrimSpace(modelID))
	for _, candidate := range OpenCodeInferenceFreeModels() {
		if strings.EqualFold(candidate.ID, modelID) {
			return true
		}
	}
	return false
}

// ResolvedRemoteMetadata combines catalog metadata with the resolved model profile.
type ResolvedRemoteMetadata struct {
	ID       string
	Name     string
	Provider string
	Features []string
	Profile  modelprofile.Resolved
}

// ResolveRemoteMetadata resolves capabilities and feature labels for a discovered model.
func ResolveRemoteMetadata(providerName string, remote RemoteModel) ResolvedRemoteMetadata {
	profile := ResolveModelProfile(providerName, remote.ID, &remote)
	provider := remote.Provider
	if provider == "" {
		provider = providerName
	}
	return ResolvedRemoteMetadata{
		ID:       remote.ID,
		Name:     remote.Name,
		Provider: provider,
		Features: resolvedFeatureLabels(remote.Features, profile),
		Profile:  profile,
	}
}

// ResolveModelProfile resolves the built-in profile merged with optional catalog metadata.
func ResolveModelProfile(providerName, modelID string, remote *RemoteModel) modelprofile.Resolved {
	metadata := modelprofile.CatalogMetadata{}
	if remote != nil {
		metadata = remote.ProfileMetadata()
		if remote.ID != "" {
			modelID = remote.ID
		}
	}
	return modelprofile.ResolveBuiltin(providerName, modelID, metadata)
}

func resolvedFeatureLabels(raw []string, profile modelprofile.Resolved) []string {
	features := make([]string, 0, len(raw)+3)
	seen := make(map[string]struct{}, len(raw)+3)
	for _, feature := range raw {
		key := strings.ToLower(strings.TrimSpace(feature))
		if key == "" || key == "tools" || key == "vision" || key == "reasoning" || key == "thinking" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		features = append(features, strings.TrimSpace(feature))
	}
	appendCapability := func(label string, support modelprofile.Support) {
		if support != modelprofile.SupportYes {
			return
		}
		if _, ok := seen[label]; ok {
			return
		}
		seen[label] = struct{}{}
		features = append(features, label)
	}
	appendCapability("tools", profile.Capabilities.Tools)
	appendCapability("vision", profile.Capabilities.Vision)
	appendCapability("reasoning", profile.Capabilities.Reasoning)
	return features
}
