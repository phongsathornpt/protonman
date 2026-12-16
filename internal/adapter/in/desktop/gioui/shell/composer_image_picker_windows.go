//go:build (desktop || desktop_gio) && windows

package shell

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const imagePickerTimeout = 5 * time.Minute

func defaultPickImageFiles() ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), imagePickerTimeout)
	defer cancel()
	script := `Add-Type -AssemblyName System.Windows.Forms; $d = New-Object System.Windows.Forms.OpenFileDialog; $d.Multiselect = $true; $d.Filter = "Images|*.png;*.jpg;*.jpeg;*.gif;*.webp"; if ($d.ShowDialog() -eq 'OK') { $d.FileNames }`
	output, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-STA", "-Command", script).Output()
	if err != nil {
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
