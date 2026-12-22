package checkpoint

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/session"
)

// LookupWorkspaceRoot returns the workspace root recorded by the most recent
// checkpoint for workspaceKey. Legacy session state may omit workspace_path;
// checkpoint records preserve the root for workspaces that have been edited.
func LookupWorkspaceRoot(ctx context.Context, checkpointsRoot, workspaceKey string) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	key := strings.TrimSpace(workspaceKey)
	if key == "" || filepath.Base(key) != key || key == "." || key == ".." {
		return "", false, fmt.Errorf("invalid checkpoint workspace key %q", workspaceKey)
	}
	if strings.TrimSpace(checkpointsRoot) == "" {
		return "", false, nil
	}
	dir := filepath.Join(checkpointsRoot, "workspace-"+key)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read workspace checkpoints: %w", err)
	}
	type checkpointFile struct {
		name    string
		modTime time.Time
	}
	files := make([]checkpointFile, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, "checkpoint-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			continue
		}
		files = append(files, checkpointFile{name: name, modTime: info.ModTime()})
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].modTime.Equal(files[j].modTime) {
			return files[i].name > files[j].name
		}
		return files[i].modTime.After(files[j].modTime)
	})
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return "", false, err
		}
		root, found, readErr := readCheckpointWorkspaceRoot(filepath.Join(dir, file.name))
		if readErr != nil || !found {
			continue
		}
		root = strings.TrimSpace(root)
		if root == "" || !filepath.IsAbs(root) {
			continue
		}
		root = filepath.Clean(root)
		if !checkpointWorkspaceKeyMatches(root, key) {
			continue
		}
		return root, true, nil
	}
	return "", false, nil
}

func readCheckpointWorkspaceRoot(path string) (string, bool, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", false, err
	}
	defer file.Close()
	dec := json.NewDecoder(file)
	token, err := dec.Token()
	if err != nil {
		return "", false, err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return "", false, fmt.Errorf("expected checkpoint object")
	}
	for dec.More() {
		keyToken, err := dec.Token()
		if err != nil {
			return "", false, err
		}
		key, _ := keyToken.(string)
		if key == "workspace_root" {
			var root string
			if err := dec.Decode(&root); err != nil {
				return "", false, err
			}
			return root, true, nil
		}
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return "", false, err
		}
	}
	return "", false, nil
}

func checkpointWorkspaceKeyMatches(root, key string) bool {
	if session.WorkspaceKey(root) == key {
		return true
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err == nil && resolved != root && session.WorkspaceKey(resolved) == key {
		return true
	}
	return false
}
