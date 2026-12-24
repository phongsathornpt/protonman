package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

const (
	methodProjectList   = "_protonman/project/list"
	methodProjectSave   = "_protonman/project/save"
	methodProjectRemove = "_protonman/project/remove"
	methodFSListDirs    = "_protonman/fs/list_dirs"

	maxRemoteDirEntries = 256
)

// DirEntry describes one directory returned by _protonman/fs/list_dirs.
type DirEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsGit bool   `json:"isGit,omitempty"`
}

// ListDirsResult is the response payload for _protonman/fs/list_dirs.
type ListDirsResult struct {
	Path      string     `json:"path"`
	Parent    string     `json:"parent,omitempty"`
	Entries   []DirEntry `json:"entries"`
	Truncated bool       `json:"truncated,omitempty"`
}

// ProjectListResult is the response payload for _protonman/project/list.
type ProjectListResult struct {
	Projects []userstores.ProjectWorkspaceSettings `json:"projects"`
}

// WithProjectSettings wires project persistence into the ACP server so remote
// clients can manage multi-folder projects on this host.
func WithProjectSettings(settings userstores.ProjectSettings) Option {
	return func(s *Server) {
		if settings.Available() {
			s.projectSettings = settings
		}
	}
}

func (s *Server) dispatchProjects(ctx context.Context, request RPCRequest) (any, bool, error) {
	switch request.Method {
	case methodProjectList:
		if !s.projectSettings.Available() {
			return nil, true, errors.New("project settings are unavailable")
		}
		items, err := s.projectSettings.Load(ctx)
		if err != nil {
			return nil, true, err
		}
		list := make([]userstores.ProjectWorkspaceSettings, 0, len(items))
		for _, item := range items {
			list = append(list, item)
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].Name != list[j].Name {
				return list[i].Name < list[j].Name
			}
			return list[i].WorkspaceKey < list[j].WorkspaceKey
		})
		return ProjectListResult{Projects: list}, true, nil

	case methodProjectSave:
		if !s.projectSettings.Available() {
			return nil, true, errors.New("project settings are unavailable")
		}
		var params userstores.ProjectWorkspaceSettings
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, true, invalidParams(fmt.Errorf("decode %s: %w", methodProjectSave, err))
		}
		normalized, err := userstores.NormalizeProjectWorkspaceSettings(params.WorkspaceKey, params)
		if err != nil {
			return nil, true, invalidParams(err)
		}
		existing, err := s.projectSettings.Load(ctx)
		if err != nil {
			return nil, true, err
		}
		existing[normalized.WorkspaceKey] = normalized
		if err := s.projectSettings.Save(ctx, existing); err != nil {
			return nil, true, err
		}
		return normalized, true, nil

	case methodProjectRemove:
		if !s.projectSettings.Available() {
			return nil, true, errors.New("project settings are unavailable")
		}
		var params struct {
			WorkspaceKey string `json:"workspaceKey"`
		}
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, true, invalidParams(fmt.Errorf("decode %s: %w", methodProjectRemove, err))
		}
		key := strings.TrimSpace(params.WorkspaceKey)
		if key == "" {
			return nil, true, invalidParams(errors.New("workspaceKey is required"))
		}
		existing, err := s.projectSettings.Load(ctx)
		if err != nil {
			return nil, true, err
		}
		delete(existing, key)
		if err := s.projectSettings.Save(ctx, existing); err != nil {
			return nil, true, err
		}
		return map[string]any{"removed": key}, true, nil

	case methodFSListDirs:
		if err := s.requireAuthenticated(ctx); err != nil {
			return nil, true, err
		}
		var params struct {
			Path string `json:"path"`
		}
		if len(request.Params) > 0 {
			if err := json.Unmarshal(request.Params, &params); err != nil {
				return nil, true, invalidParams(fmt.Errorf("decode %s: %w", methodFSListDirs, err))
			}
		}
		res, err := listDirectoriesForBrowser(params.Path)
		if err != nil {
			return nil, true, err
		}
		return res, true, nil

	default:
		return nil, false, nil
	}
}

func listDirectoriesForBrowser(rawPath string) (ListDirsResult, error) {
	target := strings.TrimSpace(rawPath)
	if target == "" {
		home, err := os.UserHomeDir()
		if err != nil || strings.TrimSpace(home) == "" {
			return ListDirsResult{}, invalidParams(errors.New("path is required"))
		}
		target = home
	}
	if !filepath.IsAbs(target) {
		return ListDirsResult{}, invalidParams(fmt.Errorf("path %q must be absolute", target))
	}
	clean := filepath.Clean(target)
	resolved, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return ListDirsResult{}, fmt.Errorf("stat directory %q: %w", clean, err)
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return ListDirsResult{}, invalidParams(fmt.Errorf("path %q is not a directory", clean))
	}
	dirEntries, err := os.ReadDir(resolved)
	if err != nil {
		return ListDirsResult{}, fmt.Errorf("read directory %q: %w", resolved, err)
	}
	entries := make([]DirEntry, 0, min(len(dirEntries), maxRemoteDirEntries))
	truncated := false
	for _, entry := range dirEntries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if !entry.IsDir() {
			// Follow symlinks only if they resolve to a real directory.
			if entry.Type()&os.ModeSymlink == 0 {
				continue
			}
			subInfo, statErr := os.Stat(filepath.Join(resolved, name))
			if statErr != nil || !subInfo.IsDir() {
				continue
			}
		}
		if len(entries) >= maxRemoteDirEntries {
			truncated = true
			break
		}
		full := filepath.Join(resolved, name)
		_, gitErr := os.Stat(filepath.Join(full, ".git"))
		entries = append(entries, DirEntry{
			Name:  name,
			Path:  full,
			IsGit: gitErr == nil,
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	parent := filepath.Dir(resolved)
	if parent == resolved {
		parent = ""
	}
	return ListDirsResult{
		Path:      resolved,
		Parent:    parent,
		Entries:   entries,
		Truncated: truncated,
	}, nil
}
