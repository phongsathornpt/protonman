package model

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelprofile"
	domain "github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

// catalogEntry preserves discovery metadata that is only needed while
// filtering a provider catalog (for example the OpenCode `type` and `api`
// maps) alongside the provider-neutral model record.
type catalogEntry struct {
	Model RemoteModel
}

func modelsFromEntries(entries []catalogEntry) []RemoteModel {
	models := make([]RemoteModel, 0, len(entries))
	for _, entry := range entries {
		models = append(models, entry.Model)
	}
	return models
}

func decodeCompatibleModels(body []byte) ([]RemoteModel, error) {
	entries, err := decodeCatalogEntries(body)
	if err != nil {
		return nil, err
	}
	return modelsFromEntries(entries), nil
}

func decodeCatalogEntries(body []byte) ([]catalogEntry, error) {
	// Attempt parsing OpenAI format: {"data": [{"id": "model-id"}]}.
	// OpenCode's catalog extends this shape with limit/modalities/type/api
	// and capability objects such as {"tools":{"supported":true}}.
	var openAIResp struct {
		Data []struct {
			ID              string   `json:"id"`
			Object          string   `json:"object"`
			Name            string   `json:"name"`
			CanonicalID     string   `json:"canonical_id"`
			OwnedBy         string   `json:"owned_by"`
			ContextWindow   int      `json:"context_window"`
			ContextWindow2  int      `json:"contextWindow"`
			MaxInputTokens  int      `json:"max_input_tokens"`
			MaxOutputTokens int      `json:"max_output_tokens"`
			Provider        string   `json:"provider"`
			Features        []string `json:"features"`
			Limit           struct {
				Context int `json:"context"`
				Input   int `json:"input"`
				Output  int `json:"output"`
			} `json:"limit"`
			Modalities struct {
				Input []string `json:"input"`
			} `json:"modalities"`
			Capabilities struct {
				Tools              json.RawMessage `json:"tools"`
				Vision             json.RawMessage `json:"vision"`
				Reasoning          json.RawMessage `json:"reasoning"`
				ToolChoiceRequired json.RawMessage `json:"tool_choice_required"`
			} `json:"capabilities"`
			Reasoning         json.RawMessage                `json:"reasoning"`
			ToolSchemaDialect modelprofile.ToolSchemaDialect `json:"tool_schema"`
			ThinkingMode      modelprofile.ThinkingMode      `json:"thinking_mode"`
			VisionPolicy      *modelprofile.VisionPolicy     `json:"vision_policy"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &openAIResp); err == nil && len(openAIResp.Data) > 0 {
		entries := make([]catalogEntry, 0, len(openAIResp.Data))
		for _, item := range openAIResp.Data {
			name := item.Name
			if name == "" {
				name = item.ID
			}
			reasoning := decodeFlexibleReasoning(item.Reasoning)
			if reasoning == nil {
				reasoning = decodeFlexibleReasoning(item.Capabilities.Reasoning)
			}
			toolSupport := decodeFlexibleBool(item.Capabilities.Tools)
			visionSupport := decodeFlexibleBool(item.Capabilities.Vision)
			if visionSupport == nil {
				visionSupport = modalityVisionSupport(item.Modalities.Input)
			}
			if toolSupport == nil && hasModelFeature(item.Features, "tools") {
				toolSupport = boolPointer(true)
			}
			if visionSupport == nil && hasModelFeature(item.Features, "vision") {
				visionSupport = boolPointer(true)
			}
			provider := strings.TrimSpace(item.Provider)
			if provider == "" {
				provider = canonicalProvider(item.CanonicalID)
			}
			entries = append(entries, catalogEntry{
				Model: RemoteModel{
					ID:                 item.ID,
					Name:               name,
					ContextWindow:      firstPositiveInt(item.ContextWindow, item.ContextWindow2, item.Limit.Context),
					MaxInputTokens:     firstPositiveInt(item.MaxInputTokens, item.Limit.Input),
					MaxOutputTokens:    firstPositiveInt(item.MaxOutputTokens, item.Limit.Output),
					Provider:           provider,
					Features:           item.Features,
					ToolSupport:        toolSupport,
					VisionSupport:      visionSupport,
					ToolChoiceRequired: decodeFlexibleBool(item.Capabilities.ToolChoiceRequired),
					Reasoning:          modelprofile.NormalizeCatalogReasoning(reasoning),
					ToolSchemaDialect:  item.ToolSchemaDialect,
					ThinkingMode:       item.ThinkingMode,
					VisionPolicy:       item.VisionPolicy,
				},
			})
		}
		return entries, nil
	}

	// Attempt parsing protonman format: {"models": [{"slug": "...", "name": "...", "contextWindow": 1000000}]}
	var protonmanResp struct {
		Models []struct {
			ID                         string   `json:"id"`
			Slug                       string   `json:"slug"`
			Name                       string   `json:"name"`
			ContextWindow              int      `json:"contextWindow"`
			MaxInputTokens             int      `json:"maxInputTokens"`
			MaxOutputTokens            int      `json:"maxOutputTokens"`
			Features                   []string `json:"features"`
			SupportsTools              *bool    `json:"supportsTools"`
			SupportsVision             *bool    `json:"supportsVision"`
			SupportsToolChoiceRequired *bool    `json:"supportsToolChoiceRequired"`
			Capabilities               struct {
				Tools              json.RawMessage `json:"tools"`
				Vision             json.RawMessage `json:"vision"`
				Reasoning          json.RawMessage `json:"reasoning"`
				ToolChoiceRequired json.RawMessage `json:"tool_choice_required"`
			} `json:"capabilities"`
			Reasoning         *modelprofile.CatalogReasoning `json:"reasoning"`
			ToolSchemaDialect modelprofile.ToolSchemaDialect `json:"toolSchema"`
			ThinkingMode      modelprofile.ThinkingMode      `json:"thinkingMode"`
			VisionPolicy      *modelprofile.VisionPolicy     `json:"visionPolicy"`
			Provider          struct {
				Name string `json:"name"`
			} `json:"provider"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &protonmanResp); err == nil && len(protonmanResp.Models) > 0 {
		entries := make([]catalogEntry, 0, len(protonmanResp.Models))
		for _, item := range protonmanResp.Models {
			id := item.Slug
			if id == "" {
				id = item.ID
			}
			toolSupport := firstKnownBool(decodeFlexibleBool(item.Capabilities.Tools), item.SupportsTools)
			visionSupport := firstKnownBool(decodeFlexibleBool(item.Capabilities.Vision), item.SupportsVision)
			requiredToolChoice := firstKnownBool(decodeFlexibleBool(item.Capabilities.ToolChoiceRequired), item.SupportsToolChoiceRequired)
			if toolSupport == nil && hasModelFeature(item.Features, "tools") {
				toolSupport = boolPointer(true)
			}
			if visionSupport == nil && hasModelFeature(item.Features, "vision") {
				visionSupport = boolPointer(true)
			}
			reasoning := item.Reasoning
			if reasoning == nil {
				reasoning = decodeFlexibleReasoning(item.Capabilities.Reasoning)
			}
			entries = append(entries, catalogEntry{
				Model: RemoteModel{
					ID:                 id,
					Name:               item.Name,
					ContextWindow:      item.ContextWindow,
					MaxInputTokens:     item.MaxInputTokens,
					MaxOutputTokens:    item.MaxOutputTokens,
					Provider:           item.Provider.Name,
					Features:           item.Features,
					ToolSupport:        toolSupport,
					VisionSupport:      visionSupport,
					ToolChoiceRequired: requiredToolChoice,
					Reasoning:          modelprofile.NormalizeCatalogReasoning(reasoning),
					ToolSchemaDialect:  item.ToolSchemaDialect,
					ThinkingMode:       item.ThinkingMode,
					VisionPolicy:       item.VisionPolicy,
				},
			})
		}
		return entries, nil
	}

	return nil, errors.New("unrecognized models response format")
}

// decodeFlexibleBool accepts a JSON boolean, null, or a capability object
// carrying a "supported" boolean (the schema OpenCode uses for tools,
// vision, and reasoning).
func decodeFlexibleBool(raw json.RawMessage) *bool {
	if len(raw) == 0 {
		return nil
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var direct bool
	if err := json.Unmarshal(raw, &direct); err == nil {
		return &direct
	}
	var object struct {
		Supported *bool `json:"supported"`
	}
	if err := json.Unmarshal(raw, &object); err == nil {
		return object.Supported
	}
	return nil
}

// decodeFlexibleReasoning accepts a boolean or an object with supported,
// levels/effort, and default fields.
func decodeFlexibleReasoning(raw json.RawMessage) *modelprofile.CatalogReasoning {
	if len(raw) == 0 {
		return nil
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var direct bool
	if err := json.Unmarshal(raw, &direct); err == nil {
		return &modelprofile.CatalogReasoning{Supported: &direct}
	}
	var object struct {
		Supported *bool    `json:"supported"`
		Levels    []string `json:"levels"`
		Effort    []string `json:"effort"`
		Default   string   `json:"default"`
		Toggle    bool     `json:"toggle"`
	}
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil
	}
	reasoning := &modelprofile.CatalogReasoning{Supported: object.Supported}
	if reasoning.Supported == nil {
		if object.Toggle || len(object.Levels) > 0 || len(object.Effort) > 0 {
			supported := true
			reasoning.Supported = &supported
		}
	}
	for _, level := range append(append([]string{}, object.Levels...), object.Effort...) {
		if effort := domain.ReasoningEffort(strings.ToLower(strings.TrimSpace(level))); effort != "" {
			reasoning.Levels = append(reasoning.Levels, effort)
		}
	}
	if value := strings.ToLower(strings.TrimSpace(object.Default)); value != "" {
		reasoning.Default = domain.ReasoningEffort(value)
	}
	return reasoning
}

func modalityVisionSupport(modalities []string) *bool {
	for _, modality := range modalities {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(modality)), "image/") {
			supported := true
			return &supported
		}
	}
	return nil
}

func canonicalProvider(canonicalID string) string {
	canonicalID = strings.TrimSpace(canonicalID)
	if slash := strings.IndexByte(canonicalID, '/'); slash > 0 {
		return canonicalID[:slash]
	}
	return ""
}

func firstPositiveInt(values ...int) int {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

func boolPointer(value bool) *bool { return &value }

func firstKnownBool(values ...*bool) *bool {
	for _, value := range values {
		if value != nil {
			copy := *value
			return &copy
		}
	}
	return nil
}

func hasModelFeature(features []string, want string) bool {
	for _, feature := range features {
		if strings.EqualFold(strings.TrimSpace(feature), want) {
			return true
		}
	}
	return false
}
