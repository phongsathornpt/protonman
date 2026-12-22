package userstores

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxProjectSettingsEntries        = 128
	maxProjectFolders                = 16
	maxProjectNameRunes              = 120
	maxProjectFolderLabelRunes       = 32
	maxProjectFolderDescriptionRunes = 200
	maxProjectFolderPathBytes        = 4096
	maxProjectKeyBytes               = 256
)

const (
	FolderAccessReadOnly  = "read_only"
	FolderAccessReadWrite = "read_write"
)

// NormalizeFolderAccess validates and normalizes a folder access level.
// An empty value defaults to read_write to keep legacy persisted project
// settings backward compatible.
func NormalizeFolderAccess(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", FolderAccessReadWrite:
		return FolderAccessReadWrite, nil
	case FolderAccessReadOnly:
		return FolderAccessReadOnly, nil
	default:
		return "", fmt.Errorf("invalid folder access %q (want %q or %q)", raw, FolderAccessReadOnly, FolderAccessReadWrite)
	}
}

// ProjectFolderSettings is one folder associated with a desktop project.
// The primary folder becomes the ACP session cwd; every other available folder
// is shared with supporting agents as an additional directory. Access controls
// whether tools may mutate files below that folder (read_only vs read_write).
type ProjectFolderSettings struct {
	Path        string `json:"path"`
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
	Primary     bool   `json:"primary,omitempty"`
	Access      string `json:"access,omitempty"`
}

// ProjectWorkspaceSettings is the desktop-owned multi-folder project configuration.
type ProjectWorkspaceSettings struct {
	WorkspaceKey string                  `json:"workspaceKey"`
	Name         string                  `json:"name,omitempty"`
	Folders      []ProjectFolderSettings `json:"folders,omitempty"`
}

// ProjectWorkspaceSettingsRepository persists desktop project workspace settings.
type ProjectWorkspaceSettingsRepository interface {
	Load(context.Context) (map[string]ProjectWorkspaceSettings, error)
	Save(context.Context, map[string]ProjectWorkspaceSettings) error
}

// ProjectSettings owns validation and persistence of desktop project folders.
type ProjectSettings struct {
	repository ProjectWorkspaceSettingsRepository
}

func NewProjectSettings(repository ProjectWorkspaceSettingsRepository) ProjectSettings {
	return ProjectSettings{repository: repository}
}

func (p ProjectSettings) Available() bool {
	return p.repository != nil
}

func (p ProjectSettings) Load(ctx context.Context) (map[string]ProjectWorkspaceSettings, error) {
	if p.repository == nil {
		return nil, fmt.Errorf("project settings repository is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	items, err := p.repository.Load(ctx)
	if err != nil {
		return nil, err
	}
	return NormalizeProjectSettings(items)
}

func (p ProjectSettings) Save(ctx context.Context, items map[string]ProjectWorkspaceSettings) error {
	if p.repository == nil {
		return fmt.Errorf("project settings repository is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	normalized, err := NormalizeProjectSettings(items)
	if err != nil {
		return err
	}
	return p.repository.Save(ctx, normalized)
}

// NormalizeProjectSettings validates and clones every persisted project entry.
// Invalid persisted data fails closed instead of being silently rewritten.
func NormalizeProjectSettings(items map[string]ProjectWorkspaceSettings) (map[string]ProjectWorkspaceSettings, error) {
	if len(items) == 0 {
		return map[string]ProjectWorkspaceSettings{}, nil
	}
	if len(items) > maxProjectSettingsEntries {
		return nil, fmt.Errorf("too many project settings (max %d)", maxProjectSettingsEntries)
	}
	keys := make([]string, 0, len(items))
	for key := range items {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	out := make(map[string]ProjectWorkspaceSettings, len(items))
	for _, rawKey := range keys {
		key := strings.TrimSpace(rawKey)
		if key == "" {
			return nil, fmt.Errorf("project settings key must not be empty")
		}
		if len(key) > maxProjectKeyBytes {
			return nil, fmt.Errorf("project settings key %q exceeds %d bytes", key, maxProjectKeyBytes)
		}
		if _, exists := out[key]; exists {
			return nil, fmt.Errorf("duplicate project settings key %q", key)
		}
		normalized, err := NormalizeProjectWorkspaceSettings(key, items[rawKey])
		if err != nil {
			return nil, fmt.Errorf("project %q: %w", key, err)
		}
		out[key] = normalized
	}
	return out, nil
}

// NormalizeProjectWorkspaceSettings validates one project's folders and fills
// deterministic defaults: exactly one primary folder (the first when omitted),
// canonical absolute paths, unique paths, and non-empty labels.
func NormalizeProjectWorkspaceSettings(key string, item ProjectWorkspaceSettings) (ProjectWorkspaceSettings, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return ProjectWorkspaceSettings{}, fmt.Errorf("workspace key is required")
	}
	if len(key) > maxProjectKeyBytes {
		return ProjectWorkspaceSettings{}, fmt.Errorf("workspace key exceeds %d bytes", maxProjectKeyBytes)
	}
	workspaceKey := strings.TrimSpace(item.WorkspaceKey)
	if workspaceKey != "" && workspaceKey != key {
		return ProjectWorkspaceSettings{}, fmt.Errorf("workspace key %q does not match project key %q", workspaceKey, key)
	}
	name := strings.TrimSpace(item.Name)
	if utf8.RuneCountInString(name) > maxProjectNameRunes {
		return ProjectWorkspaceSettings{}, fmt.Errorf("project name exceeds %d characters", maxProjectNameRunes)
	}
	if len(item.Folders) == 0 {
		return ProjectWorkspaceSettings{}, fmt.Errorf("at least one folder path is required")
	}
	if len(item.Folders) > maxProjectFolders {
		return ProjectWorkspaceSettings{}, fmt.Errorf("too many folders (max %d)", maxProjectFolders)
	}

	primaryIndex := -1
	for index, folder := range item.Folders {
		if !folder.Primary {
			continue
		}
		if primaryIndex >= 0 {
			return ProjectWorkspaceSettings{}, fmt.Errorf("multiple primary folders are not allowed")
		}
		primaryIndex = index
	}
	if primaryIndex < 0 {
		primaryIndex = 0
	}

	folders := make([]ProjectFolderSettings, 0, len(item.Folders))
	seenPaths := make(map[string]struct{}, len(item.Folders))
	for index, folder := range item.Folders {
		rawPath := strings.TrimSpace(folder.Path)
		if rawPath == "" {
			return ProjectWorkspaceSettings{}, fmt.Errorf("folder path at index %d must not be empty", index)
		}
		if len(rawPath) > maxProjectFolderPathBytes {
			return ProjectWorkspaceSettings{}, fmt.Errorf("folder path at index %d exceeds %d bytes", index, maxProjectFolderPathBytes)
		}
		if !filepath.IsAbs(rawPath) {
			return ProjectWorkspaceSettings{}, fmt.Errorf("folder path %q must be absolute", rawPath)
		}
		cleanPath := filepath.Clean(rawPath)
		if _, duplicate := seenPaths[cleanPath]; duplicate {
			return ProjectWorkspaceSettings{}, fmt.Errorf("duplicate folder path %q", cleanPath)
		}
		seenPaths[cleanPath] = struct{}{}

		label := strings.TrimSpace(folder.Label)
		if label == "" {
			if index == primaryIndex {
				label = "Workspace"
			} else {
				label = "Folder"
			}
		}
		if utf8.RuneCountInString(label) > maxProjectFolderLabelRunes {
			return ProjectWorkspaceSettings{}, fmt.Errorf("folder label for %q exceeds %d characters", cleanPath, maxProjectFolderLabelRunes)
		}
		description := strings.TrimSpace(folder.Description)
		if utf8.RuneCountInString(description) > maxProjectFolderDescriptionRunes {
			return ProjectWorkspaceSettings{}, fmt.Errorf("folder description for %q exceeds %d characters", cleanPath, maxProjectFolderDescriptionRunes)
		}
		access, err := NormalizeFolderAccess(folder.Access)
		if err != nil {
			return ProjectWorkspaceSettings{}, fmt.Errorf("folder %q: %w", cleanPath, err)
		}
		folders = append(folders, ProjectFolderSettings{
			Path:        cleanPath,
			Label:       label,
			Description: description,
			Primary:     index == primaryIndex,
			Access:      access,
		})
	}
	return ProjectWorkspaceSettings{
		WorkspaceKey: key,
		Name:         name,
		Folders:      folders,
	}, nil
}

// CloneProjectSettings returns a deep copy of the settings map and folder slices.
func CloneProjectSettings(items map[string]ProjectWorkspaceSettings) map[string]ProjectWorkspaceSettings {
	if len(items) == 0 {
		return map[string]ProjectWorkspaceSettings{}
	}
	out := make(map[string]ProjectWorkspaceSettings, len(items))
	for key, item := range items {
		item.Folders = slices.Clone(item.Folders)
		out[key] = item
	}
	return out
}
