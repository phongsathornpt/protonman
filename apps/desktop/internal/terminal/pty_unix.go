//go:build darwin || linux

package terminal

import (
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/runtimepolicy"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
)

// PTYFactory starts local interactive shells backed by a Unix pseudo terminal.
type PTYFactory struct{}

// NewPTYFactory returns the platform PTY process factory.
func NewPTYFactory() *PTYFactory { return &PTYFactory{} }

// StartTerminal launches an interactive shell in options.Cwd. The process is
// started in its own session with the PTY as its controlling terminal so the
// shell and its job-control process groups can be terminated together.
func (f *PTYFactory) StartTerminal(options terminalservice.TerminalStartOptions) (terminalservice.TerminalProcess, error) {
	shell, err := defaultShell()
	if err != nil {
		return nil, err
	}
	if options.Cwd == "" {
		return nil, errors.New("terminal cwd is empty")
	}
	info, err := os.Stat(options.Cwd)
	if err != nil {
		return nil, fmt.Errorf("terminal cwd: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("terminal cwd %q is not a directory", options.Cwd)
	}
	cmd := exec.Command(shell)
	cmd.Dir = options.Cwd
	cmd.Env = terminalEnvironment(os.Environ())
	cols := clamp(options.Cols, runtimepolicy.TerminalMinCols, runtimepolicy.TerminalMaxCols, runtimepolicy.TerminalDefaultCols)
	rows := clamp(options.Rows, runtimepolicy.TerminalMinRows, runtimepolicy.TerminalMaxRows, runtimepolicy.TerminalDefaultRows)
	file, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		return nil, fmt.Errorf("start PTY shell: %w", err)
	}
	return &ptyProcess{cmd: cmd, file: file, command: filepath.Base(shell)}, nil
}

func defaultShell() (string, error) {
	candidates := []string{os.Getenv("SHELL")}
	if runtime.GOOS == "darwin" {
		candidates = append(candidates, "/bin/zsh", "/bin/bash", "/bin/sh")
	} else {
		candidates = append(candidates, "/bin/bash", "/bin/sh", "/usr/bin/bash")
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return candidate, nil
		}
	}
	return "", errors.New("no interactive shell found")
}

func terminalEnvironment(base []string) []string {
	env := make([]string, 0, len(base)+2)
	for _, entry := range base {
		if len(entry) >= 5 && (entry[:5] == "TERM=" || entry[:5] == "COLOR") {
			continue
		}
		env = append(env, entry)
	}
	env = append(env, "TERM=xterm-256color", "COLORTERM=truecolor")
	return env
}

func clamp(value, lo, hi, fallback int) int {
	if value <= 0 {
		value = fallback
	}
	if value < lo {
		return lo
	}
	if value > hi {
		return hi
	}
	return value
}

type ptyProcess struct {
	cmd     *exec.Cmd
	file    *os.File
	command string

	mu        sync.Mutex
	killed    bool
	exited    bool
	killTimer *time.Timer
	closeOnce sync.Once
}

func (p *ptyProcess) Command() string { return p.command }

func (p *ptyProcess) Read(buf []byte) (int, error) {
	return p.file.Read(buf)
}

func (p *ptyProcess) Write(data []byte) (int, error) {
	return p.file.Write(data)
}

func (p *ptyProcess) Resize(cols, rows int) error {
	cols = clamp(cols, runtimepolicy.TerminalMinCols, runtimepolicy.TerminalMaxCols, runtimepolicy.TerminalDefaultCols)
	rows = clamp(rows, runtimepolicy.TerminalMinRows, runtimepolicy.TerminalMaxRows, runtimepolicy.TerminalDefaultRows)
	if cols < 0 || cols > math.MaxUint16 || rows < 0 || rows > math.MaxUint16 {
		return fmt.Errorf("terminal size out of range: %dx%d", cols, rows)
	}
	return pty.Setsize(p.file, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
}

func (p *ptyProcess) Kill() error {
	p.mu.Lock()
	if p.killed || p.exited || p.cmd == nil || p.cmd.Process == nil {
		p.mu.Unlock()
		return nil
	}
	p.killed = true
	pid := p.cmd.Process.Pid
	p.mu.Unlock()
	if pid <= 0 {
		return nil
	}
	// The shell is a session leader; signaling the process group terminates
	// the shell and foreground jobs together.
	err := syscall.Kill(-pid, syscall.SIGTERM)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	if err != nil {
		return err
	}
	timer := time.AfterFunc(runtimepolicy.TerminalKillGrace, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.exited {
			return
		}
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	})
	p.mu.Lock()
	if p.exited {
		timer.Stop()
	} else {
		p.killTimer = timer
	}
	p.mu.Unlock()
	return nil
}

func (p *ptyProcess) Close() error {
	var err error
	p.closeOnce.Do(func() {
		err = p.file.Close()
	})
	return err
}

func (p *ptyProcess) Wait() (int, error) {
	if p.cmd == nil {
		return -1, errors.New("missing process")
	}
	err := p.cmd.Wait()
	// Mark exit before releasing the wait result so a grace timer cannot
	// escalate to SIGKILL after the process has already been reaped.
	p.mu.Lock()
	p.exited = true
	timer := p.killTimer
	p.killTimer = nil
	p.mu.Unlock()
	if timer != nil {
		timer.Stop()
	}
	if err == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if status, ok := exitErr.Sys().(syscall.WaitStatus); ok {
			if status.Signaled() {
				return 128 + int(status.Signal()), nil
			}
			return status.ExitStatus(), nil
		}
		return exitErr.ExitCode(), nil
	}
	return -1, err
}
