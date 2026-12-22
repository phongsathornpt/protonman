package desktop

import "strconv"

// SessionRefStorageKey builds the composite storage key for a session reference.
// The agent ID is length-prefixed so two agents can never collide on keys.
func SessionRefStorageKey(ref SessionRef) string {
	if ref.AgentID == "" {
		return ref.SessionID
	}
	key := make([]byte, 0, len(ref.AgentID)+len(ref.SessionID)+42)
	key = strconv.AppendInt(key, int64(len(ref.AgentID)), 10)
	key = append(key, ':')
	key = append(key, ref.AgentID...)
	key = strconv.AppendInt(key, int64(len(ref.SessionID)), 10)
	key = append(key, ':')
	key = append(key, ref.SessionID...)
	return string(key)
}

// ProjectByID returns the matching ProjectState from state, if present.
func ProjectByID(state State, projectID string) (ProjectState, bool) {
	for _, project := range state.Projects {
		if project.ID == projectID {
			return project, true
		}
	}
	return ProjectState{}, false
}
