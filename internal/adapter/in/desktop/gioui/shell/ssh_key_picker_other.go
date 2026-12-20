//go:build (desktop || desktop_gio) && !darwin && !linux && !windows

package shell

import "errors"

func defaultBrowsePrivateKey() (string, error) {
	return "", errors.New("file picker is not supported on this platform")
}
