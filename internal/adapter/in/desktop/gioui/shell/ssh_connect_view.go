//go:build desktop || desktop_gio

package shell

import (
	"strings"

	"gioui.org/layout"

	settingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/settings"
	sshconnectcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/sshconnect"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	"github.com/phongsathornpt/protonman/internal/core/sshconnection"
)

func (s *Shell) openSSHConnect() {
	if s.sshConnectComponent == nil || s.settingsComponent == nil {
		return
	}
	if s.projectSettingsOpen {
		s.closeProjectSettings()
	}
	s.closeImageViewer()
	s.sshConnectComponent.Reset()
	s.sshConnectActiveID = ""
	s.openSettingsModalAt(settingscomponent.RemoteTab)
	s.focusComposerPending = false
}

func (s *Shell) closeRemotePanelModal() {
	if s.sshConnectComponent != nil {
		s.sshConnectComponent.Reset()
	}
	s.sshConnectActiveID = ""
	if s.settingsComponent != nil {
		s.settingsComponent.Close()
	}
	s.focusComposerPending = true
}

func sshConnectProfiles(snapshot controller.Snapshot) []sshconnectcomponent.Profile {
	profiles := make([]sshconnectcomponent.Profile, 0, len(snapshot.SSHConnections))
	for _, connection := range snapshot.SSHConnections {
		profile := connection.Profile
		logs := make([]sshconnectcomponent.LogEntry, 0, len(connection.Logs))
		for _, entry := range connection.Logs {
			logs = append(logs, sshconnectcomponent.LogEntry{At: entry.At, Text: entry.Text})
		}
		profiles = append(profiles, sshconnectcomponent.Profile{
			ID:              profile.ID,
			Name:            profile.Name,
			Host:            profile.Host,
			Port:            profile.Port,
			User:            profile.User,
			AuthMethod:      string(profile.AuthMethod),
			PrivateKeyPath:  profile.PrivateKeyPath,
			RemoteWorkspace: profile.RemoteWorkspace,
			KeepAlive:       profile.KeepAlive,
			ForwardAgent:    profile.ForwardAgent,
			State:           connection.State,
			LatencyMs:       connection.LatencyMs,
			AuthMethodLabel: connection.AuthMethod,
			HostKey:         connection.HostKey,
			ConnectedAt:     connection.ConnectedAt,
			Error:           connection.Error,
			Logs:            logs,
		})
	}
	return profiles
}

func (s *Shell) cachedSSHProfilesFor(snapshot controller.Snapshot) []sshconnectcomponent.Profile {
	if s.sshProfilesSet && s.sshProfilesRevision == snapshot.Revision {
		return s.cachedSSHProfiles
	}
	profiles := sshConnectProfiles(snapshot)
	s.cachedSSHProfiles = profiles
	s.sshProfilesRevision = snapshot.Revision
	s.sshProfilesSet = true
	return profiles
}

func (s *Shell) sshConnectInput(snapshot controller.Snapshot) sshconnectcomponent.Input {
	browse := s.bind.BrowsePrivateKey
	if browse == nil {
		browse = s.browsePrivateKey
	}
	return sshconnectcomponent.Input{
		Chrome:   s.baseChrome(),
		Items:    s.cachedSSHProfilesFor(snapshot),
		ActiveID: s.sshConnectActiveID,
		Async:    true,
		GuardBar: func(gtx layout.Context) layout.Dimensions {
			return s.settingsComponent.LayoutGuardBar(gtx, s.settingsChrome())
		},
		OnWake:        s.bind.RequestFrame,
		OnSelect:      func(id string) { s.sshConnectActiveID = id },
		OnNew:         func() { s.sshConnectActiveID = "" },
		OnBack:        s.sshConnectComponent.OpenList,
		OnRequestBack: s.settingsComponent.Navigate,
		OnClose:       s.closeRemotePanelModal,
		OnBrowseKey:   browse,
		OnDelete:      func(id string) error { return s.bind.DeleteSSHConnection(id) },
		OnSave: func(draft sshconnectcomponent.ProfileDraft) (string, error) {
			saved, err := s.bind.SaveSSHConnection(sshconnection.Profile{
				ID:              draft.ID,
				Name:            draft.Name,
				Host:            draft.Host,
				Port:            draft.Port,
				User:            draft.User,
				AuthMethod:      sshconnection.AuthMethod(draft.AuthMethod),
				PrivateKeyPath:  draft.PrivateKeyPath,
				RemoteWorkspace: draft.RemoteWorkspace,
				KeepAlive:       draft.KeepAlive,
				ForwardAgent:    draft.ForwardAgent,
			})
			if err != nil {
				return "", err
			}
			// Do not mutate s.sshConnectActiveID here: OnSave runs off the UI
			// thread when Async is true; Component calls OnSelect on the UI thread.
			return saved.ID, nil
		},
		OnTest: func(id, password, passphrase string) error {
			return s.bind.TestSSHConnection(id, password, passphrase)
		},
		OnConnect: func(id, password, passphrase string) error {
			return s.bind.ConnectSSH(id, password, passphrase)
		},
		OnDisconnect: func(id string) error {
			return s.bind.DisconnectSSH(id)
		},
		OnOpenSession: func(id string) error {
			// Do not close the modal here: OnOpenSession runs off the UI thread
			// when Async is true; Component calls OnClose on the UI thread.
			return s.bind.OpenSSHRemoteSession(id)
		},
	}
}

func (s *Shell) layoutRemotePanel(gtx layout.Context, snapshot controller.Snapshot) layout.Dimensions {
	if s.sshConnectComponent == nil {
		return layout.Dimensions{}
	}
	return s.sshConnectComponent.Layout(gtx, s.sshConnectInput(snapshot))
}

func anyRemoteConnectionOnline(snapshot controller.Snapshot) bool {
	for _, connection := range snapshot.SSHConnections {
		if connection.State == string(sshconnection.StateConnected) {
			return true
		}
	}
	return false
}

// activeRemoteConnection reports the remote SSH connection backing the active
// session, when the active session belongs to a remote agent.
func activeRemoteConnection(snapshot controller.Snapshot) (string, bool) {
	session, ok := selectedSession(snapshot.State)
	if !ok {
		return "", false
	}
	agentID := strings.TrimSpace(session.AgentID)
	if !strings.HasPrefix(agentID, "ssh:") {
		return "", false
	}
	return strings.TrimPrefix(agentID, "ssh:"), true
}

func (s *Shell) remoteConnectionOnline(snapshot controller.Snapshot, connectionID string) bool {
	for _, connection := range snapshot.SSHConnections {
		if connection.Profile.ID == connectionID {
			return connection.State == string(sshconnection.StateConnected)
		}
	}
	return false
}
