//go:build desktop || desktop_gio

package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/internal/base/buildinfo"
)

func TestHandleDesktopCLIVersion(t *testing.T) {
	var out bytes.Buffer
	if !handleDesktopCLI([]string{"--version"}, &out) {
		t.Fatal("--version was not handled")
	}
	want := fmt.Sprintf("%s Desktop %s\n", buildinfo.Name, buildinfo.Version())
	if got := out.String(); got != want {
		t.Fatalf("version output = %q, want %q", got, want)
	}
}

func TestHandleDesktopCLIHelp(t *testing.T) {
	var out bytes.Buffer
	if !handleDesktopCLI([]string{"--help"}, &out) {
		t.Fatal("--help was not handled")
	}
	if got := out.String(); !strings.Contains(got, "--version") || !strings.Contains(got, "--help") {
		t.Fatalf("help output = %q", got)
	}
}

func TestHandleDesktopCLILaunchesGUIForWindows(t *testing.T) {
	var out bytes.Buffer
	if handleDesktopCLI(nil, &out) || handleDesktopCLI([]string{"--some-unknown-gui-flag"}, &out) {
		t.Fatal("non-CLI invocation should continue to Gio")
	}
}
