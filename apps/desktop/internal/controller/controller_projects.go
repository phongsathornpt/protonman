//go:build desktop_mygo

package controller

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

const (
	// UnscopedProjectID groups local sessions that carry no workspace directory.
	UnscopedProjectID   = "project:unscoped"
	UnscopedProjectName = "General / Unscoped"
)

func projectSessions(current desktopstate.State, agentID string, remoteSessions []acpSession, defaultWorkspace string) desktopstate.State {
	previous := make(map[string]desktopstate.SessionState, len(current.Sessions))
	for _, session := range current.Sessions {
		if session.AgentID == agentID || session.AgentID == "" && agentID == ProtonmanAgentID {
			previous[session.ID] = session
		}
	}
	sessions := make([]desktopstate.SessionState, 0, max(len(remoteSessions), len(current.Sessions)))
	for _, session := range current.Sessions {
		if session.AgentID != agentID && !(session.AgentID == "" && agentID == ProtonmanAgentID) {
			sessions = append(sessions, session)
		}
	}
	for _, remote := range remoteSessions {
		if strings.TrimSpace(remote.ID) == "" {
			continue
		}
		session := previous[remote.ID]
		session.ID = remote.ID
		session.AgentID = agentID
		if updatedAt, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(remote.UpdatedAt)); err == nil && updatedAt.After(session.LastActivityAt) {
			session.LastActivityAt = updatedAt
		}
		previousTitle := session.Title
		session.Title = cleanSessionTitle(remote.Title)
		if session.Title == "" {
			session.Title = cleanSessionTitle(previousTitle)
		}
		if session.Title == "" {
			session.Title = "Session " + sessionShortID(remote.ID)
		}
		previousWorkspace := session.Workspace
		session.Workspace = strings.TrimSpace(remote.Cwd)
		if session.Workspace == "" {
			session.Workspace = previousWorkspace
		}
		if session.Workspace == "" && remote.WorkspaceKey != "" {
			if proj, ok := findLocalProjectForWorkspaceKey(current.Projects, remote.WorkspaceKey); ok && len(proj.Folders) > 0 {
				session.Workspace = proj.Folders[0].Path
			}
		}
		if session.Workspace == "" && defaultWorkspace != "" {
			wsKey := sessionWorkspaceKey(defaultWorkspace)
			canonWSKey := sessionWorkspaceKey(canonicalWorkspacePath(defaultWorkspace))
			remoteKey := strings.TrimSpace(remote.WorkspaceKey)
			if remoteKey == "" {
				if parts := strings.Split(remote.ID, "-"); len(parts) >= 2 && len(parts[1]) == 16 && isHexString(parts[1]) {
					remoteKey = parts[1]
				}
			}
			if (remoteKey == "" && isProtonmanAgent(agentID)) || remoteKey == wsKey || remoteKey == canonWSKey || remoteKey == "workspace:"+defaultWorkspace {
				session.Workspace = defaultWorkspace
			}
		}
		if len(remote.AdditionalDirectories) > 0 {
			session.AdditionalDirectories = slices.Clone(remote.AdditionalDirectories)
		}
		previousWorkspaceKey := session.WorkspaceKey
		session.WorkspaceKey = strings.TrimSpace(remote.WorkspaceKey)
		if session.WorkspaceKey == "" {
			session.WorkspaceKey = previousWorkspaceKey
		}
		if session.WorkspaceKey == "" && session.Workspace != "" {
			session.WorkspaceKey = workspaceKey(session.Workspace, remote.ID)
		}
		previousWorkspaceName := session.WorkspaceName
		session.WorkspaceName = strings.TrimSpace(remote.WorkspaceName)
		if session.WorkspaceName == "" {
			session.WorkspaceName = previousWorkspaceName
		}
		if isSSHAgent(agentID) {
			session.ProjectID = projectIDForAgent(agentID, session.Workspace, remote.ID)
		} else {
			session.ProjectID = localProjectID(session.Workspace, session.WorkspaceKey)
		}
		if session.ProjectID == UnscopedProjectID {
			session.WorkspaceName = UnscopedProjectName
		} else if session.WorkspaceName == "" {
			session.WorkspaceName = workspaceName(session.Workspace, remote.ID)
		}
		if session.Status == "" {
			session.Status = desktopstate.TaskIdle
		}
		sessions = append(sessions, session)
	}

	next := desktopstate.Reduce(current, desktopstate.Event{
		Kind:     desktopstate.EventSessionsReplaced,
		Sessions: sessions,
	})
	next.Projects = deriveProjectsPreserving(current.Projects, sessions)
	if next.ActiveSessionID == "" && len(sessions) > 0 {
		next.ActiveSessionID = sessions[0].ID
		next.ActiveAgentID = sessions[0].AgentID
	}
	for _, session := range sessions {
		if session.ID == next.ActiveSessionID && (next.ActiveAgentID == "" || session.AgentID == next.ActiveAgentID) {
			next.ActiveProjectID = session.ProjectID
			break
		}
	}
	return next
}

func deriveProjects(sessions []desktopstate.SessionState) []desktopstate.ProjectState {
	return deriveProjectsPreserving(nil, sessions)
}

func deriveProjectsPreserving(previous []desktopstate.ProjectState, sessions []desktopstate.SessionState) []desktopstate.ProjectState {
	projects := make([]desktopstate.ProjectState, 0)
	projectIndex := make(map[string]int)
	sessionLocalIDs := make(map[string]bool)
	for _, session := range sessions {
		if !isSSHAgent(session.AgentID) && strings.HasPrefix(session.ProjectID, "workspace:") {
			sessionLocalIDs[session.ProjectID] = true
		}
	}
	mergeProject := func(dst *desktopstate.ProjectState, src desktopstate.ProjectState) {
		if dst.Name == "" {
			dst.Name = src.Name
		}
		if isConcreteWorkspaceKey(src.WorkspaceKey) && !isConcreteWorkspaceKey(dst.WorkspaceKey) {
			dst.WorkspaceKey = src.WorkspaceKey
		} else if dst.WorkspaceKey == "" {
			dst.WorkspaceKey = src.WorkspaceKey
		}
		for _, folder := range src.Folders {
			addUniqueProjectFolder(dst, folder)
		}
		for _, agentID := range src.AgentIDs {
			if agentID != "" && !slices.Contains(dst.AgentIDs, agentID) {
				dst.AgentIDs = append(dst.AgentIDs, agentID)
			}
		}
		if dst.DefaultAgentID == "" {
			dst.DefaultAgentID = src.DefaultAgentID
		}
	}
	for _, project := range previous {
		targetID := project.ID
		if _, remote := projectIsRemote(project); !remote && project.ID != UnscopedProjectID {
			if primaryPath := primaryProjectFolderPath(project); primaryPath != "" {
				canonID := "workspace:" + canonicalWorkspacePath(primaryPath)
				if project.ID != canonID && (isLegacyHexWorkspaceKey(project.ID) || strings.HasPrefix(project.ID, "session:") || sessionLocalIDs[canonID]) {
					targetID = canonID
					if isConcreteWorkspaceKey(project.ID) && !isConcreteWorkspaceKey(project.WorkspaceKey) {
						project.WorkspaceKey = project.ID
					}
					project.ID = targetID
				}
			}
		}
		if existingIdx, ok := projectIndex[targetID]; ok {
			mergeProject(&projects[existingIdx], project)
			continue
		}
		projectIndex[targetID] = len(projects)
		projects = append(projects, project)
	}
	for _, session := range sessions {
		index, ok := projectIndex[session.ProjectID]
		if !ok {
			name := session.WorkspaceName
			wsKey := firstNonEmpty(session.WorkspaceKey, session.ProjectID)
			if session.ProjectID == UnscopedProjectID {
				name = UnscopedProjectName
				wsKey = UnscopedProjectID
			}
			projects = append(projects, desktopstate.ProjectState{
				ID:             session.ProjectID,
				Name:           name,
				WorkspaceKey:   wsKey,
				DefaultAgentID: session.AgentID,
			})
			index = len(projects) - 1
			projectIndex[session.ProjectID] = index
		}
		project := &projects[index]
		if project.ID == UnscopedProjectID {
			project.Name = UnscopedProjectName
			project.WorkspaceKey = UnscopedProjectID
		} else {
			if project.Name == "" {
				project.Name = session.WorkspaceName
			}
			if isConcreteWorkspaceKey(session.WorkspaceKey) && !isConcreteWorkspaceKey(project.WorkspaceKey) {
				project.WorkspaceKey = session.WorkspaceKey
			} else if project.WorkspaceKey == "" {
				project.WorkspaceKey = firstNonEmpty(session.WorkspaceKey, session.ProjectID)
			}
			if session.Workspace != "" {
				primary := len(project.Folders) == 0
				label := "Folder"
				if primary {
					label = "Workspace"
				}
				addUniqueProjectFolder(project, desktopstate.ProjectFolder{
					Path:    session.Workspace,
					Primary: primary,
					Label:   label,
				})
			}
		}
		if session.AgentID != "" && !slices.Contains(project.AgentIDs, session.AgentID) {
			project.AgentIDs = append(project.AgentIDs, session.AgentID)
		}
		if project.DefaultAgentID == "" {
			project.DefaultAgentID = session.AgentID
		}
	}
	liveProjects := make([]desktopstate.ProjectState, 0, len(projects))
	for _, project := range projects {
		if len(project.Folders) > 0 || project.DefaultAgentID != "" || len(project.AgentIDs) > 0 {
			liveProjects = append(liveProjects, project)
		}
	}
	projects = liveProjects
	for index := range projects {
		slices.Sort(projects[index].AgentIDs)
	}
	slices.SortFunc(projects, func(left, right desktopstate.ProjectState) int {
		leftUnscoped := left.ID == UnscopedProjectID
		rightUnscoped := right.ID == UnscopedProjectID
		if leftUnscoped != rightUnscoped {
			if leftUnscoped {
				return 1
			}
			return -1
		}
		if compared := strings.Compare(left.Name, right.Name); compared != 0 {
			return compared
		}
		return strings.Compare(left.ID, right.ID)
	})
	return projects
}

func addLocalSession(state desktopstate.State, sessionID, workspace, agentID string) desktopstate.State {
	next := desktopstate.CloneState(state)
	for _, session := range next.Sessions {
		if session.ID == sessionID && session.AgentID == agentID {
			return next
		}
	}
	workspace = strings.TrimSpace(workspace)
	projectID := localProjectID(workspace, "")
	if isSSHAgent(agentID) {
		projectID = projectIDForAgent(agentID, workspace, sessionID)
	}
	wsName := workspaceName(workspace, sessionID)
	wsKey := workspaceKey(workspace, sessionID)
	if projectID == UnscopedProjectID {
		wsName = UnscopedProjectName
		wsKey = UnscopedProjectID
	}
	next.Sessions = append(next.Sessions, desktopstate.SessionState{
		ID:             sessionID,
		AgentID:        agentID,
		ProjectID:      projectID,
		Title:          "Session " + sessionShortID(sessionID),
		Workspace:      workspace,
		WorkspaceKey:   wsKey,
		WorkspaceName:  wsName,
		LastActivityAt: time.Now().UTC(),
		Status:         desktopstate.TaskIdle,
	})
	next.Projects = deriveProjectsPreserving(next.Projects, next.Sessions)
	return next
}

// workspaceCandidates returns the active project's configured folder paths.
// Callers snapshot these strings under the controller lock and resolve them
// outside it, because resolution performs filesystem I/O.
func workspaceCandidates(state desktopstate.State, projectID string) []string {
	for _, project := range state.Projects {
		if project.ID != projectID {
			continue
		}
		candidates := make([]string, 0, len(project.Folders))
		for _, folder := range project.Folders {
			if path := strings.TrimSpace(folder.Path); path != "" {
				candidates = append(candidates, path)
			}
		}
		return candidates
	}
	return nil
}

// resolveSessionWorkspace returns the first candidate that still exists, the
// environment override, or the process working directory. It performs filesystem
// I/O and must never be called while holding c.mu.
func resolveSessionWorkspace(candidates []string) (string, error) {
	if override := strings.TrimSpace(os.Getenv("PROTONMAN_GIO_WORKSPACE")); override != "" {
		return existingWorkspaceDirectory(override)
	}
	if len(candidates) == 0 {
		workingDirectory, err := os.Getwd()
		if err != nil {
			return "", err
		}
		candidates = []string{workingDirectory}
	}
	for _, candidate := range candidates {
		if absolute, err := existingWorkspaceDirectory(candidate); err == nil {
			return absolute, nil
		}
	}
	return "", errors.New("choose an existing workspace directory")
}

func newSessionWorkspace(state desktopstate.State) (string, error) {
	project, ok := projectByID(state, state.ActiveProjectID)
	project.Folders = slices.Clone(project.Folders)
	return newSessionWorkspaceForProject(project, ok)
}

// additionalDirectories resolves the project's remaining folders, excluding the
// primary workspace and stale or duplicate paths. It performs filesystem I/O and
// must never be called while holding c.mu.
func additionalDirectories(candidates []string, primary string) []string {
	primary = canonicalWorkspacePath(primary)
	directories := make([]string, 0, 2)
	for _, folder := range candidates {
		candidate := strings.TrimSpace(folder)
		if candidate == "" {
			continue
		}
		// Only directories that still exist are worth authorizing; a stale
		// folder would make the child fail the whole session registration.
		resolved, err := existingWorkspaceDirectory(candidate)
		if err != nil {
			continue
		}
		if resolved == primary || slices.Contains(directories, resolved) {
			continue
		}
		directories = append(directories, resolved)
	}
	return directories
}

func projectByID(state desktopstate.State, projectID string) (desktopstate.ProjectState, bool) {
	return desktopstate.ProjectByID(state, projectID)
}

func cloneProjectStates(projects []desktopstate.ProjectState) []desktopstate.ProjectState {
	out := slices.Clone(projects)
	for index := range out {
		out[index].Folders = slices.Clone(out[index].Folders)
		out[index].AgentIDs = slices.Clone(out[index].AgentIDs)
	}
	return out
}

func existingWorkspaceDirectory(candidate string) (string, error) {
	absolute, err := filepath.Abs(strings.TrimSpace(candidate))
	if err != nil {
		return "", err
	}
	// Match workspace.New: the child's session registry canonicalizes through
	// EvalSymlinks, so the desktop must key on the resolved form too. Otherwise
	// macOS /var -> /private/var aliases hash differently on each side and the
	// child rejects resume with "belongs to another workspace".
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	absolute = filepath.Clean(resolved)
	info, err := os.Stat(absolute)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("workspace path is not a directory")
	}
	return absolute, nil
}

func canonicalWorkspacePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(path)
}

func localProjectID(workspace, sessionWSKey string) string {
	if ws := strings.TrimSpace(workspace); ws != "" {
		return "workspace:" + canonicalWorkspacePath(ws)
	}
	if key := strings.TrimSpace(sessionWSKey); key != "" && !strings.HasPrefix(key, "session:") {
		return key
	}
	return UnscopedProjectID
}

func isLegacyHexWorkspaceKey(key string) bool {
	return len(key) == 16 && isHexString(key)
}

func isConcreteWorkspaceKey(key string) bool {
	key = strings.TrimSpace(key)
	return key != "" && !strings.HasPrefix(key, "workspace:") && !strings.HasPrefix(key, "session:") && key != UnscopedProjectID
}

func primaryProjectFolderPath(project desktopstate.ProjectState) string {
	for _, folder := range project.Folders {
		if folder.Primary && strings.TrimSpace(folder.Path) != "" {
			return strings.TrimSpace(folder.Path)
		}
	}
	for _, folder := range project.Folders {
		if strings.TrimSpace(folder.Path) != "" {
			return strings.TrimSpace(folder.Path)
		}
	}
	return ""
}

func addUniqueProjectFolder(project *desktopstate.ProjectState, folder desktopstate.ProjectFolder) {
	clean := strings.TrimSpace(folder.Path)
	if clean == "" {
		return
	}
	canon := canonicalWorkspacePath(clean)
	if slices.ContainsFunc(project.Folders, func(existing desktopstate.ProjectFolder) bool {
		return existing.Path == clean || canonicalWorkspacePath(existing.Path) == canon
	}) {
		return
	}
	if len(project.Folders) == 0 {
		folder.Primary = true
		if folder.Label == "" {
			folder.Label = "Workspace"
		}
	} else {
		folder.Primary = false
		if folder.Label == "" {
			folder.Label = "Folder"
		}
	}
	folder.Path = clean
	project.Folders = append(project.Folders, folder)
}

func findLocalProjectForWorkspaceKey(projects []desktopstate.ProjectState, key string) (desktopstate.ProjectState, bool) {
	key = strings.TrimSpace(key)
	if key == "" {
		return desktopstate.ProjectState{}, false
	}
	for _, project := range projects {
		if _, remote := projectIsRemote(project); remote {
			continue
		}
		if project.ID == key || strings.TrimSpace(project.WorkspaceKey) == key {
			return project, true
		}
	}
	if !isLegacyHexWorkspaceKey(key) {
		return desktopstate.ProjectState{}, false
	}
	for _, project := range projects {
		if _, remote := projectIsRemote(project); remote {
			continue
		}
		for _, folder := range project.Folders {
			p := strings.TrimSpace(folder.Path)
			if p == "" {
				continue
			}
			if sessionWorkspaceKey(p) == key || sessionWorkspaceKey(canonicalWorkspacePath(p)) == key {
				return project, true
			}
		}
	}
	return desktopstate.ProjectState{}, false
}

func workspaceKey(workspace, sessionID string) string {
	if workspace = strings.TrimSpace(workspace); workspace != "" {
		return "workspace:" + canonicalWorkspacePath(workspace)
	}
	return "session:" + sessionID
}

func workspaceName(workspace, sessionID string) string {
	if workspace = strings.TrimSpace(workspace); workspace != "" {
		return filepath.Base(filepath.Clean(workspace))
	}
	return "Session " + sessionShortID(sessionID)
}

func sessionWorkspaceKey(workDir string) string {
	workDir = strings.TrimSpace(workDir)
	if workDir == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(filepath.Clean(workDir)))
	return hex.EncodeToString(digest[:8])
}

func sessionWorkspaceKeyFromSession(session desktopstate.SessionState) string {
	key := strings.TrimSpace(session.WorkspaceKey)
	if len(key) == 16 && isHexString(key) {
		return key
	}
	if strings.HasPrefix(session.ID, "workspace-") {
		parts := strings.Split(session.ID, "-")
		if len(parts) >= 2 && len(parts[1]) == 16 && isHexString(parts[1]) {
			return parts[1]
		}
	}
	return ""
}

func isHexString(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func equalSubagentStates(a, b []desktopstate.SubagentState) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Profile != b[i].Profile || a[i].Task != b[i].Task ||
			a[i].Summary != b[i].Summary || a[i].Status != b[i].Status || !slices.Equal(a[i].Steps, b[i].Steps) {
			return false
		}
	}
	return true
}

func cloneSubagentStates(items []desktopstate.SubagentState) []desktopstate.SubagentState {
	if items == nil {
		return nil
	}
	out := slices.Clone(items)
	for i := range out {
		out[i].Steps = slices.Clone(out[i].Steps)
	}
	return out
}
