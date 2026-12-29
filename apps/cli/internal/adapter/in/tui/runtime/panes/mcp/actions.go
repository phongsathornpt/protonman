package mcp

// SubmitAddDraft parses and persists an inline MCP server add draft.
func SubmitAddDraft(draft string, addServer func(name, command string, args []string) error) (status, errMsg string, ok bool) {
	name, command, args, err := ParseAddDraft(draft)
	if err != nil {
		return "", err.Error(), false
	}
	if addServer != nil {
		if err := addServer(name, command, args); err != nil {
			return "", err.Error(), false
		}
	}
	return "Saved MCP server " + name + " · restart session to connect", "", true
}

// DeleteSaved validates and deletes a saved user MCP server integration.
func DeleteSaved(name string, saved bool, deleteServer func(string) error) (status, errMsg string, ok bool) {
	if !saved {
		return "", name + " is not a saved user integration", false
	}
	if deleteServer != nil {
		if err := deleteServer(name); err != nil {
			return "", err.Error(), false
		}
	}
	return "Removed MCP server " + name, "", true
}
