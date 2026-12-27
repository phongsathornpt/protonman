package model

import (
	"fmt"
	"strings"
)

// SSHHostMenuEnabled controls whether SSH host switcher, Home Hosts/Manage SSH,
// and the Remote tab in Settings are exposed in the desktop UI.
const SSHHostMenuEnabled = false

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

type TodoItemView struct {
	ID     string
	Text   string
	Status string // "completed" | "in_progress" | "pending"
}

type ToolStepView struct {
	ID          string
	Title       string
	Verb        string
	Server      string
	Target      string
	Icon        string
	Tier        int
	Status      string
	Duration    string
	Meta        string
	Command     string
	DiffFile    string
	DiffAdd     int
	DiffDel     int
	Badge       string
	BadgeTone   string
	ExitCode    int
	HasExitCode bool
	RawInput    string
	Text        string
	SafeHTML    string
	TodoItems   []TodoItemView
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

func (sa SubagentView) IsActive() bool {
	switch strings.ToLower(strings.TrimSpace(sa.Status)) {
	case "running", "in_progress", "queued", "pending", "requires_action", "starting":
		return true
	default:
		return false
	}
}

func SubagentProfileCode(profile string) string {
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "agility":
		return "AGI"
	case "strength":
		return "STR"
	case "intelligence":
		return "INT"
	case "claude":
		return "CLD"
	case "codex":
		return "CDX"
	case "antigravity":
		return "AGY"
	case "explore":
		return "EXP"
	case "general":
		return "GEN"
	case "":
		return "SUB"
	default:
		p := strings.ToUpper(strings.TrimSpace(profile))
		if len(p) > 3 {
			return p[:3]
		}
		return p
	}
}

func SubagentProfileTone(profile string) string {
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "strength":
		return "str"
	case "intelligence":
		return "int"
	case "claude", "codex":
		return "cld"
	default:
		return ""
	}
}

func ActiveSubagents(items []SubagentView) []SubagentView {
	var out []SubagentView
	for _, sa := range items {
		if sa.IsActive() {
			out = append(out, sa)
		}
	}
	return out
}

func CompletedSubagents(items []SubagentView) []SubagentView {
	var out []SubagentView
	for _, sa := range items {
		if !sa.IsActive() {
			out = append(out, sa)
		}
	}
	return out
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
	TodoItems    []TodoItemView
	GroupTools   []ToolStepView
	GroupActive  bool
	GroupSummary string
	GroupMeta    string
	GroupLive    string
	GroupFailed  int
	GroupDiffAdd int
	GroupDiffDel int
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
	TodoItems    []TodoItemView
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
	AgentID   string
	AgentName string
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
	AgentID     string
	AgentName   string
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
	BusyMethodID    string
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
	Models       []string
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

type SubagentProfileView struct {
	Profile          string
	ShortLabel       string
	Description      string
	Mutating         bool
	DefaultReasoning string
	Runtime          string
	Provider         string
	Model            string
	ExtModel         string
	ReasoningEffort  string
}

type ProfileSettingsView struct {
	SubagentsEnabled      bool
	Profile               string
	Runtime               string
	ReasoningEffort       string
	RootProvider          string
	RootModel             string
	RootExtModel          string
	AgentModels           map[string][]string
	AgentDefaultModels    map[string]string
	AgentModelsLoading    map[string]bool
	AgentModelsError      map[string]string
	ProviderModelsLoading map[string]bool
	Subagents             []SubagentProfileView
	Loaded                bool
	Saving                bool
	Unsupported           bool
	Disconnected          bool
	Error                 string
}

type SSHConfigHostView struct {
	Alias    string
	HostName string
	User     string
	Port     int
}

func SSHConfigHostSummary(h SSHConfigHostView) string {
	target := strings.TrimSpace(h.HostName)
	if target == "" {
		target = strings.TrimSpace(h.Alias)
	}
	if h.User != "" {
		target = h.User + "@" + target
	}
	if h.Port > 0 && h.Port != 22 {
		target = fmt.Sprintf("%s:%d", target, h.Port)
	}
	return target
}

type SSHProfileView struct {
	ID              string
	Name            string
	Host            string
	Port            int
	User            string
	AuthMethod      string
	ConfigHost      string
	Target          string
	PrivateKeyPath  string
	RemoteWorkspace string
	KeepAlive       bool
	ForwardAgent    bool
	State           string // "disconnected" | "connecting" | "connected" | "failed"
	Latency         string
	Error           string
}

func SSHProfileTarget(s SSHProfileView) string {
	if strings.TrimSpace(s.Target) != "" {
		return s.Target
	}
	if s.AuthMethod == "config" {
		alias := strings.TrimSpace(s.ConfigHost)
		if alias == "" {
			alias = strings.TrimSpace(s.Host)
		}
		if s.User != "" && s.Port > 0 {
			return fmt.Sprintf("%s@%s:%d", s.User, alias, s.Port)
		}
		if s.User != "" {
			return s.User + "@" + alias
		}
		if s.Port > 0 {
			return fmt.Sprintf("%s:%d", alias, s.Port)
		}
		return alias
	}
	host := s.Host
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	port := s.Port
	if port == 0 {
		port = 22
	}
	return fmt.Sprintf("%s@%s:%d", s.User, host, port)
}

func SSHNeedsSecret(s SSHProfileView) (kind string, needed bool) {
	if s.State == "connected" {
		return "", false
	}
	lower := strings.ToLower(s.Error)
	if strings.Contains(lower, "passphrase") {
		return "passphrase", true
	}
	if s.AuthMethod == "password" || strings.Contains(lower, "password is required") || strings.Contains(lower, "provide a password") {
		return "password", true
	}
	return "", false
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

type AgentCapabilitiesView struct {
	LoadSession           bool
	ListSessions          bool
	Resume                bool
	Close                 bool
	Delete                bool
	Title                 bool
	Options               bool
	AdditionalDirectories bool
	Images                bool
	Audio                 bool
	EmbeddedContext       bool
	MCPHTTP               bool
	MCPSSE                bool
	AuthStatus            bool
	Logout                bool
}

type AgentView struct {
	ID                  string
	DisplayName         string
	ShortCode           string
	Icon                string
	Kind                string // "builtin" | "cli"
	Transport           string // "builtin" | "native" | "adapter" | "custom"
	TransportLabel      string
	Command             string
	Args                string
	Env                 string
	ResolvedPath        string
	Installed           bool
	InstallCmd          string
	Enabled             bool
	AutoStart           bool
	Custom              bool
	PreferredAuthMethod string
	State               string // "connected" | "idle" | "starting" | "auth_required" | "missing" | "failed"
	StateLabel          string
	Status              string
	Error               string
	Version             string
	ProtocolVersion     int
	AuthState           string
	AuthAccounts        []AuthAccountView
	AuthMethods         []AuthMethodView
	AuthStatusSupported bool
	LogoutSupported     bool
	AuthBusy            bool
	AuthBusyMethodID    string
	AuthProgress        string
	AuthError           string
	PendingAuth         bool
	IsProtonman         bool
	Capabilities        AgentCapabilitiesView
}

func AgentCode(id string) string {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "", "protonman":
		return "PRO"
	case "antigravity":
		return "AGY"
	case "claude":
		return "CLD"
	case "codex":
		return "CDX"
	default:
		return "ACP"
	}
}

func AgentIconID(id string) string {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "", "protonman":
		return "i-agent-protonman"
	case "antigravity":
		return "i-agent-antigravity"
	case "claude":
		return "i-agent-claude"
	case "codex":
		return "i-agent-codex"
	default:
		return "i-terminal"
	}
}

func AgentToneClass(id string) string {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "", "protonman":
		return "tone-pro"
	case "antigravity":
		return "tone-agy"
	case "claude":
		return "tone-cld"
	case "codex":
		return "tone-cdx"
	default:
		return "tone-custom"
	}
}

func AgentDotClass(state string) string {
	switch state {
	case "connected":
		return "dot-ok"
	case "starting", "auth_required":
		return "dot-warn"
	case "failed":
		return "dot-err"
	default:
		return "dot-off"
	}
}

func AgentStatusChipTone(state string) string {
	switch state {
	case "connected":
		return "ok"
	case "starting", "auth_required":
		return "warn"
	case "failed":
		return "danger"
	default:
		return ""
	}
}

func AgentStateLabel(state string) string {
	switch state {
	case "connected":
		return "Connected"
	case "idle":
		return "Ready"
	case "starting":
		return "Starting…"
	case "auth_required":
		return "Sign in needed"
	case "missing":
		return "Not installed"
	case "failed":
		return "Error"
	default:
		return "Ready"
	}
}

func AgentTransportLabel(transport string) string {
	switch transport {
	case "builtin":
		return "Built-in"
	case "native":
		return "Native ACP"
	case "adapter":
		return "Adapter"
	default:
		return "Custom ACP"
	}
}

func FindAgent(items []AgentView, id string) *AgentView {
	id = strings.ToLower(strings.TrimSpace(id))
	for i := range items {
		if items[i].ID == id {
			return &items[i]
		}
	}
	return nil
}

func CanStartSession(vm ViewModel) bool {
	if vm.ActiveProj == nil {
		return false
	}
	if vm.Host.Remote {
		return vm.Host.State == "online"
	}
	sel := FindAgent(vm.Agents, vm.SelectedAgentID)
	if sel == nil || sel.IsProtonman {
		return vm.Host.State == "online"
	}
	return sel.State == "connected"
}

func EnabledAgents(items []AgentView) []AgentView {
	out := make([]AgentView, 0, len(items))
	for _, a := range items {
		if a.Enabled {
			out = append(out, a)
		}
	}
	return out
}

func ReadyAgentSummary(items []AgentView) string {
	ready := 0
	enabled := 0
	authNeed := 0
	for _, a := range items {
		if !a.Enabled {
			continue
		}
		enabled++
		if a.State == "connected" || a.State == "idle" {
			ready++
		}
		if a.State == "auth_required" {
			authNeed++
		}
	}
	if authNeed > 0 {
		return fmt.Sprintf("%d needs sign-in", authNeed)
	}
	if enabled <= 1 {
		return "Local runtime"
	}
	return fmt.Sprintf("%d of %d agents ready", ready, enabled)
}

func AgentCapabilityLabels(c AgentCapabilitiesView) []string {
	var out []string
	if c.LoadSession {
		out = append(out, "Load session")
	}
	if c.ListSessions {
		out = append(out, "List sessions")
	}
	if c.Resume {
		out = append(out, "Resume")
	}
	if c.AdditionalDirectories {
		out = append(out, "Additional dirs")
	}
	if c.Images {
		out = append(out, "Images")
	}
	if c.Audio {
		out = append(out, "Audio")
	}
	if c.EmbeddedContext {
		out = append(out, "Embedded context")
	}
	if c.MCPHTTP {
		out = append(out, "MCP HTTP")
	}
	if c.MCPSSE {
		out = append(out, "MCP SSE")
	}
	if c.Logout {
		out = append(out, "Auth logout")
	}
	return out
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
	AgentFilter             string // "" | agent id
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
	AgentsSubTab            string // "runtimes" | "profiles"
	ModalProject            *ProjectItem
	ModalProjectHostID      string
	ModalProjectHostName    string
	ModalProjectHostRemote  bool
	ModalProjectHostOnline  bool
	ConfirmRemoveProjectKey string
	ModalNotice             string
	ModalError              string
	FormDrafts              FormDrafts
	Auth                    AuthView
	Providers               ProvidersView
	MCP                     MCPView
	PermissionSettings      PermissionSettingsView
	ProfileSettings         ProfileSettingsView
	ProjectSettingsErr      string
	SSHProfiles             []SSHProfileView
	SSHConfigHosts          []SSHConfigHostView
	Agents                  []AgentView
	SelectedAgentID         string
	ActiveAgent             *AgentView
	PendingAuthAgent        *AgentView
	AuthAgentID             string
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
