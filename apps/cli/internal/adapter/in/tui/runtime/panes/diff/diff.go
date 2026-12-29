package diff

import (
	"strconv"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/workspaceio"
)

// ClipLines returns at most maxLines lines from raw git output, optionally appending a truncation marker.
func ClipLines(raw string, maxLines int, truncationNotice string) string {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		if truncationNotice != "" {
			lines = append(lines, truncationNotice)
		}
	}
	return strings.Join(lines, "\n")
}

// CommitEntry represents one recent commit summary row loaded for /diff.
type CommitEntry struct {
	ShortHash string
	Message   string
	Stat      string
}

// LoadCommits fetches recent commit summaries via git.
func LoadCommits(git workspaceio.GitRunner, workDir string, limit int) ([]CommitEntry, error) {
	if git == nil {
		git = workspaceio.OSGitRunner{}
	}
	raw, err := git.Run(workDir, "log", "-n", strconv.Itoa(limit), "--oneline")
	if err != nil {
		return nil, err
	}
	var out []CommitEntry
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if line == "" {
			continue
		}
		hash, msg, _ := strings.Cut(line, " ")
		stat, _ := git.Run(workDir, "show", "--stat", "--no-color", hash)
		out = append(out, CommitEntry{
			ShortHash: hash[:min(7, len(hash))],
			Message:   msg,
			Stat:      strings.TrimSpace(stat),
		})
	}
	return out, nil
}

// WorkingTreeEntry represents one modified file and its truncated preview patch.
type WorkingTreeEntry struct {
	Path      string
	Additions int
	Deletions int
	Patch     string
}

// LoadWorkingTree fetches numstat entries and preview patches for the first maxPreviews files.
func LoadWorkingTree(git workspaceio.GitRunner, workDir string, maxPreviews, previewLines int) ([]WorkingTreeEntry, error) {
	if git == nil {
		git = workspaceio.OSGitRunner{}
	}
	raw, err := git.Run(workDir, "diff", "--numstat", "--no-color")
	if err != nil {
		return nil, err
	}
	stats := workspaceio.ParseGitNumstat(raw)
	out := make([]WorkingTreeEntry, 0, len(stats))
	for i, s := range stats {
		patch := ""
		if i < maxPreviews {
			if p, pErr := git.Run(workDir, "diff", "--no-color", "-U2", "--", s.Path); pErr == nil {
				patch = ClipLines(p, previewLines, "")
			}
		}
		out = append(out, WorkingTreeEntry{
			Path:      s.Path,
			Additions: s.Additions,
			Deletions: s.Deletions,
			Patch:     patch,
		})
	}
	return out, nil
}

// LoadFullPatch returns a clipped unified diff for a single working-tree path.
func LoadFullPatch(git workspaceio.GitRunner, workDir, path string, maxLines int, truncationNotice string) string {
	if git == nil {
		git = workspaceio.OSGitRunner{}
	}
	raw, err := git.Run(workDir, "diff", "--no-color", "-U3", "--", path)
	if err != nil {
		return ""
	}
	return ClipLines(raw, maxLines, truncationNotice)
}

// LoadNumstatLimit returns up to limit git diff numstat entries.
func LoadNumstatLimit(git workspaceio.GitRunner, workDir string, limit int) []workspaceio.GitFileStat {
	if git == nil {
		git = workspaceio.OSGitRunner{}
	}
	raw, err := git.Run(workDir, "diff", "--numstat", "--no-color")
	if err != nil {
		return nil
	}
	stats := workspaceio.ParseGitNumstat(raw)
	if limit > 0 && len(stats) > limit {
		return stats[:limit]
	}
	return stats
}
