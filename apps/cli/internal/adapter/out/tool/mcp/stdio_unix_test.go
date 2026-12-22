//go:build !windows

package mcp

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestStdioServerCloseKillsProcessGroupAndIsBounded(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	script := "trap '' TERM; sleep 60 & echo $! > " + strconv.Quote(pidFile) + "; wait"
	server, err := NewStdioServer("pg-test", "sh", []string{"-c", script}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	server.closeGraceWait = 100 * time.Millisecond
	server.closeKillWait = 2 * time.Second
	if err := server.ensureStarted(); err != nil {
		t.Fatal(err)
	}

	var childPID int
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		data, readErr := os.ReadFile(pidFile)
		if readErr == nil {
			parsed, convErr := strconv.Atoi(strings.TrimSpace(string(data)))
			if convErr == nil && parsed > 0 {
				childPID = parsed
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if childPID == 0 {
		_ = server.Close()
		t.Fatal("timed out waiting for child PID")
	}

	start := time.Now()
	if err := server.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Close() took too long: %v", elapsed)
	}

	// Verify the grandchild in the process group was terminated too.
	dead := false
	checkDeadline := time.Now().Add(1 * time.Second)
	for time.Now().Before(checkDeadline) {
		err := syscall.Kill(childPID, 0)
		if errors.Is(err, syscall.ESRCH) {
			dead = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !dead {
		_ = syscall.Kill(childPID, syscall.SIGKILL)
		t.Fatalf("grandchild PID %d survived Close()", childPID)
	}
}
