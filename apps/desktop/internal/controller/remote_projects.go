//go:build desktop_wails

package controller

import (
	"context"
	"errors"
	"log/slog"
	"path"
	"slices"
	"strings"
	"time"

	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

const (
	methodRemoteProjectList   = "_protonman/project/list"
	methodRemoteProjectSave   = "_protonman/project/save"
	methodRemoteProjectRemove = "_protonman/project/remove"
	methodRemoteFSListDirs    = "_protonman/fs/list_dirs"
)

// RemoteDirEntry is one directory returned by a remote ACP host.
type RemoteDirEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsGit bool   `json:"isGit,omitempty"`
}

// RemoteDirList is one directory listing returned by _protonman/fs/list_dirs.
type RemoteDirList struct {
	Path      string           `json:"path"`
	Parent    string           `json:"parent,omitempty"`
	Entries   []RemoteDirEntry `json:"entries"`
	Truncated bool             `json:"truncated,omitempty"`
}

// projectIDForAgent scopes remote SSH projects by agentID so identical paths on
// different machines never collide. Local projects use the canonical workspace
// path or UnscopedProjectID when no workspace directory is available.
func projectIDForAgent(agentID, workspace, sessionID string) string {
	agentID = strings.TrimSpace(agentID)
	if isSSHAgent(agentID) {
		return agentID + ":" + workspaceKey(workspace, sessionID)
	}
	if strings.TrimSpace(workspace) == "" {
		return UnscopedProjectID
	}
	return workspaceKey(workspace, sessionID)
}

// folderAccessMeta builds _meta.protonman.folders entries carrying per-folder
// read_only / read_write permissions alongside ACP's flat additionalDirectories.
func folderAccessMeta(project desktopstate.ProjectState, primary string, additional []string) []map[string]any {
	primary = strings.TrimSpace(primary)
	if primary == "" {
		return nil
	}
	byPath := make(map[string]desktopstate.ProjectFolder, len(project.Folders))
	for _, folder := range project.Folders {
		clean := strings.TrimSpace(folder.Path)
		if clean != "" {
			byPath[clean] = folder
		}
	}
	entryFor := func(dir string, isPrimary bool) map[string]any {
		access := userstores.FolderAccessReadWrite
		label := "Folder"
		if isPrimary {
			label = "Workspace"
		}
		if saved, ok := byPath[dir]; ok {
			if norm, err := userstores.NormalizeFolderAccess(saved.Access); err == nil {
				access = norm
			}
			if trimmed := strings.TrimSpace(saved.Label); trimmed != "" {
				label = trimmed
			}
		}
		return map[string]any{
			"path":    dir,
			"label":   label,
			"access":  access,
			"primary": isPrimary,
		}
	}
	out := make([]map[string]any, 0, 1+len(additional))
	out = append(out, entryFor(primary, true))
	for _, dir := range additional {
		trimmed := strings.TrimSpace(dir)
		if trimmed == "" || trimmed == primary {
			continue
		}
		out = append(out, entryFor(trimmed, false))
	}
	return out
}

func newSessionWorkspaceForAgent(agentID string, project desktopstate.ProjectState, hasProject bool) (string, error) {
	if !isSSHAgent(agentID) {
		return newSessionWorkspaceForProject(project, hasProject)
	}
	if !hasProject || len(project.Folders) == 0 {
		return "", errors.New("select a remote project folder first")
	}
	primaryIndex := -1
	for index, folder := range project.Folders {
		if folder.Primary {
			primaryIndex = index
			break
		}
	}
	if primaryIndex < 0 {
		primaryIndex = 0
	}
	primary := strings.TrimSpace(project.Folders[primaryIndex].Path)
	if primary == "" || !strings.HasPrefix(primary, "/") {
		return "", errors.New("remote primary project folder must be an absolute path")
	}
	return path.Clean(primary), nil
}

func projectIsRemote(project desktopstate.ProjectState) (string, bool) {
	if isSSHAgent(project.DefaultAgentID) {
		return strings.TrimSpace(project.DefaultAgentID), true
	}
	for _, id := range project.AgentIDs {
		if isSSHAgent(id) {
			return strings.TrimSpace(id), true
		}
	}
	return "", false
}

// ListRemoteDirectories calls _protonman/fs/list_dirs on a connected SSH ACP agent.
func (c *controller) ListRemoteDirectories(agentID, remotePath string) (RemoteDirList, error) {
	agentID = strings.TrimSpace(agentID)
	if !isSSHAgent(agentID) {
		return RemoteDirList{}, errors.New("remote agent id is required")
	}
	c.mu.RLock()
	client := c.clientForAgentLocked(agentID)
	c.mu.RUnlock()
	if client == nil {
		return RemoteDirList{}, errors.New("remote host is not connected")
	}
	ctx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
	defer cancel()
	var result RemoteDirList
	params := map[string]any{}
	if trimmed := strings.TrimSpace(remotePath); trimmed != "" {
		params["path"] = trimmed
	}
	if err := client.Call(ctx, methodRemoteFSListDirs, params, &result); err != nil {
		return RemoteDirList{}, err
	}
	return result, nil
}

// AddRemoteProject persists a new project on the remote ACP host and registers
// it in the desktop sidebar immediately.
func (c *controller) AddRemoteProject(agentID, remotePath, name string) error {
	agentID = strings.TrimSpace(agentID)
	remotePath = strings.TrimSpace(remotePath)
	if !isSSHAgent(agentID) {
		return errors.New("remote agent id is required")
	}
	if remotePath == "" || !strings.HasPrefix(remotePath, "/") {
		return errors.New("remote folder path must be absolute")
	}
	remotePath = path.Clean(remotePath)
	name = strings.TrimSpace(name)
	if name == "" {
		name = path.Base(remotePath)
	}
	key := projectIDForAgent(agentID, remotePath, "")
	settings := userstores.ProjectWorkspaceSettings{
		WorkspaceKey: key,
		Name:         name,
		Folders: []userstores.ProjectFolderSettings{{
			Path:    remotePath,
			Label:   "Workspace",
			Primary: true,
			Access:  userstores.FolderAccessReadWrite,
		}},
	}
	if err := c.saveRemoteProjectSettings(agentID, settings); err != nil {
		return err
	}
	c.mu.Lock()
	c.mergeRemoteProjectsLocked(agentID, []userstores.ProjectWorkspaceSettings{settings})
	c.state.ActiveProjectID = key
	c.state.ActiveAgentID = agentID
	c.revision++
	c.snapshotCache = SnapshotCache{}
	c.mu.Unlock()
	c.notify()
	return nil
}

func (c *controller) refreshProjectsForAgent(agentID string) {
	agentID = strings.TrimSpace(agentID)
	if !isSSHAgent(agentID) {
		return
	}
	c.mu.RLock()
	client := c.clientForAgentLocked(agentID)
	c.mu.RUnlock()
	if client == nil {
		return
	}
	ctx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
	defer cancel()
	var result struct {
		Projects []userstores.ProjectWorkspaceSettings `json:"projects"`
	}
	if err := client.Call(ctx, methodRemoteProjectList, map[string]any{}, &result); err != nil {
		if !isACPMethodNotFound(err) {
			slog.Debug("remote project list refresh failed", "agent_id", agentID, "err", err)
		}
		return
	}
	if len(result.Projects) == 0 {
		return
	}
	c.mu.Lock()
	if c.clientForAgentLocked(agentID) != client {
		c.mu.Unlock()
		return
	}
	c.mergeRemoteProjectsLocked(agentID, result.Projects)
	c.revision++
	c.snapshotCache = SnapshotCache{}
	c.mu.Unlock()
	c.notify()
}

func (c *controller) saveRemoteProjectSettings(agentID string, settings userstores.ProjectWorkspaceSettings) error {
	c.mu.RLock()
	client := c.clientForAgentLocked(agentID)
	c.mu.RUnlock()
	if client == nil {
		return errors.New("remote host is not connected")
	}
	ctx, cancel := context.WithTimeout(c.context(), 5*time.Second)
	defer cancel()
	var saved userstores.ProjectWorkspaceSettings
	if err := client.Call(ctx, methodRemoteProjectSave, settings, &saved); err != nil {
		return err
	}
	return nil
}

func (c *controller) removeRemoteProjectSettings(agentID, workspaceKey string) error {
	c.mu.RLock()
	client := c.clientForAgentLocked(agentID)
	c.mu.RUnlock()
	if client == nil {
		return errors.New("remote host is not connected")
	}
	ctx, cancel := context.WithTimeout(c.context(), projectSettingsTimeout)
	defer cancel()
	var result struct{}
	if err := client.Call(ctx, methodRemoteProjectRemove, map[string]any{"workspaceKey": workspaceKey}, &result); err != nil {
		return err
	}
	return nil
}

func (c *controller) mergeRemoteProjectsLocked(agentID string, remoteProjects []userstores.ProjectWorkspaceSettings) {
	for _, rp := range remoteProjects {
		projectID := strings.TrimSpace(rp.WorkspaceKey)
		if projectID == "" && len(rp.Folders) > 0 {
			projectID = projectIDForAgent(agentID, rp.Folders[0].Path, "")
		}
		if projectID == "" {
			continue
		}
		if !strings.HasPrefix(projectID, agentID+":") && isSSHAgent(agentID) {
			projectID = agentID + ":" + projectID
		}
		folders := make([]desktopstate.ProjectFolder, 0, len(rp.Folders))
		for _, f := range rp.Folders {
			access, err := userstores.NormalizeFolderAccess(f.Access)
			if err != nil {
				access = userstores.FolderAccessReadWrite
			}
			folders = append(folders, desktopstate.ProjectFolder{
				Path:        f.Path,
				Label:       f.Label,
				Description: f.Description,
				Primary:     f.Primary,
				Access:      access,
				Available:   true,
			})
		}
		idx := -1
		for i := range c.state.Projects {
			if c.state.Projects[i].ID == projectID {
				idx = i
				break
			}
		}
		if idx < 0 {
			fallbackName := projectID
			if len(folders) > 0 && strings.TrimSpace(folders[0].Path) != "" {
				fallbackName = path.Base(folders[0].Path)
			}
			c.state.Projects = append(c.state.Projects, desktopstate.ProjectState{
				ID:             projectID,
				Name:           firstNonEmpty(rp.Name, fallbackName),
				WorkspaceKey:   projectID,
				Folders:        folders,
				AgentIDs:       []string{agentID},
				DefaultAgentID: agentID,
			})
			continue
		}
		proj := &c.state.Projects[idx]
		if strings.TrimSpace(rp.Name) != "" {
			proj.Name = strings.TrimSpace(rp.Name)
		}
		proj.Folders = folders
		proj.DefaultAgentID = agentID
		if !slices.Contains(proj.AgentIDs, agentID) {
			proj.AgentIDs = append(proj.AgentIDs, agentID)
			slices.Sort(proj.AgentIDs)
		}
	}
	slices.SortFunc(c.state.Projects, func(left, right desktopstate.ProjectState) int {
		if compared := strings.Compare(left.Name, right.Name); compared != 0 {
			return compared
		}
		return strings.Compare(left.ID, right.ID)
	})
}
