//go:build (desktop || desktop_gio) && !darwin && !linux

package shell

func defaultReadClipboardImagePath() (string, bool, error) {
	return "", false, nil
}
