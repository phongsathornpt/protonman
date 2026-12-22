//go:build !windows

package mcp

import (
	"errors"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

func configureStdioProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func terminateStdioProcess(cmd *exec.Cmd) error {
	return signalStdioProcessGroup(cmd, unix.SIGTERM)
}

func killStdioProcess(cmd *exec.Cmd) error {
	return signalStdioProcessGroup(cmd, unix.SIGKILL)
}

func signalStdioProcessGroup(cmd *exec.Cmd, sig syscall.Signal) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	err := unix.Kill(-cmd.Process.Pid, sig)
	if errors.Is(err, unix.ESRCH) {
		return nil
	}
	return err
}
