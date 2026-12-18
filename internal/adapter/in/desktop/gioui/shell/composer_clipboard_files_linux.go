//go:build (desktop || desktop_gio) && linux

package shell

import "golang.design/x/clipboard"

// readClipboardFilePaths reads a local file list from the X11/Wayland clipboard.
// text/uri-list is the standard interchange type; GNOME's copied-files type
// uses the same URI lines with a leading copy/cut marker and is used as a
// fallback when the standard type is absent.
func readClipboardFilePaths() ([]string, error) {
	if err := clipboard.Init(); err != nil {
		return nil, err
	}
	for _, mime := range []string{"text/uri-list", "x-special/gnome-copied-files"} {
		format := clipboard.Register(mime)
		raw := clipboard.Read(format)
		if len(raw) == 0 {
			continue
		}
		if paths := parseURIListPaths(raw); len(paths) > 0 {
			return paths, nil
		}
	}
	return nil, nil
}
