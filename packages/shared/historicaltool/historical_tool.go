package historicaltool

import "strings"

const historicalToolPrefix = "Historical tool "

// HistoricalToolResult is the parsed form of a redacted historical tool
// result persisted as plain assistant text before structured tool timeline
// events existed.
type HistoricalToolResult struct {
	Name   string
	Text   string
	Status string
}

// ParseHistoricalToolResult recognizes the plain-text representation of
// redacted historical tool results. Callers can project the parsed result into
// compact disclosure or tool-card UI instead of rendering raw prose.
func ParseHistoricalToolResult(message string) (HistoricalToolResult, bool) {
	if !strings.HasPrefix(message, historicalToolPrefix) {
		return HistoricalToolResult{}, false
	}
	rest := message[len(historicalToolPrefix):]
	space := strings.IndexByte(rest, ' ')
	if space <= 0 {
		return HistoricalToolResult{}, false
	}
	name := strings.TrimSpace(rest[:space])
	if name == "" {
		return HistoricalToolResult{}, false
	}
	rest = strings.TrimLeft(rest[space+1:], " ")

	switch {
	case strings.HasPrefix(rest, "result"):
		header, body, _ := strings.Cut(rest, "\n")
		header = strings.TrimSuffix(header, "\r")
		if !strings.HasPrefix(header, "result:") && !strings.HasPrefix(header, "result (truncated") {
			return HistoricalToolResult{}, false
		}
		if !strings.HasSuffix(header, ":") {
			return HistoricalToolResult{}, false
		}
		return HistoricalToolResult{Name: name, Text: body, Status: "completed"}, true
	case strings.HasPrefix(rest, "failed "):
		return HistoricalToolResult{
			Name:   name,
			Text:   strings.TrimSpace(strings.TrimPrefix(rest, "failed ")),
			Status: "failed",
		}, true
	case strings.HasPrefix(rest, "completed with no text output"):
		return HistoricalToolResult{Name: name, Status: "completed"}, true
	default:
		return HistoricalToolResult{}, false
	}
}
