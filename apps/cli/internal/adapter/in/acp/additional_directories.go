package acp

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

// AuthorizedFolder carries per-folder access metadata for an ACP session.
// Access is userstores.FolderAccessReadOnly ("read_only") or userstores.FolderAccessReadWrite
// ("read_write"). When clients omit _meta.protonman.folders, additionalDirectories
// default to read_write for backward compatibility with ACP v1.
type AuthorizedFolder struct {
	Path    string `json:"path"`
	Label   string `json:"label,omitempty"`
	Access  string `json:"access,omitempty"`
	Primary bool   `json:"primary,omitempty"`
}

func parseAuthorizedFolders(cwd string, directories []string, meta Meta) ([]AuthorizedFolder, error) {
	accessByPath := make(map[string]AuthorizedFolder)
	if raw := meta["protonman"]; len(raw) > 0 {
		var envelope struct {
			Folders []AuthorizedFolder `json:"folders"`
		}
		if err := json.Unmarshal(raw, &envelope); err == nil {
			for _, f := range envelope.Folders {
				p := strings.TrimSpace(f.Path)
				if p == "" || !filepath.IsAbs(p) {
					continue
				}
				clean := filepath.Clean(p)
				access, err := userstores.NormalizeFolderAccess(f.Access)
				if err != nil {
					return nil, fmt.Errorf("folder %q: %w", clean, err)
				}
				f.Path = clean
				f.Access = access
				f.Label = strings.TrimSpace(f.Label)
				accessByPath[clean] = f
			}
		}
	}

	out := make([]AuthorizedFolder, 0, 1+len(directories))
	primary := AuthorizedFolder{
		Path:    cwd,
		Label:   "Workspace",
		Access:  userstores.FolderAccessReadWrite,
		Primary: true,
	}
	if override, ok := accessByPath[cwd]; ok {
		primary.Access = override.Access
		if override.Label != "" {
			primary.Label = override.Label
		}
	}
	out = append(out, primary)

	for _, dir := range directories {
		entry := AuthorizedFolder{
			Path:   dir,
			Label:  "Folder",
			Access: userstores.FolderAccessReadWrite,
		}
		if override, ok := accessByPath[dir]; ok {
			entry.Access = override.Access
			if override.Label != "" {
				entry.Label = override.Label
			}
		}
		out = append(out, entry)
	}
	return out, nil
}

func writableRootsFromFolders(cwd string, folders []AuthorizedFolder) (string, []string) {
	if len(folders) == 0 {
		return cwd, nil
	}
	primaryWritable := ""
	extra := make([]string, 0, len(folders))
	for _, f := range folders {
		if f.Access == userstores.FolderAccessReadOnly {
			continue
		}
		if f.Primary || f.Path == cwd {
			primaryWritable = f.Path
			continue
		}
		extra = append(extra, f.Path)
	}
	return primaryWritable, extra
}

func cloneAuthorizedFolders(in []AuthorizedFolder) []AuthorizedFolder {
	if len(in) == 0 {
		return nil
	}
	return append([]AuthorizedFolder(nil), in...)
}

func sameAuthorizedFolders(left, right []AuthorizedFolder) bool {
	return slices.Equal(left, right)
}

func normalizeSessionDirectories(cwd string, directories []string) (string, []string, error) {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return "", nil, fmt.Errorf("cwd is required")
	}
	if !filepath.IsAbs(cwd) {
		return "", nil, fmt.Errorf("cwd %q must be absolute", cwd)
	}
	cwd = filepath.Clean(cwd)

	out := make([]string, 0, len(directories))
	seen := make(map[string]struct{}, len(directories))
	for i, raw := range directories {
		dir := strings.TrimSpace(raw)
		if dir == "" {
			return "", nil, fmt.Errorf("additionalDirectories[%d] must be non-empty", i)
		}
		if !filepath.IsAbs(dir) {
			return "", nil, fmt.Errorf("additionalDirectories[%d] %q must be absolute", i, dir)
		}
		dir = filepath.Clean(dir)
		if dir == cwd {
			continue
		}
		if _, duplicate := seen[dir]; duplicate {
			continue
		}
		seen[dir] = struct{}{}
		out = append(out, dir)
	}
	return cwd, out, nil
}

func cloneDirectories(in []string) []string {
	return append([]string(nil), in...)
}

func sameDirectories(left, right []string) bool {
	return slices.Equal(left, right)
}

func sessionIsActive(sess *Session) bool {
	if sess == nil {
		return false
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return sess.active
}
