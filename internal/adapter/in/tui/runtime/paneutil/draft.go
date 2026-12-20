package paneutil

import tea "charm.land/bubbletea/v2"

// DraftAction describes the outcome of feeding one key press to an inline text draft.
type DraftAction uint8

const (
	DraftContinue DraftAction = iota
	DraftCancel
	DraftSubmit
)

// ApplyDraftKey applies a single key event to an inline single-line text draft.
func ApplyDraftKey(draft string, message tea.KeyPressMsg) (string, DraftAction) {
	switch message.Code {
	case tea.KeyEscape:
		return "", DraftCancel
	case tea.KeyEnter:
		return draft, DraftSubmit
	case tea.KeyBackspace:
		if r := []rune(draft); len(r) > 0 {
			return string(r[:len(r)-1]), DraftContinue
		}
		return draft, DraftContinue
	default:
		if message.Text != "" {
			return draft + message.Text, DraftContinue
		}
		if message.Code == tea.KeySpace {
			return draft + " ", DraftContinue
		}
		return draft, DraftContinue
	}
}
