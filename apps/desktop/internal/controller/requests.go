//go:build desktop_wails

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
)

const acpErrorAuthRequired = -32000

type ACPAuthMethod struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Type        string            `json:"type,omitempty"`
	Description string            `json:"description,omitempty"`
	Args        []string          `json:"args,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
}

type acpAgentFeatures struct {
	AuthMethods                           []ACPAuthMethod
	SupportsLoadSession                   bool
	SupportsAdditionalDirectories         bool
	SupportsSessionList                   bool
	SupportsSessionDelete                 bool
	SupportsSessionClose                  bool
	SupportsSessionResume                 bool
	SupportsSessionTitle                  bool
	SupportsSessionOptions                bool
	SupportsSessionSteer                  bool
	SupportsSessionSystemPrompt           bool
	SupportsAntigravitySystemPromptAppend bool
	SupportsAuthStatus                    bool
	SupportsLogout                        bool
	SupportsPromptImage                   bool
	SupportsPromptAudio                   bool
	SupportsPromptEmbeddedContext         bool
	SupportsMCPHTTP                       bool
	SupportsMCPSSE                        bool
}

type initializeACPResponse struct {
	ProtocolVersion int `json:"protocolVersion"`
	AgentInfo       struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"agentInfo"`
	AgentCapabilities struct {
		LoadSession        bool `json:"loadSession"`
		PromptCapabilities struct {
			Image           bool `json:"image"`
			Audio           bool `json:"audio"`
			EmbeddedContext bool `json:"embeddedContext"`
		} `json:"promptCapabilities"`
		McpCapabilities struct {
			HTTP bool `json:"http"`
			SSE  bool `json:"sse"`
		} `json:"mcpCapabilities"`
		SessionCapabilities struct {
			AdditionalDirectories json.RawMessage `json:"additionalDirectories"`
			List                  json.RawMessage `json:"list"`
			Delete                json.RawMessage `json:"delete"`
			Close                 json.RawMessage `json:"close"`
			Resume                json.RawMessage `json:"resume"`
			Title                 json.RawMessage `json:"title"`
			Options               json.RawMessage `json:"options"`
			Steer                 json.RawMessage `json:"steer"`
			SystemPrompt          json.RawMessage `json:"systemPrompt"`
		} `json:"sessionCapabilities"`
		Auth struct {
			Status json.RawMessage `json:"status"`
			Logout json.RawMessage `json:"logout"`
		} `json:"auth"`
		Meta struct {
			Antigravity struct {
				SystemPrompt struct {
					Append bool `json:"append"`
				} `json:"systemPrompt"`
			} `json:"antigravity"`
		} `json:"_meta"`
	} `json:"agentCapabilities"`
	AuthMethods []ACPAuthMethod `json:"authMethods"`
}

func (r initializeACPResponse) features() acpAgentFeatures {
	return acpAgentFeatures{
		AuthMethods:                           cloneACPAuthMethods(r.AuthMethods),
		SupportsLoadSession:                   r.AgentCapabilities.LoadSession,
		SupportsAdditionalDirectories:         acpCapabilityObjectAdvertised(r.AgentCapabilities.SessionCapabilities.AdditionalDirectories),
		SupportsSessionList:                   acpCapabilityObjectAdvertised(r.AgentCapabilities.SessionCapabilities.List),
		SupportsSessionDelete:                 acpCapabilityObjectAdvertised(r.AgentCapabilities.SessionCapabilities.Delete),
		SupportsSessionClose:                  acpCapabilityObjectAdvertised(r.AgentCapabilities.SessionCapabilities.Close),
		SupportsSessionResume:                 acpCapabilityObjectAdvertised(r.AgentCapabilities.SessionCapabilities.Resume),
		SupportsSessionTitle:                  acpCapabilityObjectAdvertised(r.AgentCapabilities.SessionCapabilities.Title),
		SupportsSessionOptions:                acpCapabilityObjectAdvertised(r.AgentCapabilities.SessionCapabilities.Options),
		SupportsSessionSteer:                  acpCapabilityObjectAdvertised(r.AgentCapabilities.SessionCapabilities.Steer),
		SupportsSessionSystemPrompt:           acpCapabilityObjectAdvertised(r.AgentCapabilities.SessionCapabilities.SystemPrompt),
		SupportsAntigravitySystemPromptAppend: r.AgentCapabilities.Meta.Antigravity.SystemPrompt.Append,
		SupportsAuthStatus:                    acpCapabilityObjectAdvertised(r.AgentCapabilities.Auth.Status),
		SupportsLogout:                        acpCapabilityObjectAdvertised(r.AgentCapabilities.Auth.Logout),
		SupportsPromptImage:                   r.AgentCapabilities.PromptCapabilities.Image,
		SupportsPromptAudio:                   r.AgentCapabilities.PromptCapabilities.Audio,
		SupportsPromptEmbeddedContext:         r.AgentCapabilities.PromptCapabilities.EmbeddedContext,
		SupportsMCPHTTP:                       r.AgentCapabilities.McpCapabilities.HTTP,
		SupportsMCPSSE:                        r.AgentCapabilities.McpCapabilities.SSE,
	}
}

func acpCapabilityObjectAdvertised(raw json.RawMessage) bool {
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return false
	}
	var capability map[string]json.RawMessage
	return json.Unmarshal(raw, &capability) == nil && capability != nil
}

func (c *controller) additionalDirectories(directories []string) []string {
	c.mu.RLock()
	supported := c.features.SupportsAdditionalDirectories
	c.mu.RUnlock()
	if !supported {
		return nil
	}
	return slices.Clone(directories)
}

func (c *controller) supportsSessionList() bool {
	c.mu.RLock()
	supported := c.features.SupportsSessionList
	c.mu.RUnlock()
	return supported
}

func (c *controller) supportsSessionResume() bool {
	c.mu.RLock()
	supported := c.features.SupportsSessionResume
	c.mu.RUnlock()
	return supported
}

func (c *controller) supportsLoadSession() bool {
	c.mu.RLock()
	supported := c.features.SupportsLoadSession
	c.mu.RUnlock()
	return supported
}

func (c *controller) supportsSessionDelete() bool {
	c.mu.RLock()
	supported := c.features.SupportsSessionDelete
	c.mu.RUnlock()
	return supported
}

func (c *controller) supportsSessionClose() bool {
	c.mu.RLock()
	supported := c.features.SupportsSessionClose
	c.mu.RUnlock()
	return supported
}

func (c *controller) supportsSessionTitle() bool {
	c.mu.RLock()
	supported := c.features.SupportsSessionTitle
	c.mu.RUnlock()
	return supported
}

func (c *controller) supportsSessionOptions() bool {
	c.mu.RLock()
	supported := c.features.SupportsSessionOptions
	c.mu.RUnlock()
	return supported
}

func (c *controller) supportsAuthStatus() bool {
	c.mu.RLock()
	supported := c.features.SupportsAuthStatus
	c.mu.RUnlock()
	return supported
}

func (c *controller) supportsLogout() bool {
	c.mu.RLock()
	supported := c.features.SupportsLogout
	c.mu.RUnlock()
	return supported
}

func acpConfigStringValue(value any) string {
	result, _ := value.(string)
	return strings.TrimSpace(result)
}

func preferredACPAuthMethod(profile ACPAgentProfile, methods []ACPAuthMethod) (ACPAuthMethod, bool) {
	if preferred := strings.TrimSpace(profile.PreferredAuthMethod); preferred != "" {
		for _, method := range methods {
			if strings.TrimSpace(method.ID) == preferred && method.normalizedType() == "agent" {
				return method, true
			}
		}
	}
	if len(methods) == 1 && strings.TrimSpace(methods[0].ID) != "" && methods[0].normalizedType() == "agent" {
		return methods[0], true
	}
	return ACPAuthMethod{}, false
}

type acpRPCClient interface {
	Call(context.Context, string, any, any) error
}

func createACPSession(
	ctx context.Context,
	client acpRPCClient,
	profile ACPAgentProfile,
	authMethods []ACPAuthMethod,
	params any,
	result any,
	onAuthenticating func(string),
) error {
	callNewSession := func() error {
		callCtx, cancel := context.WithTimeout(ctx, newSessionTimeout)
		defer cancel()
		return client.Call(callCtx, "session/new", params, result)
	}

	if err := callNewSession(); err != nil {
		var rpcErr *acpclient.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != acpErrorAuthRequired {
			return err
		}

		method, ok := preferredACPAuthMethod(profile, authMethods)
		if !ok {
			return err
		}
		if authErr := authenticateACPMethod(ctx, client, method, onAuthenticating); authErr != nil {
			return authErr
		}
		return callNewSession()
	}
	return nil
}

func promptACPWithReauthentication(
	ctx context.Context,
	client acpRPCClient,
	profile ACPAgentProfile,
	authMethods []ACPAuthMethod,
	params any,
	result any,
	onAuthenticating func(string),
) error {
	err := client.Call(ctx, "session/prompt", params, result)
	if err == nil || !isACPReauthenticationRequired(err) {
		return err
	}
	firstErr := err
	method, ok := preferredACPAuthMethod(profile, authMethods)
	if !ok {
		return firstErr
	}
	if authErr := authenticateACPMethod(ctx, client, method, onAuthenticating); authErr != nil {
		return authErr
	}
	return client.Call(ctx, "session/prompt", params, result)
}

func authenticateACPMethod(ctx context.Context, client acpRPCClient, method ACPAuthMethod, onAuthenticating func(string)) error {
	if onAuthenticating != nil {
		onAuthenticating(method.Name)
	}
	authCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if err := client.Call(authCtx, "authenticate", map[string]any{"methodId": method.ID}, &struct{}{}); err != nil {
		name := strings.TrimSpace(method.Name)
		if name == "" {
			name = method.ID
		}
		return fmt.Errorf("authenticate with %s: %w", name, err)
	}
	return nil
}

func isACPReauthenticationRequired(err error) bool {
	var rpcErr *acpclient.RPCError
	if !errors.As(err, &rpcErr) {
		return false
	}
	var data struct {
		Details string `json:"details"`
		Message string `json:"message"`
	}
	if len(rpcErr.Data) > 0 {
		_ = json.Unmarshal(rpcErr.Data, &data)
	}
	detail := strings.ToLower(strings.TrimSpace(rpcErr.Message + " " + data.Details + " " + data.Message))
	if rpcErr.Code == acpErrorAuthRequired {
		return strings.Contains(detail, "authentication") || strings.Contains(detail, "credential") ||
			strings.Contains(detail, "re-auth") || strings.Contains(detail, "reauth")
	}
	if rpcErr.Code != -32603 {
		return false
	}
	return strings.Contains(detail, "re-auth") || strings.Contains(detail, "reauth") ||
		strings.Contains(detail, "authentication expired") || strings.Contains(detail, "token expired") ||
		strings.Contains(detail, "credential expired")
}
