// Package acp implements the Agent Client Protocol (ACP) v1 specification.
package acp

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

const ProtocolVersion = 1

const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
	// CodeAuthRequired is the ACP error code for a request that requires
	// authentication first.
	CodeAuthRequired = -32000
	// CodeResourceNotFound is the ACP error code for a missing resource, such
	// as an unknown sessionId. (-32000 is ACP's "Authentication required"
	// code and must not be used as a generic server error.)
	CodeResourceNotFound = -32002
	// CodeRequestCancelled is the ACP error code answering a request that was
	// abandoned through $/cancel_request.
	CodeRequestCancelled = -32800
)

type RPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type RPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// MarshalJSON emits a JSON-RPC 2.0 response shape: id is always present
// (null when the request id could not be determined, e.g. parse errors), and
// a response carries exactly one of result (null for empty successes) or
// error — never neither (which omitempty produced for nil results and parse
// errors).
func (r RPCResponse) MarshalJSON() ([]byte, error) {
	id := r.ID
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	jsonrpc := r.JSONRPC
	if jsonrpc == "" {
		jsonrpc = "2.0"
	}
	if r.Error != nil {
		return json.Marshal(struct {
			JSONRPC string    `json:"jsonrpc"`
			ID      any       `json:"id"`
			Error   *RPCError `json:"error"`
		}{JSONRPC: jsonrpc, ID: id, Error: r.Error})
	}
	return json.Marshal(struct {
		JSONRPC string `json:"jsonrpc"`
		ID      any    `json:"id"`
		Result  any    `json:"result"`
	}{JSONRPC: jsonrpc, ID: id, Result: r.Result})
}

type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type RPCNotification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type ImplementationInfo struct {
	MetaCarrier
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version,omitempty"`
}

type ClientCapabilities struct {
	MetaCarrier
	FS          *ClientFSCapabilities      `json:"fs,omitempty"`
	Terminal    bool                       `json:"terminal,omitempty"`
	Session     *ClientSessionCapabilities `json:"session,omitempty"`
	Subagents   *SubagentCapabilities      `json:"subagents,omitempty"`
	Plan        *PlanCapabilities          `json:"plan,omitempty"`
	Auth        *AuthCapabilities          `json:"auth,omitempty"`
	Elicitation *ElicitationCapabilities   `json:"elicitation,omitempty"`
}

// AuthCapabilities describes client-side authentication method support.
type AuthCapabilities struct {
	MetaCarrier
	Terminal bool `json:"terminal,omitempty"`
}

// ClientSessionCapabilities describes optional client session extensions.
type ClientSessionCapabilities struct {
	MetaCarrier
	Compaction    *CompactionCapabilities           `json:"compaction,omitempty"`
	ConfigOptions *SessionConfigOptionsCapabilities `json:"configOptions,omitempty"`
	Notices       *NoticeCapabilities               `json:"notices,omitempty"`
}

type CompactionCapabilities struct {
	MetaCarrier
}

type NoticeCapabilities struct {
	MetaCarrier
}

type SessionConfigOptionsCapabilities struct {
	MetaCarrier
	Boolean *BooleanConfigOptionCapabilities `json:"boolean,omitempty"`
}

type BooleanConfigOptionCapabilities struct {
	MetaCarrier
}

// PlanCapabilities marks support for plan_update and plan_removed updates.
type PlanCapabilities struct {
	MetaCarrier
}

// AgentAuthCapabilities advertises agent authentication extensions.
type AgentAuthCapabilities struct {
	MetaCarrier
	Status *AuthStatusCapabilities `json:"status,omitempty"`
	Logout *LogoutCapabilities     `json:"logout,omitempty"`
}

type AuthStatusCapabilities struct {
	MetaCarrier
}

type LogoutCapabilities struct {
	MetaCarrier
}

// SubagentCapabilities marks that the client understands standard
// subagent_update notifications. Supplying {} advertises support; omitted or
// null means unsupported and the agent must not send subagent updates.
type SubagentCapabilities struct {
	MetaCarrier
}

type ElicitationCapabilities struct {
	MetaCarrier
	Form *ElicitationFormCapabilities `json:"form,omitempty"`
	URL  *ElicitationUrlCapabilities  `json:"url,omitempty"`
}

type ElicitationFormCapabilities struct {
	MetaCarrier
}

type ElicitationUrlCapabilities struct {
	MetaCarrier
}

type ClientFSCapabilities struct {
	MetaCarrier
	ReadTextFile  bool `json:"readTextFile,omitempty"`
	WriteTextFile bool `json:"writeTextFile,omitempty"`
}

type AgentCapabilities struct {
	MetaCarrier
	LoadSession         bool                   `json:"loadSession"`
	PromptCapabilities  PromptCapabilities     `json:"promptCapabilities"`
	SessionCapabilities SessionCapabilities    `json:"sessionCapabilities"`
	MCPCapabilities     MCPCapabilities        `json:"mcpCapabilities,omitempty"`
	Auth                *AgentAuthCapabilities `json:"auth,omitempty"`
}

type PromptCapabilities struct {
	MetaCarrier
	Image           bool `json:"image"`
	Audio           bool `json:"audio"`
	EmbeddedContext bool `json:"embeddedContext"`
}

type SessionCapabilities struct {
	MetaCarrier
	List                  *struct{}                        `json:"list,omitempty"`
	Resume                *struct{}                        `json:"resume,omitempty"`
	Delete                *struct{}                        `json:"delete,omitempty"`
	Close                 *struct{}                        `json:"close,omitempty"`
	AdditionalDirectories *struct{}                        `json:"additionalDirectories,omitempty"`
	SystemPrompt          *SessionSystemPromptCapabilities `json:"systemPrompt,omitempty"`
	Options               *SessionOptionsCapabilities      `json:"options,omitempty"`
	Title                 *SessionTitleCapabilities        `json:"title,omitempty"`
}

type SessionSystemPromptCapabilities struct {
	MetaCarrier
}

type SessionOptionsCapabilities struct {
	MetaCarrier
}

type SessionTitleCapabilities struct {
	MetaCarrier
}

type MCPCapabilities struct {
	MetaCarrier
	HTTP bool `json:"http,omitempty"`
	SSE  bool `json:"sse,omitempty"`
}

type InitializeParams struct {
	MetaCarrier
	ProtocolVersion    int                 `json:"protocolVersion"`
	ClientCapabilities ClientCapabilities  `json:"clientCapabilities,omitempty"`
	ClientInfo         *ImplementationInfo `json:"clientInfo,omitempty"`
}

type InitializeResult struct {
	MetaCarrier
	ProtocolVersion   int                `json:"protocolVersion"`
	AgentCapabilities AgentCapabilities  `json:"agentCapabilities"`
	AgentInfo         ImplementationInfo `json:"agentInfo"`
	AuthMethods       []AuthMethod       `json:"authMethods"`
}

// EnvVariable is one environment variable entry in the ACP schema
// (McpServerStdio.env items are {"name":...,"value":...} objects).
type EnvVariable struct {
	MetaCarrier
	Name  string `json:"name"`
	Value string `json:"value"`
}

type MCPServerConfig struct {
	MetaCarrier
	// Type is the ACP transport discriminator ("stdio"); empty is treated as
	// stdio for compatibility. HTTP/SSE transports are not implemented.
	Type    string   `json:"type,omitempty"`
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	// Env holds internal KEY=value entries; the wire format is an array of
	// EnvVariable objects per the pinned ACP schema.
	Env []string `json:"env,omitempty"`
}

func (c MCPServerConfig) MarshalJSON() ([]byte, error) {
	kind := strings.TrimSpace(c.Type)
	args := c.Args
	if args == nil {
		args = []string{}
	}
	env := make([]EnvVariable, 0, len(c.Env))
	for _, entry := range c.Env {
		name, value, _ := strings.Cut(entry, "=")
		env = append(env, EnvVariable{Name: name, Value: value})
	}
	return json.Marshal(struct {
		Meta    Meta          `json:"_meta,omitempty"`
		Type    string        `json:"type,omitempty"`
		Name    string        `json:"name"`
		Command string        `json:"command"`
		Args    []string      `json:"args"`
		Env     []EnvVariable `json:"env"`
	}{Meta: c.Meta, Type: kind, Name: c.Name, Command: c.Command, Args: args, Env: env})
}

func (c *MCPServerConfig) UnmarshalJSON(data []byte) error {
	var wire struct {
		Meta    Meta            `json:"_meta,omitempty"`
		Type    string          `json:"type,omitempty"`
		Name    string          `json:"name"`
		Command string          `json:"command"`
		Args    []string        `json:"args,omitempty"`
		Env     json.RawMessage `json:"env,omitempty"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	env, err := decodeMCPEnv(wire.Env)
	if err != nil {
		return err
	}
	*c = MCPServerConfig{MetaCarrier: MetaCarrier{Meta: wire.Meta}, Type: wire.Type, Name: wire.Name, Command: wire.Command, Args: wire.Args, Env: env}
	return nil
}

func decodeMCPEnv(raw json.RawMessage) ([]string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var vars []EnvVariable
	if err := json.Unmarshal(raw, &vars); err == nil {
		out := make([]string, 0, len(vars))
		for i, variable := range vars {
			if strings.TrimSpace(variable.Name) == "" {
				return nil, fmt.Errorf("env[%d] name is required", i)
			}
			out = append(out, variable.Name+"="+variable.Value)
		}
		return out, nil
	}
	// Plain KEY=value strings remain accepted for backward compatibility.
	var entries []string
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("env must be an array of {name,value} objects")
	}
	return entries, nil
}

func validateMCPServerConfigs(configs []MCPServerConfig) error {
	seen := make(map[string]struct{}, len(configs))
	for i, config := range configs {
		name := strings.TrimSpace(config.Name)
		if name == "" || name != config.Name {
			return fmt.Errorf("MCP server %d name must be non-empty and trimmed", i)
		}
		if kind := strings.TrimSpace(config.Type); kind != "" && kind != "stdio" {
			return fmt.Errorf("MCP server %q type %q is not supported (stdio transport only)", name, kind)
		}
		command := strings.TrimSpace(config.Command)
		if command == "" || command != config.Command {
			return fmt.Errorf("MCP server %q command must be non-empty and trimmed", name)
		}
		for j, entry := range config.Env {
			key, _, ok := strings.Cut(entry, "=")
			if !ok || strings.TrimSpace(key) == "" {
				return fmt.Errorf("MCP server %q env[%d] must be KEY=value", name, j)
			}
		}
		if _, exists := seen[name]; exists {
			return fmt.Errorf("duplicate MCP server %q", name)
		}
		seen[name] = struct{}{}
	}
	return nil
}

func cloneMCPServerConfigs(configs []MCPServerConfig) []MCPServerConfig {
	out := make([]MCPServerConfig, len(configs))
	for i, config := range configs {
		out[i] = config
		out[i].Args = append([]string(nil), config.Args...)
		out[i].Env = append([]string(nil), config.Env...)
		out[i].Meta = cloneMeta(config.Meta)
	}
	return out
}

func sameMCPServerConfigs(left, right []MCPServerConfig) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i].Type != right[i].Type || left[i].Name != right[i].Name || left[i].Command != right[i].Command ||
			!slices.Equal(left[i].Args, right[i].Args) || !slices.Equal(left[i].Env, right[i].Env) {
			return false
		}
	}
	return true
}

type SystemPrompt struct {
	MetaCarrier
	Mode    string         `json:"mode"`
	Content []ContentBlock `json:"content"`
}

type InitialSessionConfigOption struct {
	MetaCarrier
	ConfigID string          `json:"configId"`
	Type     string          `json:"type,omitempty"`
	Value    json.RawMessage `json:"value"`
}

type SessionNewParams struct {
	MetaCarrier
	Cwd                   string                       `json:"cwd"`
	AdditionalDirectories []string                     `json:"additionalDirectories,omitempty"`
	MCPServers            []MCPServerConfig            `json:"mcpServers"`
	SystemPrompt          *SystemPrompt                `json:"systemPrompt,omitempty"`
	ConfigOptions         []InitialSessionConfigOption `json:"configOptions,omitempty"`
}

func (p SessionNewParams) MarshalJSON() ([]byte, error) {
	servers := p.MCPServers
	if servers == nil {
		servers = []MCPServerConfig{}
	}
	return json.Marshal(struct {
		MetaCarrier
		Cwd                   string                       `json:"cwd"`
		AdditionalDirectories []string                     `json:"additionalDirectories,omitempty"`
		MCPServers            []MCPServerConfig            `json:"mcpServers"`
		SystemPrompt          *SystemPrompt                `json:"systemPrompt,omitempty"`
		ConfigOptions         []InitialSessionConfigOption `json:"configOptions,omitempty"`
	}{MetaCarrier: p.MetaCarrier, Cwd: p.Cwd, AdditionalDirectories: p.AdditionalDirectories, MCPServers: servers, SystemPrompt: p.SystemPrompt, ConfigOptions: p.ConfigOptions})
}

type SessionNewResult struct {
	MetaCarrier
	SessionID     string                `json:"sessionId"`
	Modes         *SessionModeState     `json:"modes,omitempty"`
	ConfigOptions []SessionConfigOption `json:"configOptions,omitempty"`
}

// PlanEntry is one task in the ACP execution plan.
type PlanEntry struct {
	MetaCarrier
	Content  string `json:"content"`
	Priority string `json:"priority"`
	Status   string `json:"status"`
}

type SessionOptionsParams struct {
	MetaCarrier
	Cwd                   string   `json:"cwd"`
	AdditionalDirectories []string `json:"additionalDirectories,omitempty"`
	SessionID             string   `json:"sessionId,omitempty"`
}

type SessionOptionsResult struct {
	MetaCarrier
	Modes         *SessionModeState     `json:"modes,omitempty"`
	ConfigOptions []SessionConfigOption `json:"configOptions,omitempty"`
}

type SessionLoadParams struct {
	MetaCarrier
	SessionID             string                       `json:"sessionId"`
	Cwd                   string                       `json:"cwd"`
	AdditionalDirectories []string                     `json:"additionalDirectories,omitempty"`
	MCPServers            []MCPServerConfig            `json:"mcpServers"`
	SystemPrompt          *SystemPrompt                `json:"systemPrompt,omitempty"`
	ConfigOptions         []InitialSessionConfigOption `json:"configOptions,omitempty"`
}

func marshalSessionOpenParams(meta MetaCarrier, sessionID, cwd string, additionalDirs []string, servers []MCPServerConfig, systemPrompt *SystemPrompt, configOptions []InitialSessionConfigOption, omitEmptyMCP bool) ([]byte, error) {
	if !omitEmptyMCP && servers == nil {
		servers = []MCPServerConfig{}
	}
	if omitEmptyMCP {
		return json.Marshal(struct {
			MetaCarrier
			SessionID             string                       `json:"sessionId"`
			Cwd                   string                       `json:"cwd"`
			AdditionalDirectories []string                     `json:"additionalDirectories,omitempty"`
			MCPServers            []MCPServerConfig            `json:"mcpServers,omitempty"`
			SystemPrompt          *SystemPrompt                `json:"systemPrompt,omitempty"`
			ConfigOptions         []InitialSessionConfigOption `json:"configOptions,omitempty"`
		}{MetaCarrier: meta, SessionID: sessionID, Cwd: cwd, AdditionalDirectories: additionalDirs, MCPServers: servers, SystemPrompt: systemPrompt, ConfigOptions: configOptions})
	}
	return json.Marshal(struct {
		MetaCarrier
		SessionID             string                       `json:"sessionId"`
		Cwd                   string                       `json:"cwd"`
		AdditionalDirectories []string                     `json:"additionalDirectories,omitempty"`
		MCPServers            []MCPServerConfig            `json:"mcpServers"`
		SystemPrompt          *SystemPrompt                `json:"systemPrompt,omitempty"`
		ConfigOptions         []InitialSessionConfigOption `json:"configOptions,omitempty"`
	}{MetaCarrier: meta, SessionID: sessionID, Cwd: cwd, AdditionalDirectories: additionalDirs, MCPServers: servers, SystemPrompt: systemPrompt, ConfigOptions: configOptions})
}

func (p SessionLoadParams) MarshalJSON() ([]byte, error) {
	return marshalSessionOpenParams(p.MetaCarrier, p.SessionID, p.Cwd, p.AdditionalDirectories, p.MCPServers, p.SystemPrompt, p.ConfigOptions, false)
}

type SessionLoadResult struct {
	MetaCarrier
	Modes         *SessionModeState     `json:"modes,omitempty"`
	ConfigOptions []SessionConfigOption `json:"configOptions,omitempty"`
}

type SessionResumeParams struct {
	MetaCarrier
	SessionID             string                       `json:"sessionId"`
	Cwd                   string                       `json:"cwd"`
	AdditionalDirectories []string                     `json:"additionalDirectories,omitempty"`
	MCPServers            []MCPServerConfig            `json:"mcpServers,omitempty"`
	SystemPrompt          *SystemPrompt                `json:"systemPrompt,omitempty"`
	ConfigOptions         []InitialSessionConfigOption `json:"configOptions,omitempty"`
}

func (p SessionResumeParams) MarshalJSON() ([]byte, error) {
	return marshalSessionOpenParams(p.MetaCarrier, p.SessionID, p.Cwd, p.AdditionalDirectories, p.MCPServers, p.SystemPrompt, p.ConfigOptions, true)
}

type SessionResumeResult struct {
	MetaCarrier
	Modes         *SessionModeState     `json:"modes,omitempty"`
	ConfigOptions []SessionConfigOption `json:"configOptions,omitempty"`
}

type SessionSetModeParams struct {
	MetaCarrier
	SessionID string `json:"sessionId"`
	ModeID    string `json:"modeId"`
}

type SessionCancelParams struct {
	MetaCarrier
	SessionID string `json:"sessionId"`
}

type SessionCloseParams struct {
	MetaCarrier
	SessionID string `json:"sessionId"`
}

type SessionListParams struct {
	MetaCarrier
	Cwd    string `json:"cwd,omitempty"`
	Cursor string `json:"cursor,omitempty"`
}

type SessionInfo struct {
	MetaCarrier
	SessionID             string   `json:"sessionId"`
	Cwd                   string   `json:"cwd"`
	AdditionalDirectories []string `json:"additionalDirectories,omitempty"`
	Title                 string   `json:"title,omitempty"`
	UpdatedAt             string   `json:"updatedAt,omitempty"`
	WorkspaceKey          string   `json:"workspaceKey,omitempty"`
	WorkspaceName         string   `json:"workspaceName,omitempty"`
}

type SessionListResult struct {
	MetaCarrier
	Sessions   []SessionInfo `json:"sessions"`
	NextCursor string        `json:"nextCursor,omitempty"`
}

type SessionSetTitleParams struct {
	MetaCarrier
	SessionID string `json:"sessionId"`
	Title     string `json:"title"`
}

type SessionSetTitleResult struct {
	MetaCarrier
	Title string `json:"title"`
}

type SessionDeleteParams struct {
	MetaCarrier
	SessionID string `json:"sessionId"`
}

type BlockType string

const (
	BlockTypeText         BlockType = "text"
	BlockTypeImage        BlockType = "image"
	BlockTypeResource     BlockType = "resource"
	BlockTypeResourceLink BlockType = "resource_link"
	BlockTypeAudio        BlockType = "audio"
)

type ContentBlock struct {
	MetaCarrier
	Type     BlockType             `json:"type"`
	Text     string                `json:"text,omitempty"`
	MIMEType string                `json:"mimeType,omitempty"`
	Data     string                `json:"data,omitempty"`
	URI      string                `json:"uri,omitempty"`
	Name     string                `json:"name,omitempty"`
	Resource *EmbeddedTextResource `json:"resource,omitempty"`
}

type EmbeddedTextResource struct {
	MetaCarrier
	URI      string `json:"uri"`
	MIMEType string `json:"mimeType,omitempty"`
	Text     string `json:"text,omitempty"`
	Blob     string `json:"blob,omitempty"`
}

type SessionPromptParams struct {
	MetaCarrier
	SessionID string         `json:"sessionId"`
	Prompt    []ContentBlock `json:"prompt"`
}

type StopReason string

const (
	StopReasonEndTurn         StopReason = "end_turn"
	StopReasonCancelled       StopReason = "cancelled"
	StopReasonMaxTokens       StopReason = "max_tokens"
	StopReasonMaxTurnRequests StopReason = "max_turn_requests"
	StopReasonRefusal         StopReason = "refusal"
)

type SessionPromptResult struct {
	MetaCarrier
	StopReason StopReason `json:"stopReason"`
}

type ToolKind string

const (
	ToolKindRead       ToolKind = "read"
	ToolKindEdit       ToolKind = "edit"
	ToolKindDelete     ToolKind = "delete"
	ToolKindMove       ToolKind = "move"
	ToolKindSearch     ToolKind = "search"
	ToolKindExecute    ToolKind = "execute"
	ToolKindThink      ToolKind = "think"
	ToolKindFetch      ToolKind = "fetch"
	ToolKindSwitchMode ToolKind = "switch_mode"
	ToolKindOther      ToolKind = "other"
)

type ToolCallStatus string

const (
	ToolCallStatusPending    ToolCallStatus = "pending"
	ToolCallStatusInProgress ToolCallStatus = "in_progress"
	ToolCallStatusCompleted  ToolCallStatus = "completed"
	ToolCallStatusFailed     ToolCallStatus = "failed"
)

type ToolCallLocation struct {
	MetaCarrier
	Path string `json:"path"`
	Line int    `json:"line,omitempty"`
}

type SessionMode struct {
	MetaCarrier
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type SessionModeState struct {
	MetaCarrier
	CurrentModeID  string        `json:"currentModeId"`
	AvailableModes []SessionMode `json:"availableModes"`
}

type AvailableCommand struct {
	MetaCarrier
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Input       *AvailableCommandInput `json:"input,omitempty"`
}

type AvailableCommandInput struct {
	MetaCarrier
	Hint string `json:"hint"`
}

type PermissionOptionKind string

const (
	PermissionOptionAllowOnce    PermissionOptionKind = "allow_once"
	PermissionOptionAllowAlways  PermissionOptionKind = "allow_always"
	PermissionOptionRejectOnce   PermissionOptionKind = "reject_once"
	PermissionOptionRejectAlways PermissionOptionKind = "reject_always"
)

type PermissionOption struct {
	MetaCarrier
	OptionID string               `json:"optionId"`
	Name     string               `json:"name"`
	Kind     PermissionOptionKind `json:"kind"`
}

type RequestPermissionParams struct {
	MetaCarrier
	SessionID string             `json:"sessionId"`
	ToolCall  map[string]any     `json:"toolCall"`
	Options   []PermissionOption `json:"options"`
}

type RequestPermissionResult struct {
	MetaCarrier
	Outcome struct {
		Outcome  string `json:"outcome"`
		OptionID string `json:"optionId,omitempty"`
	} `json:"outcome"`
}

type CreateElicitationRequest struct {
	MetaCarrier
	Message         string             `json:"message"`
	Mode            string             `json:"mode"`
	SessionID       string             `json:"sessionId,omitempty"`
	ToolCallID      string             `json:"toolCallId,omitempty"`
	ElicitationID   string             `json:"elicitationId,omitempty"`
	URL             string             `json:"url,omitempty"`
	RequestedSchema *ElicitationSchema `json:"requestedSchema,omitempty"`
}

type ElicitationSchema struct {
	MetaCarrier
	Type        string                               `json:"type"`
	Title       string                               `json:"title,omitempty"`
	Description string                               `json:"description,omitempty"`
	Properties  map[string]ElicitationPropertySchema `json:"properties"`
	Required    []string                             `json:"required,omitempty"`
}

type ElicitationPropertySchema struct {
	Type        string            `json:"type"`
	Title       string            `json:"title,omitempty"`
	Description string            `json:"description,omitempty"`
	Default     any               `json:"default,omitempty"`
	Enum        []string          `json:"enum,omitempty"`
	Items       *MultiSelectItems `json:"items,omitempty"`
}

type MultiSelectItems struct {
	Type  string       `json:"type,omitempty"`
	Enum  []string     `json:"enum,omitempty"`
	AnyOf []EnumOption `json:"anyOf,omitempty"`
}

type EnumOption struct {
	MetaCarrier
	Const       string `json:"const"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

type CreateElicitationResponse struct {
	MetaCarrier
	Action  string         `json:"action"`
	Content map[string]any `json:"content,omitempty"`
}

// AuthMethod describes one authentication method advertised by the Agent.
type AuthMethod struct {
	MetaCarrier
	Type        string            `json:"type,omitempty"`
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Args        []string          `json:"args,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
}

type AuthenticateParams struct {
	MetaCarrier
	MethodID string `json:"methodId"`
}

type AuthAccount struct {
	MetaCarrier
	Label        string `json:"label"`
	Description  string `json:"description,omitempty"`
	Active       *bool  `json:"active,omitempty"`
	Name         string `json:"name,omitempty"`
	Email        string `json:"email,omitempty"`
	Organization string `json:"organization,omitempty"`
}

type AuthStatusResult struct {
	MetaCarrier
	State    string        `json:"state"`
	Accounts []AuthAccount `json:"accounts,omitempty"`
}

// Client file system reverse request DTOs.
type ReadTextFileParams struct {
	MetaCarrier
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
	Line      *int   `json:"line,omitempty"`
	Limit     *int   `json:"limit,omitempty"`
}

type ReadTextFileResult struct {
	MetaCarrier
	Content string `json:"content"`
}

type WriteTextFileParams struct {
	MetaCarrier
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
	Content   string `json:"content"`
}

type WriteTextFileResult struct {
	MetaCarrier
}

// Client terminal reverse request DTOs.
type CreateTerminalParams struct {
	MetaCarrier
	SessionID       string        `json:"sessionId"`
	Command         string        `json:"command"`
	Args            []string      `json:"args,omitempty"`
	Env             []EnvVariable `json:"env,omitempty"`
	Cwd             string        `json:"cwd,omitempty"`
	OutputByteLimit *uint64       `json:"outputByteLimit,omitempty"`
}

type CreateTerminalResult struct {
	MetaCarrier
	TerminalID string `json:"terminalId"`
}

type TerminalRefParams struct {
	MetaCarrier
	SessionID  string `json:"sessionId"`
	TerminalID string `json:"terminalId"`
}

type TerminalOutputResult struct {
	MetaCarrier
	Output     string              `json:"output"`
	Truncated  bool                `json:"truncated"`
	ExitStatus *TerminalExitStatus `json:"exitStatus,omitempty"`
}

type TerminalExitStatus struct {
	MetaCarrier
	ExitCode *uint32 `json:"exitCode,omitempty"`
	Signal   string  `json:"signal,omitempty"`
}

type WaitForTerminalExitResult struct {
	MetaCarrier
	ExitCode *uint32 `json:"exitCode,omitempty"`
	Signal   string  `json:"signal,omitempty"`
}
