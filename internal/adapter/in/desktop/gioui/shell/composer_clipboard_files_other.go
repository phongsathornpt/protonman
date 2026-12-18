//go:build (desktop || desktop_gio) && !darwin && !linux && !windows

package shell

func readClipboardFilePaths() ([]string, error) {
	return nil, nil
}
