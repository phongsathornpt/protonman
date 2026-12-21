//go:build desktop || desktop_gio

package shell

import (
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	"github.com/phongsathornpt/protonman/internal/app"
	"github.com/phongsathornpt/protonman/internal/core/sshconnection"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

// WindowBindings carries host window-chrome actions supplied by the
// composition root, separate from controller-backed application actions.
type WindowBindings struct {
	Minimize       func()
	ToggleMaximize func(maximized bool)
	Close          func()
}

// Bindings is the shell's complete set of outgoing actions. The shell renders
// and emits intent; it never reaches into the controller itself. Grouping the
// callbacks in one exported struct keeps that boundary explicit and makes an
// unbound action a compile error at wiring time rather than a nil call at click
// time.
type Bindings struct {
	Window                     WindowBindings
	RequestFrame               func()
	SetTheme                   func(string)
	SelectSession              func(string, string)
	SelectProject              func(string)
	NewSession                 func()
	DeleteSession              func(string, string)
	RenameSession              func(string, string, string)
	TogglePinSession           func(string, string)
	ToggleSkill                func(string, string)
	SetFilterMode              func(string)
	RefreshSessions            func()
	SendPrompt                 func(controller.ExpandedPrompt) string
	CancelPrompt               func()
	ResolvePermission          func(string, string)
	ResolveQuestion            func(string, desktopstate.QuestionResponse)
	SetRuntimeModel            func(string, string)
	SetRuntimeReasoning        func(string)
	SetRuntimeLow              func(string)
	SetRuntimePermissionMode   func(string)
	RefreshRuntime             func()
	SaveMCPIntegration         func(string, string, string, string)
	RemoveMCPIntegration       func(string)
	ReconnectMCP               func()
	SaveProvider               func(controller.ProvidersSaveParams, func(error))
	DeleteProvider             func(string, func(error))
	FetchProviderModels        func(string, string, string, string, func([]string, error))
	RefreshProviders           func()
	Authenticate               func(string)
	Logout                     func()
	RefreshAuthStatus          func()
	SaveRightBarState          func(agentID, sessionID string, state app.DesktopRightBarState)
	SaveProjectSettings        func(app.ProjectWorkspaceSettings) error
	RefreshProjectAvailability func()
	SavePermissionSettings     func(controller.PermissionSettingsSnapshot, func(error))
	RefreshPermissionSettings  func()
	StartTerminal              func()
	WriteTerminal              func(id string, data []byte)
	ResizeTerminal             func(id string, cols, rows int)
	KillTerminal               func(id string)
	ClearTerminal              func(id string)
	CloseTerminal              func(id string)
	OpenSSHConnect             func()
	SaveSSHConnection          func(sshconnection.Profile) (sshconnection.Profile, error)
	DeleteSSHConnection        func(id string) error
	TestSSHConnection          func(id, password, passphrase string) error
	ConnectSSH                 func(id, password, passphrase string) error
	DisconnectSSH              func(id string) error
	OpenSSHRemoteSession       func(id string) error
	ListRemoteDirectories      func(agentID, path string) (controller.RemoteDirList, error)
	AddRemoteProject           func(agentID, remotePath, name string) error
	BrowsePrivateKey           func() (string, error)
}

// withDefaults returns a copy of the bindings with every unset action replaced
// by a no-op, so a partially wired shell renders and handles input without
// panicking. It is the caller's job to supply the actions it actually needs.
func (b Bindings) withDefaults() Bindings {
	if b.Window.Minimize == nil {
		b.Window.Minimize = func() {}
	}
	if b.Window.ToggleMaximize == nil {
		b.Window.ToggleMaximize = func(bool) {}
	}
	if b.Window.Close == nil {
		b.Window.Close = func() {}
	}
	if b.RequestFrame == nil {
		b.RequestFrame = func() {}
	}
	if b.SetTheme == nil {
		b.SetTheme = func(string) {}
	}
	if b.SelectSession == nil {
		b.SelectSession = func(string, string) {}
	}
	if b.SelectProject == nil {
		b.SelectProject = func(string) {}
	}
	if b.NewSession == nil {
		b.NewSession = func() {}
	}
	if b.DeleteSession == nil {
		b.DeleteSession = func(string, string) {}
	}
	if b.RenameSession == nil {
		b.RenameSession = func(string, string, string) {}
	}
	if b.TogglePinSession == nil {
		b.TogglePinSession = func(string, string) {}
	}
	if b.ToggleSkill == nil {
		b.ToggleSkill = func(string, string) {}
	}
	if b.SetFilterMode == nil {
		b.SetFilterMode = func(string) {}
	}
	if b.RefreshSessions == nil {
		b.RefreshSessions = func() {}
	}
	if b.SendPrompt == nil {
		b.SendPrompt = func(controller.ExpandedPrompt) string { return "" }
	}
	if b.CancelPrompt == nil {
		b.CancelPrompt = func() {}
	}
	if b.ResolvePermission == nil {
		b.ResolvePermission = func(string, string) {}
	}
	if b.ResolveQuestion == nil {
		b.ResolveQuestion = func(string, desktopstate.QuestionResponse) {}
	}
	if b.SetRuntimeModel == nil {
		b.SetRuntimeModel = func(string, string) {}
	}
	if b.SetRuntimeReasoning == nil {
		b.SetRuntimeReasoning = func(string) {}
	}
	if b.SetRuntimeLow == nil {
		b.SetRuntimeLow = func(string) {}
	}
	if b.SetRuntimePermissionMode == nil {
		b.SetRuntimePermissionMode = func(string) {}
	}
	if b.RefreshRuntime == nil {
		b.RefreshRuntime = func() {}
	}
	if b.SaveMCPIntegration == nil {
		b.SaveMCPIntegration = func(string, string, string, string) {}
	}
	if b.RemoveMCPIntegration == nil {
		b.RemoveMCPIntegration = func(string) {}
	}
	if b.ReconnectMCP == nil {
		b.ReconnectMCP = func() {}
	}
	if b.SaveProvider == nil {
		b.SaveProvider = func(controller.ProvidersSaveParams, func(error)) {}
	}
	if b.DeleteProvider == nil {
		b.DeleteProvider = func(string, func(error)) {}
	}
	if b.FetchProviderModels == nil {
		b.FetchProviderModels = func(string, string, string, string, func([]string, error)) {}
	}
	if b.RefreshProviders == nil {
		b.RefreshProviders = func() {}
	}
	if b.Authenticate == nil {
		b.Authenticate = func(string) {}
	}
	if b.Logout == nil {
		b.Logout = func() {}
	}
	if b.RefreshAuthStatus == nil {
		b.RefreshAuthStatus = func() {}
	}
	if b.SaveRightBarState == nil {
		b.SaveRightBarState = func(string, string, app.DesktopRightBarState) {}
	}
	if b.SaveProjectSettings == nil {
		b.SaveProjectSettings = func(app.ProjectWorkspaceSettings) error { return nil }
	}
	if b.RefreshProjectAvailability == nil {
		b.RefreshProjectAvailability = func() {}
	}
	if b.SavePermissionSettings == nil {
		b.SavePermissionSettings = func(_ controller.PermissionSettingsSnapshot, onDone func(error)) {
			if onDone != nil {
				onDone(nil)
			}
		}
	}
	if b.RefreshPermissionSettings == nil {
		b.RefreshPermissionSettings = func() {}
	}
	if b.StartTerminal == nil {
		b.StartTerminal = func() {}
	}
	if b.WriteTerminal == nil {
		b.WriteTerminal = func(string, []byte) {}
	}
	if b.ResizeTerminal == nil {
		b.ResizeTerminal = func(string, int, int) {}
	}
	if b.KillTerminal == nil {
		b.KillTerminal = func(string) {}
	}
	if b.ClearTerminal == nil {
		b.ClearTerminal = func(string) {}
	}
	if b.CloseTerminal == nil {
		b.CloseTerminal = func(string) {}
	}
	if b.OpenSSHConnect == nil {
		b.OpenSSHConnect = func() {}
	}
	if b.SaveSSHConnection == nil {
		b.SaveSSHConnection = func(profile sshconnection.Profile) (sshconnection.Profile, error) {
			return profile, nil
		}
	}
	if b.DeleteSSHConnection == nil {
		b.DeleteSSHConnection = func(string) error { return nil }
	}
	if b.TestSSHConnection == nil {
		b.TestSSHConnection = func(string, string, string) error { return nil }
	}
	if b.ConnectSSH == nil {
		b.ConnectSSH = func(string, string, string) error { return nil }
	}
	if b.DisconnectSSH == nil {
		b.DisconnectSSH = func(string) error { return nil }
	}
	if b.OpenSSHRemoteSession == nil {
		b.OpenSSHRemoteSession = func(string) error { return nil }
	}
	if b.ListRemoteDirectories == nil {
		b.ListRemoteDirectories = func(string, string) (controller.RemoteDirList, error) { return controller.RemoteDirList{}, nil }
	}
	if b.AddRemoteProject == nil {
		b.AddRemoteProject = func(string, string, string) error { return nil }
	}
	if b.BrowsePrivateKey == nil {
		b.BrowsePrivateKey = defaultBrowsePrivateKey
	}
	return b
}
