package workspaceio

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/internal/platform/appdirs"
)

// GitRunner executes read-only git commands inside workDir.
type GitRunner interface {
	Run(workDir string, args ...string) (string, error)
}

// OSGitRunner executes git commands via exec.CommandContext with a short timeout.
type OSGitRunner struct{}

func (OSGitRunner) Run(workDir string, args ...string) (string, error) {
	if strings.TrimSpace(workDir) == "" {
		return "", fmt.Errorf("workspace directory unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = workDir
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// GitFileStat holds parsed additions/deletions from git diff --numstat.
type GitFileStat struct {
	Path      string
	Additions int
	Deletions int
}

// ParseGitNumstat parses lines produced by `git diff --numstat`.
func ParseGitNumstat(output string) []GitFileStat {
	var files []GitFileStat
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 3 {
			continue
		}
		adds, _ := strconv.Atoi(parts[0])
		dels, _ := strconv.Atoi(parts[1])
		files = append(files, GitFileStat{
			Path:      parts[2],
			Additions: adds,
			Deletions: dels,
		})
	}
	return files
}

// ContextProbe describes the state needed to summarize optional context files.
type ContextProbe struct {
	WorkDir        string
	ProjectTrusted bool
	ActiveSkills   int
	ActiveGoal     string
	TruncateGoal   func(goal string, maxWidth int) string
}

// DiscoverSystemContextItems detects optional project/user context files for /context.
func DiscoverSystemContextItems(probe ContextProbe) []string {
	var items []string
	if wd := strings.TrimSpace(probe.WorkDir); wd != "" {
		if info, err := os.Stat(filepath.Join(wd, "AGENTS.md")); err == nil && !info.IsDir() {
			items = append(items, "AGENTS.md")
		}
		if info, err := os.Stat(appdirs.ProjectConfig(wd)); err == nil && !info.IsDir() {
			cfgLabel := filepath.Join(appdirs.RootDirName, appdirs.ConfigFileName)
			if probe.ProjectTrusted {
				items = append(items, cfgLabel)
			} else {
				items = append(items, cfgLabel+" (untrusted)")
			}
		}
	}
	if dirs, err := appdirs.Resolve(""); err == nil && strings.TrimSpace(dirs.Root) != "" {
		notes := filepath.Join(dirs.Root, "memory", "workspace-notes.md")
		if info, err := os.Stat(notes); err == nil && !info.IsDir() {
			items = append(items, filepath.Join(appdirs.UserMemoryDisplay(), "workspace-notes.md"))
		}
	}
	if probe.ActiveSkills > 0 {
		items = append(items, fmt.Sprintf("%s/ (%d active)", appdirs.UserSkillsDisplay(), probe.ActiveSkills))
	}
	if goal := strings.TrimSpace(probe.ActiveGoal); goal != "" {
		if probe.TruncateGoal != nil {
			goal = probe.TruncateGoal(goal, 64)
		}
		items = append(items, "Active goal: "+goal)
	}
	if len(items) == 0 {
		items = append(items, "No optional workspace context files detected")
	}
	return items
}

// ArtifactFile represents a discovered file under <workDir>/artifacts/.
type ArtifactFile struct {
	Name        string
	RelPath     string
	KindLabel   string
	SizeLabel   string
	UpdatedAgo  string
	PreviewLine []string
}

func FormatArtifactSize(bytes int64) string {
	if bytes >= 1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(bytes)/(1024*1024))
	}
	if bytes >= 1024 {
		return fmt.Sprintf("%.1f KB", float64(bytes)/1024)
	}
	return fmt.Sprintf("%d B", bytes)
}

func ArtifactKindLabel(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".html", ".htm":
		return "HTML document"
	case ".md":
		return "Markdown document"
	case ".json":
		return "JSON file"
	case ".png", ".jpg", ".jpeg", ".webp":
		return "Image"
	default:
		return "File"
	}
}

func resolveArtifactTarget(workDir, relPath string) (string, error) {
	root, err := filepath.EvalSymlinks(filepath.Join(workDir, "artifacts"))
	if err != nil {
		return "", fmt.Errorf("artifacts directory unavailable: %w", err)
	}
	target, err := filepath.EvalSymlinks(filepath.Join(workDir, relPath))
	if err != nil {
		return "", fmt.Errorf("artifact unavailable: %w", err)
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("refusing to open path outside artifacts/")
	}
	return target, nil
}

func readArtifactPreview(workDir, relPath string, maxLines int) []string {
	target, err := resolveArtifactTarget(workDir, relPath)
	if err != nil {
		return nil
	}
	ext := strings.ToLower(filepath.Ext(target))
	if ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".webp" {
		return []string{"(binary image — open in viewer to inspect)"}
	}
	f, err := os.Open(target)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, 4096)
	n, _ := f.Read(buf)
	if n == 0 {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(string(buf[:n]), "\r\n", "\n"), "\n")
	out := make([]string, 0, min(len(lines), maxLines))
	for _, line := range lines {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			out = append(out, trimmed)
		}
		if len(out) >= maxLines {
			break
		}
	}
	return out
}

// DiscoverArtifacts scans up to 24 files under <workDir>/artifacts/, newest first.
func DiscoverArtifacts(workDir string, now time.Time) []ArtifactFile {
	wd := strings.TrimSpace(workDir)
	if wd == "" {
		return nil
	}
	root := filepath.Join(wd, "artifacts")
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil
	}
	type rawEntry struct {
		rel     string
		name    string
		size    int64
		modTime time.Time
	}
	var found []rawEntry
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, wErr error) error {
		if wErr != nil || d.IsDir() || len(found) >= 24 {
			return nil
		}
		fi, sErr := d.Info()
		if sErr != nil {
			return nil
		}
		rel, _ := filepath.Rel(wd, p)
		found = append(found, rawEntry{
			rel:     rel,
			name:    d.Name(),
			size:    fi.Size(),
			modTime: fi.ModTime(),
		})
		return nil
	})
	sort.Slice(found, func(i, j int) bool { return found[i].modTime.After(found[j].modTime) })
	if now.IsZero() {
		now = time.Now()
	}
	entries := make([]ArtifactFile, 0, len(found))
	for _, r := range found {
		age := now.Sub(r.modTime)
		ago := "just now"
		switch {
		case age >= 24*time.Hour:
			ago = fmt.Sprintf("updated %dd ago", int(age.Hours()/24))
		case age >= time.Hour:
			ago = fmt.Sprintf("updated %dh ago", int(age.Hours()))
		case age >= time.Minute:
			ago = fmt.Sprintf("updated %dm ago", int(age.Minutes()))
		}
		entries = append(entries, ArtifactFile{
			Name:        r.name,
			RelPath:     r.rel,
			KindLabel:   ArtifactKindLabel(r.name),
			SizeLabel:   FormatArtifactSize(r.size),
			UpdatedAgo:  ago,
			PreviewLine: readArtifactPreview(wd, r.rel, 8),
		})
	}
	return entries
}

// OpenArtifactFile opens a verified artifact inside <workDir>/artifacts/ with the OS handler.
func OpenArtifactFile(workDir, relPath string) error {
	target, err := resolveArtifactTarget(workDir, relPath)
	if err != nil {
		return err
	}
	opener := "xdg-open"
	if goruntime.GOOS == "darwin" {
		opener = "open"
	}
	cmd := exec.Command(opener, target)
	return cmd.Start()
}
