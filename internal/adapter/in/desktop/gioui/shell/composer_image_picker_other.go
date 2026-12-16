//go:build (desktop || desktop_gio) && !darwin && !linux && !windows

package shell

import "fmt"

func defaultPickImageFiles() ([]string, error) {
	return nil, fmt.Errorf("image picker is not supported on this platform")
}
