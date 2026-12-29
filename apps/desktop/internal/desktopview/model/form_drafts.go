package model

// FormDrafts holds transient unsaved form values so validation or save errors
// never wipe what the user typed in Settings or Project dialogs. Secrets such
// as API keys and SSH passwords are intentionally excluded.
type FormDrafts struct {
	Provider *ProviderDraft
	MCP      *MCPDraft
	Agent    *AgentDraft
	SSH      *SSHDraft
	Project  *ProjectDraft
}

type ProviderDraft struct {
	ProviderName string
	ProviderType string
	BaseURL      string
	DefaultModel string
}

type MCPDraft struct {
	Name     string
	Command  string
	ArgsJSON string
	EnvJSON  string
}

type AgentDraft struct {
	ID          string
	DisplayName string
	Command     string
	Args        string
	Env         string
	AutoStart   bool
}

type SSHDraft struct {
	ID              string
	Name            string
	AuthMethod      string
	ConfigHost      string
	Host            string
	Port            string
	User            string
	PrivateKeyPath  string
	RemoteWorkspace string
	KeepAlive       bool
	ForwardAgent    bool
}

type ProjectFolderDraft struct {
	Path      string
	Access    string
	Primary   bool
	Available bool
}

type ProjectDraft struct {
	WorkspaceKey  string
	Name          string
	AddFolderPath string
	Folders       []ProjectFolderDraft
}
