//go:build desktop_wails

package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/packages/shared/buildinfo"
)

func TestHandleDesktopWailsCLI(t *testing.T) {
	var out bytes.Buffer
	if !handleDesktopCLI([]string{"--version"}, &out) {
		t.Fatal("--version not handled")
	}
	want := fmt.Sprintf("%s Desktop %s\n", buildinfo.Name, buildinfo.Version())
	if out.String() != want {
		t.Fatalf("version = %q, want %q", out.String(), want)
	}
	out.Reset()
	if !handleDesktopCLI([]string{"--help"}, &out) || !strings.Contains(out.String(), "usage: protonman-desktop ") {
		t.Fatalf("unexpected help output: %q", out.String())
	}
	if handleDesktopCLI(nil, &out) || handleDesktopCLI([]string{"--unknown"}, &out) {
		t.Fatal("non-CLI args should launch GUI")
	}
}
