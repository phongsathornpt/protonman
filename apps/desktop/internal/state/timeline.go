package desktop

import (
	"slices"
	"strings"
)

// SessionUpdate is the presentation-neutral projection of an ACP session/update.
// Adapters decode ACP wire payloads into this type before reducing desktop state.
type SessionUpdate struct {
	AgentID   string
	SessionID string
	Kind      string
	// MessageID identifies the source message for message chunks when the
	// sender provides one (history replay). Consecutive same-kind messages
	// with distinct IDs must not merge into one timeline item.
	MessageID  string
	ToolCallID string
	ToolKind   string
	Locations  []string
	RawInput   string
	RawOutput  string
	Title      string
	Status     string
	Text       string
}

// TimelineEvent converts a normalized ACP session update into a reducer event.
// The bool is false for updates that do not affect the visible timeline.
func TimelineEvent(update SessionUpdate) (Event, bool) {
	if strings.TrimSpace(update.SessionID) == "" {
		return Event{}, false
	}

	switch update.Kind {
	case "user_message_chunk":
		if update.Text == "" {
			return Event{}, false
		}
		return Event{
			Kind:      EventTimelineAppended,
			AgentID:   update.AgentID,
			SessionID: update.SessionID,
			Item: TimelineItem{
				Kind: TimelineUser,
				Text: update.Text,
			},
		}, true

	case "agent_message_chunk":
		if update.Text == "" {
			return Event{}, false
		}
		return Event{
			Kind:      EventTimelineAppended,
			AgentID:   update.AgentID,
			SessionID: update.SessionID,
			Item: TimelineItem{
				Kind: TimelineAssistant,
				Text: update.Text,
			},
		}, true

	case "tool_call", "tool_call_update":
		if update.ToolCallID == "" {
			return Event{}, false
		}
		return Event{
			Kind:      EventTimelineUpserted,
			AgentID:   update.AgentID,
			SessionID: update.SessionID,
			Item: TimelineItem{
				Kind:      TimelineTool,
				ID:        update.ToolCallID,
				Title:     update.Title,
				Text:      update.Text,
				Status:    update.Status,
				ToolKind:  update.ToolKind,
				Locations: slices.Clone(update.Locations),
				RawInput:  update.RawInput,
				RawOutput: update.RawOutput,
			},
		}, true
	}

	return Event{}, false
}

// MergeTimelineItem preserves useful fields when a terminal update omits data
// already supplied by the initial tool_call notification.
func MergeTimelineItem(previous, next TimelineItem) TimelineItem {
	if next.ID == "" {
		next.ID = previous.ID
	}
	if next.Kind == "" {
		next.Kind = previous.Kind
	}
	if previous.Streaming {
		next.Streaming = true
	}
	if previous.Historical {
		next.Historical = true
	}
	if next.StartedAt.IsZero() {
		next.StartedAt = previous.StartedAt
	}
	if next.FinishedAt.IsZero() {
		next.FinishedAt = previous.FinishedAt
	}
	if next.Title == "" {
		next.Title = previous.Title
	}
	if next.Status == "" {
		next.Status = previous.Status
	}
	if next.ToolKind == "" {
		next.ToolKind = previous.ToolKind
	}
	if len(next.Locations) == 0 {
		next.Locations = slices.Clone(previous.Locations)
	}
	if next.RawInput == "" {
		next.RawInput = previous.RawInput
	}
	if next.RawOutput == "" {
		next.RawOutput = previous.RawOutput
	}
	if next.Kind == TimelineUser || next.Kind == TimelineAssistant {
		if next.Text == "" {
			next.Text = previous.Text
		} else {
			next.Text = previous.Text + next.Text
		}
	} else if next.Text == "" {
		next.Text = previous.Text
	}
	return next
}
