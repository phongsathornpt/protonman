package agent

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	agentuistate "github.com/phongsathornpt/protonman/internal/adapter/in/tui/state/agentui"
	panecommon "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/pane/common"
	tuistyle "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/textview"
	"github.com/phongsathornpt/protonman/internal/core/agentprofile"
	"github.com/phongsathornpt/protonman/internal/feature/agent"
)

type AgentsSnapshot struct {
	Width            int
	Height           int
	Retained         []agent.AgentStatus
	SubagentsEnabled bool
	Activity         map[string]string
	Selected         int
	ExpandedID       string
	ScrollOffset     int
	StatusNote       string
	Now              time.Time
}

// OrderedAgents partitions subagents into live and retained groups in deterministic display order.
func OrderedAgents(retained []agent.AgentStatus) (live, done []agent.AgentStatus) {
	sorted := append([]agent.AgentStatus(nil), retained...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return AgentDisplayPriority(sorted[i].State) < AgentDisplayPriority(sorted[j].State)
	})
	for _, st := range sorted {
		if st.State.Terminal() {
			done = append(done, st)
		} else {
			live = append(live, st)
		}
	}
	return live, done
}

func agentProfileCatalogRows(width int) []string {
	entries := []struct {
		badge, name, role, state string
		style                    lipgloss.Style
	}{
		{"UNI", "universal", "primary software engineer and orchestrator", "root · medium", tuistyle.BrandStyle},
		{"STR", "strength", "substantial implementation, fixes, and refactors", "routed · medium", tuistyle.WarningStyle},
		{"AGI", "agility", "fast bounded read-only exploration and tracing", "read-only · medium", tuistyle.InfoStyle},
		{"INT", "intelligence", "deep reasoning, architecture, high-risk work", "routed · high", tuistyle.FocusStyle},
	}
	rows := make([]string, 0, len(entries)+1)
	rows = append(rows, tuistyle.PaneTitleStyle.Render("Agent profiles"))
	for i, e := range entries {
		marker := "  "
		if i == 0 {
			marker = tuistyle.SelectionStyle.Render(tuistyle.GlyphPrompt)
		}
		nameCol := textview.PadRight(e.name, 14)
		left := marker + e.style.Bold(true).Render(textview.PadRight(e.badge, 4)) + " " + tuistyle.BodyStyle.Render(nameCol)
		role := e.role
		state := e.state
		leftW := textview.Width(left)
		stateW := textview.Width(state)
		roleBudget := width - leftW - stateW - 3
		if roleBudget >= 12 {
			roleText := textview.PadRight(textview.TruncateEllipsis(role, roleBudget), roleBudget)
			rows = append(rows, left+" "+tuistyle.MutedStyle.Render(roleText)+"  "+tuistyle.MutedStyle.Render(state))
		} else {
			rows = append(rows, textview.TruncateEllipsis(left+" "+tuistyle.MutedStyle.Render(role), width))
		}
	}
	return rows
}

func profileBadgeStyle(profile string) lipgloss.Style {
	switch profile {
	case "STR":
		return tuistyle.WarningStyle
	case "AGI":
		return tuistyle.InfoStyle
	case "INT":
		return tuistyle.FocusStyle
	default:
		return tuistyle.BrandStyle
	}
}

func joinLeftRight(left, right string, width int) string {
	if right == "" {
		return textview.TruncateEllipsis(left, width)
	}
	gap := width - textview.Width(left) - textview.Width(right)
	if gap < 2 {
		return textview.TruncateEllipsis(left, width)
	}
	return left + strings.Repeat(" ", gap) + right
}

func AgentRows(snapshot AgentsSnapshot) []string {
	contentWidth := max(1, snapshot.Width-4)
	if snapshot.Width < 40 {
		contentWidth = panecommon.PaneContentWidth(snapshot.Width)
	}
	live, done := OrderedAgents(snapshot.Retained)
	total := len(live) + len(done)

	if total == 0 {
		rows := []string{tuistyle.PaneTitleStyle.Render("Agents")}
		if panecommon.ModeForHeight(snapshot.Height) == panecommon.LayoutNormal && snapshot.Width >= 60 {
			rows = append(rows, "")
			rows = append(rows, agentProfileCatalogRows(contentWidth)...)
			rows = append(rows, "")
		}
		if !snapshot.SubagentsEnabled {
			rows = append(rows, tuistyle.WarningStyle.Render("Subagents disabled"), tuistyle.MutedStyle.Render("Universal handles work directly."))
		} else {
			rows = append(rows, tuistyle.MutedStyle.Render("No subagents in this session."))
		}
		if panecommon.ModeForHeight(snapshot.Height) != panecommon.LayoutTiny && snapshot.Width >= 40 {
			rows = append(rows, "")
			rows = append(rows, textview.WrapLines(tuistyle.MutedStyle.Render("Status: "+agentuistate.LegendCompact()), contentWidth)...)
			rows = append(rows, tuistyle.MutedStyle.Render("Disabling subagents stops new admission only; existing children remain inspectable."))
		}
		return rows
	}

	now := snapshot.Now
	if now.IsZero() {
		now = time.Now()
	}
	selected := min(max(0, snapshot.Selected), total-1)

	titleLeft := tuistyle.PaneTitleStyle.Render("Subagents")
	titleRight := fmt.Sprintf("background-first · %d live · %d retained", len(live), len(done))
	if snapshot.Width < 68 {
		titleRight = fmt.Sprintf("%d live · %d ret", len(live), len(done))
	}
	rows := []string{joinLeftRight(titleLeft, tuistyle.MutedStyle.Render(titleRight), contentWidth)}
	if !snapshot.SubagentsEnabled {
		rows = append(rows, tuistyle.WarningStyle.Render("New delegation disabled · existing agents remain manageable"))
	}
	if note := strings.TrimSpace(snapshot.StatusNote); note != "" {
		rows = append(rows, tuistyle.MutedStyle.Render(textview.TruncateEllipsis(note, contentWidth)))
	}

	renderEntry := func(st agent.AgentStatus, idx int, isLive bool) []string {
		isSelected := idx == selected
		marker := "  "
		nameStyle := tuistyle.BodyStyle
		if isSelected {
			marker = tuistyle.SelectionStyle.Render("> ")
			nameStyle = tuistyle.SelectionStyle
		}
		profile := AgentDisplayProfile(st)
		badgeGlyph := "○"
		if isLive {
			badgeGlyph = "→"
		}
		badge := profileBadgeStyle(profile).Render(badgeGlyph + profile)
		idText := textview.TruncateEllipsis(st.ID, min(20, max(6, contentWidth/4)))

		activityLabel := agentuistate.ActivityForState(st.Profile, st.State).String()
		currentActivity := strings.TrimSpace(snapshot.Activity[st.ID])
		showCurrentActivity := currentActivity != "" && (!st.State.Terminal() || strings.HasPrefix(currentActivity, agentuistate.ActivityIntegrated.Label()))
		if showCurrentActivity {
			activityLabel = strings.TrimSpace(strings.SplitN(currentActivity, " · ", 2)[0])
		}
		if activityLabel == "" {
			activityLabel = string(st.State)
		}
		detail := activityLabel
		if task := strings.TrimSpace(st.Task); task != "" && snapshot.ExpandedID != st.ID && contentWidth >= 72 {
			detail = activityLabel + " · " + task
		}
		elapsed := FormatElapsed(AgentDisplayDuration(st, now))
		elapsedStyle := tuistyle.MutedStyle
		if isLive && st.State == agent.StateRunning {
			elapsedStyle = tuistyle.WarningStyle
		}
		right := elapsedStyle.Render(elapsed)

		nameWidth := min(18, max(8, contentWidth/5))
		left := marker + badge + "  " + nameStyle.Render(textview.PadRight(idText, nameWidth))
		var line string
		if contentWidth >= 52 {
			budget := max(6, contentWidth-textview.Width(left)-textview.Width(right)-3)
			summary := textview.TruncateEllipsis(detail, budget)
			line = joinLeftRight(left+"  "+agentStateStyle(st.State).Render(summary), right, contentWidth)
		} else {
			line = textview.TruncateEllipsis(marker+profile+" "+activityLabel+" "+elapsed, contentWidth)
		}
		entryRows := []string{line}

		showDetails := snapshot.ExpandedID == st.ID || (snapshot.ExpandedID == "" && isSelected) || len(st.DependsOn) > 0
		if showDetails && contentWidth >= 40 {
			if task := strings.TrimSpace(st.Task); task != "" {
				entryRows = append(entryRows, textview.TruncateEllipsis("    "+tuistyle.MutedStyle.Render("⎿  Task   ")+tuistyle.BodyStyle.Render(task), contentWidth))
			}
			scopeParts := []string{st.ID}
			if len(st.DependsOn) > 0 {
				scopeParts = append(scopeParts, "deps · "+strings.Join(st.DependsOn, ", "))
			}
			if label := AgentModelLabel(st); label != "" {
				scopeParts = append(scopeParts, label)
			}
			if currentActivity != "" && showCurrentActivity {
				scopeParts = append(scopeParts, currentActivity)
			}
			scopeLabel := "Scope  "
			if len(st.DependsOn) > 0 && snapshot.ExpandedID != st.ID && !isSelected {
				entryRows = append(entryRows, textview.TruncateEllipsis("    "+tuistyle.MutedStyle.Render("⎿  deps · "+strings.Join(st.DependsOn, ", ")), contentWidth))
			} else {
				entryRows = append(entryRows, textview.TruncateEllipsis("    "+tuistyle.MutedStyle.Render("⎿  "+scopeLabel)+tuistyle.MutedStyle.Render(strings.Join(scopeParts, " · ")), contentWidth))
			}
			if reason := strings.TrimSpace(st.Reason); reason != "" {
				entryRows = append(entryRows, textview.TruncateEllipsis("    "+tuistyle.ErrorStyle.Render("⎿  Error  "+reason), contentWidth))
			}
		} else if reason := strings.TrimSpace(st.Reason); reason != "" && contentWidth >= 40 {
			entryRows = append(entryRows, textview.TruncateEllipsis("    "+tuistyle.ErrorStyle.Render("⎿  Error  "+reason), contentWidth))
		} else if contentWidth < 40 {
			if task := strings.TrimSpace(st.Task); task != "" {
				entryRows = append(entryRows, textview.TruncateEllipsis("  "+task, contentWidth))
			}
			if len(st.DependsOn) > 0 {
				entryRows = append(entryRows, textview.TruncateEllipsis("  deps · "+strings.Join(st.DependsOn, ", "), contentWidth))
			}
			entryRows = append(entryRows, textview.TruncateEllipsis("  id: "+st.ID, contentWidth))
		}
		return entryRows
	}

	var body []string
	idx := 0
	if len(live) > 0 {
		body = append(body, tuistyle.PaneTitleStyle.Render("Live"))
		for _, st := range live {
			body = append(body, renderEntry(st, idx, true)...)
			idx++
		}
	}
	if len(done) > 0 {
		if len(body) > 0 {
			body = append(body, "")
		}
		body = append(body, tuistyle.PaneTitleStyle.Render("Retained"))
		for _, st := range done {
			body = append(body, renderEntry(st, idx, false)...)
			idx++
		}
	}

	// Clamp body height so title, legend, and footer never get pushed off-screen.
	maxBodyRows := max(3, snapshot.Height-17)
	maxOffset := max(0, len(body)-maxBodyRows)
	offset := min(max(0, snapshot.ScrollOffset), maxOffset)
	visible := body
	if len(body) > maxBodyRows {
		end := min(len(body), offset+maxBodyRows)
		visible = body[offset:end]
	}
	rows = append(rows, "")
	rows = append(rows, visible...)

	if panecommon.ModeForHeight(snapshot.Height) != panecommon.LayoutTiny && snapshot.Width >= 40 {
		rows = append(rows, "")
		rows = append(rows, textview.WrapLines(tuistyle.MutedStyle.Render("Status: "+agentuistate.LegendCompact()), contentWidth)...)
		rows = append(rows, tuistyle.MutedStyle.Render(textview.TruncateEllipsis("Results return automatically as runtime context · disabling stops new admission only.", contentWidth)))
	}
	return rows
}

func agentStateStyle(state agent.State) lipgloss.Style {
	switch state {
	case agent.StateCompleted:
		return tuistyle.SuccessStyle
	case agent.StateFailed:
		return tuistyle.ErrorStyle
	case agent.StateCanceling, agent.StateInterrupted:
		return tuistyle.WarningStyle
	case agent.StateQueued, agent.StateCanceled, agent.StateResumed:
		return tuistyle.MutedStyle
	case agent.StateRunning, agent.StateResuming:
		return tuistyle.ActivityStyle
	default:
		return tuistyle.MutedStyle
	}
}

func AgentDisplayProfile(st agent.AgentStatus) string {
	profile := st.Profile
	if !profile.Valid() {
		prefix := st.ID
		if idx := strings.IndexByte(prefix, '-'); idx >= 0 {
			prefix = prefix[:idx]
		}
		if parsed, err := agentprofile.ParseProfile(prefix); err == nil {
			profile = parsed
		}
	}
	if !profile.Valid() {
		return "AGENT"
	}
	return profile.ShortLabel()
}

func AgentDisplayPriority(state agent.State) int {
	switch state {
	case agent.StateCanceling:
		return 0
	case agent.StateRunning:
		return 1
	case agent.StateQueued:
		return 2
	case agent.StateFailed, agent.StateCanceled:
		return 3
	case agent.StateCompleted:
		return 4
	default:
		return 5
	}
}

func AgentDisplayDuration(st agent.AgentStatus, now time.Time) time.Duration {
	start := st.StartTime
	if !st.StartedAt.IsZero() {
		start = st.StartedAt
	}
	if st.State.Terminal() && !st.FinishedAt.IsZero() {
		if st.StartedAt.IsZero() {
			return 0
		}
		return st.FinishedAt.Sub(st.StartedAt)
	}
	if start.IsZero() || now.Before(start) {
		return 0
	}
	return now.Sub(start)
}

func FormatElapsed(duration time.Duration) string {
	if duration < time.Second {
		return "0s"
	}
	return duration.Truncate(time.Second).String()
}

func AgentModelLabel(st agent.AgentStatus) string {
	provider := strings.TrimSpace(st.Provider)
	modelID := strings.TrimSpace(st.Model)
	if modelID == "" {
		return ""
	}
	if provider == "" {
		return modelID
	}
	return provider + " · " + modelID
}
