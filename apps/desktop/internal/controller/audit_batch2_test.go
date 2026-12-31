//go:build desktop_mygo

package controller

import (
	"testing"
	"time"
)

func TestNewSessionDisconnectedReportsUnavailableStatus(t *testing.T) {
	ctrl := newTestController()
	ctrl.connection = ConnectionReconnecting
	ctrl.client = nil

	ctrl.NewSession()
	snap := ctrl.Snapshot()
	if snap.CreatingSession {
		t.Fatal("disconnected NewSession must not stay CreatingSession")
	}
	if snap.Status == "" {
		t.Fatal("expected unavailable status message when disconnected")
	}
}

func TestNewSessionInWorktreeSetsCreatingFlagImmediatelyAndHandlesFailureAsync(t *testing.T) {
	// Pass a non-git temp dir so worktree.Create fails cleanly off the caller goroutine.
	ctrl := newTestController()
	ctrl.state.Sessions[0].Workspace = t.TempDir()
	ctrl.state.ActiveProjectID = ""
	ctrl.client = &recordingTransport{}
	ctrl.connection = ConnectionConnected

	ctrl.NewSessionInWorktree(ctrl.state.ActiveProjectID, ProtonmanAgentID)
	if !ctrl.Snapshot().CreatingSession {
		t.Fatal("expected CreatingSession=true immediately after spawning async worktree creation")
	}
	deadline := time.After(3 * time.Second)
	for ctrl.Snapshot().CreatingSession {
		select {
		case <-deadline:
			t.Fatal("timed out waiting for async worktree creation failure")
		case <-time.After(10 * time.Millisecond):
		}
	}
	ctrl.Close()
}
