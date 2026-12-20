//go:build desktop || desktop_gio

package shell

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

func defaultBrowsePrivateKey() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if path, err := exec.LookPath("zenity"); err == nil {
		cmd := exec.CommandContext(ctx, path, "--file-selection", "--title=Choose a private key", "--filename="+strings.TrimSuffix(mustUserHome(), "/")+"/.ssh/")
		output, err := cmd.Output()
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 && len(strings.TrimSpace(string(output))) == 0 {
				return "", nil
			}
			if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
				return "", nil
			}
			return "", fmt.Errorf("choose private key: %w", err)
		}
		return strings.TrimSpace(string(output)), nil
	}
	if path, err := exec.LookPath("kdialog"); err == nil {
		cmd := exec.CommandContext(ctx, path, "--getopenfilename", mustUserHome()+"/.ssh")
		output, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("choose private key: %w", err)
		}
		return strings.TrimSpace(string(output)), nil
	}
	return "", errors.New("file picker unavailable: install zenity or kdialog")
}

func mustUserHome() string {
	if home, err := os.UserHomeDir(); err == nil {
		return home
	}
	return "."
}
