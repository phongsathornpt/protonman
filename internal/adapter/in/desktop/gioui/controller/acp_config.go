//go:build desktop || desktop_gio

package controller

import (
	"strings"

	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

type acpModeOption struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type acpModeState struct {
	CurrentModeID  string          `json:"currentModeId"`
	AvailableModes []acpModeOption `json:"availableModes"`
}

func acpConfigOptionIsBoolean(option acpConfigOption) bool {
	return strings.EqualFold(strings.TrimSpace(option.Type), "boolean")
}

func acpConfigOptionBool(option acpConfigOption) (bool, bool) {
	if !acpConfigOptionIsBoolean(option) {
		return false, false
	}
	value, ok := option.CurrentValue.(bool)
	return value, ok
}

func acpConfigOptionString(option acpConfigOption) string {
	if acpConfigOptionIsBoolean(option) {
		return ""
	}
	return strings.TrimSpace(acpConfigStringValue(option.CurrentValue))
}

func acpConfigOptionSelectValues(option acpConfigOption) []string {
	values := make([]string, 0, len(option.Options))
	for _, item := range option.Options {
		if value := strings.TrimSpace(item.Value); value != "" {
			values = append(values, value)
		}
	}
	return values
}

func projectConfigOptions(options []acpConfigOption) []desktopstate.ConfigOptionState {
	if len(options) == 0 {
		return nil
	}
	out := make([]desktopstate.ConfigOptionState, 0, len(options))
	for _, option := range options {
		state := desktopstate.ConfigOptionState{
			ID:          strings.TrimSpace(option.ID),
			Name:        strings.TrimSpace(option.Name),
			Description: strings.TrimSpace(option.Description),
			Category:    strings.TrimSpace(option.Category),
			Type:        strings.TrimSpace(option.Type),
		}
		if state.ID == "" {
			continue
		}
		if state.Type == "" {
			state.Type = "select"
		}
		if acpConfigOptionIsBoolean(option) {
			state.Type = "boolean"
			if value, ok := acpConfigOptionBool(option); ok {
				state.BoolValue = value
				if value {
					state.CurrentValue = "true"
				} else {
					state.CurrentValue = "false"
				}
			}
		} else {
			state.CurrentValue = acpConfigOptionString(option)
			state.Options = acpConfigOptionSelectValues(option)
		}
		out = append(out, state)
	}
	return out
}

func projectModes(modes *acpModeState) []desktopstate.ModeState {
	if modes == nil || len(modes.AvailableModes) == 0 {
		return nil
	}
	out := make([]desktopstate.ModeState, 0, len(modes.AvailableModes))
	for _, mode := range modes.AvailableModes {
		id := strings.TrimSpace(mode.ID)
		if id == "" {
			continue
		}
		name := strings.TrimSpace(mode.Name)
		if name == "" {
			name = id
		}
		out = append(out, desktopstate.ModeState{
			ID:          id,
			Name:        name,
			Description: strings.TrimSpace(mode.Description),
		})
	}
	return out
}

// applyConfigOptionsLocked projects ACP config options into Desktop runtime
// state. c.mu must be held by the caller.
func applyConfigOptionsLocked(c *controller, session *desktopstate.SessionState, options []acpConfigOption) bool {
	if session == nil || len(options) == 0 {
		return false
	}
	session.ConfigOptions = projectConfigOptions(options)
	var sawPermissionMode bool
	var autoApprove bool
	var hasAutoApprove bool
	for _, option := range options {
		switch strings.TrimSpace(option.ID) {
		case "model":
			if value := acpConfigOptionString(option); value != "" {
				session.Runtime.Model = value
			}
			if models := acpConfigOptionSelectValues(option); len(models) > 0 {
				session.AvailableModels = models
				if c != nil {
					c.setAgentAvailableModelsLocked(session.AgentID, models)
				}
			}
		case "reasoning", "reasoningEffort":
			if value := acpConfigOptionString(option); value != "" {
				session.Runtime.Reasoning = value
			}
		case "lowConcurrency":
			if value := acpConfigOptionString(option); value != "" {
				session.Runtime.LowConcurrency = value
			}
		case "permissionMode":
			if value := acpConfigOptionString(option); value != "" {
				session.Runtime.PermissionMode = value
				sawPermissionMode = true
			}
		case "autoApprove":
			if value, ok := acpConfigOptionBool(option); ok {
				autoApprove = value
				hasAutoApprove = true
			}
		}
	}
	if hasAutoApprove && !sawPermissionMode {
		if autoApprove {
			session.Runtime.PermissionMode = "always-approve"
		} else if session.Runtime.PermissionMode == "" || session.Runtime.PermissionMode == "always-approve" {
			session.Runtime.PermissionMode = "ask"
		}
	}
	return true
}

func applyModesLocked(session *desktopstate.SessionState, modes *acpModeState) bool {
	if session == nil || modes == nil {
		return false
	}
	if projected := projectModes(modes); projected != nil {
		session.Modes = projected
	}
	if current := strings.TrimSpace(modes.CurrentModeID); current != "" {
		session.Runtime.PermissionMode = current
	}
	return true
}

// applySessionSetupLocked applies setup response state from session/new,
// session/load, session/resume, or session/options. c.mu must be held.
func applySessionSetupLocked(c *controller, session *desktopstate.SessionState, configOptions []acpConfigOption, models *acpModelsResult, modes *acpModeState) bool {
	if session == nil {
		return false
	}
	changed := false
	if applyConfigOptionsLocked(c, session, configOptions) {
		changed = true
	}
	available, currentModel := extractModelsFromACP(configOptions, models)
	if len(available) > 0 {
		session.AvailableModels = available
		if c != nil {
			c.setAgentAvailableModelsLocked(session.AgentID, available)
		}
		if currentModel != "" {
			session.Runtime.Model = currentModel
		}
		changed = true
	}
	if applyModesLocked(session, modes) {
		changed = true
	}
	return changed
}

// initialSessionConfigOptions picks the model configOptions entry to send on
// session/new/session/load/session/resume when a client preference matches an
// advertised select value.
func initialSessionConfigOptions(options []acpConfigOption, model string) []map[string]any {
	model = strings.TrimSpace(model)
	if model == "" {
		return nil
	}
	for _, option := range options {
		if strings.TrimSpace(option.ID) != "model" || acpConfigOptionIsBoolean(option) {
			continue
		}
		for _, value := range acpConfigOptionSelectValues(option) {
			if value == model {
				return []map[string]any{{
					"configId": "model",
					"type":     "select",
					"value":    model,
				}}
			}
		}
	}
	return nil
}
