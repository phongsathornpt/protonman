//go:build desktop_wails

package wailsdesktop

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/model"
)

func buildHosts(snapshot controller.Snapshot) []model.HostItem {
	localState := "online"
	if snapshot.Connection != controller.ConnectionConnected && snapshot.Connection != "" {
		localState = "offline"
	}
	hosts := make([]model.HostItem, 0, 1+len(snapshot.SSHConnections))
	hosts = append(hosts, model.HostItem{
		ID:      controller.ProtonmanAgentID,
		Name:    "This Mac",
		Target:  "local runtime",
		State:   localState,
		Latency: string(snapshot.Connection),
		Remote:  false,
	})
	for _, conn := range snapshot.SSHConnections {
		st := "offline"
		switch strings.ToLower(strings.TrimSpace(conn.State)) {
		case "connected":
			st = "online"
		case "failed":
			st = "error"
		}
		name := strings.TrimSpace(conn.Profile.Name)
		if name == "" {
			name = conn.Profile.Host
		}
		latency := ""
		if conn.LatencyMs > 0 {
			latency = fmt.Sprintf("%dms", conn.LatencyMs)
		} else {
			latency = st
		}
		hosts = append(hosts, model.HostItem{
			ID:        "ssh:" + strings.TrimSpace(conn.Profile.ID),
			Name:      name,
			Target:    conn.Profile.Target(),
			State:     st,
			Latency:   latency,
			ErrorText: strings.TrimSpace(conn.Error),
			Remote:    true,
		})
	}
	return hosts
}

func projectBelongsToHost(project desktopstate.ProjectState, host model.HostItem) bool {
	if !host.Remote {
		if strings.HasPrefix(strings.TrimSpace(project.DefaultAgentID), "ssh:") {
			return false
		}
		for _, id := range project.AgentIDs {
			if strings.HasPrefix(strings.TrimSpace(id), "ssh:") {
				return false
			}
		}
		return true
	}
	if strings.TrimSpace(project.DefaultAgentID) == host.ID {
		return true
	}
	for _, id := range project.AgentIDs {
		if strings.TrimSpace(id) == host.ID {
			return true
		}
	}
	return false
}

func projectDisplayPath(project desktopstate.ProjectState) string {
	for _, folder := range project.Folders {
		if p := strings.TrimSpace(folder.Path); p != "" {
			return p
		}
	}
	return "No workspace folder"
}

func orderedProjectAgentIDs(present map[string]struct{}, agents []model.AgentView) []string {
	if len(present) == 0 {
		return nil
	}
	out := make([]string, 0, len(present))
	seen := make(map[string]struct{}, len(present))
	for _, a := range agents {
		key := strings.ToLower(strings.TrimSpace(a.ID))
		if _, ok := present[key]; ok {
			out = append(out, key)
			seen[key] = struct{}{}
		}
	}
	var extra []string
	for key := range present {
		if _, ok := seen[key]; !ok {
			extra = append(extra, key)
		}
	}
	sort.Strings(extra)
	return append(out, extra...)
}

func disambiguateProjectDisplayNames(projects []model.ProjectItem) {
	groups := make(map[string][]int, len(projects))
	for i := range projects {
		if projects[i].IsUnscoped {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(projects[i].Name))
		if key == "" {
			continue
		}
		groups[key] = append(groups[key], i)
	}
	for _, indices := range groups {
		if len(indices) < 2 {
			continue
		}
		partsByIdx := make(map[int][]string, len(indices))
		maxDepth := 1
		for _, idx := range indices {
			raw := strings.TrimSpace(projects[idx].Path)
			if raw == "" || raw == "No workspace folder" {
				continue
			}
			clean := filepath.ToSlash(filepath.Clean(raw))
			clean = strings.Trim(clean, "/")
			if clean == "" {
				continue
			}
			parts := strings.Split(clean, "/")
			partsByIdx[idx] = parts
			if len(parts) > maxDepth {
				maxDepth = len(parts)
			}
		}
		for depth := 2; depth <= maxDepth; depth++ {
			seen := make(map[string]int, len(indices))
			unique := true
			for _, idx := range indices {
				parts := partsByIdx[idx]
				label := projects[idx].Name
				if len(parts) >= 2 {
					start := len(parts) - depth
					if start < 0 {
						start = 0
					}
					label = strings.Join(parts[start:], "/")
				}
				projects[idx].DisplayName = label
				seen[strings.ToLower(label)]++
				if seen[strings.ToLower(label)] > 1 {
					unique = false
				}
			}
			if unique {
				break
			}
		}
	}
}

func buildProjectRuntimes(proj *model.ProjectItem, hostID, hostName string, remote, online bool, agents []model.AgentView, counts map[string]int) []model.ProjectRuntimeItem {
	if proj == nil {
		return nil
	}
	if remote {
		st := "offline"
		label := "Offline"
		if online {
			st = "connected"
			label = "Connected"
		}
		return []model.ProjectRuntimeItem{{
			ID:                            hostID,
			DisplayName:                   hostName,
			ShortCode:                     model.AgentCode(controller.ProtonmanAgentID),
			State:                         st,
			StateLabel:                    label,
			SupportsAdditionalDirectories: true,
			IsProtonman:                   true,
			SessionCount:                  proj.TotalSessions,
		}}
	}
	out := make([]model.ProjectRuntimeItem, 0, len(agents))
	seen := make(map[string]struct{}, len(agents))
	for _, a := range agents {
		key := strings.ToLower(strings.TrimSpace(a.ID))
		count := counts[key]
		if !a.Enabled && !a.IsProtonman && count == 0 {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, model.ProjectRuntimeItem{
			ID:                            a.ID,
			DisplayName:                   a.DisplayName,
			ShortCode:                     a.ShortCode,
			State:                         a.State,
			StateLabel:                    a.StateLabel,
			SupportsAdditionalDirectories: a.IsProtonman || a.Capabilities.AdditionalDirectories,
			IsProtonman:                   a.IsProtonman,
			SessionCount:                  count,
		})
	}
	var extra []string
	for key := range counts {
		if _, ok := seen[key]; !ok {
			extra = append(extra, key)
		}
	}
	sort.Strings(extra)
	for _, key := range extra {
		out = append(out, model.ProjectRuntimeItem{
			ID:           key,
			DisplayName:  key,
			ShortCode:    model.AgentCode(key),
			State:        "idle",
			StateLabel:   "Unavailable",
			SessionCount: counts[key],
		})
	}
	return out
}

func resolveExpandedProjID(snap controller.Snapshot, hostID, expandedProjID string, projectCollapsed bool) string {
	if projectCollapsed {
		return ""
	}
	hosts := buildHosts(snap)
	activeHost := hosts[0]
	wantedHost := strings.TrimSpace(hostID)
	if wantedHost == "" {
		wantedHost = strings.TrimSpace(snap.State.ActiveAgentID)
	}
	for _, h := range hosts {
		if h.ID == wantedHost {
			activeHost = h
			break
		}
	}
	var projIDs []string
	for _, p := range snap.State.Projects {
		if projectBelongsToHost(p, activeHost) {
			projIDs = append(projIDs, p.ID)
		}
	}
	if expanded := strings.TrimSpace(expandedProjID); expanded != "" {
		for _, id := range projIDs {
			if id == expanded {
				return id
			}
		}
	}
	for _, id := range projIDs {
		if id == snap.State.ActiveProjectID {
			return id
		}
	}
	if len(projIDs) > 0 {
		return projIDs[0]
	}
	return ""
}

func resolveSidebarExpandedProjects(snap controller.Snapshot, ui uiViewSnapshot, activeHost *model.HostItem) (string, []string, map[string]bool) {
	expandedSet := make(map[string]bool)
	switch {
	case ui.expandedInit:
		for id, open := range ui.expandedProjIDs {
			if open {
				expandedSet[id] = true
			}
		}
	case ui.projectCollapsed:
		// explicitly collapsed
	case strings.TrimSpace(ui.expandedProjID) != "":
		expandedSet[strings.TrimSpace(ui.expandedProjID)] = true
	case snap.ExpandedProjectsSet:
		for _, id := range snap.ExpandedProjects {
			if trimmed := strings.TrimSpace(id); trimmed != "" {
				expandedSet[trimmed] = true
			}
		}
	default:
		if active := strings.TrimSpace(snap.State.ActiveProjectID); active != "" {
			expandedSet[active] = true
		} else if len(activeHost.Projects) > 0 {
			expandedSet[activeHost.Projects[0].ID] = true
		}
	}

	var expandedIDs []string
	activeProjSet := make(map[string]bool, len(activeHost.Projects))
	for i := range activeHost.Projects {
		pid := activeHost.Projects[i].ID
		activeProjSet[pid] = true
		if expandedSet[pid] {
			activeHost.Projects[i].Expanded = true
			expandedIDs = append(expandedIDs, pid)
		}
	}
	expandedID := ""
	if expandedSet[snap.State.ActiveProjectID] && activeProjSet[snap.State.ActiveProjectID] {
		expandedID = snap.State.ActiveProjectID
	} else if trimmed := strings.TrimSpace(ui.expandedProjID); expandedSet[trimmed] && activeProjSet[trimmed] {
		expandedID = trimmed
	} else if len(expandedIDs) > 0 {
		expandedID = expandedIDs[0]
	}
	return expandedID, expandedIDs, activeProjSet
}

func buildSidebarPinnedEntries(candidates []model.RecentEntry, activeHost model.HostItem, activeProjSet map[string]bool) []model.RecentEntry {
	var out []model.RecentEntry
	for _, entry := range candidates {
		if !activeProjSet[entry.ProjectID] && entry.HostID != activeHost.ID {
			continue
		}
		if !activeHost.Remote && strings.HasPrefix(entry.HostID, "ssh:") {
			continue
		}
		if activeHost.Remote && entry.HostID != activeHost.ID {
			continue
		}
		for _, p := range activeHost.Projects {
			if p.ID == entry.ProjectID && p.DisplayName != "" {
				entry.ProjectName = p.DisplayName
				break
			}
		}
		out = append(out, entry)
	}
	return out
}
