//go:build desktop_mygo

package desktopview

import (
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/appdirs"
)

const (
	maxSuggestWalkEntries = 600
	maxSuggestResults     = 24
)

var delegatableAgentSuggestions = []struct {
	Name string
	Desc string
}{
	{Name: "strength", Desc: "Implementation, fixes, and refactors"},
	{Name: "agility", Desc: "Fast read-only exploration and tracing"},
	{Name: "intelligence", Desc: "Deep reasoning and high-risk design"},
}

var suggestSkippedDirs = map[string]bool{
	".git":              true,
	appdirs.RootDirName: true,
	".build":            true,
	"node_modules":      true,
	"vendor":            true,
	"dist":              true,
	"bin":               true,
}

func ActiveSessionContext(snap controller.Snapshot) (workspace string, agentID string, isLocal bool, commands []desktopstate.AvailableCommandState, skills []desktopstate.SkillState) {
	agentID = strings.TrimSpace(snap.State.ActiveAgentID)
	sessionID := strings.TrimSpace(snap.State.ActiveSessionID)
	for i := range snap.State.Sessions {
		s := snap.State.Sessions[i]
		if s.ID != sessionID || (agentID != "" && s.AgentID != agentID) {
			continue
		}
		workspace = strings.TrimSpace(s.Workspace)
		if strings.TrimSpace(s.AgentID) != "" {
			agentID = strings.TrimSpace(s.AgentID)
		}
		commands = s.AvailableCommands
		skills = s.Skills
		break
	}
	isLocal = !strings.HasPrefix(agentID, "ssh:")
	if workspace == "" && isLocal {
		projectID := strings.TrimSpace(snap.State.ActiveProjectID)
		for i := range snap.State.Projects {
			p := snap.State.Projects[i]
			if p.ID != projectID {
				continue
			}
			for _, f := range p.Folders {
				if f.Primary && strings.TrimSpace(f.Path) != "" {
					workspace = strings.TrimSpace(f.Path)
					break
				}
			}
			if workspace == "" {
				for _, f := range p.Folders {
					if strings.TrimSpace(f.Path) != "" {
						workspace = strings.TrimSpace(f.Path)
						break
					}
				}
			}
			break
		}
	}
	return workspace, agentID, isLocal, commands, skills
}

func BuildSkillSuggestions(skills []desktopstate.SkillState, query string) []model.ComposerSuggestItem {
	q := strings.ToLower(strings.TrimSpace(query))
	prefix := make([]model.ComposerSuggestItem, 0, len(skills))
	contains := make([]model.ComposerSuggestItem, 0)
	for _, sk := range skills {
		name := strings.TrimSpace(sk.Name)
		if name == "" {
			continue
		}
		lower := strings.ToLower(name)
		badge := strings.TrimSpace(sk.Scope)
		if sk.Active {
			badge = "active"
		}
		item := model.ComposerSuggestItem{
			Kind:        "command",
			Label:       "/skill " + name,
			InsertValue: "/skill " + name + " ",
			Description: strings.TrimSpace(sk.Description),
			Badge:       badge,
			Icon:        "i-spark",
		}
		if q == "" || strings.HasPrefix(lower, q) {
			prefix = append(prefix, item)
		} else if strings.Contains(lower, q) || strings.Contains(strings.ToLower(item.Description), q) {
			contains = append(contains, item)
		}
	}
	items := append(prefix, contains...)
	if len(items) > maxSuggestResults {
		items = items[:maxSuggestResults]
	}
	return items
}

var defaultSlashCommands = []desktopstate.AvailableCommandState{
	{Name: "skills", Description: "List discovered Agent Skills"},
	{Name: "skill", Description: "Inspect or activate an Agent Skill", InputHint: "skill-name"},
	{Name: "mode", Description: "Switch permission mode", InputHint: "ask | plan | always-approve"},
	{Name: "ask", Description: "Switch to interactive permission mode"},
	{Name: "plan", Description: "Switch to read-only plan mode"},
	{Name: "always-approve", Description: "Switch to autonomous approval mode"},
	{Name: "new", Description: "Reset context and start a fresh session"},
	{Name: "model", Description: "Switch or view active model", InputHint: "model-name"},
	{Name: "reasoning", Description: "Show or set session reasoning effort", InputHint: "auto | low | medium | high"},
}

func BuildSlashSuggestions(commands []desktopstate.AvailableCommandState, query string) []model.ComposerSuggestItem {
	q := strings.ToLower(strings.TrimSpace(query))
	merged := commands
	if len(merged) == 0 {
		merged = defaultSlashCommands
	}
	prefix := make([]model.ComposerSuggestItem, 0, len(merged))
	contains := make([]model.ComposerSuggestItem, 0)
	seen := make(map[string]struct{}, len(merged))
	for _, cmd := range merged {
		name := strings.TrimSpace(cmd.Name)
		if name == "" {
			continue
		}
		lower := strings.ToLower(name)
		if _, dup := seen[lower]; dup {
			continue
		}
		seen[lower] = struct{}{}
		item := model.ComposerSuggestItem{
			Kind:        "command",
			Label:       "/" + name,
			InsertValue: "/" + name + " ",
			Description: strings.TrimSpace(cmd.Description),
			Hint:        strings.TrimSpace(cmd.InputHint),
			Icon:        "i-terminal",
		}
		if name == "skill" || name == "skills" {
			item.Icon = "i-spark"
		}
		if q == "" || strings.HasPrefix(lower, q) {
			prefix = append(prefix, item)
		} else if strings.Contains(lower, q) || strings.Contains(strings.ToLower(item.Description), q) {
			contains = append(contains, item)
		}
	}
	items := append(prefix, contains...)
	if len(items) > maxSuggestResults {
		items = items[:maxSuggestResults]
	}
	return items
}

func BuildMentionSuggestions(workspace string, isLocal bool, query string) []model.ComposerSuggestItem {
	return BuildMentionSuggestionsWithAgents(workspace, isLocal, true, query)
}

func BuildMentionSuggestionsWithAgents(workspace string, isLocal, includeAgents bool, query string) []model.ComposerSuggestItem {
	q := strings.TrimSpace(query)
	q = strings.TrimPrefix(q, "./")
	qLower := strings.ToLower(filepath.ToSlash(q))

	prefix := make([]model.ComposerSuggestItem, 0, maxSuggestResults)
	contains := make([]model.ComposerSuggestItem, 0, maxSuggestResults)

	if includeAgents {
		for _, agent := range delegatableAgentSuggestions {
			if qLower != "" && !strings.HasPrefix(agent.Name, qLower) && !strings.Contains(agent.Name, qLower) {
				continue
			}
			item := model.ComposerSuggestItem{
				Kind:        "agent",
				Label:       "@" + agent.Name,
				InsertValue: "@" + agent.Name + " ",
				Description: agent.Desc,
				Badge:       "agent",
				Icon:        "i-bolt",
			}
			if qLower == "" || strings.HasPrefix(agent.Name, qLower) {
				prefix = append(prefix, item)
			} else {
				contains = append(contains, item)
			}
		}
	}

	if isLocal && workspace != "" {
		cleanRoot := filepath.Clean(workspace)
		visited := 0
		var dirPrefix, filePrefix, dirContains, fileContains []model.ComposerSuggestItem
		_ = filepath.WalkDir(cleanRoot, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if path == cleanRoot {
				return nil
			}
			visited++
			if visited > maxSuggestWalkEntries {
				return filepath.SkipAll
			}
			if d.Type()&fs.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			name := d.Name()
			if d.IsDir() && (suggestSkippedDirs[strings.ToLower(name)] || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			rel, relErr := filepath.Rel(cleanRoot, path)
			if relErr != nil || rel == "." || strings.HasPrefix(rel, "..") {
				return nil
			}
			relSlash := filepath.ToSlash(rel)
			relLower := strings.ToLower(relSlash)
			nameLower := strings.ToLower(name)
			matchPrefix := qLower == "" || strings.HasPrefix(relLower, qLower) || strings.HasPrefix(nameLower, qLower)
			matchSub := !matchPrefix && strings.Contains(relLower, qLower)
			if !matchPrefix && !matchSub {
				return nil
			}
			if d.IsDir() {
				item := model.ComposerSuggestItem{
					Kind:        "dir",
					Label:       relSlash + "/",
					InsertValue: controller.FormatMentionToken(relSlash, true),
					Badge:       "dir",
					Icon:        "i-folder",
				}
				if matchPrefix {
					dirPrefix = append(dirPrefix, item)
				} else {
					dirContains = append(dirContains, item)
				}
			} else {
				item := model.ComposerSuggestItem{
					Kind:        "file",
					Label:       relSlash,
					InsertValue: controller.FormatMentionToken(relSlash, false),
					Badge:       "file",
					Icon:        "i-file",
				}
				if matchPrefix {
					filePrefix = append(filePrefix, item)
				} else {
					fileContains = append(fileContains, item)
				}
			}
			return nil
		})
		sortSuggestByLabel(filePrefix)
		sortSuggestByLabel(dirPrefix)
		sortSuggestByLabel(fileContains)
		sortSuggestByLabel(dirContains)
		prefix = append(prefix, filePrefix...)
		prefix = append(prefix, dirPrefix...)
		contains = append(contains, fileContains...)
		contains = append(contains, dirContains...)
	}

	items := append(prefix, contains...)
	if len(items) > maxSuggestResults {
		items = items[:maxSuggestResults]
	}
	return items
}

func sortSuggestByLabel(items []model.ComposerSuggestItem) {
	sort.Slice(items, func(i, j int) bool {
		ci, cj := strings.Count(items[i].Label, "/"), strings.Count(items[j].Label, "/")
		if ci != cj {
			return ci < cj
		}
		return items[i].Label < items[j].Label
	})
}
