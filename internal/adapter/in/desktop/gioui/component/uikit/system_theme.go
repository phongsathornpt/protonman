//go:build desktop || desktop_gio

package uikit

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

var (
	systemThemeMu      sync.RWMutex
	lastDetectedDark   = true
	lastDetectionTime  time.Time
	detectionTTL       = 10 * time.Second
	overrideDetectorFn func() bool
)

// IsSystemDarkMode returns true if the host operating system is currently using a dark theme.
// The probe executes a platform command, so results are cached for the same
// interval the desktop uses to poll for appearance changes.
func IsSystemDarkMode() bool {
	systemThemeMu.RLock()
	if overrideDetectorFn != nil {
		fn := overrideDetectorFn
		systemThemeMu.RUnlock()
		return fn()
	}
	if time.Since(lastDetectionTime) < detectionTTL {
		val := lastDetectedDark
		systemThemeMu.RUnlock()
		return val
	}
	systemThemeMu.RUnlock()

	dark := queryOSDarkMode()

	systemThemeMu.Lock()
	lastDetectedDark = dark
	lastDetectionTime = time.Now()
	systemThemeMu.Unlock()

	return dark
}

func queryOSDarkMode() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()

	switch runtime.GOOS {
	case "darwin":
		cmd := exec.CommandContext(ctx, "defaults", "read", "-g", "AppleInterfaceStyle")
		out, err := cmd.Output()
		if err != nil {
			return false // On macOS, absence of AppleInterfaceStyle means Light mode
		}
		return strings.EqualFold(strings.TrimSpace(string(out)), "dark")

	case "windows":
		cmd := exec.CommandContext(ctx, "reg", "query", `HKCU\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, "/v", "AppsUseLightTheme")
		out, err := cmd.Output()
		if err == nil {
			// AppsUseLightTheme 0x0 = Dark, 0x1 = Light
			for _, line := range strings.Split(string(out), "\n") {
				if strings.Contains(line, "AppsUseLightTheme") {
					return strings.Contains(line, "0x0")
				}
			}
		}
		return true

	case "linux":
		cmd := exec.CommandContext(ctx, "gsettings", "get", "org.gnome.desktop.interface", "color-scheme")
		out, err := cmd.Output()
		if err == nil {
			s := strings.ToLower(string(out))
			if strings.Contains(s, "dark") {
				return true
			}
			if strings.Contains(s, "light") || strings.Contains(s, "default") {
				return false
			}
		}
		return true

	default:
		return true
	}
}

// ResolveThemeMode maps a configured theme identifier to a concrete Catppuccin
// flavor. System follows the OS appearance (Latte light / Mocha dark).
func ResolveThemeMode(configured string, isDark bool) string {
	normalized := NormalizeThemeMode(configured)
	if normalized == "system" {
		if isDark {
			return "mocha"
		}
		return "latte"
	}
	return normalized
}

func NormalizeThemeMode(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = normalizeLegacyTheme(value)
	switch value {
	case "system", "auto", "device", "":
		return "system"
	case "latte", "frappe", "macchiato", "mocha":
		return value
	}
	if strings.Contains(value, "dark") {
		return "mocha"
	}
	if strings.Contains(value, "light") {
		return "latte"
	}
	return "system"
}
