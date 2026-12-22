package model

import (
	"fmt"
	"strings"
)

// IsMCPToolName reports whether a tool name or title uses an MCP namespace prefix.
func IsMCPToolName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	return strings.HasPrefix(lower, "mcp.") || strings.HasPrefix(lower, "mcp__") || strings.HasPrefix(lower, "mcp:")
}

type SessionItem struct {
	ID      string
	AgentID string
	Title   string
	Time    string
	Running bool
	Pinned  bool
}

type ProjectFolderView struct {
	Path      string
	Label     string
	Primary   bool
	Access    string
	Available bool
}

type ProjectItem struct {
	ID            string
	WorkspaceKey  string
	Name          string
	Path          string
	Folders       []string
	FolderDetails []ProjectFolderView
	Sessions      []SessionItem
	TotalSessions int
}

type HostItem struct {
	ID        string
	Name      string
	Target    string
	State     string // "online" | "error" | "offline"
	Latency   string
	ErrorText string
	Remote    bool
	Projects  []ProjectItem
}

type RecentEntry struct {
	HostID      string
	HostName    string
	ProjectID   string
	ProjectName string
	Session     SessionItem
}

type AttachmentView struct {
	ID        string
	Name      string
	Width     int
	Height    int
	SizeBytes int64
	MIME      string
}

type ToolStepView struct {
	ID       string
	Title    string
	Verb     string
	Target   string
	Status   string
	Duration string
	DiffAdd  int
	DiffDel  int
	Badge    string
	Text     string
	SafeHTML string
}

type SubagentStepView struct {
	ID     string
	Title  string
	Status string
}

type SubagentView struct {
	ID      string
	Profile string
	Task    string
	Summary string
	Status  string
	Steps   []SubagentStepView
}

type TimelineEntry struct {
	ID           string
	AbsIndex     int
	Kind         string
	Title        string
	Text         string
	SafeHTML     string
	Thinking     string
	ThinkActive  bool
	Duration     string
	Status       string
	Streaming    bool
	Attachments  []AttachmentView
	GroupTools   []ToolStepView
	GroupActive  bool
	GroupSummary string
	GroupMeta    string
	GroupLive    string
	GroupFailed  int
	GroupSteps   []TimelineEntry
}

type ToolSummary struct {
	Title    string
	Subtitle string
	Status   string
}

type SkillItemView struct {
	Name        string
	Description string
	Scope       string
	Active      bool
}

type InspectorView struct {
	Goal         string
	TodoDone     int
	TodoCount    int
	MemoryCount  int
	SkillsCount  int
	Skills       []SkillItemView
	DiffAdd      int
	DiffDel      int
	ContextUsed  uint64
	ContextLimit uint64
	RecentTools  []ToolSummary
}

type RuntimeView struct {
	Provider        string
	Model           string
	Reasoning       string
	PermissionMode  string
	AvailableModels []string
}

type PermissionOptionView struct {
	ID   string
	Name string
	Kind string
}

type PermissionCard struct {
	RequestID string
	Title     string
	Detail    string
	ToolName  string
	Command   string
	Risk      string
	RawJSON   string
	Options   []PermissionOptionView
}

type QuestionCard struct {
	RequestID   string
	Question    string
	Options     []string
	Recommended string
	StepIndex   int
	TotalCount  int
}

func (q QuestionCard) IsRecommended(opt string, idx int) bool {
	if q.Recommended != "" {
		return q.Recommended == opt
	}
	return idx == 0
}

func StatusTone(status, title string) string {
	lowerStatus := strings.ToLower(strings.TrimSpace(status))
	lowerTitle := strings.ToLower(strings.TrimSpace(title))
	switch {
	case lowerStatus == "failed" || lowerStatus == "error" || strings.Contains(lowerTitle, "failed") || strings.Contains(lowerTitle, "error"):
		return "danger"
	case lowerStatus == "warning" || lowerStatus == "warn" || strings.Contains(lowerTitle, "limit") || strings.Contains(lowerTitle, "retry") || strings.Contains(lowerTitle, "rate"):
		return "warn"
	case lowerStatus == "completed" || lowerStatus == "done":
		return "ok"
	default:
		return ""
	}
}

type TerminalView struct {
	ID       string
	Title    string
	Running  bool
	Output   string
	SafeHTML string
}

type AuthAccountView struct {
	Label        string
	Email        string
	Organization string
	Active       bool
}

type AuthMethodView struct {
	ID          string
	Name        string
	Description string
	Type        string
}

type AuthView struct {
	State           string
	Supported       bool
	LogoutSupported bool
	Busy            bool
	Progress        string
	Error           string
	Accounts        []AuthAccountView
	Methods         []AuthMethodView
}

type ProviderItemView struct {
	ID           string
	Name         string
	Protocol     string
	BaseURL      string
	RequiresKey  bool
	IsConfigured bool
	IsActive     bool
	IsFree       bool
	HasKey       bool
	DefaultModel string
}

type ProvidersView struct {
	Items          []ProviderItemView
	ActiveProvider string
	ActiveModel    string
	Updating       bool
	Error          string
}

type MCPItemView struct {
	Name    string
	Command string
	Args    string
	Env     string
}

type MCPView struct {
	Items        []MCPItemView
	Updating     bool
	Reconnecting bool
	Error        string
}

type PermissionRuleView struct {
	Action      string
	Tool        string
	Pattern     string
	PatternMode string
}

type PermissionSettingsView struct {
	Mode                   string
	DefaultAction          string
	Rules                  []PermissionRuleView
	ProtectedPaths         string
	SessionGrants          bool
	InteractiveReview      bool
	OutsideWorkspaceWrites bool
	Loaded                 bool
	Saving                 bool
	Unsupported            bool
	Error                  string
}

type SSHProfileView struct {
	ID              string
	Name            string
	Host            string
	Port            int
	User            string
	AuthMethod      string
	PrivateKeyPath  string
	RemoteWorkspace string
	KeepAlive       bool
	ForwardAgent    bool
	State           string // "disconnected" | "connecting" | "connected" | "failed"
	Latency         string
	Error           string
}

type RemoteDirItemView struct {
	Name  string
	Path  string
	IsGit bool
}

type RemotePickerView struct {
	AgentID   string
	Path      string
	Parent    string
	Entries   []RemoteDirItemView
	Truncated bool
	Error     string
}

type ImageViewerView struct {
	ID        string
	Name      string
	Width     int
	Height    int
	SizeBytes int64
	MIME      string
	Zoom      int
	Rotate    int
}

type ViewModel struct {
	Theme                   string
	View                    string // "home" | "session"
	Host                    HostItem
	Hosts                   []HostItem
	ExpandedProjID          string
	ActiveProj              *ProjectItem
	ActiveSession           *SessionItem
	SidebarCollapsed        bool
	ProjectsCollapsed       bool
	RightBarOpen            bool
	RightBarTab             string // "overview" | "terminal"
	RightBarExpanded        bool
	TermMenuOpen            bool
	ComposerMenu            string // "" | "model" | "reasoning" | "permission"
	SwitcherOpen            bool
	SessionMenuID           string
	ConfirmDeleteID         string
	RenamingSessionID       string
	FilterMode              string // "all" | "pinned" | "running"
	FilterOpen              bool
	SearchOpen              bool
	ShowAllSessions         bool
	Query                   string
	Recent                  []RecentEntry
	SearchMatches           []RecentEntry
	Timeline                []TimelineEntry
	TotalTimelineItems      int
	Subagents               []SubagentView
	SessionBusy             bool
	Runtime                 RuntimeView
	DraftAttachments        []AttachmentView
	DraftError              string
	Permissions             []PermissionCard
	Questions               []QuestionCard
	Inspector               InspectorView
	Terminals               []TerminalView
	ActiveTerminalID        string
	TerminalError           string
	NativeTerminal          bool
	Modal                   string // "" | "settings" | "project" | "remote-picker" | "image"
	SettingsTab             string // "general" | "auth" | "providers" | "mcp" | "permissions" | "remote" | "about" | "project"
	SettingsDetailKind      string // "" | "new" | "edit"
	SettingsDetailID        string
	SettingsPreset          string
	PermSubTab              string // "policy" | "rules" | "safety"
	ModalProject            *ProjectItem
	ModalProjectHostID      string
	ModalProjectHostName    string
	ModalProjectHostRemote  bool
	ModalProjectHostOnline  bool
	ConfirmRemoveProjectKey string
	ModalNotice             string
	ModalError              string
	Auth                    AuthView
	Providers               ProvidersView
	MCP                     MCPView
	PermissionSettings      PermissionSettingsView
	ProjectSettingsErr      string
	SSHProfiles             []SSHProfileView
	RemotePicker            *RemotePickerView
	ImageViewer             *ImageViewerView
	Version                 string
	GoHeapNote              string
	ConfigPathDisplay       string
	SessionsPathDisplay     string
	CheckpointsPathDisplay  string
	LogsPathDisplay         string
	IntegrationCount        int
	ProviderCount           int
	SSHCount                int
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
	case "auth":
		return "Review sign-in status, accounts, and available sign-in methods."
	case "providers":
		return "Configure API keys, endpoints, and default models for LLM providers."
	case "mcp":
		return "Connect external stdio tools to your sessions."
	case "permissions":
		return "Control tool autonomy, manage allow/ask/deny rules, and guard sensitive paths."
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
	switch {
	case len(title) >= 4 && title[:4] == "bash":
		return "i-terminal"
	case len(title) >= 4 && title[:4] == "edit":
		return "i-bolt"
	case len(title) >= 4 && (title[:4] == "read" || title[:4] == "grep" || title[:4] == "find"):
		return "i-search"
	case len(title) >= 2 && title[:2] == "ls":
		return "i-folder"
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
