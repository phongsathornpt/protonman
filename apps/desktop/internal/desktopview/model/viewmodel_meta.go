package model

import (
	"fmt"
	"strings"
)

type SettingsTabGroup struct {
	Label string
	Tabs  []string
}

// SettingsNavGroups groups the top-level Settings navigation tabs for clearer scanning.
func SettingsNavGroups() []SettingsTabGroup {
	runtimeTabs := []string{"agents", "auth", "providers", "mcp"}
	securityTabs := []string{"permissions"}
	if SSHHostMenuEnabled {
		securityTabs = append(securityTabs, "remote")
	}
	return []SettingsTabGroup{
		{Label: "", Tabs: []string{"general"}},
		{Label: "Runtime & AI", Tabs: runtimeTabs},
		{Label: "Security", Tabs: securityTabs},
	}
}

func SettingsTabIcon(id string) string {
	switch id {
	case "general":
		return "i-palette"
	case "agents":
		return "i-cpu"
	case "auth":
		return "i-key"
	case "providers":
		return "i-spark"
	case "mcp":
		return "i-plug"
	case "permissions":
		return "i-shield"
	case "remote":
		return "i-globe"
	case "about":
		return "i-info"
	default:
		return "i-settings"
	}
}

type AgentCountSummary struct {
	Connected  int
	Ready      int
	Starting   int
	AuthNeeded int
	Failed     int
	Missing    int
}

func AgentCounts(items []AgentView) AgentCountSummary {
	var out AgentCountSummary
	for _, a := range items {
		if !a.Installed {
			out.Missing++
			continue
		}
		if !a.Enabled {
			continue
		}
		switch a.State {
		case "connected":
			out.Connected++
		case "idle":
			out.Ready++
		case "starting":
			out.Starting++
		case "auth_required":
			out.AuthNeeded++
		case "failed":
			out.Failed++
		}
	}
	return out
}

func SSHConnectedCount(items []SSHProfileView) int {
	n := 0
	for _, s := range items {
		if s.State == "connected" {
			n++
		}
	}
	return n
}

func SettingsTabBadge(vm ViewModel, id string) (text, tone string) {
	switch id {
	case "agents":
		counts := AgentCounts(vm.Agents)
		if counts.Failed > 0 {
			return fmt.Sprintf("%d!", counts.Failed+counts.AuthNeeded), "danger"
		}
		if counts.AuthNeeded > 0 {
			return fmt.Sprintf("%d!", counts.AuthNeeded), "warn"
		}
		if total := counts.Connected + counts.Ready; total > 0 {
			return fmt.Sprintf("%d", total), ""
		}
	case "auth":
		for _, a := range vm.Agents {
			if a.Enabled && a.State == "auth_required" {
				return "!", "warn"
			}
		}
	case "providers":
		if n := len(vm.Providers.Items); n > 0 {
			return fmt.Sprintf("%d", n), ""
		}
	case "mcp":
		if n := len(vm.MCP.Items); n > 0 {
			return fmt.Sprintf("%d", n), ""
		}
	case "permissions":
		mode := strings.ToLower(strings.TrimSpace(vm.PermissionSettings.Mode))
		switch mode {
		case "always-approve":
			return "auto", "warn"
		case "plan":
			return "plan", "accent"
		}
	case "remote":
		if n := SSHConnectedCount(vm.SSHProfiles); n > 0 {
			return fmt.Sprintf("%d", n), "ok"
		}
		if n := len(vm.SSHProfiles); n > 0 {
			return fmt.Sprintf("%d", n), ""
		}
	case "about":
		if vm.Updates.State == "ready" {
			return "1", "ok"
		}
		if vm.Updates.State == "available" {
			return "1", "accent"
		}
	}
	return "", ""
}

// IsMCPToolName reports whether a tool name or title uses an MCP namespace prefix.
func IsMCPToolName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	return strings.HasPrefix(lower, "mcp.") || strings.HasPrefix(lower, "mcp__") || strings.HasPrefix(lower, "mcp:")
}

func SettingsTabLabel(id string) string {
	switch id {
	case "general":
		return "General"
	case "agents":
		return "Agents"
	case "auth":
		return "Authentication"
	case "providers":
		return "Model Providers"
	case "mcp":
		return "MCP Integrations"
	case "permissions":
		return "Permissions"
	case "remote":
		return "Remote"
	case "about":
		return "About"
	default:
		return "General"
	}
}

func SettingsTabDesc(id string) string {
	switch id {
	case "general":
		return "Appearance and application preferences."
	case "agents":
		return "Manage ACP coding agent runtimes and Universal / STR / AGI / INT subagent profiles."
	case "auth":
		return "Manage sign-in status and authentication methods for each connected ACP agent."
	case "providers":
		return "Configure API keys, endpoints, and default models. Applies to Protonman runtime."
	case "mcp":
		return "Connect external stdio tools to Protonman sessions."
	case "permissions":
		return "Control tool autonomy, rules, and guarded paths for Protonman tool calls."
	case "remote":
		return "Manage saved SSH profiles and connect to remote Protonman runtimes."
	case "about":
		return "Version and local runtime information."
	default:
		return ""
	}
}

func FormatBytes(b int64) string {
	switch {
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(b)/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(b)/(1<<10))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func NonEmpty(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

func ActiveTerminal(vm ViewModel) *TerminalView {
	for i := range vm.Terminals {
		if vm.Terminals[i].ID == vm.ActiveTerminalID {
			return &vm.Terminals[i]
		}
	}
	if len(vm.Terminals) > 0 {
		return &vm.Terminals[0]
	}
	return nil
}

func Plural(n int, singular, plural string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, singular)
	}
	return fmt.Sprintf("%d %s", n, plural)
}

type ComposerSuggestItem struct {
	Kind        string // "command" | "agent" | "file" | "dir"
	Label       string
	InsertValue string
	Description string
	Hint        string
	Badge       string
	Icon        string
}

func ComposerModelOptions(active string, available []string) []string {
	out := make([]string, 0, len(available)+1)
	seen := make(map[string]struct{}, len(available)+1)
	add := func(raw string) {
		val := strings.TrimSpace(raw)
		if val == "" {
			return
		}
		if _, ok := seen[val]; ok {
			return
		}
		seen[val] = struct{}{}
		out = append(out, val)
	}
	add(active)
	for _, item := range available {
		add(item)
	}
	return out
}

func NormalizeReasoningValue(value string) string {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "" || v == "default" {
		return "auto"
	}
	return v
}

func NormalizePermissionModeValue(value string) string {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "" || v == "default" {
		return "ask"
	}
	return v
}
