package paneutil

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

// PageStep returns a reasonable page scroll increment for the given viewport height.
func PageStep(height int) int {
	return max(1, height/3)
}

// ApplyScrollKey updates offset for pgup/pgdown keys when handled.
func ApplyScrollKey(offset, height int, msg tea.KeyPressMsg) (int, bool) {
	switch msg.String() {
	case "pgup":
		return max(0, offset-PageStep(height)), true
	case "pgdown":
		return offset + PageStep(height), true
	default:
		return offset, false
	}
}

// SanitizeSingleLinePaste flattens pasted text onto a single line without control characters.
func SanitizeSingleLinePaste(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		switch {
		case r == '\r' || r == '\n' || r == '\t':
			b.WriteByte(' ')
		case r < 0x20 || r == 0x7f:
			continue
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

// AppendSingleLinePaste appends sanitized pasted text to dst and reports whether any text was appended.
func AppendSingleLinePaste(dst *string, msg tea.PasteMsg) bool {
	clean := SanitizeSingleLinePaste(msg.Content)
	if clean == "" {
		return false
	}
	*dst += clean
	return true
}

// AppendFilterPaste appends sanitized pasted text to an active list filter and keeps it in Filtering state.
func AppendFilterPaste(picker *list.Model, msg tea.PasteMsg) bool {
	clean := SanitizeSingleLinePaste(msg.Content)
	if clean == "" {
		return false
	}
	picker.SetFilterText(picker.FilterValue() + clean)
	picker.SetFilterState(list.Filtering)
	return true
}

// IsCloseKey reports whether msg matches the shared close bindings or q.
func IsCloseKey(msg tea.KeyPressMsg) bool {
	return key.Matches(msg, Keys.Close) || msg.String() == "q"
}
