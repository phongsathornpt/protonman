package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"weak"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/acp"
	agenttool "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/agent"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/builtin"
	skilltool "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/skill"
	todotool "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/todo"
	webtool "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/tool/web"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/session"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/workspace"
	tododomain "github.com/phongsathornpt/protonman/apps/cli/internal/feature/todo"
	"github.com/phongsathornpt/protonman/apps/cli/internal/platform/checkpoint"
	"github.com/phongsathornpt/protonman/apps/cli/internal/platform/sandbox"
	"github.com/phongsathornpt/protonman/packages/shared/appdirs"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

// registryForACPSession builds a fresh filesystem boundary for one ACP session.
// cwd is always the primary root and remains the base for relative paths;
// additionalDirectories are full read/write roots when no per-folder access
// metadata is provided.
func (r *appRuntime) registryForACPSession(sessionID, cwd string, additionalDirectories []string) (tool.Registry, error) {
	folders := make([]acp.AuthorizedFolder, 0, 1+len(additionalDirectories))
	folders = append(folders, acp.AuthorizedFolder{
		Path: cwd, Access: userstores.FolderAccessReadWrite, Primary: true,
	})
	for _, root := range additionalDirectories {
		folders = append(folders, acp.AuthorizedFolder{
			Path: root, Access: userstores.FolderAccessReadWrite,
		})
	}
	return r.registryForACPSessionFolders(sessionID, cwd, folders)
}

// registryForACPSessionFolders builds a session-scoped workspace enforcing
// read_only (ws.AddReadRoot / ws.SetPrimaryReadOnly) versus read_write
// (ws.AddRoot) boundaries per folder.
func (r *appRuntime) registryForACPSessionFolders(sessionID, cwd string, folders []acp.AuthorizedFolder) (tool.Registry, error) {
	if r == nil {
		return nil, fmt.Errorf("runtime is unavailable")
	}
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		cwd = r.workDir
	}
	if cwd == "" {
		return nil, fmt.Errorf("ACP session cwd is required")
	}

	layout, err := appdirs.ResolveRuntimeLayout("", cwd)
	if err != nil {
		return nil, fmt.Errorf("resolve ACP session layout: %w", err)
	}
	r.configMu.RLock()
	protectedPaths := append([]string(nil), r.config.ProtectedPaths...)
	webFetchTimeout := r.config.Runtime.WebFetchTimeout
	sandboxName := r.config.Sandbox
	agentDefinitions := r.config.Agent.Definitions
	r.configMu.RUnlock()
	ws, err := workspace.New(cwd, protectedPaths)
	if err != nil {
		return nil, fmt.Errorf("create ACP session workspace: %w", err)
	}
	r.trackSessionWorkspaceForSession(sessionID, ws)
	if err := ws.ReserveInternalPath(layout.User.Root); err != nil {
		return nil, fmt.Errorf("reserve Protonman internal state for ACP session: %w", err)
	}
	for _, folder := range folders {
		access, err := userstores.NormalizeFolderAccess(folder.Access)
		if err != nil {
			return nil, fmt.Errorf("validate ACP session folder %q: %w", folder.Path, err)
		}
		if folder.Primary || strings.TrimSpace(folder.Path) == cwd {
			if access == userstores.FolderAccessReadOnly {
				ws.SetPrimaryReadOnly(true)
			}
			continue
		}
		if access == userstores.FolderAccessReadOnly {
			if err := ws.AddReadRoot(folder.Path); err != nil {
				return nil, fmt.Errorf("add read-only ACP session workspace root %q: %w", folder.Path, err)
			}
			continue
		}
		if err := ws.AddRoot(folder.Path); err != nil {
			return nil, fmt.Errorf("add ACP session workspace root %q: %w", folder.Path, err)
		}
	}

	// Active skill directories remain read-only even when ACP grants other
	// workspace roots full mutation access.
	if r.skills != nil {
		for _, name := range r.skills.ActivatedList() {
			item, ok := r.skills.Lookup(name)
			if !ok || strings.TrimSpace(item.BaseDir) == "" {
				continue
			}
			if err := ws.AddReadRoot(item.BaseDir); err != nil {
				return nil, fmt.Errorf("authorize active skill %q for ACP session: %w", name, err)
			}
		}
	}

	checkpointStore, err := checkpoint.NewWorkspaceFileStore(layout.User.Checkpoints, workspaceKey(cwd), ws)
	if err != nil {
		return nil, fmt.Errorf("create ACP session checkpoint store: %w", err)
	}
	sandboxProfile, err := sandbox.NewProfile(sandboxName, cwd)
	if err != nil {
		return nil, fmt.Errorf("create ACP session sandbox profile: %w", err)
	}
	launcher := sandbox.NewOSLauncher(sandboxProfile)

	resources, err := session.ResolveResources(r.sessionsRoot, sessionID)
	if err != nil {
		return nil, fmt.Errorf("resolve ACP session resources: %w", err)
	}
	ctx := context.Background()
	todoStore, err := tododomain.OpenMarkdownStore(ctx, resources.Todo)
	if err != nil {
		return nil, fmt.Errorf("open ACP session todo store: %w", err)
	}
	goal := ""
	if r.stateStore != nil {
		state, found, loadErr := r.stateStore.Load(ctx, sessionID)
		if loadErr != nil {
			return nil, loadErr
		}
		if found {
			goal = state.ActiveGoal
		}
	}
	if _, _, err := todoStore.BindGoal(ctx, goal); err != nil {
		return nil, fmt.Errorf("bind ACP session goal: %w", err)
	}

	baseRegistry, err := builtin.NewDefaultRegistry(ws,
		builtin.WithCheckpointStore(checkpointStore),
		builtin.WithSandbox(launcher),
		builtin.WithAdditionalHandlers(
			webtool.NewWebFetch(sandboxProfile.Network, webtool.WithWebFetchTimeout(webFetchTimeout)),
			todotool.NewTodoForSession(todoStore, sessionID),
			skilltool.NewActivateSkill(r.skills, ws),
			agenttool.NewWaitTool(r.coordinator),
			agenttool.NewCancelTool(r.coordinator),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("create ACP session tool registry: %w", err)
	}
	registry := agenttool.NewCapabilityRegistry(baseRegistry, r.coordinator)
	if err := baseRegistry.Register(agenttool.NewSessionSubagent(r.coordinator, buildAgentCatalog(agentDefinitions), ws, registry)); err != nil {
		return nil, fmt.Errorf("register ACP session subagent: %w", err)
	}
	return registry, nil
}

func sameWorkspaceRoot(ws *workspace.Workspace, cwd string) bool {
	if ws == nil {
		return false
	}
	trimmed := strings.TrimSpace(cwd)
	if trimmed == "" {
		return true
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return false
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return false
	}
	return filepath.Clean(resolved) == ws.Root()
}

func (r *appRuntime) workspaceForACPSession(sessionID, cwd string) (*workspace.Workspace, error) {
	if r == nil {
		return nil, nil
	}
	trimmedID := strings.TrimSpace(sessionID)
	trimmedCwd := strings.TrimSpace(cwd)
	if trimmedID != "" {
		r.sessionWorkspacesMu.Lock()
		if ref, ok := r.sessionWorkspacesByID[trimmedID]; ok {
			if ws := ref.Value(); ws != nil && sameWorkspaceRoot(ws, trimmedCwd) {
				r.sessionWorkspacesMu.Unlock()
				return ws, nil
			}
			delete(r.sessionWorkspacesByID, trimmedID)
		}
		r.sessionWorkspacesMu.Unlock()
	}
	if r.workspaceRoot != nil && (trimmedCwd == "" || sameWorkspaceRoot(r.workspaceRoot, trimmedCwd)) {
		return r.workspaceRoot, nil
	}
	if trimmedCwd == "" {
		return nil, nil
	}
	r.configMu.RLock()
	protectedPaths := append([]string(nil), r.config.ProtectedPaths...)
	r.configMu.RUnlock()
	ws, err := workspace.New(trimmedCwd, protectedPaths)
	if err != nil {
		return nil, fmt.Errorf("create ACP session workspace policy: %w", err)
	}
	if layout, layoutErr := appdirs.ResolveRuntimeLayout("", trimmedCwd); layoutErr == nil {
		if err := ws.ReserveInternalPath(layout.User.Root); err != nil {
			return nil, fmt.Errorf("reserve Protonman internal state for ACP session: %w", err)
		}
	}
	r.trackSessionWorkspaceForSession(trimmedID, ws)
	return ws, nil
}

func (r *appRuntime) trackSessionWorkspace(ws *workspace.Workspace) {
	r.trackSessionWorkspaceForSession("", ws)
}

func (r *appRuntime) trackSessionWorkspaceForSession(sessionID string, ws *workspace.Workspace) {
	if r == nil || ws == nil {
		return
	}
	r.sessionWorkspacesMu.Lock()
	defer r.sessionWorkspacesMu.Unlock()
	kept := r.sessionWorkspaces[:0]
	for _, ref := range r.sessionWorkspaces {
		if ref.Value() != nil {
			kept = append(kept, ref)
		}
	}
	r.sessionWorkspaces = append(kept, weak.Make(ws))
	for id, ref := range r.sessionWorkspacesByID {
		if ref.Value() == nil {
			delete(r.sessionWorkspacesByID, id)
		}
	}
	if trimmedID := strings.TrimSpace(sessionID); trimmedID != "" {
		if r.sessionWorkspacesByID == nil {
			r.sessionWorkspacesByID = make(map[string]weak.Pointer[workspace.Workspace])
		}
		r.sessionWorkspacesByID[trimmedID] = weak.Make(ws)
	}
}

func (r *appRuntime) updateProtectedPaths(paths []string) error {
	if r == nil {
		return nil
	}
	r.configMu.RLock()
	prev := append([]string(nil), r.config.ProtectedPaths...)
	r.configMu.RUnlock()

	updated := make([]*workspace.Workspace, 0, 4)
	rollback := func() {
		for _, ws := range updated {
			_ = ws.SetProtectedPaths(prev)
		}
	}
	if r.workspaceRoot != nil {
		if err := r.workspaceRoot.SetProtectedPaths(paths); err != nil {
			return err
		}
		updated = append(updated, r.workspaceRoot)
	}
	r.sessionWorkspacesMu.Lock()
	kept := r.sessionWorkspaces[:0]
	live := make([]*workspace.Workspace, 0, len(r.sessionWorkspaces))
	for _, ref := range r.sessionWorkspaces {
		if ws := ref.Value(); ws != nil {
			kept = append(kept, ref)
			if ws != r.workspaceRoot {
				live = append(live, ws)
			}
		}
	}
	r.sessionWorkspaces = kept
	for id, ref := range r.sessionWorkspacesByID {
		if ref.Value() == nil {
			delete(r.sessionWorkspacesByID, id)
		}
	}
	r.sessionWorkspacesMu.Unlock()
	for _, ws := range live {
		if err := ws.SetProtectedPaths(paths); err != nil {
			rollback()
			return err
		}
		updated = append(updated, ws)
	}
	return nil
}
