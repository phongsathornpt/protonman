//go:build desktop || desktop_gio

package shell

import (
	"strings"
	"time"
)

const imagePickerTimeout = 5 * time.Minute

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
