//go:build (desktop || desktop_gio) && darwin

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
	script := `set chosen to choose file with prompt "Choose images to attach" with multiple selections allowed
set output to ""
repeat with f in chosen
  set output to output & POSIX path of f & linefeed
end repeat
return output`
	output, err := exec.CommandContext(ctx, "osascript", "-e", script).Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			stderr := strings.ToLower(string(exitErr.Stderr))
			if strings.Contains(stderr, "user canceled") || strings.Contains(stderr, "(-128)") {
				return nil, nil
			}
		}
		return nil, fmt.Errorf("choose image: %w", err)
	}
	return splitImagePickerPaths(string(output)), nil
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
