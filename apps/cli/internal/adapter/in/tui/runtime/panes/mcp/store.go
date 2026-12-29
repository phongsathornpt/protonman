package mcp

import (
	"context"
	"sort"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

// Tool represents one MCP tool entry grouped under its server.
type Tool struct {
	Name        string
	Description string
	Safety      string
}

// Server aggregates discovered tools and saved integration metadata.
type Server struct {
	Name    string
	Status  string
	Command string
	Saved   bool
	Tools   []Tool
}

// BuildServers combines registered MCP tool definitions with saved user integrations.
func BuildServers(ctx context.Context, defs []tool.Definition, port userstores.MCPIntegrations) (servers []Server, hasSaved bool, loadErr error) {
	byServer := make(map[string][]Tool)
	for _, def := range defs {
		if def.Kind != tool.KindMCP {
			continue
		}
		server, toolName := SplitToolName(def.Name)
		byServer[server] = append(byServer[server], Tool{
			Name:        toolName,
			Description: def.Description,
			Safety:      SafetyLabel(def.Mutability),
		})
	}
	savedByName := make(map[string]userstores.MCPIntegration)
	if port.Available() {
		saved, err := port.Load(ctx)
		if err != nil {
			loadErr = err
		} else {
			if len(saved) > 0 {
				hasSaved = true
			}
			for _, item := range saved {
				savedByName[item.Name] = item
			}
		}
	}
	nameSet := make(map[string]struct{}, len(byServer)+len(savedByName))
	for name := range byServer {
		nameSet[name] = struct{}{}
	}
	for name := range savedByName {
		nameSet[name] = struct{}{}
	}
	names := make([]string, 0, len(nameSet))
	for name := range nameSet {
		names = append(names, name)
	}
	sort.Strings(names)
	servers = make([]Server, 0, len(names))
	for _, name := range names {
		tools := byServer[name]
		sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
		status, cmdLine := "enabled", ""
		item, isSaved := savedByName[name]
		if isSaved {
			cmdLine = strings.TrimSpace(item.Command + " " + strings.Join(item.Args, " "))
			if len(tools) == 0 {
				status = "saved"
			}
		}
		servers = append(servers, Server{
			Name:    name,
			Status:  status,
			Command: cmdLine,
			Saved:   isSaved,
			Tools:   tools,
		})
	}
	return servers, hasSaved, loadErr
}

// UpsertServer saves or replaces a named MCP server integration.
func UpsertServer(ctx context.Context, port userstores.MCPIntegrations, name, command string, args []string) error {
	existing, err := port.Load(ctx)
	if err != nil {
		return err
	}
	next := make([]userstores.MCPIntegration, 0, len(existing)+1)
	var preservedEnv []string
	for _, item := range existing {
		if item.Name != name {
			next = append(next, item)
			continue
		}
		preservedEnv = append([]string(nil), item.Env...)
	}
	next = append(next, userstores.MCPIntegration{Name: name, Command: command, Args: args, Env: preservedEnv})
	return port.Save(ctx, next)
}

// DeleteServer removes a named MCP server integration.
func DeleteServer(ctx context.Context, port userstores.MCPIntegrations, name string) error {
	existing, err := port.Load(ctx)
	if err != nil {
		return err
	}
	next := make([]userstores.MCPIntegration, 0, len(existing))
	for _, item := range existing {
		if item.Name != name {
			next = append(next, item)
		}
	}
	return port.Save(ctx, next)
}
