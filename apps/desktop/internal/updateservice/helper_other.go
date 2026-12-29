//go:build !unix

package updateservice

import "os/exec"

func detachCommand(_ *exec.Cmd) {}

func isProcessAlive(_ int) bool { return false }
