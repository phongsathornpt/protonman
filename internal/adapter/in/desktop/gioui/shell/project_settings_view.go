//go:build desktop || desktop_gio

package shell

import (
	"strings"

	"gioui.org/layout"

	projectsettingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/projectsettings"
	settingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/settings"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	"github.com/phongsathornpt/protonman/internal/app"
	"github.com/phongsathornpt/protonman/internal/core/sshconnection"
)

func (s *Shell) openProjectSettings(projectID string) {
	if s.projectSettingsComponent == nil {
		return
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return
	}
	s.projectSettingsProjectID = projectID
	s.projectSettingsOpen = true
	s.projectSettingsFocusPending = true
	s.closeImageViewer()
	s.projectSettingsComponent.Reset()
	if s.settingsComponent != nil {
		s.settingsComponent.Close()
	}
	s.closePopovers()
	s.mentionActive = false
	s.focusComposerPending = false
	if s.bind.RefreshProjectAvailability != nil {
		s.bind.RefreshProjectAvailability()
	}
}

func (s *Shell) closeProjectSettings() {
	if s.projectSettingsComponent != nil {
		s.projectSettingsComponent.Reset()
	}
	s.projectSettingsOpen = false
	s.projectSettingsProjectID = ""
	s.projectSettingsFocusPending = false
	s.focusComposerPending = true
}

func (s *Shell) projectHostMeta(snapshot controller.Snapshot, defaultAgentID string) (agentID, label string, remote, connected bool) {
	trimmed := strings.TrimSpace(defaultAgentID)
	if !strings.HasPrefix(trimmed, "ssh:") {
		return controller.ProtonmanAgentID, "Local", false, true
	}
	connID := strings.TrimPrefix(trimmed, "ssh:")
	label = connID
	for _, conn := range snapshot.SSHConnections {
		if strings.TrimSpace(conn.Profile.ID) == connID {
			if name := strings.TrimSpace(conn.Profile.Name); name != "" {
				label = name
			} else if host := strings.TrimSpace(conn.Profile.Host); host != "" {
				label = host
			}
			return trimmed, label, true, conn.State == string(sshconnection.StateConnected)
		}
	}
	return trimmed, label, true, false
}

func (s *Shell) projectSettingsInput(snapshot controller.Snapshot) projectsettingscomponent.Input {
	activeID := strings.TrimSpace(s.projectSettingsProjectID)
	if activeID == "" {
		activeID = selectedProjectID(snapshot.State)
	}
	projects := make([]projectsettingscomponent.Project, 0, len(snapshot.State.Projects))
	for _, project := range snapshot.State.Projects {
		folders := make([]projectsettingscomponent.Folder, 0, len(project.Folders))
		for _, folder := range project.Folders {
			folders = append(folders, projectsettingscomponent.Folder{
				Path:        folder.Path,
				Label:       folder.Label,
				Description: folder.Description,
				Primary:     folder.Primary,
				Access:      folder.Access,
				Available:   folder.Available,
			})
		}
		workspaceKey := project.WorkspaceKey
		if workspaceKey == "" {
			workspaceKey = project.ID
		}
		agentID, hostLabel, remote, hostConnected := s.projectHostMeta(snapshot, project.DefaultAgentID)
		if !remote {
			for _, id := range project.AgentIDs {
				if strings.HasPrefix(strings.TrimSpace(id), "ssh:") {
					agentID, hostLabel, remote, hostConnected = s.projectHostMeta(snapshot, id)
					break
				}
			}
		}
		projects = append(projects, projectsettingscomponent.Project{
			ID:            project.ID,
			WorkspaceKey:  workspaceKey,
			Name:          project.Name,
			AgentID:       agentID,
			HostLabel:     hostLabel,
			Remote:        remote,
			HostConnected: hostConnected,
			Folders:       folders,
		})
	}
	return projectsettingscomponent.Input{
		Chrome:          s.baseChrome(),
		Projects:        projects,
		ActiveProjectID: activeID,
		Error:           snapshot.ProjectSettingsError,
		OnSelectProject: func(projectID string) {
			s.projectSettingsProjectID = projectID
			if s.bind.SelectProject != nil {
				s.bind.SelectProject(projectID)
			}
		},
		OnBack:  s.closeProjectSettings,
		OnClose: s.closeProjectSettings,
		OnOpenRemoteSettings: func() {
			s.closeProjectSettings()
			s.openSSHConnect()
		},
		OnOpenPermissions: func() {
			s.closeProjectSettings()
			s.openSettingsModalAt(settingscomponent.PermissionsTab)
		},
		OnBrowseRemote: func(agentID string, onSelect func(string)) {
			for _, host := range sidebarHosts(snapshot) {
				if host.agentID == agentID && host.remote && host.state == "online" {
					s.openRemoteFolderPickerWithCallback(host, "Select folder", onSelect)
					return
				}
			}
		},
		OnSave: func(draft projectsettingscomponent.Draft, apply bool) error {
			settings := app.ProjectWorkspaceSettings{
				WorkspaceKey: draft.WorkspaceKey,
				Name:         draft.Name,
			}
			for _, folder := range draft.Folders {
				settings.Folders = append(settings.Folders, app.ProjectFolderSettings{
					Path:        folder.Path,
					Label:       folder.Label,
					Description: folder.Description,
					Primary:     folder.Primary,
					Access:      folder.Access,
				})
			}
			if err := s.bind.SaveProjectSettings(settings); err != nil {
				return err
			}
			if apply {
				s.closeProjectSettings()
			}
			return nil
		},
	}
}

func (s *Shell) layoutProjectSettingsModal(gtx layout.Context, snapshot controller.Snapshot) layout.Dimensions {
	if s.projectSettingsComponent == nil {
		return layout.Dimensions{}
	}
	return s.projectSettingsComponent.Layout(gtx, s.projectSettingsInput(snapshot))
}
