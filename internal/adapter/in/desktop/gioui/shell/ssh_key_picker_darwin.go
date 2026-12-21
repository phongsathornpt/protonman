//go:build desktop || desktop_gio

package shell

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

func defaultBrowsePrivateKey() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	script := `POSIX path of (choose file with prompt "Choose a private key" default location (POSIX file ((POSIX path of (path to home folder)) & ".ssh")))`
	output, err := exec.CommandContext(ctx, "osascript", "-e", script).Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			stderr := strings.ToLower(string(exitErr.Stderr))
			if strings.Contains(stderr, "user canceled") || strings.Contains(stderr, "(-128)") {
				return "", nil
			}
		}
		return "", fmt.Errorf("choose private key: %w", err)
	}
	return strings.TrimSpace(string(output)), nil
}
