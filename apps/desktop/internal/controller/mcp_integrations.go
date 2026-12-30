//go:build desktop_mygo

package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

func (c *controller) loadMCPIntegrations() {
	if !c.mcpIntegrations.Available() {
		return
	}
	ctx := c.context()
	items, err := c.mcpIntegrations.Load(ctx)
	if err != nil {
		c.mcpError = compactError(err)
		c.status = "MCP settings unavailable · " + c.mcpError
		c.revision++
		return
	}
	c.mcpError = ""
	desktopstate.Apply(&c.state, desktopstate.Event{
		Kind:         desktopstate.EventIntegrationsReplaced,
		Integrations: desktopMCPIntegrations(items),
	})
}

func (c *controller) SaveMCPIntegration(name, command, argsJSON, envJSON string) error {
	name = strings.TrimSpace(name)
	command = strings.TrimSpace(command)
	if name == "" || command == "" {
		msg := "MCP integration requires name and command"
		c.setMCPStatus(msg)
		return errors.New(msg)
	}
	args, err := parseMCPStringList(argsJSON)
	if err != nil {
		msg := "Invalid MCP args · " + compactError(err)
		c.setMCPStatus(msg)
		return errors.New(msg)
	}
	env, err := parseMCPEnvironmentKeys(envJSON)
	if err != nil {
		msg := "Invalid MCP env · " + compactError(err)
		c.setMCPStatus(msg)
		return errors.New(msg)
	}

	next, err := upsertMCPIntegration(c.Snapshot().State.Integrations, desktopstate.MCPIntegrationState{
		Name: name, Command: command, Args: args, Env: env,
	})
	if err != nil {
		msg := "Invalid MCP integration · " + compactError(err)
		c.setMCPStatus(msg)
		return errors.New(msg)
	}
	return c.persistMCPIntegrations(next, "MCP integration saved · env values resolve at runtime")
}

func (c *controller) RemoveMCPIntegration(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		msg := "Enter an MCP integration name to remove"
		c.setMCPStatus(msg)
		return errors.New(msg)
	}
	items := cloneDesktopMCPIntegrations(c.Snapshot().State.Integrations)
	next := make([]desktopstate.MCPIntegrationState, 0, len(items))
	found := false
	for _, item := range items {
		if item.Name == name {
			found = true
			continue
		}
		next = append(next, item)
	}
	if !found {
		msg := "MCP integration not found · " + name
		c.setMCPStatus(msg)
		return errors.New(msg)
	}
	return c.persistMCPIntegrations(next, "MCP integration removed · reconnect to apply")
}

func (c *controller) persistMCPIntegrations(items []desktopstate.MCPIntegrationState, successStatus string) error {
	c.mu.Lock()
	if c.mcpMutation {
		c.mu.Unlock()
		msg := "MCP settings update already in progress"
		c.setMCPStatus(msg)
		return errors.New(msg)
	}
	if !c.mcpIntegrations.Available() {
		c.mu.Unlock()
		msg := "MCP settings repository is unavailable"
		c.setMCPStatus(msg)
		return errors.New(msg)
	}
	c.mcpMutation = true
	c.status = "Saving MCP settings…"
	c.revision++
	c.mu.Unlock()
	c.notify()

	c.spawn(func() {
		ctx := c.context()
		err := c.mcpIntegrations.Save(ctx, appMCPIntegrations(items))
		c.mu.Lock()
		c.mcpMutation = false
		if err != nil {
			c.mcpError = compactError(err)
			c.status = "MCP settings save failed · " + c.mcpError
		} else {
			c.mcpError = ""
			desktopstate.Apply(&c.state, desktopstate.Event{
				Kind:         desktopstate.EventIntegrationsReplaced,
				Integrations: cloneDesktopMCPIntegrations(items),
			})
			c.status = successStatus
		}
		c.revision++
		c.mu.Unlock()
		c.notify()
	})
	return nil
}

func (c *controller) ReconnectMCP() {
	c.mu.Lock()
	if c.mcpReconnect {
		c.mu.Unlock()
		return
	}
	if c.mcpMutation {
		c.mu.Unlock()
		c.setMCPStatus("Wait for MCP settings to finish saving")
		return
	}
	for _, session := range c.state.Sessions {
		if SessionBusy(session.Status) {
			c.mu.Unlock()
			c.setMCPStatus("Cannot reconnect ACP while a session is active")
			return
		}
	}
	client := c.client
	if client == nil {
		c.mu.Unlock()
		c.setMCPStatus("MCP integrations saved · waiting for ACP")
		return
	}
	clients := []agentTransport{client}
	c.mcpReconnect = true
	c.status = "Reconnecting ACP with MCP integrations…"
	c.revision++
	c.mu.Unlock()
	c.notify()

	c.spawn(func() {
		for _, client := range clients {
			_ = client.Close()
		}
	})
}

func (c *controller) setMCPStatus(status string) {
	c.setStatus(status)
}

func (c *controller) mcpSessionParams(sessionID, workspace string, additionalDirectories []string) map[string]any {
	return c.mcpSessionParamsWithServers(sessionID, workspace, additionalDirectories, c.mcpServersPayload())
}

func (c *controller) mcpSessionParamsWithServers(sessionID, workspace string, additionalDirectories []string, servers []map[string]any) map[string]any {
	params := map[string]any{
		"sessionId":  sessionID,
		"cwd":        workspace,
		"mcpServers": []map[string]any{},
	}
	if len(additionalDirectories) > 0 {
		params["additionalDirectories"] = append([]string(nil), additionalDirectories...)
	}
	if len(servers) > 0 {
		params["mcpServers"] = servers
	}
	return params
}

func (c *controller) mcpNewSessionParams(workspace string, additionalDirectories []string) map[string]any {
	params := map[string]any{
		"cwd":        workspace,
		"mcpServers": []map[string]any{},
	}
	// docs/desktop.md promises the primary folder as cwd and the remaining
	// project folders as additionalDirectories for new sessions too. Dropping
	// them here silently narrows what the session is authorized to touch.
	if len(additionalDirectories) > 0 {
		params["additionalDirectories"] = append([]string(nil), additionalDirectories...)
	}
	if servers := c.mcpServersPayload(); len(servers) > 0 {
		params["mcpServers"] = servers
	}
	return params
}

func (c *controller) mcpServersPayload() []map[string]any {
	c.mu.RLock()
	items := cloneDesktopMCPIntegrations(c.state.Integrations)
	c.mu.RUnlock()
	return buildMCPServersPayload(items, os.LookupEnv)
}

func buildMCPServersPayload(items []desktopstate.MCPIntegrationState, lookup func(string) (string, bool)) []map[string]any {
	if len(items) == 0 {
		return nil
	}
	servers := make([]map[string]any, 0, len(items))
	for _, item := range items {
		// Emit the pinned ACP McpServer stdio shape: explicit type, and always
		// present args/env arrays; env entries are {"name","value"} objects
		// (never bare KEY=value strings).
		args := append([]string{}, item.Args...)
		env := make([]map[string]string, 0)
		for _, entry := range resolveMCPEnvironment(item.Env, lookup) {
			name, value, _ := strings.Cut(entry, "=")
			env = append(env, map[string]string{"name": name, "value": value})
		}
		servers = append(servers, map[string]any{
			"type":    "stdio",
			"name":    item.Name,
			"command": item.Command,
			"args":    args,
			"env":     env,
		})
	}
	return servers
}

func parseMCPStringList(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if strings.HasPrefix(raw, "[") {
		var values []string
		if err := json.Unmarshal([]byte(raw), &values); err != nil {
			return nil, fmt.Errorf("expected a JSON string array: %w", err)
		}
		return trimMCPStringList(values), nil
	}
	return parseSmartArguments(raw)
}

func parseSmartArguments(raw string) ([]string, error) {
	var args []string
	var current strings.Builder
	inDouble := false
	inSingle := false
	escaped := false

	for _, r := range raw {
		if escaped {
			current.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && !inSingle {
			escaped = true
			continue
		}
		if r == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if r == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if (r == ' ' || r == '\t' || r == '\n' || r == '\r') && !inDouble && !inSingle {
			if current.Len() > 0 {
				args = append(args, current.String())
				current.Reset()
			}
			continue
		}
		current.WriteRune(r)
	}
	if inDouble || inSingle {
		return nil, fmt.Errorf("unclosed quote in arguments")
	}
	if current.Len() > 0 {
		args = append(args, current.String())
	}
	return trimMCPStringList(args), nil
}

func parseMCPEnvironmentKeys(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var values []string
	if strings.HasPrefix(raw, "[") {
		var err error
		values, err = parseMCPStringList(raw)
		if err != nil {
			return nil, err
		}
	} else {
		tokens := strings.FieldsFunc(raw, func(r rune) bool {
			return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == ','
		})
		values = trimMCPStringList(tokens)
	}
	for _, value := range values {
		if strings.Contains(value, "=") {
			key := strings.TrimSpace(strings.SplitN(value, "=", 2)[0])
			return nil, fmt.Errorf("environment values are not stored; set %q in the Protonman process environment and enter only its variable name", key)
		}
	}
	return normalizeMCPEnvironmentKeys(values)
}

func normalizeMCPIntegrations(items []desktopstate.MCPIntegrationState) ([]desktopstate.MCPIntegrationState, error) {
	seen := make(map[string]struct{}, len(items))
	normalized := make([]desktopstate.MCPIntegrationState, 0, len(items))
	for _, item := range items {
		item.Name = strings.TrimSpace(item.Name)
		item.Command = strings.TrimSpace(item.Command)
		if item.Name == "" || item.Command == "" {
			return nil, fmt.Errorf("integration name and command must be non-empty")
		}
		if _, exists := seen[item.Name]; exists {
			return nil, fmt.Errorf("duplicate integration %q", item.Name)
		}
		seen[item.Name] = struct{}{}
		item.Args = trimMCPStringList(item.Args)
		var err error
		item.Env, err = normalizeMCPEnvironmentKeys(item.Env)
		if err != nil {
			return nil, fmt.Errorf("integration %q environment: %w", item.Name, err)
		}
		normalized = append(normalized, cloneDesktopMCPIntegration(item))
	}
	sort.Slice(normalized, func(i, j int) bool { return normalized[i].Name < normalized[j].Name })
	return normalized, nil
}

func upsertMCPIntegration(items []desktopstate.MCPIntegrationState, replacement desktopstate.MCPIntegrationState) ([]desktopstate.MCPIntegrationState, error) {
	next := cloneDesktopMCPIntegrations(items)
	replaced := false
	for index := range next {
		if next[index].Name == replacement.Name {
			next[index] = replacement
			replaced = true
			break
		}
	}
	if !replaced {
		next = append(next, replacement)
	}
	return normalizeMCPIntegrations(next)
}

func normalizeMCPEnvironmentKeys(values []string) ([]string, error) {
	seen := make(map[string]struct{}, len(values))
	normalized := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		key := value
		if before, _, found := strings.Cut(value, "="); found {
			key = strings.TrimSpace(before)
		}
		if !validMCPEnvironmentKey(key) {
			return nil, fmt.Errorf("invalid environment variable name %q", key)
		}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		normalized = append(normalized, key)
	}
	return normalized, nil
}

func validMCPEnvironmentKey(key string) bool {
	if key == "" {
		return false
	}
	for index, character := range key {
		if index == 0 {
			if !(character == '_' || character >= 'A' && character <= 'Z' || character >= 'a' && character <= 'z') {
				return false
			}
			continue
		}
		if !(character == '_' || character >= 'A' && character <= 'Z' || character >= 'a' && character <= 'z' || character >= '0' && character <= '9') {
			return false
		}
	}
	return true
}

func resolveMCPEnvironment(keys []string, lookup func(string) (string, bool)) []string {
	if lookup == nil {
		return nil
	}
	resolved := make([]string, 0, len(keys))
	for _, key := range keys {
		if value, ok := lookup(key); ok {
			resolved = append(resolved, key+"="+value)
		}
	}
	return resolved
}

func trimMCPStringList(values []string) []string {
	trimmed := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			trimmed = append(trimmed, value)
		}
	}
	return trimmed
}

func cloneDesktopMCPIntegration(item desktopstate.MCPIntegrationState) desktopstate.MCPIntegrationState {
	item.Args = append([]string(nil), item.Args...)
	item.Env = append([]string(nil), item.Env...)
	return item
}

func cloneDesktopMCPIntegrations(items []desktopstate.MCPIntegrationState) []desktopstate.MCPIntegrationState {
	cloned := make([]desktopstate.MCPIntegrationState, len(items))
	for index, item := range items {
		cloned[index] = cloneDesktopMCPIntegration(item)
	}
	return cloned
}

func desktopMCPIntegrations(items []userstores.MCPIntegration) []desktopstate.MCPIntegrationState {
	converted := make([]desktopstate.MCPIntegrationState, len(items))
	for index, item := range items {
		converted[index] = desktopstate.MCPIntegrationState{
			Name:    item.Name,
			Command: item.Command,
			Args:    append([]string(nil), item.Args...),
			Env:     append([]string(nil), item.Env...),
		}
	}
	return converted
}

func appMCPIntegrations(items []desktopstate.MCPIntegrationState) []userstores.MCPIntegration {
	converted := make([]userstores.MCPIntegration, len(items))
	for index, item := range items {
		converted[index] = userstores.MCPIntegration{
			Name:    item.Name,
			Command: item.Command,
			Args:    append([]string(nil), item.Args...),
			Env:     append([]string(nil), item.Env...),
		}
	}
	return converted
}
