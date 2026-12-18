//go:build desktop || desktop_gio

package shell

import (
	"net/url"
	"runtime"
	"strings"
)

// parseURIListPaths extracts local filesystem paths from an RFC 2483
// text/uri-list payload. Comments, blank lines, and non-file URIs are ignored.
func parseURIListPaths(data []byte) []string {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	var paths []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if path, ok := localPathFromFileURI(line); ok {
			paths = append(paths, path)
		}
	}
	return paths
}

func localPathFromFileURI(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "file") {
		return "", false
	}
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		return "", false
	}
	path := u.Path
	if path == "" {
		return "", false
	}
	if runtime.GOOS == "windows" {
		if len(path) >= 3 && path[0] == '/' && path[2] == ':' &&
			((path[1] >= 'A' && path[1] <= 'Z') || (path[1] >= 'a' && path[1] <= 'z')) {
			path = path[1:]
		}
		path = strings.ReplaceAll(path, "/", `\`)
	}
	return path, true
}
