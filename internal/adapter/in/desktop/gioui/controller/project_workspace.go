//go:build desktop || desktop_gio

package controller

import (
	"errors"
	"fmt"
	"os"
	"strings"

	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// newSessionWorkspaceForProject resolves the ACP cwd for a new session. When a
// project has configured folders, its primary folder is authoritative: if that
// folder is missing, new sessions stay blocked instead of silently falling
// back to another folder. The development override remains authoritative when
// set, and projects without configured folders keep the legacy cwd fallback.
func newSessionWorkspaceForProject(project desktopstate.ProjectState, hasProject bool) (string, error) {
	if override := strings.TrimSpace(os.Getenv("PROTONMAN_GIO_WORKSPACE")); override != "" {
		return existingWorkspaceDirectory(override)
	}
	if !hasProject || len(project.Folders) == 0 {
		workingDirectory, err := os.Getwd()
		if err != nil {
			return "", err
		}
		return existingWorkspaceDirectory(workingDirectory)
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
	if primary == "" {
		return "", errors.New("primary project folder is not configured")
	}
	resolved, err := existingWorkspaceDirectory(primary)
	if err != nil {
		return "", fmt.Errorf("primary project folder %q is unavailable: %w", primary, err)
	}
	return resolved, nil
}
