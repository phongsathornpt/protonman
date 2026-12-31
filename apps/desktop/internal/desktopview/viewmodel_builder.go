//go:build desktop_mygo

package desktopview

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/appdirs"
	"github.com/phongsathornpt/protonman/packages/shared/buildinfo"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

func RelativeActivity(at time.Time, now time.Time) string {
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

func BuildViewModel(snap controller.Snapshot, ui ViewState, now time.Time, includeTimeline bool, hooks RenderHooks) model.ViewModel {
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
	filterMode := NormalizeFilterMode(snap.FilterMode)
	if ui.FilterMode != "" {
		filterMode = NormalizeFilterMode(ui.FilterMode)
	}
	agentFilter := strings.ToLower(strings.TrimSpace(ui.AgentFilter))

	agents := buildAgentViews(snap)
	agentNames := make(map[string]string, len(agents))
	for _, a := range agents {
		agentNames[a.ID] = a.DisplayName
	}

	q := strings.ToLower(strings.TrimSpace(ui.Query))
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
			Time:    RelativeActivity(sess.LastActivityAt, now),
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
		if len(allRecent) < DefaultHomeRecentCap {
			allRecent = append(allRecent, entry)
		}
		if q != "" && len(matches) < MaxSearchResults && (strings.Contains(strings.ToLower(title), q) ||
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

	pinnedProjIDs := make(map[string]bool, 3+len(ui.ExpandedProjIDs))
	if id := strings.TrimSpace(snap.State.ActiveProjectID); id != "" {
		pinnedProjIDs[id] = true
	}
	if id := strings.TrimSpace(ui.ExpandedProjID); id != "" {
		pinnedProjIDs[id] = true
	}
	for id, open := range ui.ExpandedProjIDs {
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
			projShowAll := ui.ShowAllSessions || ui.ShowAllProjIDs[p.ID]
			limit := DefaultVisibleSessions
			if projShowAll {
				limit = MaxVisibleSessionsCap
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
	wantedHost := strings.TrimSpace(ui.HostID)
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
	switcherOpen := ui.SwitcherOpen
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
	hiddenTimeline := 0
	newerTimeline := 0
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
			supportsImages := true
			for _, ag := range snap.CLIAgents {
				if ag.ID != agentID {
					continue
				}
				if ag.State == "connected" {
					supportsImages = ag.Features.SupportsPromptImage
				}
				if busy && s.Status == desktopstate.TaskRunning && ag.Features.SupportsSessionSteer {
					canSteer = true
				}
				break
			}
			activeSess = &model.SessionItem{
				ID:             s.ID,
				AgentID:        agentID,
				Title:          title,
				Time:           RelativeActivity(s.LastActivityAt, now),
				Running:        busy,
				WorktreeBranch: s.WorktreeBranch,
			}
			runtimeVM = model.RuntimeView{
				Provider:        s.Runtime.Provider,
				Model:           s.Runtime.Model,
				Reasoning:       model.NormalizeReasoningValue(s.Runtime.Reasoning),
				PermissionMode:  model.NormalizePermissionModeValue(s.Runtime.PermissionMode),
				AvailableModels: s.AvailableModels,
				SupportsImages:  supportsImages,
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
			limit := ui.TimelineLimit
			if limit <= 0 {
				limit = DefaultTimelinePageSize
			}
			if limit > MaxTimelinePageSize {
				limit = MaxTimelinePageSize
			}
			maxOffset := max(0, totalTimeline-limit)
			offset := ui.TimelineOffset
			if offset < 0 {
				offset = 0
			}
			if offset > maxOffset {
				offset = maxOffset
			}
			end := totalTimeline - offset
			start := max(0, end-limit)
			hiddenTimeline = start
			newerTimeline = totalTimeline - end
			visible := s.Timeline[start:end]
			collectInspector := ui.RightBarOpen && ui.RightBarTab != "terminal"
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
								sub := FirstLinePreview(tit.Text, 64)
								if IsUnifiedDiff(tit.Text) {
									add, del := CountDiffLines(tit.Text)
									inspector.DiffAdd += add
									inspector.DiffDel += del
									sub = fmt.Sprintf("+%d -%d", add, del)
								}
								verb, _, tgt, ic, _ := ClassifyToolDetail(tit.Title, tit.ToolKind)
								tgt = CleanToolTarget(verb, tgt, s.Workspace)
								recentTools = append(recentTools, model.ToolSummary{
									Title:    tit.Title,
									Verb:     verb,
									Target:   tgt,
									Icon:     ic,
									Subtitle: sub,
									Status:   tit.Status,
								})
								idx++
								continue
							}
							step := buildToolStepView(tit, idx, s.Workspace, collectInspector, &inspector, &recentTools, hooks)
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
						thinking, prose, thinkActive := ExtractThinking(it.Text, it.Streaming)
						prose = StripACPHandoffBlocks(prose)
						entry.Thinking = TruncateDisplayText(thinking, MaxThinkingDisplayLines, MaxThinkingDisplayBytes)
						entry.ThinkActive = thinkActive
						if thinkActive && entry.Duration == "" {
							entry.Duration = formatDurationSpan(it.StartedAt, now)
						}
						entry.Text = prose
						if hooks.AssistantHTML != nil {
							entry.SafeHTML = hooks.AssistantHTML(prose)
						}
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
							entry.Thinking = TruncateDisplayText(it.Text, MaxThinkingDisplayLines, MaxThinkingDisplayBytes)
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
							entry.Text = TruncateDisplayText(it.Text, MaxToolOutputLines, MaxToolOutputBytes)
							decorateStatusEntry(&entry, it.Status)
						} else {
							decorateStatusEntry(&entry, it.Status)
						}
					case desktopstate.TimelineSubagent:
						if it.Text != "" {
							entry.Text = TruncateDisplayText(it.Text, MaxToolOutputLines, MaxToolOutputBytes)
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
						Summary:     TruncateDisplayText(sa.Summary, MaxToolOutputLines, MaxToolOutputBytes),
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
		if ui.QuestionSteps != nil {
			step = ui.QuestionSteps[qItem.RequestID]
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
	activeTermID := strings.TrimSpace(ui.ActiveTerminalID)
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
	nativeTermEnabled := ui.NativeTermEnabled
	if !nativeTermEnabled && ui.RightBarOpen && ui.RightBarTab == "terminal" && activeTermID != "" {
		for i, term := range snap.Terminals {
			if term.ID == activeTermID {
				if hooks.TerminalHTML != nil {
					terminals[i].SafeHTML = hooks.TerminalHTML(term.Screen, MaxTerminalDisplayLines)
				}
				break
			}
		}
	}

	theme := NormalizeTheme(ui.Theme)
	if snap.Theme != "" && ui.Theme == "" {
		theme = NormalizeTheme(snap.Theme)
	}

	var (
		modalProject           *model.ProjectItem
		modalProjectRuntimes   []model.ProjectRuntimeItem
		modalProjectHostID     string
		modalProjectHostName   string
		modalProjectHostRemote bool
		modalProjectHostOnline bool
	)
	if ui.Modal == "project" && ui.ModalProjectID != "" {
	findModalProj:
		for _, h := range hosts {
			for i := range h.Projects {
				if h.Projects[i].ID == ui.ModalProjectID {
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

	profileSettingsVM := BuildProfileSettingsView(snap)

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
	if ui.Modal == "image" && ui.ImageID != "" {
		if att, ok := FindAttachmentInSnapshot(snap, ui.ImageID); ok {
			imageVM = &model.ImageViewerView{
				ID:        att.ID,
				Name:      att.Name,
				Width:     att.Width,
				Height:    att.Height,
				SizeBytes: att.SizeBytes,
				MIME:      att.MIME,
				Zoom:      ui.ImageZoom,
				Rotate:    ui.ImageRotate,
			}
		}
	}

	var draftAttViews []model.AttachmentView
	if len(ui.DraftAttachments) > 0 {
		draftAttViews = make([]model.AttachmentView, 0, len(ui.DraftAttachments))
		for _, a := range ui.DraftAttachments {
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
	if ui.View == "session" {
		composerMenu = ui.ComposerMenu
	}
	selectedAgentID := strings.ToLower(strings.TrimSpace(snap.SelectedAgentID))
	if selectedAgentID == "" {
		selectedAgentID = controller.ProtonmanAgentID
	}
	var activeAgent *model.AgentView
	if ui.View == "session" && activeSess != nil {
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
	authAgentID := strings.ToLower(strings.TrimSpace(ui.AuthAgentID))
	authAgent := model.FindAgent(agents, authAgentID)
	if authAgentID == "" || authAgent == nil {
		authAgentID = controller.ProtonmanAgentID
		authAgent = model.FindAgent(agents, authAgentID)
	}
	if authAgent != nil && !authAgent.IsProtonman {
		state := authAgent.AuthState
		if state == "" {
			state = authAgent.State
		}
		authVM = model.AuthView{
			State:           state,
			Supported:       authAgent.AuthStatusSupported,
			LogoutSupported: authAgent.LogoutSupported,
			Busy:            authAgent.AuthBusy,
			BusyMethodID:    authAgent.AuthBusyMethodID,
			Progress:        authAgent.AuthProgress,
			Error:           authAgent.AuthError,
			Accounts:        authAgent.AuthAccounts,
			Methods:         authAgent.AuthMethods,
		}
	}
	return model.ViewModel{
		Theme:                   theme,
		View:                    ui.View,
		Host:                    activeHost,
		Hosts:                   hosts,
		ExpandedProjID:          expandedID,
		ExpandedProjIDs:         expandedIDs,
		ActiveProj:              activeProj,
		ActiveSession:           activeSess,
		SidebarCollapsed:        ui.SidebarCollapsed,
		ProjectsCollapsed:       ui.ProjectsCollapsed,
		PinnedCollapsed:         ui.PinnedCollapsed,
		PinnedSessions:          pinnedEntries,
		RightBarOpen:            ui.RightBarOpen,
		RightBarTab:             ui.RightBarTab,
		RightBarExpanded:        ui.RightBarExpanded,
		TermMenuOpen:            ui.TermMenuOpen,
		ComposerMenu:            composerMenu,
		SwitcherOpen:            switcherOpen,
		SessionMenuID:           ui.SessionMenuID,
		SessionMenuScope:        ui.SessionMenuScope,
		ConfirmDeleteID:         ui.ConfirmDeleteID,
		RenamingSessionID:       ui.RenamingSessionID,
		RenamingSessionScope:    ui.RenamingSessionScope,
		FilterMode:              filterMode,
		AgentFilter:             agentFilter,
		FilterOpen:              ui.FilterOpen,
		SearchOpen:              ui.SearchOpen,
		ShowAllSessions:         ui.ShowAllSessions,
		ShowAllProjIDs:          ui.ShowAllProjIDs,
		Query:                   ui.Query,
		Recent:                  allRecent,
		SearchMatches:           matches,
		Timeline:                timelineItems,
		TotalTimelineItems:      totalTimeline,
		HiddenTimelineItems:     hiddenTimeline,
		NewerTimelineItems:      newerTimeline,
		Subagents:               subViews,
		SessionBusy:             busy,
		Status:                  snap.Status,
		CanSteer:                canSteer,
		SessionsLoading:         snap.SessionsLoading,
		CreatingSession:         snap.CreatingSession,
		HistoryLoading:          snap.HistoryState == controller.HistoryStateLoading,
		Runtime:                 runtimeVM,
		DraftAttachments:        draftAttViews,
		DraftError:              ui.DraftError,
		Permissions:             perms,
		Questions:               questions,
		Inspector:               inspector,
		Terminals:               terminals,
		ActiveTerminalID:        activeTermID,
		TerminalError:           snap.TerminalError,
		NativeTerminal:          nativeTermEnabled,
		Modal:                   ui.Modal,
		SettingsTab:             ui.SettingsTab,
		SettingsDetailKind:      ui.SettingsDetailKind,
		SettingsDetailID:        ui.SettingsDetailID,
		SettingsPreset:          ui.SettingsPreset,
		PermSubTab:              NormalizePermSubTab(ui.PermSubTab),
		AgentsSubTab:            NormalizeAgentsSubTab(ui.AgentsSubTab),
		ModalProject:            modalProject,
		ModalProjectRuntimes:    modalProjectRuntimes,
		ModalProjectHostID:      modalProjectHostID,
		ModalProjectHostName:    modalProjectHostName,
		ModalProjectHostRemote:  modalProjectHostRemote,
		ModalProjectHostOnline:  modalProjectHostOnline,
		ConfirmRemoveProjectKey: ui.ConfirmRemoveProjectKey,
		ModalNotice:             ui.ModalNotice,
		ModalError:              ui.ModalError,
		Auth:                    authVM,
		Providers:               providersVM,
		MCP:                     mcpVM,
		PermissionSettings:      permSettingsVM,
		ProfileSettings:         profileSettingsVM,
		ProjectSettingsErr:      snap.ProjectSettingsError,
		SSHProfiles:             sshProfiles,
		SSHConfigHosts:          ui.SSHConfigHosts,
		Agents:                  agents,
		SelectedAgentID:         selectedAgentID,
		ActiveAgent:             activeAgent,
		PendingAuthAgent:        pendingAuthAgent,
		AuthAgentID:             authAgentID,
		RemotePicker:            ui.RemotePicker,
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
		Updates:                 BuildUpdatesView(snap, ui, now),
	}
}
