//go:build desktop_wails

package controller

import (
	"context"
	"errors"
	"strings"
	"time"

	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

const projectSettingsTimeout = 5 * time.Second

// SetProjectSettings installs the desktop project-settings service and loads
// persisted folder configuration. It is safe to call after controller.New.
func (c *controller) SetProjectSettings(settings userstores.ProjectSettings) {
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
	c.projectSettingsValues = userstores.CloneProjectSettings(items)
	c.projectSettingsError = ""
	c.applyProjectSettingsLocked()
	c.revision++
	c.mu.Unlock()
	c.refreshProjectAvailability()
	c.notify()
}

func (c *controller) matchingProjectSettingsKeyLocked(project desktopstate.ProjectState) string {
	if len(c.projectSettingsValues) == 0 {
		return ""
	}
	if _, ok := c.projectSettingsValues[project.ID]; ok {
		return project.ID
	}
	if wsKey := strings.TrimSpace(project.WorkspaceKey); wsKey != "" {
		if _, ok := c.projectSettingsValues[wsKey]; ok {
			return wsKey
		}
	}
	if _, remote := projectIsRemote(project); remote || project.ID == UnscopedProjectID {
		return ""
	}
	for _, folder := range project.Folders {
		p := strings.TrimSpace(folder.Path)
		if p == "" {
			continue
		}
		for _, candidate := range []string{sessionWorkspaceKey(p), sessionWorkspaceKey(canonicalWorkspacePath(p))} {
			if candidate != "" {
				if _, ok := c.projectSettingsValues[candidate]; ok {
					return candidate
				}
			}
		}
	}
	return ""
}

// applyProjectSettingsLocked overlays persisted project names and folder lists
// onto projects derived from the ACP session list. The caller must hold c.mu.
func (c *controller) applyProjectSettingsLocked() {
	if len(c.projectSettingsValues) == 0 {
		return
	}
	for index := range c.state.Projects {
		project := &c.state.Projects[index]
		matchedKey := c.matchingProjectSettingsKeyLocked(*project)
		if matchedKey == "" {
			continue
		}
		saved := c.projectSettingsValues[matchedKey]
		if name := strings.TrimSpace(saved.Name); name != "" {
			project.Name = name
		}
		if isConcreteWorkspaceKey(matchedKey) && !isConcreteWorkspaceKey(project.WorkspaceKey) {
			project.WorkspaceKey = matchedKey
		} else if project.WorkspaceKey == "" {
			project.WorkspaceKey = firstNonEmpty(saved.WorkspaceKey, matchedKey, project.ID)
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
			access, _ := userstores.NormalizeFolderAccess(folder.Access)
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
func (c *controller) SaveProjectSettings(settings userstores.ProjectWorkspaceSettings) error {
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
	if projectID == UnscopedProjectID {
		c.mu.RUnlock()
		err := errors.New("unscoped sessions do not have configurable project folders")
		c.setProjectSettingsError(err)
		return err
	}
	project, hasProject := projectByID(c.state, projectID)
	if !hasProject {
		for _, p := range c.state.Projects {
			if strings.TrimSpace(p.WorkspaceKey) == projectID {
				project = p
				hasProject = true
				break
			}
		}
	}
	saveKey := projectID
	if hasProject {
		if _, remote := projectIsRemote(project); !remote {
			if matched := c.matchingProjectSettingsKeyLocked(project); matched != "" {
				saveKey = matched
			} else if isConcreteWorkspaceKey(project.WorkspaceKey) {
				saveKey = strings.TrimSpace(project.WorkspaceKey)
			}
		}
	}
	existing := userstores.CloneProjectSettings(c.projectSettingsValues)
	c.mu.RUnlock()

	settings.WorkspaceKey = saveKey
	normalized, err := userstores.NormalizeProjectWorkspaceSettings(saveKey, settings)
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
			c.mergeRemoteProjectsLocked(agentID, []userstores.ProjectWorkspaceSettings{normalized})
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
	existing[saveKey] = normalized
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

// RemoveProject removes a project's persisted configuration and drops it from
// the desktop sidebar list without deleting files or session history on disk.
func (c *controller) RemoveProject(workspaceKey string) error {
	if c == nil {
		return errors.New("desktop controller is unavailable")
	}
	key := strings.TrimSpace(workspaceKey)
	if key == "" {
		return errors.New("project key is required")
	}
	c.projectSettingsSaveMu.Lock()
	defer c.projectSettingsSaveMu.Unlock()

	c.mu.RLock()
	service := c.projectSettings
	project, hasProject := projectByID(c.state, key)
	if !hasProject {
		for _, p := range c.state.Projects {
			if strings.TrimSpace(p.WorkspaceKey) == key {
				project = p
				hasProject = true
				break
			}
		}
	}
	targetID := key
	var matchedKey, projectWSKey string
	if hasProject {
		if strings.TrimSpace(project.ID) != "" {
			targetID = project.ID
		}
		projectWSKey = strings.TrimSpace(project.WorkspaceKey)
		matchedKey = c.matchingProjectSettingsKeyLocked(project)
	}
	existing := userstores.CloneProjectSettings(c.projectSettingsValues)
	c.mu.RUnlock()

	if hasProject {
		if agentID, remote := projectIsRemote(project); remote {
			if err := c.removeRemoteProjectSettings(agentID, targetID); err != nil {
				c.setProjectSettingsError(err)
				return err
			}
			c.mu.Lock()
			c.removeProjectFromStateLocked(targetID, key)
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
	delete(existing, targetID)
	delete(existing, key)
	if matchedKey != "" {
		delete(existing, matchedKey)
	}
	if projectWSKey != "" {
		delete(existing, projectWSKey)
	}
	ctx, cancel := context.WithTimeout(c.context(), projectSettingsTimeout)
	defer cancel()
	if err := service.Save(ctx, existing); err != nil {
		c.setProjectSettingsError(err)
		return err
	}
	c.mu.Lock()
	c.projectSettingsValues = existing
	c.removeProjectFromStateLocked(targetID, key)
	c.projectSettingsError = ""
	c.revision++
	c.snapshotCache = SnapshotCache{}
	c.mu.Unlock()
	c.notify()
	return nil
}

func (c *controller) removeProjectFromStateLocked(targetID, workspaceKey string) {
	kept := make([]desktopstate.ProjectState, 0, len(c.state.Projects))
	for _, p := range c.state.Projects {
		if p.ID == targetID || p.ID == workspaceKey || (workspaceKey != "" && p.WorkspaceKey == workspaceKey) {
			continue
		}
		kept = append(kept, p)
	}
	c.state.Projects = kept
	if c.state.ActiveProjectID == targetID || c.state.ActiveProjectID == workspaceKey {
		c.state.ActiveProjectID = ""
		c.state.ActiveSessionID = ""
		if len(kept) > 0 {
			c.state.ActiveProjectID = kept[0].ID
		}
	}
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
