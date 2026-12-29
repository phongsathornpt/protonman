package session

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
)

// ItemPrimary returns the preferred display title for a session summary.
func ItemPrimary(summary app.SessionSummary) string {
	if title := strings.TrimSpace(summary.Title); title != "" {
		return title
	}
	if preview := strings.TrimSpace(summary.Preview); preview != "" {
		return preview
	}
	return "Untitled session"
}

// RelativeTimeLabel formats a session timestamp relative to now.
func RelativeTimeLabel(updated, now time.Time) string {
	if updated.IsZero() {
		return ""
	}
	if now.IsZero() {
		now = time.Now()
	}
	ago := now.Sub(updated)
	if ago < 0 {
		ago = 0
	}
	switch {
	case ago < time.Minute:
		return "Just now"
	case ago < time.Hour:
		return fmt.Sprintf("%dm ago", max(1, int(ago.Minutes())))
	case ago < 24*time.Hour:
		return fmt.Sprintf("%dh ago", max(1, int(ago.Hours())))
	case ago < 7*24*time.Hour:
		return fmt.Sprintf("%dd ago", max(1, int(ago.Hours()/24)))
	default:
		return updated.Local().Format("Jan 2")
	}
}

// Meta builds the secondary session line (workspace · relative time · profile).
func Meta(summary app.SessionSummary, now time.Time) string {
	workspace := strings.TrimSpace(summary.WorkspaceName)
	if workspace == "" {
		workspace = strings.TrimSpace(summary.WorkspaceKey)
	}
	if workspace == "" {
		workspace = "No workspace"
	}
	parts := []string{workspace}
	if label := RelativeTimeLabel(summary.UpdatedAt, now); label != "" {
		parts = append(parts, label)
	}
	profile := strings.TrimSpace(summary.AgentProfile)
	if profile == "" {
		profile = "universal"
	}
	parts = append(parts, profile)
	return strings.Join(parts, " · ")
}

// SortSummaries orders session summaries newest-first with deterministic ID tie-breaking.
func SortSummaries(summaries []app.SessionSummary) {
	sort.SliceStable(summaries, func(i, j int) bool {
		if summaries[i].UpdatedAt.Equal(summaries[j].UpdatedAt) {
			return summaries[i].ID > summaries[j].ID
		}
		return summaries[i].UpdatedAt.After(summaries[j].UpdatedAt)
	})
}

// StatusLine formats the footer status text for the session resume picker.
func StatusLine(selected app.SessionSummary, hasSelected bool, start, end, visible, total int, truncate func(string, int) string) string {
	if hasSelected {
		detail := strings.TrimSpace(selected.Preview)
		if detail == "" {
			detail = ItemPrimary(selected)
		}
		return truncate(selected.ID, 32) + " · " + truncate(detail, 36)
	}
	status := fmt.Sprintf("%d sessions", total)
	if visible > end-start {
		return fmt.Sprintf("%d-%d of %d · %s", start+1, end, visible, status)
	}
	return status
}
