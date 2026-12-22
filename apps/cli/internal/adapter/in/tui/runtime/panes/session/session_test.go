package session

import (
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
)

func TestSessionFormattingAndSorting(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	if got := ItemPrimary(app.SessionSummary{}); got != "Untitled session" {
		t.Fatalf("ItemPrimary empty = %q", got)
	}
	if got := RelativeTimeLabel(now.Add(-30*time.Second), now); got != "Just now" {
		t.Fatalf("got %q", got)
	}
	if got := RelativeTimeLabel(now.Add(-5*time.Minute), now); got != "5m ago" {
		t.Fatalf("got %q", got)
	}
	meta := Meta(app.SessionSummary{WorkspaceName: "proton", UpdatedAt: now.Add(-2 * time.Hour), AgentProfile: "strength"}, now)
	if meta != "proton · 2h ago · strength" {
		t.Fatalf("Meta = %q", meta)
	}
	items := []app.SessionSummary{
		{ID: "a", UpdatedAt: now.Add(-time.Hour)},
		{ID: "b", UpdatedAt: now},
		{ID: "c", UpdatedAt: now},
	}
	SortSummaries(items)
	if items[0].ID != "c" || items[1].ID != "b" || items[2].ID != "a" {
		t.Fatalf("sorted order = %+v", items)
	}
}
