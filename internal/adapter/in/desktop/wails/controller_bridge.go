//go:build desktop_wails

package wailsdesktop

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/controller"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/wails/views/model"
	"github.com/phongsathornpt/protonman/internal/app"
	"github.com/phongsathornpt/protonman/internal/base/buildinfo"
	"github.com/phongsathornpt/protonman/internal/core/sshconnection"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
	"github.com/phongsathornpt/protonman/internal/platform/appdirs"
)

const (
	defaultTimelinePageSize = 60
	maxTimelinePageSize     = 150 // hard DOM window cap (memory-first P0)
	defaultVisibleSessions  = 6   // matches sidebar-remote-ref.html
	defaultHomeRecentCap    = 4   // keeps initial Home above-the-fold at 1200x720 (avoids extra scroll layer)
	maxVisibleSessionsCap   = 60  // never dump 1,000+ rows into WebKit DOM
	maxSearchResults        = 50
	refreshCoalesceDelay    = 120 * time.Millisecond
)

// runtimeController abstracts the shared desktop controller so HTTP handler
// tests can run fast without spawning a real ACP subprocess.
type runtimeController interface {
	Snapshot() controller.Snapshot
	SelectSessionForAgent(agentID, sessionID string)
	SelectProject(projectID string)
	NewSession()
	SetTheme(theme string)
	SetFilterMode(mode string)
	TogglePinSession(sessionID string, agentIDs ...string)
	DeleteSessionAsync(sessionID string, agentIDs ...string)
	RenameSession(sessionID, newTitle string, agentIDs ...string)
	RefreshSessionsAsync()
	SendExpandedPrompt(prompt controller.ExpandedPrompt) string
	CancelPrompt()
	SetRuntimeModel(provider, model string)
	SetRuntimeReasoning(value string)
	SetRuntimePermissionMode(value string)
	ResolvePermission(requestID, optionID string)
	ResolveQuestion(requestID string, response desktopstate.QuestionResponse)
	StartTerminal()
	WriteTerminal(id string, data []byte)
	KillTerminal(id string)
	ClearTerminal(id string)
	CloseTerminal(id string)
	// Phase 4: Auth, Providers, MCP, Permissions, Project Settings, SSH & Remote Picker.
	RefreshAuthStatus()
	Authenticate(methodID string)
	Logout()
	RefreshProvidersAsync()
	SaveProvider(params controller.ProvidersSaveParams, onDone func(err error))
	DeleteProvider(providerName string, onDone func(err error))
	SaveMCPIntegration(name, command, argsJSON, envJSON string)
	RemoveMCPIntegration(name string)
	ReconnectMCP()
	RefreshPermissionSettingsAsync()
	SavePermissionSettingsAsync(settings controller.PermissionSettingsSnapshot, onDone func(error))
	SaveProjectSettings(settings app.ProjectWorkspaceSettings) error
	RemoveProject(workspaceKey string) error
	RefreshProjectAvailability()
	SaveSSHConnection(profile sshconnection.Profile) (sshconnection.Profile, error)
	DeleteSSHConnection(id string) error
	TestSSHConnection(id, password, passphrase string) error
	ConnectSSH(id, password, passphrase string) error
	DisconnectSSH(id string) error
	OpenSSHRemoteSession(id string) error
	ListRemoteDirectories(agentID, remotePath string) (controller.RemoteDirList, error)
	AddRemoteProject(agentID, remotePath, name string) error
}

type refreshCoalescer struct {
	mu      sync.Mutex
	delay   time.Duration
	emit    func()
	timer   *time.Timer
	stopped bool
}

func newRefreshCoalescer(delay time.Duration, emit func()) *refreshCoalescer {
	return &refreshCoalescer{delay: delay, emit: emit}
}

func (r *refreshCoalescer) Notify() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped || r.emit == nil || r.timer != nil {
		return
	}
	r.timer = time.AfterFunc(r.delay, func() {
		r.mu.Lock()
		r.timer = nil
		stopped := r.stopped
		emit := r.emit
		r.mu.Unlock()
		if !stopped && emit != nil {
			emit()
		}
	})
}

func (r *refreshCoalescer) Stop() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopped = true
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
}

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
	hosts := buildHosts(snap)
	sessionsByProj := make(map[string][]model.SessionItem, len(snap.State.Projects))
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

	q := strings.ToLower(strings.TrimSpace(ui.query))
	var matches []model.RecentEntry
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
		if filterMode == "pinned" && !pinned {
			continue
		}
		if filterMode == "running" && !isRunning {
			continue
		}
		sessionsByProj[sess.ProjectID] = append(sessionsByProj[sess.ProjectID], item)
	}

	for i := range hosts {
		for _, p := range snap.State.Projects {
			if !projectBelongsToHost(p, hosts[i]) {
				continue
			}
			name := projNames[p.ID]
			allProjSessions := sessionsByProj[p.ID]
			limit := defaultVisibleSessions
			if ui.showAllSessions {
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
						access = app.FolderAccessReadWrite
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
				Path:          projectDisplayPath(p),
				Folders:       allProjFolders,
				FolderDetails: folderDetails,
				Sessions:      shown,
				TotalSessions: len(allProjSessions),
			})
		}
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

	expandedID := strings.TrimSpace(ui.expandedProjID)
	if ui.projectCollapsed {
		expandedID = ""
	}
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
				if !ui.projectCollapsed {
					expandedID = activeProj.ID
				}
				break
			}
		}
	}
	if activeProj == nil && len(activeHost.Projects) > 0 {
		activeProj = &activeHost.Projects[0]
		if !ui.projectCollapsed && expandedID == "" {
			expandedID = activeProj.ID
		}
	}

	var activeSess *model.SessionItem
	var timelineItems []model.TimelineEntry
	var subViews []model.SubagentView
	var recentTools []model.ToolSummary
	var inspector model.InspectorView
	var runtimeVM model.RuntimeView
	totalTimeline := 0
	busy := false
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
			activeSess = &model.SessionItem{
				ID:      s.ID,
				AgentID: agentID,
				Title:   title,
				Time:    relativeActivity(s.LastActivityAt, now),
				Running: busy,
			}
			runtimeVM = model.RuntimeView{
				Provider:        s.Runtime.Provider,
				Model:           s.Runtime.Model,
				Reasoning:       s.Runtime.Reasoning,
				PermissionMode:  s.Runtime.PermissionMode,
				AvailableModels: s.AvailableModels,
			}
			if runtimeVM.Model == "" {
				runtimeVM.Model = snap.ActiveModel
			}
			if runtimeVM.Provider == "" {
				runtimeVM.Provider = snap.ActiveProvider
			}
			todoDone := 0
			for _, td := range s.Context.Todo.Items {
				if strings.EqualFold(td.Status, "completed") || strings.EqualFold(td.Status, "done") {
					todoDone++
				}
			}
			inspector = model.InspectorView{
				Goal:         s.Context.Goal,
				TodoDone:     todoDone,
				TodoCount:    len(s.Context.Todo.Items),
				MemoryCount:  len(s.Context.Memory.Workspace) + len(s.Context.Memory.Global),
				SkillsCount:  len(s.Skills),
				ContextUsed:  s.Usage.Used,
				ContextLimit: s.Usage.Size,
			}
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
			timelineItems = make([]model.TimelineEntry, 0, len(visible))
			for idx := 0; idx < len(visible); idx++ {
				it := visible[idx]
				if it.Kind == desktopstate.TimelineTool {
					steps := make([]model.ToolStepView, 0, 4)
					var minStart, maxEnd time.Time
					groupActive := false
					var readCnt, editCnt, runCnt, searchCnt, otherCnt int
					for idx < len(visible) && visible[idx].Kind == desktopstate.TimelineTool {
						tit := visible[idx]
						step := buildToolStepView(tit, idx, ui.rightBarOpen && ui.rightBarTab != "terminal", &inspector, &recentTools)
						if step.Status == "" || step.Status == "running" || step.Status == "in_progress" || step.Status == "pending" || tit.Streaming {
							groupActive = true
						}
						if !tit.StartedAt.IsZero() && (minStart.IsZero() || tit.StartedAt.Before(minStart)) {
							minStart = tit.StartedAt
						}
						if !tit.FinishedAt.IsZero() && tit.FinishedAt.After(maxEnd) {
							maxEnd = tit.FinishedAt
						}
						switch step.Verb {
						case "Read":
							readCnt++
						case "Edited":
							editCnt++
						case "Ran":
							runCnt++
						case "Searched":
							searchCnt++
						default:
							otherCnt++
						}
						steps = append(steps, step)
						idx++
					}
					idx--
					groupID := steps[0].ID
					if groupID == "" {
						groupID = fmt.Sprintf("tool-group-%d", idx)
					}
					timelineItems = append(timelineItems, model.TimelineEntry{
						ID:           "grp-" + groupID,
						Kind:         "tool-group",
						GroupTools:   steps,
						GroupActive:  groupActive,
						GroupSummary: formatToolGroupSummary(readCnt, editCnt, runCnt, searchCnt, otherCnt),
						Duration:     formatDurationSpan(minStart, maxEnd),
						Streaming:    groupActive,
					})
					continue
				}
				entry := model.TimelineEntry{
					ID:        it.ID,
					Kind:      string(it.Kind),
					Title:     it.Title,
					Text:      it.Text,
					Status:    it.Status,
					Streaming: it.Streaming,
					Duration:  formatDurationSpan(it.StartedAt, it.FinishedAt),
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
					entry.Thinking = thinking
					entry.ThinkActive = thinkActive
					entry.Text = prose
					entry.SafeHTML = renderAssistantHTML(prose)
				case desktopstate.TimelineStatus:
					if strings.EqualFold(it.Status, "thought") {
						entry.Kind = "thinking"
						entry.Thinking = it.Text
						entry.ThinkActive = it.Streaming
					}
				}
				timelineItems = append(timelineItems, entry)
			}
			if len(recentTools) > 8 {
				recentTools = recentTools[len(recentTools)-8:]
			}
			inspector.RecentTools = recentTools
			if len(s.Subagents) > 0 {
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
					subViews = append(subViews, model.SubagentView{
						ID:      sa.ID,
						Profile: sa.Profile,
						Task:    sa.Task,
						Summary: sa.Summary,
						Status:  sa.Status,
						Steps:   steps,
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
		perms = append(perms, model.PermissionCard{
			RequestID: p.RequestID,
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
	liveQuestions := make(map[string]struct{}, len(snap.State.QuestionInbox))
	for _, qItem := range snap.State.QuestionInbox {
		if len(qItem.Questions) == 0 {
			continue
		}
		liveQuestions[qItem.RequestID] = struct{}{}
		step := 0
		if ui.questionDrafts != nil {
			step = ui.questionDrafts[qItem.RequestID].step
		}
		if step < 0 {
			step = 0
		}
		if step >= len(qItem.Questions) {
			step = len(qItem.Questions) - 1
		}
		cur := qItem.Questions[step]
		questions = append(questions, model.QuestionCard{
			RequestID:   qItem.RequestID,
			Question:    cur.Question,
			Options:     cur.Options,
			Recommended: cur.Recommended,
			StepIndex:   step,
			TotalCount:  len(qItem.Questions),
		})
	}
	for reqID := range ui.questionDrafts {
		if _, ok := liveQuestions[reqID]; !ok {
			delete(ui.questionDrafts, reqID)
		}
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
	// Memory-first P0: render colored HTML only for the single active visible terminal.
	if ui.rightBarOpen && ui.rightBarTab == "terminal" && activeTermID != "" {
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
	return model.ViewModel{
		Theme:                   theme,
		View:                    ui.view,
		Host:                    activeHost,
		Hosts:                   hosts,
		ExpandedProjID:          expandedID,
		ActiveProj:              activeProj,
		ActiveSession:           activeSess,
		SidebarCollapsed:        ui.sidebarCollapsed,
		ProjectsCollapsed:       ui.projectsCollapsed,
		RightBarOpen:            ui.rightBarOpen,
		RightBarTab:             ui.rightBarTab,
		RightBarExpanded:        ui.rightBarExpanded,
		TermMenuOpen:            ui.termMenuOpen,
		SwitcherOpen:            switcherOpen,
		SessionMenuID:           ui.sessionMenuID,
		ConfirmDeleteID:         ui.confirmDeleteID,
		RenamingSessionID:       ui.renamingSessionID,
		FilterMode:              filterMode,
		FilterOpen:              ui.filterOpen,
		SearchOpen:              ui.searchOpen,
		ShowAllSessions:         ui.showAllSessions,
		Query:                   ui.query,
		Recent:                  allRecent,
		SearchMatches:           matches,
		Timeline:                timelineItems,
		TotalTimelineItems:      totalTimeline,
		Subagents:               subViews,
		SessionBusy:             busy,
		Runtime:                 runtimeVM,
		DraftAttachments:        draftAttViews,
		Permissions:             perms,
		Questions:               questions,
		Inspector:               inspector,
		Terminals:               terminals,
		ActiveTerminalID:        activeTermID,
		TerminalError:           snap.TerminalError,
		Modal:                   ui.modal,
		SettingsTab:             ui.settingsTab,
		SettingsDetailKind:      ui.settingsDetailKind,
		SettingsDetailID:        ui.settingsDetailID,
		SettingsPreset:          ui.settingsPreset,
		PermSubTab:              normalizePermSubTab(ui.permSubTab),
		ModalProject:            modalProject,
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
		ProjectSettingsErr:      snap.ProjectSettingsError,
		SSHProfiles:             sshProfiles,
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
	}
}

func findAttachmentInSnapshot(snap controller.Snapshot, id string) (desktopstate.AttachmentState, bool) {
	id = strings.TrimSpace(id)
	if id == "" || strings.ContainsAny(id, "/\\") || strings.Contains(id, "..") {
		return desktopstate.AttachmentState{}, false
	}
	for _, sess := range snap.State.Sessions {
		for _, item := range sess.Timeline {
			for _, att := range item.Attachments {
				if att.ID == id {
					return att, true
				}
			}
		}
	}
	return desktopstate.AttachmentState{}, false
}

func firstLinePreview(s string, maxRunes int) string {
	for len(s) > 0 {
		line, rest, ok := strings.Cut(s, "\n")
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			r := []rune(trimmed)
			if len(r) > maxRunes {
				return string(r[:maxRunes]) + "…"
			}
			return trimmed
		}
		if !ok {
			break
		}
		s = rest
	}
	return ""
}

func countDiffLines(text string) (add, del int) {
	for len(text) > 0 {
		line, rest, ok := strings.Cut(text, "\n")
		if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++ ") {
			add++
		} else if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "--- ") {
			del++
		}
		if !ok {
			break
		}
		text = rest
	}
	return add, del
}

// extractThinking splits a leading <think>...</think> block (or unclosed
// <think>... while streaming) out of assistant prose. Zero extra allocations
// when no <think> tag is present.
func extractThinking(text string, streaming bool) (thinking, rest string, active bool) {
	trimmed := strings.TrimLeft(text, " \t\r\n")
	if !strings.HasPrefix(trimmed, "<think>") {
		return "", text, false
	}
	afterOpen := trimmed[len("<think>"):]
	if end := strings.Index(afterOpen, "</think>"); end >= 0 {
		think := strings.TrimSpace(afterOpen[:end])
		body := strings.TrimLeft(afterOpen[end+len("</think>"):], "\r\n")
		return think, body, false
	}
	return strings.TrimSpace(afterOpen), "", streaming
}

func formatDurationSpan(start, end time.Time) string {
	if start.IsZero() || end.IsZero() || end.Before(start) {
		return ""
	}
	d := end.Sub(start)
	sec := int(d.Round(time.Second).Seconds())
	if sec < 60 {
		return fmt.Sprintf("%ds", max(1, sec))
	}
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

func classifyToolVerb(title string) (verb, target string) {
	trimmed := strings.TrimSpace(title)
	head, tail, _ := strings.Cut(trimmed, " ")
	lower := strings.ToLower(head)
	switch lower {
	case "read", "ls", "cat":
		return "Read", strings.TrimSpace(tail)
	case "edit", "edited", "write", "replace", "patch":
		return "Edited", strings.TrimSpace(tail)
	case "bash", "run", "ran", "shell", "exec":
		return "Ran", strings.TrimSpace(tail)
	case "grep", "find", "search", "searched":
		return "Searched", strings.TrimSpace(tail)
	default:
		return head, strings.TrimSpace(tail)
	}
}

func buildToolStepView(it desktopstate.TimelineItem, idx int, collectInspector bool, inspector *model.InspectorView, recentTools *[]model.ToolSummary) model.ToolStepView {
	verb, target := classifyToolVerb(it.Title)
	if target == "" {
		target = it.Title
	}
	id := it.ID
	if id == "" {
		id = fmt.Sprintf("tool-%d", idx)
	}
	step := model.ToolStepView{
		ID:       id,
		Title:    it.Title,
		Verb:     verb,
		Target:   target,
		Status:   it.Status,
		Duration: formatDurationSpan(it.StartedAt, it.FinishedAt),
		Text:     it.Text,
	}
	if isUnifiedDiff(it.Text) {
		step.SafeHTML = renderDiffHTML(it.Text)
		add, del := countDiffLines(it.Text)
		step.DiffAdd = add
		step.DiffDel = del
		if collectInspector {
			inspector.DiffAdd += add
			inspector.DiffDel += del
		}
	}
	if collectInspector {
		*recentTools = append(*recentTools, model.ToolSummary{
			Title:    it.Title,
			Subtitle: firstLinePreview(it.Text, 64),
			Status:   it.Status,
		})
	}
	return step
}

func formatToolGroupSummary(readCnt, editCnt, runCnt, searchCnt, otherCnt int) string {
	parts := make([]string, 0, 4)
	explored := readCnt + searchCnt
	if explored == 1 {
		parts = append(parts, "Explored 1 item")
	} else if explored > 1 {
		parts = append(parts, fmt.Sprintf("Explored %d items", explored))
	}
	if runCnt == 1 {
		parts = append(parts, "ran 1 command")
	} else if runCnt > 1 {
		parts = append(parts, fmt.Sprintf("ran %d commands", runCnt))
	}
	if editCnt == 1 {
		parts = append(parts, "edited 1 file")
	} else if editCnt > 1 {
		parts = append(parts, fmt.Sprintf("edited %d files", editCnt))
	}
	if otherCnt == 1 {
		parts = append(parts, "1 step")
	} else if otherCnt > 1 {
		parts = append(parts, fmt.Sprintf("%d steps", otherCnt))
	}
	if len(parts) == 0 {
		return "Tool activity"
	}
	out := strings.Join(parts, ", ")
	if out[0] >= 'a' && out[0] <= 'z' {
		return strings.ToUpper(out[:1]) + out[1:]
	}
	return out
}
