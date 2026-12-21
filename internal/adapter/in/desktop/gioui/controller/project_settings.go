//go:build desktop || desktop_gio

package controller

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/internal/app"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

const projectSettingsTimeout = 5 * time.Second

// SetProjectSettings installs the desktop project-settings service and loads
// persisted folder configuration. It is safe to call after controller.New.
func (c *controller) SetProjectSettings(settings app.ProjectSettings) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.projectSettings = settings
	c.mu.Unlock()
	if settings.Available() {
		c.loadProjectSettings()
	}
}

func (c *controller) loadProjectSettings() {
	c.mu.RLock()
	settings := c.projectSettings
	c.mu.RUnlock()
	if !settings.Available() {
		return
	}
	ctx, cancel := context.WithTimeout(c.context(), projectSettingsTimeout)
	defer cancel()
	items, err := settings.Load(ctx)
	if err != nil {
		c.mu.Lock()
		c.projectSettingsError = compactError(err)
		c.revision++
		c.mu.Unlock()
		c.notify()
		return
	}
	c.mu.Lock()
	c.projectSettingsValues = app.CloneProjectSettings(items)
	c.projectSettingsError = ""
	c.applyProjectSettingsLocked()
	c.revision++
	c.mu.Unlock()
	c.refreshProjectAvailability()
	c.notify()
}

// applyProjectSettingsLocked overlays persisted project names and folder lists
// onto projects derived from the ACP session list. The caller must hold c.mu.
func (c *controller) applyProjectSettingsLocked() {
	if len(c.projectSettingsValues) == 0 {
		return
	}
	for index := range c.state.Projects {
		project := &c.state.Projects[index]
		saved, ok := c.projectSettingsValues[project.ID]
		if !ok {
			continue
		}
		if name := strings.TrimSpace(saved.Name); name != "" {
			project.Name = name
		}
		if project.WorkspaceKey == "" {
			project.WorkspaceKey = firstNonEmpty(saved.WorkspaceKey, project.ID)
		}
		if len(saved.Folders) == 0 {
			continue
		}
		availability := make(map[string]bool, len(project.Folders))
		for _, folder := range project.Folders {
			availability[folder.Path] = folder.Available
		}
		folders := make([]desktopstate.ProjectFolder, 0, len(saved.Folders))
		for _, folder := range saved.Folders {
			access, _ := app.NormalizeFolderAccess(folder.Access)
			folders = append(folders, desktopstate.ProjectFolder{
				Path:        folder.Path,
				Primary:     folder.Primary,
				Label:       folder.Label,
				Description: folder.Description,
				Access:      access,
				Available:   availability[folder.Path],
			})
		}
		project.Folders = folders
	}
}

// refreshProjectAvailability probes each configured folder outside c.mu and
// publishes availability changes to the next presentation snapshot.
func (c *controller) refreshProjectAvailability() {
	c.mu.RLock()
	paths := make(map[string]struct{})
	for _, project := range c.state.Projects {
		if _, remote := projectIsRemote(project); remote {
			continue
		}
		for _, folder := range project.Folders {
			if path := strings.TrimSpace(folder.Path); path != "" {
				paths[path] = struct{}{}
			}
		}
	}
	c.mu.RUnlock()
	if len(paths) == 0 {
		return
	}
	availability := make(map[string]bool, len(paths))
	for path := range paths {
		availability[path] = projectFolderAvailable(path)
	}
	c.mu.Lock()
	changed := false
	for index := range c.state.Projects {
		if _, remote := projectIsRemote(c.state.Projects[index]); remote {
			continue
		}
		for folderIndex := range c.state.Projects[index].Folders {
			folder := &c.state.Projects[index].Folders[folderIndex]
			available := availability[folder.Path]
			if folder.Available != available {
				folder.Available = available
				changed = true
			}
		}
	}
	if changed {
		c.revision++
	}
	c.mu.Unlock()
	if changed {
		c.notify()
	}
}

// SaveProjectSettings validates and persists one project's folder settings.
// Existing sessions keep their snapshotted Workspace/AdditionalDirectories;
// only newly created sessions consume the updated folder list.
func (c *controller) SaveProjectSettings(settings app.ProjectWorkspaceSettings) error {
	if c == nil {
		return errors.New("desktop controller is unavailable")
	}
	c.projectSettingsSaveMu.Lock()
	defer c.projectSettingsSaveMu.Unlock()

	c.mu.RLock()
	service := c.projectSettings
	projectID := strings.TrimSpace(settings.WorkspaceKey)
	if projectID == "" {
		projectID = strings.TrimSpace(c.state.ActiveProjectID)
	}
	project, hasProject := projectByID(c.state, projectID)
	existing := app.CloneProjectSettings(c.projectSettingsValues)
	c.mu.RUnlock()

	settings.WorkspaceKey = projectID
	normalized, err := app.NormalizeProjectWorkspaceSettings(projectID, settings)
	if err != nil {
		return err
	}
	if hasProject {
		if agentID, remote := projectIsRemote(project); remote {
			if err := c.saveRemoteProjectSettings(agentID, normalized); err != nil {
				c.setProjectSettingsError(err)
				return err
			}
			c.mu.Lock()
			c.mergeRemoteProjectsLocked(agentID, []app.ProjectWorkspaceSettings{normalized})
			c.projectSettingsError = ""
			c.revision++
			c.snapshotCache = SnapshotCache{}
			c.mu.Unlock()
			c.notify()
			return nil
		}
	}
	if !service.Available() {
		err := errors.New("project settings are unavailable")
		c.setProjectSettingsError(err)
		return err
	}
	existing[projectID] = normalized
	ctx, cancel := context.WithTimeout(c.context(), projectSettingsTimeout)
	defer cancel()
	if err := service.Save(ctx, existing); err != nil {
		c.setProjectSettingsError(err)
		return err
	}
	c.mu.Lock()
	c.projectSettingsValues = existing
	c.projectSettingsError = ""
	c.applyProjectSettingsLocked()
	c.revision++
	c.mu.Unlock()
	c.refreshProjectAvailability()
	c.notify()
	return nil
}

func (c *controller) setProjectSettingsError(err error) {
	c.mu.Lock()
	c.projectSettingsError = compactError(err)
	c.revision++
	c.mu.Unlock()
	c.notify()
}

func projectFolderAvailable(path string) bool {
	_, err := existingWorkspaceDirectory(path)
	return err == nil
}

// RefreshProjectAvailability probes configured project folders and publishes
// availability changes to the current snapshot.
func (c *controller) RefreshProjectAvailability() {
	if c == nil {
		return
	}
	c.refreshProjectAvailability()
}
