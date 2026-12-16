//go:build desktop || desktop_gio

package uikit

import (
	"testing"
	"time"
)

func TestResolveThemeMode(t *testing.T) {
	tests := []struct {
		configured string
		isDark     bool
		want       string
	}{
		{configured: "system", isDark: true, want: "mocha"},
		{configured: "system", isDark: false, want: "latte"},
		{configured: "auto", isDark: true, want: "mocha"},
		{configured: "auto", isDark: false, want: "latte"},
		{configured: "device", isDark: true, want: "mocha"},
		{configured: "", isDark: true, want: "mocha"},
		{configured: "", isDark: false, want: "latte"},
		{configured: "mocha", isDark: false, want: "mocha"},
		{configured: "latte", isDark: true, want: "latte"},
		{configured: "frappe", isDark: false, want: "frappe"},
		{configured: "macchiato", isDark: false, want: "macchiato"},
		{configured: "slate-dark", isDark: false, want: "mocha"},
		{configured: "slate-light", isDark: true, want: "latte"},
		{configured: "macos-dark", isDark: false, want: "mocha"},
		{configured: "macos-light", isDark: true, want: "latte"},
	}

	for _, tt := range tests {
		got := ResolveThemeMode(tt.configured, tt.isDark)
		if got != tt.want {
			t.Errorf("ResolveThemeMode(%q, %v) = %q, want %q", tt.configured, tt.isDark, got, tt.want)
		}
	}
}

func TestNormalizedThemeMode(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "", want: "system"},
		{input: "system", want: "system"},
		{input: "auto", want: "system"},
		{input: "device", want: "system"},
		{input: "dark", want: "mocha"},
		{input: "DARK", want: "mocha"},
		{input: "light", want: "latte"},
		{input: "slate-dark", want: "mocha"},
		{input: "slate-light", want: "latte"},
		{input: "macos-dark", want: "mocha"},
		{input: "macos-light", want: "latte"},
		{input: "latte", want: "latte"},
		{input: "frappe", want: "frappe"},
		{input: "macchiato", want: "macchiato"},
		{input: "mocha", want: "mocha"},
		{input: "unknown", want: "system"},
	}

	for _, tt := range tests {
		got := NormalizeThemeMode(tt.input)
		if got != tt.want {
			t.Errorf("NormalizeThemeMode(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestIsSystemDarkModeOverride(t *testing.T) {
	systemThemeMu.Lock()
	origDetector := overrideDetectorFn
	origTime := lastDetectionTime
	lastDetectionTime = time.Time{}
	overrideDetectorFn = func() bool { return false }
	systemThemeMu.Unlock()

	defer func() {
		systemThemeMu.Lock()
		overrideDetectorFn = origDetector
		lastDetectionTime = origTime
		systemThemeMu.Unlock()
	}()

	if IsSystemDarkMode() {
		t.Fatal("expected IsSystemDarkMode to return false when overridden")
	}

	systemThemeMu.Lock()
	overrideDetectorFn = func() bool { return true }
	systemThemeMu.Unlock()

	if !IsSystemDarkMode() {
		t.Fatal("expected IsSystemDarkMode to return true when overridden")
	}
}
