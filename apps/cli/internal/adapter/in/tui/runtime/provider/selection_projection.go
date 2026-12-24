package provider

import "strings"

func FilterValue(entry SelectionEntry) string {
	return strings.Join([]string{entry.Name, entry.DisplayName, entry.BaseURL, entry.Description}, " ")
}

func Title(entry SelectionEntry) string {
	status := "setup"
	switch {
	case entry.IsActive:
		status = "active"
	case entry.IsConfigured:
		status = "saved"
	case entry.Kind == SelectionCustom:
		status = "custom"
	}
	label := entry.DisplayName + " · " + status
	if entry.IsFree {
		label += " · free"
	}
	if entry.NeedsKey {
		label += " · needs key"
	}
	if entry.IsActive {
		label = "✓ " + label
	}
	return label
}
func Description(entry SelectionEntry) string {
	if strings.TrimSpace(entry.BaseURL) != "" {
		return entry.BaseURL
	}
	return entry.Description
}

func Marker(entry SelectionEntry) string {
	switch {
	case entry.IsActive:
		return "(current)"
	case entry.IsConfigured && entry.NeedsKey:
		return "needs key"
	case entry.IsConfigured:
		return "saved"
	case entry.NeedsKey:
		return "needs key"
	default:
		return ""
	}
}

// RowLabel renders the list row label (display name plus badges) shared by
// the picker delegate and the manual pane windowing path.
func RowLabel(entry SelectionEntry) string {
	label := entry.DisplayName
	switch {
	case entry.IsFree && entry.NeedsKey:
		label += "  FREE · key?"
	case entry.IsFree:
		label += "  FREE"
	case entry.NeedsKey:
		label += "  needs key"
	}
	return label
}
