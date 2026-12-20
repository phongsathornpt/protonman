//go:build desktop || desktop_gio

package shell

import (
	"strings"

	"gioui.org/layout"

	projectsettingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/projectsettings"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	"github.com/phongsathornpt/protonman/internal/app"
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
	if s.sshConnectOpen {
		s.closeSSHConnect()
	}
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
				Available:   folder.Available,
			})
		}
		workspaceKey := project.WorkspaceKey
		if workspaceKey == "" {
			workspaceKey = project.ID
		}
		projects = append(projects, projectsettingscomponent.Project{
			ID:           project.ID,
			WorkspaceKey: workspaceKey,
			Name:         project.Name,
			Folders:      folders,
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
