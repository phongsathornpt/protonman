package model

import (
	"fmt"
	"strings"
)

// SSHHostMenuEnabled controls whether SSH host switcher, Home Hosts/Manage SSH,
// and the Remote tab in Settings are exposed in the desktop UI.
const SSHHostMenuEnabled = false

type SessionItem struct {
	ID             string
	AgentID        string
	Title          string
	Time           string
	WorktreeBranch string
	Running        bool
	Pinned         bool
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
	DisplayName   string
	Path          string
	Folders       []string
	FolderDetails []ProjectFolderView
	AgentIDs      []string
	HasRunning    bool
	IsUnscoped    bool
	Expanded      bool
	ShowAll       bool
	Sessions      []SessionItem
	TotalSessions int
}

type ProjectRuntimeItem struct {
	ID                            string
	DisplayName                   string
	ShortCode                     string
	State                         string
	StateLabel                    string
	SupportsAdditionalDirectories bool
	IsProtonman                   bool
	SessionCount                  int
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
	ID          string
	Profile     string
	Runtime     string
	RuntimeName string
	Task        string
	Summary     string
	Status      string
	Steps       []SubagentStepView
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

func BusyStatusLabel(status string) string {
	s := strings.TrimSpace(status)
	if s == "" {
		return "Working"
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "delegating") || strings.HasPrefix(lower, "routing") || strings.HasPrefix(lower, "permission") {
		return s
	}
	return "Working"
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

type UpdatesView struct {
	State                  string
	CurrentVersion         string
	InstallKind            string
	InstallLabel           string
	CanCheck               bool
	CanUpdate              bool
	SigningConfigured      bool
	ExternalBinaryOverride bool
	UnsupportedReason      string
	InstallHint            string
	HasAvailable           bool
	AvailableTag           string
	AvailableVersion       string
	AvailableNotes         string
	AvailableHTMLURL       string
	AvailableSize          string
	BytesWritten           int64
	BytesTotal             int64
	ProgressPercent        int
	ProgressText           string
	Error                  string
	LastCheckedText        string
	AutoCheck              bool
	AutoDownload           bool
	Channel                string
	SkippedVersion         string
	DisabledByEnv          bool
	HasBadge               bool
	NoticeKind             string
	NoticeVersion          string
	NoticeMessage          string
	ConfirmStopBusy        bool
	BusySessions           int
	BusyTerminals          int
}

type ViewModel struct {
	Theme                   string
	View                    string // "home" | "session"
	Host                    HostItem
	Hosts                   []HostItem
	ExpandedProjID          string
	ExpandedProjIDs         []string
	ActiveProj              *ProjectItem
	ActiveSession           *SessionItem
	SidebarCollapsed        bool
	ProjectsCollapsed       bool
	PinnedCollapsed         bool
	PinnedSessions          []RecentEntry
	RightBarOpen            bool
	RightBarTab             string // "overview" | "terminal"
	RightBarExpanded        bool
	TermMenuOpen            bool
	ComposerMenu            string // "" | "model" | "reasoning" | "permission"
	SwitcherOpen            bool
	SessionMenuID           string
	SessionMenuScope        string // "" | "pinned"
	ConfirmDeleteID         string
	RenamingSessionID       string
	RenamingSessionScope    string // "" | "pinned"
	FilterMode              string // "all" | "pinned" | "running"
	AgentFilter             string // "" | agent id
	FilterOpen              bool
	SearchOpen              bool
	ShowAllSessions         bool
	ShowAllProjIDs          map[string]bool
	Query                   string
	Recent                  []RecentEntry
	SearchMatches           []RecentEntry
	Timeline                []TimelineEntry
	TotalTimelineItems      int
	HiddenTimelineItems     int
	Subagents               []SubagentView
	SessionBusy             bool
	Status                  string
	CanSteer                bool
	SessionsLoading         bool
	CreatingSession         bool
	HistoryLoading          bool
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
	ModalProjectRuntimes    []ProjectRuntimeItem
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
	Updates                 UpdatesView
}
