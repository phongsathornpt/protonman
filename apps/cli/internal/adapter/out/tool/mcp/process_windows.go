//go:build windows

package mcp

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
)

func configureStdioProcess(_ *exec.Cmd) {}

func terminateStdioProcess(cmd *exec.Cmd) error {
	return killStdioProcess(cmd)
}

func killStdioProcess(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	pid := strconv.Itoa(cmd.Process.Pid)
	taskkillErr := exec.Command("taskkill", "/T", "/F", "/PID", pid).Run()
	if taskkillErr == nil {
		return nil
	}
	killErr := cmd.Process.Kill()
	if killErr == nil || errors.Is(killErr, os.ErrProcessDone) {
		return nil
	}
	return errors.Join(taskkillErr, killErr)
}
