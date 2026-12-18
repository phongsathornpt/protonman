// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
)

func TestReadExternalDropPayloadBounds(t *testing.T) {
	data, err := readExternalDropPayload(strings.NewReader("1234"), 4)
	if err != nil || string(data) != "1234" {
		t.Fatalf("readExternalDropPayload = %q, %v", data, err)
	}
	if _, err := readExternalDropPayload(strings.NewReader("12345"), 4); !errors.Is(err, errExternalDropTooLarge) {
		t.Fatalf("oversized payload error = %v, want errExternalDropTooLarge", err)
	}
	if data, err := readExternalDropPayload(nil, 4); err != nil || data != nil {
		t.Fatalf("nil reader = %q, %v, want nil, nil", data, err)
	}
}

func TestStartExternalDropReadTimesOut(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	read := startExternalDropRead(r, 1024, 20*time.Millisecond)
	start := time.Now()
	if _, err := read.wait(); err == nil {
		t.Fatal("blocked drop read succeeded, want timeout/read error")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("drop read timeout took %v", elapsed)
	}
}

func TestExternalDropMIMEPolicyValidation(t *testing.T) {
	var w Window
	w.SetExternalDropPolicy(func(pos f32.Point, mimes []string) string {
		if len(mimes) == 0 {
			return ""
		}
		return mimes[0]
	})
	c := &callbacks{w: &w}
	if got := c.ExternalDropMIME(f32.Point{}, []string{"image/png"}); got != "image/png" {
		t.Fatalf("accepted MIME = %q", got)
	}
	if got := c.ExternalDropMIME(f32.Point{}, []string{"image/png"}); got == "" {
		t.Fatal("policy should accept first offered MIME")
	}
	if got := c.ExternalDropMIME(f32.Point{}, nil); got != "" {
		t.Fatalf("empty offers MIME = %q, want rejection", got)
	}
	w.SetExternalDropPolicy(func(f32.Point, []string) string { return "application/pdf" })
	if got := c.ExternalDropMIME(f32.Point{}, []string{"image/png"}); got != "" {
		t.Fatalf("unoffered policy MIME = %q, want rejection", got)
	}
}
