//go:build (desktop || desktop_gio) && linux

package shell

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const imagePickerTimeout = 5 * time.Minute

func defaultPickImageFiles() ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), imagePickerTimeout)
	defer cancel()
	if path, err := exec.LookPath("zenity"); err == nil {
		cmd := exec.CommandContext(ctx, path,
			"--file-selection", "--multiple", "--separator=\n",
			"--file-filter=Images | *.png *.jpg *.jpeg *.gif *.webp")
		output, err := cmd.Output()
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 && len(strings.TrimSpace(string(output))) == 0 {
				return nil, nil
			}
			return nil, fmt.Errorf("choose image: %w", err)
		}
		return splitImagePickerPaths(string(output)), nil
	}
	if path, err := exec.LookPath("kdialog"); err == nil {
		cmd := exec.CommandContext(ctx, path,
			"--getopenfilename", ".", "Images (*.png *.jpg *.jpeg *.gif *.webp)", "--multiple", "--separate-output")
		output, err := cmd.Output()
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 && len(strings.TrimSpace(string(output))) == 0 {
				return nil, nil
			}
			return nil, fmt.Errorf("choose image: %w", err)
		}
		return splitImagePickerPaths(string(output)), nil
	}
	return nil, fmt.Errorf("image picker unavailable: install zenity or kdialog")
}

func splitImagePickerPaths(output string) []string {
	var paths []string
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			paths = append(paths, line)
		}
	}
	return paths
}
