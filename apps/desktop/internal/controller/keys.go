//go:build desktop_wails

package controller

import desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"

// SessionRefStorageKey builds the composite storage key for a session reference.
func SessionRefStorageKey(ref desktopstate.SessionRef) string {
	return desktopstate.SessionRefStorageKey(ref)
}

// SessionStorageKey resolves the canonical preference/storage key for a
// session ref, matching the key used by history staging and session deletion.
func SessionStorageKey(state desktopstate.State, ref desktopstate.SessionRef) string {
	return desktopSessionStorageKey(state, ref)
}

// MaxMessageStreamBytes bounds a single in-flight streaming buffer. Shell-side
// benchmarks size worst-case fixtures against this bound instead of repeating
// the literal.
const MaxMessageStreamBytes = maxMessageStreamBytes
