//go:build desktop_wails

package wailsdesktop

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/model"
	"github.com/phongsathornpt/protonman/packages/shared/appdirs"
	"github.com/phongsathornpt/protonman/packages/shared/buildinfo"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

func relativeActivity(at time.Time, now time.Time) string {
	if at.IsZero() {
		return ""
	}
	ago := now.Sub(at)
	switch {
	case ago < time.Minute:
		return "now"
	case ago < time.Hour:
		return fmt.Sprintf("%dm", max(1, int(ago.Minutes())))
	case ago < 24*time.Hour:
		return fmt.Sprintf("%dh", max(1, int(ago.Hours())))
	case ago < 7*24*time.Hour:
		return fmt.Sprintf("%dd", max(1, int(ago.Hours()/24)))
	default:
		return at.Local().Format("Jan 2")
	}
}

func snapshotToViewModel(snap controller.Snapshot, ui *uiState, now time.Time) model.ViewModel {
	ui.mu.Lock()
	uvs := ui.viewSnapshotLocked(snap)
	ui.mu.Unlock()
	return buildViewModelFromSnapshot(snap, uvs, now, true)
}

func buildViewModelFromSnapshot(snap controller.Snapshot, ui uiViewSnapshot, now time.Time, includeTimeline bool) model.ViewModel {
	hosts := buildHosts(snap)
	sessionsByProj := make(map[string][]model.SessionItem, len(snap.State.Projects))
	projAgents := make(map[string]map[string]struct{}, len(snap.State.Projects))
	projAgentCounts := make(map[string]map[string]int, len(snap.State.Projects))
	projHasRunning := make(map[string]bool, len(snap.State.Projects))
	allRecent := make([]model.RecentEntry, 0, len(snap.State.Sessions))
	projNames := make(map[string]string, len(snap.State.Projects))
	hostNames := make(map[string]string, len(hosts))
	for _, h := range hosts {
		hostNames[h.ID] = h.Name
	}
	for _, p := range snap.State.Projects {
		name := strings.TrimSpace(p.Name)
		if name == "" {
			name = p.ID
		}
		projNames[p.ID] = name
	}

	sortedSessions := make([]desktopstate.SessionState, len(snap.State.Sessions))
	copy(sortedSessions, snap.State.Sessions)
	sort.SliceStable(sortedSessions, func(i, j int) bool {
		return sortedSessions[i].LastActivityAt.After(sortedSessions[j].LastActivityAt)
	})

	pinnedSet := make(map[string]struct{}, len(snap.PinnedSessions))
	for _, key := range snap.PinnedSessions {
		pinnedSet[key] = struct{}{}
	}
	filterMode := normalizeFilterMode(snap.FilterMode)
	if ui.filterMode != "" {
		filterMode = normalizeFilterMode(ui.filterMode)
	}
	agentFilter := strings.ToLower(strings.TrimSpace(ui.agentFilter))

	agents := buildAgentViews(snap)
	agentNames := make(map[string]string, len(agents))
	for _, a := range agents {
		agentNames[a.ID] = a.DisplayName
	}

	q := strings.ToLower(strings.TrimSpace(ui.query))
	var matches []model.RecentEntry
	var candidatePinned []model.RecentEntry
	for _, sess := range sortedSessions {
		storageKey := desktopstate.SessionRefStorageKey(sess.Ref())
		_, pinned := pinnedSet[storageKey]
		if !pinned {
			_, pinned = pinnedSet[sess.ID]
		}
		isRunning := controller.SessionBusy(sess.Status)
		title := strings.TrimSpace(sess.Title)
		if title == "" {
			if sess.Workspace != "" {
				title = filepath.Base(sess.Workspace)
			} else {
				title = "Untitled conversation"
			}
		}
		if custom := strings.TrimSpace(snap.CustomTitles[storageKey]); custom != "" {
			title = custom
		} else if custom := strings.TrimSpace(snap.CustomTitles[sess.ID]); custom != "" {
			title = custom
		}
		agentID := sess.AgentID
		if agentID == "" {
			agentID = controller.ProtonmanAgentID
		}
		item := model.SessionItem{
			ID:      sess.ID,
			AgentID: agentID,
			Title:   title,
			Time:    relativeActivity(sess.LastActivityAt, now),
			Running: isRunning,
			Pinned:  pinned,
		}
		hName := hostNames[agentID]
		if hName == "" {
			hName = agentNames[agentID]
		}
		if hName == "" {
			hName = agentID
		}
		pName := projNames[sess.ProjectID]
		if pName == "" {
			pName = sess.WorkspaceName
		}
		entry := model.RecentEntry{
			HostID:      agentID,
			HostName:    hName,
			ProjectID:   sess.ProjectID,
			ProjectName: pName,
			Session:     item,
		}
		// Keep Home Recent and cross-host Search unfiltered by the sidebar tree filter.
		if len(allRecent) < defaultHomeRecentCap {
			allRecent = append(allRecent, entry)
		}
		if q != "" && len(matches) < maxSearchResults && (strings.Contains(strings.ToLower(title), q) ||
			strings.Contains(strings.ToLower(pName), q) ||
			strings.Contains(strings.ToLower(hName), q)) {
			matches = append(matches, entry)
		}
		agentKey := strings.ToLower(agentID)
		if projAgents[sess.ProjectID] == nil {
			projAgents[sess.ProjectID] = make(map[string]struct{})
		}
		projAgents[sess.ProjectID][agentKey] = struct{}{}
		if projAgentCounts[sess.ProjectID] == nil {
			projAgentCounts[sess.ProjectID] = make(map[string]int)
		}
		projAgentCounts[sess.ProjectID][agentKey]++
		if isRunning {
			projHasRunning[sess.ProjectID] = true
		}
		if filterMode == "pinned" && !pinned {
			continue
		}
		if filterMode == "running" && !isRunning {
			continue
		}
		if agentFilter != "" && agentKey != agentFilter {
			continue
		}
		if pinned {
			candidatePinned = append(candidatePinned, entry)
		}
		sessionsByProj[sess.ProjectID] = append(sessionsByProj[sess.ProjectID], item)
	}

	pinnedProjIDs := make(map[string]bool, 3+len(ui.expandedProjIDs))
	if id := strings.TrimSpace(snap.State.ActiveProjectID); id != "" {
		pinnedProjIDs[id] = true
	}
	if id := strings.TrimSpace(ui.expandedProjID); id != "" {
		pinnedProjIDs[id] = true
	}
	for id, open := range ui.expandedProjIDs {
		if open {
			pinnedProjIDs[id] = true
		}
	}
	if snap.State.ActiveSessionID != "" {
		for _, s := range snap.State.Sessions {
			if s.ID == snap.State.ActiveSessionID && (snap.State.ActiveAgentID == "" || s.AgentID == snap.State.ActiveAgentID) {
				if id := strings.TrimSpace(s.ProjectID); id != "" {
					pinnedProjIDs[id] = true
				}
				break
			}
		}
	}

	for i := range hosts {
		for _, p := range snap.State.Projects {
			if !projectBelongsToHost(p, hosts[i]) {
				continue
			}
			isUnscoped := p.ID == controller.UnscopedProjectID
			if agentFilter != "" && !hosts[i].Remote && !pinnedProjIDs[p.ID] && projAgentCounts[p.ID][agentFilter] == 0 {
				continue
			}
			name := projNames[p.ID]
			if isUnscoped {
				name = controller.UnscopedProjectName
			}
			allProjSessions := sessionsByProj[p.ID]
			projShowAll := ui.showAllSessions || ui.showAllProjIDs[p.ID]
			limit := defaultVisibleSessions
			if projShowAll {
				limit = maxVisibleSessionsCap
			}
			shown := allProjSessions
			if len(shown) > limit {
				shown = shown[:limit]
			}
			allProjFolders := make([]string, 0, len(p.Folders))
			folderDetails := make([]model.ProjectFolderView, 0, len(p.Folders))
			for _, f := range p.Folders {
				if fp := strings.TrimSpace(f.Path); fp != "" {
					allProjFolders = append(allProjFolders, fp)
					access := strings.TrimSpace(f.Access)
					if access == "" {
						access = userstores.FolderAccessReadWrite
					}
					folderDetails = append(folderDetails, model.ProjectFolderView{
						Path:      fp,
						Label:     f.Label,
						Primary:   f.Primary,
						Access:    access,
						Available: f.Available,
					})
				}
			}
			hosts[i].Projects = append(hosts[i].Projects, model.ProjectItem{
				ID:            p.ID,
				WorkspaceKey:  p.WorkspaceKey,
				Name:          name,
				DisplayName:   name,
				Path:          projectDisplayPath(p),
				Folders:       allProjFolders,
				FolderDetails: folderDetails,
				AgentIDs:      orderedProjectAgentIDs(projAgents[p.ID], agents),
				HasRunning:    projHasRunning[p.ID],
				IsUnscoped:    isUnscoped,
				ShowAll:       projShowAll,
				Sessions:      shown,
				TotalSessions: len(allProjSessions),
			})
		}
		disambiguateProjectDisplayNames(hosts[i].Projects)
		sort.SliceStable(hosts[i].Projects, func(a, b int) bool {
			if hosts[i].Projects[a].IsUnscoped != hosts[i].Projects[b].IsUnscoped {
				return !hosts[i].Projects[a].IsUnscoped
			}
			return false
		})
	}

	activeHost := hosts[0]
	foundHost := false
	wantedHost := strings.TrimSpace(ui.hostID)
	if wantedHost == "" {
		wantedHost = strings.TrimSpace(snap.State.ActiveAgentID)
	}
	for _, h := range hosts {
		if h.ID == wantedHost {
			activeHost = h
			foundHost = true
			break
		}
	}
	switcherOpen := ui.switcherOpen
	if !foundHost && switcherOpen {
		switcherOpen = false
	}

	expandedID, expandedIDs, activeProjSet := resolveSidebarExpandedProjects(snap, ui, &activeHost)
	pinnedEntries := buildSidebarPinnedEntries(candidatePinned, activeHost, activeProjSet)

	var activeProj *model.ProjectItem
	if expandedID != "" {
		for i := range activeHost.Projects {
			if activeHost.Projects[i].ID == expandedID {
				activeProj = &activeHost.Projects[i]
				break
			}
		}
	}
	if activeProj == nil && len(activeHost.Projects) > 0 {
		for i := range activeHost.Projects {
			if activeHost.Projects[i].ID == snap.State.ActiveProjectID {
				activeProj = &activeHost.Projects[i]
				break
			}
		}
	}
	if activeProj == nil && len(activeHost.Projects) > 0 {
		activeProj = &activeHost.Projects[0]
	}

	var activeSess *model.SessionItem
	var timelineItems []model.TimelineEntry
	var subViews []model.SubagentView
	var recentTools []model.ToolSummary
	var inspector model.InspectorView
	var runtimeVM model.RuntimeView
	totalTimeline := 0
	busy := false
	canSteer := false
	if snap.State.ActiveSessionID != "" {
		for i := range snap.State.Sessions {
			s := snap.State.Sessions[i]
			if s.ID != snap.State.ActiveSessionID || (snap.State.ActiveAgentID != "" && s.AgentID != snap.State.ActiveAgentID) {
				continue
			}
			busy = controller.SessionBusy(s.Status)
			title := strings.TrimSpace(s.Title)
			if title == "" {
				title = "Untitled conversation"
			}
			agentID := s.AgentID
			if agentID == "" {
				agentID = controller.ProtonmanAgentID
			}
			if busy && s.Status == desktopstate.TaskRunning {
				for _, ag := range snap.CLIAgents {
					if ag.ID == agentID && ag.Features.SupportsSessionSteer {
						canSteer = true
						break
					}
				}
			}
			activeSess = &model.SessionItem{
				ID:             s.ID,
				AgentID:        agentID,
				Title:          title,
				Time:           relativeActivity(s.LastActivityAt, now),
				Running:        busy,
				WorktreeBranch: s.WorktreeBranch,
			}
			runtimeVM = model.RuntimeView{
				Provider:        s.Runtime.Provider,
				Model:           s.Runtime.Model,
				Reasoning:       model.NormalizeReasoningValue(s.Runtime.Reasoning),
				PermissionMode:  model.NormalizePermissionModeValue(s.Runtime.PermissionMode),
				AvailableModels: s.AvailableModels,
			}
			if runtimeVM.Model == "" {
				runtimeVM.Model = snap.ActiveModel
			}
			if runtimeVM.Provider == "" {
				runtimeVM.Provider = snap.ActiveProvider
			}
			if len(runtimeVM.AvailableModels) == 0 && snap.AgentAvailableModels != nil {
				runtimeVM.AvailableModels = snap.AgentAvailableModels[agentID]
			}
			runtimeVM.AvailableModels = model.ComposerModelOptions(runtimeVM.Model, runtimeVM.AvailableModels)
			todoDone := 0
			for _, td := range s.Context.Todo.Items {
				if strings.EqualFold(td.Status, "completed") || strings.EqualFold(td.Status, "done") {
					todoDone++
				}
			}
			skillViews := make([]model.SkillItemView, 0, len(s.Skills))
			for _, sk := range s.Skills {
				if strings.TrimSpace(sk.Name) == "" {
					continue
				}
				skillViews = append(skillViews, model.SkillItemView{
					Name:        sk.Name,
					Description: sk.Description,
					Scope:       sk.Scope,
					Active:      sk.Active,
				})
			}
			inspector = model.InspectorView{
				Goal:         s.Context.Goal,
				TodoDone:     todoDone,
				TodoCount:    len(s.Context.Todo.Items),
				MemoryCount:  len(s.Context.Memory.Workspace) + len(s.Context.Memory.Global),
				SkillsCount:  len(skillViews),
				Skills:       skillViews,
				ContextUsed:  s.Usage.Used,
				ContextLimit: s.Usage.Size,
			}
			populateInspectorTodos(&inspector, s.Context.Todo.Items)
			totalTimeline = len(s.Timeline)
			limit := ui.timelineLimit
			if limit <= 0 {
				limit = defaultTimelinePageSize
			}
			if limit > maxTimelinePageSize {
				limit = maxTimelinePageSize
			}
			start := max(0, totalTimeline-limit)
			visible := s.Timeline[start:]
			collectInspector := ui.rightBarOpen && ui.rightBarTab != "terminal"
			if includeTimeline || collectInspector {
				var timelineMetas []activityMeta
				if includeTimeline {
					timelineItems = make([]model.TimelineEntry, 0, len(visible))
					timelineMetas = make([]activityMeta, 0, len(visible))
				}
				for idx := 0; idx < len(visible); idx++ {
					it := visible[idx]
					if it.Kind == desktopstate.TimelineTool {
						var steps []model.ToolStepView
						if includeTimeline {
							steps = make([]model.ToolStepView, 0, 4)
						}
						var meta activityMeta
						groupStartIdx := start + idx
						var activeStepLabel string
						for idx < len(visible) && visible[idx].Kind == desktopstate.TimelineTool {
							tit := visible[idx]
							if !includeTimeline {
								if isUnifiedDiff(tit.Text) {
									add, del := countDiffLines(tit.Text)
									inspector.DiffAdd += add
									inspector.DiffDel += del
								}
								recentTools = append(recentTools, model.ToolSummary{
									Title:    tit.Title,
									Subtitle: firstLinePreview(tit.Text, 64),
									Status:   tit.Status,
								})
								idx++
								continue
							}
							step := buildToolStepView(tit, idx, collectInspector, &inspector, &recentTools)
							if step.Status == "failed" || step.Status == "error" {
								meta.failedCnt++
							}
							if step.Status == "" || step.Status == "running" || step.Status == "in_progress" || step.Status == "pending" || tit.Streaming {
								meta.active = true
								if step.Target != "" && step.Target != step.Verb {
									activeStepLabel = step.Verb + " " + step.Target
								} else if step.Verb != "" {
									activeStepLabel = step.Verb
								}
							}
							if !tit.StartedAt.IsZero() && (meta.minStart.IsZero() || tit.StartedAt.Before(meta.minStart)) {
								meta.minStart = tit.StartedAt
							}
							if !tit.FinishedAt.IsZero() && tit.FinishedAt.After(meta.maxEnd) {
								meta.maxEnd = tit.FinishedAt
							}
							meta.diffAdd += step.DiffAdd
							meta.diffDel += step.DiffDel
							switch step.Verb {
							case "Read", "List", "Calculate":
								meta.readCnt++
							case "Edited", "Write", "Patch", "Restore":
								meta.editCnt++
							case "Ran", "Git":
								meta.runCnt++
							case "Searched", "Search", "Find":
								meta.searchCnt++
							case "Web":
								meta.webCnt++
							case "Skill":
								meta.skillCnt++
							case "Tasks":
								meta.todoCnt++
							case "MCP":
								meta.mcpCnt++
							case "Subagent":
								meta.subagentCnt++
							default:
								meta.otherCnt++
							}
							steps = append(steps, step)
							idx++
						}
						idx--
						if includeTimeline {
							groupID := steps[0].ID
							if groupID == "" {
								groupID = fmt.Sprintf("tool-group-%d", idx)
							}
							meta.liveLabel = activeStepLabel
							timelineItems = append(timelineItems, model.TimelineEntry{
								ID:           "grp-" + groupID,
								AbsIndex:     groupStartIdx,
								Kind:         "tool-group",
								GroupTools:   steps,
								GroupActive:  meta.active,
								GroupFailed:  meta.failedCnt,
								GroupDiffAdd: meta.diffAdd,
								GroupDiffDel: meta.diffDel,
								GroupSummary: formatToolGroupSummary(meta.readCnt, meta.editCnt, meta.runCnt, meta.searchCnt, meta.webCnt, meta.skillCnt, meta.todoCnt, meta.mcpCnt, meta.subagentCnt, meta.otherCnt),
								Duration:     formatDurationSpan(meta.minStart, meta.maxEnd),
								Streaming:    meta.active,
							})
							timelineMetas = append(timelineMetas, meta)
						}
						continue
					}
					if !includeTimeline {
						continue
					}
					entry := model.TimelineEntry{
						ID:        it.ID,
						AbsIndex:  start + idx,
						Kind:      string(it.Kind),
						Title:     it.Title,
						Text:      it.Text,
						Status:    it.Status,
						Streaming: it.Streaming,
						Duration:  formatDurationSpan(it.StartedAt, it.FinishedAt),
					}
					var meta activityMeta
					if !it.StartedAt.IsZero() {
						meta.minStart = it.StartedAt
					}
					if !it.FinishedAt.IsZero() {
						meta.maxEnd = it.FinishedAt
					}
					if len(it.Attachments) > 0 {
						atts := make([]model.AttachmentView, 0, len(it.Attachments))
						for _, a := range it.Attachments {
							if strings.TrimSpace(a.ID) == "" {
								continue
							}
							atts = append(atts, model.AttachmentView{
								ID:        a.ID,
								Name:      a.Name,
								Width:     a.Width,
								Height:    a.Height,
								SizeBytes: a.SizeBytes,
								MIME:      a.MIME,
							})
						}
						entry.Attachments = atts
					}
					switch it.Kind {
					case desktopstate.TimelineAssistant:
						thinking, prose, thinkActive := extractThinking(it.Text, it.Streaming)
						prose = stripACPHandoffBlocks(prose)
						entry.Thinking = truncateDisplayText(thinking, maxThinkingDisplayLines, maxThinkingDisplayBytes)
						entry.ThinkActive = thinkActive
						if thinkActive && entry.Duration == "" {
							entry.Duration = formatDurationSpan(it.StartedAt, now)
						}
						entry.Text = prose
						entry.SafeHTML = renderAssistantHTML(prose)
						if thinking != "" && prose == "" && len(entry.Attachments) == 0 {
							meta.thoughtCnt = 1
							meta.active = thinkActive
							if thinkActive {
								meta.liveLabel = "Thinking…"
								if meta.maxEnd.IsZero() && !it.StartedAt.IsZero() {
									meta.maxEnd = now
								}
							}
						}
					case desktopstate.TimelineStatus:
						if strings.EqualFold(it.Status, "thought") {
							entry.Kind = "thinking"
							entry.Thinking = truncateDisplayText(it.Text, maxThinkingDisplayLines, maxThinkingDisplayBytes)
							entry.ThinkActive = it.Streaming
							if it.Streaming && entry.Duration == "" {
								entry.Duration = formatDurationSpan(it.StartedAt, now)
							}
							meta.thoughtCnt = 1
							meta.active = it.Streaming
							if it.Streaming {
								meta.liveLabel = "Thinking…"
								if meta.maxEnd.IsZero() && !it.StartedAt.IsZero() {
									meta.maxEnd = now
								}
							}
						} else if it.Text != "" {
							entry.Text = truncateDisplayText(it.Text, maxToolOutputLines, maxToolOutputBytes)
							decorateStatusEntry(&entry, it.Status)
						} else {
							decorateStatusEntry(&entry, it.Status)
						}
					case desktopstate.TimelineSubagent:
						if it.Text != "" {
							entry.Text = truncateDisplayText(it.Text, maxToolOutputLines, maxToolOutputBytes)
						}
					}
					timelineItems = append(timelineItems, entry)
					timelineMetas = append(timelineMetas, meta)
				}
				if includeTimeline {
					timelineItems = coalesceActivityGroups(timelineItems, timelineMetas, now, busy)
				}
			}
			if len(recentTools) > 8 {
				recentTools = recentTools[len(recentTools)-8:]
			}
			inspector.RecentTools = recentTools
			if includeTimeline && len(s.Subagents) > 0 {
				subStart := max(0, len(s.Subagents)-16)
				subSlice := s.Subagents[subStart:]
				subViews = make([]model.SubagentView, 0, len(subSlice))
				for _, sa := range subSlice {
					steps := make([]model.SubagentStepView, 0, len(sa.Steps))
					for _, st := range sa.Steps {
						steps = append(steps, model.SubagentStepView{
							ID:     st.ID,
							Title:  st.Title,
							Status: st.Status,
						})
					}
					rtID := strings.TrimSpace(sa.Runtime)
					rtName := agentNames[rtID]
					if rtName == "" {
						rtName = rtID
					}
					subViews = append(subViews, model.SubagentView{
						ID:          sa.ID,
						Profile:     sa.Profile,
						Runtime:     rtID,
						RuntimeName: rtName,
						Task:        sa.Task,
						Summary:     truncateDisplayText(sa.Summary, maxToolOutputLines, maxToolOutputBytes),
						Status:      sa.Status,
						Steps:       steps,
					})
				}
			}
			break
		}
	}

	var perms []model.PermissionCard
	for _, p := range snap.State.PermissionInbox {
		opts := make([]model.PermissionOptionView, 0, len(p.Options))
		for _, o := range p.Options {
			opts = append(opts, model.PermissionOptionView{ID: o.ID, Name: o.Name, Kind: o.Kind})
		}
		permAgent := strings.TrimSpace(p.OriginAgentID)
		if permAgent == "" {
			permAgent = strings.TrimSpace(p.AgentID)
		}
		if permAgent == "" {
			permAgent = controller.ProtonmanAgentID
		}
		perms = append(perms, model.PermissionCard{
			RequestID: p.RequestID,
			AgentID:   permAgent,
			AgentName: agentNames[permAgent],
			Title:     p.Title,
			Detail:    p.Detail,
			ToolName:  p.ToolName,
			Command:   p.Command,
			Risk:      p.Risk,
			RawJSON:   p.RawJSON,
			Options:   opts,
		})
	}

	var questions []model.QuestionCard
	for _, qItem := range snap.State.QuestionInbox {
		if len(qItem.Questions) == 0 {
			continue
		}
		step := 0
		if ui.questionSteps != nil {
			step = ui.questionSteps[qItem.RequestID]
		}
		if step < 0 {
			step = 0
		}
		if step >= len(qItem.Questions) {
			step = len(qItem.Questions) - 1
		}
		cur := qItem.Questions[step]
		qAgent := strings.TrimSpace(qItem.AgentID)
		if qAgent == "" {
			qAgent = controller.ProtonmanAgentID
		}
		questions = append(questions, model.QuestionCard{
			RequestID:   qItem.RequestID,
			AgentID:     qAgent,
			AgentName:   agentNames[qAgent],
			Question:    cur.Question,
			Options:     cur.Options,
			Recommended: cur.Recommended,
			StepIndex:   step,
			TotalCount:  len(qItem.Questions),
		})
	}

	var terminals []model.TerminalView
	activeTermID := strings.TrimSpace(ui.activeTerminalID)
	foundActiveTerm := false
	for _, term := range snap.Terminals {
		label := strings.TrimSpace(term.Title)
		if label == "" {
			label = "shell"
		}
		if cwdBase := filepath.Base(strings.TrimSpace(term.Cwd)); cwdBase != "" && cwdBase != "." && cwdBase != "/" && !strings.Contains(label, cwdBase) {
			label = label + " · " + cwdBase
		}
		if term.ID == activeTermID {
			foundActiveTerm = true
		}
		terminals = append(terminals, model.TerminalView{
			ID:      term.ID,
			Title:   label,
			Running: term.Running,
		})
	}
	if !foundActiveTerm {
		activeTermID = snap.TerminalActiveID
		if activeTermID == "" && len(terminals) > 0 {
			activeTermID = terminals[0].ID
		}
	}
	// Memory-first P0: render colored HTML only for the single active visible terminal
	// when the native NSView terminal host is unavailable (Linux/Windows/non-CGo).
	nativeTermEnabled := ui.nativeTermEnabled
	if !nativeTermEnabled && ui.rightBarOpen && ui.rightBarTab == "terminal" && activeTermID != "" {
		for i, term := range snap.Terminals {
			if term.ID == activeTermID {
				terminals[i].SafeHTML = terminalScreenToHTML(term.Screen, maxTerminalDisplayLines)
				break
			}
		}
	}

	theme := normalizeTheme(ui.theme)
	if snap.Theme != "" && ui.theme == "" {
		theme = normalizeTheme(snap.Theme)
	}

	var (
		modalProject           *model.ProjectItem
		modalProjectRuntimes   []model.ProjectRuntimeItem
		modalProjectHostID     string
		modalProjectHostName   string
		modalProjectHostRemote bool
		modalProjectHostOnline bool
	)
	if ui.modal == "project" && ui.modalProjectID != "" {
	findModalProj:
		for _, h := range hosts {
			for i := range h.Projects {
				if h.Projects[i].ID == ui.modalProjectID {
					p := h.Projects[i]
					modalProject = &p
					modalProjectHostID = h.ID
					modalProjectHostName = h.Name
					modalProjectHostRemote = h.Remote
					modalProjectHostOnline = h.State == "online"
					break findModalProj
				}
			}
		}
		if modalProject != nil {
			modalProjectRuntimes = buildProjectRuntimes(modalProject, modalProjectHostID, modalProjectHostName, modalProjectHostRemote, modalProjectHostOnline, agents, projAgentCounts[modalProject.ID])
		}
	}

	authAccounts := make([]model.AuthAccountView, 0, len(snap.AuthAccounts))
	for _, acc := range snap.AuthAccounts {
		active := acc.Active != nil && *acc.Active
		authAccounts = append(authAccounts, model.AuthAccountView{
			Label:        acc.Label,
			Email:        acc.Email,
			Organization: acc.Organization,
			Active:       active,
		})
	}
	authMethods := make([]model.AuthMethodView, 0, len(snap.AuthMethods))
	for _, m := range snap.AuthMethods {
		name := strings.TrimSpace(m.Name)
		if name == "" {
			name = m.ID
		}
		authMethods = append(authMethods, model.AuthMethodView{
			ID:          m.ID,
			Name:        name,
			Description: m.Description,
			Type:        m.Type,
		})
	}
	authVM := model.AuthView{
		State:           snap.AuthState,
		Supported:       snap.AuthStatusSupported,
		LogoutSupported: snap.LogoutSupported,
		Busy:            snap.AuthBusy,
		Progress:        snap.AuthProgress,
		Error:           snap.AuthError,
		Accounts:        authAccounts,
		Methods:         authMethods,
	}

	provItems := make([]model.ProviderItemView, 0, len(snap.Providers))
	for _, p := range snap.Providers {
		provItems = append(provItems, model.ProviderItemView{
			ID:           p.ID,
			Name:         p.Name,
			Protocol:     p.Protocol,
			BaseURL:      p.BaseURL,
			RequiresKey:  p.RequiresKey,
			IsConfigured: p.IsConfigured,
			IsActive:     p.IsActive,
			IsFree:       p.IsFree,
			HasKey:       p.HasKey,
			DefaultModel: p.DefaultModel,
		})
	}
	attachProviderModels(provItems, snap.ProviderModels)
	providersVM := model.ProvidersView{
		Items:          provItems,
		ActiveProvider: snap.ActiveProvider,
		ActiveModel:    snap.ActiveModel,
		Updating:       snap.ProviderUpdating,
		Error:          snap.ProviderError,
	}

	mcpItems := make([]model.MCPItemView, 0, len(snap.State.Integrations))
	for _, it := range snap.State.Integrations {
		mcpItems = append(mcpItems, model.MCPItemView{
			Name:    it.Name,
			Command: it.Command,
			Args:    strings.Join(it.Args, "\n"),
			Env:     strings.Join(it.Env, "\n"),
		})
	}
	mcpVM := model.MCPView{
		Items:        mcpItems,
		Updating:     snap.MCPUpdating,
		Reconnecting: snap.MCPReconnecting,
		Error:        snap.MCPError,
	}

	permRules := make([]model.PermissionRuleView, 0, len(snap.PermissionSettings.Rules))
	for _, r := range snap.PermissionSettings.Rules {
		permRules = append(permRules, model.PermissionRuleView{
			Action:      r.Action,
			Tool:        r.Tool,
			Pattern:     r.Pattern,
			PatternMode: r.PatternMode,
		})
	}
	permSettingsVM := model.PermissionSettingsView{
		Mode:                   snap.PermissionSettings.Mode,
		DefaultAction:          snap.PermissionSettings.DefaultAction,
		Rules:                  permRules,
		ProtectedPaths:         strings.Join(snap.PermissionSettings.ProtectedPaths, "\n"),
		SessionGrants:          snap.PermissionSettings.Approval.SessionGrants,
		InteractiveReview:      snap.PermissionSettings.Approval.InteractiveReview,
		OutsideWorkspaceWrites: snap.PermissionSettings.Approval.OutsideWorkspaceWrites,
		Loaded:                 snap.PermissionSettingsLoaded,
		Saving:                 snap.PermissionSettingsSaving,
		Unsupported:            snap.PermissionSettingsUnsupported,
		Error:                  snap.PermissionSettingsError,
	}

	profileSettingsVM := buildProfileSettingsView(snap)

	sshProfiles := make([]model.SSHProfileView, 0, len(snap.SSHConnections))
	for _, c := range snap.SSHConnections {
		st := "disconnected"
		switch strings.ToLower(strings.TrimSpace(c.State)) {
		case "connected":
			st = "connected"
		case "connecting":
			st = "connecting"
		case "failed":
			st = "failed"
		}
		latency := ""
		if c.LatencyMs > 0 {
			latency = fmt.Sprintf("%dms", c.LatencyMs)
		}
		sshProfiles = append(sshProfiles, model.SSHProfileView{
			ID:              c.Profile.ID,
			Name:            c.Profile.Name,
			Host:            c.Profile.Host,
			Port:            c.Profile.Port,
			User:            c.Profile.User,
			AuthMethod:      string(c.Profile.AuthMethod),
			ConfigHost:      c.Profile.ConfigHost,
			Target:          c.Profile.Target(),
			PrivateKeyPath:  c.Profile.PrivateKeyPath,
			RemoteWorkspace: c.Profile.RemoteWorkspace,
			KeepAlive:       c.Profile.KeepAlive,
			ForwardAgent:    c.Profile.ForwardAgent,
			State:           st,
			Latency:         latency,
			Error:           strings.TrimSpace(c.Error),
		})
	}

	var imageVM *model.ImageViewerView
	if ui.modal == "image" && ui.imageID != "" {
		if att, ok := findAttachmentInSnapshot(snap, ui.imageID); ok {
			imageVM = &model.ImageViewerView{
				ID:        att.ID,
				Name:      att.Name,
				Width:     att.Width,
				Height:    att.Height,
				SizeBytes: att.SizeBytes,
				MIME:      att.MIME,
				Zoom:      ui.imageZoom,
				Rotate:    ui.imageRotate,
			}
		}
	}

	var draftAttViews []model.AttachmentView
	if len(ui.draftAttachments) > 0 {
		draftAttViews = make([]model.AttachmentView, 0, len(ui.draftAttachments))
		for _, a := range ui.draftAttachments {
			draftAttViews = append(draftAttViews, model.AttachmentView{
				ID:        a.ID,
				Name:      a.Name,
				Width:     a.Width,
				Height:    a.Height,
				SizeBytes: a.SizeBytes,
				MIME:      a.MIME,
			})
		}
	}

	configPathDisplay := appdirs.UserConfigDisplay()
	rootDisplay := filepath.ToSlash(filepath.Dir(configPathDisplay))
	sep := "/"
	composerMenu := ""
	if ui.view == "session" {
		composerMenu = ui.composerMenu
	}
	selectedAgentID := strings.ToLower(strings.TrimSpace(snap.SelectedAgentID))
	if selectedAgentID == "" {
		selectedAgentID = controller.ProtonmanAgentID
	}
	var activeAgent *model.AgentView
	if ui.view == "session" && activeSess != nil {
		activeAgent = model.FindAgent(agents, activeSess.AgentID)
	}
	if activeAgent == nil {
		activeAgent = model.FindAgent(agents, selectedAgentID)
	}
	if activeAgent == nil && len(agents) > 0 {
		activeAgent = &agents[0]
	}
	var pendingAuthAgent *model.AgentView
	for i := range agents {
		if agents[i].Enabled && agents[i].PendingAuth && len(agents[i].AuthMethods) > 0 {
			pendingAuthAgent = &agents[i]
			break
		}
	}
	authAgentID := strings.ToLower(strings.TrimSpace(ui.authAgentID))
	if authAgentID == "" || model.FindAgent(agents, authAgentID) == nil {
		authAgentID = controller.ProtonmanAgentID
	}
	return model.ViewModel{
		Theme:                   theme,
		View:                    ui.view,
		Host:                    activeHost,
		Hosts:                   hosts,
		ExpandedProjID:          expandedID,
		ExpandedProjIDs:         expandedIDs,
		ActiveProj:              activeProj,
		ActiveSession:           activeSess,
		SidebarCollapsed:        ui.sidebarCollapsed,
		ProjectsCollapsed:       ui.projectsCollapsed,
		PinnedCollapsed:         ui.pinnedCollapsed,
		PinnedSessions:          pinnedEntries,
		RightBarOpen:            ui.rightBarOpen,
		RightBarTab:             ui.rightBarTab,
		RightBarExpanded:        ui.rightBarExpanded,
		TermMenuOpen:            ui.termMenuOpen,
		ComposerMenu:            composerMenu,
		SwitcherOpen:            switcherOpen,
		SessionMenuID:           ui.sessionMenuID,
		SessionMenuScope:        ui.sessionMenuScope,
		ConfirmDeleteID:         ui.confirmDeleteID,
		RenamingSessionID:       ui.renamingSessionID,
		RenamingSessionScope:    ui.renamingSessionScope,
		FilterMode:              filterMode,
		AgentFilter:             agentFilter,
		FilterOpen:              ui.filterOpen,
		SearchOpen:              ui.searchOpen,
		ShowAllSessions:         ui.showAllSessions,
		ShowAllProjIDs:          ui.showAllProjIDs,
		Query:                   ui.query,
		Recent:                  allRecent,
		SearchMatches:           matches,
		Timeline:                timelineItems,
		TotalTimelineItems:      totalTimeline,
		Subagents:               subViews,
		SessionBusy:             busy,
		Status:                  snap.Status,
		CanSteer:                canSteer,
		SessionsLoading:         snap.SessionsLoading,
		CreatingSession:         snap.CreatingSession,
		HistoryLoading:          snap.HistoryState == controller.HistoryStateLoading,
		Runtime:                 runtimeVM,
		DraftAttachments:        draftAttViews,
		DraftError:              ui.draftError,
		Permissions:             perms,
		Questions:               questions,
		Inspector:               inspector,
		Terminals:               terminals,
		ActiveTerminalID:        activeTermID,
		TerminalError:           snap.TerminalError,
		NativeTerminal:          nativeTermEnabled,
		Modal:                   ui.modal,
		SettingsTab:             ui.settingsTab,
		SettingsDetailKind:      ui.settingsDetailKind,
		SettingsDetailID:        ui.settingsDetailID,
		SettingsPreset:          ui.settingsPreset,
		PermSubTab:              normalizePermSubTab(ui.permSubTab),
		AgentsSubTab:            normalizeAgentsSubTab(ui.agentsSubTab),
		ModalProject:            modalProject,
		ModalProjectRuntimes:    modalProjectRuntimes,
		ModalProjectHostID:      modalProjectHostID,
		ModalProjectHostName:    modalProjectHostName,
		ModalProjectHostRemote:  modalProjectHostRemote,
		ModalProjectHostOnline:  modalProjectHostOnline,
		ConfirmRemoveProjectKey: ui.confirmRemoveProjectKey,
		ModalNotice:             ui.modalNotice,
		ModalError:              ui.modalError,
		Auth:                    authVM,
		Providers:               providersVM,
		MCP:                     mcpVM,
		PermissionSettings:      permSettingsVM,
		ProfileSettings:         profileSettingsVM,
		ProjectSettingsErr:      snap.ProjectSettingsError,
		SSHProfiles:             sshProfiles,
		SSHConfigHosts:          ui.sshConfigHosts,
		Agents:                  agents,
		SelectedAgentID:         selectedAgentID,
		ActiveAgent:             activeAgent,
		PendingAuthAgent:        pendingAuthAgent,
		AuthAgentID:             authAgentID,
		RemotePicker:            ui.remotePicker,
		ImageViewer:             imageVM,
		Version:                 buildinfo.Version(),
		GoHeapNote:              fmt.Sprintf("Revision #%d · %d projects · %d sessions", snap.Revision, len(snap.State.Projects), len(snap.State.Sessions)),
		ConfigPathDisplay:       configPathDisplay,
		SessionsPathDisplay:     rootDisplay + sep + appdirs.SessionsDir + sep,
		CheckpointsPathDisplay:  rootDisplay + sep + appdirs.CheckpointsDir + sep,
		LogsPathDisplay:         rootDisplay + sep + appdirs.LogsDir + sep,
		IntegrationCount:        len(snap.State.Integrations),
		ProviderCount:           len(snap.Providers),
		SSHCount:                len(snap.SSHConnections),
		Updates:                 buildUpdatesView(snap, ui, now),
	}
}

func buildAgentViews(snap controller.Snapshot) []model.AgentView {
	if len(snap.CLIAgents) == 0 {
		state := "starting"
		switch snap.Connection {
		case controller.ConnectionConnected, "":
			state = "connected"
		case controller.ConnectionReconnecting:
			state = "failed"
		}
		return []model.AgentView{{
			ID:             controller.ProtonmanAgentID,
			DisplayName:    "Protonman",
			ShortCode:      model.AgentCode(controller.ProtonmanAgentID),
			Icon:           model.AgentIconID(controller.ProtonmanAgentID),
			Kind:           "builtin",
			Transport:      "builtin",
			TransportLabel: model.AgentTransportLabel("builtin"),
			Installed:      true,
			Enabled:        true,
			AutoStart:      true,
			State:          state,
			StateLabel:     model.AgentStateLabel(state),
			IsProtonman:    true,
			Capabilities: model.AgentCapabilitiesView{
				LoadSession:           true,
				ListSessions:          true,
				Resume:                true,
				Close:                 true,
				Delete:                true,
				Title:                 true,
				Options:               true,
				AdditionalDirectories: true,
				Images:                true,
				AuthStatus:            snap.AuthStatusSupported,
				Logout:                snap.LogoutSupported,
			},
		}}
	}
	out := make([]model.AgentView, 0, len(snap.CLIAgents))
	for _, a := range snap.CLIAgents {
		accounts := make([]model.AuthAccountView, 0, len(a.AuthAccounts))
		for _, acc := range a.AuthAccounts {
			active := acc.Active != nil && *acc.Active
			accounts = append(accounts, model.AuthAccountView{
				Label:        acc.Label,
				Email:        acc.Email,
				Organization: acc.Organization,
				Active:       active,
			})
		}
		methods := make([]model.AuthMethodView, 0, len(a.AuthMethods))
		for _, m := range a.AuthMethods {
			name := strings.TrimSpace(m.Name)
			if name == "" {
				name = m.ID
			}
			methods = append(methods, model.AuthMethodView{
				ID:          m.ID,
				Name:        name,
				Description: m.Description,
				Type:        m.Type,
			})
		}
		isProtonman := a.ID == controller.ProtonmanAgentID || strings.HasPrefix(a.ID, "ssh:")
		out = append(out, model.AgentView{
			ID:                  a.ID,
			DisplayName:         a.DisplayName,
			ShortCode:           model.AgentCode(a.ID),
			Icon:                model.AgentIconID(a.ID),
			Kind:                a.Kind,
			Transport:           a.Transport,
			TransportLabel:      model.AgentTransportLabel(a.Transport),
			Command:             a.Command,
			Args:                strings.Join(a.Args, "\n"),
			Env:                 strings.Join(a.Env, "\n"),
			ResolvedPath:        a.ResolvedPath,
			Installed:           a.Installed,
			InstallCmd:          a.InstallCmd,
			Enabled:             a.Enabled,
			AutoStart:           a.AutoStart,
			Custom:              a.Custom,
			PreferredAuthMethod: a.PreferredAuthMethod,
			State:               a.State,
			StateLabel:          model.AgentStateLabel(a.State),
			Status:              a.Status,
			Error:               a.Error,
			Version:             a.Version,
			ProtocolVersion:     a.ProtocolVersion,
			AuthState:           a.AuthState,
			AuthAccounts:        accounts,
			AuthMethods:         methods,
			AuthStatusSupported: a.AuthStatusSupported,
			LogoutSupported:     a.LogoutSupported,
			AuthBusy:            a.AuthBusy,
			AuthProgress:        a.AuthProgress,
			AuthError:           a.AuthError,
			PendingAuth:         a.PendingAuth,
			IsProtonman:         isProtonman,
			Capabilities: model.AgentCapabilitiesView{
				LoadSession:           a.Features.SupportsLoadSession,
				ListSessions:          a.Features.SupportsSessionList,
				Resume:                a.Features.SupportsSessionResume,
				Close:                 a.Features.SupportsSessionClose,
				Delete:                a.Features.SupportsSessionDelete,
				Title:                 a.Features.SupportsSessionTitle,
				Options:               a.Features.SupportsSessionOptions,
				AdditionalDirectories: a.Features.SupportsAdditionalDirectories,
				Images:                a.Features.SupportsPromptImage,
				Audio:                 a.Features.SupportsPromptAudio,
				EmbeddedContext:       a.Features.SupportsPromptEmbeddedContext,
				MCPHTTP:               a.Features.SupportsMCPHTTP,
				MCPSSE:                a.Features.SupportsMCPSSE,
				AuthStatus:            a.Features.SupportsAuthStatus,
				Logout:                a.Features.SupportsLogout,
			},
		})
	}
	return out
}
