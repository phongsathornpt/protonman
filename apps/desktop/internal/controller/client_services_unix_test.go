//go:build desktop_wails && !windows

package controller

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestDesktopClientTerminalProcessGroupKill(t *testing.T) {
	ctrl := newTestController()
	defer ctrl.Close()
	dir := t.TempDir()
	ctrl.state.Sessions[0].Workspace = dir

	pidFile := filepath.Join(dir, "child.pid")
	pgCreated, err := ctrl.handleTerminalCreateRequest(ctrl.client, context.Background(), requestWithParams(t, methodTerminalCreate, map[string]any{
		"sessionId": "session-1",
		"command":   "sh",
		"args":      []string{"-c", "sleep 60 & echo $! > " + pidFile + "; wait"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	pgTermID := pgCreated.(map[string]any)["terminalId"].(string)
	var childPID int
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		raw, rerr := os.ReadFile(pidFile)
		if rerr == nil {
			if parsed, perr := strconv.Atoi(strings.TrimSpace(string(raw))); perr == nil && parsed > 0 {
				childPID = parsed
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if childPID == 0 {
		t.Fatal("child pid file was not written")
	}
	t.Cleanup(func() { _ = syscall.Kill(childPID, syscall.SIGKILL) })
	if _, err := ctrl.handleTerminalKillRequest(ctrl.client, context.Background(), requestWithParams(t, methodTerminalKill, map[string]any{
		"sessionId": "session-1", "terminalId": pgTermID,
	})); err != nil {
		t.Fatal(err)
	}
	killDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(killDeadline) {
		if err := syscall.Kill(childPID, 0); err != nil {
			_, _ = ctrl.handleTerminalReleaseRequest(ctrl.client, context.Background(), requestWithParams(t, methodTerminalRelease, map[string]any{
				"sessionId": "session-1", "terminalId": pgTermID,
			}))
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("child process %d survived terminal/kill", childPID)
}
