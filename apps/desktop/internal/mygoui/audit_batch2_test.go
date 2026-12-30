//go:build desktop_mygo

package mygoui

import (
	"testing"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

type asyncNewSessionController struct {
	*fakeController
}

func (a *asyncNewSessionController) NewSession() {
	a.mu.Lock()
	a.snap.CreatingSession = true
	a.snap.Status = "Creating session…"
	a.mu.Unlock()
}

func TestPendingNewSessionStaysOnSessionAndRespectsCancel(t *testing.T) {
	base := newFakeController(t.TempDir())
	base.snap.State.ActiveSessionID = ""
	base.snap.State.ActiveAgentID = ""
	base.snap.State.Sessions = nil
	ac := &asyncNewSessionController{fakeController: base}
	st := newAppStore(ac, "mocha", nil)
	st.activeView.Set("home")
	st.syncNow()

	// Click New Conversation while no session exists yet.
	st.newSession()
	if got := st.activeView.Peek(); got != "session" {
		t.Fatalf("expected activeView=session while creating, got %q", got)
	}

	// Simulate async creation completing.
	ac.mu.Lock()
	ac.snap.CreatingSession = false
	ac.snap.State.Sessions = []desktopstate.SessionState{
		{ID: "new-1", AgentID: controller.ProtonmanAgentID, Title: "New chat"},
	}
	ac.snap.State.ActiveSessionID = "new-1"
	ac.snap.State.ActiveAgentID = controller.ProtonmanAgentID
	ac.mu.Unlock()
	st.syncNow()
	if got := st.activeView.Peek(); got != "session" || st.pendingNewSession {
		t.Fatalf("expected settled on session view, view=%q pending=%v", got, st.pendingNewSession)
	}

	// Explicit goHome() while pending cancels waiting even if creation later finishes.
	ac.mu.Lock()
	ac.snap.State.ActiveSessionID = ""
	ac.snap.State.ActiveAgentID = ""
	ac.mu.Unlock()
	st.newSession()
	st.goHome()
	if got := st.activeView.Peek(); got != "home" || st.pendingNewSession {
		t.Fatalf("expected goHome to clear pending state, view=%q pending=%v", got, st.pendingNewSession)
	}

	// Failed creation falls back to home when no session is active.
	st.newSession()
	ac.mu.Lock()
	ac.snap.CreatingSession = false
	ac.snap.Status = "New session failed · timeout"
	ac.mu.Unlock()
	st.syncNow()
	if got := st.activeView.Peek(); got != "home" || st.pendingNewSession {
		t.Fatalf("expected failure to return to home, view=%q pending=%v", got, st.pendingNewSession)
	}
}

func TestMemoryInspectorMatchesBothAgentAndSessionID(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		sessions := []desktopstate.SessionState{
			{
				ID:      "shared-id",
				AgentID: "agent-a",
				Title:   "A",
			},
			{
				ID:      "shared-id",
				AgentID: "agent-b",
				Title:   "B",
				Context: desktopstate.SessionContextState{
					Memory: desktopstate.MemoryState{
						Workspace: []desktopstate.MemoryEntryState{{Key: "owner", Value: "agent-b"}},
						Global:    []desktopstate.MemoryEntryState{{Key: "scope", Value: "global-b"}},
					},
				},
			},
		}
		if reverse {
			sessions[0], sessions[1] = sessions[1], sessions[0]
		}
		fc := newFakeController(t.TempDir())
		fc.snap.State.Sessions = sessions
		fc.snap.State.ActiveSessionID = "shared-id"
		fc.snap.State.ActiveAgentID = "agent-b"
		st := newAppStore(fc, "mocha", nil)
		st.syncNow()

		ws := st.wsMemory.Peek()
		gl := st.glMemory.Peek()
		if len(ws) != 1 || ws[0].k != "owner" || ws[0].v != "agent-b" {
			t.Fatalf("reverse=%v: expected agent-b workspace memory, got %+v", reverse, ws)
		}
		if len(gl) != 1 || gl[0].k != "scope" || gl[0].v != "global-b" {
			t.Fatalf("reverse=%v: expected agent-b global memory, got %+v", reverse, gl)
		}
	}
}
