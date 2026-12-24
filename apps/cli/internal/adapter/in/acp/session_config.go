package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

const (
	methodSessionSetConfigOption = "session/set_config_option"

	configIDModel          = "model"
	configIDReasoning      = "reasoning"
	configIDLowConcurrency = "lowConcurrency"
	configIDPermissionMode = "permissionMode"
	configIDAutoApprove    = "autoApprove"
)

// SessionConfigSelectOption is one selectable value in an ACP session config option.
type SessionConfigSelectOption struct {
	MetaCarrier
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// SessionConfigOption is an ACP session configuration option (select or
// boolean). CurrentValue holds select values; CurrentBoolean holds boolean
// values and custom JSON marshal/unmarshal preserves the wire union.
type SessionConfigOption struct {
	MetaCarrier
	ID             string                      `json:"-"`
	Name           string                      `json:"-"`
	Description    string                      `json:"-"`
	Category       string                      `json:"-"`
	Type           string                      `json:"-"`
	CurrentValue   string                      `json:"-"`
	Options        []SessionConfigSelectOption `json:"-"`
	CurrentBoolean *bool                       `json:"-"`
}

func (o SessionConfigOption) MarshalJSON() ([]byte, error) {
	if strings.EqualFold(strings.TrimSpace(o.Type), "boolean") {
		value := false
		if o.CurrentBoolean != nil {
			value = *o.CurrentBoolean
		}
		return json.Marshal(struct {
			Meta         Meta   `json:"_meta,omitempty"`
			ID           string `json:"id"`
			Name         string `json:"name"`
			Description  string `json:"description,omitempty"`
			Category     string `json:"category,omitempty"`
			Type         string `json:"type"`
			CurrentValue bool   `json:"currentValue"`
		}{Meta: o.Meta, ID: o.ID, Name: o.Name, Description: o.Description, Category: o.Category, Type: "boolean", CurrentValue: value})
	}
	options := o.Options
	if options == nil {
		options = []SessionConfigSelectOption{}
	}
	return json.Marshal(struct {
		Meta         Meta                        `json:"_meta,omitempty"`
		ID           string                      `json:"id"`
		Name         string                      `json:"name"`
		Description  string                      `json:"description,omitempty"`
		Category     string                      `json:"category,omitempty"`
		Type         string                      `json:"type"`
		CurrentValue string                      `json:"currentValue"`
		Options      []SessionConfigSelectOption `json:"options"`
	}{Meta: o.Meta, ID: o.ID, Name: o.Name, Description: o.Description, Category: o.Category, Type: o.Type, CurrentValue: o.CurrentValue, Options: options})
}

func (o *SessionConfigOption) UnmarshalJSON(data []byte) error {
	var wire struct {
		Meta         Meta                        `json:"_meta,omitempty"`
		ID           string                      `json:"id"`
		Name         string                      `json:"name"`
		Description  string                      `json:"description,omitempty"`
		Category     string                      `json:"category,omitempty"`
		Type         string                      `json:"type"`
		CurrentValue json.RawMessage             `json:"currentValue"`
		Options      []SessionConfigSelectOption `json:"options,omitempty"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*o = SessionConfigOption{
		MetaCarrier: MetaCarrier{Meta: wire.Meta},
		ID:          wire.ID, Name: wire.Name, Description: wire.Description, Category: wire.Category,
		Type: wire.Type, Options: wire.Options,
	}
	if strings.EqualFold(strings.TrimSpace(wire.Type), "boolean") {
		var value bool
		if err := json.Unmarshal(wire.CurrentValue, &value); err != nil {
			return fmt.Errorf("boolean config option %q currentValue: %w", wire.ID, err)
		}
		o.CurrentBoolean = &value
		return nil
	}
	var value string
	if err := json.Unmarshal(wire.CurrentValue, &value); err != nil {
		return fmt.Errorf("select config option %q currentValue: %w", wire.ID, err)
	}
	o.CurrentValue = value
	return nil
}

// SetSessionConfigOptionParams matches ACP v1 session/set_config_option for
// select/id values. Type is optional on v1 and defaults to a value-id payload.
type SetSessionConfigOptionParams struct {
	MetaCarrier
	SessionID string          `json:"sessionId"`
	ConfigID  string          `json:"configId"`
	Type      string          `json:"type,omitempty"`
	Value     json.RawMessage `json:"value"`
}

type SetSessionConfigOptionResult struct {
	MetaCarrier
	ConfigOptions []SessionConfigOption `json:"configOptions"`
}

// SessionModelOptionsProvider supplies models for the active provider. It is
// deliberately a callback so the ACP adapter stays independent of provider HTTP
// discovery and caching policy.
type SessionModelOptionsProvider func(context.Context, SessionRuntimeSettings) ([]SessionConfigSelectOption, error)

func WithSessionConfigModelOptions(provider SessionModelOptionsProvider) Option {
	return func(server *Server) {
		if provider != nil {
			server.modelOptionsProvider = provider
		}
	}
}

func sessionModelOptionsProviderFor(server *Server) (SessionModelOptionsProvider, bool) {
	if server == nil || server.modelOptionsProvider == nil {
		return nil, false
	}
	return server.modelOptionsProvider, true
}

func (s *Server) dispatchSessionConfig(ctx context.Context, request RPCRequest) (any, *RPCNotification, bool, error) {
	if request.Method != methodSessionSetConfigOption {
		return nil, nil, false, nil
	}
	var params SetSessionConfigOptionParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, nil, true, invalidParams(fmt.Errorf("decode %s: %w", methodSessionSetConfigOption, err))
	}
	sess, err := s.runtimeSession(ctx, params.SessionID)
	if err != nil {
		return nil, nil, true, err
	}
	var options []SessionConfigOption
	if strings.EqualFold(strings.TrimSpace(params.Type), "boolean") {
		if !s.supportsBooleanConfigOptions() {
			return nil, nil, true, invalidParamsf("boolean session config options require clientCapabilities.session.configOptions.boolean")
		}
		var value bool
		if err := json.Unmarshal(params.Value, &value); err != nil {
			return nil, nil, true, invalidParams(fmt.Errorf("session config option %q requires a boolean value: %w", params.ConfigID, err))
		}
		if err := s.setSessionConfigBooleanValue(ctx, sess, params.ConfigID, value); err != nil {
			return nil, nil, true, err
		}
	} else {
		value, err := decodeSessionConfigStringValue(params)
		if err != nil {
			return nil, nil, true, invalidParams(err)
		}
		switch strings.TrimSpace(params.ConfigID) {
		case configIDModel:
			var modelErr error
			options, modelErr = s.setSessionConfigModelValue(ctx, sess, value)
			if modelErr != nil {
				return nil, nil, true, modelErr
			}
		case configIDReasoning, configIDLowConcurrency, configIDPermissionMode:
			if err := s.setSessionConfigValue(ctx, sess, params.ConfigID, value); err != nil {
				return nil, nil, true, err
			}
		default:
			return nil, nil, true, invalidParamsf("unknown session config option %q", params.ConfigID)
		}
	}

	if options == nil {
		options = s.sessionConfigOptions(ctx, sess)
	}
	notify := &RPCNotification{
		JSONRPC: "2.0",
		Method:  "session/update",
		Params: map[string]any{
			"sessionId": sess.id,
			"update": map[string]any{
				"sessionUpdate": "config_option_update",
				"configOptions": options,
			},
		},
	}
	return SetSessionConfigOptionResult{ConfigOptions: options}, notify, true, nil
}

func (s *Server) sessionOptions(ctx context.Context, params SessionOptionsParams) (SessionOptionsResult, error) {
	cwd, _, err := normalizeSessionDirectories(params.Cwd, params.AdditionalDirectories)
	if err != nil {
		return SessionOptionsResult{}, invalidParams(fmt.Errorf("session/options workspace roots: %w", err))
	}
	defaultSettings := SessionRuntimeSettings{Reasoning: reasoningSetting(domain.ReasoningDefault), LowConcurrency: "auto", PermissionMode: "ask"}
	if control, ok := sessionRuntimeControlFor(s); ok {
		defaultSettings = control.defaults
	}
	settings := defaultSettings
	mode := "ask"
	sessionID := strings.TrimSpace(params.SessionID)
	if sessionID != "" {
		if sess, ok := s.lookupSession(sessionID); ok {
			if sess.cwd != "" && !cwdMatches(sess.cwd, cwd) {
				return SessionOptionsResult{}, invalidParamsf("session %q belongs to cwd %q, not %q", sessionID, sess.cwd, cwd)
			}
			settings = sessionRuntimeFor(sess)
			if sess.service != nil {
				m := sess.service.Mode()
				if m == permission.ModeDeny {
					mode = "plan"
				} else {
					mode = m.String()
				}
			}
		} else {
			if s.sessionService == nil {
				return SessionOptionsResult{}, unknownSessionError(sessionID)
			}
			state, found, loadErr := s.sessionService.LoadMetadata(ctx, sessionID)
			if loadErr != nil {
				return SessionOptionsResult{}, fmt.Errorf("load session state %q: %w", sessionID, loadErr)
			}
			if !found {
				return SessionOptionsResult{}, unknownSessionError(sessionID)
			}
			if state.WorkspaceKey != "" && !workspaceKeyMatches(cwd, state.WorkspaceKey) {
				return SessionOptionsResult{}, invalidParamsf("session %q belongs to another workspace", sessionID)
			}
			if strings.TrimSpace(state.ModelProvider) != "" {
				settings.Provider = state.ModelProvider
			}
			if strings.TrimSpace(state.ModelID) != "" {
				settings.Model = state.ModelID
			}
			if strings.TrimSpace(state.LowConcurrencyMode) != "" {
				low, parseErr := modelconfig.ParseLowConcurrencySetting(state.LowConcurrencyMode)
				if parseErr != nil {
					return SessionOptionsResult{}, invalidParams(parseErr)
				}
				settings.LowConcurrency = low.String()
			}
			if strings.TrimSpace(state.PermissionMode) != "" {
				m, parseErr := permission.ParseMode(state.PermissionMode)
				if parseErr != nil {
					return SessionOptionsResult{}, invalidParams(parseErr)
				}
				if m == permission.ModeDeny {
					settings.PermissionMode = "plan"
				} else {
					settings.PermissionMode = m.String()
				}
				mode = settings.PermissionMode
			}
			if strings.TrimSpace(state.ReasoningEffort) != "" {
				effort, parseErr := domain.ParseReasoningEffort(state.ReasoningEffort)
				if parseErr != nil {
					return SessionOptionsResult{}, invalidParams(parseErr)
				}
				settings.Reasoning = reasoningSetting(effort)
			}
		}
	}
	settings = normalizeSessionRuntime(settings)
	if mode == "" {
		mode = settings.PermissionMode
	}
	result := SessionOptionsResult{Modes: DefaultSessionModes(mode)}
	if _, ok := sessionRuntimeControlFor(s); ok {
		result.ConfigOptions = s.configOptionsForSettings(ctx, settings, true)
	}
	return result, nil
}

func (s *Server) setSessionConfigModelValue(ctx context.Context, sess *Session, value string) ([]SessionConfigOption, error) {
	options := s.sessionConfigOptions(ctx, sess)
	modelOption, ok := findSessionConfigOption(options, configIDModel)
	if !ok || !selectOptionContains(modelOption, value) {
		return nil, invalidParamsf("model %q is not an advertised session config value", value)
	}
	if err := s.updateSessionRuntime(ctx, sess, func(next *SessionRuntimeSettings) {
		next.Model = value
	}); err != nil {
		return nil, err
	}
	for i := range options {
		if options[i].ID == configIDModel {
			options[i].CurrentValue = value
			options[i].Options = ensureCurrentConfigValue(options[i].Options, value)
			break
		}
	}
	return options, nil
}

func (s *Server) setSessionConfigValue(ctx context.Context, sess *Session, configID, value string) error {
	switch strings.TrimSpace(configID) {
	case configIDModel:
		_, err := s.setSessionConfigModelValue(ctx, sess, value)
		return err
	case configIDReasoning:
		effort, err := domain.ParseReasoningEffort(value)
		if err != nil {
			return invalidParams(err)
		}
		return s.setSessionReasoning(ctx, sess, effort)
	case configIDLowConcurrency:
		setting, err := modelconfig.ParseLowConcurrencySetting(value)
		if err != nil {
			return invalidParams(err)
		}
		return s.updateSessionRuntime(ctx, sess, func(next *SessionRuntimeSettings) {
			next.LowConcurrency = setting.String()
		})
	case configIDPermissionMode:
		mode, err := permission.ParseMode(value)
		if err != nil {
			return invalidParams(err)
		}
		return s.setSessionPermissionMode(ctx, sess, mode)
	default:
		return invalidParamsf("unknown session config option %q", configID)
	}
}

func (s *Server) setSessionConfigBooleanValue(ctx context.Context, sess *Session, configID string, value bool) error {
	switch strings.TrimSpace(configID) {
	case configIDAutoApprove:
		mode := permission.ModeAsk
		if value {
			mode = permission.ModeAlwaysApprove
		}
		return s.setSessionPermissionMode(ctx, sess, mode)
	case configIDModel, configIDReasoning, configIDLowConcurrency, configIDPermissionMode:
		return invalidParamsf("session config option %q requires a select value", configID)
	default:
		return invalidParamsf("unknown session config option %q", configID)
	}
}

func validateInitialConfigOptions(entries []InitialSessionConfigOption, allowBoolean bool) error {
	seen := make(map[string]struct{}, len(entries))
	for i, entry := range entries {
		configID := strings.TrimSpace(entry.ConfigID)
		if configID == "" {
			return invalidParamsf("configOptions[%d]: configId is required", i)
		}
		if _, exists := seen[configID]; exists {
			return invalidParamsf("configOptions[%d]: duplicate configId %q", i, configID)
		}
		seen[configID] = struct{}{}
		kind := strings.TrimSpace(entry.Type)
		value := strings.TrimSpace(string(entry.Value))
		if value == "" {
			return invalidParamsf("configOptions[%d]: value is required", i)
		}
		if strings.EqualFold(kind, "boolean") {
			if !allowBoolean {
				return invalidParamsf("configOptions[%d]: type boolean requires clientCapabilities.session.configOptions.boolean", i)
			}
			var b bool
			if err := json.Unmarshal(entry.Value, &b); err != nil {
				return invalidParamsf("configOptions[%d]: type boolean requires a boolean value", i)
			}
			continue
		}
		var str string
		if err := json.Unmarshal(entry.Value, &str); err != nil {
			return invalidParamsf("configOptions[%d]: value must be a string", i)
		}
	}
	return nil
}

func (s *Server) applyInitialConfigOptions(ctx context.Context, sess *Session, entries []InitialSessionConfigOption) {
	for _, entry := range entries {
		if strings.EqualFold(strings.TrimSpace(entry.Type), "boolean") {
			var value bool
			if s.supportsBooleanConfigOptions() && json.Unmarshal(entry.Value, &value) == nil {
				_ = s.setSessionConfigBooleanValue(ctx, sess, strings.TrimSpace(entry.ConfigID), value)
			}
			continue
		}
		var value string
		if err := json.Unmarshal(entry.Value, &value); err != nil {
			continue
		}
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		// Initial values follow set_config_option semantics but unsupported or
		// unknown entries are ignored instead of failing session setup.
		_ = s.setSessionConfigValue(ctx, sess, strings.TrimSpace(entry.ConfigID), value)
	}
}

func decodeSessionConfigStringValue(params SetSessionConfigOptionParams) (string, error) {
	kind := strings.TrimSpace(params.Type)
	if kind != "" && kind != "select" && kind != "value_id" {
		return "", fmt.Errorf("session config option %q requires a select value, got type %q", params.ConfigID, kind)
	}
	var value string
	if err := json.Unmarshal(params.Value, &value); err != nil {
		return "", fmt.Errorf("session config option %q requires a string value: %w", params.ConfigID, err)
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("session config option %q value is required", params.ConfigID)
	}
	return value, nil
}

func (s *Server) sessionConfigOptions(ctx context.Context, sess *Session) []SessionConfigOption {
	return s.sessionConfigOptionsWithModelDiscovery(ctx, sess, true)
}

func (s *Server) sessionConfigOptionsWithModelDiscovery(ctx context.Context, sess *Session, discoverModels bool) []SessionConfigOption {
	if sess == nil {
		return nil
	}
	if _, ok := sessionRuntimeControlFor(s); !ok {
		return nil
	}
	return s.configOptionsForSettings(ctx, sessionRuntimeFor(sess), discoverModels)
}

func (s *Server) configOptionsForSettings(ctx context.Context, settings SessionRuntimeSettings, discoverModels bool) []SessionConfigOption {
	settings = normalizeSessionRuntime(settings)
	if _, ok := sessionRuntimeControlFor(s); !ok {
		return nil
	}
	options := make([]SessionConfigOption, 0, 3)

	modelValues := []SessionConfigSelectOption{{Value: settings.Model, Name: settings.Model}}
	if discoverModels {
		if provider, ok := sessionModelOptionsProviderFor(s); ok {
			if discovered, err := provider(ctx, settings); err == nil && len(discovered) > 0 {
				modelValues = ensureCurrentConfigValue(discovered, settings.Model)
			}
		}
	}
	if strings.TrimSpace(settings.Model) != "" {
		options = append(options, SessionConfigOption{
			ID:           configIDModel,
			Name:         "Model",
			Description:  "Model used for future turns in the active provider",
			Category:     "model",
			Type:         "select",
			CurrentValue: settings.Model,
			Options:      modelValues,
		})
	}

	reasoningValues := []SessionConfigSelectOption{
		{Value: "auto", Name: "Auto"},
		{Value: "none", Name: "None"},
		{Value: "minimal", Name: "Minimal"},
		{Value: "low", Name: "Low"},
		{Value: "medium", Name: "Medium"},
		{Value: "high", Name: "High"},
		{Value: "xhigh", Name: "Extra High"},
		{Value: "max", Name: "Max"},
	}
	options = append(options, SessionConfigOption{
		ID:           configIDReasoning,
		Name:         "Reasoning",
		Description:  "Reasoning effort for future turns",
		Category:     "thought_level",
		Type:         "select",
		CurrentValue: settings.Reasoning,
		Options:      reasoningValues,
	})

	lowValues := []SessionConfigSelectOption{
		{Value: "auto", Name: "Auto"},
		{Value: "on", Name: "On"},
		{Value: "off", Name: "Off"},
	}
	options = append(options, SessionConfigOption{
		ID:           configIDLowConcurrency,
		Name:         "Low concurrency",
		Description:  "Conservative provider concurrency policy for future turns",
		Category:     "model_config",
		Type:         "select",
		CurrentValue: settings.LowConcurrency,
		Options:      lowValues,
	})

	permissionValues := []SessionConfigSelectOption{
		{Value: "ask", Name: "Ask", Description: "Interactive confirmation before tool execution (default)"},
		{Value: "always-approve", Name: "Always Approve", Description: "Autonomous execution without confirmation prompts"},
	}
	if settings.PermissionMode == "plan" {
		permissionValues = append(permissionValues, SessionConfigSelectOption{
			Value: "plan", Name: "Plan", Description: "Read-only inspection mode",
		})
	}
	options = append(options, SessionConfigOption{
		ID:           configIDPermissionMode,
		Name:         "Permission mode",
		Description:  "Permission prompting policy for tool execution",
		Category:     "_protonman_permission",
		Type:         "select",
		CurrentValue: settings.PermissionMode,
		Options:      permissionValues,
	})
	if s.supportsBooleanConfigOptions() {
		autoApprove := strings.EqualFold(settings.PermissionMode, "always-approve")
		options = append(options, SessionConfigOption{
			ID:             configIDAutoApprove,
			Name:           "Auto approve tools",
			Description:    "Allow mutating tools without confirmation (always-approve mode)",
			Category:       "_protonman_permission",
			Type:           "boolean",
			CurrentBoolean: &autoApprove,
		})
	}
	return options
}

func ensureCurrentConfigValue(options []SessionConfigSelectOption, current string) []SessionConfigSelectOption {
	current = strings.TrimSpace(current)
	out := make([]SessionConfigSelectOption, 0, len(options)+1)
	seen := make(map[string]struct{}, len(options)+1)
	for _, option := range options {
		option.Value = strings.TrimSpace(option.Value)
		if option.Value == "" {
			continue
		}
		if option.Name == "" {
			option.Name = option.Value
		}
		if _, exists := seen[option.Value]; exists {
			continue
		}
		seen[option.Value] = struct{}{}
		out = append(out, option)
	}
	if current != "" {
		if _, exists := seen[current]; !exists {
			out = append([]SessionConfigSelectOption{{Value: current, Name: current}}, out...)
		}
	}
	return out
}

func findSessionConfigOption(options []SessionConfigOption, id string) (SessionConfigOption, bool) {
	for _, option := range options {
		if option.ID == id {
			return option, true
		}
	}
	return SessionConfigOption{}, false
}

func selectOptionContains(option SessionConfigOption, value string) bool {
	for _, candidate := range option.Options {
		if candidate.Value == value {
			return true
		}
	}
	return false
}
