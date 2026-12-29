package session

import (
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
)

// Entry pairs a session summary with whether it is the active session.
type Entry struct {
	Summary   app.SessionSummary
	IsCurrent bool
}

// PrepareEntries sorts summaries newest-first and locates currentID.
func PrepareEntries(summaries []app.SessionSummary, currentID string) ([]Entry, int) {
	SortSummaries(summaries)
	entries := make([]Entry, 0, len(summaries))
	initial := 0
	for _, s := range summaries {
		isCurrent := currentID != "" && s.ID == currentID
		if isCurrent {
			initial = len(entries)
		}
		entries = append(entries, Entry{Summary: s, IsCurrent: isCurrent})
	}
	return entries, initial
}

// RowWidths computes truncated primary/meta text and gap width for a session row.
func RowWidths(
	primary, meta string,
	contentWidth, prefixWidth, currentTagWidth int,
	measure func(string) int,
	truncate func(string, int) string,
) (primaryOut, metaOut string, gap int) {
	metaOut = truncate(meta, max(10, contentWidth/2))
	metaWidth := measure(metaOut)
	titleBudget := contentWidth - prefixWidth - currentTagWidth - metaWidth - 1
	if titleBudget < 8 {
		titleBudget = max(4, contentWidth-currentTagWidth-prefixWidth)
		metaOut, metaWidth = "", 0
	}
	primaryOut = truncate(primary, titleBudget)
	gap = max(1, contentWidth-prefixWidth-measure(primaryOut)-currentTagWidth-metaWidth)
	return primaryOut, metaOut, gap
}
