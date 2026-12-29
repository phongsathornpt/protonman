package static

// ShortcutSpec describes one keyboard shortcut entry.
type ShortcutSpec struct {
	Key  string
	Desc string
}

// ShortcutSpecs returns the ordered shortcut entries for compact or full height.
func ShortcutSpecs(full bool, submit, newline, model, transcript, todo, skills, perm, quit ShortcutSpec) []ShortcutSpec {
	if !full {
		return []ShortcutSpec{submit, newline, model, transcript, todo, skills, perm, quit}
	}
	return []ShortcutSpec{
		{Key: "/", Desc: "Open slash commands"},
		{Key: "?", Desc: "Keyboard shortcuts"},
		submit,
		newline,
		{Key: "!", Desc: "Workspace shell command"},
		{Key: "@", Desc: "Mention workspace files"},
		{Key: "tab", Desc: "Complete"},
		perm,
		model,
		skills,
		todo,
		transcript,
		{Key: "esc", Desc: "Go back / close"},
		quit,
		{Key: "pgup/pgdn", Desc: "Scroll"},
	}
}
