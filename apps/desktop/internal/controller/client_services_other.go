//go:build desktop_wails && windows

package controller

import "os/exec"

const openFlagsNoFollowNonBlock = 0

func configureProcessGroup(_ *exec.Cmd) {}

func killProcessGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
}
