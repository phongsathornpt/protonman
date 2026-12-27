package codexbridge

import (
	"context"
	"strings"

	"github.com/phongsathornpt/protonman/packages/shared/codexapp"
)

const (
	modeAsk           = codexapp.ModeAsk
	modePlan          = codexapp.ModePlan
	modeAlwaysApprove = codexapp.ModeAlwaysApprove
)

type codexReasoningOption struct {
	ReasoningEffort string `json:"reasoningEffort"`
	Description     string `json:"description"`
}

type codexModel struct {
	ID                        string                 `json:"id"`
	Model                     string                 `json:"model"`
	DisplayName               string                 `json:"displayName"`
	Description               string                 `json:"description"`
	Hidden                    bool                   `json:"hidden"`
	IsDefault                 bool                   `json:"isDefault"`
	DefaultReasoningEffort    string                 `json:"defaultReasoningEffort"`
	SupportedReasoningEfforts []codexReasoningOption `json:"supportedReasoningEfforts"`
}

func (m codexModel) valueID() string {
	if id := strings.TrimSpace(m.Model); id != "" {
		return id
	}
	return strings.TrimSpace(m.ID)
}

func (m codexModel) label() string {
	if name := strings.TrimSpace(m.DisplayName); name != "" {
		return name
	}
	return m.valueID()
}

func normalizeMode(raw string) string {
	return codexapp.NormalizeMode(raw)
}

func policyForMode(mode string) (approvalPolicy string, sandboxMode string, sandboxPolicy map[string]any) {
	return codexapp.PolicyForMode(mode)
}

func (a *Adapter) fetchModels(ctx context.Context) ([]codexModel, error) {
	const maxPages = 16
	var all []codexModel
	cursor := ""
	seen := make(map[string]bool)
	for range maxPages {
		req := map[string]any{}
		if cursor != "" {
			req["cursor"] = cursor
		}
		var resp struct {
			Data       []codexModel `json:"data"`
			NextCursor string       `json:"nextCursor"`
		}
		if err := a.client.Call(ctx, "model/list", req, &resp); err != nil {
			return nil, err
		}
		for _, m := range resp.Data {
			if m.Hidden || m.valueID() == "" {
				continue
			}
			all = append(all, m)
		}
		next := strings.TrimSpace(resp.NextCursor)
		if next == "" || seen[next] {
			break
		}
		seen[next] = true
		cursor = next
	}
	a.mu.Lock()
	a.cachedModels = append([]codexModel(nil), all...)
	a.defaultModel = defaultModelID(all)
	a.defaultEffort = defaultEffortForModel(all, a.defaultModel)
	a.mu.Unlock()
	return all, nil
}

func (a *Adapter) loadModelsBestEffort(ctx context.Context) []codexModel {
	a.mu.Lock()
	cached := append([]codexModel(nil), a.cachedModels...)
	a.mu.Unlock()
	if len(cached) > 0 {
		return cached
	}
	models, err := a.fetchModels(ctx)
	if err != nil {
		return nil
	}
	return models
}

func defaultModelID(models []codexModel) string {
	for _, m := range models {
		if m.IsDefault {
			return m.valueID()
		}
	}
	if len(models) > 0 {
		return models[0].valueID()
	}
	return ""
}

func defaultEffortForModel(models []codexModel, modelID string) string {
	for _, m := range models {
		if m.valueID() == modelID {
			return strings.TrimSpace(m.DefaultReasoningEffort)
		}
	}
	return ""
}

func extractSelectedModel(configOptions []map[string]any) string {
	for _, opt := range configOptions {
		id, _ := opt["configId"].(string)
		if strings.TrimSpace(id) != "model" {
			id, _ = opt["id"].(string)
		}
		if strings.TrimSpace(id) != "model" {
			continue
		}
		if v, ok := opt["value"].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func buildConfigOptions(models []codexModel, currentModel, currentEffort, currentMode string) []map[string]any {
	currentMode = normalizeMode(currentMode)
	opts := make([]map[string]any, 0, 3)

	if len(models) > 0 {
		if currentModel == "" {
			currentModel = defaultModelID(models)
		}
		selectOpts := make([]map[string]any, 0, len(models))
		for _, m := range models {
			selectOpts = append(selectOpts, map[string]any{
				"value":       m.valueID(),
				"name":        m.label(),
				"description": m.Description,
			})
		}
		opts = append(opts, map[string]any{
			"id":           "model",
			"name":         "Model",
			"category":     "model",
			"type":         "select",
			"currentValue": currentModel,
			"options":      selectOpts,
		})
	}

	effortOpts := reasoningSelectOptions(models, currentModel)
	if strings.TrimSpace(currentEffort) == "" {
		currentEffort = defaultEffortForModel(models, currentModel)
	}
	if strings.TrimSpace(currentEffort) == "" {
		currentEffort = "auto"
	}
	opts = append(opts, map[string]any{
		"id":           "reasoning",
		"name":         "Reasoning effort",
		"category":     "thought_level",
		"type":         "select",
		"currentValue": currentEffort,
		"options":      effortOpts,
	})

	opts = append(opts, map[string]any{
		"id":           "permissionMode",
		"name":         "Permission mode",
		"category":     "mode",
		"type":         "select",
		"currentValue": currentMode,
		"options": []map[string]any{
			{"value": modeAsk, "name": "Ask", "description": "Confirm before running commands or edits"},
			{"value": modePlan, "name": "Plan", "description": "Read-only sandbox mode"},
			{"value": modeAlwaysApprove, "name": "Auto-approve", "description": "Run workspace actions without prompting"},
		},
	})
	return opts
}

func reasoningSelectOptions(models []codexModel, modelID string) []map[string]any {
	for _, m := range models {
		if m.valueID() != modelID || len(m.SupportedReasoningEfforts) == 0 {
			continue
		}
		out := make([]map[string]any, 0, len(m.SupportedReasoningEfforts)+1)
		out = append(out, map[string]any{"value": "auto", "name": "Auto"})
		for _, opt := range m.SupportedReasoningEfforts {
			val := strings.TrimSpace(opt.ReasoningEffort)
			if val == "" {
				continue
			}
			out = append(out, map[string]any{
				"value":       val,
				"name":        strings.ToUpper(val[:1]) + val[1:],
				"description": opt.Description,
			})
		}
		return out
	}
	return []map[string]any{
		{"value": "auto", "name": "Auto"},
		{"value": "low", "name": "Low"},
		{"value": "medium", "name": "Medium"},
		{"value": "high", "name": "High"},
	}
}

func buildModesState(currentMode string) map[string]any {
	return map[string]any{
		"currentModeId": normalizeMode(currentMode),
		"availableModes": []map[string]any{
			{"id": modeAsk, "name": "Ask", "description": "Confirm before running commands or edits"},
			{"id": modePlan, "name": "Plan", "description": "Read-only sandbox mode"},
			{"id": modeAlwaysApprove, "name": "Auto-approve", "description": "Run workspace actions without prompting"},
		},
	}
}

func buildModelsState(models []codexModel, currentModel string) map[string]any {
	avail := make([]map[string]any, 0, len(models))
	for _, m := range models {
		avail = append(avail, map[string]any{
			"modelId":     m.valueID(),
			"name":        m.label(),
			"description": m.Description,
		})
	}
	return map[string]any{
		"currentModelId":  currentModel,
		"availableModels": avail,
	}
}

func buildSessionOptionsPayload(models []codexModel, currentModel, currentEffort, currentMode string) map[string]any {
	return map[string]any{
		"configOptions": buildConfigOptions(models, currentModel, currentEffort, currentMode),
		"models":        buildModelsState(models, currentModel),
		"modes":         buildModesState(currentMode),
	}
}

func buildSessionSetupResponse(sessionID string, models []codexModel, currentModel, currentEffort, currentMode string) map[string]any {
	out := buildSessionOptionsPayload(models, currentModel, currentEffort, currentMode)
	out["sessionId"] = sessionID
	return out
}

func (a *Adapter) emitConfigUpdate(threadID string, models []codexModel, currentModel, currentEffort, currentMode string) {
	a.emit("session/update", map[string]any{
		"sessionId": threadID,
		"update": map[string]any{
			"sessionUpdate": "config_option_update",
			"configOptions": buildConfigOptions(models, currentModel, currentEffort, currentMode),
		},
	})
}
