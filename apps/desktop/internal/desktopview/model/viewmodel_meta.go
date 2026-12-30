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

func HumanizeState(raw, fallback string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return fallback
	}
	return strings.ReplaceAll(v, "_", " ")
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

func ProfileOverrideCount(items []SubagentProfileView) int {
	n := 0
	for _, sp := range items {
		hasRuntime := sp.Runtime != "" && sp.Runtime != "protonman"
		hasModel := sp.Provider != "" && sp.Model != ""
		hasExtModel := hasRuntime && sp.ExtModel != ""
		hasReasoning := sp.ReasoningEffort != "" && sp.ReasoningEffort != "auto"
		if hasRuntime || hasModel || hasExtModel || hasReasoning {
			n++
		}
	}
	return n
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

func MCPPresetMeta(preset string) (label, desc, icon string) {
	switch preset {
	case "github":
		return "GitHub", "Issues, PRs & repo search", "i-globe"
	case "memory":
		return "Memory", "Persistent knowledge graph", "i-database"
	case "filesystem":
		return "Filesystem", "Scoped local file access", "i-folder"
	case "fetch":
		return "Fetch", "Web page & markdown fetch", "i-bolt"
	default:
		return "Custom", "Any stdio MCP command", "i-plus"
	}
}

// IsMCPToolName reports whether a tool name or title uses an MCP namespace prefix.
func IsMCPToolName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	return strings.HasPrefix(lower, "mcp.") || strings.HasPrefix(lower, "mcp__") || strings.HasPrefix(lower, "mcp:")
}

func DotClass(state string) string {
	switch state {
	case "online":
		return "dot-ok"
	case "error":
		return "dot-err"
	default:
		return "dot-off"
	}
}

func SSHDotClass(state string) string {
	switch state {
	case "connected":
		return "dot-ok"
	case "connecting":
		return "dot-warn"
	case "failed":
		return "dot-err"
	default:
		return "dot-off"
	}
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

func ThemeMetaInfo(id string) (label, desc string) {
	switch id {
	case "system":
		return "System Default", "Automatically match OS appearance."
	case "latte":
		return "Latte", "Catppuccin Latte · high-contrast light palette."
	case "frappe":
		return "Frappe", "Catppuccin Frappe · warm muted dark palette."
	case "macchiato":
		return "Macchiato", "Catppuccin Macchiato · balanced mid-dark palette."
	default:
		return "Mocha", "Catppuccin Mocha · deep OLED-friendly dark palette."
	}
}

func FindProvider(items []ProviderItemView, id string) *ProviderItemView {
	for i := range items {
		if items[i].ID == id || items[i].Name == id {
			return &items[i]
		}
	}
	return nil
}

func FindMCP(items []MCPItemView, name string) *MCPItemView {
	for i := range items {
		if items[i].Name == name {
			return &items[i]
		}
	}
	return nil
}

func MCPPresetDefaults(preset string) (name, command, args, env string) {
	switch preset {
	case "github":
		return "github", "npx", "-y\n@modelcontextprotocol/server-github", "GITHUB_PERSONAL_ACCESS_TOKEN"
	case "memory":
		return "memory", "npx", "-y\n@modelcontextprotocol/server-memory", ""
	case "filesystem":
		return "filesystem", "npx", "-y\n@modelcontextprotocol/server-filesystem\n.", ""
	case "fetch":
		return "fetch", "uvx", "mcp-server-fetch", ""
	default:
		return "", "", "", ""
	}
}

func FindSSH(items []SSHProfileView, id string) *SSHProfileView {
	for i := range items {
		if items[i].ID == id {
			return &items[i]
		}
	}
	return nil
}

func CountNonEmptyLines(s string) int {
	n := 0
	for _, line := range strings.Split(s, "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}

func HasAnyProjects(hosts []HostItem) bool {
	for _, h := range hosts {
		if len(h.Projects) > 0 {
			return true
		}
	}
	return false
}

func SingleLineArgs(args string) string {
	return strings.ReplaceAll(strings.TrimSpace(args), "\n", " ")
}

func RuleChipClass(action string) string {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "deny":
		return "danger"
	case "allow":
		return "ok"
	default:
		return "accent"
	}
}

func ToolIcon(title string) string {
	lower := strings.ToLower(strings.TrimSpace(title))
	switch {
	case IsMCPToolName(lower):
		return "i-plug"
	case strings.HasPrefix(lower, "bash"), strings.HasPrefix(lower, "run:"), strings.HasPrefix(lower, "run "), strings.HasPrefix(lower, "ran "):
		return "i-terminal"
	case strings.HasPrefix(lower, "git"), strings.HasPrefix(lower, "check git"):
		return "i-git"
	case strings.HasPrefix(lower, "edit"), strings.HasPrefix(lower, "patch"), strings.HasPrefix(lower, "apply patch"):
		return "i-diff"
	case strings.HasPrefix(lower, "write"):
		return "i-file"
	case strings.HasPrefix(lower, "restore"):
		return "i-history"
	case strings.HasPrefix(lower, "read"):
		return "i-file"
	case strings.HasPrefix(lower, "ls"), strings.HasPrefix(lower, "list"):
		return "i-folder"
	case strings.HasPrefix(lower, "grep"), strings.HasPrefix(lower, "find"), strings.HasPrefix(lower, "search "):
		return "i-search"
	case strings.HasPrefix(lower, "search web"), strings.HasPrefix(lower, "fetch"), strings.HasPrefix(lower, "web"):
		return "i-globe"
	case strings.HasPrefix(lower, "calculate"), strings.HasPrefix(lower, "math"):
		return "i-calc"
	case strings.HasPrefix(lower, "activate skill"), strings.HasPrefix(lower, "skill"):
		return "i-spark"
	case strings.HasPrefix(lower, "update tasks"), strings.HasPrefix(lower, "check task"), strings.HasPrefix(lower, "todo"), strings.HasPrefix(lower, "tasks"):
		return "i-checks"
	case strings.HasPrefix(lower, "delegate"), strings.HasPrefix(lower, "get agent"), strings.HasPrefix(lower, "list subagents"), strings.HasPrefix(lower, "resume agent"), strings.HasPrefix(lower, "message agent"):
		return "i-cpu"
	case strings.HasPrefix(lower, "wait"):
		return "i-clock"
	case strings.HasPrefix(lower, "cancel"):
		return "i-x-circle"
	case strings.HasPrefix(lower, "ask"):
		return "i-help"
	default:
		return "i-terminal"
	}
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

func HostMeta(h HostItem) string {
	status := strings.TrimSpace(h.State)
	if status == "" {
		status = "offline"
	}
	if status == "online" && h.Latency != "" && h.Latency != "connected" && h.Latency != "online" {
		status = h.Latency
	}
	return fmt.Sprintf("%s · %s", Plural(len(h.Projects), "project", "projects"), status)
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

type ComposerOptionMeta struct {
	Value string
	Label string
	Desc  string
	Icon  string
	Tone  string
}

func ReasoningOptions(current string) []ComposerOptionMeta {
	opts := []ComposerOptionMeta{
		{Value: "auto", Label: "Auto", Desc: "Use model default effort"},
		{Value: "low", Label: "Low", Desc: "Fast, lightweight reasoning"},
		{Value: "medium", Label: "Medium", Desc: "Balanced speed and depth"},
		{Value: "high", Label: "High", Desc: "Deeper multi-step reasoning"},
		{Value: "xhigh", Label: "XHigh", Desc: "Extended reasoning budget"},
		{Value: "max", Label: "Max", Desc: "Maximum reasoning effort"},
	}
	cur := strings.ToLower(strings.TrimSpace(current))
	switch cur {
	case "none":
		return append([]ComposerOptionMeta{{Value: "none", Label: "None", Desc: "Disable reasoning output"}}, opts...)
	case "minimal":
		return append([]ComposerOptionMeta{{Value: "minimal", Label: "Minimal", Desc: "Minimal thinking tokens"}}, opts...)
	default:
		return opts
	}
}

func ReasoningLabel(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "auto", "default":
		return "Auto"
	case "none":
		return "None"
	case "minimal":
		return "Minimal"
	case "low":
		return "Low"
	case "medium":
		return "Medium"
	case "high":
		return "High"
	case "xhigh":
		return "XHigh"
	case "max":
		return "Max"
	default:
		return strings.TrimSpace(value)
	}
}

func PermissionModeOptions() []ComposerOptionMeta {
	return []ComposerOptionMeta{
		{Value: "ask", Label: "Ask", Desc: "Confirm before running tools", Icon: "i-shield", Tone: ""},
		{Value: "plan", Label: "Plan", Desc: "Read-only inspection mode", Icon: "i-eye", Tone: "plan"},
		{Value: "always-approve", Label: "Auto-approve", Desc: "Run tools without prompting", Icon: "i-warn", Tone: "always-approve"},
	}
}

func PermissionModeMeta(value string) ComposerOptionMeta {
	cur := strings.ToLower(strings.TrimSpace(value))
	for _, opt := range PermissionModeOptions() {
		if opt.Value == cur {
			return opt
		}
	}
	return PermissionModeOptions()[0]
}

func ComposerModelLabel(m string) string {
	m = strings.TrimSpace(m)
	if m == "" {
		return "Select model"
	}
	return m
}

func ComposerModelTooltip(provider, m string) string {
	provider = strings.TrimSpace(provider)
	m = strings.TrimSpace(m)
	switch {
	case provider != "" && m != "":
		return provider + " · " + m
	case m != "":
		return m
	default:
		return "Select model"
	}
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
	if v == "" {
		return "ask"
	}
	return v
}
