package telemetry

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
)

// ConfigureDebugLogger installs a process-wide logger for development diagnostics.
// When diagnostics are disabled, it installs a discard logger so internal slog
// records cannot leak onto an interactive terminal through slog.Default().
func ConfigureDebugLogger(destination string) (func(), error) {
	destination = strings.TrimSpace(destination)
	if isDebugLoggingDisabled(destination) {
		return installDebugLogger(io.Discard, nil), nil
	}

	writer, closer, err := debugWriter(destination)
	if err != nil {
		return nil, err
	}

	return installDebugLogger(writer, closer), nil
}

func installDebugLogger(writer io.Writer, closer io.Closer) func() {
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(writer, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	})))

	var restoreOnce sync.Once
	return func() {
		restoreOnce.Do(func() {
			slog.SetDefault(previous)
			if closer != nil {
				_ = closer.Close()
			}
		})
	}
}

func isDebugLoggingDisabled(destination string) bool {
	switch strings.ToLower(destination) {
	case "", "off", "false", "0":
		return true
	default:
		return false
	}
}

func debugWriter(destination string) (io.Writer, io.Closer, error) {
	if strings.EqualFold(destination, "stderr") {
		return os.Stderr, nil, nil
	}

	linfo, lerr := os.Lstat(destination)
	if lerr != nil && !errors.Is(lerr, os.ErrNotExist) {
		return nil, nil, lerr
	}
	if lerr == nil && linfo.Mode()&os.ModeSymlink != 0 {
		return nil, nil, fmt.Errorf("refusing debug log symlink: %s", destination)
	}
	file, err := os.OpenFile(destination, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, nil, err
	}
	if lerr == nil {
		finfo, ferr := file.Stat()
		if ferr != nil || !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
			_ = file.Close()
			return nil, nil, fmt.Errorf("debug log file changed during open: %s", destination)
		}
	}
	return file, file, nil
}
