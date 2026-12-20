package app

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/phongsathornpt/protonman/internal/platform/appdirs"
)

// DisplayPaths exposes user-facing Protonman paths and labels without leaking
// internal/platform/appdirs into inbound adapters.
type DisplayPaths struct {
	UserConfig       string
	UserSkills       string
	UserMemory       string
	UserMCPLogs      string
	ProjectConfigRel string
}

// DefaultDisplayPaths returns the current effective user-facing path labels.
func DefaultDisplayPaths() DisplayPaths {
	return DisplayPaths{
		UserConfig:       appdirs.UserConfigDisplay(),
		UserSkills:       appdirs.UserSkillsDisplay(),
		UserMemory:       appdirs.UserMemoryDisplay(),
		UserMCPLogs:      appdirs.UserMCPLogsDisplay(),
		ProjectConfigRel: filepath.Join(appdirs.RootDirName, appdirs.ConfigFileName),
	}
}

// ProjectConfigExists reports whether a project-local config file exists in workDir.
func ProjectConfigExists(workDir string) bool {
	wd := strings.TrimSpace(workDir)
	if wd == "" {
		return false
	}
	info, err := os.Stat(appdirs.ProjectConfig(wd))
	return err == nil && !info.IsDir()
}

// UserMemoryNotesExists reports whether the user-global workspace-notes.md file exists.
func UserMemoryNotesExists() bool {
	dirs, err := appdirs.Resolve("")
	if err != nil || strings.TrimSpace(dirs.Root) == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(dirs.Root, appdirs.MemoryDir, "workspace-notes.md"))
	return err == nil && !info.IsDir()
}
