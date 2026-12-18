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
	Now              time.Time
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

func AgentRows(snapshot AgentsSnapshot) []string {
	contentWidth := panecommon.PaneContentWidth(snapshot.Width)
	retained := append([]agent.AgentStatus(nil), snapshot.Retained...)
	if len(retained) == 0 {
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
	sort.SliceStable(retained, func(i, j int) bool {
		return AgentDisplayPriority(retained[i].State) < AgentDisplayPriority(retained[j].State)
	})
	limit := 8
	if panecommon.ModeForHeight(snapshot.Height) == panecommon.LayoutCompact {
		limit = 4
	}
	visible := retained
	if len(visible) > limit {
		visible = visible[:limit]
	}
	rows := []string{tuistyle.PaneTitleStyle.Render(fmt.Sprintf("Agents · %d retained", len(retained)))}
	if !snapshot.SubagentsEnabled {
		rows = append(rows, tuistyle.WarningStyle.Render("New delegation disabled · existing agents remain manageable"))
	}
	if panecommon.ModeForHeight(snapshot.Height) == panecommon.LayoutNormal && snapshot.Width >= 60 && len(retained) <= 4 && snapshot.Height >= 30 {
		rows = append(rows, "")
		rows = append(rows, agentProfileCatalogRows(contentWidth)...)
		rows = append(rows, "", tuistyle.PaneTitleStyle.Render("Retained subagents"))
	}
	now := snapshot.Now
	if now.IsZero() {
		now = time.Now()
	}
	for _, st := range visible {
		activityLabel := agentuistate.ActivityForState(st.Profile, st.State).String()
		currentActivity := strings.TrimSpace(snapshot.Activity[st.ID])
		showCurrentActivity := currentActivity != "" && (!st.State.Terminal() || strings.HasPrefix(currentActivity, agentuistate.ActivityIntegrated.Label()))
		if showCurrentActivity {
			activityLabel = strings.TrimSpace(strings.SplitN(currentActivity, " · ", 2)[0])
		}
		if activityLabel == "" {
			activityLabel = string(st.State)
		}
		header := AgentDisplayProfile(st) + "  " + textview.PadRight(activityLabel, 10) + " " + FormatElapsed(AgentDisplayDuration(st, now))
		rows = append(rows, agentStateStyle(st.State).Render(textview.TruncateEllipsis(strings.TrimSpace(header), contentWidth)))
		if task := strings.TrimSpace(st.Task); task != "" {
			rows = append(rows, textview.TruncateEllipsis("  "+task, contentWidth))
		}
		if len(st.DependsOn) > 0 {
			deps := "deps · " + strings.Join(st.DependsOn, ", ")
			rows = append(rows, tuistyle.MutedStyle.Render(textview.TruncateEllipsis("  "+deps, contentWidth)))
		}
		if label := AgentModelLabel(st); label != "" {
			rows = append(rows, tuistyle.MutedStyle.Render(textview.TruncateEllipsis("  "+label, contentWidth)))
		}
		if activity := currentActivity; activity != "" && showCurrentActivity {
			rows = append(rows, tuistyle.MutedStyle.Render(textview.TruncateEllipsis("  "+activity, contentWidth)))
		} else if reason := strings.TrimSpace(st.Reason); reason != "" {
			rows = append(rows, tuistyle.ErrorStyle.Render(textview.TruncateEllipsis("  "+reason, contentWidth)))
		}
		rows = append(rows, tuistyle.MutedStyle.Render(textview.TruncateEllipsis("  id: "+st.ID, contentWidth)))
	}
	if hidden := len(retained) - len(visible); hidden > 0 {
		rows = append(rows, tuistyle.MutedStyle.Render(fmt.Sprintf("… %d more retained", hidden)))
	}
	if panecommon.ModeForHeight(snapshot.Height) != panecommon.LayoutTiny && snapshot.Width >= 40 {
		rows = append(rows, "")
		rows = append(rows, textview.WrapLines(tuistyle.MutedStyle.Render("Status: "+agentuistate.LegendCompact()), contentWidth)...)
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
