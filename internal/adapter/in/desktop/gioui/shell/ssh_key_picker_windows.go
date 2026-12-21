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
	script := `Add-Type -AssemblyName System.Windows.Forms; $d = New-Object System.Windows.Forms.OpenFileDialog; $d.InitialDirectory = [Environment]::GetFolderPath('UserProfile') + '\.ssh'; $d.Title = 'Choose a private key'; if ($d.ShowDialog() -eq 'OK') { $d.FileName }`
	output, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-STA", "-Command", script).Output()
	if err != nil {
		return "", fmt.Errorf("choose private key: %w", err)
	}
	return strings.TrimSpace(string(output)), nil
}
