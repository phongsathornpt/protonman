//go:build desktop_wails

package controller

import (
	"context"
	"fmt"
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func (c *controller) SetRuntimeModel(provider, model string) {
	provider = strings.TrimSpace(provider)
	model = strings.TrimSpace(model)
	if model == "" {
		c.mu.Lock()
		c.status = "Runtime not updated \u00b7 no model is selected"
		c.revision++
		c.mu.Unlock()
		c.notify()
		return
	}
	c.mu.Lock()
	sessionID := strings.TrimSpace(c.state.ActiveSessionID)
	session, ok := SessionByID(c.state, sessionID, c.state.ActiveAgentID)
	agentID := ProtonmanAgentID
	if ok && strings.TrimSpace(session.AgentID) != "" {
		agentID = strings.TrimSpace(session.AgentID)
	}
	if ok && session.AgentID != "" && session.AgentID != ProtonmanAgentID {
		client := c.clientForAgentLocked(agentID)
		connected := c.agentConnectedLocked(agentID, client)
		if SessionBusy(session.Status) || client == nil || !connected || c.runtimeMutation != "" {
			reason := runtimeBlockedReason(ok, client, c.connection, session)
			if !connected {
				reason = "remote connection is unavailable"
			}
			c.status = "Runtime not updated \u00b7 " + reason
			c.revision++
			c.mu.Unlock()
			c.notify()
			return
		}
		previous := session.Runtime
		desktopstate.Apply(&c.state, desktopstate.Event{
			Kind:      desktopstate.EventSessionRuntimeUpdated,
			AgentID:   session.AgentID,
			SessionID: sessionID,
			Runtime: desktopstate.RuntimeSettingsState{
				Provider:       provider,
				Model:          model,
				Reasoning:      session.Runtime.Reasoning,
				LowConcurrency: session.Runtime.LowConcurrency,
				PermissionMode: session.Runtime.PermissionMode,
			},
		})
		mutationKey := SessionRefStorageKey(desktopstate.SessionRef{AgentID: agentID, SessionID: sessionID})
		c.runtimeMutation = mutationKey
		c.status = "Updating runtime\u2026"
		c.revision++
		c.mu.Unlock()
		c.notify()
		c.spawn(func() {
			defer c.finishRuntimeMutationKey(mutationKey)
			callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
			defer cancel()
			var result struct {
				ConfigOptions []acpConfigOption `json:"configOptions,omitempty"`
				Models        *acpModelsResult  `json:"models,omitempty"`
			}
			err := client.Call(callCtx, "session/set_config_option", map[string]any{
				"sessionId": sessionID,
				"configId":  "model",
				"value":     model,
			}, &result)
			if isACPMethodNotFound(err) {
				err = client.Call(callCtx, "session/set_model", map[string]any{
					"sessionId": sessionID,
					"modelId":   model,
				}, &result)
			}
			if err != nil {
				c.mu.Lock()
				if sess := desktopstateSessionPointer(&c.state, sessionID, agentID); sess != nil {
					sess.Runtime = previous
					c.revision++
				}
				c.mu.Unlock()
				c.notify()
				if c.context().Err() == nil {
					c.setRuntimeStatus(client, sessionID, "Runtime update failed \u00b7 "+compactError(err))
				}
				return
			}
			confirmedModel := model
			if models, currentModel := extractModelsFromACP(result.ConfigOptions, result.Models); len(models) > 0 {
				c.mu.Lock()
				c.setAgentAvailableModelsLocked(agentID, models)
				if sess := desktopstateSessionPointer(&c.state, sessionID, agentID); sess != nil {
					sess.AvailableModels = models
					if currentModel != "" {
						sess.Runtime.Model = currentModel
						confirmedModel = currentModel
					}
					c.revision++
				}
				c.mu.Unlock()
				c.notify()
			}
			c.persistAgentDefaultModel(agentID, confirmedModel)
			c.setRuntimeStatus(client, sessionID, "Runtime updated")
		})
		return
	}
	if provider == "" && ok {
		provider = session.Runtime.Provider
	}
	currentProvider := ""
	if ok {
		currentProvider = session.Runtime.Provider
	}
	switchesProvider := provider != "" && !equalProviderID(provider, currentProvider)
	c.mu.Unlock()

	if switchesProvider {
		c.setRuntimeModelWithProvider(provider, model)
		return
	}
	params := map[string]any{
		"model": model,
	}
	if provider != "" {
		params["provider"] = provider
	}
	c.startRuntimeMutation("_protonman/session/set_model", params)
}

func (c *controller) persistAgentDefaultModel(agentID, model string) {
	agentID = strings.TrimSpace(agentID)
	model = strings.TrimSpace(model)
	if agentID == "" || model == "" {
		return
	}
	c.mu.Lock()
	if c.agentDefaultModels == nil {
		c.agentDefaultModels = make(map[string]string)
	}
	c.agentDefaultModels[agentID] = model
	prefs := c.preferences
	c.mu.Unlock()
	if prefs != nil {
		c.persistPreference(func(ctx context.Context) error {
			return prefs.SetAgentDefaultModel(ctx, agentID, model)
		})
	}
}

func equalProviderID(a, b string) bool {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	if strings.EqualFold(a, b) {
		return true
	}
	return strings.EqualFold(strings.ReplaceAll(a, "-", ""), strings.ReplaceAll(b, "-", ""))
}

// setRuntimeModelWithProvider switches provider+model through the provider-aware
// legacy runtime method. The standard session/set_config_option fast path only
// carries configId=model, so it cannot move across providers: the backend
// validates the model against the *current* provider's advertised options.
func (c *controller) setRuntimeModelWithProvider(provider, model string) {
	c.mu.Lock()
	sessionID := strings.TrimSpace(c.state.ActiveSessionID)
	session, ok := SessionByID(c.state, sessionID, c.state.ActiveAgentID)
	client, agentID := c.clientForSession(sessionID, c.state.ActiveAgentID)
	connected := c.agentConnectedLocked(agentID, client)
	if !ok || SessionBusy(session.Status) || client == nil || !connected || c.runtimeMutation != "" {
		reason := runtimeBlockedReason(ok, client, c.connection, session)
		if agentID != ProtonmanAgentID && !connected {
			reason = "remote connection is unavailable"
		}
		c.status = "Runtime not updated \u00b7 " + reason
		c.revision++
		c.mu.Unlock()
		c.notify()
		return
	}
	previous := session.Runtime
	if sess := desktopstateSessionPointer(&c.state, sessionID, session.AgentID); sess != nil {
		sess.Runtime.Provider = provider
		sess.Runtime.Model = model
		c.revision++
	}
	params := map[string]any{"sessionId": sessionID, "provider": provider, "model": model}
	mutationKey := SessionRefStorageKey(desktopstate.SessionRef{AgentID: agentID, SessionID: sessionID})
	c.runtimeMutation = mutationKey
	c.status = "Updating runtime\u2026"
	c.revision++
	c.mu.Unlock()
	c.notify()

	c.spawn(func() {
		defer c.finishRuntimeMutationKey(mutationKey)
		var result sessionRuntimeResult
		if err := c.callInspector(client, "_protonman/session/set_model", params, &result); err != nil {
			c.mu.Lock()
			if sess := desktopstateSessionPointer(&c.state, sessionID, session.AgentID); sess != nil {
				sess.Runtime = previous
				c.revision++
			}
			c.mu.Unlock()
			c.notify()
			if c.context().Err() == nil {
				c.setRuntimeStatus(client, sessionID, "Runtime update failed \u00b7 "+compactError(err))
			}
			c.refreshSessionRuntime(sessionID, true, agentID)
			return
		}
		if !c.applySessionRuntime(client, result, agentID) {
			c.setRuntimeStatus(client, sessionID, "Runtime update returned an invalid session result")
			return
		}
		confirmedModel := strings.TrimSpace(result.Model)
		if confirmedModel == "" {
			confirmedModel = model
		}
		c.persistAgentDefaultModel(agentID, confirmedModel)
		c.setRuntimeStatus(client, sessionID, "Runtime updated")
	})
}

// runtimeBlockedReason mirrors expandedPromptBlocked for runtime mutations.
func runtimeBlockedReason(ok bool, client *acpclient.Client, connection ConnectionPhase, session desktopstate.SessionState) string {
	switch {
	case !ok:
		return "no session is selected"
	case client == nil:
		return "the ACP runtime is unavailable"
	case connection != ConnectionConnected:
		return "reconnect to the ACP runtime before updating"
	case SessionBusy(session.Status):
		return "wait for the active turn to finish or stop it first"
	default:
		return "another runtime update is in progress"
	}
}

func (c *controller) SetRuntimeReasoning(value string) {
	c.setRuntimeChoice("_protonman/session/set_reasoning", "reasoning", value)
}

func (c *controller) SetRuntimeLowConcurrency(value string) {
	c.setRuntimeChoice("_protonman/session/set_low_concurrency", "lowConcurrency", value)
}

func (c *controller) SetRuntimePermissionMode(value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	c.mu.Lock()
	sessionID := strings.TrimSpace(c.state.ActiveSessionID)
	session, ok := SessionByID(c.state, sessionID, c.state.ActiveAgentID)
	if ok {
		client, _ := c.clientForSession(sessionID, session.AgentID)
		if sess := desktopstateSessionPointer(&c.state, sessionID, session.AgentID); sess != nil {
			sess.Runtime.PermissionMode = value
			c.revision++
		}
		c.mu.Unlock()
		c.notify()
		if client != nil {
			c.spawn(func() {
				callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
				defer cancel()
				var result struct{}
				_ = client.Call(callCtx, "session/set_mode", map[string]any{
					"sessionId": sessionID,
					"modeId":    value,
				}, &result)
			})
		}
		return
	}
	c.mu.Unlock()
	c.setRuntimeChoice("_protonman/session/set_permission_mode", "permissionMode", value)
}

func (c *controller) setRuntimeChoice(method, field, value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	c.startRuntimeMutation(method, map[string]any{field: value})
}

func (c *controller) startRuntimeMutation(method string, values map[string]any) {
	c.mu.Lock()
	sessionID := strings.TrimSpace(c.state.ActiveSessionID)
	session, ok := SessionByID(c.state, sessionID, c.state.ActiveAgentID)
	client, agentID := c.clientForSession(sessionID, c.state.ActiveAgentID)
	if !ok || SessionBusy(session.Status) || client == nil || !c.agentConnectedLocked(agentID, client) || c.runtimeMutation != "" {
		reason := runtimeBlockedReason(ok, client, c.connection, session)
		if agentID != ProtonmanAgentID && !c.agentConnectedLocked(agentID, client) {
			reason = "remote connection is unavailable"
		}
		c.status = "Runtime not updated \u00b7 " + reason
		c.revision++
		c.mu.Unlock()
		c.notify()
		return
	}
	params := make(map[string]any, len(values)+1)
	for key, value := range values {
		params[key] = value
	}
	params["sessionId"] = sessionID
	mutationKey := SessionRefStorageKey(desktopstate.SessionRef{AgentID: agentID, SessionID: sessionID})
	c.runtimeMutation = mutationKey
	c.status = "Updating runtime…"
	c.revision++
	c.mu.Unlock()
	c.notify()

	c.spawn(func() {
		defer c.finishRuntimeMutationKey(mutationKey)

		var configID string
		var configVal string
		switch method {
		// Non-underscore names remain accepted as deprecated compatibility aliases.
		case "_protonman/session/set_permission_mode", "protonman/session/set_permission_mode":
			configID = "permissionMode"
			configVal = fmt.Sprint(values["permissionMode"])
		case "_protonman/session/set_reasoning", "protonman/session/set_reasoning":
			configID = "reasoning"
			configVal = fmt.Sprint(values["reasoning"])
		case "_protonman/session/set_model", "protonman/session/set_model":
			configID = "model"
			configVal = fmt.Sprint(values["model"])
		case "_protonman/session/set_low_concurrency", "protonman/session/set_low_concurrency":
			configID = "lowConcurrency"
			configVal = fmt.Sprint(values["lowConcurrency"])
		}

		if configID != "" {
			callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
			defer cancel()
			var setOptionResult struct {
				ConfigOptions []acpConfigOption `json:"configOptions"`
			}
			err := client.Call(callCtx, "session/set_config_option", map[string]any{
				"sessionId": sessionID,
				"configId":  configID,
				"value":     configVal,
			}, &setOptionResult)
			if err == nil {
				confirmedModel := configVal
				if len(setOptionResult.ConfigOptions) > 0 {
					c.mu.Lock()
					if c.isCurrentClient(client) {
						if sess := desktopstateSessionPointer(&c.state, sessionID, agentID); sess != nil {
							applyConfigOptionsLocked(c, sess, setOptionResult.ConfigOptions)
							if configID == "model" && strings.TrimSpace(sess.Runtime.Model) != "" {
								confirmedModel = strings.TrimSpace(sess.Runtime.Model)
							}
							c.revision++
						}
					}
					c.mu.Unlock()
					c.notify()
				} else {
					c.refreshSessionRuntime(sessionID, false, agentID)
				}
				if configID == "model" {
					c.persistAgentDefaultModel(agentID, confirmedModel)
				}
				c.setRuntimeStatus(client, sessionID, "Runtime updated")
				return
			}
			if !isACPMethodNotFound(err) {
				if c.context().Err() == nil {
					c.setRuntimeStatus(client, sessionID, "Runtime update failed · "+compactError(err))
				}
				c.refreshSessionRuntime(sessionID, true, agentID)
				return
			}
		}

		var result sessionRuntimeResult
		if err := c.callInspector(client, method, params, &result); err != nil {
			if c.context().Err() == nil {
				c.setRuntimeStatus(client, sessionID, "Runtime update failed · "+compactError(err))
			}
			c.refreshSessionRuntime(sessionID, true, agentID)
			return
		}
		if !c.applySessionRuntime(client, result, agentID) {
			c.setRuntimeStatus(client, sessionID, "Runtime update returned an invalid session result")
			return
		}
		if configID == "model" {
			confirmedModel := strings.TrimSpace(result.Model)
			if confirmedModel == "" {
				confirmedModel = configVal
			}
			c.persistAgentDefaultModel(agentID, confirmedModel)
		}
		c.setRuntimeStatus(client, sessionID, "Runtime updated")
	})
}

func (c *controller) finishRuntimeMutationKey(mutationKey string) {
	c.mu.Lock()
	if c.runtimeMutation == mutationKey {
		c.runtimeMutation = ""
		c.revision++
	}
	c.mu.Unlock()
	c.notify()
}

func (c *controller) finishRuntimeMutation(client *acpclient.Client, sessionID string) {
	c.mu.Lock()
	agentID := c.agentIDForClientLocked(client)
	mutationKey := SessionRefStorageKey(desktopstate.SessionRef{AgentID: agentID, SessionID: sessionID})
	if c.runtimeMutation == mutationKey || c.runtimeMutation == sessionID {
		c.runtimeMutation = ""
		c.revision++
	}
	c.mu.Unlock()
	c.notify()
}

func (c *controller) setRuntimeStatus(client *acpclient.Client, sessionID, status string) {
	c.mu.Lock()
	agentID := c.agentIDForClientLocked(client)
	session, ok := SessionByID(c.state, sessionID, agentID)
	if !ok || !c.isCurrentClient(client) {
		c.mu.Unlock()
		return
	}
	agentID = session.AgentID
	if agentID == "" {
		agentID = ProtonmanAgentID
	}
	c.status = status
	c.revision++
	c.mu.Unlock()
	c.notify()
}

// SetSessionConfigBoolean sends a typed boolean session/set_config_option
// request for an advertised boolean option (for example autoApprove).
func (c *controller) SetSessionConfigBoolean(configID string, value bool) {
	configID = strings.TrimSpace(configID)
	if configID == "" {
		return
	}
	c.mu.Lock()
	sessionID := strings.TrimSpace(c.state.ActiveSessionID)
	session, ok := SessionByID(c.state, sessionID, c.state.ActiveAgentID)
	client, agentID := c.clientForSession(sessionID, c.state.ActiveAgentID)
	if !ok || SessionBusy(session.Status) || client == nil || !c.agentConnectedLocked(agentID, client) || c.runtimeMutation != "" {
		reason := runtimeBlockedReason(ok, client, c.connection, session)
		if agentID != ProtonmanAgentID && !c.agentConnectedLocked(agentID, client) {
			reason = "remote connection is unavailable"
		}
		c.status = "Runtime not updated · " + reason
		c.revision++
		c.mu.Unlock()
		c.notify()
		return
	}
	isBooleanOption := false
	if sink := desktopstateSessionPointer(&c.state, sessionID, c.state.ActiveAgentID); sink != nil {
		for _, option := range sink.ConfigOptions {
			if strings.EqualFold(strings.TrimSpace(option.ID), configID) && strings.EqualFold(strings.TrimSpace(option.Type), "boolean") {
				isBooleanOption = true
				break
			}
		}
	}
	if !isBooleanOption {
		c.status = "Runtime not updated · " + configID + " is not a boolean config option"
		c.revision++
		c.mu.Unlock()
		c.notify()
		return
	}
	mutationKey := SessionRefStorageKey(desktopstate.SessionRef{AgentID: agentID, SessionID: sessionID})
	c.runtimeMutation = mutationKey
	c.status = "Updating runtime…"
	c.revision++
	c.mu.Unlock()
	c.notify()

	c.spawn(func() {
		defer c.finishRuntimeMutation(client, sessionID)
		callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
		defer cancel()
		var result struct {
			ConfigOptions []acpConfigOption `json:"configOptions"`
		}
		err := client.Call(callCtx, "session/set_config_option", map[string]any{
			"sessionId": sessionID,
			"configId":  configID,
			"type":      "boolean",
			"value":     value,
		}, &result)
		if err != nil {
			if c.context().Err() == nil {
				c.setRuntimeStatus(client, sessionID, "Runtime update failed · "+compactError(err))
			}
			return
		}
		c.mu.Lock()
		if c.isCurrentClient(client) {
			if sess := desktopstateSessionPointer(&c.state, sessionID, agentID); sess != nil {
				if len(result.ConfigOptions) > 0 {
					applyConfigOptionsLocked(c, sess, result.ConfigOptions)
				} else {
					for i := range sess.ConfigOptions {
						if strings.EqualFold(sess.ConfigOptions[i].ID, configID) {
							sess.ConfigOptions[i].Type = "boolean"
							sess.ConfigOptions[i].BoolValue = value
							if value {
								sess.ConfigOptions[i].CurrentValue = "true"
							} else {
								sess.ConfigOptions[i].CurrentValue = "false"
							}
						}
					}
				}
				c.revision++
			}
		}
		c.mu.Unlock()
		c.notify()
		c.setRuntimeStatus(client, sessionID, "Runtime updated")
	})
}
