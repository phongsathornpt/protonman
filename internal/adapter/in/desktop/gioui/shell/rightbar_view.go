//go:build desktop || desktop_gio

package shell

import (
	"fmt"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	rightbarcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/rightbar"
	settingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/settings"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	"github.com/phongsathornpt/protonman/internal/app"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func rightBarStateFromApp(state app.DesktopRightBarState) rightbarcomponent.State {
	state = app.NormalizeDesktopRightBarState(state)
	return rightbarcomponent.NormalizeState(rightbarcomponent.State{
		Open:               state.Open,
		WidthDp:            state.WidthDp,
		ViewMode:           state.ViewMode,
		ToolsFilter:        state.ToolsFilter,
		InspectorTab:       state.InspectorTab,
		ToolsCollapsed:     state.ToolsCollapsed,
		TerminalCollapsed:  state.TerminalCollapsed,
		InspectorCollapsed: state.InspectorCollapsed,
		ToolsHidden:        state.ToolsHidden,
		TerminalHidden:     state.TerminalHidden,
		InspectorHidden:    state.InspectorHidden,
		ActiveTerminalID:   state.ActiveTerminalID,
		ExpandedToolIDs:    state.ExpandedToolIDs,
		ToolActivitySeen:   state.ToolActivitySeen,
		UserClosed:         state.UserClosed,
	})
}

func rightBarStateToApp(state rightbarcomponent.State, width unit.Dp) app.DesktopRightBarState {
	widthDp := float32(width)
	if widthDp <= 0 {
		widthDp = state.WidthDp
	}
	return app.NormalizeDesktopRightBarState(app.DesktopRightBarState{
		Open:               state.Open,
		WidthDp:            widthDp,
		ViewMode:           state.ViewMode,
		ToolsFilter:        state.ToolsFilter,
		InspectorTab:       state.InspectorTab,
		ToolsCollapsed:     state.ToolsCollapsed,
		TerminalCollapsed:  state.TerminalCollapsed,
		InspectorCollapsed: state.InspectorCollapsed,
		ToolsHidden:        state.ToolsHidden,
		TerminalHidden:     state.TerminalHidden,
		InspectorHidden:    state.InspectorHidden,
		ActiveTerminalID:   state.ActiveTerminalID,
		ExpandedToolIDs:    state.ExpandedToolIDs,
		ToolActivitySeen:   state.ToolActivitySeen,
		UserClosed:         state.UserClosed,
	})
}

func (s *Shell) toggleRightBar(windowWidth unit.Dp) {
	if s.rightBarComponent == nil {
		return
	}
	open := !s.rightBarComponent.Open()
	s.rightBarComponent.SetOpen(open)
	s.inspectorComponent.SetVisible(open)
	_ = windowWidth
}

// syncRightBar loads the per-session right-bar layout on session switch and
// keeps the legacy inspector visibility flag aligned with the right bar.
func (s *Shell) syncRightBar(snapshot controller.Snapshot) {
	session, ok := selectedSession(snapshot.State)
	if !ok {
		s.rightBarSessionKey = ""
		s.rightBarAgentID = ""
		s.rightBarSessionID = ""
		s.rightBarWidthDirty = false
		return
	}
	storageKey := controller.SessionStorageKey(snapshot.State, session.Ref())
	if s.rightBarToolCount == nil {
		s.rightBarToolCount = make(map[string]int)
	}
	toolCount := countSessionTools(session)
	if storageKey != s.rightBarSessionKey {
		s.flushRightBarWidth()
		s.pruneRightBarToolCounts(snapshot.State)
		// Projections hold references to the previous session's tool output.
		// Drop them on switch so inactive sessions do not stay retained.
		s.rightBarToolCache.Reset()
		saved := snapshot.RightBarStates[storageKey]
		state := rightBarStateFromApp(saved)
		// The reference shell displays the right bar by default unless the
		// user explicitly closed it for this session. Keeping rightBarComponent
		// and inspectorComponent in lockstep prevents mode switches (such as
		// opening Terminal) from emitting Open=false and hiding the panel.
		if !state.UserClosed {
			state.Open = true
		}
		s.rightBarComponent.LoadState(storageKey, state)
		s.inspectorComponent.SetVisible(state.Open)
		s.rightBarSessionKey = storageKey
		s.rightBarAgentID = session.AgentID
		s.rightBarSessionID = session.ID
		if state.WidthDp > 0 {
			s.inspectorWidth = unit.Dp(state.WidthDp)
		} else {
			s.inspectorWidth = 0
		}
		s.rightBarToolCount[storageKey] = toolCount
		return
	}
	previous := s.rightBarToolCount[storageKey]
	if toolCount > previous {
		s.rightBarToolCount[storageKey] = toolCount
		if snapshot.HistoryState != controller.HistoryStateLoading && controller.SessionBusy(session.Status) {
			if s.rightBarComponent.AutoOpenForToolActivity() {
				s.inspectorComponent.SetVisible(true)
			}
		}
	} else {
		s.rightBarToolCount[storageKey] = toolCount
	}
}

func countSessionTools(session desktopstate.SessionState) int {
	count := 0
	for _, item := range session.Timeline {
		if item.Kind == desktopstate.TimelineTool && !item.Historical {
			count++
		}
	}
	return count
}

// pruneRightBarToolCounts keeps the per-session activity counters bounded by
// the live session set when the user switches away from deleted sessions.
func (s *Shell) pruneRightBarToolCounts(state desktopstate.State) {
	if len(s.rightBarToolCount) == 0 {
		return
	}
	live := make(map[string]struct{}, len(state.Sessions))
	for _, session := range state.Sessions {
		live[controller.SessionStorageKey(state, session.Ref())] = struct{}{}
	}
	for key := range s.rightBarToolCount {
		if _, ok := live[key]; !ok {
			delete(s.rightBarToolCount, key)
		}
	}
}

func (s *Shell) handleRightBarStateChange(state rightbarcomponent.State) {
	s.inspectorComponent.SetVisible(state.Open)
	if s.bind.SaveRightBarState == nil || s.rightBarSessionID == "" {
		return
	}
	appState := rightBarStateToApp(state, s.inspectorWidth)
	s.bind.SaveRightBarState(s.rightBarAgentID, s.rightBarSessionID, appState)
}

// queueRightBarWidth marks a dragged width for debounced persistence.
func (s *Shell) queueRightBarWidth() {
	s.rightBarWidthDirty = true
	s.rightBarWidthDirtyAt = time.Now()
}

func (s *Shell) flushRightBarWidth() {
	if !s.rightBarWidthDirty || s.bind.SaveRightBarState == nil || s.rightBarSessionID == "" {
		s.rightBarWidthDirty = false
		return
	}
	state := rightBarStateToApp(s.rightBarComponent.State(), s.inspectorWidth)
	s.bind.SaveRightBarState(s.rightBarAgentID, s.rightBarSessionID, state)
	s.rightBarWidthDirty = false
}

func (s *Shell) maybePersistRightBarWidth(gtx layout.Context) {
	if !s.rightBarWidthDirty {
		return
	}
	if time.Since(s.rightBarWidthDirtyAt) >= 200*time.Millisecond {
		s.flushRightBarWidth()
		return
	}
	gtx.Execute(op.InvalidateCmd{At: s.rightBarWidthDirtyAt.Add(200 * time.Millisecond)})
}

func (s *Shell) layoutRightBar(gtx layout.Context, session desktopstate.SessionState, snapshot controller.Snapshot, compact bool) layout.Dimensions {
	width := rightbarcomponent.PanelWidth
	if s.inspectorWidth > 0 {
		width = clampPaneWidth(s.inspectorWidth, uikit.InspectorMinWidth, uikit.InspectorMaxWidth)
	}
	return s.layoutRightBarFixed(gtx, session, snapshot, width, compact)
}

func (s *Shell) layoutRightBarFixed(gtx layout.Context, session desktopstate.SessionState, snapshot controller.Snapshot, width unit.Dp, compact bool) layout.Dimensions {
	if !compact {
		gtx.Constraints.Min.X = gtx.Dp(layoutInspectorWidth(width, gtx.Metric.PxToDp(gtx.Constraints.Max.X)))
		gtx.Constraints.Max.X = gtx.Dp(layoutInspectorWidth(width, gtx.Metric.PxToDp(gtx.Constraints.Max.X)))
	}
	return s.rightBarComponent.Layout(gtx, s.rightBarInputAt(session, snapshot, width, compact, gtx.Now))
}

func (s *Shell) rightBarInput(session desktopstate.SessionState, snapshot controller.Snapshot, width unit.Dp, compact bool) rightbarcomponent.ViewInput {
	return s.rightBarInputAt(session, snapshot, width, compact, time.Now())
}

func (s *Shell) rightBarInputAt(session desktopstate.SessionState, snapshot controller.Snapshot, width unit.Dp, compact bool, now time.Time) rightbarcomponent.ViewInput {
	return rightbarcomponent.ViewInput{
		Snapshot: s.rightBarSnapshotAt(session, snapshot, now),
		Chrome:   s.baseChrome(),
		Width:    width,
		Compact:  compact,
		RenderInspector: func(gtx layout.Context, tab, index int) layout.Dimensions {
			return s.layoutInspectorPanel(gtx, session, snapshot, tab, index)
		},
		Actions: rightbarcomponent.Actions{
			StartTerminal:  s.bind.StartTerminal,
			WriteTerminal:  s.bind.WriteTerminal,
			ResizeTerminal: s.bind.ResizeTerminal,
			KillTerminal:   s.bind.KillTerminal,
			ClearTerminal:  s.bind.ClearTerminal,
			CloseTerminal:  s.bind.CloseTerminal,
			ShowInTranscript: func(toolID string) {
				s.revealToolInTranscript(session, toolID)
			},
			OpenPlugins: func() {
				s.openSettingsModalAt(settingscomponent.MCPTab)
			},
			OnStateChange: s.handleRightBarStateChange,
		},
	}
}

func (s *Shell) revealToolInTranscript(session desktopstate.SessionState, toolID string) {
	target := -1
	for i, item := range session.Timeline {
		if item.Kind == desktopstate.TimelineTool && item.ID == toolID {
			target = i
			break
		}
	}
	if target < 0 {
		return
	}
	rows := s.transcriptRows(session)
	rowIndex := 0
	for i, row := range rows {
		if row.index <= target && target < row.toolsEnd {
			rowIndex = i
			break
		}
		if row.index == target {
			rowIndex = i
			break
		}
	}
	timeline := s.conversationUI.Timeline()
	timeline.ScrollToEnd = false
	timeline.Position = layout.Position{First: rowIndex}
}

const maxRightBarToolCacheEntries = 256

type rightBarToolCacheKey struct {
	sessionKey string
	itemID     string
}

type rightBarToolProjection struct {
	rev              uint64
	rawStatus        string
	streaming        bool
	historical       bool
	title            string
	name             string
	target           string
	icon             uikit.IconKind
	normalizedStatus string
	statusLabel      string
	output           string
	derivedOutput    bool
	isDiff           bool
	additions        int
	deletions        int
	omitted          int
}

func (s *Shell) rightBarSnapshot(session desktopstate.SessionState, snapshot controller.Snapshot) rightbarcomponent.Snapshot {
	return s.rightBarSnapshotAt(session, snapshot, time.Now())
}

func (s *Shell) rightBarSnapshotAt(session desktopstate.SessionState, snapshot controller.Snapshot, now time.Time) rightbarcomponent.Snapshot {
	storageKey := controller.SessionStorageKey(snapshot.State, session.Ref())
	// Most timeline entries are messages, so over-reserving to the whole
	// timeline wastes memory on tool-light conversations.
	tools := make([]rightbarcomponent.ToolItem, 0, min(len(session.Timeline), 32))
	if now.IsZero() {
		now = time.Now()
	}
	for index, item := range session.Timeline {
		if item.Kind != desktopstate.TimelineTool {
			continue
		}
		id := item.ID
		if id == "" {
			id = fmt.Sprintf("tool:%d", index)
		}
		tools = append(tools, s.rightBarToolItem(storageKey, id, item, now))
	}
	summary := inspectorSummarySnapshot(session, snapshot)
	skillsActive := 0
	for _, skill := range session.Skills {
		if skill.Active {
			skillsActive++
		}
	}
	inspector := rightbarcomponent.InspectorSummary{
		Connected:       summary.Connected,
		AgentName:       summary.AgentName,
		Goal:            summary.Goal,
		Model:           summary.Model,
		Reasoning:       summary.Reasoning,
		PermissionMode:  summary.PermissionMode,
		TodoCompleted:   summary.TodoCompleted,
		TodoTotal:       summary.TodoTotal,
		MemoryWorkspace: len(session.Context.Memory.Workspace),
		MemoryGlobal:    len(session.Context.Memory.Global),
		SkillsActive:    skillsActive,
		SkillsTotal:     len(session.Skills),
	}
	return rightbarcomponent.Snapshot{
		SessionKey:       storageKey,
		Ready:            true,
		Tools:            tools,
		Terminals:        snapshot.Terminals,
		TerminalError:    snapshot.TerminalError,
		ActiveTerminalID: snapshot.TerminalActiveID,
		Inspector:        inspector,
	}
}

// rightBarToolItem projects one timeline tool. Items with a reducer-assigned
// Rev reuse their immutable projection across frames; only the live duration
// is recomputed. Unversioned items always project fresh.
func (s *Shell) rightBarToolItem(storageKey, id string, item desktopstate.TimelineItem, now time.Time) rightbarcomponent.ToolItem {
	key := rightBarToolCacheKey{sessionKey: storageKey, itemID: id}
	projection, ok := s.rightBarToolCache.Get(key)
	if item.Rev == 0 || !ok ||
		projection.rev != item.Rev ||
		projection.rawStatus != item.Status ||
		projection.streaming != item.Streaming ||
		projection.historical != item.Historical ||
		projection.title != item.Title {
		projection = s.buildRightBarToolProjection(id, item)
		if item.Rev != 0 {
			s.rightBarToolCache.Put(key, projection)
		}
	}
	output := item.Text
	if projection.derivedOutput {
		output = projection.output
	}
	return rightbarcomponent.ToolItem{
		ID:          id,
		Name:        projection.name,
		Target:      projection.target,
		Icon:        projection.icon,
		Status:      projection.normalizedStatus,
		StatusLabel: projection.statusLabel,
		Duration:    toolDurationLabel(item, projection.normalizedStatus, now),
		Output:      output,
		IsDiff:      projection.isDiff,
		Additions:   projection.additions,
		Deletions:   projection.deletions,
		Omitted:     projection.omitted,
	}
}

func (s *Shell) buildRightBarToolProjection(id string, item desktopstate.TimelineItem) rightBarToolProjection {
	status := normalizeRightBarToolStatus(item.Status)
	diff := s.toolDiffInfoRev(id, item.Text, item.Rev)
	toolName, titleTarget := rightBarToolIdentity(item.Title)
	target := titleTarget
	if target == "" {
		target = firstMeaningfulLine(item.Text)
	}
	output := ""
	derivedOutput := false
	if item.Historical {
		output = strings.Clone(historicalToolPreview(item.Text))
		derivedOutput = true
	}
	isDiff := diff.isDiff && !item.Streaming
	adds, dels, omitted := 0, 0, 0
	if isDiff {
		adds, dels, omitted = diff.additions, diff.deletions, diff.omitted
		// Join once per cached projection instead of every frame.
		output = strings.Join(diff.preview, "\n")
		derivedOutput = true
		if diff.filename != "" {
			target = diff.filename
		}
	}
	// Cached projections outlive the frame that built them. Clone string
	// fields that may be substrings of large tool output so a cache hit does
	// not pin the full text after the tool leaves the timeline.
	return rightBarToolProjection{
		rev:              item.Rev,
		rawStatus:        item.Status,
		streaming:        item.Streaming,
		historical:       item.Historical,
		title:            strings.Clone(item.Title),
		name:             strings.Clone(boundedToolTitle(toolName)),
		target:           strings.Clone(target),
		icon:             toolCategoryIcon(item.Title),
		normalizedStatus: status,
		statusLabel:      humanToolStatus(item.Status),
		output:           output,
		derivedOutput:    derivedOutput,
		isDiff:           isDiff,
		additions:        adds,
		deletions:        dels,
		omitted:          omitted,
	}
}

func normalizeRightBarToolStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "running", "in_progress", "queued", "pending":
		return "running"
	case "failed", "error":
		return "failed"
	case "completed", "success", "ok":
		return "completed"
	case "canceled", "cancelled":
		return "canceled"
	default:
		return "unknown"
	}
}

// rightBarToolIdentity splits "edit: path" style titles into the tool type
// and its target so the Overview row can show the type on the first line and
// the target beneath it.
func rightBarToolIdentity(title string) (name, target string) {
	title = strings.TrimSpace(title)
	if head, rest, ok := strings.Cut(title, ":"); ok {
		name = strings.TrimSpace(head)
		target = strings.TrimSpace(rest)
	} else {
		name = title
	}
	switch strings.ToLower(name) {
	case "bash", "shell", "terminal":
		name = "bash"
	case "edit", "patch":
		name = "edit"
	case "write":
		name = "write"
	case "read":
		name = "read"
	case "grep", "find", "ls", "search":
		name = strings.ToLower(name)
	case "web":
		name = "web"
	}
	return name, target
}

func boundedToolTitle(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return "Tool call"
	}
	return title
}

func firstMeaningfulLine(text string) string {
	for len(text) > 0 {
		line := text
		if idx := strings.IndexByte(text, '\n'); idx >= 0 {
			line = text[:idx]
			text = text[idx+1:]
		} else {
			text = ""
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		return compactInspectorText(line, 80)
	}
	return ""
}

func toolDurationLabel(item desktopstate.TimelineItem, normalizedStatus string, now time.Time) string {
	if item.StartedAt.IsZero() {
		return ""
	}
	end := item.FinishedAt
	if end.IsZero() {
		if normalizedStatus != "running" {
			return ""
		}
		end = now
	}
	if end.Before(item.StartedAt) {
		return ""
	}
	duration := end.Sub(item.StartedAt)
	if duration < time.Second {
		return fmt.Sprintf("%dms", duration.Milliseconds())
	}
	if duration < time.Minute {
		return fmt.Sprintf("%.1fs", duration.Seconds())
	}
	return fmt.Sprintf("%dm%02ds", int(duration.Minutes()), int(duration.Seconds())%60)
}
