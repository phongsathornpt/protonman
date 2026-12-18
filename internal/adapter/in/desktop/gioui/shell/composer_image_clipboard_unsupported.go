//go:build (desktop || desktop_gio) && !darwin && !linux && !windows

package shell

func defaultReadClipboardImagePath() (string, bool, error) {
	return "", false, nil
}
