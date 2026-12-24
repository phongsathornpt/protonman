//go:build darwin || linux

package terminal

import (
	"bytes"
	"math"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
)

func TestPTYFactoryRunsInteractiveShell(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("/bin/sh unavailable")
	}
	t.Setenv("SHELL", "/bin/sh")
	factory := NewPTYFactory()
	proc, err := factory.StartTerminal(terminalservice.TerminalStartOptions{Cwd: t.TempDir(), Cols: 80, Rows: 24})
	if err != nil {
		t.Fatalf("StartTerminal: %v", err)
	}
	defer proc.Close()

	var outMu sync.Mutex
	var output bytes.Buffer
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 4096)
		for {
			n, err := proc.Read(buf)
			if n > 0 {
				outMu.Lock()
				output.Write(buf[:n])
				outMu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()

	if _, err := proc.Write([]byte("echo pty-ok; exit\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := proc.Resize(100, 30); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	if err := proc.Resize(-5, math.MaxInt); err != nil {
		t.Fatalf("Resize clamp: %v", err)
	}
	waitDone := make(chan int, 1)
	go func() {
		code, _ := proc.Wait()
		waitDone <- code
	}()
	select {
	case code := <-waitDone:
		if code != 0 {
			t.Fatalf("shell exit code = %d, want 0", code)
		}
	case <-time.After(4 * time.Second):
		_ = proc.Kill()
		outMu.Lock()
		got := output.String()
		outMu.Unlock()
		t.Fatalf("shell did not exit before timeout; output=%q", got)
	}
	select {
	case <-readDone:
	case <-time.After(2 * time.Second):
		t.Fatal("read loop did not exit after shell closed")
	}
	outMu.Lock()
	got := output.String()
	outMu.Unlock()
	if !strings.Contains(got, "pty-ok") {
		t.Fatalf("PTY output = %q, want echoed command/output", got)
	}
}

func terminalScreenContains(snapshot terminalservice.TerminalSnapshot, needle string) bool {
	contains := func(rows [][]terminalservice.TerminalCell) bool {
		for _, row := range rows {
			var b strings.Builder
			for _, cell := range row {
				if cell.Wide == 2 {
					continue
				}
				if cell.Text == "" {
					b.WriteByte(' ')
				} else {
					b.WriteString(cell.Text)
				}
			}
			if strings.Contains(b.String(), needle) {
				return true
			}
		}
		return false
	}
	return contains(snapshot.Screen.Scrollback) || contains(snapshot.Screen.Viewport)
}

func TestPTYProcessKillAfterExitIsNoop(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("/bin/sh unavailable")
	}
	t.Setenv("SHELL", "/bin/sh")
	proc, err := NewPTYFactory().StartTerminal(terminalservice.TerminalStartOptions{Cwd: t.TempDir(), Cols: 80, Rows: 24})
	if err != nil {
		t.Fatalf("StartTerminal: %v", err)
	}
	ptyProc, ok := proc.(*ptyProcess)
	if !ok {
		t.Fatalf("process type = %T, want *ptyProcess", proc)
	}
	defer ptyProc.Close()
	go func() {
		buf := make([]byte, 4096)
		for {
			if _, err := ptyProc.Read(buf); err != nil {
				return
			}
		}
	}()
	if _, err := ptyProc.Write([]byte("exit\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if _, err := ptyProc.Wait(); err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if err := ptyProc.Kill(); err != nil {
		t.Fatalf("Kill after exit: %v", err)
	}
	ptyProc.mu.Lock()
	killed, timer := ptyProc.killed, ptyProc.killTimer
	ptyProc.mu.Unlock()
	if killed || timer != nil {
		t.Fatalf("Kill after exit mutated state: killed=%v timer=%v", killed, timer != nil)
	}
}

func TestPTYTerminalServiceStreamsScreenOutput(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("/bin/sh unavailable")
	}
	t.Setenv("SHELL", "/bin/sh")
	service := terminalservice.NewTerminals(NewPTYFactory(), terminalservice.TerminalPolicy{MaxInstances: 8, DefaultCols: 80, DefaultRows: 24, MinCols: 20, MinRows: 4, MaxCols: 400, MaxRows: 160, ScrollbackLines: 200, ReadBufferBytes: 32 * 1024})
	t.Cleanup(service.CloseAll)
	snap, err := service.Start("session-live", t.TempDir(), "", 80, 24)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := service.Write(snap.ID, []byte("echo pty-screen-ok\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	deadline := time.Now().Add(4 * time.Second)
	for {
		list := service.Snapshot("session-live")
		if len(list) == 1 && terminalScreenContains(list[0], "pty-screen-ok") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("PTY output did not reach the terminal screen before timeout")
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = service.Kill(snap.ID)
	if err := service.Close(snap.ID); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
